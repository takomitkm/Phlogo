//! P2-07: measure the subscription hot path before optimizing it.
//!
//! `load_nodes` reads EVERY `Linked` node (plus its sealed payload) and decrypts them
//! ALL before the profile filter runs. This tool builds a deterministic synthetic
//! dataset and reports: rows read, payloads decrypted, rows surviving the profile
//! filter, and the latency percentiles — for a strict profile vs a permissive one.
//!
//! It is MEASUREMENT ONLY: it does not change the production query. Whether to
//! optimize is decided from these numbers (see docs/rebuild/18-audit-round2.md).
//!
//! Set PHLOGO_HOTPATH_N to run with a larger dataset (default 300 keeps CI fast).
//! Requires DATABASE_URL (skipped otherwise). The synthetic rows are removed at the end.
use std::time::Instant;

use sqlx::PgPool;
use uuid::Uuid;

async fn setup() -> Option<PgPool> {
    let dsn = std::env::var("DATABASE_URL").ok()?;
    let pool = database::connect(&dsn).await.expect("connect");
    database::migrate(&pool).await.expect("migrate");
    Some(pool)
}

/// Seed `n` deterministic synthetic nodes (server names `bench-<i>-<region>`).
async fn seed(pool: &PgPool, n: usize, region: &str) -> Vec<Uuid> {
    let mut ids = Vec::with_capacity(n);
    for i in 0..n {
        let id = Uuid::new_v4();
        let hash_part = Uuid::new_v4().simple().to_string();
        sqlx::query(
            "INSERT INTO nodes (id,identity_hash,fingerprint_version,protocol,server,port,\
             first_seen_at,last_seen_at,created_at,updated_at,membership,raw_config_reference) \
             VALUES ($1,$2,1,'trojan',$3,443,now(),now(),now(),now(),'Linked','')",
        )
        .bind(id)
        .bind(format!("{hash_part}{hash_part}"))
        .bind(format!("bench-{i}-{region}"))
        .execute(pool)
        .await
        .expect("insert node");

        let payload = format!(
            r#"{{"type":"trojan","server":"bench-{i}-{region}","port":443,"password":"pw"}}"#
        );
        let sealed = payload_crypto::global()
            .seal(
                &payload_crypto::aad_for(&id.to_string()),
                payload.as_bytes(),
            )
            .expect("seal");
        sqlx::query(
            "INSERT INTO node_payloads (node_id,key_version,nonce,ciphertext,updated_at) \
             VALUES ($1,$2,$3,$4,now())",
        )
        .bind(id)
        .bind(sealed.key_version)
        .bind(sealed.nonce.to_vec())
        .bind(sealed.ciphertext)
        .execute(pool)
        .await
        .expect("insert payload");

        // A region + health so the profile filters have something to work with.
        // node_check_results requires a check_run_id (NOT NULL) and result_status.
        let run_id = Uuid::new_v4();
        sqlx::query(
            "INSERT INTO check_runs (id,checker_tag,node_count,status,started_at) \
             VALUES ($1,'default',1,'finished',now())",
        )
        .bind(run_id)
        .execute(pool)
        .await
        .expect("insert check run");

        sqlx::query(
            "INSERT INTO node_check_results \
             (node_id,check_run_id,checker_tag,metrics,result_status,checked_at) \
             VALUES ($1,$2,'default',$3,'ok',now())",
        )
        .bind(id)
        .bind(run_id)
        .bind(serde_json::json!({"region": region}))
        .execute(pool)
        .await
        .expect("insert check result");

        sqlx::query(
            "INSERT INTO node_status (node_id,checker_tag,health,last_checked_at) \
             VALUES ($1,'default','alive',now())",
        )
        .bind(id)
        .execute(pool)
        .await
        .ok();

        sqlx::query(
            "INSERT INTO node_scores (node_id,checker_tag,score,components,version,calculated_at) \
             VALUES ($1,'default',0.9,'{}','ewma-v1',now())",
        )
        .bind(id)
        .execute(pool)
        .await
        .ok();

        ids.push(id);
    }
    ids
}

async fn cleanup(pool: &PgPool, ids: &[Uuid]) {
    for id in ids {
        sqlx::query("DELETE FROM nodes WHERE id=$1")
            .bind(id)
            .execute(pool)
            .await
            .ok();
    }
    // check_runs are not cascade-deleted by the node delete (they reference runs).
    sqlx::query(
        "DELETE FROM check_runs WHERE id NOT IN (SELECT DISTINCT check_run_id FROM node_check_results)",
    )
    .execute(pool)
    .await
    .ok();
}

/// (node id, sealed nonce, sealed ciphertext, region, health) as read by the query.
type HotRow = (
    Uuid,
    Option<Vec<u8>>,
    Option<Vec<u8>>,
    Option<String>,
    Option<String>,
);

/// One measurement: read rows, decrypt payloads, apply a server-prefix filter.
async fn measure(pool: &PgPool, keep_prefix: &str) -> (usize, usize, usize, f64) {
    let t0 = Instant::now();
    let rows: Vec<HotRow> = sqlx::query_as(
        "SELECT n.id, np.nonce, np.ciphertext, reg.region, st.health \
             FROM nodes n \
             LEFT JOIN LATERAL (SELECT r.metrics->>'region' AS region FROM node_check_results r \
                                WHERE r.node_id = n.id AND r.metrics ? 'region' \
                                ORDER BY r.checked_at DESC LIMIT 1) reg ON true \
             LEFT JOIN (SELECT node_id, \
                           CASE WHEN bool_or(health='alive') THEN 'alive' \
                                WHEN bool_or(health='degraded') THEN 'degraded' \
                                ELSE 'dead' END AS health \
                    FROM node_status GROUP BY node_id) st ON st.node_id = n.id \
             LEFT JOIN node_payloads np ON np.node_id = n.id \
             WHERE n.membership='Linked'",
    )
    .fetch_all(pool)
    .await
    .expect("select nodes");

    let read = rows.len();
    let mut decrypted = 0usize;
    let mut kept = 0usize;
    for (_id, nonce, ciphertext, region, health) in rows {
        // Mirrors production: decrypt BEFORE the profile filter runs.
        let (Some(nonce), Some(ct)) = (nonce, ciphertext) else {
            continue;
        };
        let plain = match payload_crypto::global().open(
            &payload_crypto::aad_for(&_id.to_string()),
            &nonce,
            &ct,
        ) {
            Ok(p) => p,
            Err(_) => continue,
        };
        decrypted += 1;
        let ok = serde_json::from_slice::<serde_json::Value>(&plain)
            .ok()
            .and_then(|v| {
                v.get("server")
                    .and_then(|s| s.as_str())
                    .map(|s| s.starts_with(keep_prefix))
            })
            .unwrap_or(false);
        let region_ok = region
            .as_deref()
            .map(|r| r.starts_with("bench"))
            .unwrap_or(false);
        let health_ok = health.as_deref() == Some("alive");
        if ok && region_ok && health_ok {
            kept += 1;
        }
    }
    (read, decrypted, kept, t0.elapsed().as_secs_f64() * 1000.0)
}

const DEFAULT_N: usize = 300;
const CONCURRENT_CALLS: usize = 4;

fn hotpath_n() -> usize {
    match std::env::var("PHLOGO_HOTPATH_N") {
        Ok(value) => {
            let n: usize = value
                .parse()
                .expect("PHLOGO_HOTPATH_N must be a positive integer");
            assert!(n > 0, "PHLOGO_HOTPATH_N must be positive");
            n
        }
        Err(_) => DEFAULT_N,
    }
}

fn percentile_ms(samples: &mut [f64], q: f64) -> f64 {
    assert!(!samples.is_empty(), "percentile needs samples");
    samples.sort_by(f64::total_cmp);
    let idx = ((samples.len() - 1) as f64 * q).round() as usize;
    samples[idx]
}

struct ConcurrentMeasure {
    results: Vec<(usize, usize, usize, f64)>,
    p50_ms: f64,
    p95_ms: f64,
    total_ms: f64,
}

/// Run the strict profile several times on the SAME dataset with bounded concurrency.
async fn measure_concurrent(pool: &PgPool, keep_prefix: &str, calls: usize) -> ConcurrentMeasure {
    assert!(calls > 0, "concurrency must be positive");
    let t0 = Instant::now();
    let mut tasks = tokio::task::JoinSet::new();
    for _ in 0..calls {
        let pool = pool.clone();
        let prefix = keep_prefix.to_string();
        tasks.spawn(async move { measure(&pool, &prefix).await });
    }
    let mut results = Vec::with_capacity(calls);
    while let Some(result) = tasks.join_next().await {
        results.push(result.expect("concurrent measure task panicked"));
    }
    let total_ms = t0.elapsed().as_secs_f64() * 1000.0;
    // Completion order varies; sort so the printed sample list is deterministic.
    results.sort_by(|a, b| a.3.total_cmp(&b.3));
    let mut latencies: Vec<f64> = results.iter().map(|sample| sample.3).collect();
    let p50_ms = percentile_ms(&mut latencies, 0.50);
    let p95_ms = percentile_ms(&mut latencies, 0.95);
    ConcurrentMeasure {
        results,
        p50_ms,
        p95_ms,
        total_ms,
    }
}

/// Seed a small deterministic edge-case matrix for card 07's acceptance:
/// normal / no-region / dead health / no-health-row / different-prefix nodes.
/// Returns the seeded node ids so the test can clean them up.
async fn seed_edge_cases(pool: &PgPool) -> Vec<Uuid> {
    // (server, region metric, health status)
    let cases: [(&str, Option<&str>, Option<&str>); 5] = [
        ("bench-1-normal", Some("bench"), Some("alive")),
        ("bench-1-noregion", None, Some("alive")),
        ("bench-1-dead", Some("bench"), Some("dead")),
        ("bench-1-nohealth", Some("bench"), None),
        ("bench-2-other", Some("bench"), Some("alive")),
    ];
    let mut ids = Vec::with_capacity(cases.len());
    for (server, region, health) in cases {
        let id = Uuid::new_v4();
        let hash_part = Uuid::new_v4().simple().to_string();
        sqlx::query(
            "INSERT INTO nodes (id,identity_hash,fingerprint_version,protocol,server,port,\
             first_seen_at,last_seen_at,created_at,updated_at,membership,raw_config_reference) \
             VALUES ($1,$2,1,'trojan',$3,443,now(),now(),now(),now(),'Linked','')",
        )
        .bind(id)
        .bind(format!("{hash_part}{hash_part}"))
        .bind(server)
        .execute(pool)
        .await
        .expect("insert edge node");

        let payload =
            format!(r#"{{"type":"trojan","server":"{server}","port":443,"password":"pw"}}"#);
        let sealed = payload_crypto::global()
            .seal(
                &payload_crypto::aad_for(&id.to_string()),
                payload.as_bytes(),
            )
            .expect("seal edge payload");
        sqlx::query(
            "INSERT INTO node_payloads (node_id,key_version,nonce,ciphertext,updated_at) \
             VALUES ($1,$2,$3,$4,now())",
        )
        .bind(id)
        .bind(sealed.key_version)
        .bind(sealed.nonce.to_vec())
        .bind(sealed.ciphertext)
        .execute(pool)
        .await
        .expect("insert edge payload");

        let run_id = Uuid::new_v4();
        sqlx::query(
            "INSERT INTO check_runs (id,checker_tag,node_count,status,started_at) \
             VALUES ($1,'default',1,'finished',now())",
        )
        .bind(run_id)
        .execute(pool)
        .await
        .expect("insert edge check run");

        let metrics = match region {
            Some(r) => serde_json::json!({"region": r}),
            // Unknown region: no `region` key at all (the production query's
            // `metrics ? 'region'` predicate then yields NULL).
            None => serde_json::json!({"tag": "no-region"}),
        };
        sqlx::query(
            "INSERT INTO node_check_results \
             (node_id,check_run_id,checker_tag,metrics,result_status,checked_at) \
             VALUES ($1,$2,'default',$3,'ok',now())",
        )
        .bind(id)
        .bind(run_id)
        .bind(metrics)
        .execute(pool)
        .await
        .expect("insert edge check result");

        if let Some(h) = health {
            sqlx::query(
                "INSERT INTO node_status (node_id,checker_tag,health,last_checked_at) \
                 VALUES ($1,'default',$2,now())",
            )
            .bind(id)
            .bind(h)
            .execute(pool)
            .await
            .expect("insert edge node status");
        }
        // health == None leaves NO node_status row, so the production CASE
        // expression returns NULL (unknown health) for that node.

        ids.push(id);
    }
    ids
}

#[tokio::test]
async fn hotpath_covers_empty_candidates_unknown_region_and_health() {
    let Some(pool) = setup().await else {
        return;
    };
    let ids = seed_edge_cases(&pool).await;

    // Keep the measurement in one task so cleanup still runs on a panic.
    let measure_pool = pool.clone();
    let measurement = tokio::spawn(async move {
        let empty = measure(&measure_pool, "bench-no-such-prefix").await;
        let strict = measure(&measure_pool, "bench-1").await;
        let permissive = measure(&measure_pool, "bench-").await;
        (empty, strict, permissive)
    });
    let (empty, strict, permissive) = measurement.await.expect("edge measurement panicked");
    cleanup(&pool, &ids).await;

    println!(
        "HOTPATH edge cases: empty(kept={}) strict(kept={}) permissive(kept={}) \
         rows_read={}/{} decrypted={}/{}",
        empty.2, strict.2, permissive.2, empty.0, strict.0, empty.1, strict.1
    );

    // Logical invariants only; timings are informational.
    assert!(empty.0 >= 5, "edge fixtures must be read");
    assert_eq!(empty.2, 0, "no matching candidate must keep nothing");
    assert_eq!(empty.1, empty.0, "payloads are decrypted before filtering");
    // Only bench-1-normal survives: noregion / dead / nohealth are filtered,
    // and bench-2-other fails the server-prefix match.
    assert_eq!(strict.2, 1, "only the fully-qualified node survives strict");
    // Permissive prefix keeps bench-1-normal and bench-2-other, but still drops
    // the unknown-region and non-alive-health nodes.
    assert_eq!(
        permissive.2, 2,
        "unknown region and non-alive health must stay filtered"
    );
    assert_eq!(strict.1, strict.0, "decryption happens before every filter");
}

#[tokio::test]
async fn measure_subscription_hot_path() {
    let Some(pool) = setup().await else {
        return;
    };
    let n = hotpath_n();
    let ids = seed(&pool, n, "bench").await;

    // Keep measurements in one task: a panic there becomes a JoinError, so cleanup
    // still runs before it is re-raised. Assertions below also run after cleanup.
    let measure_pool = pool.clone();
    let measurement = tokio::spawn(async move {
        // Strict profile: only node indexes starting with "1" match the prefix.
        let strict = measure(&measure_pool, "bench-1").await;
        // Permissive profile: everything matches.
        let permissive = measure(&measure_pool, "bench-").await;
        let concurrent = measure_concurrent(&measure_pool, "bench-1", CONCURRENT_CALLS).await;
        (strict, permissive, concurrent)
    });

    let (strict, permissive, concurrent) = measurement.await.expect("measurement task panicked");
    cleanup(&pool, &ids).await;

    let (read, decrypted, kept, ms_strict) = strict;
    let (read2, decrypted2, kept2, ms_permissive) = permissive;
    let sample_list = concurrent
        .results
        .iter()
        .map(|sample| format!("{:.1}", sample.3))
        .collect::<Vec<_>>()
        .join(",");
    let (cread, cdecrypted, ckept, _) = concurrent.results[0];

    println!("HOTPATH n={n} concurrency={CONCURRENT_CALLS}");
    println!(
        "{:<11} {:>6} {:>10} {:>6} {:>12}",
        "profile", "read", "decrypted", "kept", "latency_ms"
    );
    println!(
        "{:<11} {:>6} {:>10} {:>6} {:>12.1}",
        "strict", read, decrypted, kept, ms_strict
    );
    println!(
        "{:<11} {:>6} {:>10} {:>6} {:>12.1}",
        "permissive", read2, decrypted2, kept2, ms_permissive
    );
    println!(
        "HOTPATH concurrent strict: read={cread} decrypted={cdecrypted} kept={ckept} \
         p50={:.1}ms p95={:.1}ms total={:.1}ms samples=[{sample_list}]",
        concurrent.p50_ms, concurrent.p95_ms, concurrent.total_ms
    );

    // Logical invariants only; timings are informational, not compared byte-for-byte.
    assert_eq!(read, n, "strict reads exactly the seeded nodes");
    assert_eq!(decrypted, n, "strict decrypts every seeded payload");
    assert_eq!(read2, n, "permissive reads exactly the seeded nodes");
    assert_eq!(decrypted2, n, "permissive decrypts every seeded payload");
    assert!(kept <= decrypted);
    assert!(kept2 >= kept, "a permissive profile keeps at least as much");
    for &(r, d, k, _) in &concurrent.results {
        assert_eq!(r, n, "concurrent strict reads exactly the seeded nodes");
        assert_eq!(d, n, "concurrent strict decrypts every seeded payload");
        assert!(k <= d);
    }
}
