package backup

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// These tests cover what verify.sh's --metrics-file and the shipped verify
// unit promise without Docker. The PITR drill checks the file a real PASS
// writes.

// TestBackupVerify_RefusesUnusableMetricsFileBeforeDocker checks that a
// metrics file verify.sh could not replace stops the run before any restore
// work, rather than after a PASS that then leaves no record.
func TestBackupVerify_RefusesUnusableMetricsFileBeforeDocker(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	called := filepath.Join(dir, "docker-called")
	// A docker on PATH that records any call and fails.
	stub := "#!/bin/sh\n: >'" + called + "'\nexit 1\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	taken := filepath.Join(dir, "taken.prom")
	if err := os.Mkdir(taken, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ file, want string }{
		{filepath.Join(dir, "verify.txt"), "verify.sh: --metrics-file must end in .prom"},
		{filepath.Join(dir, "missing", "verify.prom"), "verify.sh: --metrics-file directory is missing or not writable: " + filepath.Join(dir, "missing")},
		{taken, "verify.sh: --metrics-file names a directory: " + taken},
	} {
		cmd := exec.Command("bash", "../../deploy/backup/verify.sh",
			"--primary-container", "unused", "--repo-volume", "unused", "--metrics-file", tc.file)
		cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "FVPN_PRIMARY_CONTAINER=")
		out, err := cmd.CombinedOutput()
		if code := exitCode(t, err); code != 2 {
			t.Errorf("--metrics-file %s: exit %d, want 2:\n%s", tc.file, code, out)
		}
		if !strings.Contains(string(out), tc.want) || strings.Contains(string(out), "status=PASS") {
			t.Errorf("--metrics-file %s: output %q, want the refusal %q", tc.file, out, tc.want)
		}
	}
	if _, err := os.Stat(called); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("verify.sh ran docker before refusing the metrics file (%v)", err)
	}
	if entries, err := os.ReadDir(taken); err != nil || len(entries) != 0 {
		t.Fatalf("verify.sh wrote into the directory named as its metrics file: %v %v", entries, err)
	}
}

// TestBackupVerify_UnitWritesIntoTheMetricsStateDirectory checks the shipped
// verify unit: a PASS replaces a .prom file of its own in the directory that
// the metrics unit's StateDirectory creates, so one textfile collector reads
// both files, and the verify unit pulls the metrics unit in and starts after
// it without depending on it passing.
func TestBackupVerify_UnitWritesIntoTheMetricsStateDirectory(t *testing.T) {
	t.Parallel()
	const verify = "deploy/backup/systemd/fvpn-backup-verify.service"
	const metrics = "deploy/backup/systemd/fvpn-backup-metrics.service"
	directives := func(rel string) map[string][]string {
		got := map[string][]string{}
		_, ds := parseUnitDirectives(t, rel, readRepoFile(t, rel))
		for _, d := range ds {
			got[d.section+"."+d.key] = append(got[d.section+"."+d.key], d.value)
		}
		return got
	}
	v, m := directives(verify), directives(metrics)

	start := v["Service.ExecStart"]
	if len(start) != 1 {
		t.Fatalf("%s ExecStart = %v, want one command", verify, start)
	}
	fields := strings.Fields(start[0])
	if fields[0] != "/usr/local/lib/fvpn/backup/verify.sh" {
		t.Fatalf("%s ExecStart = %q, want verify.sh", verify, start[0])
	}
	var file string
	for i, f := range fields {
		if f == "--metrics-file" && i+1 < len(fields) {
			if file != "" {
				t.Fatalf("%s ExecStart = %q, want one --metrics-file", verify, start[0])
			}
			file = fields[i+1]
		}
	}
	stateDir := m["Service.StateDirectory"]
	if len(stateDir) != 1 {
		t.Fatalf("%s StateDirectory = %v, want one", metrics, stateDir)
	}
	if filepath.Dir(file) != "/var/lib/"+stateDir[0] || !strings.HasSuffix(file, ".prom") {
		t.Errorf("%s writes %q, want a .prom file directly inside %s's StateDirectory /var/lib/%s", verify, file, metrics, stateDir[0])
	}
	metricsStart := strings.Fields(strings.Join(m["Service.ExecStart"], " "))
	for i, f := range metricsStart {
		if f == "--metrics-file" && i+1 < len(metricsStart) && metricsStart[i+1] == file {
			t.Errorf("%s and %s both replace %s; each needs its own file", verify, metrics, file)
		}
	}

	// The directory exists once the metrics unit has started, so the verify
	// unit wants it and orders after it. A failed repository read must not
	// stop the restore verification, so nothing requires it.
	const metricsUnit = "fvpn-backup-metrics.service"
	has := func(key string) bool {
		for _, value := range v[key] {
			for _, unit := range strings.Fields(value) {
				if unit == metricsUnit {
					return true
				}
			}
		}
		return false
	}
	if !has("Unit.Wants") || !has("Unit.After") {
		t.Errorf("%s Wants=%v After=%v, want both to name %s", verify, v["Unit.Wants"], v["Unit.After"], metricsUnit)
	}
	for _, key := range []string{"Unit.Requires", "Unit.Requisite", "Unit.BindsTo", "Unit.PartOf"} {
		if has(key) {
			t.Errorf("%s %s names %s, want the verification to run when the metrics read fails", verify, key, metricsUnit)
		}
	}
	// verify.sh runs as root and writes into a directory postgres owns; the
	// script never follows a name there (the drill checks a symlink), and the
	// unit must not give that directory to root.
	if v["Service.StateDirectory"] != nil {
		t.Errorf("%s StateDirectory = %v, want none: the metrics unit owns the directory", verify, v["Service.StateDirectory"])
	}
}
