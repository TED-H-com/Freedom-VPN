//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/db/grants"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/entitlement"
	"github.com/TED-H-com/Freedom-VPN/internal/members"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
)

var runtimeRole = regexp.MustCompile(`\bfvpn_(control|worker|recovery|retention|backup)\b`)

// controlPool applies db/grants/runtime.sql to cluster-unique stand-ins for the
// runtime roles and returns a pool whose sessions run as the fvpn_control
// stand-in, so the commands run with the grants production gives them. If the
// test user cannot create roles, it returns pool itself.
func controlPool(t *testing.T, pool *pgxpool.Pool) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	var canCreate bool
	if err := pool.QueryRow(ctx, `SELECT rolsuper OR rolcreaterole FROM pg_roles WHERE rolname = current_user`).Scan(&canCreate); err != nil {
		t.Fatal(err)
	}
	if !canCreate {
		t.Log("the test database user cannot create roles; running as that user instead of fvpn_control")
		return pool
	}
	b := make([]byte, 5)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	suffix := hex.EncodeToString(b)
	var names []string
	for _, r := range append(slices.Clone(grants.Roles), "fvpn_backup") {
		names = append(names, pgx.Identifier{r + "_" + suffix}.Sanitize())
	}
	t.Cleanup(func() {
		list := strings.Join(names, ", ")
		if _, err := pool.Exec(context.Background(), "DROP OWNED BY "+list); err != nil {
			t.Errorf("drop owned by test roles: %v", err)
		}
		if _, err := pool.Exec(context.Background(), "DROP ROLE IF EXISTS "+list); err != nil {
			t.Errorf("drop test roles: %v", err)
		}
	})
	for _, n := range names {
		if _, err := pool.Exec(ctx, "CREATE ROLE "+n+" NOLOGIN"); err != nil {
			t.Fatalf("create role: %v", err)
		}
	}
	if err := grants.ApplySQL(ctx, pool, runtimeRole.ReplaceAllString(grants.RuntimeSQL, "${0}_"+suffix)); err != nil {
		t.Fatalf("apply runtime.sql: %v", err)
	}
	cfg := pool.Config()
	role := pgx.Identifier{"fvpn_control_" + suffix}.Sanitize()
	cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		_, err := c.Exec(ctx, "SET ROLE "+role)
		return err
	}
	rp, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rp.Close)
	return rp
}

// TestCloseCommandAgainstSchema runs the commands as fvpn_control against the
// migrated schema. close refuses while the member's subscription is active and
// with a stale version, changing nothing. Once the subscription is canceled it
// closes the account, the member's device and its binding, recomputes the
// entitlement to closed, queues the entitlement change, records the operation and
// audits the close under the administrator. A second close changes nothing.
func TestCloseCommandAgainstSchema(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	admin, member, plan, revision, group, device := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	sub := uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", strings.Fields(sql)[0], err)
		}
	}
	exec(`INSERT INTO admin_identities (id, issuer, client_scope, subject) VALUES ($1, 'https://idp.example.com', 'admin', 'TEST-admin')`, admin)
	exec(`INSERT INTO members (id, email, display_name, status) VALUES ($1, 'member@example.com', 'TEST ONLY', 'active')`, member)
	exec(`INSERT INTO plans (id, code) VALUES ($1, 'test')`, plan)
	exec(`INSERT INTO plan_revisions (id, plan_id, revision, device_limit, exit_group_ids, schema_version, payload) VALUES ($1, $2, 1, 3, $3, 1, '{}')`, revision, plan, []uuid.UUID{group})

	// An active grant gives the member an active entitlement, as a payment would.
	engine, err := entitlement.NewStore(entitlement.TestConfig())
	if err != nil {
		t.Fatal(err)
	}
	seed := members.Service{Pool: pool, Entitlements: engine}
	grantActor := entitlement.Actor{ID: admin, Role: "admin", RequestID: uuid.New()}
	if _, err := seed.Grant(ctx, entitlement.Command{Actor: grantActor, Key: uuid.New()}, member, api.GrantCreateRequest{
		Source: api.GrantSourceAdminGrant, ValidUntil: time.Now().Add(30 * 24 * time.Hour), Reason: "TEST ONLY grant", PlanRevisionId: &revision,
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	exec(`INSERT INTO member_devices (id, member_id, deployment_id, peer_id, status, authorized_at) VALUES ($1, $2, 'nb-main', 'peer-test', 'authorized', $3)`, device, member, now.Add(-time.Hour))
	exec(`INSERT INTO device_bindings (device_id, member_id, overlay_scope, overlay_ip, binding_revision, valid_from, valid_until, peer_ref)
		VALUES ($1, $2, 'overlay-main', '100.64.0.41', 1, $3, $4, 'peer-test')`, device, member, now.Add(-time.Hour), now.Add(365*24*time.Hour))
	exec(`INSERT INTO subscriptions (id, member_id, provider, external_subscription_id, external_customer_id, plan_revision_id, provider_status, is_active)
		VALUES ($1, $2, 'stripe', 'sub_test', 'cus_test', $3, 'active', true)`, sub, member, revision)

	cp := controlPool(t, pool)
	s := newDBStore(cp, engine)
	open := func(context.Context, string) (store, func(), error) { return s, func() {}, nil }
	var stdout, stderr bytes.Buffer
	cmd := func(args ...string) error {
		t.Helper()
		stdout.Reset()
		stderr.Reset()
		return run(ctx, append([]string{"-config", "control.json"}, args...), &stdout, &stderr, open)
	}
	show := func() memberView {
		t.Helper()
		if err := cmd("show", "-member", member.String()); err != nil {
			t.Fatal(err)
		}
		var v memberView
		if err := json.Unmarshal(stdout.Bytes(), &v); err != nil {
			t.Fatalf("show output %s: %v", stdout.String(), err)
		}
		return v
	}

	// Rows written before migration 00120 keep an empty projection until the
	// sweep rewrites them; show reads the state column, which is always set.
	exec(`UPDATE entitlements SET projection = '{}' WHERE member_id = $1`, member)
	before := show()
	if before.Status != "active" || before.AuthorizedDevices != 1 || before.Entitlement == nil || before.Entitlement.State != "active" ||
		len(before.Subscriptions) != 1 || before.Subscriptions[0].ProviderStatus != "active" || !before.Subscriptions[0].Primary {
		t.Fatalf("show before close: %s", stdout.String())
	}
	if strings.Contains(stdout.String(), "member@example.com") || strings.Contains(stdout.String(), "TEST ONLY") {
		t.Fatalf("show prints personal fields: %s", stdout.String())
	}
	version := before.ResourceVersion.String()
	closeArgs := func(v string) []string {
		return []string{"close", "-member", member.String(), "-actor", admin.String(), "-version", v, "-reason", "Member asked to close the account"}
	}

	if err := cmd(closeArgs(version)...); err == nil || !strings.Contains(err.Error(), sub.String()+" (stripe status active)") {
		t.Fatalf("close with an active subscription: %v", err)
	}
	exec(`UPDATE subscriptions SET provider_status = 'canceled', is_active = false, resource_version = resource_version + 1 WHERE id = $1`, sub)
	if err := cmd(closeArgs("99")...); err == nil || !strings.Contains(err.Error(), "is at resource_version "+version+", not 99") {
		t.Fatalf("close with a stale version: %v", err)
	}
	if err := cmd("close", "-member", member.String(), "-actor", uuid.NewString(), "-version", version, "-reason", "r"); err == nil ||
		!strings.Contains(err.Error(), "is not an administrator identity") {
		t.Fatalf("close by a non-administrator: %v", err)
	}
	// The command checks the version before it calls the service; the service
	// checks it again under the row lock, and the command maps that refusal.
	if _, err := s.Close(ctx, closeInput{Member: member, Actor: admin, Version: before.ResourceVersion + 1, Reason: "r"}); !errors.Is(err, db.ErrVersionConflict) {
		t.Fatalf("service close with a stale version: %v", err)
	}
	if after := show(); after.Status != "active" || after.ResourceVersion != before.ResourceVersion || after.AuthorizedDevices != 1 {
		t.Fatalf("a refused close changed the member: %s", stdout.String())
	}

	if err := cmd(closeArgs(version)...); err != nil {
		t.Fatalf("close: %v (stderr %s)", err, stderr.String())
	}
	var res struct {
		MemberID    uuid.UUID `json:"member_id"`
		Status      string
		OperationID uuid.UUID `json:"operation_id"`
		Revision    string    `json:"entitlement_revision"`
		Replayed    bool
	}
	if err := json.Unmarshal(stdout.Bytes(), &res); err != nil || res.MemberID != member || res.Status != "closed" || res.OperationID == uuid.Nil || res.Replayed {
		t.Fatalf("close output %s: %v", stdout.String(), err)
	}
	closed := show()
	if closed.Status != "closed" || closed.ClosedAt == nil || closed.AuthorizedDevices != 0 || closed.Entitlement.State != "closed" ||
		closed.Entitlement.Revision.String() != res.Revision || closed.ResourceVersion <= before.ResourceVersion {
		t.Fatalf("show after close: %s", stdout.String())
	}

	var deviceStatus string
	var bindingOpen bool
	if err := pool.QueryRow(ctx, `SELECT d.status, b.valid_until > clock_timestamp() FROM member_devices d JOIN device_bindings b ON b.device_id = d.id WHERE d.id = $1`, device).Scan(&deviceStatus, &bindingOpen); err != nil {
		t.Fatal(err)
	}
	if deviceStatus != "closed" || bindingOpen {
		t.Fatalf("device %s, binding still open %v", deviceStatus, bindingOpen)
	}
	var queued, audited, operations int
	if err := pool.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM outbox_events WHERE event_type = 'member.entitlement_changed' AND aggregate_id = $1 AND aggregate_version = $2),
			(SELECT count(*) FROM audit_events WHERE action = 'member.close' AND actor = $3 AND actor_type = 'admin' AND resource = 'member:' || $1::text AND operation_id = $4),
			(SELECT count(*) FROM operations WHERE id = $4 AND kind = 'member.update' AND resource_id = $1)`,
		member, res.Revision, admin.String(), res.OperationID).Scan(&queued, &audited, &operations); err != nil {
		t.Fatal(err)
	}
	if queued != 1 || audited != 1 || operations != 1 {
		t.Fatalf("queued %d entitlement changes, %d audit events, %d operations; want one each", queued, audited, operations)
	}

	if err := cmd(closeArgs(closed.ResourceVersion.String())...); err != nil || !strings.Contains(stderr.String(), "was already closed; nothing changed") {
		t.Fatalf("second close: %v (stderr %s)", err, stderr.String())
	}
	if again := show(); again.ResourceVersion != closed.ResourceVersion || !again.ClosedAt.Equal(*closed.ClosedAt) {
		t.Fatalf("a second close changed the member: %s", stdout.String())
	}
}

// TestCloseCommandAfterRestoredSuspension follows the restore procedure for an
// account closed after the restore point. The snapshot brings the member back
// active with an active subscription, so the operator first re-applies an
// administrative suspension, which withdraws the entitlement before the worker
// starts. close still refuses while the restored subscription is active; once
// the billing catch-up records the cancellation, it closes the suspended
// account, its device and its binding, and recomputes the entitlement to closed.
func TestCloseCommandAfterRestoredSuspension(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	admin, member, plan, revision, group, device, sub := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", strings.Fields(sql)[0], err)
		}
	}
	exec(`INSERT INTO admin_identities (id, issuer, client_scope, subject) VALUES ($1, 'https://idp.example.com', 'admin', 'TEST-admin')`, admin)
	exec(`INSERT INTO members (id, email, display_name, status) VALUES ($1, 'member@example.com', 'TEST ONLY', 'active')`, member)
	exec(`INSERT INTO plans (id, code) VALUES ($1, 'test')`, plan)
	exec(`INSERT INTO plan_revisions (id, plan_id, revision, device_limit, exit_group_ids, schema_version, payload) VALUES ($1, $2, 1, 3, $3, 1, '{}')`, revision, plan, []uuid.UUID{group})
	engine, err := entitlement.NewStore(entitlement.TestConfig())
	if err != nil {
		t.Fatal(err)
	}
	svc := members.Service{Pool: pool, Entitlements: engine}
	actor := entitlement.Actor{ID: admin, Role: "admin", RequestID: uuid.New()}
	if _, err := svc.Grant(ctx, entitlement.Command{Actor: actor, Key: uuid.New()}, member, api.GrantCreateRequest{
		Source: api.GrantSourceAdminGrant, ValidUntil: time.Now().Add(30 * 24 * time.Hour), Reason: "TEST ONLY grant", PlanRevisionId: &revision,
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	exec(`INSERT INTO member_devices (id, member_id, deployment_id, peer_id, status, authorized_at) VALUES ($1, $2, 'nb-main', 'peer-test', 'authorized', $3)`, device, member, now.Add(-time.Hour))
	exec(`INSERT INTO device_bindings (device_id, member_id, overlay_scope, overlay_ip, binding_revision, valid_from, valid_until, peer_ref)
		VALUES ($1, $2, 'overlay-main', '100.64.0.42', 1, $3, $4, 'peer-test')`, device, member, now.Add(-time.Hour), now.Add(365*24*time.Hour))
	exec(`INSERT INTO subscriptions (id, member_id, provider, external_subscription_id, external_customer_id, plan_revision_id, provider_status, is_active)
		VALUES ($1, $2, 'stripe', 'sub_test', 'cus_test', $3, 'active', true)`, sub, member, revision)

	s := newDBStore(controlPool(t, pool), engine)
	open := func(context.Context, string) (store, func(), error) { return s, func() {}, nil }
	var stdout, stderr bytes.Buffer
	cmd := func(args ...string) error {
		t.Helper()
		stdout.Reset()
		stderr.Reset()
		return run(ctx, append([]string{"-config", "control.json"}, args...), &stdout, &stderr, open)
	}
	show := func() memberView {
		t.Helper()
		if err := cmd("show", "-member", member.String()); err != nil {
			t.Fatal(err)
		}
		var v memberView
		if err := json.Unmarshal(stdout.Bytes(), &v); err != nil {
			t.Fatalf("show output %s: %v", stdout.String(), err)
		}
		return v
	}
	closeArgs := func(v decstr.U64) []string {
		return []string{"close", "-member", member.String(), "-actor", admin.String(), "-version", v.String(), "-reason", "Reapply recorded post-restore closure"}
	}

	// Re-apply the suspension as PATCH /api/v1/admin/members/{id} does.
	restored := show()
	suspend, reason := true, "Reapply recorded post-restore closure"
	change, err := svc.Patch(ctx, entitlement.Command{Actor: actor, Key: uuid.New()}, member, &restored.ResourceVersion, api.MemberPatch{AdminSuspended: &suspend, SuspensionReason: &reason})
	if err != nil || change.OperationID == nil {
		t.Fatalf("suspend: %+v %v", change, err)
	}
	suspended := show()
	if suspended.Status != "suspended" || !suspended.AdminSuspended || suspended.Entitlement == nil || suspended.Entitlement.State != "suspended" {
		t.Fatalf("show after suspension: %s", stdout.String())
	}

	if err := cmd(closeArgs(suspended.ResourceVersion)...); err == nil || !strings.Contains(err.Error(), sub.String()+" (stripe status active)") {
		t.Fatalf("close of the suspended member with the restored subscription active: %v", err)
	}
	if again := show(); again.ResourceVersion != suspended.ResourceVersion || again.ClosedAt != nil {
		t.Fatalf("a refused close changed the suspended member: %s", stdout.String())
	}

	// The billing catch-up records the cancellation made after the restore point.
	exec(`UPDATE subscriptions SET provider_status = 'canceled', is_active = false, resource_version = resource_version + 1 WHERE id = $1`, sub)
	if err := cmd(closeArgs(suspended.ResourceVersion)...); err != nil {
		t.Fatalf("close of the suspended member: %v (stderr %s)", err, stderr.String())
	}
	closed := show()
	if closed.Status != "closed" || closed.ClosedAt == nil || closed.AuthorizedDevices != 0 || closed.Entitlement == nil || closed.Entitlement.State != "closed" ||
		closed.ResourceVersion <= suspended.ResourceVersion {
		t.Fatalf("show after close: %s", stdout.String())
	}
	var deviceStatus string
	var bindingOpen bool
	if err := pool.QueryRow(ctx, `SELECT d.status, b.valid_until > clock_timestamp() FROM member_devices d JOIN device_bindings b ON b.device_id = d.id WHERE d.id = $1`, device).Scan(&deviceStatus, &bindingOpen); err != nil {
		t.Fatal(err)
	}
	if deviceStatus != "closed" || bindingOpen {
		t.Fatalf("device %s, binding still open %v", deviceStatus, bindingOpen)
	}
	var queued int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE event_type = 'member.entitlement_changed' AND aggregate_id = $1 AND aggregate_version = $2 AND payload->>'state' = 'closed'`,
		member, closed.Entitlement.Revision.String()).Scan(&queued); err != nil || queued != 1 {
		t.Fatalf("queued %d closed entitlement changes (%v), want 1", queued, err)
	}
}
