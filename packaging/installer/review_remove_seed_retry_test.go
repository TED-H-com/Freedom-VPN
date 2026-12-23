package installer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/node/updater"
	"github.com/TED-H-com/Freedom-VPN/pkg/envelope"
	"github.com/google/uuid"
)

func TestD089_ReenrollAfterCentralSwitch(t *testing.T) {
	ctx := t.Context()
	env, _, engine := seededInstall(t)
	l := env.Layout
	b := mustRelease(t, t.TempDir(), uuid.NewString(), "2")
	trust, err := os.ReadFile(b.Trust)
	if err != nil {
		t.Fatal(err)
	}
	engine.ReleaseTrust, err = envelope.ParseNodeTrustStoreJSON(trust)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Upgrade(ctx, env, b.Manifest, b.Artifact, b.Trust); err != nil {
		t.Fatal(err)
	}
	if err := engine.ApplyPending(ctx, l.pendingUpgrade()); err != nil {
		t.Fatal(err)
	}
	// Central delivery keeps only the digest-named envelope and journal copy.
	if err := os.Rename(l.releaseManifest(b.ReleaseID), filepath.Join(l.StagingDir, "manifest-"+b.SHA+".json")); err != nil {
		t.Fatal(err)
	}
	next := env.Command
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if name == l.updaterBin() && args[0] == "seed" {
			if len(args) == 2 {
				return seedHelp()
			}
			return nil, engine.Seed(ctx, args[4], args[6])
		}
		return next(ctx, name, args...)
	}
	token := filepath.Join(t.TempDir(), "token")
	writeToken(t, token)
	r, err := Reenroll(ctx, env, token)
	if err != nil || r.Baseline.Status != "seeded" || fileExists(reenrollmentPath(l)) {
		t.Fatalf("central envelope unavailable: %v", err)
	}
}

func TestAT07_SeedFailureEndsReenrollment(t *testing.T) {
	env, token := installed(t)
	seedFake(env, seedHelp, func() ([]byte, error) { return nil, exitStatus(t, 1) })
	_, err := Reenroll(t.Context(), env, token)
	if err == nil || AsError(err).Code != "baseline_failed" || !strings.Contains(err.Error(), "install") || readBaseline(env.Layout).Status != "failed" {
		t.Fatalf("missing baseline failure: %v", err)
	}
	if _, err := Remove(t.Context(), env, false); err != nil {
		t.Fatal(err)
	}
}

func TestD089_InitialSeedCanRetry(t *testing.T) {
	for _, mode := range []string{"failure", "interrupted"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			l := env.Layout
			req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "1"))
			var engine *updater.Engine
			seedFake(env, seedHelp, func() ([]byte, error) {
				cfg, err := updater.LoadConfig(l.updaterConfig())
				if err != nil {
					t.Fatal(err)
				}
				cfg.MTLSCert, cfg.MTLSKey, cfg.MTLSCA, cfg.ResultURL = "", "", "", ""
				engine, err = cfg.Engine()
				if err != nil {
					t.Fatal(err)
				}
				engine.Now = env.Now
				engine.Services = &reconcileServices{}
				engine.Meter, engine.Health = reconcileMeter{}, reconcileHealth{}
				t.Cleanup(func() { _ = engine.Close() })
				if err := engine.Recover(t.Context()); err != nil {
					t.Fatal(err)
				}
				return nil, errors.New("TEST ONLY seed failure")
			})
			if _, err := Install(t.Context(), env, req); err == nil || AsError(err).Code != "baseline_failed" {
				t.Fatalf("seed: %v", err)
			} else if !strings.Contains(err.Error(), "rerun install") {
				t.Error("missing same-release retry instructions")
			}
			marker := filepath.Join(l.InstallDir, "activation.pending")
			if mode == "interrupted" {
				// Older builds cleared activation before calling seed.
				_ = os.Remove(marker)
				mustRemove(t, l.baselineFile())
			} else if !fileExists(marker) {
				t.Error("cleared activation on failed seed")
			}
			inc := readInc(t, l)
			cur, _ := readInstalled(l)
			seedFake(env, seedHelp, func() ([]byte, error) {
				return nil, engine.Seed(t.Context(), l.releaseManifest(cur.ReleaseID), l.releaseDir(cur.ReleaseID))
			})
			res, err := Install(t.Context(), env, req)
			if err != nil || res.IncarnationID != inc || res.Baseline.Status != "seeded" || fileExists(marker) {
				t.Fatalf("same release retry: %v", err)
			}
		})
	}
}

func TestAT07_ReenrollmentReceiptFailure(t *testing.T) {
	env, req := alreadyInstalled(t)
	l := env.Layout
	writeToken(t, req.TokenFile)
	mustRemove(t, l.baselineFile())
	if err := os.Mkdir(l.baselineFile(), 0700); err != nil {
		t.Fatal(err)
	}
	_, err := Reenroll(t.Context(), env, req.TokenFile)
	if err == nil || fileExists(reenrollmentPath(l)) || AsError(err).Code != "baseline_failed" || !strings.Contains(err.Error(), "rerun install") {
		t.Fatalf("missing receipt recovery: %v", err)
	}
	inc := readInc(t, l)
	mustRemove(t, l.baselineFile())
	if r, err := Install(t.Context(), env, req); err != nil || r.IncarnationID != inc {
		t.Fatalf("receipt retry: %v", err)
	}
}
