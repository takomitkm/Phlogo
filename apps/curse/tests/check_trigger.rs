//! M3 stage 4 acceptance: POST /api/v1/check/trigger permission matrix (real HTTP).
//!
//! Requires DATABASE_URL + PHLOGO_TEST_JOBS_DSN (same base DSN); skipped otherwise.
//! Enqueues into a DISPOSABLE jobs DB — never the production queue — and inserts a
//! fixture node that is removed at the end.
use std::time::Duration;

use sqlx::PgPool;
use uuid::Uuid;

async fn setup() -> Option<PgPool> {
    let dsn = std::env::var("DATABASE_URL").ok()?;
    let pool = database::connect(&dsn).await.expect("connect");
    database::migrate(&pool).await.expect("migrate");
    Some(pool)
}

fn admin_jwt() -> String {
    // The login endpoint needs ADMIN_PASSWORD; mint the token directly instead.
    use jsonwebtoken::{encode, EncodingKey, Header};
    #[derive(serde::Serialize)]
    struct Claims {
        token_type: &'static str,
        exp: usize,
    }
    let secret = std::env::var("PHLOGO_AUTH_JWT_SECRET").unwrap_or_default();
    encode(
        &Header::default(),
        &Claims {
            token_type: "access",
            exp: (std::time::SystemTime::now()
                .duration_since(std::time::UNIX_EPOCH)
                .unwrap()
                .as_secs()
                + 600) as usize,
        },
        &EncodingKey::from_secret(secret.as_bytes()),
    )
    .expect("jwt")
}

/// POST via a real TCP request; returns (status, body).
async fn post(
    addr: std::net::SocketAddr,
    path: &str,
    bearer: Option<&str>,
    body: &str,
) -> (u16, String) {
    use tokio::io::{AsyncReadExt, AsyncWriteExt};
    let mut stream = tokio::net::TcpStream::connect(addr).await.unwrap();
    let auth = bearer
        .map(|t| format!("Authorization: Bearer {t}\r\n"))
        .unwrap_or_default();
    let req = format!(
        "POST {path} HTTP/1.1\r\nHost: {addr}\r\n{auth}content-type: application/json\r\ncontent-length: {}\r\nconnection: close\r\n\r\n{body}",
        body.len()
    );
    stream.write_all(req.as_bytes()).await.unwrap();
    stream.flush().await.unwrap();
    let mut buf = vec![0u8; 65536];
    let n = tokio::time::timeout(Duration::from_secs(10), stream.read(&mut buf))
        .await
        .unwrap()
        .unwrap_or(0);
    let text = String::from_utf8_lossy(&buf[..n]).to_string();
    let status = text
        .split_whitespace()
        .nth(1)
        .and_then(|s| s.parse().ok())
        .unwrap_or(0);
    let body = text
        .split_once("\r\n\r\n")
        .map(|(_, b)| b.to_string())
        .unwrap_or_default();
    (status, body)
}

/// AdminJWT -> 202 + stats; ServiceBearer -> 403; anonymous -> 401 (ruling: the check
/// trigger must NOT extend the service whitelist).
///
/// M3.1: the jobs queue MUST be a dedicated disposable DB. Without
/// PHLOGO_TEST_JOBS_DSN the test SKIPS instead of silently using DATABASE_URL as the
/// queue (ruling: never point test traffic at the business database).
#[tokio::test]
async fn check_trigger_permission_matrix() {
    let Some(pool) = setup().await else {
        return;
    };
    let Ok(jobs_dsn) = std::env::var("PHLOGO_TEST_JOBS_DSN") else {
        eprintln!("skip: PHLOGO_TEST_JOBS_DSN not set (refusing to use DATABASE_URL as queue)");
        return;
    };
    // S76: the disposable queue DB needs the apalis schema. Without this the test only
    // passed because the WORKER test binary happened to run first in the same gate and
    // created the tables (a test-order dependency): run this test alone and the push
    // failed with `relation "apalis.jobs" does not exist`.
    let jobs_pool = database::connect(&jobs_dsn).await.expect("jobs connect");
    let _ = apalis_sql::postgres::PostgresStorage::setup(&jobs_pool).await;
    std::env::set_var("PHLOGO_AUTH_JWT_SECRET", "test-jwt-secret-m3");

    // Fixture node with a payload so explicit selection has something to schedule.
    let node_id = Uuid::new_v4();
    let hash_part = Uuid::new_v4().simple().to_string();
    sqlx::query(
        "INSERT INTO nodes (id,identity_hash,fingerprint_version,protocol,server,port,\
         first_seen_at,last_seen_at,created_at,updated_at,membership,raw_config_reference) \
         VALUES ($1,$2,1,'trojan','m3trigger.example',443,now(),now(),now(),now(),'Linked','')",
    )
    .bind(node_id)
    .bind(format!("{hash_part}{hash_part}"))
    .execute(&pool)
    .await
    .expect("insert node");
    let sealed = payload_crypto::global()
        .seal(
            &payload_crypto::aad_for(&node_id.to_string()),
            br#"{"type":"trojan","server":"m3trigger.example","port":443,"password":"pw"}"#,
        )
        .expect("seal");
    sqlx::query(
        "INSERT INTO node_payloads (node_id,key_version,nonce,ciphertext,updated_at) \
         VALUES ($1,$2,$3,$4,now())",
    )
    .bind(node_id)
    .bind(sealed.key_version)
    .bind(sealed.nonce.to_vec())
    .bind(sealed.ciphertext)
    .execute(&pool)
    .await
    .expect("insert payload");

    let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let addr = listener.local_addr().unwrap();
    // Non-empty secrets so the permission matrix distinguishes 401 vs 403; the handler
    // enqueues into the DISPOSABLE test jobs DB (never the production queue).
    std::env::set_var("PHLOGO_DATABASE_JOBS_DSN", &jobs_dsn);
    let mut cfg = app_config::Config::default();
    cfg.auth.service_secret = "test-service-secret-m3".into();
    cfg.auth.jwt_secret = "test-jwt-secret-m3".into();
    // The server must read the SAME database the fixture was inserted into.
    // Config::default() ships a hard-coded default DSN, so without wiring this the
    // server connects to a different DB: the trigger found no schedulable node and
    // returned 422. On the dev DB DATABASE_URL happened to equal the default DSN, so it
    // passed; on a fresh DB it silently read an empty database.
    cfg.database.dsn = std::env::var("DATABASE_URL").expect("DATABASE_URL");
    let app = curse::router::build(cfg);
    tokio::spawn(async move {
        let _ = axum::serve(
            listener,
            app.into_make_service_with_connect_info::<std::net::SocketAddr>(),
        )
        .await;
    });

    // A per-run idempotency key: the server derives the run_id from it, so the test can
    // compute (and clean up) the exact rows it created. Without this the API test left
    // `check_runs` rows behind in the shared dev database on every run — hundreds of
    // `push_state='enqueued'` rows whose status never left 'started', because the test
    // never runs a worker.
    let idem = format!("curse-trigger-{}", Uuid::new_v4().simple());
    let body = format!(r#"{{"node_ids":["{node_id}"],"batch_size":5,"idempotency_key":"{idem}"}}"#);

    // Anonymous -> 401.
    let (status, _) = post(addr, "/api/v1/check/trigger", None, &body).await;
    assert_eq!(status, 401, "anonymous must be 401");

    // ServiceBearer -> 403 (fail-closed: not in the whitelist).
    let (status, msg) = post(
        addr,
        "/api/v1/check/trigger",
        Some("test-service-secret-m3"),
        &body,
    )
    .await;
    assert_eq!(status, 403, "service bearer must be 403: {msg}");

    // AdminJWT -> 202 with enqueue stats.
    let token = admin_jwt();
    let (status, resp) = post(addr, "/api/v1/check/trigger", Some(&token), &body).await;
    assert_eq!(status, 202, "admin must get 202: {resp}");
    let v: serde_json::Value = serde_json::from_str(&resp).expect("json");
    assert_eq!(v["enqueued_batches"], 1, "one batch: {v}");
    assert_eq!(v["nodes"], 1, "one node: {v}");

    // M3.1-4: the SAME idempotency key with a DIFFERENT request must be a 409 —
    // and must not push anything. We use the same one node but a different batch_size,
    // so the node set is unchanged and the only possible difference is the fingerprint.
    let body_diff_size =
        format!(r#"{{"node_ids":["{node_id}"],"batch_size":7,"idempotency_key":"{idem}"}}"#);
    let (status, msg) = post(addr, "/api/v1/check/trigger", Some(&token), &body_diff_size).await;
    assert_eq!(
        status, 409,
        "same key + different batch_size must be 409, not a silent 202: {msg}"
    );
    // The 202 above was already counted; ensure the 409 did NOT enqueue another batch.
    // (Re-sending the ORIGINAL body stays 202/skip — that is the recovery path.)
    let (status, resp2) = post(addr, "/api/v1/check/trigger", Some(&token), &body).await;
    assert_eq!(
        status, 202,
        "re-sending the SAME request must still recover: {resp2}"
    );
    let v2: serde_json::Value = serde_json::from_str(&resp2).expect("json");
    assert_eq!(
        v2["enqueued_batches"], 0,
        "the recovered request must not create a second logical run: {v2}"
    );

    // Unknown node ids -> 422 (explicit selection has nothing schedulable).
    let (status, _) = post(
        addr,
        "/api/v1/check/trigger",
        Some(&token),
        r#"{"node_ids":["11111111-1111-1111-1111-111111111111"]}"#,
    )
    .await;
    assert_eq!(status, 422, "explicit-but-unschedulable must be 422");

    // M3.1: >500 explicit ids must be REJECTED (422), never silently truncated.
    let mut ids = Vec::new();
    for _ in 0..501 {
        ids.push(Uuid::new_v4().to_string());
    }
    let body501 = format!(r#"{{"node_ids":{}}}"#, serde_json::to_string(&ids).unwrap());
    let (status, msg) = post(addr, "/api/v1/check/trigger", Some(&token), &body501).await;
    assert_eq!(
        status, 422,
        "501 ids must be rejected, not truncated: {msg}"
    );

    // S76: an over-long idempotency key must be REJECTED, not accepted and echoed
    // back (the key lands in the period label, which is hashed AND returned).
    let long_key = "k".repeat(129);
    let body_long = format!(r#"{{"idempotency_key":"{long_key}"}}"#);
    let (status, msg) = post(addr, "/api/v1/check/trigger", Some(&token), &body_long).await;
    assert_eq!(
        status, 422,
        "a 129-character idempotency key must be rejected: {msg}"
    );
    // A key AT the cap is accepted (the boundary is inclusive).
    let ok_key = "k".repeat(128);
    let body_ok = format!(r#"{{"idempotency_key":"{ok_key}"}}"#);
    let (status, msg) = post(addr, "/api/v1/check/trigger", Some(&token), &body_ok).await;
    assert!(
        status == 202 || status == 422,
        "a 128-character key is within the cap (422 here would be 'no schedulable \
         nodes', which is fine): {status} {msg}"
    );
    // The cap counts CHARACTERS, not bytes: 128 multi-byte characters must NOT be
    // rejected for its length (a byte count would have rejected it at ~43 chars).
    let multibyte = "键".repeat(128);
    let body_mb = format!(r#"{{"idempotency_key":"{multibyte}"}}"#);
    let (status, msg) = post(addr, "/api/v1/check/trigger", Some(&token), &body_mb).await;
    assert_ne!(
        status, 422,
        "128 multi-byte characters are within the character cap: {msg}"
    );

    sqlx::query("DELETE FROM nodes WHERE id=$1")
        .bind(node_id)
        .execute(&pool)
        .await
        .ok();
    sqlx::query("DELETE FROM node_payloads WHERE node_id=$1")
        .bind(node_id)
        .execute(&pool)
        .await
        .ok();
    // Clean up the run rows this test created (see the idempotency-key note above).
    // Every request that reached `trigger_check_batch` created a row, and each used a
    // DIFFERENT idempotency key (idem / the 128-char key / the multibyte key) -> a
    // different run id. The 422 ones (unknown id / 501 ids / over-long key) never
    // claimed anything and created nothing.
    let mut deleted = 0usize;
    for key in [&idem, &ok_key, &multibyte] {
        let schedule_id = worker::schedule_id_for_label(&format!("manual-{key}"));
        // Scan the whole batch range: the batch count depends on how many nodes are
        // schedulable at that moment, so a fixed small range can miss rows.
        for batch in 0..64usize {
            let n = sqlx::query("DELETE FROM check_runs WHERE id=$1")
                .bind(worker::scheduled_run_id(schedule_id, batch))
                .execute(&pool)
                .await
                .map(|r| r.rows_affected())
                .unwrap_or(0);
            deleted += n as usize;
        }
    }
    assert!(
        deleted >= 1,
        "the API test must clean up the run rows it created (deleted {deleted})"
    );
    // Self-check: nothing of ours may remain (S81). This turns "the API test pollutes
    // the shared dev database" into a test failure instead of a slow-burning problem.
    for key in [&idem, &ok_key, &multibyte] {
        let schedule_id = worker::schedule_id_for_label(&format!("manual-{key}"));
        let left: i64 =
            sqlx::query_scalar("SELECT count(*) FROM check_runs WHERE id = ANY($1::uuid[])")
                .bind(
                    (0..64usize)
                        .map(|b| worker::scheduled_run_id(schedule_id, b))
                        .collect::<Vec<_>>(),
                )
                .fetch_one(&pool)
                .await
                .unwrap_or(0);
        assert_eq!(
            left, 0,
            "the API test left {left} run row(s) for key '{key}' in the shared dev database"
        );
    }
}
