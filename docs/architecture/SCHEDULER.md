# Scheduler

> 状态：当前架构
> 证据基准：working tree 2026-12-11

`Scheduler` (`scheduler/scheduler.go`) manages measurement jobs. It executes
measurement only; it never applies selections.

## Job lifecycle

`queued → running → succeeded | failed | canceled`

- `Submit` for node jobs, `SubmitPath` for path jobs. Path jobs require the path to
  exist in the snapshot and the job generation to match both the snapshot and the
  path generation.
- `Progress(jobID)`, `Result(jobID)`, `Cancel(jobID)`.
- `WaitIdle(ctx)` waits until no job is in flight.
- `Close(ctx)` cancels jobs and periodic loops, then waits for goroutines.

## Concurrency and resource classes

- A global semaphore (`GlobalLimit`, default 8) bounds total jobs.
- A heavy semaphore (`HeavyLimit`, default 1) bounds throughput probes. Heavy jobs
  acquire the heavy slot **before** the global slot, so a queued heavy job cannot
  hold a global slot and starve latency probes. Light jobs only take the global
  slot, leaving at least `GlobalLimit-HeavyLimit` slots for latency measurement.
- Per-path (`PerPathLimit`, default 2) and per-node (`PerNodeLimit`) semaphores
  bound work for one object.
- `Job.Cost` is `light` (default) or `heavy`; an unknown cost fails validation.
- `Priority` is carried but does not preempt a running job.

## Timeouts, retries, cancellation

- `Job.Timeout` or `DefaultTimeout` wraps the job context.
- `MaxRetries` controls attempts with context-aware backoff.
- Cancellation marks the job canceled; a canceled executor run returns an error
  rather than a fake value.
- Stale generations fail before execution.

## Periodic, adaptive, lazy, idle

`SchedulePeriodic` (`scheduler/periodic.go`) runs a job on a timer with the same
job ID, so results/progress are overwritten rather than accumulating.

- **Adaptive interval**: a failed run doubles the interval up to `MaxInterval`; a
  successful run resets to the base interval.
- **Lazy probing**: while the last successful result is newer than `FreshFor`, the
  tick is skipped.
- **Idle suspension**: while no demand is reported for `IdleTimeout`, ticks are
  skipped. `SetDemand(true)` resumes immediately.
- **Manual trigger**: `Trigger(jobID)` bypasses lazy/idle gates for one tick.
- **Power profiles** (`scheduler/power.go`): an opt-in, host-reported mode. The
  host supplies `engine.PowerState`; Core derives `normal`, `metered`, `low_power`,
  `critical` or `offline`. Escalation to `critical`/`offline` applies immediately;
  other changes require `Confirmations` consecutive reports. Profiles multiply the
  periodic interval and the lazy-probing fresh window, gate heavy probes, and
  tighten (never raise) the byte budget through `Budget.SetScale`. The default
  config is disabled, so existing behavior is unchanged. Unknown, stale or partial
  state keeps the current profile instead of assuming a healthy battery.
- The loop runs synchronously per tick, so overlapping duplicate runs cannot occur.

## Persistence

`WithStore(store)` persists every matrix result of a finished run in one atomic
`SaveMany`, including path ID/revision, state, confidence, valid-until and
provenance. A partially failed run keeps the results it produced.

## Guarantees and limits

- No goroutine leak by construction: every job/periodic loop is tracked with a
  `WaitGroup`; `Close` waits for them. Tests assert goroutine counts return to
  baseline (`scheduler/periodic_test.go`).
- Results are bounded by `MaxResults`; old entries are dropped when the cap is
  exceeded.
- Priority is not preemptive; there is no cross-process scheduling.
- The scheduler is not a general workflow engine; it schedules measurement jobs
  only.