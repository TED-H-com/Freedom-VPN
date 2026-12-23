package installer

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// alreadyInstalled returns an env whose node runs the release in req, so a
// second Install of req takes the already_current path.
func alreadyInstalled(t *testing.T) (*Env, InstallRequest) {
	t.Helper()
	dir := t.TempDir()
	env := baseEnv(t, dir)
	fx := mustRelease(t, dir, "019a0000-0000-7000-8000-0000000000c1", "1")
	req := mustReq(t, dir, fx)
	if _, err := Install(context.Background(), env, req); err != nil {
		t.Fatal(err)
	}
	return env, req
}

func Test6_3_InstallSaysWhyItCouldNotRepairTheUpdaterSettings(t *testing.T) {
	unchanged := "; this release is already installed, and install changed nothing"

	t.Run("updater settings missing", func(t *testing.T) {
		env, req := alreadyInstalled(t)
		path := env.Layout.updaterConfig()
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		_, err := Install(context.Background(), env, req)
		want := "failed: cannot read the updater settings " + path + ": there is no such file" + unchanged
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("install wrote the updater settings: %v", err)
		}
	})

	t.Run("updater settings not an object", func(t *testing.T) {
		env, req := alreadyInstalled(t)
		path := env.Layout.updaterConfig()
		if err := os.WriteFile(path, []byte("[1, 2]\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := Install(context.Background(), env, req)
		want := "failed: the updater settings " + path + " are not a JSON object" + unchanged
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		if raw, _ := os.ReadFile(path); string(raw) != "[1, 2]\n" {
			t.Fatalf("install changed the updater settings: %q", raw)
		}
	})

	t.Run("server CA unreadable", func(t *testing.T) {
		env, req := alreadyInstalled(t)
		req.ServerCA = filepath.Join(t.TempDir(), "gone.pem")
		err := repairUpdaterReporting(context.Background(), env, req)
		want := "failed: cannot read --server-ca " + req.ServerCA + ": there is no such file" + unchanged
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})

	t.Run("write refused and put back", func(t *testing.T) {
		env, req := alreadyInstalled(t)
		l := env.Layout
		if err := os.WriteFile(l.serverCA(), []byte("an older CA bundle\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(l.updaterConfig())
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		fields["result_url"] = ""
		raw, err = marshalIndent(fields)
		if err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(t.TempDir(), "updater.json")
		if err := os.WriteFile(target, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(l.updaterConfig()); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, l.updaterConfig()); err != nil {
			t.Fatal(err)
		}
		_, err = Install(context.Background(), env, req)
		want := "failed: the updater settings were not brought up to date: " + l.updaterConfig() + " is a symbolic link, and the installer replaces only regular files; the install journal put back every file this run had changed"
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		if ca, _ := os.ReadFile(l.serverCA()); string(ca) != "an older CA bundle\n" {
			t.Fatalf("the CA bundle was not put back: %q", ca)
		}
		if got, _ := os.ReadFile(target); string(got) != string(raw) {
			t.Fatal("install wrote through the symbolic link")
		}
	})
}

func Test6_3_RollbackWordsSayWhatWasPutBack(t *testing.T) {
	l := DefaultLayout().WithRoot(t.TempDir())
	if got := rollbackWords(nil, l); got != "the install journal put back every file this run had changed" {
		t.Fatalf("got %q", got)
	}
	got := rollbackWords(os.ErrPermission, l)
	want := "putting back the files this run had changed also failed: " + writeWords(os.ErrPermission) + "; the install journal " + l.journalFile() + " lists each file and where the copy of what it held before is kept"
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	if got := journalWriteWords("/etc/vpn-node/ca.pem", errf(ExitFailed, "failed", "a named refusal")); got != "a named refusal" {
		t.Fatalf("got %q", got)
	}
	if got := journalWriteWords("/etc/vpn-node/ca.pem", os.ErrPermission); got != "cannot replace /etc/vpn-node/ca.pem: "+writeWords(os.ErrPermission) {
		t.Fatalf("got %q", got)
	}
}

func Test6_2_ReenrollSaysWhyItCouldNotNameTheNewIdentity(t *testing.T) {
	notStarted := "; the agent has enrolled with its new identity, but the updater settings do not name it yet, so the node's services were not started. " + wantReenrollmentRecovery

	t.Run("updater settings invalid", func(t *testing.T) {
		env, token := installed(t)
		path := env.Layout.updaterConfig()
		if err := os.WriteFile(path, []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := Reenroll(context.Background(), env, token)
		want := "failed: cannot read the updater configuration " + path + ": it is not a valid updater configuration; " + env.Layout.updaterBin() + " status -config " + path + " says which setting is wrong" + notStarted
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		for _, unit := range startOrder {
			if state, _ := env.Services.Active(context.Background(), unit); state == "active" {
				t.Fatalf("%s was started", unit)
			}
		}
	})

	t.Run("updater settings missing", func(t *testing.T) {
		env, token := installed(t)
		path := env.Layout.updaterConfig()
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		_, err := Reenroll(context.Background(), env, token)
		want := "failed: cannot read the updater configuration " + path + ": there is no such file" + notStarted
		if got := refusalText(t, err, ExitFailed); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
	})
}
