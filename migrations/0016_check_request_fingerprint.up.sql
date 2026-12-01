-- 0016_check_request_fingerprint (up) — M3.1-4: bind an idempotency key to the
-- request it was first used with.
--
-- Before this migration, `idempotency_key` was used verbatim as the period label
-- (`manual-<key>`) and every request with that key mapped to the SAME run_id set.
-- Re-sending the key with DIFFERENT node_ids / batch_size was silently accepted:
-- the new request's nodes were ignored (the existing rows won the claim) yet the API
-- still returned 202, so the caller believed a different check had been enqueued.
--
-- `request_fingerprint` is a sha256 over the CANONICAL request (sorted node_ids +
-- batch_size), written atomically with the first claim of each run row. A later
-- request with the same key but a different fingerprint is rejected with 409 BEFORE
-- any push happens — "same key = same logical request" becomes enforceable.
--
-- NULL is intentional: it means "no fingerprint was recorded" (a run created by the
-- periodic scheduler, or by a pre-0016 caller). Such a row is compatible with ANY
-- request, so upgrading does not invalidate in-flight manual triggers.
ALTER TABLE check_runs
    ADD COLUMN IF NOT EXISTS request_fingerprint text;
