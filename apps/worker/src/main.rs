//! phlogo worker binary: Apalis PG storage + Fetch/Check workers + periodic jobs.
//! Apalis storage lives in its own `phlogo_jobs` database (official apalis migrations);
//! business tables (incl. `check_runs`) stay in the main database.
//!
//! A DSN carries the database password, so no startup event and no startup failure
//! may quote one. `startup_failure` scrubs the connection string out of the error
//! text before it reaches the log or the process exit message.
use std::time::Duration;

use apalis::prelude::*;
use apalis_sql::postgres::PostgresStorage;
use sqlx::PgPool;

use worker::{handle_check, handle_fetch, CheckJob, FetchJob};

/// Report a startup failure without leaking the connection string.
///
/// `err` is a `Display` so any driver error can be passed as-is (sqlx, figment,
/// anyhow). Its message is scrubbed before it is logged or returned: the failure
/// CLASS stays readable ("connection refused", "password authentication failed",
/// "database ... does not exist") while the DSN and its password do not.
fn startup_failure(stage: &str, dsn: &str, err: &dyn std::fmt::Display) -> anyhow::Error {
    let detail = observability::redact::redact_dsn_in_text(&format!("{err}"), dsn);
    tracing::error!(stage, error = %detail, "worker startup failed");
    anyhow::anyhow!(detail)
}

#[tokio::main]
async fn main() -> anyhow::Result<()> {
    observability::init("phlogo-gnosis-worker");
    let cfg = match app_config::Config::load(None) {
        Ok(c) => c,
        Err(e) => return Err(startup_failure("config", "", &e)),
    };

    // M1: node payloads are sealed at rest. A configured key must be valid — an
    // invalid `PHLOGO_PAYLOAD_KEY` is a hard error, never a silent ephemeral fallback.
    match payload_crypto::init_from_env() {
        Ok(true) => tracing::info!("payload key loaded from PHLOGO_PAYLOAD_KEY"),
        Ok(false) => tracing::warn!(
            "PHLOGO_PAYLOAD_KEY not set: using an ephemeral key; stored payloads will \
             not be readable after a restart"
        ),
        Err(e) => return Err(anyhow::anyhow!("PHLOGO_PAYLOAD_KEY invalid: {e}")),
    }

    let pool: PgPool = match database::connect(&cfg.database.dsn).await {
        Ok(p) => p,
        Err(e) => return Err(startup_failure("database.connect", &cfg.database.dsn, &e)),
    };
    if let Err(e) = database::migrate(&pool).await {
        return Err(startup_failure("database.migrate", &cfg.database.dsn, &e));
    }

    let jobs_dsn = worker::jobs_dsn(&cfg);
    let jobs_pool: PgPool = match database::connect(&jobs_dsn).await {
        Ok(p) => p,
        Err(e) => return Err(startup_failure("jobs.connect", &jobs_dsn, &e)),
    };
    let check_storage: PostgresStorage<CheckJob> = worker::jobs_storage(jobs_pool.clone());
    let fetch_storage: PostgresStorage<FetchJob> = PostgresStorage::new(jobs_pool.clone());
    if let Err(e) = PostgresStorage::setup(&jobs_pool).await {
        return Err(startup_failure("jobs.migrate", &jobs_dsn, &e));
    }

    // P1: fingerprint v2 migration — rebuild legacy (v1) node identity hashes so a
    // re-fetch of the same node does not create a duplicate. Idempotent and
    // interruption-safe; skip with PHLOGO_FINGERPRINT_V2_REBUILD=0.
    if std::env::var("PHLOGO_FINGERPRINT_V2_REBUILD").as_deref() != Ok("0") {
        match worker::fingerprint_v2::rebuild_fingerprint_v2(&pool).await {
            Ok(r) => tracing::info!(
                scanned = r.scanned,
                rebuilt = r.rebuilt,
                skipped_no_payload = r.skipped_no_payload,
                skipped_unparseable = r.skipped_unparseable,
                skipped_collision = r.skipped_collision,
                errors = r.errors,
                "fingerprint v2 rebuild complete"
            ),
            Err(e) => {
                // Non-fatal: the rebuild is idempotent, so a failure can be re-run on
                // the next worker start without losing data.
                tracing::warn!(error = %e, "fingerprint v2 rebuild failed; will retry next start");
            }
        }
    }

    // Periodic scheduling: batch-enqueue fetches for active sources, run one lifecycle
    // cleanup tick and one check-scheduling pass — all on fixed intervals (plan §2.1).
    // First-tick behavior is EXPLICIT: `interval_at(now + period)` (M3 ruling) so a
    // worker restart does not immediately re-run every scheduler pass; the next tick
    // happens one full period after startup.
    let cleanup_secs = lifecycle::cleanup_interval_minutes(&pool)
        .await
        .unwrap_or(30)
        .max(1) as u64
        * 60;
    let check_cfg =
        worker::load_check_schedule_config(&pool)
            .await
            .unwrap_or(worker::CheckScheduleConfig {
                interval_minutes: 30,
                batch_size: 50,
            });
    let check_secs = check_cfg.interval_minutes.max(1) as u64 * 60;
    let sched_pool = pool.clone();
    let mut sched_fetch = fetch_storage.clone();
    let mut sched_check = check_storage.clone();
    tokio::spawn(async move {
        let now = tokio::time::Instant::now();
        // All three start one full period AFTER startup (no immediate-fire first tick).
        // Fetch cadence is per-source (migration 0017): tick every 60 s and let
        // `enqueue_due_sources` decide which sources are due, using each source's
        // `interval_minutes` or the global `fetch_interval_minutes` (default 5 min).
        // The tick is a fixed 60 s so the smallest useful cadence is 1 minute, while
        // the default behaviour is unchanged (~every 5 min).
        let mut fetch_tick =
            tokio::time::interval_at(now + Duration::from_secs(60), Duration::from_secs(60));
        let mut cleanup_tick = tokio::time::interval_at(
            now + Duration::from_secs(cleanup_secs),
            Duration::from_secs(cleanup_secs),
        );
        // M3.1-2 fix #1: the check timer is anchored to GLOBAL UTC boundaries, not to
        // this process's startup instant. First tick = the first boundary at or after
        // startup + interval (the "at least one full period" ruling), so workers started
        // minutes apart share the same boundary sequence and race on the SAME slot
        // label; the dedup row then resolves the race. The label comes from the
        // PLANNED boundary, never from a delayed execution's Utc::now().
        let startup = chrono::Utc::now();
        let (mut planned_at, first_label) = worker::check_job::next_boundary_after(
            startup + chrono::Duration::seconds(check_secs as i64),
            check_cfg.interval_minutes,
        );
        let wait_secs = (planned_at - startup).num_seconds().max(1) as u64;
        let mut check_tick = tokio::time::interval_at(
            tokio::time::Instant::now() + Duration::from_secs(wait_secs),
            Duration::from_secs(check_secs),
        );
        // Label of the slot the NEXT tick will evaluate (kept in lockstep with ticks).
        let mut planned_label = first_label;
        loop {
            tokio::select! {
                _ = fetch_tick.tick() => {
                    let global = worker::fetch_job::load_fetch_interval_minutes(&sched_pool).await;
                    match worker::fetch_job::enqueue_due_sources(&mut sched_fetch, &sched_pool, global).await {
                        Ok(n) if n > 0 => tracing::info!(enqueued = n, global_interval_minutes = global, "fetch batch scheduled"),
                        Ok(_) => {}
                        Err(e) => tracing::error!(error = %e, "fetch scheduling failed"),
                    }
                }                _ = cleanup_tick.tick() => {
                    match lifecycle::run_cleanup_cycle(&sched_pool).await {
                        Ok(r) if r.retired > 0 || r.deleted > 0 || r.pruned > 0 => {
                            tracing::info!(
                                retired = r.retired,
                                deleted = r.deleted,
                                pruned = r.pruned,
                                "cleanup tick acted"
                            )
                        }
                        Ok(_) => {}
                        Err(e) => tracing::error!(error = %e, "cleanup tick failed"),
                    }
                }
                _ = check_tick.tick() => {
                    // Use the label PLANNED for this tick (its boundary time), never a
                    // delayed execution's wall clock.
                    let period = planned_label.clone();
                    match worker::enqueue_scheduled(&mut sched_check, &sched_pool, &period, &check_cfg).await {
                        Ok((pushed, skipped, nodes, undecryptable)) => {
                            if pushed > 0 {
                                tracing::info!(
                                    pushed, skipped, nodes, undecryptable, %period,
                                    "check batch scheduled"
                                );
                            }
                            if undecryptable > 0 {
                                // Counts only; never any payload contents.
                                tracing::warn!(
                                    undecryptable, %period,
                                    "linked nodes skipped: sealed payload not decryptable \
                                     (wrong key or corrupt ciphertext) — re-fetch their sources \
                                     or fix PHLOGO_PAYLOAD_KEY"
                                );
                            }
                        }
                        Err(e) => tracing::error!(error = %e, "check scheduling failed"),
                    }
                    // Advance the plan ARITHMETICALLY to the next slot. Recomputing it
                    // from Utc::now() would be wrong exactly when the ruling cares: a
                    // delayed tick must keep the label of the slot it was planned for,
                    // and a catch-up burst of ticks must walk the missed slots one by
                    // one instead of all claiming the current boundary.
                    planned_at += chrono::Duration::seconds(check_secs as i64);
                    planned_label = worker::check_job::aligned_period_label(
                        planned_at,
                        check_cfg.interval_minutes,
                    );
                }
            }
        }
    });

    // The queue DSN carries the database password, so it is NOT logged. The database
    // NAME is the one part of a connection string that is safe: it names a database,
    // it does not connect to anything.
    tracing::info!(
        jobs_database = %observability::redact::dsn_database_name(&jobs_dsn),
        "worker started (fetch + check + scheduler)"
    );

    Monitor::new()
        .register({
            let p = pool.clone();
            WorkerBuilder::new("phlogo-fetch-worker")
                .enable_tracing()
                .data(p)
                .backend(fetch_storage)
                .build_fn(handle_fetch)
        })
        .register({
            let p = pool.clone();
            // M3.1 fix #3: the check handler returns Err on failure, and this retry
            // layer turns that into an actual Apalis retry (3 attempts, immediate).
            // Idempotent persistence keeps redeliveries from double-counting.
            WorkerBuilder::new("phlogo-check-worker")
                .enable_tracing()
                .retry(apalis::layers::retry::RetryPolicy::retries(3))
                .data(p)
                .backend(check_storage)
                .build_fn(handle_check)
        })
        .run()
        .await?;
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    /// A unique credential that appears nowhere else in the tree: the acceptance
    /// check is that it never reaches the output.
    const UNIQUE_PW: &str = "card02-unique-credential-9f3a";

    fn test_dsn() -> String {
        format!("postgres://phlogo:{UNIQUE_PW}@db.internal:5432/phlogo_jobs")
    }

    #[test]
    fn startup_failure_scrubs_the_dsn_out_of_the_error() {
        let dsn = test_dsn();
        let cause = anyhow::anyhow!("error connecting to server: connection refused ({dsn})");
        let err = startup_failure("jobs.connect", &dsn, &cause);
        let shown = format!("{err:#}");
        assert!(!shown.contains(UNIQUE_PW), "credential leaked: {shown}");
        assert!(!shown.contains("db.internal"), "DSN leaked: {shown}");
    }

    #[test]
    fn startup_failure_keeps_the_failure_class() {
        let dsn = test_dsn();
        for class in [
            "error connecting to server: connection refused",
            "password authentication failed for user \"phlogo\"",
            "database \"phlogo_jobs\" does not exist",
        ] {
            let err = startup_failure("jobs.connect", &dsn, &anyhow::anyhow!("{class}"));
            let shown = format!("{err:#}");
            assert!(shown.contains(class), "class lost: {shown}");
            assert!(!shown.contains(UNIQUE_PW), "credential leaked: {shown}");
        }
    }

    #[test]
    fn startup_log_field_is_the_database_name_only() {
        let dsn = test_dsn();
        let logged = observability::redact::dsn_database_name(&dsn);
        assert_eq!(logged, "phlogo_jobs");
        assert!(!logged.contains(UNIQUE_PW));
        assert!(!logged.contains("db.internal"));
    }
}
