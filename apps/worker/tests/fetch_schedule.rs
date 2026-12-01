//! M3.1-5 / P1-04: fetch cadence (migration 0017) and durable dispatch (migration 0018).
//!
//! Requires DATABASE_URL + PHLOGO_TEST_JOBS_DSN (disposable queue); skipped otherwise.
use std::str::FromStr;

use sqlx::PgPool;
use uuid::Uuid;
use worker::fetch_job::{enqueue_due_sources, FetchJob};

async fn setup() -> Option<PgPool> {
    let dsn = std::env::var("DATABASE_URL").ok()?;
    let pool = database::connect(&dsn).await.expect("connect");
    database::migrate(&pool).await.expect("migrate");
    Some(pool)
}

async fn insert_source(pool: &PgPool, interval_minutes: Option<i32>) -> Uuid {
    let id = Uuid::new_v4();
    sqlx::query(
        "INSERT INTO sources (id,\"type\",identifier,info,content,status,ignore_dead,\
         fetch_policy,interval_minutes,created_at,updated_at) \
         VALUES ($1,'content',$2,'t',$3,'active',false,'replace',$4,now(),now())",
    )
    .bind(id)
    .bind(format!("sched-{id}"))
    .bind(format!("sched-content-{id}")) // unique -> no dedup collision
    .bind(interval_minutes)
    .execute(pool)
    .await
    .expect("insert source");
    id
}

/// Cadence: NULL last_fetched_at is due; after dispatch it is stamped so the next tick
/// is NOT due until the effective interval elapses; per-source interval overrides the
/// global; a per-source interval of 1 makes it due again sooner than the global 5.
#[tokio::test]
async fn enqueue_due_sources_respects_interval() {
    let Some(pool) = setup().await else {
        return;
    };
    let Ok(jobs_dsn) = std::env::var("PHLOGO_TEST_JOBS_DSN") else {
        eprintln!("skip: PHLOGO_TEST_JOBS_DSN not set");
        return;
    };
    let jobs_pool = database::connect(&jobs_dsn).await.expect("jobs connect");
    let _ = apalis_sql::postgres::PostgresStorage::setup(&jobs_pool).await;
    let mut storage: apalis_sql::postgres::PostgresStorage<FetchJob> =
        apalis_sql::postgres::PostgresStorage::new(jobs_pool);

    // Neutralise any pre-existing active sources so the counts below are ours only.
    sqlx::query("UPDATE sources SET last_fetched_at = now() WHERE status='active'")
        .execute(&pool)
        .await
        .ok();

    let a = insert_source(&pool, None).await; // uses global (5)
    let b = insert_source(&pool, Some(1)).await; // 1 min
    let c = insert_source(&pool, Some(60)).await; // 60 min

    // 1) All three have NULL last_fetched_at -> all due.
    let n1 = enqueue_due_sources(&mut storage, &pool, 5)
        .await
        .expect("pass1");
    assert!(
        n1 >= 3,
        "our three fresh sources must all be due (got {n1})"
    );

    // 2) Immediately again -> none of ours is due (5/1/60 min not elapsed).
    let n2 = enqueue_due_sources(&mut storage, &pool, 5)
        .await
        .expect("pass2");
    assert_eq!(n2, 0, "nothing should be due right after being stamped");

    // 3) Backdate A past the global (5 min) and B past its own (1 min); C stays fresh.
    sqlx::query("UPDATE sources SET last_fetched_at = now() - interval '6 minutes' WHERE id=$1")
        .bind(a)
        .execute(&pool)
        .await
        .expect("backdate a");
    sqlx::query("UPDATE sources SET last_fetched_at = now() - interval '2 minutes' WHERE id=$1")
        .bind(b)
        .execute(&pool)
        .await
        .expect("backdate b");
    let n3 = enqueue_due_sources(&mut storage, &pool, 5)
        .await
        .expect("pass3");
    assert_eq!(n3, 2, "A (global 5) and B (own 1) are due; C (60) is not");

    // 4) C is only due once 60 min pass.
    sqlx::query("UPDATE sources SET last_fetched_at = now() - interval '61 minutes' WHERE id=$1")
        .bind(c)
        .execute(&pool)
        .await
        .expect("backdate c");
    let n4 = enqueue_due_sources(&mut storage, &pool, 5)
        .await
        .expect("pass4");
    assert_eq!(n4, 1, "only C should now be due");

    // Cleanup: ON DELETE CASCADE removes the dispatch rows too.
    sqlx::query("DELETE FROM sources WHERE id = ANY($1)")
        .bind([a, b, c].as_slice())
        .execute(&pool)
        .await
        .ok();
}

/// P1-04 (fault #1): a crash between the stamp and the push must NOT lose the
/// dispatch. The stamp and a durable dispatch row now commit together; a push to a
/// dead database leaves the row `pending` with a stable run_id, and the next pass
/// with a live queue re-pushes that SAME run_id (no new dispatch row is created).
#[tokio::test]
async fn enqueue_due_sources_commits_dispatch_on_push_failure() {
    let Some(pool) = setup().await else {
        return;
    };
    let Ok(jobs_dsn) = std::env::var("PHLOGO_TEST_JOBS_DSN") else {
        eprintln!("skip: PHLOGO_TEST_JOBS_DSN not set");
        return;
    };
    let jobs_pool = database::connect(&jobs_dsn).await.expect("jobs connect");
    let _ = apalis_sql::postgres::PostgresStorage::setup(&jobs_pool).await;
    let mut live_storage: apalis_sql::postgres::PostgresStorage<FetchJob> =
        apalis_sql::postgres::PostgresStorage::new(jobs_pool);

    // Short acquire timeout: a dead queue must fail fast, not after sqlx's 30 s
    // default (which multiplies by every other active source in a shared DB).
    let opts = sqlx::postgres::PgConnectOptions::from_str("postgres://phlogo:x@127.0.0.1:1/dead")
        .expect("dead dsn");
    let dead = sqlx::postgres::PgPoolOptions::new()
        .acquire_timeout(std::time::Duration::from_millis(200))
        .connect_lazy_with(opts);
    let mut dead_storage: apalis_sql::postgres::PostgresStorage<FetchJob> =
        apalis_sql::postgres::PostgresStorage::new(dead);

    let a = insert_source(&pool, None).await;
    let b = insert_source(&pool, None).await;

    let err = enqueue_due_sources(&mut dead_storage, &pool, 5).await;
    assert!(err.is_err(), "push to a dead DB must surface as an error");

    // The stamp is KEPT on purpose: it now records a committed dispatch, not a
    // successful push. The pending row is what guarantees recovery.
    let stamped: i64 = sqlx::query_scalar(
        "SELECT count(*) FROM sources WHERE id = ANY($1) AND last_fetched_at IS NOT NULL",
    )
    .bind([a, b].as_slice())
    .fetch_one(&pool)
    .await
    .expect("count");
    assert_eq!(stamped, 2, "a committed dispatch must keep the stamp");

    let mut rows: Vec<(Uuid, String)> = sqlx::query_as(
        "SELECT run_id, push_state FROM source_fetch_dispatches \
         WHERE source_id = ANY($1)",
    )
    .bind([a, b].as_slice())
    .fetch_all(&pool)
    .await
    .expect("dispatch rows");
    assert_eq!(rows.len(), 2, "one durable dispatch per claimed source");
    assert!(
        rows.iter().all(|(_, state)| state == "pending"),
        "a failed push must leave the row pending, not stranded as pushing"
    );
    rows.sort_by_key(|r| r.0);

    // Recovery with a live queue: no new dispatch rows, identical run_ids.
    let pushed = enqueue_due_sources(&mut live_storage, &pool, 5)
        .await
        .expect("recovery pass");
    assert!(pushed >= 2, "both stranded dispatches must be re-pushed");
    let mut after: Vec<(Uuid, String)> = sqlx::query_as(
        "SELECT run_id, push_state FROM source_fetch_dispatches \
         WHERE source_id = ANY($1)",
    )
    .bind([a, b].as_slice())
    .fetch_all(&pool)
    .await
    .expect("dispatch rows after recovery");
    after.sort_by_key(|r| r.0);
    assert_eq!(
        after.iter().map(|r| r.0).collect::<Vec<_>>(),
        rows.iter().map(|r| r.0).collect::<Vec<_>>(),
        "re-push must reuse the stable run_id"
    );
    assert!(
        after.iter().all(|(_, state)| state == "enqueued"),
        "recovered rows must be acknowledged"
    );

    sqlx::query("DELETE FROM sources WHERE id = ANY($1)")
        .bind([a, b].as_slice())
        .execute(&pool)
        .await
        .ok();
}

/// The global cadence is read from configs and clamped to >= 1.
#[tokio::test]
async fn load_fetch_interval_reads_config() {
    let Some(pool) = setup().await else {
        return;
    };
    // Default seeded value is 5.
    let d = worker::fetch_job::load_fetch_interval_minutes(&pool).await;
    assert!(d >= 1, "interval must be >= 1, got {d}");

    // Operator tweak is honoured.
    sqlx::query("UPDATE configs SET value='9' WHERE key='fetch_interval_minutes'")
        .execute(&pool)
        .await
        .ok();
    assert_eq!(
        worker::fetch_job::load_fetch_interval_minutes(&pool).await,
        9
    );
    // Garbage / zero falls back to the default 5 (clamped >= 1).
    sqlx::query("UPDATE configs SET value='0' WHERE key='fetch_interval_minutes'")
        .execute(&pool)
        .await
        .ok();
    assert!(worker::fetch_job::load_fetch_interval_minutes(&pool).await >= 1);
    // Restore the seeded default.
    sqlx::query("UPDATE configs SET value='5' WHERE key='fetch_interval_minutes'")
        .execute(&pool)
        .await
        .ok();
}
