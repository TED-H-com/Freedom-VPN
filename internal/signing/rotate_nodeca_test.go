package signing

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
)

// A conditional node CA rotation makes a P-256 key that only the new key's
// CertificateSigner uses; the previous key stops issuing at once. Revoking a
// node CA key stays outside the conditional operations.
func TestSEC01_ConditionalNodeCARotation(t *testing.T) {
	ctx := context.Background()
	p, old := seeded(t, NodeCA)
	now := time.Now().UTC()
	p.now = func() time.Time { return now }
	if _, err := p.CertificateSigner(ctx, old); err != nil {
		t.Fatal("seeded node CA does not sign", err)
	}

	before := manifest(t, p.dir)
	for _, tc := range []struct {
		name     string
		revision uint64
		active   string
	}{{"stale revision", 0, old}, {"expects none", 1, ""}, {"wrong key", 1, "0190f2a0-0000-7000-8000-000000000000"}} {
		r, err := p.RotateConditional(ctx, NodeCA, decstr.U64(tc.revision), tc.active, time.Hour, 0)
		checkChange(t, r, err, ChangeRefused)
		unchanged(t, p, before)
	}

	r, err := p.RotateConditional(ctx, NodeCA, 1, old, 2*time.Hour, time.Minute)
	checkChange(t, r, err, ChangeApplied)
	if r.Key == nil || r.Previous == nil || r.OldRevision != 1 || r.NewRevision != 2 {
		t.Fatalf("result %+v", r)
	}
	k := *r.Key
	if k.Purpose != NodeCA || k.State != "active" || !k.NotBefore.Equal(now) || !k.NotAfter.Equal(now.Add(2*time.Hour)) {
		t.Fatalf("new key %+v", k)
	}
	if r.Previous.ID != old || r.Previous.State != "retired" || !r.Previous.NotAfter.Equal(now.Add(time.Minute)) {
		t.Fatalf("previous key %+v", r.Previous)
	}
	pub, err := x509.ParsePKIXPublicKey(k.Public)
	if err != nil {
		t.Fatal(err)
	}
	ec, ok := pub.(*ecdsa.PublicKey)
	if !ok || ec.Curve != elliptic.P256() {
		t.Fatalf("node CA key is %T, want P-256", pub)
	}

	// The private key file holds the same P-256 key and the signer uses it.
	raw, err := os.ReadFile(filepath.Join(p.dir, k.ID+".key"))
	if err != nil {
		t.Fatal(err)
	}
	priv, err := x509.ParsePKCS8PrivateKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	ecPriv, ok := priv.(*ecdsa.PrivateKey)
	if !ok || !ecPriv.PublicKey.Equal(ec) {
		t.Fatal("key file does not match the public record")
	}
	signer, err := p.CertificateSigner(ctx, k.ID)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte("TEST ONLY node CA"))
	sig, err := signer.Sign(rand.Reader, digest[:], nil)
	if err != nil || !ecdsa.VerifyASN1(ec, digest[:], sig) {
		t.Fatal("new node CA key does not sign", err)
	}
	if _, err := p.CertificateSigner(ctx, old); err == nil {
		t.Fatal("retired node CA key still issues")
	}

	before = manifest(t, p.dir)
	for _, id := range []string{old, k.ID} {
		r, err := p.RevokeConditional(ctx, id, NodeCA, 2, true)
		checkChange(t, r, err, ChangeRefused)
		unchanged(t, p, before)
	}

	// A repeat of the same rotation is refused against the new state.
	r, err = p.RotateConditional(ctx, NodeCA, 1, old, 2*time.Hour, time.Minute)
	checkChange(t, r, err, ChangeRefused)
	unchanged(t, p, before)
	if s := snap(t, p); len(s.Keys) != 2 || s.Revision != 2 || !bytes.Equal(s.Keys[1].Public, k.Public) {
		t.Fatal("snapshot does not match the rotation")
	}
}

// A vault without a node CA key can get its first one conditionally.
func TestSEC01_ConditionalFirstNodeCA(t *testing.T) {
	ctx := context.Background()
	p, _ := seeded(t, Lease)
	r, err := p.RotateConditional(ctx, NodeCA, 1, "", time.Hour, 0)
	checkChange(t, r, err, ChangeApplied)
	if r.Previous != nil || r.Key.Purpose != NodeCA {
		t.Fatalf("result %+v", r)
	}
	if _, err := p.CertificateSigner(ctx, r.Key.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := ForPurpose(p, Lease); err != nil {
		t.Fatal("node CA rotation touched the lease signer", err)
	}
}
