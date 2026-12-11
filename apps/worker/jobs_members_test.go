package worker

import (
	"testing"

	"github.com/TED-H-com/Freedom-VPN/pkg/canonjson"
	"github.com/google/uuid"
)

func TestBILL01_SynchronousCheckoutHasNoSessionJob(t *testing.T) {
	jobs := MemberJobs()
	if _, registered := jobs["billing.session_requested"]; registered {
		t.Fatal("D-031/D-038: legacy checkout job is still registered")
	}
	if jobs["billing.inbox_received"] == nil {
		t.Fatal("payment inbox dispatch must remain registered")
	}
}

// TestScheduledPagePayload pins the payload of ordinary member runs: adding the
// recovery tag must not change it, or the ids derived from it.
func TestScheduledPagePayload(t *testing.T) {
	run := uuid.MustParse("0b7d4f1e-3c2a-4e5f-8a9b-1c2d3e4f5a6b")
	raw, err := canonjson.Marshal(scheduledPage{Run: run})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"after":"00000000-0000-0000-0000-000000000000","run_id":"0b7d4f1e-3c2a-4e5f-8a9b-1c2d3e4f5a6b"}`; string(raw) != want {
		t.Fatalf("ordinary page payload = %s, want %s", raw, want)
	}
	recovery := uuid.MustParse("1c8e5a2f-4d3b-4f6a-9bac-2d3e4f5a6b7c")
	raw, err = canonjson.Marshal(scheduledPage{Run: run, Recovery: recovery})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"after":"00000000-0000-0000-0000-000000000000","recovery_id":"1c8e5a2f-4d3b-4f6a-9bac-2d3e4f5a6b7c","run_id":"0b7d4f1e-3c2a-4e5f-8a9b-1c2d3e4f5a6b"}`; string(raw) != want {
		t.Fatalf("catch-up page payload = %s, want %s", raw, want)
	}
}
