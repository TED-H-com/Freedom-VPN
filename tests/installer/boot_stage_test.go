//go:build installer

package installertest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/packaging/installer"
)

const bootPending = "/var/lib/vpn-node/update-staging/pending-release.json"

// Stopping the updater unit cannot exclude the restarted agent's recover
// child or the watchdog. Even with --json, a pre-stage refusal is a single
// stderr line. Only the shared lock can legitimately contend in this lab.
func stageBootUpgrade(t *testing.T, run func(...string) (string, int), upgrade ...string) (string, int) {
	t.Helper()
	lock := installer.DefaultLayout().LockPath
	busy := "busy: another installer or updater run holds the update lock " + lock + "; run this again when it has finished"
	for attempt := 1; ; attempt++ {
		out, code := run(upgrade...)
		if code != installer.ExitBusy || strings.TrimSpace(out) != busy || attempt == 3 {
			return out, code
		}
		t.Logf("AT25 staging attempt %d refused on %s, waiting for release", attempt, lock)
		// Check for no handoff under the lock, then release it before
		// invoking the real, nonblocking installer again.
		if _, status := run("/usr/bin/flock", "--timeout", "5", lock, "/usr/bin/test", "!", "-e", bootPending); status != 0 {
			return fmt.Sprintf("waiting for %s or checking absence of %s failed", lock, bootPending), status
		}
	}
}

func TestAT25_BootStageContention(t *testing.T) {
	const busy = "busy: another installer or updater run holds the update lock /var/lib/vpn-node/update.lock; run this again when it has finished\n"
	type result struct {
		out  string
		code int
	}
	blocked := result{busy, 3}
	staged := result{"staged", 0}
	refused := result{"failed: invalid archive", 1}
	for _, tc := range []struct {
		name     string
		attempts []result
		waitCode int
	}{
		{"ready", []result{staged}, 0},
		{"contention", []result{blocked, staged}, 0},
		{"recontended", []result{blocked, blocked, staged}, 0},
		{"exhausted", []result{blocked, blocked, blocked}, 0},
		{"wait failed", []result{blocked}, 1},
		{"other failure", []result{refused}, 0},
		{"failure after busy", []result{blocked, refused}, 0},
		{"wrong exit", []result{{busy, 1}}, 0},
		{"unexplained exit", []result{{"", 3}}, 0},
		{"installer lock", []result{{"busy: another installer operation holds /run/vpn-node/installer.lock. Retry when it has finished", 3}}, 0},
		{"mixed output", []result{{"{\"status\":\"staged\"}\n" + busy, 3}}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls, waits := 0, 0
			out, code := stageBootUpgrade(t, func(args ...string) (string, int) {
				switch strings.Join(args, " ") {
				case "upgrade --json":
					if calls != waits || calls >= len(tc.attempts) {
						t.Fatal("unexpected staging attempt")
					}
					r := tc.attempts[calls]
					calls++
					return r.out, r.code
				case "/usr/bin/flock --timeout 5 /var/lib/vpn-node/update.lock /usr/bin/test ! -e " + bootPending:
					if calls != waits+1 || tc.attempts[waits] != blocked {
						t.Fatal("unexpected lock wait")
					}
					waits++
					return "", tc.waitCode
				default:
					t.Fatal("unexpected command")
					return "", 1
				}
			}, "upgrade", "--json")
			if tc.waitCode != 0 {
				if code != tc.waitCode || waits != 1 || !strings.Contains(out, bootPending) {
					t.Fatal("lock or handoff check failure was lost")
				}
			} else if calls != len(tc.attempts) || waits != calls-1 || (result{out, code}) != tc.attempts[calls-1] {
				t.Fatalf("wrong staging outcome after %d attempts and %d waits, exit %d", calls, waits, code)
			}
		})
	}
}
