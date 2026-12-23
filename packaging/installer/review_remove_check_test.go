package installer

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type updaterQuery struct {
	ServiceManager
	state string
	err   error
}

func (q updaterQuery) Active(ctx context.Context, unit string) (string, error) {
	if unit == UnitUpdater {
		return q.state, q.err
	}
	return q.ServiceManager.Active(ctx, unit)
}

func TestPKG01_CheckRejectsUnknownUpdaterState(t *testing.T) {
	env, _ := installed(t)
	services := env.Services
	for _, tc := range []struct {
		state string
		err   error
		want  string
	}{
		{"inactive", nil, ""}, {"active", nil, ""}, {"activating", nil, ""}, {"deactivating", nil, ""},
		{"failed", nil, "failed"},
		{"unknown", nil, "unknown"}, {"", nil, "unknown"}, {"unexpected", nil, "unknown"},
		{"inactive", errors.New("TEST ONLY unavailable"), "unknown"},
	} {
		env.Services = updaterQuery{services, tc.state, tc.err}
		rep, err := Check(t.Context(), env)
		if tc.want == "" {
			if err != nil || rep.Status != statusHealthy {
				t.Errorf("normal updater state %q: %v", tc.state, err)
			}
			continue
		}
		if err == nil || AsError(err).Exit != ExitDrifted || !contains(rep.Drifts, "unit "+UnitUpdater+" "+tc.want) || rep.Units[UnitUpdater] != tc.want {
			t.Errorf("state %q, query error %v: status %s, drifts %v", tc.state, tc.err, rep.Status, rep.Drifts)
			continue
		}
		if tc.want == "unknown" && strings.Contains(strings.Join(rep.reasons, " "), "last run failed") {
			t.Error("a failed query was reported as an update failure")
		}
	}
}
