package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// archiverDropIn is the shipped drop-in and archiverDropInTarget the path its
// first line names on the database host.
const (
	archiverDropIn       = "deploy/backup/systemd/postgresql-archiver-env.conf"
	archiverDropInTarget = "/etc/systemd/system/postgresql@17-main.service.d/50-fvpn-pgbackrest-env.conf"
)

type unitDirective struct {
	section, key, value string
}

// parseUnitDirectives returns the section headers and key=value lines of a
// systemd unit or drop-in, skipping comments and blank lines.
func parseUnitDirectives(t *testing.T, rel, text string) ([]string, []unitDirective) {
	t.Helper()
	var sections []string
	var directives []unitDirective
	section := ""
	for n, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSuffix(strings.TrimPrefix(line, "["), "]")
			sections = append(sections, section)
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || section == "" {
			t.Fatalf("%s:%d: not a directive inside a section: %q", rel, n+1, raw)
		}
		directives = append(directives, unitDirective{section: section, key: strings.TrimSpace(key), value: strings.TrimSpace(value)})
	}
	return sections, directives
}

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestSECOPS05_ArchiverEnvironmentDropIn checks that the PostgreSQL server gets
// the same repository environment as the backup units, so archive_command can
// push WAL.
func TestSECOPS05_ArchiverEnvironmentDropIn(t *testing.T) {
	t.Parallel()

	text := readRepoFile(t, archiverDropIn)
	if first, _, _ := strings.Cut(text, "\n"); first != "# "+archiverDropInTarget {
		t.Fatalf("%s first line = %q, want the install path %q", archiverDropIn, first, archiverDropInTarget)
	}
	sections, directives := parseUnitDirectives(t, archiverDropIn, text)
	if len(sections) != 1 || sections[0] != "Service" || len(directives) != 1 || directives[0].key != "EnvironmentFile" {
		t.Fatalf("%s must hold only [Service] EnvironmentFile=, got sections %v and directives %v", archiverDropIn, sections, directives)
	}
	envFile := directives[0].value
	if !strings.HasPrefix(envFile, "/etc/fvpn/secrets/") {
		t.Fatalf("%s EnvironmentFile=%q must be a required file under /etc/fvpn/secrets", archiverDropIn, envFile)
	}

	units, err := filepath.Glob(filepath.Join("..", "..", "deploy", "backup", "systemd", "fvpn-backup-*.service"))
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 4 {
		t.Fatalf("expected the full, diff, verify and metrics backup services, found %v", units)
	}
	for _, unit := range units {
		rel := filepath.ToSlash(strings.TrimPrefix(unit, filepath.Join("..", "..")+string(filepath.Separator)))
		_, unitDirectives := parseUnitDirectives(t, rel, readRepoFile(t, rel))
		var got []string
		for _, d := range unitDirectives {
			if d.section == "Service" && d.key == "EnvironmentFile" {
				got = append(got, d.value)
			}
		}
		if len(got) != 1 || got[0] != envFile {
			t.Errorf("%s EnvironmentFile = %v, want only %q as the archiver gets", rel, got, envFile)
		}
	}

	archiving := readRepoFile(t, "deploy/backup/postgres/fvpn-archiving.conf")
	if !strings.Contains(archiving, "archive_command = 'pgbackrest --stanza=fvpn archive-push %p'") {
		t.Errorf("fvpn-archiving.conf no longer pushes WAL through pgBackRest; review the drop-in")
	}
}
