package handover_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const backupLibDir = "/usr/local/lib/fvpn/backup/"

// TestBackupGuidesInstallEveryBackupScriptAndTimer checks that the backup guide
// and the walkthrough install every helper that the backup units and scripts
// run, enable every shipped backup timer, and that the backup guide's schedule
// lists each timer.
func TestBackupGuidesInstallEveryBackupScriptAndTimer(t *testing.T) {
	root := repoRoot(t)
	read := func(rel string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	// The helpers are the top-level scripts and SQL files in deploy/backup.
	entries, err := os.ReadDir(filepath.Join(root, "deploy/backup"))
	if err != nil {
		t.Fatal(err)
	}
	var helpers []string
	for _, e := range entries {
		switch filepath.Ext(e.Name()) {
		case ".sh", ".py", ".sql":
			if e.Type().IsRegular() {
				helpers = append(helpers, e.Name())
			}
		}
	}
	if !slices.Contains(helpers, "backup.sh") || !slices.Contains(helpers, "backup-metrics.py") {
		t.Fatalf("deploy/backup helpers %v must include backup.sh and backup-metrics.py", helpers)
	}

	units, err := filepath.Glob(filepath.Join(root, "deploy/backup/systemd/fvpn-backup-*.timer"))
	if err != nil {
		t.Fatal(err)
	}
	var timers []string
	for _, u := range units {
		name := filepath.Base(u)
		timers = append(timers, name)
		service := strings.TrimSuffix(name, ".timer") + ".service"
		if _, err := os.Stat(filepath.Join(root, "deploy/backup/systemd", service)); err != nil {
			t.Fatalf("%s has no %s: %v", name, service, err)
		}
	}
	if len(timers) < 4 || !slices.Contains(timers, "fvpn-backup-metrics.timer") {
		t.Fatalf("backup timers %v must include fvpn-backup-metrics.timer", timers)
	}

	// Everything the units and scripts run from the install directory is a helper.
	libRef := regexp.MustCompile(regexp.QuoteMeta(backupLibDir) + `([A-Za-z0-9._-]+)`)
	services, err := filepath.Glob(filepath.Join(root, "deploy/backup/systemd/fvpn-backup-*.service"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range services {
		rel, _ := filepath.Rel(root, s)
		refs := libRef.FindAllStringSubmatch(read(rel), -1)
		if len(refs) == 0 {
			t.Fatalf("%s runs nothing from %s", rel, backupLibDir)
		}
		for _, m := range refs {
			if !slices.Contains(helpers, m[1]) {
				t.Fatalf("%s runs %s%s, which deploy/backup does not ship", rel, backupLibDir, m[1])
			}
		}
	}
	scriptRef := regexp.MustCompile(`\$\{SCRIPT_DIR\}/([A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]+)+)`)
	for _, h := range helpers {
		if filepath.Ext(h) != ".sh" {
			continue
		}
		for _, m := range scriptRef.FindAllStringSubmatch(read("deploy/backup/"+h), -1) {
			if !slices.Contains(helpers, m[1]) {
				t.Fatalf("deploy/backup/%s reads %s beside itself, which deploy/backup does not ship", h, m[1])
			}
		}
	}

	for _, doc := range []string{"docs/ops/backups.md", "docs/handover/first-deployment.md"} {
		text := read(doc)
		var installed, enabled []string
		installLines, enableLines := 0, 0
		for _, raw := range strings.Split(text, "\n") {
			line := strings.TrimSpace(raw)
			switch {
			case strings.HasPrefix(line, "install ") && strings.HasSuffix(line, " "+backupLibDir):
				installLines++
				fields := strings.Fields(line)
				if len(fields) < 4 || fields[1] != "-m" {
					t.Fatalf("%s: install line %q must give a mode", doc, line)
				}
				for _, f := range fields[3 : len(fields)-1] {
					name, ok := strings.CutPrefix(f, "deploy/backup/")
					if !ok || strings.Contains(name, "/") {
						t.Fatalf("%s: install line %q copies %s, not a deploy/backup helper", doc, line, f)
					}
					if filepath.Ext(name) == ".sh" && fields[2] != "0755" {
						t.Fatalf("%s: install line %q must make %s executable", doc, line, name)
					}
					installed = append(installed, name)
				}
			case strings.HasPrefix(line, "systemctl enable --now fvpn-backup-"):
				enableLines++
				enabled = append(enabled, strings.Fields(line)[3:]...)
			}
		}
		if installLines == 0 || enableLines != 1 {
			t.Fatalf("%s: want install lines into %s and one enable line for the backup timers, got %d and %d", doc, backupLibDir, installLines, enableLines)
		}
		slices.Sort(installed)
		if !slices.Equal(installed, helpers) {
			t.Fatalf("%s installs %v into %s, want every deploy/backup helper %v", doc, installed, backupLibDir, helpers)
		}
		slices.Sort(enabled)
		if !slices.Equal(enabled, timers) {
			t.Fatalf("%s enables %v, want every backup timer %v", doc, enabled, timers)
		}
		const cp = "cp deploy/backup/systemd/fvpn-backup-*.service deploy/backup/systemd/fvpn-backup-*.timer /etc/systemd/system/\n"
		if strings.Count(text, cp) != 1 {
			t.Fatalf("%s must copy every backup unit with %q once", doc, strings.TrimSpace(cp))
		}
	}

	guide := read("docs/ops/backups.md")
	for _, timer := range timers {
		if row := "| `" + timer + "` / `.service` |"; strings.Count(guide, row) != 1 {
			t.Fatalf("docs/ops/backups.md §3.1 must list %s once in its schedule table", timer)
		}
	}
}
