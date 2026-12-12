package agent

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// enrollWithCertTTL enrolls the rig's node with certificates of the given
// lifetime.
func enrollWithCertTTL(t *testing.T, r *rig, ttl time.Duration) {
	t.Helper()
	r.srv.SetCertTTL(ttl)
	if err := r.eng.Enroll(context.Background(), "token-test-only"); err != nil {
		t.Fatal(err)
	}
}

func syncCertN(t *testing.T, r *rig, n int) {
	t.Helper()
	for range n {
		if err := r.eng.syncCert(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}

// A node whose wall clock runs fast sees every new certificate as due. After
// one renewal it holds further renewals for half of the time until the new
// certificate would really be due, by the boot clock, and logs the hold once;
// when the hold ends it renews again.
func TestCertRenew_HeldAfterARenewalWhenTheClockRunsFast(t *testing.T) {
	r := newRig(t)
	enrollWithCertTTL(t, r, 30*24*time.Hour)

	// Twenty-one days fast, every 30-day certificate looks nine days from
	// expiry, inside its ten-day lead.
	r.clock.JumpWall(21 * 24 * time.Hour)
	syncCertN(t, r, 1)
	if n := r.srv.CertificateRenewals(); n != 1 {
		t.Fatalf("renewals = %d with the certificate inside its lead, want 1", n)
	}
	cert := readStoredCert(t, r.eng)
	gap := (cert.NotAfter.Sub(cert.NotBefore) - certRenewLead(cert)) / 2
	if gap < 9*24*time.Hour {
		t.Fatalf("hold %s, want about ten days for a 30-day certificate", gap)
	}

	syncCertN(t, r, 3)
	if n := r.srv.CertificateRenewals(); n != 1 {
		t.Fatalf("renewals = %d right after a renewal, want the hold to keep 1", n)
	}
	if n := strings.Count(r.log.String(), "certificate renewal held"); n != 1 {
		t.Fatalf("hold logged %d times, want once:\n%s", n, r.log.String())
	}

	r.clock.Advance(gap - time.Minute)
	syncCertN(t, r, 1)
	if n := r.srv.CertificateRenewals(); n != 1 {
		t.Fatalf("renewals = %d a minute before the hold ends, want 1", n)
	}
	r.clock.Advance(2 * time.Minute)
	syncCertN(t, r, 1)
	if n := r.srv.CertificateRenewals(); n != 2 {
		t.Fatalf("renewals = %d once the hold ended, want 2", n)
	}
}

// A host suspended for longer than the hold, as a laptop or a paused virtual
// machine can be, wakes with its certificate due or expired. The hold is timed
// by the boot clock, which counts the suspend, so the node renews at once.
func TestCertRenew_HoldCountsTimeSuspended(t *testing.T) {
	r := newRig(t)
	enrollWithCertTTL(t, r, 24*time.Hour)
	id, ok, err := r.eng.store.Identity(context.Background())
	if err != nil || !ok {
		t.Fatalf("identity: ok=%t err=%v", ok, err)
	}
	r.clock.Advance(id.NotAfter.Sub(r.clock.Wall()) - 7*time.Hour)
	syncCertN(t, r, 2)
	if n := r.srv.CertificateRenewals(); n != 1 {
		t.Fatalf("renewals = %d inside the lead, want 1 and then the hold", n)
	}
	r.clock.Suspend(25 * time.Hour)
	syncCertN(t, r, 1)
	if n := r.srv.CertificateRenewals(); n != 2 {
		t.Fatalf("renewals = %d after a 25-hour suspend, want 2", n)
	}
}

// Without a boot clock reading the agent cannot time a hold, so it does not
// hold: a node that cannot read the clock keeps renewing as before rather
// than risk keeping a certificate until it expires. That holds when the
// reading was missing at the renewal and when it goes missing afterwards.
func TestCertRenew_NoHoldWithoutABootClockReading(t *testing.T) {
	for _, c := range []struct {
		name          string
		atRenew, next time.Duration
	}{
		{"missing at the renewal", 0, time.Hour},
		{"missing afterwards", time.Hour, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			enrollWithCertTTL(t, r, 30*24*time.Hour)
			fast := r.clock.Wall().Add(21 * 24 * time.Hour)
			r.clock.Set(fast, c.atRenew)
			syncCertN(t, r, 1)
			r.clock.Set(fast, c.next)
			syncCertN(t, r, 1)
			if n := r.srv.CertificateRenewals(); n != 2 {
				t.Fatalf("renewals = %d, want 2 with no hold", n)
			}
			if strings.Contains(r.log.String(), "certificate renewal held") {
				t.Fatalf("hold logged:\n%s", r.log.String())
			}
		})
	}
}

// A renewal whose serial does not name the certificate it carries is
// rejected: the agent keeps its certificate and identity and starts no hold.
func TestCertRenew_RejectsASerialThatDoesNotNameTheCertificate(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	enrollWithCertTTL(t, r, 30*24*time.Hour)
	before, ok, err := r.eng.store.Identity(ctx)
	if err != nil || !ok {
		t.Fatalf("identity: ok=%t err=%v", ok, err)
	}
	raw, err := os.ReadFile(r.eng.cfg.certPath())
	if err != nil {
		t.Fatal(err)
	}

	r.srv.SetWrongSerial(true)
	r.clock.Advance(21 * 24 * time.Hour)
	syncCertN(t, r, 1)
	if n := r.srv.CertificateRenewals(); n != 1 {
		t.Fatalf("renewals answered = %d, want 1", n)
	}
	after, ok, err := r.eng.store.Identity(ctx)
	if err != nil || !ok {
		t.Fatalf("identity after the renewal: ok=%t err=%v", ok, err)
	}
	if after.Serial != before.Serial || !after.NotAfter.Equal(before.NotAfter) {
		t.Fatalf("identity changed: serial %s -> %s, not_after %s -> %s", before.Serial, after.Serial, before.NotAfter, after.NotAfter)
	}
	now, err := os.ReadFile(r.eng.cfg.certPath())
	if err != nil {
		t.Fatal(err)
	}
	if string(now) != string(raw) {
		t.Fatal("certificate file replaced by a certificate whose serial did not match")
	}
	if !strings.Contains(r.log.String(), "certificate renewal rejected") {
		t.Fatalf("rejection not logged:\n%s", r.log.String())
	}
	if r.eng.certRenewGap != 0 {
		t.Fatalf("hold %s started by a rejected renewal", r.eng.certRenewGap)
	}
}

// An enrollment response whose serial does not name the certificate it
// carries is rejected before any file or identity is written.
func TestEnroll_RejectsASerialThatDoesNotNameTheCertificate(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	r.srv.SetWrongSerial(true)
	err := r.eng.Enroll(ctx, "token-test-only")
	if err == nil || !strings.Contains(err.Error(), "serial") {
		t.Fatalf("enroll err = %v, want a serial mismatch", err)
	}
	if _, ok, err := r.eng.store.Identity(ctx); err != nil || ok {
		t.Fatalf("identity stored after a mismatched serial: ok=%t err=%v", ok, err)
	}
	if fileExists(r.eng.cfg.certPath()) {
		t.Fatal("certificate file written after a mismatched serial")
	}
}
