-- 0018_fetch_dispatch (up) — P1-04: recoverable fetch dispatch (dual-DB, at-least-once).
--
-- WHY: before 0018, `enqueue_due_sources` stamped `sources.last_fetched_at` and only
-- THEN pushed into the separate `phlogo_jobs` database. A crash between those two
-- steps left a stamped source with no job: a permanently missed dispatch. An explicit
-- push error could be rolled back, a process death could not.
--
-- `source_fetch_dispatches` makes the INTENT durable first. The stamp and the dispatch
-- row are committed in ONE business-DB transaction, then the job is pushed. Recovery
-- is a scan of this table, never of `last_fetched_at`.
--
-- `run_id` is the durable identity of one logical fetch attempt: it is created with the
-- dispatch row and reused on every re-push. The worker uses the SAME value as the
-- `source_fetch_runs.id` completion marker, so a re-delivered job can be recognised and
-- its business effect applied at most once (see worker/src/fetch_loop.rs).
--
-- MEANING OF `sources.last_fetched_at` (unchanged from 0017): the time the scheduler
-- last DISPATCHED a fetch for the source. It is NOT "last push succeeded" and NOT "last
-- fetch completed". 0018 only makes that dispatch durable, so the stamp can no longer
-- get ahead of a job that was never created.
--
-- push_state:
--   pending   : dispatch row committed; no push in flight (or the last push failed)
--   pushing   : a scheduler claimed the row; visible_at is the fencing deadline
--   enqueued  : a job carrying this run_id was pushed
--   exhausted : bounded push retries used up; needs operator attention / next period
--
-- `attempts` is both the retry counter and the fencing token: a late pusher may only
-- mark its row when the counter still equals the value its claim returned.
CREATE TABLE IF NOT EXISTS source_fetch_dispatches (
    run_id        uuid PRIMARY KEY,
    source_id     uuid NOT NULL REFERENCES sources (id) ON DELETE CASCADE,
    dispatch_kind varchar(16) NOT NULL,
    push_state    varchar(16) NOT NULL DEFAULT 'pending',
    attempts      integer NOT NULL DEFAULT 0,
    claimed_by    uuid,
    visible_at    timestamptz,
    enqueued_at   timestamptz,
    last_error    text,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

-- Recovery scans: re-claim expired 'pushing' rows and retry failed 'pending' rows;
-- also detect 'enqueued' rows whose worker never produced a run row.
CREATE INDEX IF NOT EXISTS idx_fetch_dispatch_recovery
    ON source_fetch_dispatches (push_state, visible_at, attempts);

CREATE INDEX IF NOT EXISTS idx_fetch_dispatch_source
    ON source_fetch_dispatches (source_id, created_at DESC);
