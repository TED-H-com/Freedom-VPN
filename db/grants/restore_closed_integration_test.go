//go:build integration

package grants

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/entitlement"
	"github.com/TED-H-com/Freedom-VPN/internal/members"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestLogicalRestore_AccountClosedAfterBackupClosesAgain runs the restore order
// for an account closed after the restore point (restore-drill.md step 3.2 and
// step 6.2b, backups.md Step 7.1) across a real logical dump and restore with
// the production role stand-ins.
//
// On the source, a member with an admin grant, an active subscription row, an
// authorized device and an open binding is backed up by pg_dump as fvpn_backup.
// The subscription is then canceled and the account closed, which the backup
// does not hold. pg_restore as the migrator brings the account back open. As
// fvpn_control, the operator suspends it, the subscription row is updated as the
// billing catch-up would, and the account is closed again: its device and
// binding end and a closed entitlement change is queued. members.Service.Close
// does not read subscriptions, so this test only follows the documented order;
// TestCloseCommandAfterRestoredSuspension checks that fvpn-member-admin close
// refuses while the restored subscription is still active. The second close
// records its own closed_at, later than the first, so the closed-member window
// runs from the second close. The retention purge, as fvpn_retention, then
// clears an account closed before the backup and keeps the re-closed one.
func TestLogicalRestore_AccountClosedAfterBackupClosesAgain(t *testing.T) {
	o := newOwnerDB(t)
	tools := findPGTools(t, o.pool)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := db.Migrate(ctx, o.owner); err != nil {
		t.Fatalf("migrate source as the schema owner: %v", err)
	}
	if err := ApplySQL(ctx, o.owner, o.script(RuntimeSQL)); err != nil {
		t.Fatalf("runtime.sql on the source: %v", err)
	}

	admin, member, plan, revision, group, device, sub, closedEarlier := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(pool *pgxpool.Pool, sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%v\n%s", err, sql)
		}
	}
	exec(o.pool, `INSERT INTO admin_identities (id, issuer, client_scope, subject) VALUES ($1, 'https://idp.example.com', 'admin', 'TEST-admin')`, admin)
	exec(o.pool, `INSERT INTO members (id, email, display_name, status) VALUES ($1, 'member@example.com', 'TEST ONLY', 'active')`, member)
	exec(o.pool, `INSERT INTO members (id, email, display_name, status, closed_at) VALUES ($1, 'closed@example.com', 'TEST ONLY closed', 'closed', '2001-01-01T00:00:00Z')`, closedEarlier)
	exec(o.pool, `INSERT INTO plans (id, code) VALUES ($1, 'test')`, plan)
	exec(o.pool, `INSERT INTO plan_revisions (id, plan_id, revision, device_limit, exit_group_ids, schema_version, payload) VALUES ($1, $2, 1, 3, $3, 1, '{}')`, revision, plan, []uuid.UUID{group})

	engine, err := entitlement.NewStore(entitlement.TestConfig())
	if err != nil {
		t.Fatal(err)
	}
	actor := entitlement.Actor{ID: admin, Role: "admin", RequestID: uuid.New()}
	command := func() entitlement.Command { return entitlement.Command{Actor: actor, Key: uuid.New()} }
	source := members.Service{Pool: rolePool(t, o.dsn, o.role("fvpn_control")), Entitlements: engine}
	if _, err := source.Grant(ctx, command(), member, api.GrantCreateRequest{
		Source: api.GrantSourceAdminGrant, ValidUntil: time.Now().Add(30 * 24 * time.Hour), Reason: "TEST ONLY grant", PlanRevisionId: &revision,
	}); err != nil {
		t.Fatalf("grant on the source as fvpn_control: %v", err)
	}
	now := time.Now().UTC()
	exec(o.pool, `INSERT INTO member_devices (id, member_id, deployment_id, peer_id, status, authorized_at) VALUES ($1, $2, 'nb-main', 'peer-test', 'authorized', $3)`, device, member, now.Add(-time.Hour))
	exec(o.pool, `INSERT INTO device_bindings (device_id, member_id, overlay_scope, overlay_ip, binding_revision, valid_from, valid_until, peer_ref)
		VALUES ($1, $2, 'overlay-main', '100.64.0.42', 1, $3, $4, 'peer-test')`, device, member, now.Add(-time.Hour), now.Add(365*24*time.Hour))
	exec(o.pool, `INSERT INTO subscriptions (id, member_id, provider, external_subscription_id, external_customer_id, plan_revision_id, provider_status, is_active)
		VALUES ($1, $2, 'stripe', 'sub_test', 'cus_test', $3, 'active', true)`, sub, member, revision)

	// The backup point.
	atBackup, err := source.Get(ctx, actor, member)
	if err != nil {
		t.Fatal(err)
	}
	if atBackup.Status != "active" || atBackup.AuthorizedDevices != 1 || atBackup.Entitlement == nil || atBackup.Entitlement.State != "active" {
		t.Fatalf("source at the backup point: status %s, devices %d, entitlement %+v; want an active account with its device", atBackup.Status, atBackup.AuthorizedDevices, atBackup.Entitlement)
	}
	dump := runTool(ctx, t, o.dsn, nil, tools.dump, "--format=custom", "--no-password", "--role="+o.role("fvpn_backup"))
	if len(dump) < 1024 || !bytes.HasPrefix(dump, []byte("PGDMP")) {
		t.Fatalf("pg_dump wrote %d bytes, not a custom-format archive", len(dump))
	}

	// After the backup the member cancels and the account is closed.
	exec(o.pool, `UPDATE subscriptions SET provider_status = 'canceled', is_active = false, resource_version = resource_version + 1 WHERE id = $1`, sub)
	if _, err := source.Close(ctx, command(), member, &atBackup.ResourceVersion, "TEST ONLY closed after the backup"); err != nil {
		t.Fatalf("close on the source: %v", err)
	}
	firstClose, err := source.Get(ctx, actor, member)
	if err != nil {
		t.Fatal(err)
	}
	if firstClose.Status != "closed" || firstClose.ClosedAt == nil {
		t.Fatalf("source after close: status %s, closed_at %v", firstClose.Status, firstClose.ClosedAt)
	}

	// Restore the backup as the migrator into a prepared database, as Phase 2 does.
	target, targetDSN := dbtest.NewUnmigratedWithDSN(t)
	o.prepare(t, target)
	targetOwner := o.ownerPool(t, targetDSN)
	if out, err := restoreArchive(ctx, t, o, tools, targetDSN, dump); err != nil {
		t.Fatalf("pg_restore: %v\n%s", err, out)
	}
	if err := db.Migrate(ctx, targetOwner); err != nil {
		t.Fatalf("fvpn-migrate up on the restored database: %v", err)
	}
	if err := ApplySQL(ctx, targetOwner, o.script(RuntimeSQL)); err != nil {
		t.Fatalf("runtime.sql on the restored database: %v", err)
	}
	restored := members.Service{Pool: rolePool(t, targetDSN, o.role("fvpn_control")), Entitlements: engine}

	queued := func(state string) int {
		t.Helper()
		var n int
		if err := target.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE event_type = 'member.entitlement_changed' AND aggregate_id = $1 AND payload->>'state' = $2`,
			member, state).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	deviceState := func() (string, bool) {
		t.Helper()
		var status string
		var open bool
		if err := target.QueryRow(ctx, `SELECT d.status, b.valid_until > clock_timestamp() FROM member_devices d JOIN device_bindings b ON b.device_id = d.id WHERE d.id = $1`,
			device).Scan(&status, &open); err != nil {
			t.Fatal(err)
		}
		return status, open
	}
	subscription := func() (string, bool) {
		t.Helper()
		var status string
		var active bool
		if err := target.QueryRow(ctx, `SELECT provider_status, is_active FROM subscriptions WHERE id = $1`, sub).Scan(&status, &active); err != nil {
			t.Fatal(err)
		}
		return status, active
	}

	// The account comes back open, with its device, binding and active subscription row.
	back, err := restored.Get(ctx, actor, member)
	if err != nil {
		t.Fatalf("read the restored member as fvpn_control: %v", err)
	}
	if back.Status != "active" || back.ClosedAt != nil || back.AuthorizedDevices != 1 || back.Entitlement == nil ||
		back.Entitlement.State != atBackup.Entitlement.State || back.Entitlement.Revision != atBackup.Entitlement.Revision || back.ResourceVersion != atBackup.ResourceVersion {
		t.Fatalf("restored member: status %s, closed_at %v, devices %d, entitlement %+v; want the open account the backup holds",
			back.Status, back.ClosedAt, back.AuthorizedDevices, back.Entitlement)
	}
	if status, open := deviceState(); status != "authorized" || !open {
		t.Fatalf("restored device %s, binding open %v; want authorized and open", status, open)
	}
	if status, active := subscription(); status != "active" || !active {
		t.Fatalf("restored subscription %s (active %v); want the active subscription the backup holds", status, active)
	}
	if n := queued("closed"); n != 0 {
		t.Fatalf("restored database holds %d closed entitlement changes; the backup predates the close", n)
	}

	// Step 3.2: suspend the account before the worker starts.
	suspend, reason := true, "Reapply recorded post-restore closure"
	change, err := restored.Patch(ctx, command(), member, &back.ResourceVersion, api.MemberPatch{AdminSuspended: &suspend, SuspensionReason: &reason})
	if err != nil || change.OperationID == nil {
		t.Fatalf("suspend the restored member as fvpn_control: %+v %v", change, err)
	}
	suspended, err := restored.Get(ctx, actor, member)
	if err != nil {
		t.Fatal(err)
	}
	if suspended.Status != "suspended" || !suspended.AdminSuspended || suspended.Entitlement == nil || suspended.Entitlement.State != "suspended" {
		t.Fatalf("restored member after suspension: status %s, admin_suspended %v, entitlement %+v", suspended.Status, suspended.AdminSuspended, suspended.Entitlement)
	}
	if n := queued("suspended"); n != 1 {
		t.Fatalf("queued %d suspended entitlement changes, want 1", n)
	}
	// The subscription is still active until the billing catch-up, which is
	// where fvpn-member-admin close refuses (TestCloseCommandAfterRestoredSuspension).
	if status, _ := subscription(); status != "active" {
		t.Fatalf("subscription before the billing catch-up is %s; want active", status)
	}

	// Step 6.2b: the billing catch-up records the cancellation (here an UPDATE in
	// its place), then the account is closed again with the version show printed.
	exec(target, `UPDATE subscriptions SET provider_status = 'canceled', is_active = false, resource_version = resource_version + 1 WHERE id = $1`, sub)
	if _, err := restored.Close(ctx, command(), member, &suspended.ResourceVersion, "Reapply recorded post-restore closure"); err != nil {
		t.Fatalf("close the restored member again as fvpn_control: %v", err)
	}
	closed, err := restored.Get(ctx, actor, member)
	if err != nil {
		t.Fatal(err)
	}
	if closed.Status != "closed" || closed.ClosedAt == nil || closed.AuthorizedDevices != 0 || closed.Entitlement == nil || closed.Entitlement.State != "closed" ||
		closed.ResourceVersion <= suspended.ResourceVersion {
		t.Fatalf("restored member after the second close: status %s, closed_at %v, devices %d, entitlement %+v",
			closed.Status, closed.ClosedAt, closed.AuthorizedDevices, closed.Entitlement)
	}
	var deviceStatus string
	var ended bool
	if err := target.QueryRow(ctx, `SELECT d.status, b.valid_until <= m.closed_at FROM member_devices d JOIN device_bindings b ON b.device_id = d.id
		JOIN members m ON m.id = d.member_id WHERE d.id = $1`, device).Scan(&deviceStatus, &ended); err != nil {
		t.Fatal(err)
	}
	if deviceStatus != "closed" || !ended {
		t.Fatalf("device after the second close %s, binding ended by the close %v; want closed and ended", deviceStatus, ended)
	}
	var atRevision int
	if err := target.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE event_type = 'member.entitlement_changed' AND aggregate_id = $1
		AND aggregate_version = $2 AND payload->>'state' = 'closed'`, member, closed.Entitlement.Revision.String()).Scan(&atRevision); err != nil || atRevision != 1 {
		t.Fatalf("queued %d closed entitlement changes at revision %s (%v), want 1", atRevision, closed.Entitlement.Revision, err)
	}
	if !closed.ClosedAt.After(*firstClose.ClosedAt) {
		t.Fatalf("second close recorded closed_at %v, not after the first close at %v", closed.ClosedAt, firstClose.ClosedAt)
	}

	// The retention purge, as fvpn_retention at the latest cutoff the policy
	// allows, clears the account closed before the backup and keeps the
	// re-closed one, whose window runs from the second close.
	purge := func(cutoff time.Time) (int64, error) {
		tx, err := target.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+pgx.Identifier{o.role("fvpn_retention")}.Sanitize()); err != nil {
			t.Fatal(err)
		}
		var n int64
		if err := tx.QueryRow(ctx, `SELECT purge_retained('closed_members', $1, 'TEST ONLY post-restore purge')`, cutoff).Scan(&n); err != nil {
			return 0, err
		}
		return n, tx.Commit(ctx)
	}
	var earliest time.Time
	if err := target.QueryRow(ctx, `SELECT clock_timestamp() - make_interval(days => closed_member_days) FROM retention_config
		WHERE id = '00000000-0000-0000-0000-000000000002'`).Scan(&earliest); err != nil {
		t.Fatal(err)
	}
	cleared, err := purge(earliest)
	if err != nil {
		t.Fatalf("purge_retained closed_members on the restored database: %v", err)
	}
	personal := func(id uuid.UUID) (bool, bool) {
		t.Helper()
		var email *string
		var at *time.Time
		if err := target.QueryRow(ctx, `SELECT email, personal_data_cleared_at FROM members WHERE id = $1`, id).Scan(&email, &at); err != nil {
			t.Fatal(err)
		}
		return email != nil, at != nil
	}
	if hasEmail, wasCleared := personal(closedEarlier); cleared != 1 || hasEmail || !wasCleared {
		t.Errorf("purge cleared %d members; the account closed before the backup keeps its email %v (cleared %v)", cleared, hasEmail, wasCleared)
	}
	if hasEmail, wasCleared := personal(member); !hasEmail || wasCleared {
		t.Errorf("purge cleared the re-closed account before its window passed: email kept %v, cleared %v", hasEmail, wasCleared)
	}
}
