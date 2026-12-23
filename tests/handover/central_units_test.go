package handover_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// iniBlocks returns the ini fences of a section in order, each with its
// trailing newline, as an operator would paste them into a file.
func iniBlocks(section []string) []string {
	var blocks, block []string
	inside := false
	for _, line := range section {
		trimmed := strings.TrimSpace(line)
		switch {
		case !inside && trimmed == "```ini":
			inside, block = true, nil
		case inside && trimmed == "```":
			inside = false
			blocks = append(blocks, strings.Join(block, "\n")+"\n")
		case inside:
			block = append(block, line)
		}
	}
	return blocks
}

// unitDirectives maps section.key to its values for one systemd unit,
// skipping comments and blank lines.
func unitDirectives(t *testing.T, name, text string) map[string][]string {
	t.Helper()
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
	return out
}

// TestHandover_ShippedCentralUnitsAreTheDeployGuideUnits reads the ini blocks
// in deploy.md §7.2 and the unit files shipped under deploy/central/systemd.
// Each shipped file must be, byte for byte, the block that names its install
// path, so copying the file and pasting the guide install the same unit. Both
// units run their binary as fvpn with only -config, read their own database
// secret, and the worker starts after control.
func TestHandover_ShippedCentralUnitsAreTheDeployGuideUnits(t *testing.T) {
	root := repoRoot(t)
	deploy := readOwnedDoc(t, root, "docs/handover/deploy.md")
	blocks := iniBlocks(markdownSection(t, deploy, "### 7.2 "))
	units := []struct {
		name, program, secret, after string
	}{
		{"fvpn-control.service", "fvpn-control", "/etc/fvpn/secrets/database-control.url", "postgresql.service"},
		{"fvpn-worker.service", "fvpn-worker", "/etc/fvpn/secrets/database-worker.url", "fvpn-control.service"},
	}
	if len(blocks) != len(units) {
		t.Fatalf("deploy.md §7.2 has %d ini blocks, want %d", len(blocks), len(units))
	}
	for i, u := range units {
		raw, err := os.ReadFile(filepath.Join(root, "deploy", "central", "systemd", u.name))
		if err != nil {
			t.Fatalf("shipped unit: %v", err)
		}
		shipped := string(raw)
		if !strings.HasPrefix(shipped, "# /etc/systemd/system/"+u.name+"\n") {
			t.Errorf("%s must name its install path on the first line", u.name)
		}
		if blocks[i] != shipped {
			t.Errorf("deploy.md §7.2 block %d differs from deploy/central/systemd/%s", i+1, u.name)
		}
		d := unitDirectives(t, u.name, shipped)
		for key, want := range map[string]string{
			"Service.Type":            "simple",
			"Service.User":            "fvpn",
			"Service.Group":           "fvpn",
			"Service.Restart":         "on-failure",
			"Service.NoNewPrivileges": "true",
			"Service.ProtectSystem":   "strict",
			"Service.ReadOnlyPaths":   "/etc/fvpn",
			"Install.WantedBy":        "multi-user.target",
		} {
			if got := d[key]; len(got) != 1 || got[0] != want {
				t.Errorf("%s %s = %q, want %q", u.name, key, got, want)
			}
		}
		if !slices.Contains(d["Service.Environment"], "FVPN_DATABASE_URL_FILE="+u.secret) {
			t.Errorf("%s Environment %q does not select %s", u.name, d["Service.Environment"], u.secret)
		}
		if after := d["Unit.After"]; len(after) != 1 || !slices.Contains(strings.Fields(after[0]), u.after) {
			t.Errorf("%s After %q does not name %s", u.name, after, u.after)
		}
		exec := d["Service.ExecStart"]
		if len(exec) != 1 || !slices.Equal(strings.Fields(exec[0]), []string{"/usr/local/bin/" + u.program, "-config", "/etc/fvpn/control.json"}) {
			t.Errorf("%s ExecStart %q", u.name, exec)
		}
	}
}
