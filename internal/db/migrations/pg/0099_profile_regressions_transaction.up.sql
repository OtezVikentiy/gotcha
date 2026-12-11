-- backward-compatible: no (DROP INDEX, ключ единственного открытого инцидента меняется)
-- Бакет детектора переезжает на (project_id, service, profile_type, transaction): открытые
-- инциденты посчитаны по смешанным транзакциям и после апгрейда заблокировали бы новые
-- потранзакционные инциденты той же функции — закрываем их, детектор откроет заново по свежей базе.
ALTER TABLE profile_regressions ADD COLUMN transaction text NOT NULL DEFAULT '';
UPDATE profile_regressions SET status = 'resolved', resolved_at = now() WHERE status = 'open';
DROP INDEX profile_regressions_one_open_idx;
CREATE UNIQUE INDEX profile_regressions_one_open_transaction_idx
    ON profile_regressions (project_id, service, profile_type, transaction, function) WHERE status = 'open';
