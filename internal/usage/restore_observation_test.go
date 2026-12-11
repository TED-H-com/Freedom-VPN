package usage

import (
	"errors"
	"fmt"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
)

func TestIsRestoreObservationHold(t *testing.T) {
	hold := apierr.New(apierr.DependencyUnavailable, RestoreObservationStatus).WithDetail("node_id", "TEST ONLY")
	other := errors.New("TEST ONLY NetBird sync failed")
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"the hold", hold, true},
		{"wrapped", fmt.Errorf("policies worker: recompile desired state: %w", hold), true},
		{"wrapped twice", fmt.Errorf("outer: %w", fmt.Errorf("inner: %w", hold)), true},
		{"joined with a nil sync error", errors.Join(nil, hold), true},
		{"joined holds", errors.Join(hold, fmt.Errorf("again: %w", hold)), true},
		{"joined with a real failure", errors.Join(other, hold), false},
		{"wrapped join with a real failure", fmt.Errorf("x: %w", errors.Join(hold, other)), false},
		{"formatted, not wrapped", fmt.Errorf("x: %v", hold), false},
		{"hold text only", errors.New(RestoreObservationStatus), false},
		{"another dependency", apierr.New(apierr.DependencyUnavailable, "TEST ONLY NetBird unavailable"), false},
		{"another code", apierr.New(apierr.StateConflict, RestoreObservationStatus), false},
		{"apierr wrapping the hold as its cause", apierr.Wrap(hold, apierr.InternalError, "TEST ONLY"), false},
	} {
		if got := IsRestoreObservationHold(tc.err); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
