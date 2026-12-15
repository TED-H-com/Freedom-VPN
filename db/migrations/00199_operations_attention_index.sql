-- +goose Up
-- §14.4, §17.1: the worker reads, with its outbox backlog, how many operations
-- are pending, running, failed or partially succeeded, and when each group last
-- changed, so the operator guide's daily check of failed or stuck operations can
-- be an alert. Succeeded and superseded operations are frozen and make up most
-- of the table, so the index holds only the four statuses that still need
-- attention and the read never scans the whole history.
CREATE INDEX operations_attention_idx ON operations(status, updated_at)
 WHERE status IN ('pending','running','failed','partially_succeeded');

-- +goose Down
DROP INDEX operations_attention_idx;
