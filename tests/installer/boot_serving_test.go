//go:build installer

package installertest

import (
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/enforce"
)

// The PID 1 container has no external network. The management/relay answer
// is a fixture. The NetBird daemon and socket, TCP probe, signed grant,
// agent, WAL, heartbeat, nft, tc and service sandbox are all real.
func TestAT25_SystemdServingNetbirdRestart(t *testing.T) {
	for _, fault := range []string{"tc", "lost-member"} {
		t.Run(fault, func(t *testing.T) {
			c := "fvpn-w5-node-installer-serving-" + fault
			startSystemd(t, c)
			stage(t, c)
			// Pre-existing lab links are outside installer ownership. Exercise
			// both the denied path and the per-device resolver counter.
			mustExec(t, c, "sh", "-ec", `
ip netns add fvtest
ip link add fvmb0 type veth peer name fvpeer0
ip link set fvpeer0 netns fvtest
ip addr add 100.64.1.254/24 dev fvmb0
ip link set fvmb0 up
ip -n fvtest addr add 100.64.1.1/24 dev fvpeer0
ip -n fvtest link set fvpeer0 up
ip -n fvtest route add 198.51.100.0/24 via 100.64.1.254
ip link add fvup0 type dummy
ip addr add 192.0.2.1/24 dev fvup0
ip link set fvup0 up
ip route add 198.51.100.0/24 dev fvup0
`)
			url, ca, bundle := startControl(t, c, "--serving-health")
			writeStdin(t, c, "/run/w5-token", token1+"\n", "0600")
			r, out, code := doInstall(t, c, relIn("1", rel1.ReleaseID), url, ca, bundle, "/run/w5-token", "--desired-trust", bundle)
			if code != 0 {
				t.Fatalf("install failed with exit %d", code)
			}
			assertBaseline(t, r.Baseline, out)
			mustExec(t, c, "systemctl", "stop", "fvpn-updater.timer", "fvpn-updater.service", "fvpn-watchdog")
			enableFixtureProbe(t, c)
			// Pause after a fresh serving heartbeat. Keep the agent and its WAL
			// open, but exclude a concurrent refresh or repair from this proof.
			agent := mainPID(t, c, "fvpn-agent")
			mustExec(t, c, "timeout", "100", "sh", "-ec", `
until grep -qx 'serving 1' /run/vpn-node/heartbeat; do sleep 0.1; done
kill -STOP "$1"
until grep -q '^State:.*T (stopped)' /proc/"$1"/status; do sleep 0.02; done
`, "sh", agent)
			paused := true
			defer func() {
				if paused {
					_, _ = dexec(t, c, "kill", "-CONT", agent)
				}
			}()
			mustExec(t, c, "sh", "-ec", `
test -s /var/lib/vpn-node/state/agent.db-wal
test -s /var/lib/vpn-node/state/agent.db-shm
grep -qx 'generation 1' /run/vpn-node/heartbeat
grep -qx 'serving 1' /run/vpn-node/heartbeat
test "$(cat /proc/sys/net/ipv4/ip_forward)" = 1
ip netns exec fvtest bash -ec 'printf x >/dev/udp/198.51.100.1/4567; printf x >/dev/udp/198.51.100.53/53'
timeout 3 sh -ec 'until nft list counter inet fvpn ctdeny | grep -Eq "packets [1-9]"; do sleep 0.05; done'
`)
			activation := func() string {
				return strings.TrimSpace(mustExec(t, c, "sh", "-ec", `
systemctl is-active --quiet fvpn-baseline
test "$(systemctl show -p Result --value fvpn-baseline)" = success
systemctl show -p ActiveEnterTimestampMonotonic --value fvpn-baseline
`))
			}
			started := activation()
			pid := daemonReady(t, c)
			// Let the timed element decay beyond nft's precision before sampling.
			time.Sleep(250 * time.Millisecond)
			before := servingSnapshot(t, c)
			mustExec(t, c, "systemctl", "restart", "fvpn-netbird")
			next := daemonReady(t, c)
			after := servingSnapshot(t, c)
			if pid == next || started == "" || started == "0" || activation() != started || agent != mainPID(t, c, "fvpn-agent") {
				t.Fatal("daemon did not restart independently with the original active baseline")
			}
			before.assertRetained(t, after)
			t.Logf("AT25 PID %s -> %s, daemon status RPC recovered, same active baseline %s, WAL-backed serving check passed, member expiry %v -> %v, denied and resolver packets %d/%d, links %s", pid, next, started, before.ttl, after.ttl, after.packets, after.resolver, after.links)

			// An explicit stop makes the interval without a daemon observable.
			mustExec(t, c, "systemctl", "stop", "fvpn-netbird")
			mustExec(t, c, "test", "!", "-S", "/run/fvpn-netbird/netbird.sock")
			stopped := servingSnapshot(t, c)
			after.assertRetained(t, stopped)
			t.Log("AT25 retained both interface indices, HTB classes and fq_codel leaves while stopped")
			const verify = "/opt/vpn-node/fvpn-boot-watchdog verify-enforcement -config /etc/vpn-node/agent.json"
			mustExec(t, c, "sh", "-ec", verify)
			if fault == "tc" {
				mustExec(t, c, "tc", "qdisc", "del", "dev", "fvup0", "root")
			} else {
				// Model a daemon that tears its member interface down on exit.
				mustExec(t, c, "ip", "link", "delete", "dev", "fvmb0")
			}
			mustExec(t, c, "sh", "-ec", `
systemctl reset-failed fvpn-netbird
if `+verify+`; then exit 1; fi
if systemctl start fvpn-netbird; then exit 1; fi
systemctl show -p ExecStartPre --value fvpn-netbird | grep -Eq "verify-enforcement .*status=1"
systemctl stop fvpn-netbird
test "$(systemctl show -p MainPID --value fvpn-netbird)" = 0
test ! -S /run/fvpn-netbird/netbird.sock
`)
			if activation() != started || servingTable(t, c) != before.table {
				t.Fatal("refused start replaced the serving table or re-ran the baseline")
			}
			// Refusal must be while the same serving heartbeat is still fresh.
			mustExec(t, c, "sh", "-ec", `
grep -qx 'serving 1' /run/vpn-node/heartbeat
awk 'NR==FNR {now=$1;next} $1=="mono_ns" && now-$2/1e9>=0 && now-$2/1e9<30 {ok=1} END {exit !ok}' /proc/uptime /run/vpn-node/heartbeat
`)
			mustExec(t, c, "kill", "-CONT", agent)
			paused = false
			mustExec(t, c, "systemctl", "stop", "fvpn-agent")
			mustExec(t, c, "sh", "-ec", `
rm -f /run/vpn-node/heartbeat
systemctl reset-failed fvpn-netbird
systemctl restart fvpn-baseline
systemctl start fvpn-netbird
`)
			recovered := daemonReady(t, c)
			model := enforce.Model{Datapath: enforce.Datapath{MemberIngress: "fvmb0", Uplink: "fvup0", SNAT: netip.MustParseAddr("192.0.2.1")}}
			raw := mustExec(t, c, "nft", "-j", "list", "ruleset")
			if activation() == started || enforce.VerifyBaseline([]byte(raw), model) != nil {
				t.Fatal("recovery lacks a fresh, verified drop baseline")
			}
			t.Logf("AT25 %s denied startup with no valid drop baseline, daemon PID %s recovered under verified drops", fault, recovered)
		})
	}
}

func mainPID(t *testing.T, c, service string) string {
	t.Helper()
	pid := strings.TrimSpace(mustExec(t, c, "systemctl", "show", "-p", "MainPID", "--value", service))
	if pid == "" || pid == "0" {
		t.Fatalf("missing %s PID", service)
	}
	return pid
}

func daemonReady(t *testing.T, c string) string {
	t.Helper()
	mustExec(t, c, "timeout", "10", "sh", "-ec", `
until test -S /run/fvpn-netbird/netbird.sock && /usr/lib/fvpn-tests/netbird status --daemon-addr unix:///run/fvpn-netbird/netbird.sock >/dev/null 2>&1; do sleep 0.1; done
systemctl is-active --quiet fvpn-netbird
systemctl show -p ExecStartPre --value fvpn-netbird | grep -Eq '/opt/vpn-node/fvpn-boot-watchdog verify-enforcement .*status=0'
`)
	return mainPID(t, c, "fvpn-netbird")
}

type servingRead struct {
	table, links, tc  string
	packets, resolver uint64
	ttl               time.Duration
	start, end        time.Time
}

// Keep handles, generation, original timeout and every counter in the
// comparison. Only expires changes while the agent is paused.
func servingTable(t *testing.T, c string) string {
	t.Helper()
	raw := mustExec(t, c, "nft", "-a", "-j", "list", "table", "inet", "fvpn")
	if !strings.Contains(raw, `"handle"`) || !strings.Contains(raw, "fvpn_generation=1 ") {
		t.Fatal("missing serving handles or generation")
	}
	return regexp.MustCompile(`"expires"\s*:\s*[0-9]+`).ReplaceAllString(raw, `"expires":0`)
}

func servingSnapshot(t *testing.T, c string) servingRead {
	t.Helper()
	var r servingRead
	r.start = time.Now()
	precision := mustExec(t, c, "nft", "list", "set", "inet", "fvpn", "allowed_v4")
	r.end = time.Now()
	m := regexp.MustCompile(`100\.64\.1\.1 timeout \S+ expires (\w+)`).FindStringSubmatch(precision)
	if len(m) != 2 {
		t.Fatal("missing bounded member expiry")
	}
	ttl, err := time.ParseDuration(m[1])
	if err != nil || ttl <= 0 {
		t.Fatal("invalid expiry")
	}
	r.ttl = ttl
	r.table = servingTable(t, c)
	raw := mustExec(t, c, "nft", "-j", "list", "ruleset")
	rs, err := enforce.ParseRuleset([]byte(raw))
	if err != nil || len(rs.Elements["allowed_v4"]) != 1 || rs.Counters["ctdeny"].Packets == 0 {
		t.Fatal("missing live member or counter")
	}
	r.packets = rs.Counters["ctdeny"].Packets
	for name, counter := range rs.Counters {
		if strings.HasPrefix(name, "nu_") {
			r.resolver += counter.Packets
		}
	}
	if r.resolver == 0 {
		t.Fatal("no admitted member resolver packet")
	}
	model := enforce.Model{Datapath: enforce.Datapath{MemberIngress: "fvmb0", Uplink: "fvup0", SNAT: netip.MustParseAddr("192.0.2.1")}}
	if enforce.VerifyBaseline([]byte(raw), model) == nil {
		t.Fatal("a valid drop baseline could mask the serving check")
	}
	for _, dev := range []string{"fvmb0", "fvup0"} {
		link := strings.TrimSpace(mustExec(t, c, "ip", "-o", "link", "show", "dev", dev))
		index, _, ok := strings.Cut(link, ":")
		if !ok || !strings.Contains(link, "UP") {
			t.Fatalf("%s not up", dev)
		}
		r.links += fmt.Sprintf("%s=%s ", dev, index)
		q := mustExec(t, c, "tc", "-j", "qdisc", "show", "dev", dev)
		classes := mustExec(t, c, "tc", "-j", "class", "show", "dev", dev)
		if !strings.Contains(q, "htb") || !strings.Contains(q, "fq_codel") || !strings.Contains(classes, "htb") {
			t.Fatalf("missing shaping on %s", dev)
		}
		r.tc += q + classes
	}
	return r
}

func (r servingRead) assertRetained(t *testing.T, after servingRead) {
	t.Helper()
	if r.table != after.table || r.packets != after.packets || r.resolver != after.resolver || r.links != after.links || r.tc != after.tc {
		t.Fatal("nft handles, rules, counters, interface or tc state changed")
	}
	// Bound the absolute expiry by the intervals of the two kernel reads.
	// Use the production deadline quantum (D-104).
	if after.ttl >= r.ttl || after.start.Add(after.ttl).After(r.end.Add(r.ttl+enforce.DeadlineGranularity)) || after.end.Add(after.ttl+enforce.DeadlineGranularity).Before(r.start.Add(r.ttl)) {
		t.Fatal("member expiration moved across restart")
	}
}
