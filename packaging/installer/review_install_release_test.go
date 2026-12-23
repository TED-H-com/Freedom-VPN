package installer

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/node/updater"
	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
	"github.com/TED-H-com/Freedom-VPN/pkg/envelope"
	"github.com/google/uuid"
)

func seededInstall(t *testing.T) (*Env, ReleaseFixture, *updater.Engine) {
	t.Helper()
	ctx := t.Context()
	dir := t.TempDir()
	env := baseEnv(t, dir)
	l := env.Layout
	a := mustRelease(t, dir, uuid.NewString(), "1")
	if _, err := Install(ctx, env, mustReq(t, dir, a)); err != nil {
		t.Fatal(err)
	}
	cfg, err := updater.LoadConfig(l.updaterConfig())
	if err != nil {
		t.Fatal(err)
	}
	cfg.MTLSCert, cfg.MTLSKey, cfg.MTLSCA, cfg.ResultURL = "", "", "", ""
	engine, err := cfg.Engine()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = engine.Close() })
	engine.Now = env.Now
	engine.Services = &reconcileServices{}
	engine.Meter, engine.Health = reconcileMeter{}, reconcileHealth{}
	if err := engine.Seed(ctx, l.releaseManifest(a.ReleaseID), l.releaseDir(a.ReleaseID)); err != nil {
		t.Fatal(err)
	}
	return env, a, engine
}

func refuseDirectInstall(t *testing.T, env *Env, fx ReleaseFixture, code string) {
	t.Helper()
	l := env.Layout
	before := upgradeTrees(t, l)
	record := hashFile(t, l.installedFile())
	unit := filepath.Join(l.SystemdDir, UnitAgent)
	unitHash := hashFile(t, unit)
	if _, err := Install(t.Context(), env, mustReq(t, t.TempDir(), fx)); err == nil || AsError(err).Code != code {
		t.Errorf("direct install returned %v, want %s", err, code)
	}
	if before != upgradeTrees(t, l) || record != hashFile(t, l.installedFile()) || unitHash != hashFile(t, unit) {
		t.Fatal("direct install changed the release, its record or its units")
	}
}

func TestPKG01_InstallRefusesSeededReplacement(t *testing.T) {
	env, a, _ := seededInstall(t)
	refuseDirectInstall(t, env, mustRelease(t, t.TempDir(), uuid.NewString(), "2"), "installed_state")
	if _, err := Install(t.Context(), env, mustReq(t, t.TempDir(), a)); err != nil {
		t.Fatalf("same release should remain installable: %v", err)
	}
}

// Exercise a real seed and apply. The install record and the seed probe
// result both predate the journal, so neither can decide what is current.
func TestPKG01_InstallRespectsJournal(t *testing.T) {
	ctx := t.Context()
	env, a, engine := seededInstall(t)
	l := env.Layout
	b := mustRelease(t, t.TempDir(), uuid.NewString(), "2")
	c := mustRelease(t, t.TempDir(), uuid.NewString(), "3")
	trust, err := os.ReadFile(c.Trust)
	if err != nil {
		t.Fatal(err)
	}
	engine.ReleaseTrust, err = envelope.ParseNodeTrustStoreJSON(trust)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Upgrade(ctx, env, c.Manifest, c.Artifact, c.Trust); err != nil {
		t.Fatal(err)
	}
	if err := engine.ApplyPending(ctx, l.pendingUpgrade()); err != nil {
		t.Fatal(err)
	}
	if p, err := engine.Journal.Pointers(ctx); err != nil || p.CurrentRelease != c.ReleaseID {
		t.Fatalf("journal switch: %+v %v", p, err)
	}
	refuseDirectInstall(t, env, b, "DOWNGRADE")
	refuseDirectInstall(t, env, mustRelease(t, t.TempDir(), c.ReleaseID, "3"), "IMMUTABLE")
	if err := fsutil.SwitchSymlink(l.CurrentLink, "releases/"+a.ReleaseID); err != nil {
		t.Fatal(err)
	}
	refuseDirectInstall(t, env, a, "installed_state")
}
