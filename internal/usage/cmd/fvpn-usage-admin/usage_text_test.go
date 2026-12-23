package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestCLI_HelpPrintsUsage proves -h, before or after the subcommand, and the
// help subcommand ask for the usage without reading the configuration.
func TestCLI_HelpPrintsUsage(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.json")
	cases := [][]string{{"-h"}, {"-help"}, {"-config", missing, "-h"}, {"help"}, {"-config", missing, "help"}}
	for _, sc := range subcommands() {
		cases = append(cases, []string{"-config", missing, sc.name, "-h"})
	}
	for _, args := range cases {
		var out bytes.Buffer
		if err := runMain(context.Background(), args, &out); !errors.Is(err, flag.ErrHelp) || out.Len() != 0 {
			t.Fatalf("runMain %q = %v, output %q; want flag.ErrHelp and no output", args, err, out.String())
		}
	}
}

// TestCLI_MistakesAreUsageErrors proves every command-line mistake is a
// usageError, found before the configuration is read and with nothing written.
// The configuration file does not exist, so reaching it would fail with a
// different error.
func TestCLI_MistakesAreUsageErrors(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.json")
	const id = "6f0f3b2e-8d1c-4b7a-9e55-0c6a2b9d4e11"
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "a subcommand is required: freeze | begin-recovery | recovery-status | complete-recovery | hold-worker | release-worker | adjust | drill-down | rebuild-projection | projection-rebuild-status"},
		{[]string{"thaw"}, `unknown subcommand "thaw" (expected freeze | begin-recovery | recovery-status | complete-recovery | hold-worker | release-worker | adjust | drill-down | rebuild-projection | projection-rebuild-status)`},
		{[]string{"freeze", "--actor", "ops-admin", "--reason", "restore", "now"}, `freeze: unexpected argument "now"`},
		{[]string{"freeze", "--wait", "1m"}, "freeze: flag provided but not defined: -wait"},
		{[]string{"begin-recovery", "--new-epoch", "epoch-2"}, "begin-recovery: invalid --new-epoch"},
		{[]string{"begin-recovery", "--restored-to", "yesterday"}, "begin-recovery: invalid --restored-to"},
		{[]string{"begin-recovery", "--affected-since", "2026-10-01"}, "begin-recovery: invalid --affected-since"},
		{[]string{"recovery-status", "now"}, `recovery-status: unexpected argument "now"`},
		{[]string{"complete-recovery", "--wait", "soon"}, "complete-recovery: invalid value"},
		{[]string{"complete-recovery", "--wait", "-1s"}, "complete-recovery: --wait must not be negative"},
		{[]string{"complete-recovery", "--accept-waiting-node", id}, "complete-recovery: --accept-waiting-node needs --accept-waiting-reason"},
		{[]string{"hold-worker", "--actor", "ops-admin", "--reason", "restore", "extra"}, `hold-worker: unexpected argument "extra"`},
		{[]string{"release-worker", "--nope"}, "release-worker: flag provided but not defined: -nope"},
		{[]string{"adjust", "--member-id", "member-1", "--period", "2026-10"}, "adjust: invalid --member-id"},
		{[]string{"adjust", "--member-id", id, "--upload-bytes", "1 KiB"}, "adjust: invalid value"},
		{[]string{"drill-down", "--period", "2026-10"}, "drill-down: invalid --member-id"},
		{[]string{"drill-down", "--member-id", id, "--period", "2026-10", "extra"}, `drill-down: unexpected argument "extra"`},
		{[]string{"rebuild-projection", "--wait", "-1s"}, "rebuild-projection: --wait must not be negative"},
		{[]string{"projection-rebuild-status", "--event-id", "latest"}, "projection-rebuild-status: invalid --event-id"},
		{[]string{"-verbose", "recovery-status"}, "flag provided but not defined: -verbose"},
	} {
		var out bytes.Buffer
		err := runMain(context.Background(), append([]string{"-config", missing}, tc.args...), &out)
		var mistake usageError
		if !errors.As(err, &mistake) || !strings.Contains(err.Error(), tc.want) || out.Len() != 0 {
			t.Fatalf("runMain %q = %v, output %q; want a usageError with %q", tc.args, err, out.String(), tc.want)
		}
	}

	// A well-formed command line goes on to read the configuration.
	var out bytes.Buffer
	err := runMain(context.Background(), []string{"-config", missing, "recovery-status"}, &out)
	var mistake usageError
	if err == nil || errors.As(err, &mistake) || errors.Is(err, flag.ErrHelp) {
		t.Fatalf("well-formed command line = %v; want the configuration error", err)
	}
}

// TestCLI_UsageListsEverySubcommandAndFlag keeps usageText in step with the
// subcommands: each one is listed once with exactly the flags it takes, and
// the usage lists nothing else.
func TestCLI_UsageListsEverySubcommandAndFlag(t *testing.T) {
	lines := strings.Split(usageText, "\n")
	flagRef := regexp.MustCompile(`--([a-z-]+)`)
	var listed []string
	for i, line := range lines {
		if !strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "   ") {
			continue
		}
		name, _, _ := strings.Cut(strings.TrimSpace(line), " ")
		listed = append(listed, name)
		synopsis := line
		// The synopsis goes on in lines indented past the six-space
		// description.
		for j := i + 1; j < len(lines) && strings.HasPrefix(lines[j], "   ") && !isDescription(lines[j]); j++ {
			synopsis += lines[j]
		}
		var documented []string
		for _, m := range flagRef.FindAllStringSubmatch(synopsis, -1) {
			if !slices.Contains(documented, m[1]) {
				documented = append(documented, m[1])
			}
		}
		k := slices.IndexFunc(subcommands(), func(sc subcommand) bool { return sc.name == name })
		if k < 0 {
			t.Fatalf("usage lists %q, which is not a subcommand", name)
		}
		fs := newFlags(name)
		subcommands()[k].flags(fs)
		var defined []string
		fs.VisitAll(func(f *flag.Flag) { defined = append(defined, f.Name) })
		slices.Sort(documented)
		slices.Sort(defined)
		if !slices.Equal(documented, defined) {
			t.Fatalf("usage gives %s the flags %q; it takes %q", name, documented, defined)
		}
	}
	var names []string
	for _, sc := range subcommands() {
		names = append(names, sc.name)
	}
	if !slices.Equal(listed, names) {
		t.Fatalf("usage lists %q; the subcommands are %q", listed, names)
	}
	for _, status := range []string{"0 done", "1 refused or failed", "2 command-line mistake", "3 recovery-status not ready"} {
		if !strings.Contains(usageText, status) {
			t.Fatalf("usage does not give exit status %q", status)
		}
	}
}

// isDescription reports whether a usage line is a subcommand's description,
// indented by exactly six spaces.
func isDescription(line string) bool {
	return strings.HasPrefix(line, "      ") && len(line) > 6 && line[6] != ' '
}

// TestCLI_ExitStatus runs the command itself: -h prints the usage on stderr
// and exits 0, a mistake prints itself and the usage on stderr and exits 2
// without reading the configuration, and a configuration that cannot be read
// exits 1. stdout stays empty.
func TestCLI_ExitStatus(t *testing.T) {
	if args, ok := os.LookupEnv("FVPN_USAGE_ADMIN_TEST_ARGS"); ok {
		os.Args = append([]string{"fvpn-usage-admin"}, strings.Fields(args)...)
		main()
		os.Exit(0)
	}
	missing := filepath.Join(t.TempDir(), "missing.json")
	for _, tc := range []struct {
		args, stderr string
		code         int
	}{
		{"-h", "usage: fvpn-usage-admin -config FILE", 0},
		{"help", "usage: fvpn-usage-admin -config FILE", 0},
		{"-config " + missing, "fvpn-usage-admin: a subcommand is required", 2},
		{"-config " + missing + " freeze --nope", "fvpn-usage-admin: freeze: flag provided but not defined: -nope\nusage: fvpn-usage-admin", 2},
		{"-config " + missing + " recovery-status", "fvpn-usage-admin: cannot open the configuration file named by -config: there is no file there\n", 1},
	} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestCLI_ExitStatus$")
		cmd.Env = append(os.Environ(), "FVPN_USAGE_ADMIN_TEST_ARGS="+tc.args)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		code := 0
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		} else if err != nil {
			t.Fatalf("run %q: %v", tc.args, err)
		}
		if code != tc.code || stdout.Len() != 0 || !strings.HasPrefix(stderr.String(), tc.stderr) {
			t.Fatalf("%q: exit %d, stdout %q, stderr %q; want exit %d, no stdout, stderr %q",
				tc.args, code, stdout.String(), stderr.String(), tc.code, tc.stderr)
		}
	}
}
