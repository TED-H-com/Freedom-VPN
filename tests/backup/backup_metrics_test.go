package backup

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil/promlint"
)

// These tests run deploy/backup/backup-metrics.py, and backup.sh's metrics
// action against a stub pgbackrest, with pgBackRest 2.60's info JSON shape.
// The PITR drill checks the same file against a real repository.

const backupMetricsScript = "deploy/backup/backup-metrics.py"

type metricsRun struct {
	file   string
	stderr string
	code   int
}

func infoJSON(t *testing.T, stanzas ...map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(stanzas)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func infoStanza(name string, code int, backups ...map[string]any) map[string]any {
	if backups == nil {
		backups = []map[string]any{}
	}
	return map[string]any{
		"name":   name,
		"cipher": "aes-256-cbc",
		"status": map[string]any{
			"code":    code,
			"message": "ok",
			"lock":    map[string]any{"backup": map[string]any{"held": false}},
		},
		"repo": []map[string]any{{"key": 1, "cipher": "aes-256-cbc", "status": map[string]any{"code": code, "message": "ok"}}},
		"archive": []map[string]any{{
			"id":       "17-1",
			"database": map[string]any{"id": 1, "repo-key": 1},
			"min":      "000000010000000000000001",
			"max":      "000000010000000000000009",
		}},
		"backup": backups,
	}
}

func infoBackup(kind string, stop any) map[string]any {
	return map[string]any{
		"label":     "20261213-010000F",
		"type":      kind,
		"error":     false,
		"database":  map[string]any{"id": 1, "repo-key": 1},
		"timestamp": map[string]any{"start": 100, "stop": stop},
	}
}

// infoErrorBackup is a set pgBackRest flags with error, as it does when it
// found page checksum errors while copying.
func infoErrorBackup(kind string, stop any) map[string]any {
	backup := infoBackup(kind, stop)
	backup["error"] = true
	return backup
}

func runBackupMetrics(t *testing.T, out, stdin string, args ...string) metricsRun {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatalf("backup-metrics.py needs python3: %v", err)
	}
	cmdArgs := append([]string{"-I", filepath.Join("..", "..", backupMetricsScript)}, args...)
	cmd := exec.Command(python, cmdArgs...)
	cmd.Stdin = strings.NewReader(stdin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	run := metricsRun{code: exitCode(t, cmd.Run()), stderr: stderr.String()}
	if raw, err := os.ReadFile(out); err == nil {
		run.file = string(raw)
	} else if !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return run
}

func exitCode(t *testing.T, err error) int {
	t.Helper()
	if err == nil {
		return 0
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	t.Fatalf("run: %v", err)
	return -1
}

// parseMetricsFile lints the Prometheus text file and returns its samples by
// name and labels, and its metric families in order.
func parseMetricsFile(t *testing.T, text string) (map[string]float64, []string) {
	t.Helper()
	problems, err := promlint.New(strings.NewReader(text)).Lint()
	if err != nil {
		t.Fatalf("metrics file does not parse: %v\n%s", err, text)
	}
	if len(problems) != 0 {
		t.Fatalf("metrics file lint problems: %v\n%s", problems, text)
	}
	samples := map[string]float64{}
	var families []string
	for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		if name, ok := strings.CutPrefix(line, "# TYPE "); ok {
			families = append(families, strings.Fields(name)[0])
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, " ")
		if !ok {
			t.Fatalf("sample line %q has no value", line)
		}
		v, err := strconv.ParseFloat(value, 64)
		if err != nil {
			t.Fatalf("sample line %q: %v", line, err)
		}
		if _, dup := samples[key]; dup {
			t.Fatalf("duplicate sample %q", key)
		}
		samples[key] = v
	}
	return samples, families
}

func wantSamples(t *testing.T, got map[string]float64, want map[string]float64) {
	t.Helper()
	var keys []string
	for k := range got {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for k, v := range want {
		if g, ok := got[k]; !ok || g != v {
			t.Errorf("sample %s = %v (present %v), want %v; samples %v", k, g, ok, v, keys)
		}
	}
	for _, k := range keys {
		if _, ok := want[k]; !ok && k != "fvpn_backup_metrics_timestamp_seconds" {
			t.Errorf("unexpected sample %s = %v", k, got[k])
		}
	}
}

func wantWrittenBetween(t *testing.T, samples map[string]float64, before, after time.Time) {
	t.Helper()
	written, ok := samples["fvpn_backup_metrics_timestamp_seconds"]
	if !ok {
		t.Fatal("fvpn_backup_metrics_timestamp_seconds missing")
	}
	if written < float64(before.Unix()) || written > float64(after.Unix()) {
		t.Errorf("fvpn_backup_metrics_timestamp_seconds = %v, want between %d and %d", written, before.Unix(), after.Unix())
	}
}

func TestBackupMetrics_WritesNewestStopOfEachType(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	out := filepath.Join(dir, "fvpn-backup.prom")
	stdin := infoJSON(t,
		// Another stanza's newer backups must not count.
		infoStanza("other", 0, infoBackup("full", 9000), infoBackup("diff", 9100)),
		infoStanza("fvpn", 0,
			infoErrorBackup("full", 1000),
			infoBackup("diff", 1100),
			infoBackup("full", 2000),
			infoBackup("incr", 1500),
			// Listed out of order: the newest stop wins, not the last entry.
			// A flagged set still counts and can still be the newest.
			infoErrorBackup("diff", 2100),
			infoBackup("diff", 1900),
			// Counted, but a stop that is not whole seconds is never a backup time.
			infoBackup("diff", "3000"),
			infoBackup("incr", 1500000000.5),
			// pgBackRest has no other types; an unknown one is ignored.
			infoBackup("snapshot", 4000),
		),
	)
	before := time.Now()
	run := runBackupMetrics(t, out, stdin, "--stanza", "fvpn", "--info-status", "0", "--out", out)
	after := time.Now()
	if run.code != 0 || run.stderr != "" {
		t.Fatalf("exit %d, stderr %q", run.code, run.stderr)
	}
	samples, families := parseMetricsFile(t, run.file)
	wantSamples(t, samples, map[string]float64{
		"fvpn_backup_repository_ok":                            1,
		"fvpn_backup_repository_status_code":                   0,
		`fvpn_backup_sets{type="full"}`:                        2,
		`fvpn_backup_sets{type="diff"}`:                        4,
		`fvpn_backup_sets{type="incr"}`:                        2,
		`fvpn_backup_error_sets{type="full"}`:                  1,
		`fvpn_backup_error_sets{type="diff"}`:                  1,
		`fvpn_backup_error_sets{type="incr"}`:                  0,
		`fvpn_backup_last_stop_timestamp_seconds{type="full"}`: 2000,
		`fvpn_backup_last_stop_timestamp_seconds{type="diff"}`: 2100,
		`fvpn_backup_last_stop_timestamp_seconds{type="incr"}`: 1500,
	})
	wantWrittenBetween(t, samples, before.Truncate(time.Second), after)
	if got, want := strings.Join(families, ","), "fvpn_backup_repository_ok,fvpn_backup_repository_status_code,fvpn_backup_sets,fvpn_backup_error_sets,fvpn_backup_last_stop_timestamp_seconds,fvpn_backup_metrics_timestamp_seconds"; got != want {
		t.Errorf("families %s, want %s", got, want)
	}

	info, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o644 {
		t.Errorf("metrics file mode %v, want 0644 so a collector running as another user can read it", mode)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("directory holds %d entries, want only the metrics file: %v", len(entries), entries)
	}
}

func TestBackupMetrics_RepositoryNotOK(t *testing.T) {
	t.Parallel()
	withBackups := infoJSON(t, infoStanza("fvpn", 0, infoBackup("full", 2000)))
	for _, tc := range []struct {
		name       string
		stdin      string
		infoStatus string
		reason     string
		samples    map[string]float64
	}{
		{
			// A failed info is never trusted, even when it printed backups.
			name:       "info failed",
			stdin:      withBackups,
			infoStatus: "1",
			reason:     "pgbackrest info exited with status 1",
			samples:    map[string]float64{"fvpn_backup_repository_ok": 0},
		},
		{
			name:       "output is not JSON",
			stdin:      "ERROR: [039]: repository is missing",
			infoStatus: "0",
			reason:     "pgbackrest info output is not JSON",
			samples:    map[string]float64{"fvpn_backup_repository_ok": 0},
		},
		{
			name:       "output is not an array",
			stdin:      `{"name":"fvpn"}`,
			infoStatus: "0",
			reason:     "not a JSON array",
			samples:    map[string]float64{"fvpn_backup_repository_ok": 0},
		},
		{
			name:       "stanza missing",
			stdin:      infoJSON(t, infoStanza("other", 0, infoBackup("full", 2000))),
			infoStatus: "0",
			reason:     "did not return stanza fvpn",
			samples:    map[string]float64{"fvpn_backup_repository_ok": 0},
		},
		{
			// pgBackRest status code 2: no valid backups.
			name:       "no valid backups",
			stdin:      infoJSON(t, infoStanza("fvpn", 2)),
			infoStatus: "0",
			reason:     "stanza fvpn has status code 2",
			samples: map[string]float64{
				"fvpn_backup_repository_ok":           0,
				"fvpn_backup_repository_status_code":  2,
				`fvpn_backup_sets{type="full"}`:       0,
				`fvpn_backup_sets{type="diff"}`:       0,
				`fvpn_backup_sets{type="incr"}`:       0,
				`fvpn_backup_error_sets{type="full"}`: 0,
				`fvpn_backup_error_sets{type="diff"}`: 0,
				`fvpn_backup_error_sets{type="incr"}`: 0,
			},
		},
		{
			// A bad status keeps the backups it still lists visible.
			name:       "other status code",
			stdin:      infoJSON(t, infoStanza("fvpn", 99, infoBackup("full", 2000))),
			infoStatus: "0",
			reason:     "stanza fvpn has status code 99",
			samples: map[string]float64{
				"fvpn_backup_repository_ok":                            0,
				"fvpn_backup_repository_status_code":                   99,
				`fvpn_backup_sets{type="full"}`:                        1,
				`fvpn_backup_sets{type="diff"}`:                        0,
				`fvpn_backup_sets{type="incr"}`:                        0,
				`fvpn_backup_error_sets{type="full"}`:                  0,
				`fvpn_backup_error_sets{type="diff"}`:                  0,
				`fvpn_backup_error_sets{type="incr"}`:                  0,
				`fvpn_backup_last_stop_timestamp_seconds{type="full"}`: 2000,
			},
		},
		{
			name:       "status without a code",
			stdin:      `[{"name":"fvpn","status":{"message":"ok"},"backup":[]}]`,
			infoStatus: "0",
			reason:     "stanza fvpn has no status code",
			samples: map[string]float64{
				"fvpn_backup_repository_ok":           0,
				`fvpn_backup_sets{type="full"}`:       0,
				`fvpn_backup_sets{type="diff"}`:       0,
				`fvpn_backup_sets{type="incr"}`:       0,
				`fvpn_backup_error_sets{type="full"}`: 0,
				`fvpn_backup_error_sets{type="diff"}`: 0,
				`fvpn_backup_error_sets{type="incr"}`: 0,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out := filepath.Join(t.TempDir(), "fvpn-backup.prom")
			// The previous good file must not survive a bad read.
			if err := os.WriteFile(out, []byte("fvpn_backup_repository_ok 1\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			before := time.Now()
			run := runBackupMetrics(t, out, tc.stdin, "--stanza", "fvpn", "--info-status", tc.infoStatus, "--out", out)
			after := time.Now()
			if run.code != 1 {
				t.Fatalf("exit %d, want 1; stderr %q", run.code, run.stderr)
			}
			if !strings.Contains(run.stderr, "repository not ok: ") || !strings.Contains(run.stderr, tc.reason) {
				t.Errorf("stderr %q, want the reason %q", run.stderr, tc.reason)
			}
			samples, _ := parseMetricsFile(t, run.file)
			wantSamples(t, samples, tc.samples)
			wantWrittenBetween(t, samples, before.Truncate(time.Second), after)
		})
	}
}

func TestBackupMetrics_RefusesBadArgumentsAndUnwritableFiles(t *testing.T) {
	t.Parallel()
	stdin := infoJSON(t, infoStanza("fvpn", 0, infoBackup("full", 2000)))
	dir := t.TempDir()
	for _, tc := range []struct {
		name   string
		out    string
		args   []string
		stderr string
	}{
		{
			name:   "directory missing",
			out:    filepath.Join(dir, "missing", "fvpn-backup.prom"),
			stderr: "cannot write",
		},
		{
			// A textfile collector reads only *.prom files.
			name:   "not a prom file",
			out:    filepath.Join(dir, "fvpn-backup.txt"),
			stderr: "--out must end in .prom",
		},
		{
			name:   "invalid stanza",
			out:    filepath.Join(dir, "stanza.prom"),
			args:   []string{"--stanza", "fvpn backup", "--info-status", "0"},
			stderr: "invalid stanza name",
		},
		{
			name:   "info status missing",
			out:    filepath.Join(dir, "status.prom"),
			args:   []string{"--stanza", "fvpn"},
			stderr: "--info-status",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := tc.args
			if args == nil {
				args = []string{"--stanza", "fvpn", "--info-status", "0"}
			}
			run := runBackupMetrics(t, tc.out, stdin, append(args, "--out", tc.out)...)
			if run.code != 2 {
				t.Fatalf("exit %d, want 2; stderr %q", run.code, run.stderr)
			}
			if !strings.Contains(run.stderr, tc.stderr) {
				t.Errorf("stderr %q, want %q", run.stderr, tc.stderr)
			}
			if run.file != "" {
				t.Errorf("wrote %s:\n%s", tc.out, run.file)
			}
		})
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Errorf("directory entries %v (%v), want none, not even a temporary file", entries, err)
	}
}

// stubPgBackRest puts a pgbackrest on PATH that records its arguments, prints
// the given output and exits with the given status.
func stubPgBackRest(t *testing.T, output string, status int) (env []string, argsFile string) {
	t.Helper()
	dir := t.TempDir()
	argsFile = filepath.Join(dir, "args")
	outputFile := filepath.Join(dir, "output")
	if err := os.WriteFile(outputFile, []byte(output), 0o600); err != nil {
		t.Fatal(err)
	}
	stub := "#!/bin/sh\nprintf '%s\\n' \"$*\" >>'" + argsFile + "'\ncat '" + outputFile + "'\nexit " + strconv.Itoa(status) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "pgbackrest"), []byte(stub), 0o700); err != nil {
		t.Fatal(err)
	}
	// The caller's FVPN_ settings, such as a container or a metrics file,
	// would change what backup.sh does.
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "FVPN_") && !strings.HasPrefix(kv, "PATH=") {
			env = append(env, kv)
		}
	}
	env = append(env, "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return env, argsFile
}

func runBackupScript(t *testing.T, env []string, args ...string) (stderr string, code int) {
	t.Helper()
	cmd := exec.Command("bash", append([]string{filepath.Join("..", "..", "deploy", "backup", "backup.sh")}, args...)...)
	cmd.Env = env
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	code = exitCode(t, cmd.Run())
	return buf.String(), code
}

func TestBackupScript_MetricsActionWritesTheFile(t *testing.T) {
	t.Parallel()
	stdin := infoJSON(t, infoStanza("fvpn", 0, infoBackup("full", 2000), infoBackup("diff", 2100)))

	t.Run("repository ok", func(t *testing.T) {
		t.Parallel()
		env, argsFile := stubPgBackRest(t, stdin, 0)
		out := filepath.Join(t.TempDir(), "fvpn-backup.prom")
		stderr, code := runBackupScript(t, env, "--stanza", "fvpn", "--metrics-file", out, "metrics")
		if code != 0 {
			t.Fatalf("backup.sh metrics exit %d:\n%s", code, stderr)
		}
		args, err := os.ReadFile(argsFile)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := string(args), "--stanza=fvpn --output=json info\n"; got != want {
			t.Errorf("pgbackrest called with %q, want %q", got, want)
		}
		raw, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		samples, _ := parseMetricsFile(t, string(raw))
		wantSamples(t, samples, map[string]float64{
			"fvpn_backup_repository_ok":                            1,
			"fvpn_backup_repository_status_code":                   0,
			`fvpn_backup_sets{type="full"}`:                        1,
			`fvpn_backup_sets{type="diff"}`:                        1,
			`fvpn_backup_sets{type="incr"}`:                        0,
			`fvpn_backup_error_sets{type="full"}`:                  0,
			`fvpn_backup_error_sets{type="diff"}`:                  0,
			`fvpn_backup_error_sets{type="incr"}`:                  0,
			`fvpn_backup_last_stop_timestamp_seconds{type="full"}`: 2000,
			`fvpn_backup_last_stop_timestamp_seconds{type="diff"}`: 2100,
		})
	})

	t.Run("info fails", func(t *testing.T) {
		t.Parallel()
		env, _ := stubPgBackRest(t, stdin, 56)
		out := filepath.Join(t.TempDir(), "fvpn-backup.prom")
		// The file name can also come from the environment.
		env = append(env, "FVPN_BACKUP_METRICS_FILE="+out)
		stderr, code := runBackupScript(t, env, "--stanza", "fvpn", "metrics")
		if code != 1 {
			t.Fatalf("backup.sh metrics exit %d, want 1:\n%s", code, stderr)
		}
		if !strings.Contains(stderr, "pgbackrest info exited with status 56") {
			t.Errorf("stderr %q, want the info status", stderr)
		}
		raw, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		samples, _ := parseMetricsFile(t, string(raw))
		wantSamples(t, samples, map[string]float64{"fvpn_backup_repository_ok": 0})
	})

	t.Run("no metrics file", func(t *testing.T) {
		t.Parallel()
		env, argsFile := stubPgBackRest(t, stdin, 0)
		stderr, code := runBackupScript(t, env, "--stanza", "fvpn", "metrics")
		if code != 2 || !strings.Contains(stderr, "metrics requires --metrics-file") {
			t.Fatalf("backup.sh metrics exit %d, want 2 with a usage error:\n%s", code, stderr)
		}
		if _, err := os.Stat(argsFile); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("pgbackrest ran without a metrics file (%v)", err)
		}
	})
}

// TestBackupMetrics_UnitWritesUnderItsStateDirectory checks the shipped
// service and timer: the service runs backup.sh metrics as postgres with the
// backup units' repository environment, writes a .prom file inside the state
// directory systemd creates for it, and the timer refreshes it every 15 minutes.
func TestBackupMetrics_UnitWritesUnderItsStateDirectory(t *testing.T) {
	t.Parallel()
	const service = "deploy/backup/systemd/fvpn-backup-metrics.service"
	const timer = "deploy/backup/systemd/fvpn-backup-metrics.timer"

	got := map[string][]string{}
	_, directives := parseUnitDirectives(t, service, readRepoFile(t, service))
	for _, d := range directives {
		got[d.section+"."+d.key] = append(got[d.section+"."+d.key], d.value)
	}
	_, full := parseUnitDirectives(t, "deploy/backup/systemd/fvpn-backup-full.service", readRepoFile(t, "deploy/backup/systemd/fvpn-backup-full.service"))
	for _, d := range full {
		// The metrics unit reads the same repository as the backups, so it
		// needs the same user, environment, passphrase check and sandbox.
		switch d.key {
		case "User", "Group", "EnvironmentFile", "ExecStartPre", "NoNewPrivileges", "ProtectSystem", "ProtectHome", "PrivateTmp":
			if v := got[d.section+"."+d.key]; len(v) != 1 || v[0] != d.value {
				t.Errorf("%s %s = %v, want %q as the full backup service has", service, d.key, v, d.value)
			}
		}
	}

	start := got["Service.ExecStart"]
	if len(start) != 1 {
		t.Fatalf("%s ExecStart = %v, want one command", service, start)
	}
	fields := strings.Fields(start[0])
	if len(fields) != 6 || fields[0] != "/usr/local/lib/fvpn/backup/backup.sh" || fields[1] != "--stanza" || fields[2] != "fvpn" || fields[3] != "--metrics-file" || fields[5] != "metrics" {
		t.Fatalf("%s ExecStart = %q, want backup.sh --stanza fvpn --metrics-file <file> metrics", service, start[0])
	}
	stateDir := got["Service.StateDirectory"]
	if len(stateDir) != 1 || filepath.Dir(fields[4]) != "/var/lib/"+stateDir[0] || !strings.HasSuffix(fields[4], ".prom") {
		t.Errorf("%s writes %q, want a .prom file directly inside its StateDirectory %v under /var/lib", service, fields[4], stateDir)
	}
	// systemd gives postgres only the innermost directory. A parent such as
	// /var/lib/fvpn (fvpn, 0700, the signing vault) would keep postgres and
	// the collector out, so the state directory is a single name.
	if len(stateDir) == 1 && strings.Contains(stateDir[0], "/") {
		t.Errorf("%s StateDirectory = %q, want a directory directly under /var/lib", service, stateDir[0])
	}
	// pgbackrest info only reads the repository; it may write its log.
	if v := got["Service.ReadWritePaths"]; len(v) != 1 || v[0] != "/var/log/pgbackrest" {
		t.Errorf("%s ReadWritePaths = %v, want only the pgBackRest log", service, v)
	}
	if v := got["Service.TimeoutStartSec"]; len(v) != 1 || v[0] == "infinity" || v[0] == "0" {
		t.Errorf("%s TimeoutStartSec = %v, want a limit so a hung read ends", service, v)
	}
	// A collector running as another user reads the directory and the file.
	if v := got["Service.StateDirectoryMode"]; len(v) != 1 || v[0] != "0755" {
		t.Errorf("%s StateDirectoryMode = %v, want 0755", service, v)
	}
	if v := got["Service.Type"]; len(v) != 1 || v[0] != "oneshot" {
		t.Errorf("%s Type = %v, want oneshot", service, v)
	}

	got = map[string][]string{}
	_, directives = parseUnitDirectives(t, timer, readRepoFile(t, timer))
	for _, d := range directives {
		got[d.section+"."+d.key] = append(got[d.section+"."+d.key], d.value)
	}
	if v := got["Timer.OnCalendar"]; len(v) != 1 || v[0] != "*-*-* *:00/15:00 UTC" {
		t.Errorf("%s OnCalendar = %v, want every 15 minutes", timer, v)
	}
	if v := got["Install.WantedBy"]; len(v) != 1 || v[0] != "timers.target" {
		t.Errorf("%s WantedBy = %v, want timers.target", timer, v)
	}
}
