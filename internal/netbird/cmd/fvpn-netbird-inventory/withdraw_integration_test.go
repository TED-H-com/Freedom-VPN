//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/audit"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/google/uuid"
)

// dbAudited makes the changes in the fake NetBird but checks the administrator
// and writes the audit events through the real database source.
type dbAudited struct {
	*fakeNetBird
	db dbSource
}

func (d dbAudited) IsAdmin(ctx context.Context, id uuid.UUID) (bool, error) {
	return d.db.IsAdmin(ctx, id)
}
func (d dbAudited) Audit(ctx context.Context, e audit.Entry) error { return d.db.Audit(ctx, e) }

// TestWithdrawalAuditAgainstSchema runs a withdrawal against the migrated
// schema: the administrator check reads admin_identities, and each change
// leaves one audit_events row naming the administrator, the record and the
// reason.
func TestWithdrawalAuditAgainstSchema(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO admin_identities (id, issuer, client_scope, subject) VALUES ($1, 'https://idp.example.com', 'admin', 'TEST-admin')`, adminID); err != nil {
		t.Fatal(err)
	}
	src := dbAudited{fakeNetBird: restored(), db: dbSource{pool: pool, writer: pool, deployment: "TEST-deployment"}}
	open := func(_ context.Context, _ string, write bool) (source, func(), error) {
		if !write {
			t.Fatal("withdrawal opened read-only")
		}
		return src, func() {}, nil
	}

	other := uuid.New()
	err := run(ctx, []string{"-config", "control.json", "-actor", other.String(), "-reason", "TEST ONLY", "-withdraw-peer", "ghost"}, &bytes.Buffer{}, open)
	if err == nil || !strings.Contains(err.Error(), "not an administrator identity") {
		t.Fatalf("unknown actor: %v", err)
	}

	var out bytes.Buffer
	if err := run(ctx, withdrawArgs("-withdraw-peer", "fenced", "-withdraw-peer", "ghost", "-disable-route", "exit-old", "-disable-route", "exit-ghost"), &out, open); err != nil {
		t.Fatalf("err = %v\n%s", err, out.String())
	}
	rows, err := pool.Query(ctx, `SELECT actor, actor_type, action, resource, result, before_diff, after_diff
		FROM audit_events WHERE action LIKE 'netbird_%' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type row struct {
		actor, actorType, action, resource, result string
		before, after                              json.RawMessage
	}
	var got []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.actor, &r.actorType, &r.action, &r.resource, &r.result, &r.before, &r.after); err != nil {
			t.Fatal(err)
		}
		got = append(got, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []struct{ action, resource, contains string }{
		{actionWithdrawPaidGroups, "member_device:" + devID, `"withdrawn_paid_groups": ["` + paidA + `"]`},
		{actionWithdrawPaidGroups, "fleet_config:" + fleetConfigID, `"peer_id": "ghost"`},
		{actionDisableRoute, "fleet_config:" + fleetConfigID, `"route_id": "exit-ghost"`},
		{actionDisableRoute, "node:" + nodeID, `"route_id": "exit-old"`},
	}
	if len(got) != len(want) {
		t.Fatalf("audit rows = %d: %+v", len(got), got)
	}
	for i, w := range want {
		r := got[i]
		if r.actor != adminID.String() || r.actorType != "admin" || r.result != "succeeded" || r.action != w.action || r.resource != w.resource {
			t.Fatalf("row %d = %+v, want %+v", i, r, w)
		}
		if !strings.Contains(string(r.after), w.contains) || !strings.Contains(string(r.after), `"reason": "TEST ONLY post-restore withdrawal"`) {
			t.Fatalf("row %d after_diff = %s, want %s", i, r.after, w.contains)
		}
	}
	if !strings.Contains(string(got[3].before), `"enabled": true`) || !strings.Contains(string(got[3].after), `"enabled": false`) {
		t.Fatalf("route diff = %s -> %s", got[3].before, got[3].after)
	}
}
