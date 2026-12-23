package e2e

import (
	"bytes"
	"context"
	"fmt"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
)

// December 22 lease-expiry.before_node_nft and after_node_nft reduced to
// one pseudonymous device. nftTrace omits the chain header, restored here.
func TestAT29_ClosedRecoveryIsNotAdmission(t *testing.T) {
	load := func(name string) []byte {
		raw, err := os.ReadFile("testdata/recovery-" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	closed, open := load("before"), load("after")
	device := uuid.MustParse("00000000-0000-7000-8000-000000000042")
	source := netip.MustParseAddr("100.64.0.42")
	now := time.Unix(0, 1797941815156085311)
	beat := func(gen int, age time.Duration) []byte {
		return fmt.Appendf(nil, "v1\nmono_ns 1532714772288\nwall_unix_ns %d\npolicy_expires_mono_ns 2129697766319\nbaseline_ok 1\nserving 1\ngeneration %d\nreason serving\n", now.Add(-age).UnixNano(), gen)
	}
	fresh := beat(104, 0)
	for _, tc := range []struct {
		name           string
		raw, heartbeat []byte
	}{
		{"closed", closed, beat(102, 0)},
		{"unreadable", nil, fresh},
		{"stale", open, beat(104, time.Minute)},
		{"future", open, beat(104, -time.Second)},
		{"wrong generation", open, beat(102, 0)},
		{"withdrawn", open, bytes.Replace(fresh, []byte("serving 1"), []byte("serving 0"), 1)},
		{"baseline", bytes.Replace(open, []byte("fvpn_metering"), []byte("fvpn_baseline=1 fvpn_metering"), 1), fresh},
		{"other grant", bytes.Replace(open, []byte(source.String()), []byte("100.64.0.43"), 1), fresh},
		{"expired grant", bytes.Replace(open, []byte(`"expires":596`), []byte(`"expires":0`), 1), fresh},
		{"unbounded grant", bytes.Replace(open, []byte(`,"timeout":599,"expires":596`), nil, 1), fresh},
		{"other upload", bytes.Replace(open, []byte(`"counter":"u_`), []byte(`"counter":"nu_`), 1), fresh},
		{"other download", bytes.Replace(open, []byte(`"counter":"d_`), []byte(`"counter":"nd_`), 1), fresh},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := deviceAdmission(tc.raw, tc.heartbeat, device, source, now); ok {
				t.Fatal("false admission")
			}
		})
	}
	admitted, ok := deviceAdmission(open, fresh, device, source, now)
	if !ok || admitted.upload+admitted.download != 30099 {
		t.Fatalf("missing admission %+v", admitted)
	}
	advanced := admitted
	advanced.upload++
	advanced.download++
	if readyForControlStop(admission{}, advanced, true, true) || readyForControlStop(admitted, admitted, true, true) ||
		readyForControlStop(admitted, advanced, true, false) || readyForControlStop(admitted, advanced, false, true) ||
		!readyForControlStop(admitted, advanced, true, true) {
		t.Fatal("incorrect pre-fault check")
	}
	if cutoffObserved(false, "drop", 0) || cutoffObserved(true, "", 0) || cutoffObserved(true, "drop", 1) || !cutoffObserved(true, "drop", 0) {
		t.Fatal("incorrect cutoff evidence")
	}
	for _, expected := range []flowOutcome{admissionLost, flowFailed, flowPassed} {
		ctx, cancel := context.WithCancel(t.Context())
		polls, prepared, sent, faults := 0, 0, 0, 0
		got := pollAdmission(ctx, 0, func(context.Context) (admission, bool) {
			polls++
			if polls > 4 {
				cancel()
			}
			if polls == 1 || polls == 3 || expected == admissionLost {
				return deviceAdmission(closed, beat(102, 0), device, source, now)
			}
			return deviceAdmission(open, fresh, device, source, now)
		}, func(a admission) flowOutcome {
			prepared++
			if polls == 1 || polls == 3 {
				t.Fatal("prepared during recovery")
			}
			check := admitted
			if prepared == 1 {
				check.generation++
			}
			if !a.samePolicy(check) {
				return admissionLost
			}
			sent++
			return expected
		})
		cancel()
		if got == flowPassed && readyForControlStop(admitted, advanced, true, true) {
			faults++
		}
		if got != expected || sent > 1 || (sent == 0) != (expected == admissionLost) || (faults == 1) != (expected == flowPassed) {
			t.Fatalf("want %v got %v sends %d faults %d", expected, got, sent, faults)
		}
	}
}
