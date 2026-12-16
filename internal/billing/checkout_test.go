package billing

import (
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/entitlement"
)

// A canceled or expired subscription stays active, and keeps refusing a new
// checkout, only while a service period or its grace still reaches past now.
func TestBILL01_HasFutureService(t *testing.T) {
	now := time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC)
	past := entitlement.Period{Start: now.Add(-60 * 24 * time.Hour), End: now.Add(-30 * 24 * time.Hour)}
	ending := entitlement.Period{Start: now.Add(-30 * 24 * time.Hour), End: now}
	future := entitlement.Period{Start: now.Add(-time.Hour), End: now.Add(time.Hour)}
	graceLeft, graceGone := now.Add(time.Minute), now
	for _, c := range []struct {
		name    string
		periods []entitlement.Period
		grace   *time.Time
		want    bool
	}{
		{"nothing", nil, nil, false},
		{"only past periods", []entitlement.Period{past}, nil, false},
		{"period ends now", []entitlement.Period{past, ending}, nil, false},
		{"period runs past now", []entitlement.Period{past, future}, nil, true},
		{"grace runs past now", []entitlement.Period{ending}, &graceLeft, true},
		{"grace ends now", []entitlement.Period{ending}, &graceGone, false},
	} {
		if got := hasFutureService(c.periods, c.grace, now); got != c.want {
			t.Errorf("%s: hasFutureService = %v, want %v", c.name, got, c.want)
		}
	}
}
