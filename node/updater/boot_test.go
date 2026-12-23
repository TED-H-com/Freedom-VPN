package updater

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/internal/healthattest"
	"github.com/TED-H-com/Freedom-VPN/node/internal/updatejournal"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/google/uuid"
)

// systemctl start cannot complete while the unit ordered before the agent
// is still activating. Only the test deadline can break a circular wait.
type orderedServices struct {
	ServiceManager
	active  chan struct{}
	stalled bool
	onStart func(string)
}

func (s *orderedServices) Start(ctx context.Context, dir string) error {
	select {
	case <-s.active:
		if s.onStart != nil {
			s.onStart(dir)
		}
		return s.ServiceManager.Start(ctx, dir)
	case <-ctx.Done():
		s.stalled = true
		return ctx.Err()
	}
}

func TestAT25_OrderedBootRecovery(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		stage                       updatejournal.Stage
		failCandidate, failRollback bool
		want                        updatejournal.Stage
	}{
		{"prepared", updatejournal.StagePrepared, false, false, updatejournal.StageLocallySucceeded},
		{"stopped", updatejournal.StageStopped, false, false, updatejournal.StageLocallySucceeded},
		{"migrated", updatejournal.StageMigrated, false, false, updatejournal.StageLocallySucceeded},
		{"switched", updatejournal.StageSwitched, false, false, updatejournal.StageLocallySucceeded},
		{"rolling_back", updatejournal.StageRollingBack, true, false, updatejournal.StageRolledBack},
		{"checking", updatejournal.StageChecking, true, false, updatejournal.StageRolledBack},
		{"failed_restore", updatejournal.StageRollingBack, true, true, updatejournal.StageRecoveryRequired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _, _, _, work := crashWorld(t, false)
			candidate, old := work.Intent.ReleaseId.String(), work.Serving[1].String()
			if code, out := runChild(t, w, work, []string{candidate}, string(tc.stage)); code != 86 {
				t.Fatalf("crash at %s: exit %d %s", tc.stage, code, out)
			}
			// Only waits in recovery count against the deadline, independent
			// of the time the host needs to fsync the real journal.
			synctest.Test(t, func(t *testing.T) {
				w.t = t
				w.eng.Journal = openJournal(t, w.layout.Journal)
				w.eng.Node.BootID = uuid.New()
				gate := FileGate{Path: filepath.Join(w.layout.Journal, "forwarding.blocked")}
				w.eng.Gate = gate
				meter := FileMeter{Path: filepath.Join(w.layout.State, "meter.checkpoint")}
				w.eng.Meter = meter
				var checked []string
				useAttest(w, func(ch healthattest.Challenge) (healthattest.Attestation, bool) {
					if !gate.Blocked() {
						t.Fatal("forwarding open before health verification")
					}
					checked = append(checked, ch.ReleaseID)
					at := goodAttest(ch, api.PublicationIntentPublished)
					if ch.ReleaseID == candidate && tc.failCandidate || ch.ReleaseID == old && tc.failRollback {
						at.Checks.TunnelProbe.Status = api.HealthCheckStatusFailed
					}
					return at, true
				})
				svc := &orderedServices{ServiceManager: w.eng.Services, active: make(chan struct{})}
				w.eng.Services = svc
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				err := w.eng.RecoverBoot(ctx, func() error {
					p, err := w.eng.Journal.Pointers(ctx)
					if err != nil || p.LastGood != old || !gate.Blocked() || !w.eng.lockHeld || len(w.outcomes()) != 0 {
						t.Fatalf("premature readiness: pointers %+v, err %v, blocked %v, locked %v", p, err, gate.Blocked(), w.eng.lockHeld)
					}
					switch tc.stage {
					case updatejournal.StagePrepared:
						w.mustCurrent(uuid.MustParse(old))
						cp := agentBarrier(t, w.eng.Node.BootID)()
						cp.BarrierID = strings.TrimSpace(string(fileBytes(t, gate.Path)))
						raw, err := json.Marshal(cp)
						if err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(meter.Path, raw, 0600); err != nil {
							t.Fatal(err)
						}
					case updatejournal.StageRollingBack:
						w.mustCurrent(uuid.MustParse(old))
					default:
						w.mustCurrent(uuid.MustParse(candidate))
					}
					close(svc.active)
					return nil
				})
				if svc.stalled {
					t.Fatalf("%s: start waited for the still-activating recovery unit until the deadline", tc.stage)
				}
				if ctx.Err() != nil || (tc.failRollback && !errors.Is(err, ErrMembersBlocked)) || (!tc.failRollback && err != nil) {
					t.Fatalf("recover: %v, deadline: %v", err, ctx.Err())
				}
				last, err := w.eng.Journal.LastTxn(ctx)
				if err != nil || last.Stage != tc.want {
					t.Fatalf("stage %s, want %s, err %v", last.Stage, tc.want, err)
				}
				want := old
				if tc.want == updatejournal.StageLocallySucceeded {
					want = candidate
				}
				w.mustCurrent(uuid.MustParse(want))
				p, err := w.eng.Journal.Pointers(ctx)
				if err != nil || p.LastGood != want || gate.Blocked() != tc.failRollback || len(checked) == 0 || checked[len(checked)-1] != want {
					t.Fatalf("pointers %+v, err %v, blocked %v, checked %v", p, err, gate.Blocked(), checked)
				}
				if _, err := w.eng.Journal.ActiveTxn(ctx); !errors.Is(err, updatejournal.ErrNotFound) || len(w.outcomes()) != 1 {
					t.Fatalf("active transaction error %v, results %v", err, w.outcomes())
				}
			})
		})
	}
}

func TestAT25_BootNotificationFailureLeavesWorkForRun(t *testing.T) {
	w, _, _, _, _, work := crashWorld(t, false)
	if code, out := runChild(t, w, work, nil, string(updatejournal.StageChecking)); code != 86 {
		t.Fatalf("crash before checking: exit %d %s", code, out)
	}
	w.eng.Journal = openJournal(t, w.layout.Journal)
	w.eng.Node.BootID = uuid.New()
	useAttest(w, func(ch healthattest.Challenge) (healthattest.Attestation, bool) {
		return goodAttest(ch, api.PublicationIntentPublished), true
	})
	refused := errors.New("TEST ONLY readiness refused")
	err := w.eng.RecoverBoot(t.Context(), func() error { return refused })
	if !errors.Is(err, refused) {
		t.Fatal(err)
	}
	txn, err := w.eng.Journal.ActiveTxn(t.Context())
	blocked, _, _ := w.gate.snapshot()
	if _, starts := w.svc.counts(); err != nil || txn.Stage != updatejournal.StageChecking || !blocked || starts != 0 || len(w.outcomes()) != 0 {
		t.Fatalf("failed notification: stage %s, err %v, blocked %v, starts %d", txn.Stage, err, blocked, starts)
	}
	if _, _, err := healthattest.ReadChallenge(w.layout.Journal); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("challenge still live: %v", err)
	}
	w.src.err = ErrNoWork
	if err := w.run(); err != nil {
		t.Fatal(err)
	}
	w.mustCurrent(work.Intent.ReleaseId)
	if res := w.oneResult(); res.State != api.UpdateResultStateSucceeded || !res.MemberForwardingEnabled {
		t.Fatalf("resume: %s, forwarding %v", res.State, res.MemberForwardingEnabled)
	}
}

func TestAT25_BootChallengeAfterStartup(t *testing.T) {
	for _, stage := range []updatejournal.Stage{updatejournal.StageChecking, updatejournal.StageRollingBack, updatejournal.StageSwitched} {
		t.Run(string(stage), func(t *testing.T) {
			w, _, _, _, _, work := crashWorld(t, false)
			candidate := work.Intent.ReleaseId.String()
			if code, out := runChild(t, w, work, []string{candidate}, string(stage)); code != 86 {
				t.Fatalf("crash at %s: exit %d %s", stage, code, out)
			}
			w.eng.Journal = openJournal(t, w.layout.Journal)
			w.eng.Node.BootID = uuid.New()
			now := fixedNow()
			w.eng.Now = func() time.Time { return now }
			useAttest(w, func(ch healthattest.Challenge) (healthattest.Attestation, bool) {
				if ch.IssuedAt.Before(now) {
					t.Fatalf("challenge already aged %s while agent startup was queued", now.Sub(ch.IssuedAt))
				}
				at := goodAttest(ch, api.PublicationIntentPublished)
				if stage == updatejournal.StageSwitched && ch.ReleaseID == candidate {
					at.Checks.TunnelProbe.Status = api.HealthCheckStatusFailed
				}
				return at, true
			})
			w.eng.Attest.TTL = HealthChallengeTTL
			var running string
			svc := &orderedServices{ServiceManager: w.eng.Services, active: make(chan struct{}), onStart: func(dir string) {
				// Each fresh start can outlast the TTL, even a rollback
				// after the candidate was already allowed to start.
				if running != dir {
					now = now.Add(50 * time.Second)
					running = dir
				}
			}}
			w.eng.Services = svc
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			if err := w.eng.RecoverBoot(ctx, func() error {
				close(svc.active)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			want := updatejournal.StageLocallySucceeded
			if stage != updatejournal.StageChecking {
				want = updatejournal.StageRolledBack
			}
			if last, err := w.eng.Journal.LastTxn(ctx); err != nil || last.Stage != want {
				t.Fatalf("stage %s, want %s: %v", last.Stage, want, err)
			}
		})
	}
}

func TestAT25_BootRefusalPreservesLastAttempt(t *testing.T) {
	for _, tc := range []struct {
		stage                updatejournal.Stage
		prefix, prior, final string
		want                 updatejournal.Stage
	}{
		{updatejournal.StageChecking, "checks-", "7", "8", updatejournal.StageLocallySucceeded},
		{updatejournal.StageRollingBack, "rollback-", "2", "3", updatejournal.StageRolledBack},
	} {
		t.Run(string(tc.stage), func(t *testing.T) {
			w, _, _, _, _, work := crashWorld(t, false)
			if code, out := runChild(t, w, work, []string{work.Intent.ReleaseId.String()}, string(tc.stage)); code != 86 {
				t.Fatalf("crash at %s: exit %d %s", tc.stage, code, out)
			}
			w.eng.Journal = openJournal(t, w.layout.Journal)
			w.eng.Node.BootID = uuid.New()
			txn, err := w.eng.Journal.ActiveTxn(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(w.layout.Journal, tc.prefix+txn.TxnID)
			if err := os.WriteFile(path, []byte(tc.prior), 0600); err != nil {
				t.Fatal(err)
			}
			useAttest(w, func(ch healthattest.Challenge) (healthattest.Attestation, bool) {
				if got := string(fileBytes(t, path)); got != tc.final {
					t.Fatalf("verifying with %s%s, want %s", tc.prefix, got, tc.final)
				}
				return goodAttest(ch, api.PublicationIntentPublished), true
			})
			refused := errors.New("TEST ONLY readiness refused")
			if err := w.eng.RecoverBoot(t.Context(), func() error { return refused }); !errors.Is(err, refused) {
				t.Fatal(err)
			}
			if got := string(fileBytes(t, path)); got != tc.prior {
				t.Fatalf("refused notification advanced %s to %s from %s", tc.prefix, got, tc.prior)
			}
			w.src.err = ErrNoWork
			if err := w.run(); err != nil {
				t.Fatal(err)
			}
			last, err := w.eng.Journal.LastTxn(t.Context())
			if err != nil || last.Stage != tc.want {
				t.Fatalf("retry: %s, want %s, err %v", last.Stage, tc.want, err)
			}
		})
	}
}

func TestAT25_AgentDefersActiveRecovery(t *testing.T) {
	w, _, _, _, _, work := crashWorld(t, false)
	candidate, old := work.Intent.ReleaseId.String(), work.Serving[1].String()
	if code, out := runChild(t, w, work, nil, string(updatejournal.StageChecking)); code != 86 {
		t.Fatalf("crash before checking: exit %d %s", code, out)
	}
	w.eng.Journal = openJournal(t, w.layout.Journal)
	w.eng.Node.BootID = uuid.New()
	useAttest(w, func(ch healthattest.Challenge) (healthattest.Attestation, bool) {
		at := goodAttest(ch, api.PublicationIntentPublished)
		if ch.ReleaseID == candidate {
			at.Checks.TunnelProbe.Status = api.HealthCheckStatusFailed
		}
		return at, true
	})
	refused := errors.New("TEST ONLY readiness refused")
	if err := w.eng.RecoverBoot(t.Context(), func() error { return refused }); !errors.Is(err, refused) {
		t.Fatal(err)
	}
	// The agent gets the released lock first. Model its read-only /opt
	// mount by refusing the rename of the temporary current symlink.
	current := w.eng.Layout.Current
	w.eng.Layout.Current = t.TempDir() // rename of a symlink over a directory must fail
	err := w.eng.RecoverAgent(t.Context())
	txn, activeErr := w.eng.Journal.ActiveTxn(t.Context())
	blocked, _, _ := w.gate.snapshot()
	if _, starts := w.svc.counts(); ExitCode(err) != ExitAgentPending || activeErr != nil || txn.Stage != updatejournal.StageChecking || !blocked || starts != 0 {
		last, _ := w.eng.Journal.LastTxn(t.Context())
		t.Fatalf("agent child: err %v, last stage %s, blocked %v, starts %d", err, last.Stage, blocked, starts)
	}
	w.mustCurrent(uuid.MustParse(candidate))
	w.eng.Layout.Current = current
	w.src.err = ErrNoWork
	if err := w.run(); err != nil {
		t.Fatal(err)
	}
	w.mustCurrent(uuid.MustParse(old))
	if last, err := w.eng.Journal.LastTxn(t.Context()); err != nil || last.Stage != updatejournal.StageRolledBack {
		t.Fatalf("independent retry: stage %s, err %v", last.Stage, err)
	}
	if res := w.oneResult(); res.State != api.UpdateResultStateRolledBack || !res.MemberForwardingEnabled {
		t.Fatalf("resume: %s, forwarding %v", res.State, res.MemberForwardingEnabled)
	}
}
