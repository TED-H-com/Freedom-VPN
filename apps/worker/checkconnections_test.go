package worker

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/config/startcheck"
)

// TestAPI01_WorkerCheckConnectionsReachesOnlyTheDatabase makes the one
// connection the worker's start makes before it runs jobs. The worker never
// reaches the identity provider, so there is no line for it; the database URL
// is never printed, and an unreadable URL file skips the connection.
func TestAPI01_WorkerCheckConnectionsReachesOnlyTheDatabase(t *testing.T) {
	for _, name := range []string{"PGHOST", "PGPORT", "PGUSER", "PGPASSWORD", "PGDATABASE", "PGSSLMODE", "PGSSLROOTCERT", "PGSERVICE", "PGSERVICEFILE", "PGPASSFILE", "PGCONNECT_TIMEOUT", "PGTARGETSESSIONATTRS"} {
		t.Setenv(name, "")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	_ = ln.Close()
	c := config.Defaults()
	c.DatabaseURLFile = filepath.Join(t.TempDir(), "database-url")
	if err := os.WriteFile(c.DatabaseURLFile, []byte("postgres://fvpn_worker:TEST-ONLY-database-secret@"+closed+"/fvpn?sslmode=disable"), 0o600); err != nil {
		t.Fatal(err)
	}
	lines := func(results []startcheck.Result) string {
		var out bytes.Buffer
		if _, err := startcheck.Write(&out, "fvpn-worker", results, CheckConnectionsNotReached); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	out := lines(CheckConnections(context.Background(), c))
	want := "fvpn-worker configuration check\n" +
		"FAIL  database: nothing accepts connections at the database address\n" +
		"1 of 1 checks failed; fvpn-worker does not start until they pass.\n" +
		CheckConnectionsNotReached + "\n"
	if out != want {
		t.Fatalf("output:\n%s\nwant:\n%s", out, want)
	}
	if strings.Contains(out, "TEST-ONLY-database-secret") || strings.Contains(out, closed) {
		t.Fatalf("output prints the database URL:\n%s", out)
	}
	c.DatabaseURLFile = filepath.Join(t.TempDir(), "absent")
	if out := lines(CheckConnections(context.Background(), c)); !strings.Contains(out, "\nskip  database: database_url_file did not pass its check\n") {
		t.Fatalf("unreadable URL file printed:\n%s", out)
	}
}
