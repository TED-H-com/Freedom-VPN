package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const unitDir = "../../../../deploy/central/systemd"

// directives returns section.key to values for a unit file, skipping comments.
func directives(t *testing.T, name string) (string, map[string][]string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(unitDir, name))
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	out := map[string][]string{}
	section := ""
	for n, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
		case strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]"):
			section = line[1 : len(line)-1]
		default:
			k, v, ok := strings.Cut(line, "=")
			if !ok || section == "" {
				t.Fatalf("%s:%d: not a directive inside a section: %q", name, n+1, raw)
			}
			out[section+"."+k] = append(out[section+"."+k], v)
		}
	}
	return text, out
}

func one(t *testing.T, name string, d map[string][]string, key, want string) {
	t.Helper()
	if got := d[key]; len(got) != 1 || got[0] != want {
		t.Fatalf("%s %s = %q, want %q", name, key, got, want)
	}
}

func TestShippedServiceRunsThePurgeAsTheRetentionRole(t *testing.T) {
	const name = "fvpn-retention-purge.service"
	text, d := directives(t, name)
	if !strings.HasPrefix(text, "# /etc/systemd/system/"+name+"\n") {
		t.Fatalf("%s must name its install path on the first line", name)
	}
	one(t, name, d, "Service.Type", "oneshot")
	one(t, name, d, "Service.User", "fvpn")
	one(t, name, d, "Service.Group", "fvpn")
	one(t, name, d, "Service.Environment", "FVPN_DATABASE_URL_FILE=/etc/fvpn/secrets/database-retention.url")
	one(t, name, d, "Service.NoNewPrivileges", "true")
	one(t, name, d, "Service.ProtectSystem", "strict")
	one(t, name, d, "Service.ReadOnlyPaths", "/etc/fvpn")
	if _, ok := d["Install.WantedBy"]; ok {
		t.Fatalf("%s is started by its timer and must not be enabled on its own", name)
	}
	exec := d["Service.ExecStart"]
	if len(exec) != 1 {
		t.Fatalf("ExecStart %q", exec)
	}
	argv := strings.Fields(exec[0])
	if argv[0] != "/usr/local/bin/fvpn-retention-purge" || !slices.Equal(argv[1:], []string{"-config", "/etc/fvpn/control.json"}) {
		t.Fatalf("ExecStart %q", exec[0])
	}
}

func TestShippedTimerStartsThePurgeDaily(t *testing.T) {
	const name = "fvpn-retention-purge.timer"
	text, d := directives(t, name)
	if !strings.HasPrefix(text, "# /etc/systemd/system/"+name+"\n") {
		t.Fatalf("%s must name its install path on the first line", name)
	}
	one(t, name, d, "Timer.OnCalendar", "*-*-* 04:30:00 UTC")
	one(t, name, d, "Timer.Persistent", "true")
	one(t, name, d, "Install.WantedBy", "timers.target")
	if _, ok := d["Timer.Unit"]; ok {
		t.Fatalf("%s must start the service of the same name", name)
	}
}
