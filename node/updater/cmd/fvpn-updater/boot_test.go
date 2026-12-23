package main

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/internal/updatejournal"
)

func TestAT25_BootRecoveryUnit(t *testing.T) {
	lay, cfg, tree, _, _ := seedCLIInputs(t)
	raw, err := os.ReadFile(filepath.Join(tree, "lib/systemd/fvpn-updater-recover.service"))
	if err != nil {
		t.Fatal(err)
	}
	unit := string(raw)
	for _, line := range []string{
		"Type=notify", "Before=fvpn-agent.service fvpn-watchdog.service fvpn-updater.service",
		"TimeoutStartSec=90s", "RemainAfterExit=yes", "SuccessExitStatus=0 2",
		"ExecStart=/opt/vpn-node/current/fvpn-updater recover -boot -config /etc/vpn-node/updater.json",
	} {
		if !strings.Contains(unit, "\n"+line+"\n") {
			t.Fatalf("missing %q in packaged unit", line)
		}
	}

	// Use a short relative path to stay within the Unix socket path limit.
	t.Chdir(t.TempDir())
	sock, err := net.ListenPacket("unixgram", "notify")
	if err != nil {
		t.Fatal(err)
	}
	defer sock.Close()
	t.Setenv("NOTIFY_SOCKET", "notify")
	args := []string{"recover", "-boot", "-config", cfg}
	for _, want := range []int{0, 2} {
		if want == 2 {
			j, err := updatejournal.Open(lay.Journal, updatejournal.Options{})
			if err != nil {
				t.Fatal(err)
			}
			defer j.Close()
			if err := j.SetGate(t.Context(), updatejournal.GateRecord{ForwardingBlocked: true, TerminalOutcome: updatejournal.OutcomeRecoveryRequired}); err != nil {
				t.Fatal(err)
			}
		}
		var out, stderr bytes.Buffer
		if code := run(args, &out, &stderr); code != want {
			t.Fatalf("boot recover exit %d, want %d: %s", code, want, &stderr)
		}
		if err := sock.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			t.Fatal(err)
		}
		var b [64]byte
		n, _, err := sock.ReadFrom(b[:])
		if err != nil || string(b[:n]) != "READY=1" {
			t.Fatalf("readiness %q: %v", b[:n], err)
		}
	}
	t.Setenv("NOTIFY_SOCKET", "")
	var out, stderr bytes.Buffer
	if code := run(args, &out, &stderr); code != 1 || !strings.Contains(stderr.String(), "NOTIFY_SOCKET") {
		t.Fatalf("boot without manager exit %d: %s", code, &stderr)
	}
	if code := run([]string{"recover", "-config", cfg}, &out, &stderr); code != 2 {
		t.Fatalf("agent recovery unexpectedly required systemd: %d, %s", code, &stderr)
	}
}
