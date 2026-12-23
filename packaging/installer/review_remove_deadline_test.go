package installer

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
)

func TestPKG01_CleanupBoundsEachCommand(t *testing.T) {
	env, _ := removalFixture(t)
	next := env.Command
	env.Services = systemdManager{env}
	seen := map[string]bool{}
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		line := name + " " + strings.Join(args, " ")
		if _, ok := ctx.Deadline(); !ok {
			t.Errorf("no deadline on %s", line)
		}
		seen[line] = true
		switch line {
		case "systemctl disable " + UnitAgent:
			return nil, errors.New("TEST ONLY absent unit")
		case "systemctl show --property=LoadState --value " + UnitAgent:
			return []byte("not-found"), nil
		}
		if name == "systemctl" && args[0] == "is-active" {
			return []byte("inactive"), nil
		}
		return next(ctx, name, args...)
	}
	if _, err := Remove(context.Background(), env, true); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"systemctl stop " + UnitAgent, "systemctl is-active " + UnitAgent, "systemctl show --property=LoadState --value " + UnitAgent, "nft delete table inet fvpn_install", "ip link delete fvmb0", "ip netns delete fvpn", "ip -o link show type dummy", "ip netns list"} {
		if !seen[line] {
			t.Errorf("missing command %s", line)
		}
	}
}

func TestPKG01_TimeoutKeepsUnconfirmedNetworkClaim(t *testing.T) {
	env, _ := removalFixture(t)
	next := env.Command
	deleted := false
	synctest.Test(t, func(t *testing.T) {
		env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			line := strings.Join(args, " ")
			if line == "link delete fvup0" {
				deleted = true
			}
			if deleted && line == "-o link show type dummy" {
				if _, ok := ctx.Deadline(); !ok {
					t.Error("unbounded confirmation")
					return nil, nil
				}
				<-ctx.Done()
				// A child can exit just as cancellation arrives.
				return nil, nil
			}
			return next(ctx, name, args...)
		}
		if _, err := Remove(context.Background(), env, true); err == nil || !deleted || !identityPresent(env.Layout) || !contains(readOwned(env.Layout).CreatedLinks, "fvup0") {
			t.Fatalf("timed out confirmation lost evidence: %v", err)
		}
	})
	env.Command = next
	if _, err := Remove(t.Context(), env, true); err != nil {
		t.Fatal(err)
	}
}

func TestPKG01_StopAndQueryHaveIndependentDeadlines(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := &Env{Command: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if _, ok := ctx.Deadline(); !ok {
				t.Errorf("unbounded %s %s", name, args[0])
				return nil, nil
			}
			if ctx.Err() != nil {
				t.Errorf("%s inherited the previous timeout", args[0])
			}
			<-ctx.Done()
			return []byte("inactive"), nil
		}}
		_, stop, query := stopAndCheck(context.Background(), systemdManager{env}, UnitAgent)
		if stop == nil || query == nil {
			t.Fatalf("accepted late completion: stop %v, query %v", stop, query)
		}
	})
}
