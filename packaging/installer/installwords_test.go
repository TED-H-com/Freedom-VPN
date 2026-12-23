package installer

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/node/updater"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
)

// failingServices fails one systemd call for one unit and passes the rest
// to MemServices.
type failingServices struct {
	*MemServices
	start, stop, enable string
}

// systemdRefusal is what systemctl prints when a job fails: two lines.
func systemdRefusal(unit string) error {
	return fmt.Errorf("Job for %s failed because the control process exited with error code.\nSee \"systemctl status %s\" for details.", unit, unit)
}

func systemdRefusalLine(unit string) string {
	return fmt.Sprintf("Job for %s failed because the control process exited with error code. See \"systemctl status %s\" for details.", unit, unit)
}

func (f *failingServices) Start(ctx context.Context, unit string) error {
	if unit == f.start {
		return systemdRefusal(unit)
	}
	return f.MemServices.Start(ctx, unit)
}

func (f *failingServices) Stop(ctx context.Context, unit string) error {
	if unit == f.stop {
		return systemdRefusal(unit)
	}
	return f.MemServices.Stop(ctx, unit)
}

func (f *failingServices) Enable(ctx context.Context, unit string) error {
	if unit == f.enable {
		return systemdRefusal(unit)
	}
	return f.MemServices.Enable(ctx, unit)
}

func unitActive(t *testing.T, s ServiceManager, unit string) bool {
	t.Helper()
	state, err := s.Active(context.Background(), unit)
	if err != nil {
		t.Fatal(err)
	}
	return state == "active"
}

func Test6_3_InstallSaysWhichStepFailedAndWhatItUndid(t *testing.T) {
	undone := "; install undid the changes this run had made"

	t.Run("a file the installer will not replace", func(t *testing.T) {
		dir := t.TempDir()
		env := baseEnv(t, dir)
		l := env.layout()
		if err := os.MkdirAll(l.EtcDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(dir, "elsewhere.pem"), l.serverCA()); err != nil {
			t.Fatal(err)
		}
		fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
		_, err := Install(context.Background(), env, mustReq(t, dir, fx))
		want := "failed: " + l.serverCA() + " is a symbolic link, and the installer replaces only regular files" + undone
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		// The run had created the release tree and its current link; the
		// rollback removed both. The link in the way is left as it was.
		for _, gone := range []string{l.OptDir, l.CurrentLink, l.Keyring, l.AptList} {
			if _, err := os.Lstat(gone); !os.IsNotExist(err) {
				t.Fatalf("%s is still there after the rollback: %v", gone, err)
			}
		}
		if target, err := os.Readlink(l.serverCA()); err != nil || target != filepath.Join(dir, "elsewhere.pem") {
			t.Fatalf("the link in the way changed: %q, %v", target, err)
		}
	})

	t.Run("a file where a directory should be", func(t *testing.T) {
		dir := t.TempDir()
		env := baseEnv(t, dir)
		l := env.layout()
		if err := os.MkdirAll(filepath.Dir(l.EtcDir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(l.EtcDir, []byte("not a directory\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
		_, err := Install(context.Background(), env, mustReq(t, dir, fx))
		want := "failed: cannot create the directory " + l.EtcDir + ": " + l.EtcDir + " is not a directory, and the installer does not replace it" + undone
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		st, serr := os.Stat(l.EtcDir)
		if serr != nil || st.Mode().Perm() != 0o644 {
			t.Fatalf("the file in the way changed mode: %v, %v", st, serr)
		}
		if raw, rerr := os.ReadFile(l.EtcDir); rerr != nil || string(raw) != "not a directory\n" {
			t.Fatalf("the file in the way changed: %q, %v", raw, rerr)
		}
	})

	t.Run("a unit that cannot be enabled", func(t *testing.T) {
		dir := t.TempDir()
		env := baseEnv(t, dir)
		l := env.layout()
		env.Services = &failingServices{MemServices: NewMemServices(), enable: UnitAgent}
		fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
		_, err := Install(context.Background(), env, mustReq(t, dir, fx))
		want := "failed: enabling " + UnitAgent + " failed: " + systemdRefusalLine(UnitAgent) + undone
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		if _, err := os.Lstat(l.CurrentLink); !os.IsNotExist(err) {
			t.Fatalf("the current link is still there after the rollback: %v", err)
		}
	})

	t.Run("a unit that does not start", func(t *testing.T) {
		dir := t.TempDir()
		env := baseEnv(t, dir)
		l := env.layout()
		services := &failingServices{MemServices: NewMemServices(), start: UnitNetbird}
		env.Services = services
		fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
		_, err := Install(context.Background(), env, mustReq(t, dir, fx))
		want := "failed: starting " + UnitNetbird + " failed: " + systemdRefusalLine(UnitNetbird) +
			"; journalctl -u " + UnitNetbird + " says why" +
			"; the release stays installed, and install stopped the services this run had started"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		for _, unit := range startOrder {
			if unitActive(t, services, unit) {
				t.Fatalf("%s is still running after the failed start", unit)
			}
		}
		// The release was in place before the services started, so a
		// failed start keeps it: the operator fixes the unit and runs
		// install again.
		if _, err := os.Lstat(l.CurrentLink); err != nil {
			t.Fatalf("the release was taken out after a failed start: %v", err)
		}
	})

	t.Run("a unit that does not stop for a new release", func(t *testing.T) {
		env, _ := alreadyInstalled(t)
		dir := t.TempDir()
		services := &failingServices{MemServices: env.Services.(*MemServices), stop: UnitAgent}
		env.Services = services
		before, err := os.Readlink(env.Layout.CurrentLink)
		if err != nil {
			t.Fatal(err)
		}
		next := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c2", "2")
		_, err = Install(context.Background(), env, mustReq(t, dir, next))
		want := "failed: stopping " + UnitAgent + " to replace its release failed: " + systemdRefusalLine(UnitAgent) + undone
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		if strings.Contains(err.Error(), "failed: failed:") {
			t.Fatalf("the refusal repeats its code: %q", err)
		}
		after, err := os.Readlink(env.Layout.CurrentLink)
		if err != nil || after != before {
			t.Fatalf("the current link moved: %q to %q, %v", before, after, err)
		}
		// The units stopped before the agent were running; rollback
		// started them again.
		for _, unit := range []string{UnitTimer, UnitNetbirdUp} {
			if !unitActive(t, services, unit) {
				t.Fatalf("%s was stopped for the release and not started again", unit)
			}
		}
	})
}

func Test6_3_UndoWordsSayWhatRollbackDid(t *testing.T) {
	l := DefaultLayout().WithRoot("/srv/node")
	if got, want := undoWords(nil, l), "install undid the changes this run had made"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	refused := errf(ExitFailed, "failed", "rollback refused a path outside the installer layout")
	want := "undoing the changes this run had made also failed: rollback refused a path outside the installer layout; the install journal " + l.journalFile() + " lists each change"
	if got := undoWords(refused, l); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	full := &fs.PathError{Op: "write", Path: "/srv/node/etc/vpn-node/agent.json", Err: syscall.ENOSPC}
	if got := undoCause(full); got != "the disk is full" {
		t.Fatalf("undoCause(%v) = %q", full, got)
	}
	if got := undoCause(fmt.Errorf("rollback: %w", refused)); got != refused.Msg {
		t.Fatalf("undoCause lost the journal's own refusal: %q", got)
	}
}

func Test6_3_FileStepRefusalsNameTheStep(t *testing.T) {
	kept := errf(ExitFailed, "failed", "/srv/node/etc/vpn-node/ca.pem is a symbolic link, and the installer replaces only regular files")
	if got := stepRefusal(kept, "cannot write %s", "/srv/node/etc/vpn-node/ca.pem"); got != kept {
		t.Fatalf("stepRefusal replaced the installer's own refusal: %v", got)
	}
	if got := readRefusal(kept, "cannot look at %s", "/srv/node/etc/vpn-node/ca.pem"); got != kept {
		t.Fatalf("readRefusal replaced the installer's own refusal: %v", got)
	}
	cases := []struct {
		err  error
		read bool
		want string
	}{
		{&fs.PathError{Op: "open", Path: "x", Err: syscall.EROFS}, false, "failed: cannot write /srv/node/x: the file system is read-only"},
		{&fs.PathError{Op: "mkdir", Path: "x", Err: syscall.ENOTDIR}, false, "failed: cannot write /srv/node/x: a file is where a directory should be"},
		{&fs.PathError{Op: "lstat", Path: "x", Err: syscall.ENOTDIR}, true, "failed: cannot write /srv/node/x: a file is where a directory should be"},
		{&fs.PathError{Op: "lstat", Path: "x", Err: fs.ErrPermission}, true, "failed: cannot write /srv/node/x: permission denied"},
		{errors.New("input/output error"), false, "failed: cannot write /srv/node/x: it could not be written"},
	}
	for _, tc := range cases {
		refuse := stepRefusal
		if tc.read {
			refuse = readRefusal
		}
		got := refuse(tc.err, "cannot write %s", "/srv/node/x")
		var e *Error
		if !errors.As(got, &e) || e.Exit != ExitFailed || got.Error() != tc.want {
			t.Fatalf("%v: got %v, want %q", tc.err, got, tc.want)
		}
	}
}

func Test6_3_ADirectoryCanBeALinkToADirectory(t *testing.T) {
	dir := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Mkdir(filepath.Join(dir, "real"), 0o755))
	must(os.WriteFile(filepath.Join(dir, "file"), []byte("x"), 0o644))
	must(os.Symlink("real", filepath.Join(dir, "to-dir")))
	must(os.Symlink("file", filepath.Join(dir, "to-file")))
	must(os.Symlink("missing", filepath.Join(dir, "dangling")))
	for name, want := range map[string]bool{"real": true, "to-dir": true, "file": false, "to-file": false, "dangling": false} {
		path := filepath.Join(dir, name)
		st, err := os.Lstat(path)
		must(err)
		if got := isDirOrLinkToDir(st, path); got != want {
			t.Fatalf("%s: got %v, want %v", name, got, want)
		}
	}
}

func Test6_3_InstallSaysWhyItCouldNotUnpackTheRelease(t *testing.T) {
	t.Run("a release without one of its programs", func(t *testing.T) {
		dir := t.TempDir()
		env := baseEnv(t, dir)
		l := env.layout()
		script := []byte("#!/bin/sh\nexit 0\n")
		fx, err := buildReleaseFixtureAt(filepath.Join(dir, "rel-short"), unitDir(t), "019a0000-0000-7000-8000-0000000000c1", "1", map[string][]byte{
			"fvpn-agent": script, "fvpn-updater": script, "fvpn-node-install": script,
		}, installerTestNow())
		if err != nil {
			t.Fatal(err)
		}
		_, err = Install(context.Background(), env, mustReq(t, dir, fx))
		want := "failed: the release archive has no fvpn-watchdog program, so it is not a complete node release; install undid the changes this run had made"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		if _, err := os.Lstat(l.releaseDir(fx.ReleaseID)); !os.IsNotExist(err) {
			t.Fatalf("the partly unpacked release is still there: %v", err)
		}
	})

	t.Run("a manifest without an installed size", func(t *testing.T) {
		dir := t.TempDir()
		env := baseEnv(t, dir)
		l := env.layout()
		fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
		v, err := VerifyArchive(fx.Manifest, fx.Artifact, fx.Trust, "amd64", installerTestNow())
		if err != nil {
			t.Fatal(err)
		}
		for i := range v.Manifest.Artifacts {
			v.Manifest.Artifacts[i].InstalledSizeBytes = 0
		}
		err = extractRelease(fx.Artifact, filepath.Join(dir, "unpacked"), "amd64", v, l)
		want := "failed: the release manifest gives no installed size for the amd64 archive, and install unpacks a release only up to that size"
		if err == nil || err.Error() != want {
			t.Fatalf("got  %v\nwant %q", err, want)
		}
	})

	t.Run("an archive that cannot be read", func(t *testing.T) {
		dir := t.TempDir()
		env := baseEnv(t, dir)
		missing := filepath.Join(dir, "gone.tar.zst")
		err := extractRelease(missing, filepath.Join(dir, "unpacked"), "amd64", Verified{}, env.layout())
		want := "failed: cannot read the release archive " + missing + ": there is no such file"
		if err == nil || err.Error() != want {
			t.Fatalf("got  %v\nwant %q", err, want)
		}
	})
}

func Test6_3_UnpackWordsSayWhyTheUnpackerRefused(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{&updater.OpError{Code: apierr.DiskSpaceLow, Detail: "extract", Retry: true}, "the disk does not have room for the unpacked release"},
		{&updater.OpError{Code: apierr.SizeMismatch, Detail: "archive expands past the manifest"}, "it unpacks to more than the manifest's installed size"},
		{&updater.OpError{Code: apierr.HashMismatch, Detail: "artifact is not zstd"}, "it is not a zstd-compressed archive"},
		{&updater.OpError{Code: apierr.ValidationFailed, Detail: "archive path escapes"}, "it holds an entry the installer does not unpack (archive path escapes)"},
		{&updater.OpError{Code: apierr.ValidationFailed}, "it holds an entry the installer does not unpack"},
		{&fs.PathError{Op: "write", Path: "x", Err: syscall.ENOSPC}, "the disk is full"},
	}
	for _, tc := range cases {
		if got := unpackWords(tc.err); got != tc.want {
			t.Fatalf("unpackWords(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}
