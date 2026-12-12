-- +goose Up
-- §17.4 step 5: the worker resumes only after recovery's withdrawals and sync
-- are in place. An operator hold makes that ordering part of the database: while
-- held is true, no worker claims outbox work, whatever the ledger mode, and a
-- worker that starts early (at boot, or by hand) waits. Schedules may still
-- enqueue. fvpn-usage-admin hold-worker and release-worker change the row and
-- append an audit event.
CREATE TABLE worker_hold (
 id UUID PRIMARY KEY CHECK(id = '00000000-0000-0000-0000-000000000197'),
 held BOOLEAN NOT NULL DEFAULT false,
 reason TEXT NOT NULL DEFAULT '',
 changed_by TEXT NOT NULL DEFAULT 'migration' CHECK(changed_by ~ '[^[:space:]]'),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 CONSTRAINT worker_hold_reason CHECK(NOT held OR reason ~ '[^[:space:]]')
);
INSERT INTO worker_hold(id) VALUES('00000000-0000-0000-0000-000000000197');
CREATE TRIGGER worker_hold_keep BEFORE DELETE OR TRUNCATE ON worker_hold FOR EACH STATEMENT EXECUTE FUNCTION forbid_delete();
CREATE TRIGGER worker_hold_updated BEFORE UPDATE ON worker_hold FOR EACH ROW EXECUTE FUNCTION touch_updated_at();
COMMENT ON TABLE worker_hold IS 'Project Spec §17.4 step 5; while held, no worker claims outbox work. See docs/control/WORKER.md.';

-- +goose Down
DROP TABLE worker_hold;
