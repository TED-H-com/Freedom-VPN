package main

import (
	"bytes"
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/internal/updatejournal"
)

func TestAT25_BootBaselineOrdering(t *testing.T) {
	_, _, tree, _, _ := seedCLIInputs(t)
	for _, name := range []string{"fvpn-updater-recover", "fvpn-watchdog", "fvpn-agent"} {
		raw, err := os.ReadFile(filepath.Join(tree, "lib/systemd", name+".service"))
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.SplitSeq(string(raw), "\n") {
			key, deps, _ := strings.Cut(line, "=")
			if key == "After" && strings.Contains(deps, "fvpn-netbird.service") {
				t.Errorf("%s delays enforcement until NetBird starts: %s", name, line)
			}
			if name == "fvpn-updater-recover" && (key == "Wants" || key == "Requires") && strings.Contains(deps, "fvpn-netbird.service") {
				t.Errorf("recovery starts NetBird outside the installer journal: %s", line)
			}
		}
		if name != "fvpn-updater-recover" && !strings.Contains(string(raw), "After=network-online.target") {
			t.Errorf("%s bypasses the network startup job", name)
		}
	}
}

func TestAT25_BootRecoveryUnit(t *testing.T) {
	lay, cfg, tree, _, _ := seedCLIInputs(t)
	raw, err := os.ReadFile(filepath.Join(tree, "lib/systemd/fvpn-updater-recover.service"))
	if err != nil {
		t.Fatal(err)
	}
	unit := string(raw)
	for _, line := range []string{
		"After=local-fs.target",
		"Type=notify", "Before=fvpn-agent.service fvpn-watchdog.service fvpn-updater.service",
		"TimeoutStartSec=90s", "RemainAfterExit=yes", "SuccessExitStatus=0 2",
		"ExecStart=/usr/bin/flock --no-fork --timeout 5 /run/vpn-node/boot-recovery.lock /opt/vpn-node/current/fvpn-updater recover -boot -config /etc/vpn-node/updater.json",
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

func TestAT25_AgentRecoveryCommand(t *testing.T) {
	lay, cfg, _, _, _ := seedCLIInputs(t)
	args := []string{"recover", "-agent", "-config", cfg}
	var out, stderr bytes.Buffer
	if code := run(append(args, "-boot"), &out, &stderr); code != 64 {
		t.Fatalf("combined roles exit %d", code)
	}
	stderr.Reset()
	if code := run(args, &out, &stderr); code != 0 {
		t.Fatalf("idle journal exit %d: %s", code, &stderr)
	}
	j, err := updatejournal.Open(lay.Journal, updatejournal.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	if _, _, err := j.ClaimJob(t.Context(), updatejournal.Job{JobID: "job", Attempt: 1, Generation: 1,
		ReleaseID: "candidate", ManifestSHA256: "aa", IntentJSON: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := j.BeginTxn(t.Context(), updatejournal.Txn{TxnID: "txn", JobID: "job", Attempt: 1,
		Generation: 1, ReleaseID: "candidate", ManifestSHA256: "aa"}); err != nil {
		t.Fatal(err)
	}
	if code := run(args, &out, &stderr); code != 4 {
		t.Fatalf("active journal exit %d: %s", code, &stderr)
	}
	if txn, err := j.ActiveTxn(t.Context()); err != nil || txn.Stage != updatejournal.StagePrepared {
		t.Fatalf("child advanced transaction to %s: %v", txn.Stage, err)
	}
}

func TestAT25_RegularUpdaterWaitsForBoot(t *testing.T) {
	_, _, tree, _, _ := seedCLIInputs(t)
	raw, err := os.ReadFile(filepath.Join(tree, "lib/systemd/fvpn-updater.service"))
	if err != nil {
		t.Fatal(err)
	}
	var args []string
	for line := range strings.SplitSeq(string(raw), "\n") {
		if val, ok := strings.CutPrefix(line, "ExecStartPre="); ok {
			args = strings.Fields(val)
		}
	}
	if len(args) != 5 || args[0] != "/usr/bin/flock" || args[1] != "--timeout" ||
		args[3] != "/run/vpn-node/boot-recovery.lock" || args[4] != "/usr/bin/true" {
		t.Fatalf("regular updater can enter run with boot recovery still holding the update lock: %q", args)
	}
	budget, err := time.ParseDuration(args[2] + "s")
	if err != nil || budget <= bootRecoveryTimeout {
		t.Fatalf("pre-start wait does not cover boot recovery: %s, %v", budget, err)
	}

	// Execute the packaged pre-start command against an isolated lock.
	// Even after READY, the boot process owns this until it exits.
	args[3] = filepath.Join(t.TempDir(), "boot-recovery.lock")
	lock, err := os.Create(args[3])
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		t.Fatalf("pre-start completed while recovery was active: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); err != nil {
		cancel()
		<-done
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("pre-start failed after recovery: %v", err)
	}
}
