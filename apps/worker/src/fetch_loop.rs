//! Worker side of the recoverable fetch dispatch (P1-04).
//!
//! One `FetchJob.run_id` is ONE logical fetch attempt. The run row that records its
//! result is inserted and completed inside the SAME transaction as the node/mapping
//! writes, so:
//!   * a crash or a DB error can never commit a completion marker without the writes;
//!   * a failed `replace` rolls back its mapping deletions with the run row;
//!   * a re-delivered job whose run row already exists is a no-op (at-least-once
//!     delivery, at-most-once effective reconciliation).
//!
//! This is NOT the Check job's lease state machine: the fence is the primary key of
//! `source_fetch_runs` and the transaction boundary, not a lease/timeout pair.
use std::time::Duration;

use anyhow::{Context, Result};
use database::reconcile as txops;
use domain::NormalizedNode;
use serde_json::json;
use sqlx::{PgConnection, PgPool};
use uuid::Uuid;

use super::FetchJob;

/// Bounded retries for infrastructure faults while applying a run (DB errors).
/// Business outcomes (fetch/parse failures) are recorded, never retried here.
pub const APPLY_ATTEMPTS: usize = 3;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum RunOutcome {
    /// This delivery applied the run and committed its completion marker.
    Applied,
    /// The run_id was already finished (or its source vanished): no-op.
    Skipped,
}

enum ResultKind {
    Ok(Vec<NormalizedNode>),
    Failed(String),
}

/// Run one fetch job. Errors are returned to the Apalis handler (which turns them
/// into a failed delivery); business failures are recorded as a failed run row.
pub async fn run_fetch_once(pool: &PgPool, job: FetchJob) -> Result<RunOutcome> {
    // Fast path: a terminal run row is the completion marker for this run_id.
    // The authoritative check is repeated as a fence inside the apply transaction.
    let existing: Option<String> =
        sqlx::query_scalar("SELECT status FROM source_fetch_runs WHERE id=$1")
            .bind(job.run_id)
            .fetch_optional(pool)
            .await
            .context("read run row")?;
    if existing.is_some() {
        tracing::info!(
            source_id = %job.source_id,
            run_id = %job.run_id,
            "fetch run already recorded; skipping redelivery"
        );
        return Ok(RunOutcome::Skipped);
    }

    let started_at = chrono::Utc::now();
    let Some((source_type, content)) =
        sqlx::query_as::<_, (String, String)>("SELECT type, content FROM sources WHERE id=$1")
            .bind(job.source_id)
            .fetch_optional(pool)
            .await
            .context("load source")?
    else {
        tracing::warn!(source_id = %job.source_id, "fetch job for missing source");
        return Ok(RunOutcome::Skipped);
    };

    // Subscription bytes: type='content' is inline (upstream semantics); anything
    // else is a URL fetched through the SSRF guard (P2-01).
    let fetched: std::result::Result<Vec<u8>, fetch::FetchError> = match source_type.as_str() {
        "content" => Ok(content.into_bytes()),
        _ => fetch::fetch(&content, &fetch::FetchPolicy::default())
            .await
            .map(|b| b.to_vec()),
    };

    let kind = match fetched {
        Ok(bytes) => {
            let ctx = registry::source_ctx(job.source_id, job.run_id);
            match vproxy_adapter::parse_subscription(&bytes, &ctx) {
                Ok(mut nodes) => {
                    for n in &mut nodes {
                        domain::stamp(n);
                    }
                    ResultKind::Ok(nodes)
                }
                Err(e) => {
                    tracing::warn!(source_id = %job.source_id, error = %e, "parse failed");
                    ResultKind::Failed(format!("parse: {e}"))
                }
            }
        }
        Err(e) => {
            tracing::warn!(source_id = %job.source_id, error = %e, "fetch failed");
            ResultKind::Failed(format!("fetch: {e}"))
        }
    };

    apply_run(pool, &job, started_at, &kind).await
}

/// Apply the business writes and the completion marker atomically, with a bounded
/// number of retries for transient infrastructure faults. Every failed attempt rolls
/// the whole transaction back, so a retry starts from the original state.
async fn apply_run(
    pool: &PgPool,
    job: &FetchJob,
    started_at: chrono::DateTime<chrono::Utc>,
    kind: &ResultKind,
) -> Result<RunOutcome> {
    let mut last = None;
    for attempt in 1..=APPLY_ATTEMPTS {
        match try_apply_once(pool, job, started_at, kind).await {
            Ok(outcome) => return Ok(outcome),
            Err(e) => {
                tracing::warn!(
                    source_id = %job.source_id,
                    run_id = %job.run_id,
                    attempt,
                    error = %e,
                    "fetch run apply failed"
                );
                last = Some(e);
                if attempt < APPLY_ATTEMPTS {
                    tokio::time::sleep(Duration::from_millis(100 * attempt as u64)).await;
                }
            }
        }
    }
    Err(last.unwrap_or_else(|| anyhow::anyhow!("fetch run apply failed")))
}

/// One transaction: fence on run_id, business writes, completion marker, commit.
/// The fence `INSERT ... ON CONFLICT DO NOTHING` is the exactly-once decision:
/// concurrent deliveries block on the same unique key and only the winner proceeds.
async fn try_apply_once(
    pool: &PgPool,
    job: &FetchJob,
    started_at: chrono::DateTime<chrono::Utc>,
    kind: &ResultKind,
) -> Result<RunOutcome> {
    let mut tx = pool.begin().await?;

    let inserted = sqlx::query(
        "INSERT INTO source_fetch_runs (id,source_id,status,started_at) \
         VALUES ($1,$2,'started',$3) ON CONFLICT (id) DO NOTHING",
    )
    .bind(job.run_id)
    .bind(job.source_id)
    .bind(started_at)
    .execute(&mut *tx)
    .await?
    .rows_affected();
    if inserted == 0 {
        // Another delivery already owns this run. Roll back so no partial write
        // of this attempt can leak, and let the committed result stand.
        tx.rollback().await?;
        return Ok(RunOutcome::Skipped);
    }

    let (status, counts, error) = match kind {
        ResultKind::Failed(reason) => (
            "failed".to_string(),
            json!({"fetched": 0}),
            Some(reason.clone()),
        ),
        ResultKind::Ok(nodes) => apply_nodes(&mut tx, job.source_id, nodes).await?,
    };

    // The completion marker uses the SAME run_id and commits in the SAME transaction
    // as every node/mapping write above.
    sqlx::query(
        "UPDATE source_fetch_runs \
         SET status=$2, finished_at=now(), counts=$3, error=$4 WHERE id=$1",
    )
    .bind(job.run_id)
    .bind(&status)
    .bind(counts)
    .bind(error)
    .execute(&mut *tx)
    .await?;
    tx.commit().await?;
    Ok(RunOutcome::Applied)
}

/// Mirror of registry's replace/accumulate rules, inside the caller's transaction.
/// Kept here (rather than changing the shared registry crate) so the completion
/// marker and the business writes can share one transaction and one run_id.
async fn apply_nodes(
    tx: &mut PgConnection,
    source_id: Uuid,
    nodes: &[NormalizedNode],
) -> Result<(String, serde_json::Value, Option<String>)> {
    let Some(status) = txops::source_status(tx, source_id).await? else {
        return Ok((
            "failed".into(),
            json!({"fetched": 0}),
            Some("source vanished".into()),
        ));
    };
    if status == "dead" || status == "suspended" {
        return Ok(("finished".into(), json!({"noop": true}), None));
    }

    let replace = txops::fetch_policy_of(tx, source_id).await? != "accumulate";
    let mut keep = Vec::with_capacity(nodes.len());
    for nn in nodes {
        let Some(hash) = nn.identity_hash.as_deref() else {
            continue;
        };
        let node_id = txops::upsert_node_by_hash(tx, hash, nn).await?;
        txops::link_node_source(tx, node_id, source_id).await?;
        txops::revive_if_orphaned(tx, node_id).await?;
        keep.push(node_id);
    }

    let mut removed = 0usize;
    if replace {
        let stale = if nodes.is_empty() {
            txops::remove_source_mappings(tx, source_id).await?
        } else {
            txops::remove_stale_mappings(tx, source_id, &keep).await?
        };
        removed = stale.len();
        for node_id in stale {
            txops::mark_orphaned_if_lonely(tx, node_id).await?;
        }
    }

    Ok((
        "finished".into(),
        json!({"fetched": nodes.len(), "upserted": keep.len(), "removed": removed}),
        None,
    ))
}
