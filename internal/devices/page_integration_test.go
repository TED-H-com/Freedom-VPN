//go:build integration

package devices

import (
	"errors"
	"testing"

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
