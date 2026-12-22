//go:build integration

package httpadapter_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestAT02_DeviceTrafficIsMeteredAndAdminOnly(t *testing.T) {
	f := newFixture(t)
	member := f.login("TEST-member", "member")
	admin := f.login("TEST-admin", "admin")
	checkout, _ := f.checkout(member)
	f.pay(member, checkout, "TEST-paid-member", f.now.Add(24*time.Hour))
	active := f.authorize(member, "TEST-active", "100.64.0.11")
	idle := f.authorize(member, "TEST-idle", "100.64.0.12")
	f.exec(`UPDATE members SET display_name='TEST member',resource_version=resource_version+1 WHERE id=$1`, member.id)
	node, inc := uuid.New(), uuid.New()
	f.exec(`INSERT INTO nodes(id,lifecycle_state,provisioning_state) VALUES($1,'registered','ready')`, node)
	f.exec(`INSERT INTO node_incarnations(id,node_id,public_key_fingerprint,deployment_id,peer_id,os,arch)
 VALUES($1,$2,decode(repeat('11',32),'hex'),'test','test-exit','ubuntu','amd64')`, inc, node)
	end := f.now.UTC().Truncate(time.Second).Add(time.Minute)
	for i, row := range []struct {
		device           uuid.UUID
		up, down, offset int
	}{
		{active, 0, 17, 0}, {active, 13, 0, -10}, {active, 0, 0, 10}, {idle, 0, 0, 10},
	} {
		event := uuid.New()
		f.exec(`WITH receipt AS (INSERT INTO usage_events(id,node_id,incarnation_id,event_seq,schema_version,payload_hash,record_count)
 VALUES($1,$2,$3,$4,1,decode(repeat('22',32),'hex'),1) RETURNING id)
 INSERT INTO usage_samples(event_id,record_index,member_id,device_id,binding_revision,meter_epoch_id,
 interval_start,interval_end,upload_bytes,download_bytes,metering_version,monotonic_elapsed_ns,clock_quality)
 SELECT id,0,$5,$6,1,$7,$8::timestamptz-interval '10 seconds',$8,$9,$10,'test',10000000000,'synced' FROM receipt`, event, node, inc, i+1, member.id, row.device, uuid.New(), end.Add(time.Duration(row.offset)*time.Second), row.up, row.down)
	}
	f.exec(`INSERT INTO device_peer_observations(device_id,last_connected_at) VALUES ($1,$2)`, idle, end)
	const path = "/api/v1/admin/devices"
	requireStatus(t, f.call(member, "GET", path+"?traffic_only=true", "", nil), 401)
	type page struct {
		Items []struct {
			ID        uuid.UUID  `json:"device_id"`
			Connected *time.Time `json:"last_peer_connected_at"`
			Display   string     `json:"member_display_name"`
			Last      *struct {
				Node uuid.UUID `json:"node_id"`
				End  time.Time `json:"interval_end"`
			} `json:"last_traffic"`
		} `json:"items"`
		Cursor string `json:"next_cursor"`
	}
	read := func(suffix string) page {
		w := f.call(admin, "GET", path+suffix, "", nil)
		requireStatus(t, w, 200)
		return decode[page](t, w)
	}
	connected := read("?connections_only=true")
	if len(connected.Items) != 1 || connected.Items[0].ID != idle || connected.Items[0].Connected == nil || !connected.Items[0].Connected.Equal(end) || connected.Items[0].Last != nil {
		t.Fatalf("wrong connected set %+v", connected)
	}
	if len(read("?connections_only=true&traffic_only=true").Items) != 0 {
		t.Fatal("unexpected intersection")
	}
	requireStatus(t, f.call(member, "GET", path+"?connections_only=true", "", nil), 401)
	all := read("")
	if len(read("?traffic_only=false").Items) != 2 {
		t.Fatal("explicit false filtered idle devices")
	}
	if len(all.Items) != 2 {
		t.Fatalf("missing devices: %+v", all)
	}
	for _, d := range all.Items {
		if d.ID == idle && d.Last != nil {
			t.Fatal("zero byte record treated as activity")
		}
	}
	filtered := read("?traffic_only=true")
	if len(filtered.Items) != 1 {
		t.Fatalf("expected only metered device: %+v", filtered)
	}
	got := filtered.Items[0]
	if got.ID != active || got.Display != "TEST member" || got.Last == nil || got.Last.Node != node || !got.Last.End.Equal(end) {
		t.Fatalf("wrong attribution: %+v %+v", got, got.Last)
	}
	cursor := read("?limit=1").Cursor
	if cursor == "" {
		t.Fatal("missing cursor")
	}
	requireStatus(t, f.call(admin, "GET", path+"?traffic_only=true&cursor="+cursor, "", nil), 400)
	requireStatus(t, f.call(admin, "GET", path+"?connections_only=true&cursor="+cursor, "", nil), 400)
	w := f.call(member, "GET", "/api/v1/member/devices", "", nil)
	requireStatus(t, w, 200)
	if bytes.Contains(w.Body.Bytes(), []byte("last_peer_connected_at")) || bytes.Contains(w.Body.Bytes(), []byte("last_traffic")) || bytes.Contains(w.Body.Bytes(), []byte("member_display_name")) {
		t.Fatal("admin evidence leaked")
	}
}
