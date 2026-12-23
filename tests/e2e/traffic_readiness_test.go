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
	closed, open, guarded := load("before"), load("after"), load("guarded")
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
		{"guarded", guarded, fresh},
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
		// The real final check sees the guard installed after preparation.
		// The single request can run only on the second released snapshot.
		polls, prepared, sent, faults := 0, 0, 0, 0
		snapshots := [][]byte{closed, guarded, open, guarded, open, open}
		got, _ := pollAdmission(ctx, 0, func(context.Context) (admission, bool) {
			if polls == len(snapshots) {
				cancel()
				return admission{}, false
			}
			raw := snapshots[polls]
			polls++
			if expected == admissionLost {
				raw = guarded
			}
			return deviceAdmission(raw, fresh, device, source, now)
		}, nil, func(admission) preparedFlow {
			prepared++
			if polls != 3 && polls != 5 {
				t.Fatal("prepared during recovery")
			}
			return preparedFlow{send: func(admission) bool {
				if polls != 6 || prepared != 2 {
					t.Fatal("request before release and final admission check")
				}
				sent++
				return expected == flowPassed
			}}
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

func TestAT02_RevocationRequiresBothPostFlows(t *testing.T) {
	if admissionLost.status() != StatusBlocked {
		t.Fatal("missing prerequisite before revocation must stay blocked")
	}
	for _, tc := range []struct {
		sibling, replacement flowOutcome
		want                 Status
	}{
		{flowPassed, flowPassed, StatusPass},
		{admissionLost, flowPassed, StatusFail},
		{flowPassed, admissionLost, StatusFail},
		{admissionLost, admissionLost, StatusFail},
		{flowFailed, flowPassed, StatusFail},
		{flowPassed, flowFailed, StatusFail},
	} {
		if got := postRevocationFlows(tc.sibling, tc.replacement); got != tc.want {
			t.Errorf("sibling=%v replacement=%v got %s want %s", tc.sibling, tc.replacement, got, tc.want)
		}
	}
}

func TestAT29_AdmissionTimeoutRetainsLatestHeartbeat(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	reads := 0
	result, beat := pollAdmission(ctx, 0, func(context.Context) (admission, bool) {
		reads++
		switch reads {
		case 1:
			return admission{heartbeat: "generation 102"}, false
		case 2:
			return admission{generation: 104, heartbeat: "generation 104"}, true
		case 3:
			// The final admission check reads a newer closed policy.
			return admission{heartbeat: "generation 105"}, false
		case 4:
			cancel() // The last read failed at the polling deadline.
		default:
			t.Fatal("extra heartbeat read after cancellation")
		}
		return admission{}, false
	}, nil, func(admission) preparedFlow { return preparedFlow{} })
	if result != admissionLost || beat != "generation 105" || reads != 4 {
		t.Fatalf("outcome %v heartbeat %q reads %d", result, beat, reads)
	}
}

func TestAT29_FetchPreparationOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name                                                           string
		lost, paused, selectionFailure, prepareFailure, requestFailure bool
		want                                                           Status
	}{
		{name: "lost during selection", lost: true, selectionFailure: true, want: StatusPass},
		{name: "stable selection failure", selectionFailure: true, want: StatusFail},
		{name: "lost during origin setup", lost: true, prepareFailure: true, want: StatusPass},
		{name: "stable origin failure", prepareFailure: true, want: StatusFail},
		{name: "paused client loses admission", lost: true, paused: true, want: StatusPass},
		{name: "paused client request fails", paused: true, requestFailure: true, want: StatusFail},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reads, selections, prepared, sent, discarded := 0, 0, 0, 0, 0
			selectExit := func() bool { selections++; return !tc.selectionFailure || selections > 1 }
			if tc.paused {
				selectExit = nil
			}
			read := func(context.Context) (admission, bool) {
				reads++
				if reads > 4 {
					t.Fatal("retried a stable failure")
				}
				gen := uint64(1)
				if tc.lost && reads > 1 {
					gen++
				}
				return admission{generation: gen}, true
			}
			outcome, _ := pollAdmission(t.Context(), 0, read, selectExit, func(admission) preparedFlow {
				prepared++
				if tc.prepareFailure && prepared == 1 {
					return preparedFlow{}
				}
				return preparedFlow{send: func(a admission) bool { sent++; return !tc.requestFailure }, finish: func(used bool) {
					if !used {
						discarded++
					}
				}}
			})
			wantSends := 1
			if !tc.lost && (tc.selectionFailure || tc.prepareFailure) {
				wantSends = 0
			}
			if outcome.status() != tc.want || sent != wantSends || (tc.paused && selections != 0) || (tc.paused && tc.lost && discarded != 1) {
				t.Fatalf("outcome %v sends %d selections %d discarded %d", outcome.status(), sent, selections, discarded)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if outcome, _ := pollAdmission(ctx, 0, nil, nil, nil); outcome.status() != StatusBlocked {
		t.Fatal("missing admission became a failed request")
	}
}

func TestAT29_LateAdmissionCollectsEvidenceBeforeCaptures(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	reads := 0
	read := func(context.Context) (admission, bool) {
		reads++
		return admission{generation: 1, upload: uint64(reads)}, true
	}
	finished, originRead, snatRead := false, false, false
	evidence := fetchEvidence{
		bytes: func(ctx context.Context) (uint64, bool) { return 3, ctx.Err() == nil },
		origin: func(ctx context.Context, method, id string) (string, error) {
			originRead = method == "GET" && id == "test" && ctx.Err() == nil
			return `{"probe_id":"test","requests":1,"source_address":"192.0.2.1"}`, ctx.Err()
		},
		snat: func(ctx context.Context) string {
			snatRead = ctx.Err() == nil
			return "192.0.2.1"
		},
	}
	got, _ := pollAdmission(ctx, 0, read, nil, func(admission) preparedFlow {
		return preparedFlow{send: func(current admission) bool {
			if current.upload != 2 || ctx.Err() != nil {
				t.Fatal("missing final byte sample or expired evidence context")
			}
			return evidence.confirm(ctx, "test", current.upload+current.download, func(string, string) {})
		}, finish: func(sent bool) {
			if !sent || !originRead || !snatRead {
				t.Fatal("waiting for captures before required evidence")
			}
			cancel() // capture wait exhausts the enclosing budget
			finished = true
		}}
	})
	if !finished || got != flowPassed {
		t.Fatal("diagnostic delay changed a measured result")
	}
}

func TestAT29_StartupCleanupOutlivesReadiness(t *testing.T) {
	for _, stage := range []string{"key", "detached", "ready"} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			key, running, stops := false, false, 0
			err := startEstablished(ctx, func() error {
				key = true
				running = stage != "key"
				if stage == "ready" {
					return nil
				}
				cancel()
				return ctx.Err()
			}, func(cleanup context.Context) error {
				stops++
				deadline, ok := cleanup.Deadline()
				if !ok || time.Until(deadline) > 10*time.Second || cleanup.Err() != nil {
					t.Fatal("cleanup inherited cancellation or lost its bound")
				}
				key, running = false, false
				return nil
			})
			if stage == "ready" {
				if err != nil || stops != 0 || !key || !running {
					t.Fatal("caller did not retain ownership")
				}
			} else if err == nil || stops != 1 || key || running {
				t.Fatal("leaked partial startup")
			}
		})
	}
}
