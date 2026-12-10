# Decision Engine

> 状态：当前架构
> 证据基准：working tree 2026-12-11

The path decision pipeline is `selection.DecisionEngine.Decide`
(`selection/decision.go`). The legacy node-era `selection.Selector` remains
available and unchanged for existing callers.

## Pipeline

```text
candidates
   │ 1. path validation / generation / runtime health
   ▼
hard constraints (workload policy)  ──► ExcludedPath{reasons}
   │ 2. confidence gate
   ▼
formal ranking (lexicographic rank keys)  ──► Exploration (bounded)
   │ 3. stability: margin, dwell, cooldown, confirmations
   ▼
Recommendation (Top-N + weights + reasons + validity)
```

1. **Hard constraints** are checked before ranking. Each violation is recorded
   with a human-readable reason. Missing metrics are exclusions, not zero values.
   Invalid/expired paths and generation mismatches are always excluded.
2. **Confidence gate.** A candidate whose used observations have confidence below
   the policy threshold is moved to the exploration set. With no current path and
   only exploration candidates, a provisional recommendation is returned and
   marked `Provisional`, never presented as a verified healthy choice.
3. **Lexicographic ranking.** Each workload policy defines ordered rank keys
   (`Metric`, `Direction`, `Aggregation`). Missing rank values sort after present
   values; equal values tie-break by path ID for determinism.
4. **Stability.** Relative hysteresis (first differing rank key), minimum dwell,
   cooldown and confirmation quorum. A candidate must win consistently before a
   switch. Failover is immediate when the current path becomes ineligible, because
   waiting on a dead path is worse than switching.
5. **Failure and recovery.** Fresh probe outcomes feed a per-path runtime state:
   failures accumulate; at `FailureThreshold` the path becomes degraded and is
   excluded. Recovery needs `RecoveryThreshold` consecutive successes and resets
   the failure count; recovery is deliberately stricter than failure.
6. **Output.** Ranked set with weights, `ExcludedPath` reasons, missing metrics,
   data freshness, confidence, policy ID, validity window and re-evaluation
   conditions.

## Workload policies

Built-in policies live in `selection/policy.go`; callers may register custom
workload policies (including workloads outside `domain.KnownWorkloads()`).

| Policy | Hard constraints | Rank keys (in order) | Weight metric |
|---|---|---|---|
| `online-game-v1` | loss present, ≤2%; jitter ≤30ms; p50 ≤120ms | loss ↓, p95 RTT ↓, jitter ↓ | p50 ↓ |
| `game-udp-v1` | UDP reachable present, =1; UDP loss rate present, ≤2% | longest UDP loss burst ↓, UDP p95 RTT ↓, UDP jitter ↓ | UDP p50 RTT ↓ |
| `voice-v1` | loss present, ≤3%; jitter ≤30ms; p50 ≤150ms | jitter ↓, loss ↓, p50 ↓ | p50 ↓ |
| `voice-video-v1` | loss present, ≤4%; jitter ≤35ms; p50 ≤180ms | jitter ↓, longest burst ↓, loss ↓ | jitter ↓ |
| `video-v1` | loss present, ≤5%; download ≥500 KB/s; p50 ≤200ms | throughput ↑, loss ↓, p50 ↓ | throughput ↑ |
| `streaming-v1` | throughput present, ≥2 MB/s; loss ≤3%; p95 TTFB ≤1200ms | throughput ↑, p95 TTFB ↓, loss ↓ | throughput ↑ |
| `download-v1` | throughput present, ≥1 MB/s; loss ≤10% | throughput ↑, loss ↓, p50 ↓ | throughput ↑ |
| `web-v1` | p50 present, ≤300ms; loss ≤5% | p95 RTT ↓, p95 TTFB ↓, loss ↓ | p50 ↓ |
| `general-vpn-v1` | p50 present | loss ↓, p50 ↓, jitter ↓ | p50 ↓ |

These are defaults, not a hardcoded universal truth. A policy is data and can be
replaced or extended without touching the engine.

## Metric contract

Decision metrics are host-neutral names:

`reachability`, `loss.rate`, `loss.burst_max`, `loss.burst_mean`,
`loss.burst_count`, `rtt.p50_ms`, `rtt.p95_ms`, `rtt.jitter_ms`,
`ttfb.p95_ms`, `throughput.download_bps`, `throughput.upload_bps`,
`udp.reachable`, `udp.loss_rate`, `udp.loss.burst_max`, `udp.loss.burst_mean`,
`udp.loss.burst_count`, `udp.rtt_ms`, `udp.rtt.p50_ms`, `udp.rtt.p95_ms`,
`udp.rtt.jitter_ms`.

`adapters/generic.DecisionMetric` maps matrix IDs onto these names; the same
package converts `TEST_PING_LOSS_SEQUENCE` into RFC 3611-style burst
observations. Other adapters must perform the same explicit mapping. Units are
part of the contract: ms, ratio in [0,1], bytes/s, burst length in packets.

Passive host telemetry is stored under separate `passive.*` names. No default
policy ranks those names; they are context/constraint inputs for custom policies
and explanations, never a replacement for active probes.

## Hysteresis configuration

`selection.DefaultDecisionConfig`:

| Field | Default | Meaning |
|---|---|---|
| `SwitchMargin` | 0.15 | Relative improvement on the first differing rank key |
| `MinDwell` | 30s | Minimum time between switches |
| `Cooldown` | 30s | Additional post-switch hold |
| `Confirmations` | 2 | Consecutive evaluations the challenger must win |
| `FailureThreshold` | 3 | Consecutive failed outcomes before degradation |
| `RecoveryThreshold` | 2 | Consecutive successes before recovery |
| `ExplorationLimit` | 1 | Max low-confidence candidates in output |
| `MaxAge` | 3m | Observation freshness bound (tightened by policy if smaller) |
| `TopN` | 3 | Recommended set size |
| `DecisionTTL` | 60s | Recommendation validity |

## Optional Pareto pre-filter

`DecisionConfig.Pareto` (nil/disabled by default) can pre-filter dominated
candidates on an explicit list of metrics+directions before the lexicographic
ranking. A candidate is dominated only when another eligible candidate is no
worse on every configured metric and strictly better on at least one. Candidates
with any missing configured metric are never silently dropped. Dominated paths
appear in `Recommendation.Excluded` with a domination reason. With the layer
disabled, the pipeline is byte-for-byte the original lexicographic + hysteresis
behavior. ML/training is a documented no-go until real labeled data exists; see
`docs/evidence/10/`.

## Explanation fields

Every `Recommendation` includes `PolicyID`, `Selected`, `Ranked`, `Exploration`,
`Excluded`, `MissingMetrics`, `Confidence`, `DataFreshness`, `Switched`,
`Provisional`, `Previous`, `Reason`, `DecisionValidUntil` and `ReevaluateWhen`.
Weights are a rank-derived dispersion share for the recommended set (documented in
the type), not a quality score.

## `ewma-v1` and the legacy selector

- `scoring.ComputeScore` (`ewma-v1`) is frozen: golden test
  `scoring/engine_test.go` expects `0.967722` and remains unchanged. It is a
  long-term path/node profile and is not a real-time rank key.
- `selection.Selector` keeps its node-era behavior (score ordering, margin,
  confirmations, cooldown, failover, `Validate`/`Apply`) for compatibility.
- Tests assert that an `ewma-v1` profile does not change the path ranking
  (`selection/decision_test.go`, `TestEWMAProfileDoesNotAffectRanking`).