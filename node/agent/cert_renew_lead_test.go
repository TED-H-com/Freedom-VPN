package agent

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"os"
	"testing"
	"time"
)

func TestCertRenewLead_ThirdOfLifetimeWithFloor(t *testing.T) {
	at := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	life := func(d time.Duration) *x509.Certificate {
		return &x509.Certificate{NotBefore: at, NotAfter: at.Add(d)}
	}
	for _, c := range []struct {
		name string
		cert *x509.Certificate
		want time.Duration
	}{
		{"seven days", life(7 * 24 * time.Hour), 56 * time.Hour},
		{"one day", life(24 * time.Hour), 8 * time.Hour},
		{"fifteen minutes", life(15 * time.Minute), 5 * time.Minute},
		{"ten minutes keeps the floor", life(10 * time.Minute), certRenewFloor},
		{"no lifetime keeps the floor", life(0), certRenewFloor},
		{"inverted lifetime keeps the floor", life(-time.Hour), certRenewFloor},
		{"no certificate keeps the floor", nil, certRenewFloor},
	} {
		if got := certRenewLead(c.cert); got != c.want {
			t.Errorf("%s: lead %s, want %s", c.name, got, c.want)
		}
	}
}

func readStoredCert(t *testing.T, e *Engine) *x509.Certificate {
	t.Helper()
	raw, err := os.ReadFile(e.cfg.certPath())
	if err != nil {
		t.Fatal(err)
	}
	cert, err := certFromPEM(raw)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

// A node renews its certificate once a third of the certificate's lifetime is
// left, not five minutes before it expires, and reads the lifetime again from
// the renewed certificate.
func TestCertRenew_StartsWithAThirdOfTheLifetimeLeft(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	r.srv.SetCertTTL(30 * 24 * time.Hour)
	if err := r.eng.Enroll(ctx, "token-test-only"); err != nil {
		t.Fatal(err)
	}
	id, ok, err := r.eng.store.Identity(ctx)
	if err != nil || !ok {
		t.Fatalf("identity: ok=%t err=%v", ok, err)
	}
	cert := readStoredCert(t, r.eng)
	lead := cert.NotAfter.Sub(cert.NotBefore) / 3
	if lead < 10*24*time.Hour {
		t.Fatalf("lead %s, want a third of a 30-day certificate", lead)
	}

	// One minute before the lead starts, nothing is renewed.
	r.clock.Advance(id.NotAfter.Sub(r.clock.Wall()) - lead - time.Minute)
	if err := r.eng.syncCert(ctx); err != nil {
		t.Fatal(err)
	}
	if n := r.srv.CertificateRenewals(); n != 0 {
		t.Fatalf("renewed %d times with more than a third of the lifetime left", n)
	}

	// One minute into the lead, the node renews; the old five-minute lead
	// would still have waited about ten days.
	r.clock.Advance(2 * time.Minute)
	if err := r.eng.syncCert(ctx); err != nil {
		t.Fatal(err)
	}
	if n := r.srv.CertificateRenewals(); n != 1 {
		t.Fatalf("renewals = %d with a third of the lifetime left, want 1", n)
	}
	renewed, ok, err := r.eng.store.Identity(ctx)
	if err != nil || !ok {
		t.Fatalf("identity after renewal: ok=%t err=%v", ok, err)
	}
	if renewed.Serial == id.Serial || !renewed.NotAfter.After(id.NotAfter) {
		t.Fatalf("identity not renewed: serial %s -> %s, not_after %s -> %s", id.Serial, renewed.Serial, id.NotAfter, renewed.NotAfter)
	}
	next := readStoredCert(t, r.eng)
	if got, want := r.eng.certRenewLead(renewed.Serial), next.NotAfter.Sub(next.NotBefore)/3; got != want {
		t.Fatalf("lead for the renewed certificate = %s, want %s", got, want)
	}
}

// Until the stored certificate can be read, the floor applies and the lead is
// read again on the next check.
func TestCertRenewLead_UnreadableCertificateUsesTheFloor(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	if err := r.eng.Enroll(ctx, "token-test-only"); err != nil {
		t.Fatal(err)
	}
	id, ok, err := r.eng.store.Identity(ctx)
	if err != nil || !ok {
		t.Fatalf("identity: ok=%t err=%v", ok, err)
	}
	raw, err := os.ReadFile(r.eng.cfg.certPath())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.eng.cfg.certPath(), []byte("not a certificate"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := r.eng.certRenewLead(id.Serial); got != certRenewFloor {
		t.Fatalf("lead with an unreadable certificate = %s, want %s", got, certRenewFloor)
	}
	if err := os.WriteFile(r.eng.cfg.certPath(), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	cert := readStoredCert(t, r.eng)
	if got, want := r.eng.certRenewLead(id.Serial), cert.NotAfter.Sub(cert.NotBefore)/3; got != want {
		t.Fatalf("lead once the certificate reads = %s, want %s", got, want)
	}
}

// A certificate file that holds another certificate than the one the store
// names, as after a renewal that wrote the file but not the store, gets the
// floor and is not remembered for that serial: once the file holds the stored
// certificate again, the lead follows its lifetime.
func TestCertRenewLead_MismatchedCertificateUsesTheFloor(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	r.srv.SetCertTTL(30 * 24 * time.Hour)
	if err := r.eng.Enroll(ctx, "token-test-only"); err != nil {
		t.Fatal(err)
	}
	id, ok, err := r.eng.store.Identity(ctx)
	if err != nil || !ok {
		t.Fatalf("identity: ok=%t err=%v", ok, err)
	}
	cert := readStoredCert(t, r.eng)
	want := cert.NotAfter.Sub(cert.NotBefore) / 3
	other := new(big.Int).Add(cert.SerialNumber, big.NewInt(1))
	if got := r.eng.certRenewLead(other.Text(16)); got != certRenewFloor {
		t.Fatalf("lead for a serial the file does not hold = %s, want %s", got, certRenewFloor)
	}
	if got := r.eng.certRenewLead("not hex"); got != certRenewFloor {
		t.Fatalf("lead for an unparseable serial = %s, want %s", got, certRenewFloor)
	}
	raw, err := os.ReadFile(r.eng.cfg.certPath())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.eng.cfg.certPath(), selfSignedPEM(t, other, 24*time.Hour), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := r.eng.certRenewLead(id.Serial); got != certRenewFloor {
		t.Fatalf("lead while the file holds another certificate = %s, want %s", got, certRenewFloor)
	}
	if err := os.WriteFile(r.eng.cfg.certPath(), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := r.eng.certRenewLead(id.Serial); got != want {
		t.Fatalf("lead once the file holds the stored certificate again = %s, want %s", got, want)
	}
}

// selfSignedPEM returns a throwaway certificate with the given serial and
// lifetime, PEM encoded.
func selfSignedPEM(t *testing.T, serial *big.Int, life time.Duration) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{SerialNumber: serial, NotBefore: now, NotAfter: now.Add(life)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}
