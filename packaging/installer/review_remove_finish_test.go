package installer

import (
	"os"
	"path/filepath"
	"testing"
)

func TestENR03_ReinstallAfterFirstBootRemoval(t *testing.T) {
	env, req := alreadyInstalled(t)
	l := env.Layout
	if _, err := ImagePrepare(t.Context(), env, true); err != nil {
		t.Fatal(err)
	}
	writeToken(t, l.firstbootToken())
	s := &failingServices{MemServices: env.Services.(*MemServices), enable: UnitAgent}
	env.Services = s
	if _, err := FirstBoot(t.Context(), env); err == nil || fileExists(l.firstbootToken()) {
		t.Fatalf("expected activation failure: %v", err)
	}
	s.enable = ""
	inc := readInc(t, l)
	if _, err := Remove(t.Context(), env, false); err != nil {
		t.Fatal(err)
	}
	if fileExists(filepath.Join(l.SystemdDir, UnitAgent)) {
		t.Fatal("unit survived remove")
	}
	r, err := Install(t.Context(), env, req)
	if err != nil || r.IncarnationID != inc || !unitActive(t, s, UnitAgent) || fileExists(filepath.Join(l.VarDir, "firstboot.pending")) {
		t.Fatalf("cannot restore services: %v", err)
	}
}

func TestPKG01_FinishInterruptedPurge(t *testing.T) {
	env, _ := alreadyInstalled(t)
	l := env.Layout
	if _, err := Remove(t.Context(), env, false); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{l.IdentityDir, l.RetiredDir, l.StateDir, l.UpdateJournal, l.StagingDir, l.OptDir, l.EtcDir, l.ownedFile()} {
		if err := os.RemoveAll(p); err != nil {
			t.Fatal(err)
		}
	}
	if !fileExists(l.journalFile()) {
		t.Fatal("missing committed journal")
	}
	if _, err := Remove(t.Context(), env, true); err != nil || fileExists(l.InstallDir) {
		t.Fatalf("purge retry: %v", err)
	}
}
