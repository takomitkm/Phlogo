-- 0017_source_fetch_interval (down) — roll back ONLY what this migration added.
-- Delete the config key only if it still holds the value this migration seeded, so a
-- value an operator deliberately changed is not silently removed by a downgrade.
DELETE FROM configs WHERE key = 'fetch_interval_minutes' AND value = '5';
ALTER TABLE sources
    DROP COLUMN IF EXISTS last_fetched_at,
    DROP COLUMN IF EXISTS interval_minutes;
