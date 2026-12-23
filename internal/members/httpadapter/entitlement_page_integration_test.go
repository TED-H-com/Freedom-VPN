//go:build integration

package httpadapter_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/entitlement"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/google/uuid"
)

func TestMEM01_FilterEffectiveEntitlementBeforeLimit(t *testing.T) {
	f := newFixture(t)
	admin := f.login("TEST-admin", "admin")
	start, deadline, later := f.now.Add(-time.Hour), f.now.Add(time.Minute), f.now.Add(time.Hour)
	var ids []uuid.UUID
	for i, state := range []string{"active", "active", "grace", "cancel_at_period_end", "active"} {
		id := uuid.Must(uuid.NewV7())
		ids = append(ids, id)
		end := deadline
		if i == 1 || i == 4 {
			end = later
		}
		p := entitlement.Result{State: state, DeviceLimit: 3, Plan: &entitlement.Plan{ID: f.revision, DeviceLimit: 3, ExitGroups: []uuid.UUID{f.group}}, ValidFrom: &start, EffectiveServiceEnd: &end}
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		f.exec(`INSERT INTO members(id,status) VALUES($1,'active')`, id)
		f.exec(`INSERT INTO entitlements(member_id,revision,state,plan_revision_id,device_limit,valid_from,effective_service_end,projection)
			VALUES($1,1,$2,$3,3,$4,$5,$6)`, id, state, f.revision, start, end, raw)
	}
	// The projection has not yet been reconciled. Each page gets one
	// evaluation instant, even if rendering crosses another deadline.
	f.now = deadline
	for state, want := range map[string][]uuid.UUID{"active": {ids[1], ids[4]}, "expired": {ids[0], ids[2], ids[3]}, "grace": {}, "cancel_at_period_end": {}} {
		t.Run(state, func(t *testing.T) {
			var got []uuid.UUID
			cursor := ""
			for {
				calls := 0
				f.services.HTTP.Members.Entitlements.Now = func() time.Time {
					calls++
					if calls > 1 {
						return later
					}
					return f.now
				}
				w := f.call(admin, "GET", "/api/v1/admin/members?limit=1&entitlement_state="+state+cursor, "", nil)
				requireStatus(t, w, 200)
				page := decode[api.MemberList](t, w)
				if len(page.Items) > 1 || len(got) > len(ids) {
					t.Fatal("bad page size or cursor")
				}
				for _, row := range page.Items {
					if string(row.Entitlement.State) != state {
						t.Errorf("filter %s returned %s", state, row.Entitlement.State)
					}
					got = append(got, row.MemberId)
				}
				if page.NextCursor.IsNull() {
					break
				}
				next, err := page.NextCursor.Get()
				if err != nil || next == "" || len(page.Items) == 0 {
					t.Fatal("empty page or cursor", err)
				}
				cursor = "&cursor=" + next
			}
			if !slices.Equal(got, want) {
				t.Errorf("page IDs %v, want %v", got, want)
			}
		})
	}
}
