package installer

import (
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/packaging/release"
	"github.com/google/uuid"
	"golang.org/x/sys/unix"
)

func TestPKG01_UpdaterInitializationRecovery(t *testing.T) {
	t.Run("empty before migration", func(t *testing.T) {
		dir := t.TempDir()
		env := baseEnv(t, dir)
		l := env.Layout
		req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "1"))
		s := &failingServices{MemServices: NewMemServices(), start: UnitRecover}
		journal := filepath.Join(l.UpdateJournal, "journal.db")
		env.Services = &serviceStartHook{s, func() { mustWrite(t, journal, "") }}
		if _, err := Install(t.Context(), env, req); err == nil || !fileExists(journal) {
			t.Fatal("missed recovery failure")
		}
		s.start = ""
		if _, err := Install(t.Context(), env, req); err != nil {
			t.Fatalf("could not resume initial activation: %v", err)
		}
		if _, err := Install(t.Context(), env, req); err == nil {
			t.Fatal("accepted uninitialized journal without pending activation")
		}
	})
	t.Run("newer schema", func(t *testing.T) {
		env, a, _ := seededInstall(t)
		db, err := sql.Open("sqlite", filepath.Join(env.Layout.UpdateJournal, "journal.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec("PRAGMA user_version=3"); err != nil {
			t.Fatal(err)
		}
		refuseDirectInstall(t, env, a, "installed_state")
	})
	t.Run("unversioned with evidence", func(t *testing.T) {
		env, req := alreadyInstalled(t)
		l := env.Layout
		mustWrite(t, filepath.Join(l.InstallDir, "activation.pending"), "")
		db, err := sql.Open("sqlite", filepath.Join(l.UpdateJournal, "journal.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec("CREATE TABLE evidence(id INTEGER)"); err != nil {
			t.Fatal(err)
		}
		if _, err := Install(t.Context(), env, req); err == nil {
			t.Fatal("ignored unversioned updater evidence")
		}
	})
}

func TestPKG01_UpgradeUsesOnlyPrivateCopy(t *testing.T) {
	env, _ := alreadyInstalled(t)
	dir := t.TempDir()
	// The candidate must not hit the initial release's cached archive.
	script := []byte("#!/bin/sh\n# TEST ONLY candidate\nexit 0\n")
	b, err := buildReleaseFixtureAt(dir, unitDir(t), uuid.NewString(), "2", map[string][]byte{
		"fvpn-agent": script, "fvpn-updater": script, "fvpn-watchdog": script, "fvpn-node-install": script,
	}, env.now())
	if err != nil {
		t.Fatal(err)
	}
	expected := hashFile(t, b.Artifact)
	// Count opens of the caller's inode, without racing extraction. Only
	// initial verification and acquiring the private copy may open it.
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	if _, err := unix.InotifyAddWatch(fd, b.Artifact, unix.IN_OPEN|unix.IN_CLOSE_NOWRITE); err != nil {
		t.Fatal(err)
	}
	if _, err := Upgrade(t.Context(), env, b.Manifest, b.Artifact, b.Trust); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4096)
	n, err := unix.Read(fd, buf)
	if err != nil {
		t.Fatal(err)
	}
	opens := 0
	for n >= unix.SizeofInotifyEvent {
		if binary.NativeEndian.Uint32(buf[4:8])&unix.IN_OPEN != 0 {
			opens++
		}
		size := unix.SizeofInotifyEvent + int(binary.NativeEndian.Uint32(buf[12:16]))
		buf = buf[size:]
		n -= size
	}
	if opens < 1 || opens > 2 {
		t.Errorf("opened caller archive %d times, including after extraction", opens)
	}
	mustWrite(t, b.Artifact, "TEST ONLY replacement")
	var rec pendingRelease
	raw, err := os.ReadFile(env.Layout.pendingUpgrade())
	if err != nil || json.Unmarshal(raw, &rec) != nil {
		t.Fatal("missing handoff")
	}
	info, err := os.Stat(rec.ArtifactPath)
	if err != nil || info.Mode().Perm() != 0600 || hashFile(t, rec.ArtifactPath) != expected {
		t.Fatal("handoff did not keep the verified private archive")
	}
}

func TestENR03_InstallRefusesUnfinishedFirstBoot(t *testing.T) {
	env, req := alreadyInstalled(t)
	l := env.Layout
	if _, err := ImagePrepare(t.Context(), env, true); err != nil {
		t.Fatal(err)
	}
	writeToken(t, l.firstbootToken())
	s := &failingServices{MemServices: env.Services.(*MemServices), enable: UnitAgent}
	env.Services = s
	if _, err := FirstBoot(t.Context(), env); err == nil || fileExists(l.firstbootToken()) {
		t.Fatal("missed first boot activation failure")
	}
	inc := readInc(t, l)
	s.enable = ""
	result, err := Install(t.Context(), env, req)
	if err == nil || !strings.Contains(err.Error(), "firstboot") || !fileExists(filepath.Join(l.VarDir, "firstboot.pending")) {
		t.Fatalf("install bypassed first boot: %+v, %v", result, err)
	}
	if result, err := FirstBoot(t.Context(), env); err != nil || result.IncarnationID != inc || !unitActive(t, s, UnitAgent) {
		t.Fatalf("first boot retry: %v", err)
	}
}

// If a reader does open the FIFO, unblock it immediately and report that
// attempt. This avoids a timeout even on the regressed implementation.
func observeFIFO(t *testing.T, path string, run func() error) {
	t.Helper()
	if err := unix.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	opened := make(chan bool, 1)
	go func() {
		for {
			fd, err := unix.Open(path, unix.O_NONBLOCK|unix.O_WRONLY, 0)
			if err == nil {
				_ = unix.Close(fd)
				opened <- true
				return
			}
			select {
			case <-done:
				opened <- false
				return
			case <-time.After(time.Millisecond):
			}
		}
	}()
	err := run()
	close(done)
	if <-opened || err == nil {
		t.Fatalf("opened or accepted FIFO %s: %v", filepath.Base(path), err)
	}
}

func TestPKG01_RejectFIFOWithoutOpening(t *testing.T) {
	t.Run("unit", func(t *testing.T) {
		env, req := alreadyInstalled(t)
		l := env.Layout
		cur, _ := readInstalled(l)
		path := filepath.Join(l.unitSourceDir(cur.ReleaseID), UnitAgent)
		mustRemove(t, path)
		observeFIFO(t, path, func() error { _, err := Install(t.Context(), env, req); return err })
	})
	t.Run("keyring", func(t *testing.T) {
		env := baseEnv(t, t.TempDir())
		j, err := openJournal(env)
		if err != nil {
			t.Fatal(err)
		}
		path := env.Layout.Keyring
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		observeFIFO(t, path, func() error { return j.WriteFile(path, []byte("TEST ONLY"), 0644) })
	})
}

func TestPKG01_RetainOnlyUbuntuBaseline(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	a := mustRelease(t, dir, uuid.NewString(), "1")
	v, err := VerifyArchive(a.Manifest, a.Artifact, a.Trust, env.Arch, env.now())
	if err != nil {
		t.Fatal(err)
	}
	extra := releaseArtifact(v, env.Arch)
	extra.OsVersions = []string{"22.04"}
	extra.Sha256 = strings.Repeat("a", 64)
	v.Manifest.Artifacts = append(v.Manifest.Artifacts, extra)
	raw, err := json.Marshal(v.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	key, err := release.GenerateKey("release-signing-test-extra")
	if err != nil {
		t.Fatal(err)
	}
	_, signed, err := release.Sign(raw, key)
	if err != nil {
		t.Fatal(err)
	}
	trust, err := key.TrustStore(env.now().Add(-time.Hour), env.now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	ts, err := trust.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, a.Trust, string(ts))
	mustWrite(t, a.Manifest, string(signed))
	if _, err := VerifyArchive(a.Manifest, a.Artifact, a.Trust, env.Arch, env.now()); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(t.Context(), env, mustReq(t, dir, a)); err != nil {
		t.Fatalf("wrong cached archive selected: %v", err)
	}
}

func TestPKG01_SeedSkipsLabNotices(t *testing.T) {
	const reason = "the installed tree differs from the verified archive"
	r := CommandResult{err: exitStatus(t, 1), ExitCode: 1, Stderr: "TEST ONLY. allow_loopback requires a separate lab journal, release tree and trust directory.\nTEST ONLY. another notice\n" + reason + "\nmore details"}
	if got := seedWords("seed", r, true); !strings.Contains(got, reason) || strings.Contains(got, "TEST ONLY.") || strings.Contains(got, "more details") {
		t.Fatalf("lost seed reason: %s", got)
	}
}
