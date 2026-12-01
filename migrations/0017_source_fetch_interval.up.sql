-- 0017_source_fetch_interval (up) — user-requested fetch scheduling controls.
--
-- Two levels of fetch cadence:
--   * GLOBAL: configs key `fetch_interval_minutes` (default 5 min). Without per-source
--     overrides this reproduces the old hard-coded 300 s tick.
--   * PER-SOURCE: `sources.interval_minutes` (nullable). NULL = use the global value;
--     a positive value overrides it for that source only.
--
-- `sources.last_fetched_at` records when the scheduler last DISPATCHED a fetch for the
-- source. The scheduler enqueues a source only when
--   last_fetched_at IS NULL OR now() - last_fetched_at >= effective_interval.
-- It is stamped at dispatch (at-least-once): a fetch that fails is simply retried on
-- the next due tick, which matches the existing at-least-once fetch semantics.
ALTER TABLE sources
    ADD COLUMN IF NOT EXISTS interval_minutes integer,
    ADD COLUMN IF NOT EXISTS last_fetched_at timestamptz;

-- Seed the global cadence (idempotent; keep any operator-set value).
INSERT INTO configs (key, value) VALUES ('fetch_interval_minutes', '5')
    ON CONFLICT (key) DO NOTHING;
