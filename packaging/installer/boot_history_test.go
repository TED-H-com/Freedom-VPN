package installer

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
	"github.com/google/uuid"
)

// tests/installer/boot-history.sh builds the released watchdog and CLI in
// isolation. Run the installed unit commands, substituting only the listing.
func TestAT25_ReleasedWatchdogRollback(t *testing.T) {
	dir := os.Getenv("FVPN_BOOT_HISTORY")
	if dir == "" {
		t.Skip("use tests/installer/boot-history.sh with local v1.0.0 history")
	}
	ctx := t.Context()
	env, _ := alreadyInstalled(t)
	l := env.Layout
	read := func(path string) []byte {
		t.Helper()
		raw, err := readRegular(path)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	old := bootRelease(t, filepath.Join(dir, "deploy/node/systemd"), "1", read(filepath.Join(dir, "old")))
	v, err := VerifyArchive(old.Manifest, old.Artifact, old.Trust, "amd64", env.now())
	check(err)
	check(retainArchive(l, nil, old.Artifact, "amd64", v))
	check(os.Rename(filepath.Join(old.Dir, "tree-1"), l.releaseDir(old.ReleaseID)))
	check(fsutil.WriteFileAtomic(l.releaseManifest(old.ReleaseID), v.Raw, 0600))
	cur, _ := readInstalled(l)
	cur.ReleaseID, cur.ManifestSHA256 = old.ReleaseID, v.SHA
	body, err := marshalIndent(cur)
	check(err)
	check(fsutil.WriteFileAtomic(l.installedFile(), body, 0600))
	check(fsutil.SwitchSymlink(l.CurrentLink, "releases/"+old.ReleaseID))
	stripBootInstall(t, l)
	oldUnit := rewriteUnit(string(read(filepath.Join(l.unitSourceDir(old.ReleaseID), UnitNetbird))), l)
	check(os.WriteFile(filepath.Join(l.SystemdDir, UnitNetbird), []byte(oldUnit), 0644))
	s := env.Services.(*MemServices)
	s.SetActive(UnitBaseline, "inactive")
	check(s.Disable(ctx, UnitBaseline))
	check(os.MkdirAll(filepath.Dir(l.ProcBootID), 0755))
	mustWrite(t, l.ProcBootID, uuid.NewString()+"\n")
	run := func(ctx context.Context, path string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, path, args...)
		cmd.Env = []string{"PATH=" + dir, "TMPDIR=" + dir}
		return cmd.CombinedOutput()
	}
	orig := env.Command
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if len(args) == 1 && args[0] == "boot-protocol" {
			return run(ctx, name, args...)
		}
		return orig(ctx, name, args...)
	}
	for _, arg := range []string{"boot-baseline", "verify-enforcement"} {
		_, err := run(ctx, filepath.Join(l.CurrentLink, "fvpn-watchdog"), arg, "-config", l.agentConfig())
		var status *exec.ExitError
		if !errors.As(err, &status) || status.ExitCode() != 2 {
			t.Fatalf("released %s did not reject %s", old.ReleaseID, arg)
		}
		t.Logf("released watchdog %s exited 2", arg)
	}
	bad := bootRelease(t, unitDir(t), "2", read(filepath.Join(dir, "old")))
	if _, err := Upgrade(ctx, env, bad.Manifest, bad.Artifact, bad.Trust); err == nil || !strings.Contains(err.Error(), "does not support") || fileExists(l.bootHelper()) || fileExists(l.baselineUnit()) {
		t.Fatalf("published incompatible signed checker: %v", err)
	}
	verify := func() {
		t.Helper()
		check(verifyCurrentTree(ctx, l))
		check(requireBootUnits(ctx, env))
		assertStableGate(t, l)
		if !baselineEnabled(ctx, s) {
			t.Fatal("baseline disabled")
		}
		for _, u := range []struct{ name, prefix string }{{UnitBaseline, "ExecStart="}, {UnitNetbird, "ExecStartPre="}} {
			raw := string(read(filepath.Join(l.SystemdDir, u.name)))
			_, line, ok := strings.Cut(raw, "\n"+u.prefix)
			line, _, _ = strings.Cut(line, "\n")
			if !ok || !strings.HasPrefix(line, l.bootHelper()+" ") {
				t.Fatal("no stable gate")
			}
			args := strings.Fields(line)
			if _, err := run(ctx, args[0], args[1:]...); err != nil {
				t.Fatalf("%s failed: %v", u.name, err)
			}
		}
	}
	next := bootRelease(t, unitDir(t), "3", read(filepath.Join(dir, "new")))
	check(os.Mkdir(l.pendingUpgrade(), 0700))
	if _, err := Upgrade(ctx, env, next.Manifest, next.Artifact, next.Trust); err == nil || !strings.Contains(err.Error(), l.pendingUpgrade()) {
		t.Fatalf("did not reach handoff: %v", err)
	}
	verify()
	t.Log("both unit commands passed with old current after failed pending write")
	check(os.Remove(l.pendingUpgrade()))
	_, err = Upgrade(ctx, env, next.Manifest, next.Artifact, next.Trust)
	check(err)
	// Model the updater's switch, rollback and candidate collection.
	check(fsutil.SwitchSymlink(l.CurrentLink, "releases/"+next.ReleaseID))
	check(fsutil.SwitchSymlink(l.CurrentLink, "releases/"+old.ReleaseID))
	check(os.RemoveAll(l.releaseDir(next.ReleaseID)))
	verify()
	t.Log("both unit commands passed after rollback and candidate removal")
}
