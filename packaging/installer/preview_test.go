package installer

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TEST ONLY. Start from the real install path and reproduce the preview
// journal format, which recorded intent without a confirmation field.
func previewFixture(t *testing.T) (*Env, *removalNetwork, journalFile) {
	t.Helper()
	env, network, j, _ := previewInstallation(t)
	return env, network, j
}

func previewInstallation(t *testing.T) (*Env, *removalNetwork, journalFile, InstallRequest) {
	t.Helper()
	env, network := networkStandIn(t)
	dir := t.TempDir()
	req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "1"))
	if _, err := Install(t.Context(), env, req); err != nil {
		t.Fatal(err)
	}
	l := env.Layout
	j, err := readInstallJournal(l)
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range j.Records {
		if r.Action == "link" || r.Action == "netns" {
			j.Records[i].Confirmed = false
		}
	}
	savePreviewJournal(t, l.journalFile(), j)
	for name := range network.links {
		network.links[name] = ""
	}
	network.loAlias = ""
	return env, network, j, req
}

func savePreviewJournal(t *testing.T, path string, j journalFile) {
	t.Helper()
	raw, err := json.Marshal(j)
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, path, string(raw))
}

func TestPKG01_PreviewRemovalRequiresReview(t *testing.T) {
	env, network, _ := previewFixture(t)
	if _, err := Remove(t.Context(), env, true); err == nil || !strings.Contains(err.Error(), "adopt-preview-network") {
		t.Fatalf("missing safe preview recovery guidance: %v", err)
	}
	if len(network.links) != 2 || !network.netns {
		t.Fatal("removed unmarked objects")
	}
}

// The regular network stand-in owns the mutable state. Supply detailed
// kernel listings independently so a successful set still needs read-back.
func previewListings(t *testing.T, env *Env, n *removalNetwork) map[string]string {
	t.Helper()
	next := env.Command
	override := map[string]string{}
	env.Command = func(ctx context.Context, cmd string, args ...string) ([]byte, error) {
		if cmd != "ip" {
			return next(ctx, cmd, args...)
		}
		line := strings.Join(args, " ")
		if v, ok := override[line]; ok {
			return []byte(v), nil
		}
		switch line {
		case "netns pids fvpn":
			return nil, nil
		case "netns exec fvpn nft -j list ruleset":
			return []byte(`{"nftables":[{"metainfo":{}}]}`), nil
		case "-n fvpn -j -d link show":
			return fmt.Appendf(nil, `[{"ifindex":1,"ifname":"lo","link_type":"loopback","flags":["LOOPBACK"],"qdisc":"noqueue","operstate":"DOWN"%s}]`, ipAliasField(n.loAlias)), nil
		}
		name := args[len(args)-1]
		index := n.index
		if name == "fvup0" {
			index++
		}
		if name == "lo" {
			index = 1
		}
		switch {
		case strings.HasPrefix(line, "-j -d link show dev "):
			if alias, ok := n.links[name]; ok {
				return fmt.Appendf(nil, `[{"ifindex":%d,"ifname":%q,"link_type":"ether","flags":["BROADCAST","NOARP"],"operstate":"DOWN","qdisc":"noop","address":"02:00:00:00:00:%02x","linkinfo":{"info_kind":"dummy"}%s}]`, index, name, index, ipAliasField(alias)), nil
			}
		case strings.Contains(line, "-j address show dev "):
			return fmt.Appendf(nil, `[{"ifindex":%d,"ifname":%q,"addr_info":[]}]`, index, name), nil
		case strings.Contains(line, "route show table all"):
			return []byte("[]"), nil
		}
		return next(ctx, cmd, args...)
	}
	return override
}

func previewID(t *testing.T, env *Env) string {
	t.Helper()
	r, err := AdoptPreviewNetwork(t.Context(), env, "")
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "review_required" || len(r.ReviewID) != 64 || !strings.Contains(r.Text(), "--confirm-ownership "+r.ReviewID) || !strings.Contains(r.Message, "fvmb0") || !strings.Contains(r.Message, "fvpn") {
		t.Fatal("incomplete review")
	}
	return r.ReviewID
}

func TestPKG01_PreviewAdoptRetryAndRemove(t *testing.T) {
	for _, purge := range []bool{false, true} {
		t.Run(fmt.Sprintf("purge=%t", purge), func(t *testing.T) {
			env, n, _ := previewFixture(t)
			l := env.Layout
			if purge {
				if _, err := Remove(t.Context(), env, true); err == nil {
					t.Fatal("purge accepted unmarked links")
				}
			} else {
				// A previous upgrade archived the original installation.
				if err := reconcileMarker(t.Context(), env); err != nil {
					t.Fatal(err)
				}
			}
			previewListings(t, env, n)
			want, err := readRegular(l.ownedFile())
			if err != nil {
				t.Fatal(err)
			}
			id := previewID(t, env)
			if _, err := os.Stat(l.previewFile()); !os.IsNotExist(err) {
				t.Fatal("review wrote a receipt")
			}
			if n.links["fvmb0"] != "" || n.links["fvup0"] != "" || n.loAlias != "" {
				t.Fatal("review set an alias")
			}
			n.ignore = "link set dev fvup0 alias " + ownerComment
			if _, err := AdoptPreviewNetwork(t.Context(), env, id); err == nil {
				t.Fatal("accepted missing read-back")
			}
			if n.links["fvmb0"] != ownerComment || n.links["fvup0"] != "" || n.loAlias != "" {
				t.Fatal("did not stop on unmarked second link")
			}
			if _, err := Remove(t.Context(), env, purge); err == nil || !strings.Contains(err.Error(), "incomplete") {
				t.Fatalf("remove while pending: %v", err)
			}
			n.ignore = ""
			n.fail = "link set dev fvmb0 alias " + ownerComment
			n.index++
			if _, err := AdoptPreviewNetwork(t.Context(), env, id); err == nil {
				t.Fatal("resumed against reused link")
			}
			n.index--
			if previewID(t, env) != id {
				t.Fatal("review changed during resume")
			}
			for range 2 {
				r, err := AdoptPreviewNetwork(t.Context(), env, id)
				if err != nil || r.Status != "adopted" {
					t.Fatalf("adopt: %v", err)
				}
			}
			if n.links["fvmb0"] != ownerComment || n.links["fvup0"] != ownerComment || n.loAlias != ownerComment {
				t.Fatal("incomplete marking")
			}
			got, err := readRegular(l.ownedFile())
			if err != nil || string(got) != string(want) {
				t.Fatal("changed installer claims or package ownership")
			}
			n.links["fvup0"] = ""
			if _, err := AdoptPreviewNetwork(t.Context(), env, id); err == nil || n.links["fvup0"] != "" {
				t.Fatal("remarked a replacement")
			}
			n.links["fvup0"] = ownerComment
			n.index++
			if _, err := Remove(t.Context(), env, purge); err == nil || len(n.links) != 2 {
				t.Fatal("deleted reused link with copied alias")
			}
			n.index--
			if !purge {
				n.fail = "netns delete fvpn"
				if _, err := Remove(t.Context(), env, false); err == nil || len(n.links) != 0 || !n.netns || !fileExists(l.previewFile()) {
					t.Fatal("lost ownership proof during partial removal")
				}
				n.fail = ""
			}
			if _, err := Remove(t.Context(), env, purge); err != nil {
				t.Fatal(err)
			}
			if len(n.links) != 0 || n.netns {
				t.Fatal("owned objects remain")
			}
			if _, err := os.Stat(l.previewFile()); !os.IsNotExist(err) {
				t.Fatal("stale receipt after removal")
			}
		})
	}
}

func TestPKG01_PreviewRefuseUncertainOwnership(t *testing.T) {
	env, n, j := previewFixture(t)
	l := env.Layout
	overrides := previewListings(t, env, n)
	id := previewID(t, env)
	refuse := func(t *testing.T) {
		t.Helper()
		if _, err := AdoptPreviewNetwork(t.Context(), env, id); err == nil {
			t.Fatal("accepted unsafe confirmation")
		}
		if _, err := os.Stat(l.previewFile()); !os.IsNotExist(err) {
			t.Fatal("started marking before completing checks")
		}
		if n.links["fvmb0"] != "" {
			t.Fatal("modified earlier link")
		}
	}
	const second = "-j -d link show dev fvup0"
	live, err := env.output(t.Context(), "ip", strings.Split(second, " ")...)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, cmd, out string }{
		{"wrong-kind", second, strings.Replace(string(live), "dummy", "veth", 1)},
		{"reused", second, strings.Replace(string(live), "02:00:00", "02:01:00", 1)},
		{"in-use", second, strings.Replace(string(live), "DOWN", "UP", 1)},
		{"master", second, strings.Replace(string(live), `"flags"`, `"master":"fvbridge","flags"`, 1)},
		{"address", "-j address show dev fvup0", `[{"ifindex":3,"ifname":"fvup0","addr_info":[{}]}]`},
		{"route", "-j -6 route show table all dev fvup0", "[{}]"},
		{"namespace-link", "-n fvpn -j -d link show", "[{},{}]"},
		{"namespace-task", "netns pids fvpn", "123"},
		{"namespace-table", "netns exec fvpn nft -j list ruleset", `{"nftables":[{"table":{}}]}`},
		{"bad-readback", "-n fvpn -j -4 route show table all", "null"},
	} {
		t.Run(tc.name, func(t *testing.T) { overrides[tc.cmd] = tc.out; defer delete(overrides, tc.cmd); refuse(t) })
	}
	for _, alias := range []string{"other", ownerComment} {
		n.loAlias = alias
		refuse(t)
		if n.loAlias != alias {
			t.Fatal("overwrote namespace alias")
		}
		n.loAlias = ""
		n.links["fvup0"] = alias
		refuse(t)
		if n.links["fvup0"] != alias {
			t.Fatal("overwrote link alias")
		}
		n.links["fvup0"] = ""
	}
	archive := filepath.Join(l.InstallDir, "journal-20060102T150405.000000000Z.json")
	savePreviewJournal(t, archive, j)
	refuse(t)
	mustRemove(t, archive)
	if err := os.Chmod(l.ownedFile(), 0o666); err != nil {
		t.Fatal(err)
	}
	refuse(t)
	if err := os.Chmod(l.ownedFile(), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{l.ownedFile(), l.installedFile(), l.journalFile(), l.agentConfig(), l.ProcBootID} {
		if err := os.Rename(p, p+".away"); err != nil {
			t.Fatal(err)
		}
		refuse(t)
		if err := os.Rename(p+".away", p); err != nil {
			t.Fatal(err)
		}
	}
	st := readOwned(l)
	st.CreatedLinks = []string{"fvother"}
	if err := st.saveRemaining(l); err != nil {
		t.Fatal(err)
	}
	refuse(t)
	st.CreatedLinks = []string{"fvmb0", "fvup0"}
	if err := st.saveRemaining(l); err != nil {
		t.Fatal(err)
	}
	for i, r := range j.Records {
		if r.Action != "link" {
			continue
		}
		j.Records[i].Confirmed = true
		savePreviewJournal(t, l.journalFile(), j)
		refuse(t)
		j.Records[i].Confirmed = false
		j.Records[i].Data = "fvother"
		savePreviewJournal(t, l.journalFile(), j)
		refuse(t)
		j.Records[i] = r
		break
	}
	savePreviewJournal(t, l.journalFile(), j)
	ns := filepath.Join(filepath.Dir(l.RunDir), "netns", "fvpn")
	if err := os.Link(ns, ns+".alias"); err != nil {
		t.Fatal(err)
	}
	refuse(t)
	mustRemove(t, ns+".alias")
	if err := os.MkdirAll(filepath.Join(filepath.Dir(l.EtcDir), "netns", "fvpn"), 0o700); err != nil {
		t.Fatal(err)
	}
	refuse(t)
	mustRemove(t, filepath.Join(filepath.Dir(l.EtcDir), "netns", "fvpn"))
	if err := os.Rename(ns, ns+".old"); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, ns, "TEST ONLY replacement")
	refuse(t)
}

func TestPKG01_PreviewLegacyRecordUpgrade(t *testing.T) {
	env, n, _ := previewFixture(t)
	l := env.Layout
	ctx := t.Context()
	if err := removeMarker(ctx, env); err != nil {
		t.Fatal(err)
	}
	// The first preview's ownership schema had no package field.
	const legacy = `{"created_table":true,"created_netns":true,"created_links":["fvmb0","fvup0"]}`
	mustWrite(t, l.ownedFile(), legacy)
	previewListings(t, env, n)
	id := previewID(t, env)
	n.fail = "-n fvpn link set dev lo alias " + ownerComment
	if _, err := AdoptPreviewNetwork(ctx, env, id); err == nil || n.loAlias != "" {
		t.Fatal("namespace failure was ignored")
	}
	fx := mustRelease(t, t.TempDir(), uuid.NewString(), "2")
	upgrade := func() error {
		_, err := Upgrade(ctx, env, fx.Manifest, fx.Artifact, fx.Trust)
		return err
	}
	if err := upgrade(); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("upgrade during interrupted adoption: %v", err)
	}
	if _, err := Install(ctx, env, mustReq(t, t.TempDir(), fx)); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("install during interrupted adoption: %v", err)
	}
	n.fail = ""
	if _, err := AdoptPreviewNetwork(ctx, env, id); err != nil {
		t.Fatal(err)
	}
	if raw, err := readRegular(l.ownedFile()); err != nil || string(raw) != legacy {
		t.Fatal("modified legacy record")
	}
	if err := upgrade(); err != nil {
		t.Fatal(err)
	}
	if st := readOwned(l); st.InstalledNetbird || !st.CreatedNetns || !st.CreatedMarkerTable || len(st.CreatedLinks) != 2 {
		t.Fatal("upgrade changed network or package ownership")
	}
	if _, err := Remove(ctx, env, true); err != nil {
		t.Fatal(err)
	}
	if len(n.links) != 0 || n.netns {
		t.Fatal("purge left adopted network state")
	}
}

func TestPKG01_PreviewRepairAfterReboot(t *testing.T) {
	for _, step := range []string{"purge", "rollback", "replay"} {
		t.Run(step, func(t *testing.T) {
			ctx := t.Context()
			env, n, _, req := previewInstallation(t)
			l := env.Layout
			previewListings(t, env, n)
			id := previewID(t, env)
			if _, err := AdoptPreviewNetwork(ctx, env, id); err != nil {
				t.Fatal(err)
			}
			mustWrite(t, l.ProcBootID, uuid.NewString())
			mustRemove(t, filepath.Join(filepath.Dir(l.RunDir), "netns", l.NetnsName))
			clear(n.links)
			n.netns = false
			n.index += 10
			if err := env.Services.Stop(ctx, UnitBaseline); err != nil {
				t.Fatal(err)
			}
			if step == "replay" {
				// Crash immediately after the first confirmed creation.
				j, err := openJournal(env)
				if err != nil {
					t.Fatal(err)
				}
				if err := ensureNetns(ctx, env, j); err != nil {
					t.Fatal(err)
				}
				if err := prepareJournal(env); err != nil || n.netns {
					t.Fatalf("confirmed namespace stranded on recovery: %v", err)
				}
			}
			if step == "rollback" {
				n.fail = "link add fvmb0 type dummy"
				_, err := Install(ctx, env, req)
				j, readErr := readInstallJournal(l)
				if err == nil || readErr != nil || j.Phase != "rolled_back" || n.netns {
					t.Fatalf("failed repair stranded confirmed namespace: phase=%s error=%v", j.Phase, err)
				}
				n.fail = ""
			}
			if _, err := Install(ctx, env, req); err != nil || !n.netns || len(n.links) != 2 {
				t.Fatalf("full repair failed: %v", err)
			}
			if _, err := Remove(ctx, env, true); err != nil || n.netns || len(n.links) != 0 {
				t.Fatalf("could not purge confirmed creations: %v", err)
			}
		})
	}
}

func TestPKG01_PreviewPartialRepairKeepsSurvivingBinding(t *testing.T) {
	ctx := t.Context()
	env, n, _, req := previewInstallation(t)
	override := previewListings(t, env, n)
	if _, err := AdoptPreviewNetwork(ctx, env, previewID(t, env)); err != nil {
		t.Fatal(err)
	}
	delete(n.links, "fvup0")
	// A new address on just the re-created device, with a reused index.
	const show = "-j -d link show dev fvup0"
	next := env.Command
	env.Command = func(ctx context.Context, cmd string, args ...string) ([]byte, error) {
		out, err := next(ctx, cmd, args...)
		if cmd == "ip" && strings.Join(args, " ") == show {
			return []byte(strings.Replace(string(out), "02:00:00", "02:01:00", 1)), err
		}
		return out, err
	}
	if err := env.Services.Stop(ctx, UnitBaseline); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(ctx, env, req); err != nil {
		t.Fatal(err)
	}
	const kept = "-j -d link show dev fvmb0"
	raw, err := env.output(ctx, "ip", strings.Fields(kept)...)
	if err != nil {
		t.Fatal(err)
	}
	override[kept] = strings.Replace(string(raw), "02:00:00", "02:02:00", 1)
	if _, err := Remove(ctx, env, false); err == nil || len(n.links) != 1 || n.links["fvmb0"] != ownerComment || !n.netns {
		t.Fatalf("expected only the proven creation to be removed: links=%v error=%v", n.links, err)
	}
	delete(override, kept)
	if _, err := Remove(ctx, env, true); err != nil {
		t.Fatal(err)
	}
}

func TestPKG01_PreviewMissingReceipt(t *testing.T) {
	env, n, _ := previewFixture(t)
	l := env.Layout
	previewListings(t, env, n)
	if _, err := AdoptPreviewNetwork(t.Context(), env, previewID(t, env)); err != nil {
		t.Fatal(err)
	}
	// Only the rotated install journal still records the original creation.
	if err := reconcileMarker(t.Context(), env); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(l.previewFile(), l.previewFile()+".saved"); err != nil {
		t.Fatal(err)
	}
	n.index++
	if _, err := Remove(t.Context(), env, true); err == nil || len(n.links) != 2 || !n.netns || !identityPresent(l) {
		t.Fatalf("lost receipt allowed deletion by copied alias: %v", err)
	}
	// A partial restore from before adoption may omit both new files.
	// Retained unconfirmed journal history still cannot authorize deletion.
	mustRemove(t, l.previewIDFile())
	if _, err := Remove(t.Context(), env, true); err == nil || len(n.links) != 2 || !n.netns || !identityPresent(l) {
		t.Fatalf("preview history alone allowed deletion by copied alias: %v", err)
	}
	n.index--
	if err := os.Rename(l.previewFile()+".saved", l.previewFile()); err != nil {
		t.Fatal(err)
	}
	if _, err := Remove(t.Context(), env, true); err != nil {
		t.Fatal(err)
	}
}

func TestPKG01_PreviewMissingReceiptAfterRepair(t *testing.T) {
	for _, loss := range []string{"intact", "receipt only", "both files"} {
		t.Run(loss, func(t *testing.T) {
			ctx := t.Context()
			env, n, _, req := previewInstallation(t)
			l := env.Layout
			override := previewListings(t, env, n)
			if _, err := AdoptPreviewNetwork(ctx, env, previewID(t, env)); err != nil {
				t.Fatal(err)
			}
			delete(n.links, "fvup0")
			if err := env.Services.Stop(ctx, UnitBaseline); err != nil {
				t.Fatal(err)
			}
			if _, err := Install(ctx, env, req); err != nil {
				t.Fatal(err)
			}
			var intent, confirmed bool
			ok := checkPreviewJournals(l, func(records []Record) bool {
				for _, r := range records {
					if r.Action == "link" && r.Path == "fvup0" && !r.Undone {
						intent = intent || !r.Confirmed
						confirmed = confirmed || r.Confirmed
					}
				}
				return true
			})
			if !ok || !intent || !confirmed {
				t.Fatal("fixture needs both the original preview and a confirmed repair")
			}
			if loss != "intact" {
				if err := os.Rename(l.previewFile(), l.previewFile()+".saved"); err != nil {
					t.Fatal(err)
				}
			}
			if loss == "both files" {
				mustRemove(t, l.previewIDFile())
			}
			// Only the repaired name now denotes a stable foreign dummy.
			// Both inspections see the same copied alias, new index and MAC.
			const link = "-j -d link show dev fvup0"
			const addr = "-j address show dev fvup0"
			n.index += 100
			for _, query := range []string{link, addr} {
				raw, err := env.output(ctx, "ip", strings.Fields(query)...)
				if err != nil {
					t.Fatal(err)
				}
				override[query] = string(raw)
			}
			n.index -= 100
			if _, err := Remove(ctx, env, true); err == nil || n.links["fvup0"] != ownerComment ||
				n.links["fvmb0"] != ownerComment || !n.netns || !identityPresent(l) {
				t.Fatalf("lost a network object or identity: links=%v namespace=%v err=%v", n.links, n.netns, err)
			}
			delete(override, link)
			delete(override, addr)
			if loss != "intact" {
				if err := os.Rename(l.previewFile()+".saved", l.previewFile()); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := Remove(ctx, env, true); err != nil {
				t.Fatalf("matching restored evidence did not permit cleanup: %v", err)
			}
		})
	}
}

func TestPKG01_PreviewHistoryAllowsRollbackOfNewCreation(t *testing.T) {
	// Before any adoption the old objects can also disappear on reboot.
	// Old intent alone must not prevent undo of this run's proven add.
	env, n, _ := previewFixture(t)
	l := env.Layout
	mustRemove(t, filepath.Join(filepath.Dir(l.RunDir), "netns", l.NetnsName))
	n.netns = false
	j, err := openJournal(env)
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureNetns(t.Context(), env, j); err != nil {
		t.Fatal(err)
	}
	if err := prepareJournal(env); err != nil || n.netns || len(n.links) != 2 {
		t.Fatalf("failed to undo just the confirmed creation: %v", err)
	}
}

func TestPKG01_PreviewRepairRollbackWithoutReceipts(t *testing.T) {
	ctx := t.Context()
	env, n, _ := previewFixture(t)
	l := env.Layout
	override := previewListings(t, env, n)
	if _, err := AdoptPreviewNetwork(ctx, env, previewID(t, env)); err != nil {
		t.Fatal(err)
	}
	delete(n.links, "fvup0")
	j, err := openJournal(env)
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureLink(ctx, env, j, "fvup0"); err != nil {
		t.Fatal(err)
	}
	// Crash after confirmation, before writeOwned. Only the active
	// journal can identify this creation. Even a reused index must match.
	mustRemove(t, l.previewFile())
	mustRemove(t, l.previewIDFile())
	const show = "-j -d link show dev fvup0"
	raw, err := env.output(ctx, "ip", strings.Fields(show)...)
	if err != nil {
		t.Fatal(err)
	}
	override[show] = strings.Replace(string(raw), "02:00:00", "02:01:00", 1)
	if err := prepareJournal(env); err == nil || len(n.links) != 2 || !n.netns {
		t.Fatalf("rollback removed a foreign replacement: %v", err)
	}
	delete(override, show)
	if err := prepareJournal(env); err != nil || len(n.links) != 1 || n.links["fvmb0"] != ownerComment || !n.netns {
		t.Fatalf("rollback did not remove just its own creation: %v", err)
	}
}

func TestENR03_ImageRequiresFinishedPreview(t *testing.T) {
	env, n, _ := previewFixture(t)
	l := env.Layout
	previewListings(t, env, n)
	id := previewID(t, env)
	n.fail = "-n fvpn link set dev lo alias " + ownerComment
	if _, err := AdoptPreviewNetwork(t.Context(), env, id); err == nil {
		t.Fatal("expected interrupted marking")
	}
	receipt, node := hashFile(t, l.previewFile()), hashFile(t, l.nodeFile())
	if _, err := ImagePrepare(t.Context(), env, true); err == nil || !strings.Contains(err.Error(), "incomplete") || !unitActive(t, env.Services, UnitAgent) || hashFile(t, l.nodeFile()) != node || hashFile(t, l.previewFile()) != receipt {
		t.Fatalf("prepared an image with pending marking: %v", err)
	}
	n.fail = ""
	boot := readTrim(t, l.ProcBootID)
	mustWrite(t, l.ProcBootID, uuid.NewString())
	if _, err := AdoptPreviewNetwork(t.Context(), env, id); err == nil || n.loAlias != "" {
		t.Fatal("resumed a pending review on a new boot")
	}
	mustWrite(t, l.ProcBootID, boot)
	if _, err := AdoptPreviewNetwork(t.Context(), env, id); err != nil {
		t.Fatal(err)
	}
	if _, err := ImagePrepare(t.Context(), env, true); err != nil {
		t.Fatal(err)
	}
}
