# Design Principles

> 状态：当前架构
> 证据基准：working tree 2026-12-11

1. **Engine-independent, host-neutral.** `domain/` owns the vocabulary. No proxy
   engine package is imported, and no host type (Outbound, Proxy Group, Selector,
   URLTest, Balancer, Observatory) is a Core domain object.

2. **Small interfaces over frameworks.** The engine contract is a set of optional,
   capability-based interfaces; a host implements only what it can do and returns
   `ErrCapabilityUnsupported` otherwise. There is no god interface and no direct
   dial fallback.

3. **Standard library first.** `net.Conn`, `net.PacketConn`,
   `context.Context` and `net/http` are used directly. The only external module is
   `github.com/google/uuid`.

4. **Explicit states, never sentinels.** Metrics are `measured` / `zero` /
   `unknown` / `failed` / `unsupported`. Unknown is not `0`, unmeasured is not
   healthy, and a failed probe is not a fast probe. `Observation.Validate` and
   `MatrixResult.State` enforce this.

5. **Honest scope.** Every observation carries `Provenance.Scope` and
   `Observer`. Node latency is never labelled end-to-end path latency. A host
   without a real path probe says so.

6. **Constraints before ranking.** Hard constraints exclude ineligible paths and
   record why (`ExcludedPath.Reasons`). Ranking is a workload policy of
   lexicographic keys, not a single universal weighted sum.

7. **Determinism and explainability.** Rankings tie-break by path ID; every
   recommendation carries the policy ID, rank keys, weights, missing metrics,
   freshness, confidence, validity window and re-evaluation conditions.

8. **Stability over reactivity.** Relative switch margin, minimum dwell,
   cooldown, confirmation quorum, failure degradation and a stricter recovery
   threshold prevent oscillation. `ewma-v1` is a long-term profile, never a
   real-time ranking key.

9. **Identity is structural.** A path ID changes when entry/hops/transport/target/
   constraints change; renaming does not. Node identity semantics are unchanged.
   Credentials never enter Core.

10. **Resource discipline.** Active probes are bounded by bytes, duration,
    concurrency, per-path and global budgets. Heavy throughput jobs have a
    separate budget so they cannot starve latency probes. Periodic probing can be
    lazy, adaptive and idle-suspended.

11. **No fake success and no placeholders.** Unsupported capabilities and deferred
    features are explicit. Unknowns are `INVESTIGATE`, not guesses. Documentation
    separates current implementation from future plans.

12. **One authoritative definition.** One concept has one type and one document
    section. Historical docs are preserved and labelled instead of being silently
    rewritten.