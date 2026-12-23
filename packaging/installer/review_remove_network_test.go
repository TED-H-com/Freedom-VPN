package installer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Convenience for assertions in the forwarding and removal tests.
func readOwned(l Layout) ownedState {
	st, err := loadOwned(l)
	if err != nil {
		panic(err)
	}
	return st
}

// Simulate names being reused independently of the installer's ownership file.
type removalNetwork struct {
	links   map[string]string
	index   int
	netns   bool
	loAlias string
	fail    string
	ignore  string
}

func networkStandIn(t *testing.T) (*Env, *removalNetwork) {
	t.Helper()
	net := newRemovalNetwork()
	return baseEnvWithNetwork(t, t.TempDir(), net), net
}

func newRemovalNetwork() *removalNetwork {
	return &removalNetwork{links: map[string]string{}, index: 2}
}

func ipAliasField(alias string) string {
	if alias == "" {
		return ""
	}
	return fmt.Sprintf(`,"ifalias":%q`, alias)
}

func (net *removalNetwork) command(t *testing.T, l Layout, args []string) ([]byte, error) {
	line := strings.Join(args, " ")
	switch line {
	case net.fail:
		return nil, errors.New("TEST ONLY network command failed")
	case net.ignore:
		return nil, nil
	case "netns list":
		if net.netns {
			return []byte("fvpn (id: 0)\n"), nil
		}
	case "netns add fvpn":
		net.netns = true
		net.loAlias = ""
		path := filepath.Join(filepath.Dir(l.RunDir), "netns", "fvpn")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		mustWrite(t, path, "TEST ONLY namespace")
	case "netns delete fvpn":
		net.netns = false
		net.loAlias = ""
	case "-n fvpn link set dev lo alias " + ownerComment:
		net.loAlias = ownerComment
	case "-n fvpn -j -d link show dev lo":
		return fmt.Appendf(nil, `[{"ifindex":1,"ifname":"lo"%s}]`, ipAliasField(net.loAlias)), nil
	case "link add fvmb0 type dummy", "link add fvup0 type dummy",
		"link add fvmb0 alias " + ownerComment + " type dummy", "link add fvup0 alias " + ownerComment + " type dummy":
		// Ubuntu 24.04 accepts an alias on add but leaves the dummy unmarked.
		net.links[args[2]] = ""
	case "link set dev fvmb0 alias " + ownerComment, "link set dev fvup0 alias " + ownerComment:
		if _, present := net.links[args[3]]; !present {
			return nil, errors.New("TEST ONLY missing link")
		}
		net.links[args[3]] = ownerComment
	case "-o link show type dummy", "-o link show":
		var out []byte
		for link := range net.links {
			out = fmt.Appendf(out, "2: %s: <BROADCAST> mtu 1500\n", link)
		}
		return out, nil
	case "-j -d link show dev fvmb0", "-j -d link show dev fvup0":
		link := args[5]
		alias, present := net.links[link]
		if !present {
			return nil, errors.New("TEST ONLY missing link")
		}
		return fmt.Appendf(nil, `[{"ifindex":%d,"ifname":%q%s,"linkinfo":{"info_kind":"dummy"}}]`, net.index, link, ipAliasField(alias)), nil
	case "link delete fvmb0", "link delete fvup0":
		delete(net.links, args[2])
	default:
		t.Fatalf("unexpected ip command: %s", line)
	}
	return nil, nil
}

func removalFixture(t *testing.T) (*Env, *removalNetwork) {
	t.Helper()
	env, net := networkStandIn(t)
	l := env.Layout
	j, err := openJournal(env)
	if err != nil {
		t.Fatal(err)
	}
	if err := initIsolation(t.Context(), env, j, "fvmb0", "fvup0"); err != nil {
		t.Fatal(err)
	}
	if err := enableForwarding(j, l); err != nil {
		t.Fatal(err)
	}
	if err := writeOwned(env, j); err != nil {
		t.Fatal(err)
	}
	if err := j.Finish(); err != nil {
		t.Fatal(err)
	}
	if err := writeFakeIdentity(l); err != nil {
		t.Fatal(err)
	}
	return env, net
}

func TestPKG01_RemoveThenReuseAndPurge(t *testing.T) {
	env, net := removalFixture(t)
	l := env.Layout
	if _, err := Remove(t.Context(), env, false); err != nil {
		t.Fatal(err)
	}
	if len(net.links) != 0 || net.netns || readTrim(t, l.ProcIPForward) != "0" || fileExists(l.sysctlFile()) {
		t.Fatal("initial removal left owned objects")
	}
	if st := readOwned(l); len(st.CreatedLinks) != 0 || st.CreatedNetns || st.CreatedMarkerTable || st.CreatedSysctlFile || st.EnabledIPForward {
		t.Errorf("removal retained claims: %+v", st)
	}
	net.links["fvmb0"] = "replacement"
	net.netns, net.loAlias = true, "replacement"
	writeHostFile(t, l.ProcIPForward, "1\n")
	writeHostFile(t, l.sysctlFile(), forwardingConf)
	if _, err := Remove(t.Context(), env, true); err != nil {
		t.Fatal(err)
	}
	if net.links["fvmb0"] != "replacement" || !net.netns || !forwardingOn(l) {
		t.Fatal("purge undid another workload's network configuration")
	}
}

func TestPKG01_NetworkCleanupRetry(t *testing.T) {
	for _, stage := range []string{"link", "namespace", "link query", "namespace query", "false success", "drop-in", "forwarding"} {
		t.Run(stage, func(t *testing.T) {
			env, net := removalFixture(t)
			l := env.Layout
			switch stage {
			case "link":
				net.fail = "link delete fvmb0"
			case "namespace":
				net.fail = "netns delete fvpn"
			case "link query":
				net.fail = "-o link show type dummy"
			case "namespace query":
				net.fail = "netns list"
			case "false success":
				net.ignore = "link delete fvmb0"
			case "drop-in":
				blockWithDir(t, l.sysctlFile())
			case "forwarding":
				blockWithDir(t, l.ProcIPForward)
			}
			if _, err := Remove(t.Context(), env, true); err == nil || !identityPresent(l) || !fileExists(l.ownedFile()) {
				t.Fatalf("purge discarded retry state after %s failure: %v", stage, err)
			}
			st := readOwned(l)
			if st.CreatedMarkerTable || st.CreatedNetns != net.netns || len(st.CreatedLinks) != len(net.links) ||
				st.CreatedSysctlFile != fileExists(l.sysctlFile()) || !st.EnabledIPForward {
				t.Fatalf("wrong remaining claims after %s: %+v", stage, st)
			}
			net.fail, net.ignore = "", ""
			if stage == "forwarding" {
				restoreControlFile(t, l.ProcIPForward, "1\n")
			}
			if stage == "drop-in" {
				restoreControlFile(t, l.sysctlFile(), forwardingConf)
			}
			if _, err := Remove(t.Context(), env, true); err != nil {
				t.Fatalf("retry: %v", err)
			}
			if len(net.links) != 0 || net.netns || readTrim(t, l.ProcIPForward) != "0" || fileExists(l.sysctlFile()) || identityPresent(l) {
				t.Fatal("retry left cleanup unfinished")
			}
		})
	}
}

func restoreControlFile(t *testing.T, path, value string) {
	t.Helper()
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	writeHostFile(t, path, value)
}

func TestPKG01_LiveOwnershipRequired(t *testing.T) {
	for _, kind := range []string{"link", "namespace"} {
		t.Run(kind, func(t *testing.T) {
			env, net := removalFixture(t)
			if kind == "link" {
				net.links["fvmb0"] = "replacement"
			} else {
				net.loAlias = "replacement"
			}
			if _, err := Remove(t.Context(), env, true); err == nil || !identityPresent(env.Layout) {
				t.Fatal("purge accepted an unverified owner")
			}
			if kind == "link" && net.links["fvmb0"] != "replacement" || kind == "namespace" && !net.netns {
				t.Fatal("removed a replacement object")
			}
			// The operator moved the unrecognized object out of the way.
			delete(net.links, "fvmb0")
			net.netns = false
			if _, err := Remove(t.Context(), env, true); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPKG01_RefuseDamagedOwnershipRecord(t *testing.T) {
	env, _ := removalFixture(t)
	l := env.Layout
	key := filepath.Join(l.IdentityDir, "key.pem")
	if err := os.WriteFile(l.ownedFile(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Remove(t.Context(), env, true); err == nil || !fileExists(key) || !forwardingOn(l) {
		t.Fatal("purge treated damaged ownership records as an empty set")
	}
}
