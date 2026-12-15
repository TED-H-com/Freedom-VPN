package worker

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

// The exported modes are the modes the usage_ledger_state CHECK constraint
// allows, so a new mode cannot go unexported.
func TestUsageLedgerMode_ModesAreTheTableModes(t *testing.T) {
	src, err := os.ReadFile("../../db/migrations/00130_usage_ledger.sql")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^ mode TEXT NOT NULL DEFAULT 'normal' CHECK\(mode IN \(([^)]*)\)\),$`).FindSubmatch(src)
	if m == nil {
		t.Fatal("no mode constraint in the usage ledger migration")
	}
	var modes []string
	for _, q := range regexp.MustCompile(`'([a-z_]+)'`).FindAllSubmatch(m[1], -1) {
		modes = append(modes, string(q[1]))
	}
	if !slices.Equal(modes, UsageLedgerModes) {
		t.Fatalf("the table allows %v, the gauge exports %v", modes, UsageLedgerModes)
	}
	entries, err := os.ReadDir("../../db/migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() <= "00130_usage_ledger.sql" {
			continue
		}
		later, err := os.ReadFile("../../db/migrations/" + e.Name())
		if err != nil {
			t.Fatal(err)
		}
		if regexp.MustCompile(`(?i)ALTER TABLE\s+usage_ledger_state`).Match(later) {
			t.Errorf("%s alters usage_ledger_state; check that the exported modes still match", e.Name())
		}
	}
}
