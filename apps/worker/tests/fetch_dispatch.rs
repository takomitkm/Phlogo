//! P1-04 acceptance tests for recoverable fetch dispatch (migration 0018).
//!
//! Requires DATABASE_URL + PHLOGO_TEST_JOBS_DSN (two disposable databases); skipped
//! otherwise. Every scenario here is a crash/fault boundary, not a happy-path repeat.
use std::str::FromStr;

use sqlx::PgPool;
use uuid::Uuid;
use worker::fetch_job::{
    dispatch_pending, enqueue_due_sources, enqueue_for_active_sources, FetchJob,
};
use worker::fetch_loop::{run_fetch_once, RunOutcome};

async fn setup() -> Option<PgPool> {
    let dsn = std::env::var("DATABASE_URL").ok()?;
    let pool = database::connect(&dsn).await.expect("connect");
    database::migrate(&pool).await.expect("migrate");
    Some(pool)
}

fn require_jobs_dsn() -> Option<String> {
    match std::env::var("PHLOGO_TEST_JOBS_DSN") {
        Ok(d) => Some(d),
        Err(_) => {
            eprintln!("skip: PHLOGO_TEST_JOBS_DSN not set (refusing to use the business DB)");
            None
        }
    }
}

async fn jobs_storage(dsn: &str) -> apalis_sql::postgres::PostgresStorage<FetchJob> {
    let jobs_pool = database::connect(dsn).await.expect("jobs connect");
    let _ = apalis_sql::postgres::PostgresStorage::setup(&jobs_pool).await;
    apalis_sql::postgres::PostgresStorage::new(jobs_pool)
}

/// A content source needs no HTTP server; unique servers make node identities unique.
async fn insert_source(pool: &PgPool, servers: &[&str]) -> Uuid {
    let id = Uuid::new_v4();
    let tag = Uuid::new_v4().simple();
    let body = servers
        .iter()
        .enumerate()
        .map(|(i, server)| {
            format!(
                "  - name: \"p{i}-{tag}\"\n    type: trojan\n    server: {server}\n    port: 443\n    password: \"pw\"\n"
            )
        })
        .collect::<String>();
    let content = format!("proxies:\n{body}");
    sqlx::query(
        "INSERT INTO sources (id,\"type\",identifier,info,content,status,ignore_dead,\
         fetch_policy,created_at,updated_at) \
         VALUES ($1,'content',$2,'t',$3,'active',false,'replace',now(),now())",
    )
    .bind(id)
    .bind(format!("dispatch-{id}"))
    .bind(content)
    .execute(pool)
    .await
    .expect("insert source");
    id
}

async fn cleanup(pool: &PgPool, source_id: Uuid, servers: &[&str]) {
    sqlx::query("DELETE FROM sources WHERE id=$1")
        .bind(source_id)
        .execute(pool)
        .await
        .ok();
    if !servers.is_empty() {
        sqlx::query("DELETE FROM nodes WHERE server = ANY($1)")
            .bind(servers)
            .execute(pool)
            .await
            .ok();
    }
}

#[derive(Debug, sqlx::FromRow)]
struct DispatchRow {
    run_id: Uuid,
    push_state: String,
    attempts: i32,
    dispatch_kind: String,
}

async fn dispatches(pool: &PgPool, source_id: Uuid) -> Vec<DispatchRow> {
    sqlx::query_as(
        "SELECT run_id, push_state, attempts, dispatch_kind \
         FROM source_fetch_dispatches WHERE source_id=$1",
    )
    .bind(source_id)
    .fetch_all(pool)
    .await
    .expect("dispatch rows")
}

async fn jobs_for(dsn: &str, source_id: Uuid) -> Vec<FetchJob> {
    let db = database::connect(dsn).await.expect("jobs db");
    let rows: Vec<serde_json::Value> = sqlx::query_scalar("SELECT job FROM apalis.jobs")
        .fetch_all(&db)
        .await
        .expect("jobs");
    rows.into_iter()
        .filter_map(|v| serde_json::from_value(v).ok())
        .filter(|j: &FetchJob| j.source_id == source_id)
        .collect()
}

/// Fault #2 (push ok, crash before ack): the row stays `pushing` with an expired
/// deadline. The next pass re-pushes the SAME run_id (at-least-once) without creating
/// a second dispatch record.
#[tokio::test]
async fn crash_after_push_before_ack_repushes_same_run_id() {
    let Some(pool) = setup().await else {
        return;
    };
    let Some(jobs_dsn) = require_jobs_dsn() else {
        return;
    };
    let mut storage = jobs_storage(&jobs_dsn).await;
    let s1 = format!("card04-ack-a-{}.example", Uuid::new_v4().simple());
    let source = insert_source(&pool, &[&s1]).await;
    // Already stamped: no new periodic dispatch, only recovery of the stranded row.
    sqlx::query("UPDATE sources SET last_fetched_at=now() WHERE id=$1")
        .bind(source)
        .execute(&pool)
        .await
        .expect("stamp");
    let run_id = Uuid::new_v4();
    sqlx::query(
        "INSERT INTO source_fetch_dispatches \
            (run_id,source_id,dispatch_kind,push_state,attempts,visible_at,enqueued_at) \
         VALUES ($1,$2,'periodic','pushing',1,now()-interval '5 seconds',NULL)",
    )
    .bind(run_id)
    .bind(source)
    .execute(&pool)
    .await
    .expect("stranded row");

    let pushed = enqueue_due_sources(&mut storage, &pool, 5)
        .await
        .expect("recovery pass");
    assert!(pushed >= 1, "the stranded row must be re-pushed");
    let rows = dispatches(&pool, source).await;
    assert_eq!(rows.len(), 1, "recovery must not create a second dispatch");
    assert_eq!(rows[0].run_id, run_id, "the run_id must be stable");
    assert_eq!(rows[0].push_state, "enqueued");
    let jobs = jobs_for(&jobs_dsn, source).await;
    assert!(!jobs.is_empty(), "a job must actually reach the queue");
    assert!(
        jobs.iter().all(|j| j.run_id == run_id),
        "every re-delivery carries the same run_id"
    );

    cleanup(&pool, source, &[&s1]).await;
}

/// Fault #3: two schedulers tick on the same due source simultaneously. Exactly one
/// durable dispatch record is created, and every queued job for the source carries
/// that one run_id. A duplicate push is tolerated (at-least-once) but a second
/// logical dispatch is not.
#[tokio::test]
async fn concurrent_schedulers_create_one_dispatch() {
    let Some(pool) = setup().await else {
        return;
    };
    let Some(jobs_dsn) = require_jobs_dsn() else {
        return;
    };
    let s1 = format!("card04-race-{}.example", Uuid::new_v4().simple());
    let source = insert_source(&pool, &[&s1]).await;

    const RACERS: usize = 6;
    let barrier = std::sync::Arc::new(tokio::sync::Barrier::new(RACERS));
    let dsn = jobs_dsn.clone();
    let mut handles = Vec::with_capacity(RACERS);
    for _ in 0..RACERS {
        let dsn = dsn.clone();
        let barrier = barrier.clone();
        handles.push(tokio::spawn(async move {
            let p = database::connect(&std::env::var("DATABASE_URL").expect("DATABASE_URL"))
                .await
                .expect("racer pool");
            let mut st = jobs_storage(&dsn).await;
            barrier.wait().await;
            enqueue_due_sources(&mut st, &p, 5).await
        }));
    }
    // A transient push error must not be silently ignored; a stable DB/queue is
    // expected here, so every racer should report success (including 0 pushes).
    for h in handles {
        h.await.expect("racer").expect("racer pass");
    }

    let rows = dispatches(&pool, source).await;
    assert_eq!(
        rows.len(),
        1,
        "racing schedulers must produce one durable dispatch, got {}",
        rows.len()
    );
    let jobs = jobs_for(&jobs_dsn, source).await;
    assert!(!jobs.is_empty(), "the winning scheduler must push a job");
    assert!(
        jobs.iter().all(|j| j.run_id == rows[0].run_id),
        "no racer may push a different run_id for this source"
    );

    cleanup(&pool, source, &[&s1]).await;
}

/// Fault #4: the same job delivered twice applies the reconciliation once. The
/// second delivery sees the committed completion marker for that run_id and is a
/// no-op, so no second run row and no extra mapping churn is created.
#[tokio::test]
async fn redelivered_job_applies_once() {
    let Some(pool) = setup().await else {
        return;
    };
    let s1 = format!("card04-twice-a-{}.example", Uuid::new_v4().simple());
    let s2 = format!("card04-twice-b-{}.example", Uuid::new_v4().simple());
    let source = insert_source(&pool, &[&s1, &s2]).await;
    let job = FetchJob {
        source_id: source,
        run_id: Uuid::new_v4(),
    };

    assert_eq!(
        run_fetch_once(&pool, job.clone()).await.expect("first"),
        RunOutcome::Applied
    );
    let mapped: i64 = sqlx::query_scalar("SELECT count(*) FROM node_sources WHERE source_id=$1")
        .bind(source)
        .fetch_one(&pool)
        .await
        .expect("count");
    assert_eq!(mapped, 2, "both nodes must be linked by the first delivery");

    assert_eq!(
        run_fetch_once(&pool, job.clone()).await.expect("second"),
        RunOutcome::Skipped,
        "a redelivery of a finished run must be a no-op"
    );
    let runs: i64 = sqlx::query_scalar("SELECT count(*) FROM source_fetch_runs WHERE id=$1")
        .bind(job.run_id)
        .fetch_one(&pool)
        .await
        .expect("run count");
    assert_eq!(
        runs, 1,
        "one run_id must have exactly one completion marker"
    );
    let mapped2: i64 = sqlx::query_scalar("SELECT count(*) FROM node_sources WHERE source_id=$1")
        .bind(source)
        .fetch_one(&pool)
        .await
        .expect("count");
    assert_eq!(mapped2, mapped, "redelivery must not change the mappings");

    cleanup(&pool, source, &[&s1, &s2]).await;
}

/// Fault #5: a reconciliation write failure must roll back the whole replace, keep
/// the OLD node associations, and commit no completion marker. A retry of the same
/// run_id then applies exactly once. Failure is injected at the completion marker
/// with a temporary trigger, i.e. AFTER the mapping deletion has run inside the tx.
#[tokio::test]
async fn reconciliation_failure_keeps_old_mappings_and_retry_applies_once() {
    let Some(pool) = setup().await else {
        return;
    };
    let old = format!("card04-old-{}.example", Uuid::new_v4().simple());
    let new = format!("card04-new-{}.example", Uuid::new_v4().simple());
    let source = insert_source(&pool, &[&old]).await;
    let first = FetchJob {
        source_id: source,
        run_id: Uuid::new_v4(),
    };
    assert_eq!(
        run_fetch_once(&pool, first.clone()).await.expect("seed"),
        RunOutcome::Applied
    );
    let old_node: Uuid = sqlx::query_scalar("SELECT id FROM nodes WHERE server=$1")
        .bind(old.as_str())
        .fetch_one(&pool)
        .await
        .expect("old node");

    // Swap the subscription contents so the next run would replace the mapping.
    let tag = Uuid::new_v4().simple();
    let content = format!(
        "proxies:\n  - name: \"n-{tag}\"\n    type: trojan\n    server: {new}\n    port: 443\n    password: \"pw\"\n"
    );
    sqlx::query("UPDATE sources SET content=$2 WHERE id=$1")
        .bind(source)
        .bind(content)
        .execute(&pool)
        .await
        .expect("swap content");

    sqlx::query(
        "CREATE OR REPLACE FUNCTION card04_fail_finish() RETURNS trigger \
         LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'card04 injected completion failure'; END; $$",
    )
    .execute(&pool)
    .await
    .expect("injection function");
    sqlx::query(
        "CREATE TRIGGER card04_fail_finish_trg BEFORE UPDATE OF status ON source_fetch_runs \
         FOR EACH ROW WHEN (NEW.status IN ('finished','failed')) \
         EXECUTE FUNCTION card04_fail_finish()",
    )
    .execute(&pool)
    .await
    .expect("injection trigger");

    let retry = FetchJob {
        source_id: source,
        run_id: Uuid::new_v4(),
    };
    let failed = run_fetch_once(&pool, retry.clone()).await;
    // Drop the fault BEFORE asserting, so a failed assert cannot poison later tests.
    sqlx::query("DROP TRIGGER IF EXISTS card04_fail_finish_trg ON source_fetch_runs")
        .execute(&pool)
        .await
        .expect("drop trigger");
    sqlx::query("DROP FUNCTION IF EXISTS card04_fail_finish()")
        .execute(&pool)
        .await
        .expect("drop function");
    assert!(
        failed.is_err(),
        "the DB fault must surface, not be swallowed"
    );

    let runs: i64 = sqlx::query_scalar("SELECT count(*) FROM source_fetch_runs WHERE id=$1")
        .bind(retry.run_id)
        .fetch_one(&pool)
        .await
        .expect("run count");
    assert_eq!(
        runs, 0,
        "a failed run must not commit its completion marker"
    );
    let still_linked: i64 =
        sqlx::query_scalar("SELECT count(*) FROM node_sources WHERE source_id=$1 AND node_id=$2")
            .bind(source)
            .bind(old_node)
            .fetch_one(&pool)
            .await
            .expect("old mapping");
    assert_eq!(
        still_linked, 1,
        "a failed replace must not lose the old node association"
    );

    // Same run_id on the next delivery: exactly one result, old mapping replaced.
    assert_eq!(
        run_fetch_once(&pool, retry.clone()).await.expect("retry"),
        RunOutcome::Applied
    );
    let runs: i64 = sqlx::query_scalar("SELECT count(*) FROM source_fetch_runs WHERE id=$1")
        .bind(retry.run_id)
        .fetch_one(&pool)
        .await
        .expect("run count");
    assert_eq!(runs, 1, "the retry must commit exactly one marker");
    let old_left: i64 =
        sqlx::query_scalar("SELECT count(*) FROM node_sources WHERE source_id=$1 AND node_id=$2")
            .bind(source)
            .bind(old_node)
            .fetch_one(&pool)
            .await
            .expect("old mapping");
    assert_eq!(
        old_left, 0,
        "the successful replace must remove the old mapping"
    );

    cleanup(&pool, source, &[&old, &new]).await;
}

/// Manual semantics: fire immediately even when the periodic stamp says "not due",
/// and do not change `last_fetched_at`. The manual row uses the same dispatch table.
#[tokio::test]
async fn manual_trigger_ignores_the_period() {
    let Some(pool) = setup().await else {
        return;
    };
    let Some(jobs_dsn) = require_jobs_dsn() else {
        return;
    };
    let mut storage = jobs_storage(&jobs_dsn).await;
    let s1 = format!("card04-manual-{}.example", Uuid::new_v4().simple());
    let source = insert_source(&pool, &[&s1]).await;
    sqlx::query("UPDATE sources SET last_fetched_at=now() WHERE id=$1")
        .bind(source)
        .execute(&pool)
        .await
        .expect("fresh stamp");
    let before: chrono::DateTime<chrono::Utc> =
        sqlx::query_scalar("SELECT last_fetched_at FROM sources WHERE id=$1")
            .bind(source)
            .fetch_one(&pool)
            .await
            .expect("stamp");

    enqueue_for_active_sources(&mut storage, &pool)
        .await
        .expect("manual pass");
    let rows = dispatches(&pool, source).await;
    assert_eq!(rows.len(), 1);
    assert_eq!(rows[0].dispatch_kind, "manual");
    let jobs = jobs_for(&jobs_dsn, source).await;
    assert!(!jobs.is_empty(), "a manual trigger must push immediately");
    let after: chrono::DateTime<chrono::Utc> =
        sqlx::query_scalar("SELECT last_fetched_at FROM sources WHERE id=$1")
            .bind(source)
            .fetch_one(&pool)
            .await
            .expect("stamp");
    assert_eq!(before, after, "manual dispatch must not restamp the source");

    cleanup(&pool, source, &[&s1]).await;
}

/// Bounded retries: a queue outage increments `attempts` per pass and parks the row
/// as `exhausted` after DISPATCH_MAX_ATTEMPTS; no unbounded re-push loop is possible.
#[tokio::test]
async fn push_retries_are_bounded() {
    let Some(pool) = setup().await else {
        return;
    };
    let s1 = format!("card04-bound-{}.example", Uuid::new_v4().simple());
    let source = insert_source(&pool, &[&s1]).await;
    sqlx::query("UPDATE sources SET last_fetched_at=now() WHERE id=$1")
        .bind(source)
        .execute(&pool)
        .await
        .expect("stamp");
    // A single dispatch row for OUR source only: other active sources in a shared
    // DB must not turn this test into a fan-out. The dead pool has a short acquire
    // timeout so each failed push is fast instead of sqlx's 30 s default.
    sqlx::query(
        "INSERT INTO source_fetch_dispatches (run_id,source_id,dispatch_kind) \
         VALUES ($1,$2,'manual')",
    )
    .bind(Uuid::new_v4())
    .bind(source)
    .execute(&pool)
    .await
    .expect("dispatch row");
    let opts = sqlx::postgres::PgConnectOptions::from_str("postgres://phlogo:x@127.0.0.1:1/dead")
        .expect("dead dsn");
    let dead = sqlx::postgres::PgPoolOptions::new()
        .acquire_timeout(std::time::Duration::from_millis(200))
        .connect_lazy_with(opts);
    let mut dead_storage: apalis_sql::postgres::PostgresStorage<FetchJob> =
        apalis_sql::postgres::PostgresStorage::new(dead);

    for _ in 0..worker::fetch_job::DISPATCH_MAX_ATTEMPTS {
        dispatch_pending(&mut dead_storage, &pool)
            .await
            .expect_err("dead queue");
    }
    let rows = dispatches(&pool, source).await;
    assert_eq!(rows.len(), 1);
    assert_eq!(
        rows[0].attempts,
        worker::fetch_job::DISPATCH_MAX_ATTEMPTS,
        "attempts must count every failed push"
    );
    assert_eq!(rows[0].push_state, "exhausted", "retries must be bounded");
    // Other sources in a shared DB may still have pending rows; only OUR row must
    // stay untouched once it is exhausted.
    let _ = dispatch_pending(&mut dead_storage, &pool).await;
    let rows = dispatches(&pool, source).await;
    assert_eq!(rows[0].attempts, worker::fetch_job::DISPATCH_MAX_ATTEMPTS);

    cleanup(&pool, source, &[&s1]).await;
}
