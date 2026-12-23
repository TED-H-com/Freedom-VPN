//go:build integration

package httpwire_test

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/auth"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/google/uuid"
)

func TestEXIT02_MemberExitPages(t *testing.T) {
	f, enrolled, _, member, _ := servingFixture(t)
	addMemberExits(f, enrolled.NodeId, 100)
	var want []uuid.UUID
	if err := f.r.Pool.QueryRow(t.Context(), `SELECT array_agg(id ORDER BY id) FROM exits WHERE publication_intent='published'`).Scan(&want); err != nil || len(want) != 101 {
		t.Fatal("seed exits", err)
	}
	f.p.Role, f.p.ID = auth.Member, member
	for _, limit := range []int{1, 100, 50} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			path := "/api/v1/member/exits?"
			if limit != 50 {
				path += fmt.Sprintf("limit=%d&", limit)
			}
			var got []uuid.UUID
			cursor := ""
			for {
				page := decode[api.MemberExitList](t, f.call("GET", path+cursor, nil, nil, nil), http.StatusOK)
				if len(page.Items) != min(limit, len(want)-len(got)) || len(page.Items) == 0 {
					t.Fatalf("got %d items after %d at limit %d", len(page.Items), len(got), limit)
				}
				for _, item := range page.Items {
					got = append(got, item.ExitId)
				}
				if page.NextCursor.IsNull() {
					break
				}
				next, err := page.NextCursor.Get()
				if err != nil || len(next) == 0 || len(next) > 512 || len(got) >= len(want) {
					t.Fatal("invalid next cursor", err)
				}
				cursor = "cursor=" + next
			}
			if !slices.Equal(got, want) {
				t.Error("lost, repeated or reordered exits")
			}
		})
	}
	for _, query := range []string{"cursor=not_a_cursor", "limit=0", "limit=101"} {
		w := f.call("GET", "/api/v1/member/exits?"+query, nil, nil, nil)
		if w.Code != http.StatusBadRequest && w.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s returned %d", query, w.Code)
		}
	}
}

func TestEXIT02_ExitCursorSurvivesChanges(t *testing.T) {
	for _, tc := range []struct{ name, change string }{
		{"unpublish", `UPDATE exits SET publication_intent='unpublished',resource_version=resource_version+1 WHERE id=$1`},
		{"revoke", `UPDATE nodes SET lifecycle_state='revoked',resource_version=resource_version+1 WHERE id=(SELECT node_id FROM exits WHERE id=$1)`},
		{"lose group", `DELETE FROM exit_groups WHERE exit_id=$1`},
		{"rename earlier", `UPDATE exits SET display_name='AAA',region='AAA',resource_version=resource_version+1 WHERE id=$1`},
		{"rename later", `UPDATE exits SET display_name='ZZZ',region='ZZZ',resource_version=resource_version+1 WHERE id=$1`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, enrolled, _, member, _ := servingFixture(t)
			addMemberExits(f, enrolled.NodeId, 4)
			f.p.Role, f.p.ID = auth.Member, member
			const path = "/api/v1/member/exits?limit=2"
			read := func(url string) api.MemberExitList {
				return decode[api.MemberExitList](t, f.call("GET", url, nil, nil, nil), http.StatusOK)
			}
			before := read("/api/v1/member/exits?limit=100")
			page := read(path)
			if len(before.Items) != 5 || len(page.Items) != 2 {
				t.Fatal("unexpected initial page")
			}
			f.sql(tc.change, page.Items[1].ExitId)
			got := page.Items
			for !page.NextCursor.IsNull() {
				cursor, err := page.NextCursor.Get()
				if err != nil || len(got) >= len(before.Items) {
					t.Fatal("invalid continuation")
				}
				page = read(path + "&cursor=" + cursor)
				if len(page.Items) == 0 {
					t.Fatal("cursor change ended pagination early")
				}
				got = append(got, page.Items...)
			}
			if !slices.EqualFunc(got, before.Items, func(a, b api.MemberExit) bool { return a.ExitId == b.ExitId }) {
				t.Error("cursor change skipped or repeated exits")
			}
		})
	}
}

func addMemberExits(f *fixture, nodeID uuid.UUID, count int) {
	f.sql(`WITH added AS (
		INSERT INTO nodes(lifecycle_state) SELECT 'registered' FROM generate_series(1,$2::integer) RETURNING id
	), published AS (
		INSERT INTO exits(node_id,display_name,region,publication_intent)
		SELECT id,'Shared','North','published' FROM added RETURNING id
	)
	INSERT INTO exit_groups(exit_id,group_id)
	SELECT p.id,g.group_id FROM published p CROSS JOIN exits e JOIN exit_groups g ON g.exit_id=e.id
	WHERE e.node_id=$1`, nodeID, count)
}

func TestEXIT02_RejectsPreviousExitCursor(t *testing.T) {
	f, enrolled, _, member, _ := servingFixture(t)
	addMemberExits(f, enrolled.NodeId, 4)
	f.p.Role, f.p.ID = auth.Member, member
	const path = "/api/v1/member/exits?limit=2"
	page := decode[api.MemberExitList](t, f.call("GET", path, nil, nil, nil), http.StatusOK)
	old := base64.RawURLEncoding.EncodeToString(append(append([]byte{1}, member[:]...), page.Items[1].ExitId[:]...))
	failure := decode[api.ErrorEnvelope](t, f.call("GET", path+"&cursor="+old, nil, nil, nil), http.StatusBadRequest)
	if failure.Error.Code != api.ErrorCodeMALFORMEDREQUEST || failure.Error.Retryable {
		t.Fatal(failure.Error.Code)
	}
	fresh := decode[api.MemberExitList](t, f.call("GET", path, nil, nil, nil), http.StatusOK)
	cursor := mustValue(t, fresh.NextCursor)
	decode[api.MemberExitList](t, f.call("GET", path+"&cursor="+cursor, nil, nil, nil), http.StatusOK)
}
