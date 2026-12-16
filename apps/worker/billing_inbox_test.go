package worker

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

// The exported statuses are the processing statuses the inbox_events CHECK
// constraint allows other than succeeded, so a new status cannot go
// unexported.
func TestBillingInbox_StatusesAreTheTableStatuses(t *testing.T) {
	src, err := os.ReadFile("../../db/migrations/00001_members.sql")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^ processing_status TEXT NOT NULL DEFAULT 'pending' CHECK\(processing_status IN \(([^)]*)\)\),$`).FindSubmatch(src)
	if m == nil {
		t.Fatal("no processing status constraint in the members migration")
	}
	var statuses []string
	for _, q := range regexp.MustCompile(`'([a-z_]+)'`).FindAllSubmatch(m[1], -1) {
		if s := string(q[1]); s != "succeeded" {
			statuses = append(statuses, s)
		}
	}
	if !slices.Equal(statuses, BillingInboxStatuses) {
		t.Fatalf("the table allows %v besides succeeded, the gauge exports %v", statuses, BillingInboxStatuses)
	}
	entries, err := os.ReadDir("../../db/migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() <= "00001_members.sql" {
			continue
		}
		later, err := os.ReadFile("../../db/migrations/" + e.Name())
		if err != nil {
			t.Fatal(err)
		}
		if regexp.MustCompile(`(?i)ALTER TABLE\s+inbox_events\s+(?:DROP|ALTER|ADD\s+CONSTRAINT)`).Match(later) {
			t.Errorf("%s changes an inbox_events column or constraint; check that the exported statuses still match", e.Name())
		}
	}
}

// The read filters on the predicate of the index the billing worker claims
// through, so it reads only the events not yet applied.
func TestBillingInbox_ReadUsesTheClaimIndexPredicate(t *testing.T) {
	src, err := os.ReadFile("../../db/migrations/00120_members_billing.sql")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`CREATE INDEX billing_inbox_pending_idx ON inbox_events\(received_at,id\) WHERE ([^;]+);`).FindSubmatch(src)
	if m == nil {
		t.Fatal("no billing_inbox_pending_idx in the billing migration")
	}
	if want := "FROM inbox_events WHERE " + string(m[1]) + " GROUP BY 1"; !regexp.MustCompile(regexp.QuoteMeta(want) + `$`).MatchString(billingInboxSQL) {
		t.Fatalf("the read does not end with %q: %s", want, billingInboxSQL)
	}
}
