//go:build integration

package db_test

import (
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// closedMember is one seeded member row and its personal fields.
type closedMember struct {
	email, displayName, notes string
	suspensionReason          *string
	cleared                   bool
	resourceVersion           string
}

func readClosedMember(t *testing.T, p *pgxpool.Pool, id uuid.UUID) closedMember {
	t.Helper()
	var m closedMember
	var email *string
	if err := p.QueryRow(t.Context(), `SELECT email, display_name, notes, suspension_reason,
  personal_data_cleared_at IS NOT NULL, resource_version::text FROM members WHERE id=$1`, id).
		Scan(&email, &m.displayName, &m.notes, &m.suspensionReason, &m.cleared, &m.resourceVersion); err != nil {
		t.Fatal(err)
	}
	if email != nil {
		m.email = *email
	}
	return m
}

// §16.4: once a closed member's closed_at is older than the cutoff, the
// closed_members target clears its personal fields and its device names and
// drops its browser sessions. The member UUID, status, closure and device rows
// stay, the clear is audited and idempotent, and the database refuses to set
// the fields again.
func TestClosedMembersRetentionClearsPersonalFields(t *testing.T) {
	p := dbtest.New(t)
	old, recent, active := uuid.New(), uuid.New(), uuid.New()
	exec(t, p, `INSERT INTO members(id,email,display_name,notes,status,closed_at,admin_suspended,suspension_reason,suspended_at)
  VALUES($1,'old@example.com','TEST ONLY Old Member','TEST ONLY admin note','closed',now()-interval '40 days',true,'TEST ONLY suspension reason',now()-interval '50 days')`, old)
	exec(t, p, `INSERT INTO members(id,email,display_name,notes,status,closed_at)
  VALUES($1,'recent@example.com','TEST ONLY Recent Member','TEST ONLY recent note','closed',now()-interval '5 days')`, recent)
	exec(t, p, `INSERT INTO members(id,email,display_name,notes,status) VALUES($1,'active@example.com','TEST ONLY Active Member','','active')`, active)
	oldDevice, recentDevice := uuid.New(), uuid.New()
	exec(t, p, `INSERT INTO member_devices(id,member_id,deployment_id,peer_id,name,status,closed_at)
  VALUES($1,$2,'TEST-deployment','TEST-peer-old','TEST ONLY old-phone','closed',now()-interval '40 days')`, oldDevice, old)
	exec(t, p, `INSERT INTO member_devices(id,member_id,deployment_id,peer_id,name,status,closed_at)
  VALUES($1,$2,'TEST-deployment','TEST-peer-recent','TEST ONLY recent-laptop','closed',now()-interval '5 days')`, recentDevice, recent)
	exec(t, p, `INSERT INTO browser_sessions(token_hash,member_id,role,display_label,mfa_verified,authenticated_at,absolute_expires_at)
  VALUES(decode(repeat('ab',32),'hex'),$1,'member','TEST ONLY Old Member',false,now(),now()+interval '1 hour')`, old)
	exec(t, p, `INSERT INTO browser_sessions(token_hash,member_id,role,display_label,mfa_verified,authenticated_at,absolute_expires_at)
  VALUES(decode(repeat('cd',32),'hex'),$1,'member','TEST ONLY Recent Member',false,now(),now()+interval '1 hour')`, recent)
	before := readClosedMember(t, p, old)

	// A cutoff newer than retention_config.closed_member_days (30) is refused
	// and changes nothing.
	_, err := p.Exec(t.Context(), `SELECT purge_retained('closed_members',now()-interval '29 days','TEST too early')`)
	sqlError(t, err, "22023", "")
	if got := readClosedMember(t, p, old); got.cleared || got.email != "old@example.com" {
		t.Fatalf("a refused cutoff changed the member: %+v", got)
	}
	reviewCount(t, p, `SELECT count(*) FROM audit_events WHERE action='retention.purge'`, 0)

	reviewCount(t, p, `SELECT purge_retained('closed_members',now()-interval '31 days','TEST closed member clear')`, 1)
	got := readClosedMember(t, p, old)
	if !got.cleared || got.email != "" || got.displayName != "" || got.notes != "" || got.suspensionReason != nil {
		t.Fatalf("closed member not cleared: %+v", got)
	}
	if got.resourceVersion == before.resourceVersion {
		t.Fatal("clearing did not advance the member's resource_version")
	}
	// Status, closure, suspension state and the device row itself stay.
	reviewCount(t, p, `SELECT count(*) FROM members WHERE id=$1 AND status='closed' AND admin_suspended AND suspended_at IS NOT NULL
  AND closed_at < now()-interval '39 days'`, 1, old)
	reviewCount(t, p, `SELECT count(*) FROM member_devices WHERE id=$1 AND name='' AND peer_id='TEST-peer-old' AND status='closed'`, 1, oldDevice)
	reviewCount(t, p, `SELECT count(*) FROM browser_sessions WHERE member_id=$1`, 0, old)
	// A member closed within the window, and an active member, keep everything.
	if r := readClosedMember(t, p, recent); r.cleared || r.email != "recent@example.com" || r.displayName != "TEST ONLY Recent Member" || r.notes != "TEST ONLY recent note" {
		t.Fatalf("recently closed member changed: %+v", r)
	}
	if a := readClosedMember(t, p, active); a.cleared || a.email != "active@example.com" {
		t.Fatalf("active member changed: %+v", a)
	}
	reviewCount(t, p, `SELECT count(*) FROM member_devices WHERE id=$1 AND name='TEST ONLY recent-laptop'`, 1, recentDevice)
	reviewCount(t, p, `SELECT count(*) FROM browser_sessions WHERE member_id=$1`, 1, recent)

	// A second run clears nothing more and still writes its audit row.
	reviewCount(t, p, `SELECT purge_retained('closed_members',now()-interval '31 days','TEST closed member clear')`, 0)
	reviewRetentionAudit(t, p, "closed_members", "1", "0")

	// The database keeps a cleared member's fields empty and its mark set, and
	// refuses the mark on a member that is not closed.
	for _, q := range []string{
		`UPDATE members SET email='again@example.com' WHERE id=$1`,
		`UPDATE members SET display_name='TEST ONLY again' WHERE id=$1`,
		`UPDATE members SET notes='TEST ONLY again' WHERE id=$1`,
		`UPDATE members SET personal_data_cleared_at=NULL WHERE id=$1`,
		`UPDATE members SET personal_data_cleared_at=now() WHERE id=$1`,
	} {
		_, err := p.Exec(t.Context(), q, old)
		sqlError(t, err, "23514", "")
	}
	_, err = p.Exec(t.Context(), `UPDATE members SET personal_data_cleared_at=now(), email=NULL, display_name='', notes='' WHERE id=$1`, active)
	sqlError(t, err, "23514", "")

	// Other targets are still refused unless approved.
	_, err = p.Exec(t.Context(), `SELECT purge_retained('members',now()-interval '400 days','TEST unapproved')`)
	sqlError(t, err, "22023", "")
}

// A closed member whose device is somehow still authorized is skipped, so a
// cleared member never keeps a device name.
func TestClosedMembersRetentionSkipsAuthorizedDevice(t *testing.T) {
	p := dbtest.New(t)
	member, device := uuid.New(), uuid.New()
	exec(t, p, `INSERT INTO members(id,email,display_name,status,closed_at) VALUES($1,'skip@example.com','TEST ONLY Skip','closed',now()-interval '40 days')`, member)
	tx, err := p.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	// The authorization triggers refuse this state, which is the point: it can
	// only arise from an inconsistency, so the test sets it up with them off.
	if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
		t.Skipf("cannot disable triggers for the setup: %v", err)
	}
	if _, err := tx.Exec(t.Context(), `INSERT INTO member_devices(id,member_id,deployment_id,peer_id,name,status,authorized_at)
  VALUES($1,$2,'TEST-deployment','TEST-peer-skip','TEST ONLY skip-phone','authorized',now()-interval '60 days')`, device, member); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	reviewCount(t, p, `SELECT purge_retained('closed_members',now()-interval '31 days','TEST closed member clear')`, 0)
	if m := readClosedMember(t, p, member); m.cleared || m.email != "skip@example.com" {
		t.Fatalf("member with an authorized device was cleared: %+v", m)
	}
	reviewCount(t, p, `SELECT count(*) FROM member_devices WHERE id=$1 AND name='TEST ONLY skip-phone'`, 1, device)
}
