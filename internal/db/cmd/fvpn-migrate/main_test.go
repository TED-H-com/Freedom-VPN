package main

import (
	"bytes"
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
