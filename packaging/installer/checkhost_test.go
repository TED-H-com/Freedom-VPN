package installer

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// hostRerun is the rerun sentence check adds after a drift install repairs
// on the release installed(t) installs.
const hostRerun = " Running the same install command again, with release 019a0000-0000-7000-8000-0000000000c1 and the same flags, repairs it."

// TestPKG01_CheckSaysWhatItFoundWhereADirectoryShouldBe keeps the
// directory reason to what check found: nothing, something that is not a
// directory, or a file where a directory above it should be.
func TestPKG01_CheckSaysWhatItFoundWhereADirectoryShouldBe(t *testing.T) {
	for _, tc := range []struct {
		name    string
		breakIt func(t *testing.T, l Layout)
		want    string
	}{
		{"missing", func(t *testing.T, l Layout) {
			if err := os.RemoveAll(l.RunDir); err != nil {
				t.Fatal(err)
			}
		}, " is missing." + hostRerun},
		{"a file at its path", func(t *testing.T, l Layout) {
			if err := os.RemoveAll(l.RunDir); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(l.RunDir, []byte("TEST ONLY\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, " is not a directory: something else is at that path, and install needs a directory there, so move that away first." + hostRerun},
		{"a file above it", func(t *testing.T, l Layout) {
			parent := filepath.Dir(l.RunDir)
			if err := os.RemoveAll(parent); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(parent, []byte("TEST ONLY\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, " could not be checked: a file stands where a directory above it should be, so move that file away first." + hostRerun},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, _ := installed(t)
			l := env.Layout
			tc.breakIt(t, l)
			want := "Directory " + l.RunDir + tc.want
			if got := checkReason(t, env, "directory "+l.RunDir); got != want {
				t.Fatalf("got  %q\nwant %q", got, want)
			}
		})
	}
}

// TestPKG01_CheckSaysWhichPartOfIPv4ForwardingIsOff names the running
// value or the drop-in that keeps forwarding on, and what is wrong with it.
func TestPKG01_CheckSaysWhichPartOfIPv4ForwardingIsOff(t *testing.T) {
	for _, tc := range []struct {
		name    string
		breakIt func(t *testing.T, l Layout)
		want    func(l Layout) string
	}{
		{"the running value is off", func(t *testing.T, l Layout) {
			writeHostFile(t, l.ProcIPForward, "0\n")
		}, func(l Layout) string {
			return "IPv4 forwarding is off now (" + l.ProcIPForward + " reads 0), so the exit cannot forward member traffic."
		}},
		{"the running value cannot be read", func(t *testing.T, l Layout) {
			if err := os.Remove(l.ProcIPForward); err != nil {
				t.Fatal(err)
			}
		}, func(l Layout) string {
			return "Check could not read " + l.ProcIPForward + ": there is no such file, so it cannot tell whether IPv4 forwarding is on."
		}},
		{"the drop-in is missing", func(t *testing.T, l Layout) {
			if err := os.Remove(l.sysctlFile()); err != nil {
				t.Fatal(err)
			}
		}, func(l Layout) string {
			return l.sysctlFile() + " is missing, so IPv4 forwarding would be off after a reboot."
		}},
		{"the drop-in was changed", func(t *testing.T, l Layout) {
			writeHostFile(t, l.sysctlFile(), "net.ipv4.ip_forward = 0\n")
		}, func(l Layout) string {
			return l.sysctlFile() + " differs from the file install wrote, so IPv4 forwarding may be off after a reboot. Review the changed file and move it aside before retrying install."
		}},
		{"the drop-in cannot be read", func(t *testing.T, l Layout) {
			if err := os.Remove(l.sysctlFile()); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(l.sysctlFile(), 0o755); err != nil {
				t.Fatal(err)
			}
		}, func(l Layout) string {
			return "Check could not read " + l.sysctlFile() + ": it is a directory, so it cannot tell whether IPv4 forwarding stays on after a reboot."
		}},
		{"both are off", func(t *testing.T, l Layout) {
			writeHostFile(t, l.ProcIPForward, "0\n")
			if err := os.Remove(l.sysctlFile()); err != nil {
				t.Fatal(err)
			}
		}, func(l Layout) string {
			return "IPv4 forwarding is off now (" + l.ProcIPForward + " reads 0), so the exit cannot forward member traffic. " +
				l.sysctlFile() + " is missing, so IPv4 forwarding would be off after a reboot."
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, _ := installed(t)
			l := env.Layout
			if !forwardingOn(l) {
				t.Fatal("install left IPv4 forwarding off")
			}
			tc.breakIt(t, l)
			if got, want := checkReason(t, env, "ip_forward"), tc.want(l)+hostRerun; got != want {
				t.Fatalf("got  %q\nwant %q", got, want)
			}
		})
	}
}

// TestPKG01_CheckSaysWhyItCouldNotCheckTheNodeIdentity keeps "missing" for
// a node file that is not there and says so when check could not look.
func TestPKG01_CheckSaysWhyItCouldNotCheckTheNodeIdentity(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		env, _ := installed(t)
		l := env.Layout
		if err := os.Remove(l.nodeFile()); err != nil {
			t.Fatal(err)
		}
		want := "This node has no identity: " + l.nodeFile() + " is missing, so the agent cannot sign in to control as this node."
		if got := checkReason(t, env, "identity"); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})
	t.Run("a file where its directory should be", func(t *testing.T) {
		env, _ := installed(t)
		l := env.Layout
		if err := os.RemoveAll(l.IdentityDir); err != nil {
			t.Fatal(err)
		}
		writeHostFile(t, l.IdentityDir, "TEST ONLY\n")
		want := "Check could not tell whether this node has an identity: " + l.nodeFile() + " could not be checked: a file stands where a directory above it should be."
		if got := checkReason(t, env, "identity"); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})
}

// TestPKG01_CheckSaysWhyItFoundNoNetbird tells a missing netbird command
// from a `netbird version` that failed or printed nothing, and keeps that
// out of the JSON.
func TestPKG01_CheckSaysWhyItFoundNoNetbird(t *testing.T) {
	lead := "Check could not read the NetBird version: "
	need := " The node needs NetBird " + NetBirdPin + "."
	for _, tc := range []struct {
		name    string
		look    bool
		version func() ([]byte, error)
		want    string
	}{
		{"no netbird command", false, nil, "No netbird command was found on this machine." + need},
		{"netbird version stops", true, func() ([]byte, error) {
			return nil, exec.Command("sh", "-c", "exit 3").Run()
		}, lead + "`netbird version` stopped with exit status 3." + need},
		{"netbird version prints nothing", true, func() ([]byte, error) {
			return []byte("\n"), nil
		}, lead + "`netbird version` printed nothing." + need},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, _ := installed(t)
			look, command := env.LookPath, env.Command
			env.LookPath = func(name string) (string, error) {
				if name == "netbird" && !tc.look {
					return "", errors.New("TEST ONLY not found")
				}
				return look(name)
			}
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				if filepath.Base(name) == "netbird" && len(args) == 1 && args[0] == "version" && tc.version != nil {
					return tc.version()
				}
				return command(ctx, name, args...)
			}
			if got := checkReason(t, env, "netbird"); got != tc.want {
				t.Fatalf("got  %q\nwant %q", got, tc.want)
			}
			rep, _ := Check(context.Background(), env)
			raw, err := json.Marshal(rep.Netbird)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), "version") || strings.Contains(string(raw), "netbird") {
				t.Fatalf("JSON netbird grew words: %s", raw)
			}
		})
	}
}

func writeHostFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
