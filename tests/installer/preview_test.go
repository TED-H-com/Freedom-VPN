//go:build installer

package installertest

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/packaging/installer"
)

// All ip, nft and service operations target this disposable PID 1 lab.
func TestAT07_SystemdPreviewNetworkRecovery(t *testing.T) {
	const c = "fvpn-w5-node-installer-preview"
	const cli = "/usr/local/bin/fvpn-node-install"
	const journal = "/var/lib/vpn-node/install/journal.json"
	const marker = "managed-by=fvpn-node-install"
	startSystemd(t, c)
	stage(t, c)
	defRoute, resolv := seedForeign(t, c)
	url, ca, bundle := startControl(t, c)
	writeStdin(t, c, "/run/w5-token", token1+"\n", "0600")
	if _, out, code := doInstall(t, c, relIn("1", rel1.ReleaseID), url, ca, bundle, "/run/w5-token"); code != 0 {
		t.Fatalf("install %d %s", code, installerDiagnostic(out))
	}
	mustExec(t, c, "systemctl", "stop", "fvpn-updater.timer", "fvpn-updater.service", "fvpn-agent", "fvpn-watchdog", "fvpn-node-netbird-up", "fvpn-netbird")
	// TEST ONLY. Reproduce the preview's committed journal on the real
	// installer-created namespace and dummy links.
	var j struct {
		Phase   string             `json:"phase"`
		Commit  int                `json:"commit"`
		Undone  bool               `json:"undone"`
		Records []installer.Record `json:"records"`
	}
	if json.Unmarshal([]byte(mustExec(t, c, "cat", journal)), &j) != nil || j.Phase != "committed" {
		t.Fatal("missing committed installation")
	}
	changed := 0
	for i, r := range j.Records {
		if (r.Action == "link" || r.Action == "netns") && r.Confirmed {
			j.Records[i].Confirmed = false
			changed++
		}
	}
	if changed != 3 {
		t.Fatal("expected three confirmed creations")
	}
	raw, err := json.Marshal(j)
	if err != nil {
		t.Fatal(err)
	}
	writeStdin(t, c, journal, string(raw), "0600")
	for _, name := range []string{"fvmb0", "fvup0"} {
		mustExec(t, c, "ip", "link", "set", "dev", name, "alias", "")
	}
	mustExec(t, c, "ip", "-n", "fvpn", "link", "set", "dev", "lo", "alias", "foreign")
	checkAlias := func(name, want string) {
		t.Helper()
		args := []string{"ip"}
		if name == "lo" {
			args = append(args, "-n", "fvpn")
		}
		out := mustExec(t, c, append(args, "-j", "-d", "link", "show", "dev", name)...)
		var links []struct {
			Alias string `json:"ifalias"`
		}
		if json.Unmarshal([]byte(out), &links) != nil || len(links) != 1 || links[0].Alias != want {
			t.Fatalf("unexpected alias for %s", name)
		}
	}
	args := []string{cli, "adopt-preview-network", "--json"}
	if _, code := dexec(t, c, args...); code != installer.ExitFailed {
		t.Fatalf("foreign namespace review exit %d", code)
	}
	checkAlias("lo", "foreign")
	checkAlias("fvmb0", "")
	mustExec(t, c, "ip", "-n", "fvpn", "link", "set", "dev", "lo", "alias", "")
	review := func() string {
		t.Helper()
		var r installer.Result
		out, code := dexec(t, c, args...)
		if code != 0 || json.Unmarshal([]byte(out), &r) != nil || r.Status != "review_required" || len(r.ReviewID) != 64 {
			t.Fatalf("preview review exit %d %s", code, installerDiagnostic(out))
		}
		for _, name := range []string{"fvmb0", "fvup0", "lo"} {
			checkAlias(name, "")
		}
		return r.ReviewID
	}
	stale := review()
	// Replace a reviewed device with a different, otherwise eligible dummy.
	// Reuse of the name must invalidate the original confirmation.
	mustExec(t, c, "ip", "link", "set", "dev", "fvup0", "name", "fvhold0")
	mustExec(t, c, "ip", "link", "add", "fvup0", "type", "dummy")
	if _, code := dexec(t, c, append(args, "--confirm-ownership", stale)...); code != installer.ExitFailed {
		t.Fatalf("stale review exit %d", code)
	}
	checkAlias("fvup0", "")
	checkAlias("fvmb0", "")
	// Restore the original interface before giving affirmative confirmation.
	mustExec(t, c, "ip", "link", "delete", "fvup0")
	mustExec(t, c, "ip", "link", "set", "dev", "fvhold0", "name", "fvup0")
	id := review()
	if id != stale {
		t.Fatal("original binding changed")
	}
	for range 2 {
		var r installer.Result
		out, code := dexec(t, c, append(args, "--confirm-ownership", id)...)
		if code != 0 || json.Unmarshal([]byte(out), &r) != nil || r.Status != "adopted" || r.ReviewID != id {
			t.Fatalf("confirmation exit %d %s", code, installerDiagnostic(out))
		}
		for _, name := range []string{"fvmb0", "fvup0", "lo"} {
			checkAlias(name, marker)
		}
	}
	assertForeign(t, c, defRoute, resolv)
	mustExec(t, c, cli, "remove", "--purge")
	assertMarkerRemoved(t, c)
	links := mustExec(t, c, "ip", "-o", "link", "show")
	if strings.Contains(links, "fvmb0") || strings.Contains(links, "fvup0") || strings.Contains(mustExec(t, c, "ip", "netns", "list"), "fvpn") {
		t.Fatal("adopted object survived purge")
	}
	assertForeign(t, c, defRoute, resolv)
	t.Log("foreign alias and stale review refused, confirmed marking and retry verified, purge preserved unrelated resources")
}
