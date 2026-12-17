//go:build integration

package fleetupdate

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
	"github.com/google/uuid"
)

// The contract's target_state filter returns only the targets whose reported
// state is exactly that state. The counts still describe the whole batch, and
// the cursor still pages inside the filtered rows.
func TestUPD02_GetBatchFiltersTargetsByState(t *testing.T) {
	l := newLab(t)
	failing := l.node("amd64", "disabled", "registered", true)
	l.node("amd64", "unpublished", "registered", true)
	l.node("arm64", "unpublished", "registered", true)
	offline := l.node("amd64", "unpublished", "registered", false)
	b := l.batch(l.new)
	w := l.intent(failing)
	r := result(w, "failed")
	r.ErrorCode.Set(api.ErrorCode("STORE_UNAVAILABLE"))
	if _, e := l.s.SubmitResult(l.ctx, failing, payload(t, r)); e != nil {
		t.Fatal(e)
	}

	all := l.get(b.BatchId)
	if all.TargetCount != 4 || len(all.Targets) != 4 {
		t.Fatalf("batch has %d targets on its page, count %d", len(all.Targets), all.TargetCount)
	}
	byState := map[api.UpdateJobState][]uuid.UUID{}
	retryable := map[uuid.UUID]bool{}
	for _, target := range all.Targets {
		byState[target.State] = append(byState[target.State], target.TargetId)
		retryable[target.TargetId] = target.Retryable
	}
	stateOf := func(node uuid.UUID) api.UpdateJobState {
		for _, target := range all.Targets {
			if target.NodeId == node {
				return target.State
			}
		}
		t.Fatalf("node %s has no target", node)
		return ""
	}
	if stateOf(failing.NodeID) != api.UpdateJobStateFailed {
		t.Fatalf("failed node reports %s", stateOf(failing.NodeID))
	}
	if stateOf(offline.NodeID) == api.UpdateJobStateFailed {
		t.Fatal("offline node reports failed")
	}
	if len(byState) < 2 {
		t.Fatalf("want targets in at least two states, got %v", byState)
	}

	for state, want := range byState {
		page, e := l.s.GetBatchInState(l.ctx, b.BatchId, "", 100, state)
		if e != nil {
			t.Fatal(state, e)
		}
		if page.TargetCount != all.TargetCount || page.Counts != all.Counts || page.State != all.State {
			t.Fatalf("%s: filtered page changed the whole-batch totals: %+v", state, page.Counts)
		}
		if !page.NextCursor.IsSpecified() || !page.NextCursor.IsNull() {
			t.Fatalf("%s: one page should hold every match", state)
		}
		var got []uuid.UUID
		for _, target := range page.Targets {
			if target.State != state {
				t.Fatalf("%s: page holds a %s target", state, target.State)
			}
			if target.Retryable != retryable[target.TargetId] {
				t.Fatalf("%s: filtered target reports retryable %v", state, target.Retryable)
			}
			got = append(got, target.TargetId)
		}
		if len(got) != len(want) {
			t.Fatalf("%s: got %v want %v", state, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s: got %v want %v", state, got, want)
			}
		}
		raw, e := json.Marshal(page)
		if e != nil {
			t.Fatal(e)
		}
		if e = l.s.releases.Validator.ValidateBody("UpdateBatch", raw); e != nil {
			t.Fatal("response contract", e, string(raw))
		}
	}

	// A state no target is in returns an empty page, not the whole batch.
	empty, e := l.s.GetBatchInState(l.ctx, b.BatchId, "", 100, api.UpdateJobStateRolledBack)
	if e != nil || len(empty.Targets) != 0 || !empty.NextCursor.IsNull() || empty.Counts != all.Counts {
		t.Fatal(empty, e)
	}

	// The cursor pages inside the filtered rows.
	paged := false
	for state, want := range byState {
		if len(want) < 2 {
			continue
		}
		paged = true
		first, e := l.s.GetBatchInState(l.ctx, b.BatchId, "", 1, state)
		if e != nil || len(first.Targets) != 1 || first.NextCursor.IsNull() {
			t.Fatal(state, first, e)
		}
		second, e := l.s.GetBatchInState(l.ctx, b.BatchId, nullableValue(first.NextCursor), len(want), state)
		if e != nil || len(second.Targets) != len(want)-1 || !second.NextCursor.IsNull() {
			t.Fatal(state, second, e)
		}
		seen := []uuid.UUID{first.Targets[0].TargetId}
		for _, target := range second.Targets {
			if target.State != state {
				t.Fatalf("%s: second page holds a %s target", state, target.State)
			}
			seen = append(seen, target.TargetId)
		}
		for i := range want {
			if seen[i] != want[i] {
				t.Fatalf("%s: paged %v want %v", state, seen, want)
			}
		}
	}

	if !paged {
		t.Fatalf("want two targets in one state to page through, got %v", byState)
	}

	if _, e = l.s.GetBatchInState(l.ctx, b.BatchId, "", 100, api.UpdateJobState("TEST ONLY unknown")); !errors.Is(e, apierr.New(apierr.ValidationFailed, "")) {
		t.Fatal("unknown state", e)
	}
}
