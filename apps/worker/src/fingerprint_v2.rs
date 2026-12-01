//! Fingerprint v2 migration (P1 audit).
//!
//! The v2 canonical formula is unchanged from v1 (it always included
//! `canon_net(network_options)`), but v2 is the epoch where the parsers actually
//! populate `network_options` with connection-affecting parameters. Nodes stored under
//! v1 carry `fingerprint_version = 1` and a hash computed with an EMPTY
//! `network_options`; re-fetching the same node now yields a different hash, so legacy
//! rows must be rebuilt here to match.
//!
//! The row's vendor config is NOT in `nodes.raw_config_reference` (migration 0012
//! cleared it and seals the payload into `node_payloads`). Rebuild therefore decrypts
//! the sealed payload with the process key, re-parses the clash-shaped plaintext into a
//! `NormalizedNode`, re-stamps it with v2, and writes the new hash + version.
//!
//! Idempotent and interruption-safe:
//!   * only rows with `fingerprint_version < 2` are scanned (a re-run after a crash
//!     picks up the rows the first run did not reach);
//!   * each row is updated independently within the scan, so a mid-scan crash leaves
//!     a correct partial state (finished rows are v2, untouched rows are still v1 and
//!     will be rebuilt by the next run);
//!   * if a rebuilt hash collides with an existing row (two v1 identities that v2
//!     correctly merges), that row is skipped and counted, not silently dropped.
use anyhow::Context;
use sqlx::PgPool;
use uuid::Uuid;

use domain::{fingerprint, SourceContext};

#[derive(Debug, Default, Clone, serde::Serialize)]
pub struct RebuildReport {
    pub scanned: usize,
    pub rebuilt: usize,
    pub skipped_no_payload: usize,
    pub skipped_unparseable: usize,
    pub skipped_collision: usize,
    pub errors: usize,
}

/// One legacy row: (node id, sealed nonce, sealed ciphertext). The payload columns are
/// nullable because a node may have no `node_payloads` row at all.
type LegacyRow = (Uuid, Option<Vec<u8>>, Option<Vec<u8>>);

/// Rebuild `identity_hash` + `fingerprint_version` for all legacy (v1) nodes.
///
/// Run this once after deploying the v2 parsers; it is safe to re-run. Returns a
/// report of what happened. Rows without a decryptable payload are left as-is (they
/// must be re-fetched from their source).
pub async fn rebuild_fingerprint_v2(pool: &PgPool) -> anyhow::Result<RebuildReport> {
    let mut report = RebuildReport::default();

    // Legacy rows: fingerprint_version < 2 (NULL counts as legacy too).
    let rows: Vec<LegacyRow> = sqlx::query_as(
        "SELECT n.id, p.nonce, p.ciphertext \
         FROM nodes n LEFT JOIN node_payloads p ON p.node_id = n.id \
         WHERE COALESCE(n.fingerprint_version, 0) < 2 \
         ORDER BY n.id",
    )
    .fetch_all(pool)
    .await
    .context("scan legacy nodes")?;
    report.scanned = rows.len();

    for (id, nonce, ciphertext) in rows {
        // No sealed payload: the config cannot be rebuilt (key/payload lost or never
        // sealed). Leave the row; it is rebuilt on the next source fetch.
        let (nonce, ct) = match (nonce, ciphertext) {
            (Some(n), Some(c)) => (n, c),
            _ => {
                report.skipped_no_payload += 1;
                continue;
            }
        };

        let key = payload_crypto::global();
        let aad = payload_crypto::aad_for(&id.to_string());
        let opened = key.open(&aad, &nonce, &ct);
        let plain = match opened {
            Ok(p) => p,
            Err(_) => {
                report.skipped_unparseable += 1;
                continue;
            }
        };
        let raw = match String::from_utf8(plain) {
            Ok(s) => s,
            Err(_) => {
                report.skipped_unparseable += 1;
                continue;
            }
        };

        let ctx = SourceContext {
            source_id: Uuid::nil(),
            fetch_run_id: Uuid::nil(),
        };
        let Some(mut nn) = vproxy_adapter::reparse_raw_node(&raw, &ctx) else {
            report.skipped_unparseable += 1;
            continue;
        };
        domain::stamp(&mut nn);
        let Some(new_hash) = nn.identity_hash.as_deref() else {
            report.skipped_unparseable += 1;
            continue;
        };

        // Write the new hash + v2. If the unique (identity_hash) collides with another
        // row (v2 correctly merged two v1 identities), skip and count — never silently
        // overwrite the other node.
        let res = sqlx::query(
            "UPDATE nodes SET identity_hash=$1, fingerprint_version=$2 WHERE id=$3 \
             AND COALESCE(fingerprint_version,0) < 2",
        )
        .bind(new_hash)
        .bind(i32::from(fingerprint::CURRENT_FINGERPRINT_VERSION))
        .bind(id)
        .execute(pool)
        .await;
        match res {
            Ok(r) if r.rows_affected() > 0 => report.rebuilt += 1,
            Ok(_) => report.skipped_collision += 1,
            Err(e)
                if e.as_database_error()
                    .is_some_and(|d| d.is_unique_violation()) =>
            {
                report.skipped_collision += 1
            }
            Err(e) => {
                report.errors += 1;
                tracing::warn!(node_id = %id, error = %e, "fingerprint v2 rebuild failed for node");
            }
        }
    }

    Ok(report)
}
