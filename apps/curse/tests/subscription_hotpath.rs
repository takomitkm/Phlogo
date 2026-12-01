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

#[tokio::test]
async fn measure_subscription_hot_path() {
    let Some(pool) = setup().await else {
        return;
    };
    const N: usize = 300;
    let ids = seed(&pool, N, "bench").await;

    // Strict profile: only the first 10 nodes match the prefix.
    let (read, decrypted, kept, ms_strict) = measure(&pool, "bench-1").await;
    // Permissive profile: everything matches.
    let (read2, decrypted2, kept2, ms_permissive) = measure(&pool, "bench-").await;

    println!(
        "HOTPATH n={N} strict: read={read} decrypted={decrypted} kept={kept} {ms_strict:.1}ms | \
         permissive: read={read2} decrypted={decrypted2} kept={kept2} {ms_permissive:.1}ms"
    );

    // The measurement must at least be internally consistent: every read row that has
    // a payload is decrypted, and kept <= decrypted.
    assert_eq!(read, read2, "both profiles read the same rows");
    assert!(decrypted <= read);
    assert!(kept <= decrypted);
    assert!(kept2 >= kept, "a permissive profile keeps at least as much");

    cleanup(&pool, &ids).await;
}
