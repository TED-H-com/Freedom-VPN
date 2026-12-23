package installer

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Test6_3_RollbackNamesTheChangeItCouldNotUndo leaves an earlier run's
// journal with one change that cannot be undone. Install's refusal names
// that change and why, not only the error.
func Test6_3_RollbackNamesTheChangeItCouldNotUndo(t *testing.T) {
	const id = "019a0000-0000-7000-8000-0000000000c1"
	lead := "failed: an earlier run stopped part way, and undoing its changes failed: "
	nonEmptyDir := func(t *testing.T, path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(path, "TEST-ONLY"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name    string
		prepare func(t *testing.T, env *Env) Record
		want    func(l Layout) string
	}{
		{"a directory outside the installer layout", func(t *testing.T, env *Env) Record {
			return Record{Action: "mkdir", Path: "/nonexistent-TEST-ONLY/dir", Prev: "absent"}
		}, func(Layout) string {
			return "rollback refused to remove the directory /nonexistent-TEST-ONLY/dir: it is outside the installer layout"
		}},
		{"a written file that is now a directory", func(t *testing.T, env *Env) Record {
			path := env.Layout.agentConfig()
			nonEmptyDir(t, path)
			return Record{Action: "write", Path: path, Prev: "absent"}
		}, func(l Layout) string {
			return "cannot remove " + l.agentConfig() + ", which this run wrote: it is a directory that is not empty"
		}},
		{"a replaced file whose copy is gone", func(t *testing.T, env *Env) Record {
			backup := filepath.Join(env.Layout.blobDir(), "0-agent.json")
			return Record{Action: "write", Path: env.Layout.agentConfig(), Prev: "present", PrevMode: "0600", Backup: backup}
		}, func(l Layout) string {
			return "cannot put back the earlier " + l.agentConfig() + ": its copy " + filepath.Join(l.blobDir(), "0-agent.json") + " could not be read: there is no such file"
		}},
		{"a link that is now a directory", func(t *testing.T, env *Env) Record {
			nonEmptyDir(t, env.Layout.CurrentLink)
			return Record{Action: "symlink", Path: env.Layout.CurrentLink, Prev: "absent", Data: "releases/" + id}
		}, func(l Layout) string {
			return "cannot remove the link " + l.CurrentLink + ", which this run changed: it is a directory that is not empty"
		}},
		{"a mode the journal cannot read", func(t *testing.T, env *Env) Record {
			return Record{Action: "chmod", Path: env.Layout.StateDir, PrevMode: "TEST-ONLY", Mode: "0700"}
		}, func(l Layout) string {
			return "cannot put back the mode of " + l.StateDir + ": the install journal records no earlier mode it can read"
		}},
		{"an nft table that is not the marker", func(t *testing.T, env *Env) Record {
			return Record{Action: "nft-marker-table", Data: "TEST-ONLY-other"}
		}, func(l Layout) string {
			return "rollback refused to delete the nft table TEST-ONLY-other: it is not the installer's marker table " + l.markerTable()
		}},
		{"a kernel setting that is not IPv4 forwarding", func(t *testing.T, env *Env) Record {
			return Record{Action: "sysctl", Path: "/proc/sys/TEST-ONLY", Prev: "0"}
		}, func(l Layout) string {
			return "rollback refused to change /proc/sys/TEST-ONLY: it is not the IPv4 forwarding setting " + l.ProcIPForward + " that install turns on"
		}},
		{"a package apt-get cannot remove", func(t *testing.T, env *Env) Record {
			command := env.Command
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				if filepath.Base(name) == "apt-get" && len(args) > 0 && args[0] == "remove" {
					return nil, exec.Command("sh", "-c", "exit 100").Run()
				}
				return command(ctx, name, args...)
			}
			return Record{Action: "package", Data: "netbird", Confirmed: true}
		}, func(Layout) string {
			return "cannot remove the package netbird that this run installed: apt-get remove netbird stopped with exit status 100; the line above from apt-get says why"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			req := mustReq(t, dir, mustRelease(t, dir, id, "1"))
			l := env.Layout
			rec := tc.prepare(t, env)
			raw, err := json.Marshal(map[string]any{"phase": "open", "commit": 0, "records": []Record{rec}})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(l.journalFile()), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(l.journalFile(), raw, 0o600); err != nil {
				t.Fatal(err)
			}
			_, err = Install(context.Background(), env, req)
			want := lead + tc.want(l) + "; the install journal " + l.journalFile() + " lists each change"
			if got := refusalText(t, err, ExitFailed); got != want {
				t.Fatalf("got  %q\nwant %q", got, want)
			}
		})
	}
}
