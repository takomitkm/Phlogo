# Scoring and Selection

## Scoring

`scoring` keeps the audited `ewma-v1` baseline (`ComputeScore`, golden fixture
`0.967722`) and adds multi-metric scoring (`ComputeMulti`).

`ComputeMulti`:

- normalizes each metric by configured `MetricRange` and direction;
- applies a freshness weight (`Freshness` half-life-like exponential decay);
- excludes missing metrics from the weighted denominator;
- excludes invalid samples; if valid samples are below `MinSamples`, the metric
  is reported invalid, not zero;
- returns `Component` entries with raw/normalized/weight/reason for explainability.

## Selection

`selection.Selector` applies:

1. hard filters: healthy, `MinSamples`, `MinScore`, allowed protocols;
2. soft ordering by `MultiScore.Value` (tie-break NodeID);
3. hysteresis: `SwitchMargin`, `Confirmations`, `Cooldown`;
4. failover when the current path is not eligible;
5. no-candidate fallback: retain current if present, otherwise error;
6. stale-decision validation against target candidates and catalog generation.

A selection is **not applied** inside `Decide`; `selection.Validate` plus
`engine.OptimizationSink.Apply` is the guarded application step. This prevents a
scoring result from mutating an engine by accident.

## Hard filter limitation

The current hard filters are health/sample/score/protocol. More expressive
constraint lists (source/region/attributes) can be layered into `Candidate`
without changing the engine contract; they are not implemented yet and are
documented as an extension point.
