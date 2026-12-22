//go:build integration

package devices

import (
	"errors"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/entitlement"
	"github.com/google/uuid"
)

func TestAT02_DevicePageParityAndFilterBinding(t *testing.T) {
	s, member, _ := setupDevices(t)
	ctx := t.Context()
	admin := deviceCommand("admin", uuid.New()).Actor
	owner := deviceCommand("member", member).Actor
	if _, err := s.ListAdmin(ctx, owner, AdminQuery{}); !errors.Is(err, entitlement.ErrForbidden) {
		t.Fatalf("member read admin list: %v", err)
	}
	if _, err := s.Pool.Exec(ctx, `INSERT INTO member_devices(member_id,deployment_id,peer_id)
 SELECT $1,'test',n::text FROM generate_series(1,3) n`, member); err != nil {
		t.Fatal(err)
	}
	q := AdminQuery{Member: &member, Status: "pending", Limit: 2}
	var cursor string
	for i, want := range []int{2, 1} {
		a, err := s.ListAdmin(ctx, admin, q)
		if err != nil {
			t.Fatal(err)
		}
		m, err := s.List(ctx, owner, member, cursor, q.Limit)
		if err != nil {
			t.Fatal(err)
		}
		if len(a.Items) != want || len(m.Items) != want || (a.NextCursor != "") != (i == 0) || (m.NextCursor != "") != (i == 0) {
			t.Fatalf("page %d: %+v / %+v", i, a, m)
		}
		for j, d := range a.Items {
			if d.ID != m.Items[j].ID || d.MemberID != member || d.PublicStatus() != "pending" || d.LastSeenAt != nil || d.FencedAt != nil {
				t.Fatalf("unexpected device: %+v", d)
			}
		}
		q.Cursor, cursor = a.NextCursor, m.NextCursor
		if i == 0 {
			changed := q
			changed.Status = ""
			if _, err = s.ListAdmin(ctx, admin, changed); !errors.Is(err, entitlement.ErrInvalid) {
				t.Fatalf("reused cursor: %v", err)
			}
		}
	}
}

func TestAT02_AdminDenialKeepsDeviceAttribution(t *testing.T) {
	s, member, peers := setupDevices(t)
	ctx := t.Context()
	if _, err := s.AuthorizeDevice(ctx, deviceCommand("system", member), peers[0]); err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	if _, err := s.Pool.Exec(ctx, `INSERT INTO member_devices(id,member_id,deployment_id,peer_id)
 VALUES($1,$2,'test','pending')`, id, member); err != nil {
		t.Fatal(err)
	}
	cmd := deviceCommand("admin", uuid.New())
	if _, err := s.AuthorizeMemberDevice(ctx, cmd, member, id); !errors.Is(err, ErrLimit) {
		t.Fatalf("expected limit denial: %v", err)
	}
	var count int
	err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action='device.authorize'
 AND request_id=$1 AND result='denied' AND resource=$2`, cmd.Actor.RequestID, "member_device:"+id.String()).Scan(&count)
	if err != nil || count != 1 {
		t.Fatalf("device denial audit count = %d, error = %v", count, err)
	}
}

func TestAT02_AdminActivityRequiresTrafficAndBindsCursor(t *testing.T) {
	s, member, peers := setupDevices(t)
	ctx := t.Context()
	admin := deviceCommand("admin", uuid.New()).Actor
	owner := deviceCommand("member", member).Actor
	c, err := s.AuthorizeDevice(ctx, deviceCommand("system", member), peers[0])
	if err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE members SET display_name='TEST operator view', resource_version=resource_version+1 WHERE id=$1`, member)
	exec(`INSERT INTO member_devices(member_id,deployment_id,peer_id) VALUES($1,'test','idle')`, member)
	q := AdminQuery{TrafficOnly: true, Limit: 1}
	page, err := s.ListAdmin(ctx, admin, q)
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("authorized without traffic: %+v %v", page, err)
	}
	all, err := s.ListAdmin(ctx, admin, AdminQuery{Limit: 1})
	if err != nil || all.NextCursor == "" {
		t.Fatalf("missing cursor: %v", err)
	}
	q.Cursor = all.NextCursor
	if _, err = s.ListAdmin(ctx, admin, q); !errors.Is(err, entitlement.ErrInvalid) {
		t.Fatalf("reused unfiltered cursor: %v", err)
	}
	q.Cursor = ""
	node, inc := uuid.New(), uuid.New()
	exec(`INSERT INTO nodes(id,lifecycle_state,provisioning_state) VALUES($1,'registered','ready')`, node)
	exec(`INSERT INTO node_incarnations(id,node_id,public_key_fingerprint,deployment_id,peer_id,os,arch)
 VALUES($1,$2,decode(repeat('11',32),'hex'),'test','test-exit','ubuntu','amd64')`, inc, node)
	end := s.Entitlements.Time().UTC().Truncate(time.Second).Add(time.Minute)
	for i, up := range []int{11, 0} {
		exec(`WITH receipt AS (INSERT INTO usage_events(id,node_id,incarnation_id,event_seq,schema_version,payload_hash,record_count)
 VALUES($1,$2,$3,$4,1,decode(repeat('22',32),'hex'),1) RETURNING id)
 INSERT INTO usage_samples(event_id,record_index,member_id,device_id,binding_revision,meter_epoch_id,
 interval_start,interval_end,upload_bytes,download_bytes,metering_version,monotonic_elapsed_ns,clock_quality)
 SELECT id,0,$5,$6,1,$7,$8::timestamptz-interval '10 seconds',$8,$9,0,'test',10000000000,'synced' FROM receipt`, uuid.New(), node, inc, i+1, member, c.DeviceID, uuid.New(), end.Add(time.Duration(i)*10*time.Second), up)
	}
	page, err = s.ListAdmin(ctx, admin, q)
	if err != nil || len(page.Items) != 1 || page.NextCursor != "" {
		t.Fatalf("traffic page: %+v %v", page, err)
	}
	d := page.Items[0]
	if d.ID != c.DeviceID || d.MemberDisplayName != "TEST operator view" || d.LastTraffic == nil || d.LastTraffic.NodeID != node || !d.LastTraffic.IntervalEnd.Equal(end) {
		t.Fatalf("wrong activity: %+v %+v", d, d.LastTraffic)
	}
	mine, err := s.List(ctx, owner, member, "", 10)
	if err != nil || len(mine.Items) != 2 {
		t.Fatalf("member page: %+v %v", mine, err)
	}
	for _, d := range mine.Items {
		if d.MemberDisplayName != "" || d.LastTraffic != nil {
			t.Fatal("admin activity in member view")
		}
	}
}

func TestAT02_ConnectionAndTrafficFiltersAreIndependent(t *testing.T) {
	s, member, _ := setupDevices(t)
	ctx := t.Context()
	admin := deviceCommand("admin", uuid.New()).Actor
	at := time.Now().UTC().Truncate(time.Second)
	if _, err := s.Pool.Exec(ctx, `WITH devices AS (
 INSERT INTO member_devices(member_id,deployment_id,peer_id)
 SELECT $1,'test',n::text FROM generate_series(1,3) n RETURNING id,peer_id)
 INSERT INTO device_peer_observations(device_id,last_connected_at)
 SELECT id,$2 FROM devices WHERE peer_id<>'1'`, member, at); err != nil {
		t.Fatal(err)
	}
	q := AdminQuery{ConnectionsOnly: true, Limit: 1}
	page, err := s.ListAdmin(ctx, admin, q)
	if err != nil || len(page.Items) != 1 || page.NextCursor == "" {
		t.Fatalf("first page %+v: %v", page, err)
	}
	first := page.Items[0]
	if first.LastPeerConnectedAt == nil || !first.LastPeerConnectedAt.Equal(at) || first.LastTraffic != nil {
		t.Fatalf("wrong connection evidence: %+v", first)
	}
	q.Cursor = page.NextCursor
	page, err = s.ListAdmin(ctx, admin, q)
	if err != nil || len(page.Items) != 1 || page.NextCursor != "" || page.Items[0].ID == first.ID {
		t.Fatalf("second page %+v: %v", page, err)
	}
	q.ConnectionsOnly = false
	if _, err := s.ListAdmin(ctx, admin, q); !errors.Is(err, entitlement.ErrInvalid) {
		t.Fatalf("cross-filter cursor accepted: %v", err)
	}
	page, err = s.ListAdmin(ctx, admin, AdminQuery{ConnectionsOnly: true, TrafficOnly: true})
	if err != nil || len(page.Items) != 0 {
		t.Fatal("connection implied traffic", err)
	}
}
