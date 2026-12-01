//! FetchJob: the real P2 closed loop — pull a source's subscription, parse, fingerprint,
//! reconcile. Previously implemented piecewise (crates/fetch, vproxy-adapter, registry)
//! but never invoked; this job is the missing orchestration.
//!
//! P1-04: dispatch is now durable. `enqueue_due_sources` first commits a
//! `source_fetch_dispatches` row (carrying a stable `run_id`) together with the
//! `last_fetched_at` stamp, then pushes the job. A crash between those steps is
//! recovered by scanning the dispatch table; it never loses a dispatch.
use apalis::prelude::Data;
use serde::{Deserialize, Serialize};
use sqlx::PgPool;
use uuid::Uuid;

pub use crate::fetch_loop::{run_fetch_once, RunOutcome, APPLY_ATTEMPTS};

/// Maximum number of times ONE dispatch row may be handed to the queue.
/// This is a bound, not a guarantee: `push_state='exhausted'` is operator-visible.
pub const DISPATCH_MAX_ATTEMPTS: i32 = 3;
/// A 'pushing' row becomes claimable again after this long (crashed pusher).
pub const DISPATCH_VISIBILITY_SECS: i64 = 60;
/// An 'enqueued' row with no terminal run row after this long is re-dispatched.
/// Apalis already re-enqueues orphaned jobs; this covers a job consumed and failed
/// without ever applying its run. Re-delivery is safe: the run_id fence is atomic.
pub const UNFINISHED_RUN_AFTER_SECS: i64 = 600;
/// Upper bound of dispatch rows claimed per scheduling pass.
const DISPATCH_BATCH_LIMIT: i64 = 500;

#[derive(Debug, Serialize, Deserialize, Clone)]
pub struct FetchJob {
    pub source_id: Uuid,
    /// Durable idempotency key for one logical fetch attempt. Created with the
    /// dispatch row, reused on every re-push, and also used as `source_fetch_runs.id`.
    pub run_id: Uuid,
}

#[derive(Debug, Clone, Copy, sqlx::FromRow)]
struct PushClaim {
    run_id: Uuid,
    source_id: Uuid,
    attempts: i32,
}

/// Apalis handler: return `Err` on infrastructure failure so the delivery is visible
/// as failed instead of being silently logged as success. Business outcomes (a failed
/// fetch or parse) are recorded as a run row and are `Ok`.
pub async fn handle_fetch(job: FetchJob, pool: Data<PgPool>) -> anyhow::Result<()> {
    let pool: &PgPool = &pool;
    run_fetch_once(pool, job).await.map(|_| ())
}

/// Backwards-compatible wrapper used by existing integration tests: log failures,
/// never panic. The queue-facing handler above propagates them instead.
pub async fn run_fetch(pool: &PgPool, job: FetchJob) {
    match run_fetch_once(pool, job).await {
        Ok(outcome) => tracing::debug!(?outcome, "fetch run finished"),
        Err(e) => tracing::error!(error = %e, "fetch run failed"),
    }
}

/// Atomically claim dispatch rows that need a push: newly pending, a crashed pusher
/// whose visibility deadline passed, or an enqueued job that never produced a run.
///
/// One statement decides the winner; `FOR UPDATE SKIP LOCKED` lets several schedulers
/// work different rows without ever double-claiming one. `attempts` is incremented by
/// the claim and returned as a fencing token for the later state transitions.
async fn claim_push_batch(pool: &PgPool, limit: i64) -> sqlx::Result<Vec<PushClaim>> {
    let owner = Uuid::new_v4();
    sqlx::query_as(
        "UPDATE source_fetch_dispatches AS d \
            SET push_state='pushing', attempts=d.attempts+1, claimed_by=$4, \
                visible_at=now() + make_interval(secs=>$5), updated_at=now() \
          WHERE d.run_id IN ( \
              SELECT p.run_id FROM source_fetch_dispatches AS p \
               WHERE (p.push_state='pending' AND p.attempts < $1) \
                  OR (p.push_state='pushing' AND p.visible_at < now() \
                      AND p.attempts < $1) \
                  OR (p.push_state='enqueued' AND p.attempts < $1 \
                      AND p.enqueued_at < now() - make_interval(secs=>$3) \
                      AND NOT EXISTS (SELECT 1 FROM source_fetch_runs r \
                                       WHERE r.id=p.run_id)) \
               ORDER BY p.created_at, p.run_id \
               LIMIT $2 FOR UPDATE SKIP LOCKED) \
          RETURNING d.run_id, d.source_id, d.attempts",
    )
    .bind(DISPATCH_MAX_ATTEMPTS)
    .bind(limit)
    .bind(UNFINISHED_RUN_AFTER_SECS)
    .bind(owner)
    .bind(DISPATCH_VISIBILITY_SECS)
    .fetch_all(pool)
    .await
}

/// Fenced success transition. A late/superseded pusher cannot overwrite a row whose
/// attempt counter moved on (its update simply matches zero rows).
async fn mark_enqueued(pool: &PgPool, claim: PushClaim) -> sqlx::Result<()> {
    let applied = sqlx::query(
        "UPDATE source_fetch_dispatches \
            SET push_state='enqueued', enqueued_at=now(), visible_at=NULL, \
                claimed_by=NULL, last_error=NULL, updated_at=now() \
          WHERE run_id=$1 AND push_state='pushing' AND attempts=$2",
    )
    .bind(claim.run_id)
    .bind(claim.attempts)
    .execute(pool)
    .await?
    .rows_affected()
        > 0;
    if !applied {
        tracing::warn!(
            run_id = %claim.run_id,
            "push acknowledgement was superseded (at-least-once window); row not changed"
        );
    }
    Ok(())
}

/// Fenced failure transition: retry with a bounded counter, or park the row as
/// `exhausted` once the bound is reached. Never leaves a live visibility deadline,
/// so the next pass can retry a non-exhausted row immediately.
async fn mark_push_failed(pool: &PgPool, claim: PushClaim, error: &str) -> sqlx::Result<()> {
    let detail: String = error.chars().take(1000).collect();
    sqlx::query(
        "UPDATE source_fetch_dispatches \
            SET push_state = CASE WHEN $3 >= $4 THEN 'exhausted' ELSE 'pending' END, \
                visible_at=NULL, claimed_by=NULL, last_error=LEFT($5,1000), \
                updated_at=now() \
          WHERE run_id=$1 AND push_state='pushing' AND attempts=$2",
    )
    .bind(claim.run_id)
    .bind(claim.attempts)
    .bind(claim.attempts)
    .bind(DISPATCH_MAX_ATTEMPTS)
    .bind(detail)
    .execute(pool)
    .await?;
    Ok(())
}

/// Push every claimable dispatch row, using the row's STABLE run_id. Called by both
/// the periodic scheduler and the manual trigger, so both recover stranded rows.
///
/// A push failure does not abort the batch: other rows still get their job, and the
/// failed one stays `pending` for the next pass. The aggregate error is returned to
/// the caller for logging (state transitions themselves always propagate).
pub async fn dispatch_pending(
    storage: &mut apalis_sql::postgres::PostgresStorage<FetchJob>,
    pool: &PgPool,
) -> anyhow::Result<usize> {
    use apalis::prelude::Storage as _;
    let claims = claim_push_batch(pool, DISPATCH_BATCH_LIMIT).await?;
    let mut pushed = 0usize;
    let mut failed = Vec::new();
    for claim in claims {
        match storage
            .push(FetchJob {
                source_id: claim.source_id,
                run_id: claim.run_id,
            })
            .await
        {
            Ok(_) => {
                mark_enqueued(pool, claim).await?;
                pushed += 1;
            }
            Err(e) => {
                let shown = e.to_string();
                mark_push_failed(pool, claim, &shown).await?;
                failed.push(format!("{}: {}", claim.run_id, shown));
            }
        }
    }
    if failed.is_empty() {
        Ok(pushed)
    } else {
        Err(anyhow::anyhow!(
            "push fetch job ({} failed): {}",
            failed.len(),
            failed.join("; ")
        ))
    }
}

/// Create dispatch rows for active sources, in ONE business-DB transaction.
/// `last_fetched_at` is deliberately NOT touched here: the manual trigger must fire
/// immediately and unconditionally, regardless of the period.
async fn create_dispatches(pool: &PgPool, ids: &[Uuid], kind: &str) -> sqlx::Result<usize> {
    if ids.is_empty() {
        return Ok(0);
    }
    let mut tx = pool.begin().await?;
    for &id in ids {
        sqlx::query(
            "INSERT INTO source_fetch_dispatches (run_id,source_id,dispatch_kind) \
             VALUES ($1,$2,$3) ON CONFLICT (run_id) DO NOTHING",
        )
        .bind(Uuid::new_v4())
        .bind(id)
        .bind(kind)
        .execute(&mut *tx)
        .await?;
    }
    tx.commit().await?;
    Ok(ids.len())
}

/// API-facing manual trigger: enqueue for ALL active sources, no period check.
/// Uses the same durable dispatch + bounded-retry path as the periodic trigger.
pub async fn enqueue_for_active_sources(
    storage: &mut apalis_sql::postgres::PostgresStorage<FetchJob>,
    pool: &PgPool,
) -> anyhow::Result<usize> {
    let ids: Vec<Uuid> =
        sqlx::query_scalar("SELECT id FROM sources WHERE status='active' ORDER BY created_at")
            .fetch_all(pool)
            .await?;
    let created = create_dispatches(pool, &ids, "manual").await?;
    let pushed = dispatch_pending(storage, pool).await?;
    tracing::info!(created, pushed, "manual fetch trigger dispatched");
    Ok(pushed)
}

/// API-facing trigger: connect to the jobs DSN and enqueue for all active sources.
pub async fn trigger_fetch_batch(jobs_dsn: &str, pool: &PgPool) -> anyhow::Result<usize> {
    let jobs_pool = database::connect_lazy(jobs_dsn)?;
    let mut storage: apalis_sql::postgres::PostgresStorage<FetchJob> =
        apalis_sql::postgres::PostgresStorage::new(jobs_pool);
    enqueue_for_active_sources(&mut storage, pool).await
}

/// Global fetch cadence in minutes from `configs.fetch_interval_minutes` (default 5,
/// clamped to >= 1). Read fresh each scheduler tick so an operator edit takes effect
/// within one tick, without a worker restart.
pub async fn load_fetch_interval_minutes(pool: &PgPool) -> i64 {
    let v: Option<String> =
        sqlx::query_scalar("SELECT value FROM configs WHERE key='fetch_interval_minutes'")
            .fetch_optional(pool)
            .await
            .ok()
            .flatten();
    v.and_then(|s| s.trim().parse::<i64>().ok())
        .filter(|n| *n > 0)
        .unwrap_or(5)
        .max(1)
}

/// Claim every due source by stamping `last_fetched_at` AND inserting its durable
/// dispatch row in ONE transaction. A crash before the queue push therefore leaves a
/// pending dispatch (recoverable), never a stamped-but-lost source.
///
/// `last_fetched_at` keeps its 0017 meaning: when the scheduler last DISPATCHED a
/// fetch. It is not a push/finish timestamp, and a manual trigger does not change it.
async fn claim_due_sources(pool: &PgPool, global_interval_minutes: i64) -> sqlx::Result<usize> {
    let global: i32 = global_interval_minutes.clamp(1, 525_600) as i32;
    let mut tx = pool.begin().await?;
    let ids: Vec<Uuid> = sqlx::query_scalar(
        "UPDATE sources SET last_fetched_at = now() \
          WHERE status='active' \
            AND (last_fetched_at IS NULL \
                 OR now() - last_fetched_at >= \
                    make_interval(mins => COALESCE(NULLIF(GREATEST(interval_minutes, 0), 0), $1))) \
          RETURNING id",
    )
    .bind(global)
    .fetch_all(&mut *tx)
    .await?;
    create_dispatches_in(&mut tx, &ids, "periodic").await?;
    let n = ids.len();
    tx.commit().await?;
    Ok(n)
}

/// Transaction-scoped variant of [`create_dispatches`].
async fn create_dispatches_in(
    tx: &mut sqlx::PgConnection,
    ids: &[Uuid],
    kind: &str,
) -> sqlx::Result<()> {
    for &id in ids {
        sqlx::query(
            "INSERT INTO source_fetch_dispatches (run_id,source_id,dispatch_kind) \
             VALUES ($1,$2,$3) ON CONFLICT (run_id) DO NOTHING",
        )
        .bind(Uuid::new_v4())
        .bind(id)
        .bind(kind)
        .execute(&mut *tx)
        .await?;
    }
    Ok(())
}

/// Periodic fetch dispatch (migration 0017 cadence + 0018 recovery).
///
/// Returns the number of jobs pushed by this pass. Sources claimed here are stamped
/// even when the push fails — the pending dispatch row is the recovery promise.
pub async fn enqueue_due_sources(
    storage: &mut apalis_sql::postgres::PostgresStorage<FetchJob>,
    pool: &PgPool,
    global_interval_minutes: i64,
) -> anyhow::Result<usize> {
    let created = claim_due_sources(pool, global_interval_minutes).await?;
    let pushed = dispatch_pending(storage, pool).await?;
    if created > 0 || pushed > 0 {
        tracing::info!(created, pushed, "fetch dispatch pass complete");
    }
    Ok(pushed)
}
