package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/enforce"
	"github.com/TED-H-com/Freedom-VPN/node/internal/nodelock"
	"github.com/TED-H-com/Freedom-VPN/node/watchdog"
)

// Exercise the actual ApplyBaseline and VerifyBaseline code at the command
// boundary. The executor substitutes only for the kernel tools.
const dropListing = `{"nftables":[
 {"table":{"family":"inet","name":"fvpn"}},
 {"set":{"family":"inet","table":"fvpn","name":"allowed_v4","flags":["timeout"]}},
 {"chain":{"family":"inet","table":"fvpn","name":"forward","type":"filter","hook":"forward","prio":-150,"policy":"drop"}},
 {"rule":{"family":"inet","table":"fvpn","chain":"forward","comment":"fvpn_generation=0 fvpn_baseline=1 fvpn_metering=forward_admission_v1","expr":[{"match":{"left":"never","right":"never"}}]}},
 {"rule":{"family":"inet","table":"fvpn","chain":"forward","expr":[{"match":{"left":{"meta":{"key":"iifname"}},"right":"fv-fh"}},{"drop":null}]}},
 {"chain":{"family":"inet","table":"fvpn","name":"input","type":"filter","hook":"input","prio":-150,"policy":"accept"}},
 {"rule":{"family":"inet","table":"fvpn","chain":"input","expr":[{"match":{"left":{"meta":{"key":"iifname"}},"right":"fv-fh"}},{"drop":null}]}},
 {"chain":{"family":"inet","table":"fvpn","name":"output","type":"filter","hook":"output","prio":-150,"policy":"accept"}}
]}`

const emptyTable = `{"nftables":[{"table":{"family":"inet","name":"fvpn"}}]}`

type bootKernel struct {
	t              *testing.T
	listing, after string
	writes, reads  int
	failWrite      bool
}

func (k *bootKernel) Output(_ context.Context, name string, args ...string) ([]byte, error) {
	switch name + " " + strings.Join(args, " ") {
	case "nft -j list ruleset":
		k.reads++
		return []byte(k.listing), nil
	case "nft -j list table inet fvpn":
		if k.listing == "" {
			return nil, &enforce.CmdError{Cmd: "nft", Err: errors.New("No such file or directory")}
		}
		return []byte(k.listing), nil
	case "tc -j qdisc show dev fv-fh":
		return nil, errors.New("TEST ONLY absent link at boot")
	}
	k.t.Fatalf("unexpected command %s %v", name, args)
	return nil, nil
}

func (k *bootKernel) NftBatch(_ context.Context, script string) error {
	k.writes++
	if !strings.Contains(script, "policy drop;") || !strings.Contains(script, "fvpn_baseline=1") {
		k.t.Fatal("missing baseline batch")
	}
	if k.failWrite {
		return errors.New("TEST ONLY private diagnostic")
	}
	k.listing = k.after
	return nil
}

func (k *bootKernel) TCBatch(context.Context, string) error {
	k.t.Fatal("unexpected traffic control write")
	return nil
}

func (k *bootKernel) LookPath(string) (string, error) {
	k.t.Fatal("unexpected executable lookup")
	return "", nil
}

func (r *cmdRig) gate(t *testing.T, k *bootKernel, cmd string, want int) {
	t.Helper()
	var out, stderr bytes.Buffer
	code := command(t.Context(), cmd, []string{"-config", r.config}, &out, &stderr, deps{
		executor: k, mono: func() (time.Duration, error) { return testNow, nil },
	})
	if code != want || out.Len() != 0 || (code == 0) != (stderr.Len() == 0) || strings.Contains(stderr.String(), "private diagnostic") {
		t.Fatalf("%s exit %d, want %d, stdout %q, stderr %q", cmd, code, want, &out, &stderr)
	}
}

func TestISO02_BootRequiresKernelReadback(t *testing.T) {
	for _, tc := range []struct {
		name, after string
		fail        bool
		want        int
	}{
		{"verified", dropListing, false, 0},
		{"failed transaction", dropListing, true, 1},
		{"empty table", emptyTable, false, 1},
		{"not drop", strings.Replace(dropListing, `"policy":"drop"`, `"policy":"accept"`, 1), false, 1},
		{"wrong ingress", strings.ReplaceAll(dropListing, "fv-fh", "fv-other"), false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newCmdRig(t)
			k := &bootKernel{t: t, after: tc.after, failWrite: tc.fail}
			r.gate(t, k, "boot-baseline", tc.want)
			if k.writes != 1 || (!tc.fail && k.reads != 2) {
				t.Fatalf("writes=%d reads=%d", k.writes, k.reads)
			}
		})
	}
}

func TestAT25_BootContentionAndNetbirdRestart(t *testing.T) {
	r := newCmdRig(t)
	lock, err := nodelock.TryAcquire(r.lock)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	k := &bootKernel{t: t}
	r.gate(t, k, "boot-baseline", 1)
	r.gate(t, k, "verify-enforcement", 1)
	k.listing = dropListing
	// Recovery holds the writer lock when it needs the tunnel for health.
	r.gate(t, k, "verify-enforcement", 0)
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	r.gate(t, k, "boot-baseline", 0)
	k.listing = emptyTable
	r.beat(t, time.Second, nil)
	// Even a fresh serving receipt and an existing table are insufficient.
	r.gate(t, k, "verify-enforcement", 1)
	r.gate(t, k, "boot-baseline", 1)
	r.beat(t, time.Second, func(b *watchdog.Beat) {
		b.Reason, b.Serving, b.BaselineOK = watchdog.AdoptionPending, false, false
	})
	r.gate(t, k, "boot-baseline", 1)
	r.beat(t, time.Minute, nil)
	r.gate(t, k, "verify-enforcement", 1)
	if k.writes != 0 {
		t.Fatalf("restart attempted %d writes", k.writes)
	}
}
