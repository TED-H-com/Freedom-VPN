package main

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/node/internal/updatejournal"
)

func TestUPD05_BoundaryLoopback(t *testing.T) {
	const notice = "TEST ONLY. allow_loopback requires a separate lab journal, release tree and trust directory.\n"
	r := newWordsRig(t)
	for _, enabled := range []bool{false, true} {
		r.cfg["allow_loopback"] = enabled
		r.cfg["release_trust"] = r.trust
		r.write(t)
		want := ""
		if enabled {
			want = notice
		}
		if code, got := r.run(t, "recover", "-config", r.cfgPath); code != 0 || got != want {
			t.Fatalf("recover allow_loopback=%t: exit %d stderr=%q, want %q", enabled, code, got, want)
		}

		// All five commands load a valid configuration, then stop before
		// doing any work. Keep the original failure line after the notice.
		missing := filepath.Join(r.root, "missing.json")
		r.cfg["release_trust"] = missing
		r.write(t)
		for _, args := range [][]string{
			{"run"}, {"recover"}, {"flush"},
			{"apply", "-pending", "pending.json"},
			{"seed", "-manifest", "manifest.json", "-tree", "tree"},
		} {
			code, got := r.run(t, append(args, "-config", r.cfgPath)...)
			failure := "fvpn-updater: cannot read the release trust bundle at " + missing + " (release_trust): there is no file there.\n"
			if args[0] == "flush" {
				failure = "fvpn-updater: flush sends results to control, and the configuration at " + r.cfgPath + " has no result_url.\n"
			}
			if code != 1 || got != want+failure {
				t.Fatalf("%s allow_loopback=%t: exit %d stderr=%q, want %q", args[0], enabled, code, got, want+failure)
			}
		}
	}
	delete(r.cfg, "node_id")
	r.write(t)
	for _, name := range []string{"flush", "status"} {
		code, got := r.run(t, name, "-config", r.cfgPath)
		if code != 1 || got != "fvpn-updater: cannot use the configuration at "+r.cfgPath+": node_id is not set.\n" {
			t.Fatalf("%s invalid config: exit %d stderr=%q", name, code, got)
		}
	}
}

func TestUPD05_BoundaryStatus(t *testing.T) {
	j := wordsJournal(t)
	r := newWordsRig(t)
	r.cfg["layout"].(map[string]any)["journal"] = j.Dir()
	const emptyJSON = `{
  "generation": null,
  "job_id": "",
  "stage": "",
  "state": "",
  "current_release_id": "",
  "last_good_release_id": "",
  "recovery_required": false,
  "last_result_state": "",
  "last_rejection": null,
  "health": null,
  "candidate_health_json": null
}
`
	const emptyText = "release: The updater's journal names no current release yet.\n" +
		"update: The updater has no update job on record.\n"
	check := func(source ...string) {
		t.Helper()
		args := append([]string{"status"}, source...)
		for _, want := range []string{emptyJSON, emptyText} {
			var stdout, stderr bytes.Buffer
			if code := run(args, &stdout, &stderr); code != 0 || stdout.String() != want || stderr.Len() != 0 {
				t.Fatalf("%v: exit %d stdout=%q stderr=%q, want %q and empty stderr", args, code, &stdout, &stderr, want)
			}
			args = append(args, "-text")
		}
	}
	check("-journal", filepath.Join(j.Dir(), updatejournal.FileName))
	for _, enabled := range []bool{false, true} {
		r.cfg["allow_loopback"] = enabled
		r.write(t)
		check("--config", r.cfgPath)
	}
}
