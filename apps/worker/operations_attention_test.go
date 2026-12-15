package worker

import (
	"regexp"
	"slices"
	"testing"
)

// The read names exactly the exported statuses, in the literal form the
// partial index predicate needs, and never a frozen one.
func TestOperationsAttention_ReadNamesExactlyTheExportedStatuses(t *testing.T) {
	m := regexp.MustCompile(`WHERE status IN \(([^)]*)\)`).FindStringSubmatch(operationsAttentionSQL)
	if m == nil {
		t.Fatal("no literal status list in the read:", operationsAttentionSQL)
	}
	var named []string
	for _, q := range regexp.MustCompile(`'([a-z_]+)'`).FindAllStringSubmatch(m[1], -1) {
		named = append(named, q[1])
	}
	if !slices.Equal(named, OperationAttentionStatuses) {
		t.Fatalf("the read names %v, the exported statuses are %v", named, OperationAttentionStatuses)
	}
	for _, frozen := range []string{"succeeded", "superseded"} {
		if slices.Contains(OperationAttentionStatuses, frozen) {
			t.Fatal("a frozen status is exported:", frozen)
		}
	}
}
