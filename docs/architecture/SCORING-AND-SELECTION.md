# Scoring and Selection

> 状态：当前架构
> 证据基准：working tree 2026-12-11

This page covers the scoring package and the legacy node selector. The path
decision pipeline is documented in `DECISION-ENGINE.md`.

## Scoring

`scoring` keeps the audited `ewma-v1` baseline (`ComputeScore`, golden fixture
`0.967722`) and adds metric summaries and multi-metric scoring.

- `ComputeScore` — frozen historical semantics; used as a long-term profile, not
  a real-time ranking key. The golden test is `scoring/engine_test.go`
  (`TestEWMABaselineFixture`).
- `ComputeMulti` — weighted, range-normalized, freshness-aware node scoring.
  Missing metrics are excluded from the denominator; invalid samples are reported
  separately; a metric below `MinSamples` is invalid, not zero.
- `Percentile` / `Median` / `Mean` / `StdDev` / `Jitter` / `PacketLoss` /
  `ComputeBurstLoss` / `RelativeGain` / `Normalize` (`scoring/summary.go`) are the
  statistics used by the decision engine.

## Legacy node selector

`selection.Selector` applies:

1. hard filters: healthy, `MinSamples`, `MinScore`, allowed protocols;
2. soft ordering by `MultiScore.Value` (tie-break NodeID);
3. hysteresis: `SwitchMargin`, `Confirmations`, `Cooldown`;
4. failover when the current path is not eligible;
5. no-candidate fallback: retain current if present, otherwise error;
6. stale-decision validation against target candidates and catalog generation.

A selection is **not applied** inside `Decide`; `Selector.Validate` plus
`engine.OptimizationSink.Apply` is the guarded application step.

## Path decision engine

`selection.DecisionEngine` implements the new pipeline: hard constraints →
confidence/exploration → workload lexicographic ranking → relative hysteresis,
dwell, cooldown, confirmations → failure degradation and stricter recovery →
Top-N + weights + reasons. Policies are data (`selection/policy.go`) and can be
extended without changing the engine.

## Separation rules

- Constraints and ranking are separate: a hard constraint failure excludes a
  candidate regardless of its score.
- `ewma-v1` does not participate in real-time path ranking; a test asserts this.
- Missing metrics are never treated as zero or as healthy.
- A recommendation is advisory; applying it is a separate host decision.