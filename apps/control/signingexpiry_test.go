package control

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/nodes/nodestest"
	"github.com/TED-H-com/Freedom-VPN/internal/signing"
)

// signingKeyExpiryValues gathers the signing key gauge as purpose to sample.
func signingKeyExpiryValues(t *testing.T, registry *prometheus.Registry) map[string]float64 {
	t.Helper()
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]float64{}
	for _, family := range families {
		if family.GetName() != signingKeyExpiryMetric {
			continue
		}
		if family.GetHelp() == "" {
			t.Fatal("signing key gauge has no help text")
		}
		for _, metric := range family.GetMetric() {
			labels := metric.GetLabel()
			if len(labels) != 1 || labels[0].GetName() != "purpose" {
				t.Fatalf("unexpected labels %v", labels)
			}
			values[labels[0].GetValue()] = metric.GetGauge().GetValue()
		}
	}
	return values
}

// wantSigningKeyExpiry compares every exported purpose, so a purpose the
// gauge drops or adds fails too. Purposes missing from want must read 0.
func wantSigningKeyExpiry(t *testing.T, registry *prometheus.Registry, want map[signing.Purpose]time.Time) {
	t.Helper()
	got := signingKeyExpiryValues(t, registry)
	if len(got) != len(signingKeyPurposes) {
		t.Fatalf("exported purposes %v, want %v", got, signingKeyPurposes)
	}
	for _, purpose := range signingKeyPurposes {
		value, ok := got[string(purpose)]
		if !ok {
			t.Fatalf("purpose %s not exported: %v", purpose, got)
		}
		expected := 0.0
		if at, ok := want[purpose]; ok {
			expected = float64(at.Unix())
		}
		if value != expected {
			t.Errorf("purpose %s = %v, want %v", purpose, value, expected)
		}
	}
}

func testVault(t *testing.T) (*signing.FileProvider, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "vault")
	vault, err := signing.InitializeFileProvider(dir)
	if err != nil {
		t.Fatal(err)
	}
	return vault, dir
}

func rotateKey(t *testing.T, vault *signing.FileProvider, purpose signing.Purpose, validity time.Duration) signing.KeyRecord {
	t.Helper()
	id, err := vault.Rotate(t.Context(), purpose, validity, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return keyRecord(t, vault, id)
}

func keyRecord(t *testing.T, vault *signing.FileProvider, id string) signing.KeyRecord {
	t.Helper()
	snapshot, err := vault.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range snapshot.Keys {
		if k.ID == id {
			return k
		}
	}
	t.Fatalf("key %s not in the ledger", id)
	return signing.KeyRecord{}
}

func TestAPI01_ControlSigningKeyExpiryFollowsTheVault(t *testing.T) {
	ctx := t.Context()
	vault, _ := testVault(t)
	registry := prometheus.NewRegistry()
	expiry, err := newSigningKeyExpiry(registry, vault, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := expiry.read(ctx); err != nil {
		t.Fatal(err)
	}
	// An empty vault has no usable key, so every purpose reads 0.
	wantSigningKeyExpiry(t, registry, nil)

	want := map[signing.Purpose]time.Time{}
	for i, purpose := range []signing.Purpose{signing.DesiredState, signing.Lease, signing.Recovery, signing.LedgerEpoch, signing.BootstrapSecret} {
		want[purpose] = rotateKey(t, vault, purpose, time.Duration(i+1)*time.Hour).NotAfter
	}
	firstCA := rotateKey(t, vault, signing.NodeCA, 6*time.Hour)
	expiry.caKeyID = firstCA.ID
	want[signing.NodeCA] = firstCA.NotAfter
	if err := expiry.read(ctx); err != nil {
		t.Fatal(err)
	}
	wantSigningKeyExpiry(t, registry, want)

	// A rotation retires the old key; the gauge follows the new active key.
	renewed := rotateKey(t, vault, signing.DesiredState, 30*24*time.Hour)
	if !renewed.NotAfter.After(want[signing.DesiredState]) {
		t.Fatal("renewed key does not outlast the old one")
	}
	want[signing.DesiredState] = renewed.NotAfter
	// A revoked key signs nothing.
	lease := activeKey(t, vault, signing.Lease)
	if err := vault.Revoke(ctx, lease.ID); err != nil {
		t.Fatal(err)
	}
	delete(want, signing.Lease)
	// Control issues node certificates only with ca_key_id, so a newer node CA
	// key that is not configured does not count, and the configured key reads
	// 0 once the rotation retires it.
	secondCA := rotateKey(t, vault, signing.NodeCA, 12*time.Hour)
	delete(want, signing.NodeCA)
	if err := expiry.read(ctx); err != nil {
		t.Fatal(err)
	}
	wantSigningKeyExpiry(t, registry, want)
	expiry.caKeyID = secondCA.ID
	want[signing.NodeCA] = secondCA.NotAfter
	if err := expiry.read(ctx); err != nil {
		t.Fatal(err)
	}
	wantSigningKeyExpiry(t, registry, want)

	// At its NotAfter a key is no longer usable.
	recoveryEnds := want[signing.Recovery]
	expiry.now = func() time.Time { return recoveryEnds }
	delete(want, signing.Recovery)
	if err := expiry.read(ctx); err != nil {
		t.Fatal(err)
	}
	wantSigningKeyExpiry(t, registry, want)
}

func activeKey(t *testing.T, vault *signing.FileProvider, purpose signing.Purpose) signing.KeyRecord {
	t.Helper()
	snapshot, err := vault.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range snapshot.Keys {
		if k.Purpose == purpose && k.State == "active" {
			return k
		}
	}
	t.Fatalf("no active %s key", purpose)
	return signing.KeyRecord{}
}

func TestAPI01_ControlSigningKeyExpiryReadsZeroWhenTheVaultCannotBeRead(t *testing.T) {
	ctx := t.Context()
	vault, dir := testVault(t)
	want := map[signing.Purpose]time.Time{signing.Lease: rotateKey(t, vault, signing.Lease, time.Hour).NotAfter}
	var logs bytes.Buffer
	registry := prometheus.NewRegistry()
	expiry, err := newSigningKeyExpiry(registry, vault, "", slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	expiry.log(ctx, expiry.read(ctx))
	wantSigningKeyExpiry(t, registry, want)

	// The provider refuses a vault directory others can read, as it does when
	// signing, so control can sign nothing and every purpose reads 0.
	if err := os.Chmod(dir, 0750); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		err := expiry.read(ctx)
		if err != errSigningKeyLedgerUnreadable {
			t.Fatalf("read = %v, want %v", err, errSigningKeyLedgerUnreadable)
		}
		expiry.log(ctx, err)
		wantSigningKeyExpiry(t, registry, nil)
	}
	if n := strings.Count(logs.String(), "control signing key expiry read failed"); n != 1 {
		t.Fatalf("a lasting failure logged %d times:\n%s", n, logs.String())
	}
	if strings.Contains(logs.String(), dir) {
		t.Fatalf("log names the vault path:\n%s", logs.String())
	}

	// A readable vault restores the values, and a later failure logs again.
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	expiry.log(ctx, expiry.read(ctx))
	wantSigningKeyExpiry(t, registry, want)

	// A vault held locked for the whole read is a different failure.
	lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	expiry.timeout = 50 * time.Millisecond
	err = expiry.read(ctx)
	if err != errSigningKeyLedgerLocked {
		t.Fatalf("read = %v, want %v", err, errSigningKeyLedgerLocked)
	}
	expiry.log(ctx, err)
	wantSigningKeyExpiry(t, registry, nil)
	if n := strings.Count(logs.String(), "control signing key expiry read failed"); n != 2 {
		t.Fatalf("want a second failure logged:\n%s", logs.String())
	}
	if !strings.Contains(logs.String(), errSigningKeyLedgerLocked.Error()) {
		t.Fatalf("log does not say the vault stayed locked:\n%s", logs.String())
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	expiry.log(ctx, expiry.read(ctx))
	wantSigningKeyExpiry(t, registry, want)

	// A read cut short because control is stopping leaves the values as they
	// were, even while the vault is locked.
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	stopping, stop := context.WithCancel(ctx)
	stop()
	if err := expiry.read(stopping); err != context.Canceled {
		t.Fatalf("read during shutdown = %v, want %v", err, context.Canceled)
	}
	wantSigningKeyExpiry(t, registry, want)
}

func TestAPI01_ControlSigningKeyExpiryRereadsEveryInterval(t *testing.T) {
	vault, _ := testVault(t)
	registry := prometheus.NewRegistry()
	expiry, err := newSigningKeyExpiry(registry, vault, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	expiry.interval = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- expiry.run(ctx) }()
	key := rotateKey(t, vault, signing.LedgerEpoch, time.Hour)
	deadline := time.Now().Add(10 * time.Second)
	for signingKeyExpiryValues(t, registry)[string(signing.LedgerEpoch)] != float64(key.NotAfter.Unix()) {
		if time.Now().After(deadline) {
			t.Fatalf("rotation never shown: %v", signingKeyExpiryValues(t, registry))
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("run did not stop with its context")
	}
}

func TestAPI01_ControlNodesDomainExportsSigningKeyExpiry(t *testing.T) {
	fixture := nodestest.New(t, nodestest.NetBird{})
	registry := prometheus.NewRegistry()
	built, err := nodes().Build(t.Context(), Dependencies{Config: config.Config{NodesConfigFile: fixture.Path}, Pool: &pgxpool.Pool{}, Metrics: registry})
	if err != nil {
		t.Fatal(err)
	}
	if len(built.Runners) != 1 {
		t.Fatalf("nodes domain built %d runners, want the signing key reread", len(built.Runners))
	}
	vault, err := signing.OpenFileProvider(fixture.Nodes.ProviderDirectory)
	if err != nil {
		t.Fatal(err)
	}
	// The fixture holds a node CA key and a bootstrap secret key only; the
	// gauge has its values before the first interval.
	wantSigningKeyExpiry(t, registry, map[signing.Purpose]time.Time{
		signing.NodeCA:          keyRecord(t, vault, fixture.Nodes.CAKeyID).NotAfter,
		signing.BootstrapSecret: activeKey(t, vault, signing.BootstrapSecret).NotAfter,
	})
	// Some tests build the domain directly with no registry.
	built, err = nodes().Build(t.Context(), Dependencies{Config: config.Config{NodesConfigFile: fixture.Path}, Pool: &pgxpool.Pool{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(built.Runners) != 0 {
		t.Fatalf("a build without a registry started %d runners", len(built.Runners))
	}
}
