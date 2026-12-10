# Scheduler

`Scheduler` (`scheduler/scheduler.go`) manages measurement jobs.

## Job lifecycle

`queued → running → succeeded | failed | canceled`

- `Submit` validates job ID/node ID and the node's catalog generation.
- `Progress(jobID)` returns the latest state/attempt/message.
- `Result(jobID)` returns the final result.
- `Cancel(jobID)` cancels the job context.

## Concurrency

- One global semaphore (`New(..., globalLimit, perNodeLimit)`).
- One per-node semaphore; the same node cannot exceed `perNodeLimit` concurrent
  jobs.
- A job holds the global slot while running; resource classes are represented by
  macro scheduling in the caller. There is no per-macro budget yet — a known
  extension point.
- `Priority` is carried on `Job` but does not preempt running jobs in this
  implementation.

## Retry/cancellation

- `MaxRetries` controls attempts; retries are delayed and context-aware.
- A canceled context stops retries and marks the job canceled.
- Stale catalog generations fail the job before execution.

## Persistence

`Scheduler.WithStore(store)` persists all matrix results for a successful run in
one atomic store write. Failures and partial results are explicit in the result
payload.
