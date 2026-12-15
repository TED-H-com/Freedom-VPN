package worker

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/fleetupdate"
)

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// The read uses the target state and attention rules GetBatch reports, so a
// change to either in fleetupdate fails here until the read follows it.
func TestUpdateTargets_ReadUsesTheBatchAPIRules(t *testing.T) {
	read := oneLine(updateTargetsSQL)
	for name, rule := range map[string]string{"TargetStateSQL": fleetupdate.TargetStateSQL, "NeedsAttentionSQL": fleetupdate.NeedsAttentionSQL} {
		if !strings.Contains(read, oneLine(rule)) {
			t.Errorf("the update target read does not contain fleetupdate.%s: %s", name, rule)
		}
	}
	var named []string
	for _, q := range regexp.MustCompile(`THEN '([a-z_]+)'`).FindAllStringSubmatch(regexp.MustCompile(`^SELECT (CASE .*? END),`).FindStringSubmatch(read)[1], -1) {
		named = append(named, q[1])
	}
	if named = append(named, "in_progress"); !slices.Equal(named, UpdateTargetStates) {
		t.Fatalf("the read names %v, the exported states are %v", named, UpdateTargetStates)
	}
}

// The states the read counts when no attention is needed are exactly those
// that keep a batch waiting or running, so a target the gauge counts never
// belongs to a batch that the batch API reports as finished.
func TestUpdateTargets_CountedStatesKeepABatchOpen(t *testing.T) {
	m := regexp.MustCompile(`WHERE attention OR state IN \(([^)]*)\)`).FindStringSubmatch(oneLine(updateTargetsSQL))
	if m == nil {
		t.Fatal("no literal state list in the read")
	}
	var counted []string
	for _, q := range regexp.MustCompile(`'([a-z_]+)'`).FindAllStringSubmatch(m[1], -1) {
		counted = append(counted, q[1])
	}
	all := []string{"queued", "waiting_online", "downloading", "verifying", "applying", "checking", "succeeded", "already_current", "failed", "rolled_back", "superseded", "superseded_incarnation", "cancelled_revoked", "cancelled_retired"}
	for _, state := range all {
		_, batch, err := fleetupdate.CountStates([]string{state})
		if err != nil {
			t.Fatal(state, err)
		}
		open := batch == "waiting" || batch == "running"
		if open != slices.Contains(counted, state) {
			t.Errorf("state %s: a batch holding only it is %s, but the read counts it: %v", state, batch, slices.Contains(counted, state))
		}
	}
	for _, state := range counted {
		if !slices.Contains(all, state) {
			t.Errorf("the read counts an unknown state %s", state)
		}
	}
}
