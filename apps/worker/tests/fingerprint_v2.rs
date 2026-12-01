//! P1: fingerprint v2 rebuild migration.
//!
//! Requires DATABASE_URL (skipped otherwise). The rebuild is GLOBAL (it scans every
//! legacy row), so the tests below run only on a clean database: CI provisions a fresh
//! one, and the dev database used by the local gate is skipped to avoid mass-rebuilding
//! its historical nodes. Each test asserts on the node it inserted, not on global state.
use sqlx::PgPool;
use uuid::Uuid;

use domain::fingerprint::{compute_identity, stamp, LEGACY_FINGERPRINT_VERSION};
use domain::SourceContext;
use vproxy_adapter::parse_subscription;

async fn setup() -> Option<PgPool> {
    let dsn = std::env::var("DATABASE_URL").ok()?;
    let pool = database::connect(&dsn).await.expect("connect");
    database::migrate(&pool).await.expect("migrate");
    Some(pool)
}

/// The rebuild scans EVERY legacy row, so run only when the DB has none yet (a fresh
/// DB). Returns false (→ test skips) when historical v1 nodes exist.
async fn db_is_clean(pool: &PgPool) -> bool {
    let n: i64 =
        sqlx::query_scalar("SELECT count(*) FROM nodes WHERE COALESCE(fingerprint_version,0) < 2")
            .fetch_one(pool)
            .await
            .expect("count legacy nodes");
    if n > 0 {
        eprintln!("skip: DB has {n} pre-existing legacy nodes; run on a fresh DB (CI does)");
        return false;
    }
    true
}

/// Insert a legacy v1 node: `fingerprint_version=1`, a hash computed with an EMPTY
/// `network_options`, and its clash-shaped config sealed into `node_payloads`.
async fn insert_legacy_ss_node(pool: &PgPool, cipher: &str) -> Uuid {
    let id = Uuid::new_v4();
    let yaml = format!(
        r#"proxies:
  - {{ name: "n", type: ss, server: ss.example.com, port: 443, cipher: {cipher}, password: "pw" }}
"#
    );
    let ctx = SourceContext {
        source_id: Uuid::nil(),
        fetch_run_id: Uuid::nil(),
    };
    let mut nn = parse_subscription(yaml.as_bytes(), &ctx).unwrap().remove(0);

    // The v1 epoch stored nodes with network_options empty.
    nn.network_options = None;
    stamp(&mut nn);
    let v1_hash = nn.identity_hash.clone().unwrap();

    sqlx::query(
        "INSERT INTO nodes (id,identity_hash,fingerprint_version,protocol,server,port,\
         first_seen_at,last_seen_at,created_at,updated_at,membership,raw_config_reference) \
         VALUES ($1,$2,$3,'ss','ss.example.com',443,now(),now(),now(),now(),'Linked','')",
    )
    .bind(id)
    .bind(v1_hash)
    .bind(i32::from(LEGACY_FINGERPRINT_VERSION))
    .execute(pool)
    .await
    .expect("insert legacy node");

    // Store the config exactly as upsert_node_by_hash would: sealed raw_config_reference.
    let raw = nn.raw_config_reference.clone();
    let sealed = payload_crypto::global()
        .seal(&payload_crypto::aad_for(&id.to_string()), raw.as_bytes())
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

    id
}

async fn version_of(pool: &PgPool, id: Uuid) -> i32 {
    sqlx::query_scalar("SELECT fingerprint_version FROM nodes WHERE id=$1")
        .bind(id)
        .fetch_one(pool)
        .await
        .expect("read version")
}

async fn hash_of(pool: &PgPool, id: Uuid) -> String {
    sqlx::query_scalar("SELECT identity_hash FROM nodes WHERE id=$1")
        .bind(id)
        .fetch_one(pool)
        .await
        .expect("read hash")
}

/// v2 rebuild recomputes the hash with connection options populated, so an ss node
/// whose cipher matters gets a DIFFERENT (correct) hash and version 2; a second run
/// leaves it untouched (idempotent).
#[tokio::test]
async fn rebuild_recomputes_v2_hash_and_is_idempotent() {
    let Some(pool) = setup().await else {
        return;
    };
    if !db_is_clean(&pool).await {
        return;
    }
    let node_id = insert_legacy_ss_node(&pool, "aes-256-gcm").await;
    let before_hash = hash_of(&pool, node_id).await;
    assert_eq!(version_of(&pool, node_id).await, 1, "precondition: v1");

    let report = worker::fingerprint_v2::rebuild_fingerprint_v2(&pool)
        .await
        .expect("rebuild");
    assert!(
        report.rebuilt >= 1,
        "the inserted legacy node must be rebuilt: {report:?}"
    );

    assert_eq!(
        version_of(&pool, node_id).await,
        2,
        "version must become v2"
    );
    let after_hash = hash_of(&pool, node_id).await;
    assert_ne!(
        after_hash, before_hash,
        "v2 must recompute the hash with network options populated"
    );

    // The rebuilt hash equals a fresh parse+stamp of the same node (no drift).
    let ctx = SourceContext {
        source_id: Uuid::nil(),
        fetch_run_id: Uuid::nil(),
    };
    let yaml = r#"proxies:
  - { name: "n", type: ss, server: ss.example.com, port: 443, cipher: aes-256-gcm, password: "pw" }
"#;
    let mut fresh = parse_subscription(yaml.as_bytes(), &ctx).unwrap().remove(0);
    stamp(&mut fresh);
    assert_eq!(
        after_hash,
        compute_identity(&fresh).unwrap(),
        "rebuilt hash must match a fresh v2 parse"
    );

    // Re-run: the node is already v2, so it is not touched again (idempotent).
    let h_before_rerun = hash_of(&pool, node_id).await;
    let _ = worker::fingerprint_v2::rebuild_fingerprint_v2(&pool)
        .await
        .expect("rebuild 2");
    assert_eq!(
        hash_of(&pool, node_id).await,
        h_before_rerun,
        "a second rebuild must not change an already-v2 node"
    );
    assert_eq!(version_of(&pool, node_id).await, 2);

    sqlx::query("DELETE FROM nodes WHERE id=$1")
        .bind(node_id)
        .execute(&pool)
        .await
        .ok();
}

/// A row with no sealed payload is left as-is (counted, not crashed) — it must be
/// re-fetched from its source to rebuild.
#[tokio::test]
async fn rebuild_skips_node_without_payload() {
    let Some(pool) = setup().await else {
        return;
    };
    if !db_is_clean(&pool).await {
        return;
    }
    let id = Uuid::new_v4();
    sqlx::query(
        "INSERT INTO nodes (id,identity_hash,fingerprint_version,protocol,server,port,\
         first_seen_at,last_seen_at,created_at,updated_at,membership,raw_config_reference) \
         VALUES ($1,'x',1,'trojan','t.example.com',443,now(),now(),now(),now(),'Linked','')",
    )
    .bind(id)
    .execute(&pool)
    .await
    .expect("insert node without payload");

    let report = worker::fingerprint_v2::rebuild_fingerprint_v2(&pool)
        .await
        .expect("rebuild");
    assert!(
        report.skipped_no_payload >= 1,
        "a payload-less node must be counted as skipped: {report:?}"
    );
    assert_eq!(
        version_of(&pool, id).await,
        1,
        "no payload => stays v1 (re-fetch needed)"
    );

    sqlx::query("DELETE FROM nodes WHERE id=$1")
        .bind(id)
        .execute(&pool)
        .await
        .ok();
}
