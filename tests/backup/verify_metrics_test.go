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
// writes and that its values match the run's JSON.

// TestBackupVerify_RefusesNonPromMetricsFileBeforeDocker checks that a name a
// textfile collector would never read stops the run before any restore work.
func TestBackupVerify_RefusesNonPromMetricsFileBeforeDocker(t *testing.T) {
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
	cmd := exec.Command("bash", "../../deploy/backup/verify.sh",
		"--primary-container", "unused", "--repo-volume", "unused", "--metrics-file", filepath.Join(dir, "verify.txt"))
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "FVPN_PRIMARY_CONTAINER=")
	out, err := cmd.CombinedOutput()
	if code := exitCode(t, err); code != 2 {
		t.Errorf("exit %d, want 2:\n%s", code, out)
	}
	if !strings.Contains(string(out), "verify.sh: --metrics-file must end in .prom") || strings.Contains(string(out), "status=PASS") {
		t.Errorf("output %q, want the .prom refusal", out)
	}
	if _, err := os.Stat(called); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("verify.sh ran docker before refusing the metrics file (%v)", err)
	}
}

// verifyMetricsWriter returns verify.sh's write_verify_metrics function as
// shell text, so a test can run the writer by itself.
func verifyMetricsWriter(t *testing.T) string {
	t.Helper()
	script := readRepoFile(t, "deploy/backup/verify.sh")
	start := strings.Index(script, "\nwrite_verify_metrics() {\n")
	if start < 0 {
		t.Fatal("deploy/backup/verify.sh defines no write_verify_metrics function")
	}
	end := strings.Index(script[start:], "\n}\n")
	if end < 0 {
		t.Fatal("write_verify_metrics has no closing brace")
	}
	return script[start : start+end+3]
}

// TestBackupVerify_MetricsWriterNeverFollowsNames runs the writer as
// verify.sh does: it replaces the file whole and 0644, replaces a symlink at
// the name instead of writing through it or moving into the directory it
// points to, fails on a directory or a missing directory, and leaves no
// temporary file behind. verify.sh runs as root in a directory postgres owns,
// so following a name there would let postgres aim a root write elsewhere.
func TestBackupVerify_MetricsWriterNeverFollowsNames(t *testing.T) {
	t.Parallel()
	prog := "set -euo pipefail\nMETRICS_TMP=\"\"\n" +
		// verify.sh's cleanup removes an unfinished temporary file on exit.
		"trap '[[ -z \"$METRICS_TMP\" ]] || rm -f \"$METRICS_TMP\"' EXIT\n" +
		verifyMetricsWriter(t) +
		"METRICS_FILE=\"$1\"\nMETRICS_TEXT=\"$2\"\nwrite_verify_metrics\n"
	const text = "# HELP fvpn_backup_verify_migrations_applied Applied migrations.\n# TYPE fvpn_backup_verify_migrations_applied gauge\nfvpn_backup_verify_migrations_applied 42"

	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, dir, file string) (check func(t *testing.T))
		ok    bool
	}{
		{"new file", func(*testing.T, string, string) func(*testing.T) { return nil }, true},
		{"existing file", func(t *testing.T, _, file string) func(*testing.T) {
			if err := os.WriteFile(file, []byte("old 1\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			return nil
		}, true},
		{"symlink to a file", func(t *testing.T, _, file string) func(*testing.T) {
			target := filepath.Join(t.TempDir(), "target")
			if err := os.WriteFile(target, []byte("keep\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, file); err != nil {
				t.Fatal(err)
			}
			return func(t *testing.T) {
				if b, err := os.ReadFile(target); err != nil || string(b) != "keep\n" {
					t.Errorf("the writer wrote through the symlink: %q %v", b, err)
				}
			}
		}, true},
		{"symlink to a directory", func(t *testing.T, _, file string) func(*testing.T) {
			target := t.TempDir()
			if err := os.Symlink(target, file); err != nil {
				t.Fatal(err)
			}
			return func(t *testing.T) {
				if entries, err := os.ReadDir(target); err != nil || len(entries) != 0 {
					t.Errorf("the writer moved into the symlinked directory: %v %v", entries, err)
				}
			}
		}, true},
		{"directory at the name", func(t *testing.T, _, file string) func(*testing.T) {
			if err := os.Mkdir(file, 0o755); err != nil {
				t.Fatal(err)
			}
			return func(t *testing.T) {
				if entries, err := os.ReadDir(file); err != nil || len(entries) != 0 {
					t.Errorf("the writer moved into the directory at the name: %v %v", entries, err)
				}
			}
		}, false},
		{"missing directory", func(t *testing.T, dir, _ string) func(*testing.T) {
			if err := os.Remove(dir); err != nil {
				t.Fatal(err)
			}
			return nil
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(t.TempDir(), "metrics")
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, "fvpn-backup-verify.prom")
			check := tc.setup(t, dir, file)
			out, err := exec.Command("bash", "-c", prog, "bash", file, text).CombinedOutput()
			if code := exitCode(t, err); (code == 0) != tc.ok {
				t.Fatalf("exit %d, want success %v:\n%s", code, tc.ok, out)
			}
			if check != nil {
				check(t)
			}
			if tc.ok {
				info, err := os.Lstat(file)
				if err != nil {
					t.Fatal(err)
				}
				if !info.Mode().IsRegular() || info.Mode().Perm() != 0o644 {
					t.Errorf("metrics file mode = %v, want a regular 0644 file", info.Mode())
				}
				b, err := os.ReadFile(file)
				if err != nil || string(b) != text+"\n" {
					t.Errorf("metrics file = %q %v, want the text and a final newline", b, err)
				}
				parseMetricsFile(t, string(b))
			}
			if entries, err := os.ReadDir(dir); err == nil {
				for _, e := range entries {
					if e.Name() != filepath.Base(file) {
						t.Errorf("the writer left %s beside the metrics file", e.Name())
					}
				}
			}
		})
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
	// The metrics unit owns the directory; a second StateDirectory for it
	// here would hand it to root on every verify run.
	if v["Service.StateDirectory"] != nil {
		t.Errorf("%s StateDirectory = %v, want none: the metrics unit owns the directory", verify, v["Service.StateDirectory"])
	}
}
