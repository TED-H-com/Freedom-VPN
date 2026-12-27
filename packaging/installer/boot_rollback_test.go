package installer

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/google/uuid"
)

type bootReloadServices struct {
	*MemServices
	onReload func()
}

func (s *bootReloadServices) DaemonReload(ctx context.Context) error {
	if s.onReload != nil {
		s.onReload()
	}
	return s.MemServices.DaemonReload(ctx)
}

func TestAT25_BootRollbackShortWrite(t *testing.T) {
	// File size limits and SIGXFSZ handling are process-wide. Confine both
	// to a child running exactly this test, with the same disk scratch.
	const child = "FVPN_TEST_BOOT_SHORT_WRITE"
	if os.Getenv(child) != "1" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestAT25_BootRollbackShortWrite$")
		cmd.Env = append(os.Environ(), child+"=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("short-write subprocess: %v\n%s", err, out)
		}
		return
	}

	ctx := t.Context()
	dir := t.TempDir()
	env := baseEnv(t, dir)
	l := env.Layout
	old := append([]byte("#!/bin/sh\nexit 0\n# TEST ONLY "), bytes.Repeat([]byte("x"), 256<<10)...)
	first := bootRelease(t, unitDir(t), "1", old)
	if _, err := Install(ctx, env, mustReq(t, dir, first)); err != nil {
		t.Fatal(err)
	}
	next := []byte("#!/bin/sh\n# TEST ONLY replacement\nexit 0\n")
	fx := bootRelease(t, unitDir(t), "2", next)
	if err := os.Mkdir(l.pendingUpgrade(), 0700); err != nil {
		t.Fatal(err)
	}

	var normal syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &normal); err != nil {
		t.Fatal(err)
	}
	signal.Ignore(syscall.SIGXFSZ)
	limit := normal
	limit.Cur = 64 << 10
	s := &bootReloadServices{MemServices: env.Services.(*MemServices)}
	env.Services = s
	// At reload the backup and candidate are published. The obstructed
	// handoff forces rollback, and the old helper cannot fit on restore.
	s.onReload = func() {
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
			t.Fatal(err)
		}
	}
	_, failure := Upgrade(ctx, env, fx.Manifest, fx.Artifact, fx.Trust)
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &normal); err != nil {
		t.Fatal(err)
	}
	if failure == nil || !strings.Contains(failure.Error(), l.pendingUpgrade()) || !strings.Contains(failure.Error(), l.bootHelper()) {
		t.Fatalf("expected handoff and helper restore faults: %v", failure)
	}
	j, err := readInstallJournal(l)
	if err != nil || j.Phase != "open" {
		t.Fatalf("interrupted rollback was not retryable: %v", err)
	}
	var backup string
	for _, r := range j.Records {
		if r.Path == l.bootHelper() && !r.Undone && r.Data == bootDigest(next) {
			backup = r.Backup
		}
	}
	if !trustedBootFile(backup, bootDigest(old)) {
		t.Fatal("missing intact original backup")
	}
	if got, err := readRegular(l.bootHelper()); err != nil || !bytes.Equal(got, next) {
		t.Fatalf("short restore damaged the live helper: %d bytes, want %d", len(got), len(next))
	}

	// Let the next Upgrade reopen the persisted journal. The first reload
	// must see the complete original set before the candidate is retried.
	if err := os.Remove(l.pendingUpgrade()); err != nil {
		t.Fatal(err)
	}
	restored := false
	s.onReload = func() {
		restored = bootFilesMatch(l) && trustedBootFile(l.bootHelper(), bootDigest(old))
		s.onReload = nil
	}
	if _, err := Upgrade(ctx, env, fx.Manifest, fx.Artifact, fx.Trust); err != nil {
		t.Fatal(err)
	}
	if !restored || !bootFilesMatch(l) || !trustedBootFile(l.bootHelper(), bootDigest(next)) || !fileExists(l.pendingUpgrade()) {
		t.Fatal("retry did not restore the old set and then publish the new set")
	}
}

func TestAT07_PendingBootRepairProtectsReplacedNetbird(t *testing.T) {
	ctx := t.Context()
	env, token := installed(t)
	l := env.Layout
	s := &failingServices{MemServices: env.Services.(*MemServices), start: UnitBaseline}
	env.Services = s
	if _, err := Reenroll(ctx, env, token); err == nil || !strings.Contains(err.Error(), UnitBaseline) || fileExists(token) {
		t.Fatalf("did not reach pending activation: %v", err)
	}
	daemon := filepath.Join(l.SystemdDir, UnitNetbird)
	mustWrite(t, daemon, "[Service]\nType=oneshot\nExecStart=/bin/true\n")
	if _, err := Reenroll(ctx, env, token); err == nil || !strings.Contains(err.Error(), "--repair-boot-only") {
		t.Fatalf("expected repair guidance: %v", err)
	}
	fx := mustRelease(t, t.TempDir(), uuid.NewString(), "2")
	before := map[string]os.FileInfo{}
	contents := map[string][]byte{}
	for _, path := range []string{daemon, l.baselineUnit(), l.bootHelper(), l.bootOwnership(), l.journalFile(), l.nodeFile(), reenrollmentPath(l)} {
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		before[path] = info
		contents[path], err = readRegular(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	reloads := s.Reloads
	if _, err := RepairBoot(ctx, env, fx.Manifest, fx.Artifact, fx.Trust); err == nil || !strings.Contains(err.Error(), daemon) {
		t.Fatalf("expected conflict for the replaced daemon: %v", err)
	}
	for path, info := range before {
		after, err := os.Lstat(path)
		got, readErr := readRegular(path)
		if err != nil || readErr != nil || !os.SameFile(info, after) || !bytes.Equal(got, contents[path]) {
			t.Fatalf("refused repair changed %s", path)
		}
	}
	if s.Reloads != reloads || fileExists(l.pendingUpgrade()) || fileExists(token) {
		t.Fatal("refused repair changed services, handoff or token")
	}
	// Once the operator moves the replacement aside, repair can restore
	// the missing unit without changing the committed enrollment.
	if err := os.Remove(daemon); err != nil {
		t.Fatal(err)
	}
	if _, err := RepairBoot(ctx, env, fx.Manifest, fx.Artifact, fx.Trust); err != nil {
		t.Fatal(err)
	}
	if !bootFilesMatch(l) {
		t.Fatal("repair did not reconstruct the missing unit")
	}
	for _, path := range []string{l.nodeFile(), reenrollmentPath(l)} {
		if got, err := readRegular(path); err != nil || !bytes.Equal(got, contents[path]) {
			t.Fatalf("reconstruction changed %s", path)
		}
	}
}
