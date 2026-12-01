-- 0016_check_request_fingerprint (down) — roll back ONLY what this migration added.
ALTER TABLE check_runs
    DROP COLUMN IF EXISTS request_fingerprint;
