-- backward-compatible: no (DROP COLUMN transaction)
UPDATE profile_regressions
SET status = 'resolved', resolved_at = now()
WHERE status = 'open'
  AND id NOT IN (
    SELECT min(id) FROM profile_regressions
    WHERE status = 'open'
    GROUP BY project_id, service, profile_type, function
  );
DROP INDEX profile_regressions_one_open_transaction_idx;
CREATE UNIQUE INDEX profile_regressions_one_open_idx
    ON profile_regressions (project_id, service, profile_type, function) WHERE status = 'open';
ALTER TABLE profile_regressions DROP COLUMN transaction;
