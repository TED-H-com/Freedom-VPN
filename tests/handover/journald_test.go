package handover_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const (
	journalDropIn       = "deploy/journald/50-fvpn-service-logs.conf"
	journalDropInTarget = "/etc/systemd/journald.conf.d/50-fvpn-service-logs.conf"
)

// TestServiceLogJournalDropInMatchesTheStoredRetention checks that the shipped
// journald drop-in keeps logs for retention_config.service_log_days and that
// the walkthrough writes exactly the shipped file.
func TestServiceLogJournalDropInMatchesTheStoredRetention(t *testing.T) {
	root := repoRoot(t)
	read := func(rel string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	conf := read(journalDropIn)
	if !strings.HasPrefix(conf, "# "+journalDropInTarget+"\n") {
		t.Fatalf("%s must name %s on its first line", journalDropIn, journalDropInTarget)
	}

	got := map[string]string{}
	section := ""
	for n, raw := range strings.Split(conf, "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
		case strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]"):
			section = line[1 : len(line)-1]
		default:
			k, v, ok := strings.Cut(line, "=")
			if !ok || section != "Journal" {
				t.Fatalf("%s:%d: want a [Journal] directive, got %q", journalDropIn, n+1, raw)
			}
			if _, dup := got[k]; dup {
				t.Fatalf("%s repeats %s", journalDropIn, k)
			}
			got[k] = v
		}
	}

	m := regexp.MustCompile(`service_log_days INTEGER NOT NULL DEFAULT (\d+)`).FindStringSubmatch(read("db/migrations/00003_ledger_and_work.sql"))
	if m == nil {
		t.Fatal("retention_config.service_log_days default not found in 00003_ledger_and_work.sql")
	}
	want := map[string]string{"MaxRetentionSec": m[1] + "day", "MaxFileSec": "1day"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("%s directives %v, want %v", journalDropIn, got, want)
	}

	walk := read("docs/handover/first-deployment.md")
	open := "cat > " + journalDropInTarget + " <<'EOF'\n"
	if strings.Count(walk, open) != 1 {
		t.Fatalf("first-deployment.md must write %s once with a quoted heredoc", journalDropInTarget)
	}
	body, _, ok := strings.Cut(walk[strings.Index(walk, open)+len(open):], "\nEOF\n")
	if !ok || body+"\n" != conf {
		t.Fatalf("first-deployment.md heredoc differs from %s:\n%s", journalDropIn, body)
	}
}
