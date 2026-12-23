package main

import (
	"bytes"
	"errors"
	"net"
	"testing"
)

// noDatabase fails the test if the command reads FVPN_DATABASE_URL, which it
// does only on its way to connecting.
func noDatabase(t *testing.T) func(string) string {
	t.Helper()
	return func(name string) string {
		t.Fatalf("read %s before the arguments were accepted", name)
		return ""
	}
}

// TestHelpPrintsTheUsageAndExits0 proves -h, before or after the command, and
// help print only the usage on stderr and exit 0 without reading the database
// address or connecting.
func TestHelpPrintsTheUsageAndExits0(t *testing.T) {
	for _, args := range [][]string{{"-h"}, {"-help"}, {"--help"}, {"help"}, {"up", "-h"}, {"-h", "grants"}, {"status", "--help"}} {
		var stdout, stderr bytes.Buffer
		if code := run(args, noDatabase(t), &stdout, &stderr); code != 0 {
			t.Fatalf("%q: exit %d, want 0", args, code)
		}
		if stdout.Len() != 0 || stderr.String() != usage+"\n" {
			t.Fatalf("%q: stdout %q, stderr %q", args, stdout.String(), stderr.String())
		}
	}
}

// TestMistakesPrintTheUsageAndExit2 proves a missing, unknown or extra argument
// prints the usage on stderr and exits 2 without reading the database address.
func TestMistakesPrintTheUsageAndExit2(t *testing.T) {
	for _, args := range [][]string{nil, {""}, {"down"}, {"UP"}, {"up", "status"}, {"grants", "now"}, {"-x"}, {"help", "up"}} {
		var stdout, stderr bytes.Buffer
		if code := run(args, noDatabase(t), &stdout, &stderr); code != 2 {
			t.Fatalf("%q: exit %d, want 2", args, code)
		}
		if stdout.Len() != 0 || stderr.String() != usage+"\n" {
			t.Fatalf("%q: stdout %q, stderr %q", args, stdout.String(), stderr.String())
		}
	}
}

// TestUsageNamesEveryCommand keeps the help text in step with the commands
// that run accepts.
func TestUsageNamesEveryCommand(t *testing.T) {
	for _, name := range []string{"up", "status", "grants"} {
		var stderr bytes.Buffer
		if _, _, ok := command([]string{name}, &stderr); !ok || stderr.Len() != 0 {
			t.Fatalf("%s: not accepted quietly", name)
		}
		if !bytes.Contains([]byte(usage), []byte("\n  "+name+" ")) {
			t.Fatalf("usage does not describe %s", name)
		}
	}
	if !bytes.Contains([]byte(usage), []byte("FVPN_DATABASE_URL")) {
		t.Fatal("usage does not name FVPN_DATABASE_URL")
	}
}

// TestMissingDatabaseAddressExits2 proves an accepted command without
// FVPN_DATABASE_URL says so on stderr and exits 2 before connecting.
func TestMissingDatabaseAddressExits2(t *testing.T) {
	for _, name := range []string{"up", "status", "grants"} {
		var stdout, stderr bytes.Buffer
		read := 0
		getenv := func(key string) string {
			if key != "FVPN_DATABASE_URL" {
				t.Fatalf("read %s", key)
			}
			read++
			return ""
		}
		if code := run([]string{name}, getenv, &stdout, &stderr); code != 2 {
			t.Fatalf("%s: exit %d, want 2", name, code)
		}
		if read != 1 || stdout.Len() != 0 || stderr.String() != "FVPN_DATABASE_URL is required\n" {
			t.Fatalf("%s: reads %d, stdout %q, stderr %q", name, read, stdout.String(), stderr.String())
		}
	}
}

// TestAFailedConnectionSaysWhy proves a command that cannot connect prints
// "database connection failed", the words the deployment guide's read-back
// waits for, then the reason, never the connection string, and exits 1.
func TestAFailedConnectionSaysWhy(t *testing.T) {
	for _, name := range []string{"PGHOST", "PGPORT", "PGUSER", "PGPASSWORD", "PGDATABASE", "PGSSLMODE", "PGSERVICE", "PGSERVICEFILE", "PGPASSFILE", "PGCONNECT_TIMEOUT"} {
		t.Setenv(name, "")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	dsn := "postgres://fvpn_migrator:TEST-ONLY-password@" + addr + "/fvpn?sslmode=disable"
	for _, name := range []string{"up", "status", "grants"} {
		var stdout, stderr bytes.Buffer
		code := run([]string{name}, func(string) string { return dsn }, &stdout, &stderr)
		want := "database connection failed: nothing accepts connections at the database address\n"
		if code != 1 || stdout.Len() != 0 || stderr.String() != want {
			t.Fatalf("%s: exit %d, stdout %q, stderr %q; want 1, nothing and %q", name, code, stdout.String(), stderr.String(), want)
		}
	}
}

func TestConnectFailureKeepsTheGuidesWords(t *testing.T) {
	for in, want := range map[string]string{
		"database connection failed":                  "database connection failed",
		"database connection failed: nothing accepts": "database connection failed: nothing accepts",
		"invalid database configuration":              "database connection failed: invalid database configuration",
	} {
		if got := connectFailure(errors.New(in)); got != want {
			t.Fatalf("connectFailure(%q) = %q, want %q", in, got, want)
		}
	}
}
