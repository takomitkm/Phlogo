//! Scoring engine: pure `ewma-v1` core extracted from the Phlogo `internal/scoring/scoring.go`
//! `computeScore` port (EWMA baseline) + version/components/insufficient_data.
//!
//! The database-backed `params`/`persist` adapters were removed with the legacy product;
//! this crate is intentionally dependency-free so it can be reused by a future engine.
//!
//! Decisions locked in P4 (documented in p4-03 page):
//! - speed branch follows the Go CODE baseline: `speed >= 0` is always true and the
//!   speed weight always mixes (untested speed = 0 kbps contributes scoreSpeed = 0);
//! - the authoritative jitter threshold is the config seed 200 ms (not the Go
//!   loadParams fallback of 70);
//! - recent-records query adds `, id DESC` tie-break for determinism (removed with persist.rs).
pub mod engine;

pub use engine::{
    clamp01, compute_score, DeepCheck, ScoreComponents, ScoreParams, ScoreResult, ScoreStatus,
};

#[cfg(test)]
mod p4_tests;
