//go:build integration

package enrollment_test

import (
	"bytes"
	"context"
	"encoding/pem"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/enrollment"
	"github.com/TED-H-com/Freedom-VPN/internal/pki"
	"github.com/TED-H-com/Freedom-VPN/internal/pki/pkitest"
	"github.com/TED-H-com/Freedom-VPN/internal/signing"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
	"github.com/google/uuid"
)

// A node CA rollover: control moves to a new node CA key and certificate and
// lists the old CA as retired. Nodes still holding a certificate from the old
// CA authenticate and renew onto the new CA; new enrollments use the new CA;
// once the old CA is dropped, only renewed nodes still authenticate.
func TestNodeCARollover_NodesRenewOntoTheNewCA(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	c, r, out, oldCert := enroll(t, f)
	id := pki.NodeIdentity{NodeID: c.Enrollment.NodeId, IncarnationID: r.NodeIncarnationId}
	// The old CA signs a certificate control never registered.
	unregistered, err := f.ca.Issue(ctx, id, r.CsrPem)
	if err != nil {
		t.Fatal(err)
	}
	oldBlock, _ := pem.Decode([]byte(f.ca.ChainPEM()))
	if oldBlock == nil {
		t.Fatal("old CA chain is not PEM")
	}
	// A renewal made before the rollover, replayed after it, still returns
	// the chain of the CA that issued it.
	_, earlyCSR := pkitest.CSR(t)
	early := api.CertificateRenewRequest{NodeId: id.NodeID, NodeIncarnationId: id.IncarnationID, RenewalRequestId: uuid.New(), CsrPem: earlyCSR}
	earlyOut, err := f.auth.Renew(ctx, oldCert, early)
	if err != nil {
		t.Fatal(err)
	}
	if earlyOut.CaChainPem != f.ca.ChainPEM() {
		t.Fatal("renewal before the rollover not issued by the old CA")
	}

	key, err := f.vault.Rotate(ctx, signing.NodeCA, 30*24*time.Hour, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	der, err := pki.CreateDevCA(ctx, f.vault, key, 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	current, err := pki.NewCA(ctx, f.vault, key, der, pki.TestCertificateValidity)
	if err != nil {
		t.Fatal(err)
	}
	rolling, err := current.WithRetired(oldBlock.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	strict, err := pki.NewService(f.pool, current, f.vault, pki.TestRenewalOverlap)
	if err != nil {
		t.Fatal(err)
	}
	auth, err := pki.NewService(f.pool, rolling, f.vault, pki.TestRenewalOverlap)
	if err != nil {
		t.Fatal(err)
	}

	// Without the old CA retired, a node that has not renewed is refused.
	_, err = strict.Authenticate(ctx, oldCert)
	expectCode(t, err, apierr.Unauthenticated)
	got, err := auth.Authenticate(ctx, oldCert)
	if err != nil || got != id {
		t.Fatalf("node on the retired CA refused: %v %v", got, err)
	}
	_, err = auth.Authenticate(ctx, unregistered.Certificate)
	expectCode(t, err, apierr.Unauthenticated)

	if replayed, err := auth.Renew(ctx, oldCert, early); err != nil || replayed != earlyOut {
		t.Fatal("replay of a renewal from before the rollover changed", err)
	}
	_, csr := pkitest.CSR(t)
	renewal := api.CertificateRenewRequest{NodeId: id.NodeID, NodeIncarnationId: id.IncarnationID, RenewalRequestId: uuid.New(), CsrPem: csr}
	renewed, err := auth.Renew(ctx, oldCert, renewal)
	if err != nil {
		t.Fatal(err)
	}
	if renewed.CaChainPem != current.ChainPEM() {
		t.Fatal("renewal did not return the new CA chain")
	}
	newCert := pkitest.Certificate(t, renewed.CertificatePem)
	if newCert.CheckSignatureFrom(pkitest.Certificate(t, current.ChainPEM())) != nil {
		t.Fatal("renewed certificate not signed by the new CA")
	}
	issuer := func(serial string) string {
		t.Helper()
		var v string
		if err := f.pool.QueryRow(ctx, `SELECT issuer FROM node_certificates WHERE serial=$1`, serial).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if issuer(out.Response.CertificateSerial) != f.ca.Issuer() || issuer(renewed.CertificateSerial) != current.Issuer() {
		t.Fatal("stored issuers do not follow the issuing CA")
	}
	again, err := auth.Renew(ctx, oldCert, renewal)
	if err != nil || again != renewed {
		t.Fatal("renewal retry changed result", err)
	}
	// During the overlap both certificates authenticate.
	if _, err = auth.Authenticate(ctx, oldCert); err != nil {
		t.Fatal("old certificate lost its overlap", err)
	}
	if _, err = auth.Authenticate(ctx, newCert); err != nil {
		t.Fatal(err)
	}

	// New enrollments are issued by the new CA.
	s, err := enrollment.NewService(f.pool, rolling, auth, f.vault, f.vault, enrollment.Config{BootstrapValidity: enrollment.TestBootstrapValidity, Logger: slog.New(slog.NewTextHandler(f.logs, nil))})
	if err != nil {
		t.Fatal(err)
	}
	g := f
	g.s, g.auth, g.ca = s, auth, rolling
	_, _, enrolled, enrolledCert := enroll(t, g)
	if enrolled.Response.CaChainPem != current.ChainPEM() || issuer(enrolled.Response.CertificateSerial) != current.Issuer() {
		t.Fatal("new enrollment not issued by the new CA")
	}

	// After the old CA is dropped, renewed and new nodes still authenticate.
	if _, err = strict.Authenticate(ctx, newCert); err != nil {
		t.Fatal("renewed node refused after the old CA was dropped", err)
	}
	if _, err = strict.Authenticate(ctx, enrolledCert); err != nil {
		t.Fatal("new node refused after the old CA was dropped", err)
	}
	_, err = strict.Authenticate(ctx, oldCert)
	expectCode(t, err, apierr.Unauthenticated)
}

// The CA certificate is reissued on the same key, for example with a longer
// validity. Node certificates stay registered under the certificate that
// issued them, so they authenticate only while it is listed as retired, and
// renew under the reissued one.
func TestNodeCARollover_ReissuedCACertificateOnTheSameKey(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	vault, err := signing.InitializeFileProvider(filepath.Join(t.TempDir(), "vault"))
	if err != nil {
		t.Fatal(err)
	}
	key, err := vault.Rotate(ctx, signing.NodeCA, 30*24*time.Hour, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = vault.Rotate(ctx, signing.BootstrapSecret, 30*24*time.Hour, time.Hour); err != nil {
		t.Fatal(err)
	}
	newCA := func(validity time.Duration) (*pki.CA, []byte) {
		t.Helper()
		der, err := pki.CreateDevCA(ctx, vault, key, validity)
		if err != nil {
			t.Fatal(err)
		}
		ca, err := pki.NewCA(ctx, vault, key, der, pki.TestCertificateValidity)
		if err != nil {
			t.Fatal(err)
		}
		return ca, der
	}
	first, firstDER := newCA(7 * 24 * time.Hour)
	reissued, _ := newCA(30 * 24 * time.Hour)
	if first.Issuer() == reissued.Issuer() {
		t.Fatal("reissued CA certificate is identical")
	}
	auth, err := pki.NewService(pool, first, vault, pki.TestRenewalOverlap)
	if err != nil {
		t.Fatal(err)
	}
	s, err := enrollment.NewService(pool, first, auth, vault, vault, enrollment.Config{BootstrapValidity: enrollment.TestBootstrapValidity, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	f := fixture{pool: pool, s: s, auth: auth, ca: first, vault: vault, logs: new(bytes.Buffer)}
	c, r, _, cert := enroll(t, f)
	id := pki.NodeIdentity{NodeID: c.Enrollment.NodeId, IncarnationID: r.NodeIncarnationId}

	// The reissued certificate verifies the signature, but the node
	// certificate is registered under the first one.
	strict, err := pki.NewService(pool, reissued, vault, pki.TestRenewalOverlap)
	if err != nil {
		t.Fatal(err)
	}
	_, err = strict.Authenticate(ctx, cert)
	expectCode(t, err, apierr.Unauthenticated)
	rolling, err := reissued.WithRetired(firstDER)
	if err != nil {
		t.Fatal(err)
	}
	both, err := pki.NewService(pool, rolling, vault, pki.TestRenewalOverlap)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := both.Authenticate(ctx, cert); err != nil || got != id {
		t.Fatalf("node under the first CA certificate refused: %v %v", got, err)
	}
	_, csr := pkitest.CSR(t)
	renewed, err := both.Renew(ctx, cert, api.CertificateRenewRequest{NodeId: id.NodeID, NodeIncarnationId: id.IncarnationID, RenewalRequestId: uuid.New(), CsrPem: csr})
	if err != nil {
		t.Fatal(err)
	}
	var issuer string
	if err = pool.QueryRow(ctx, `SELECT issuer FROM node_certificates WHERE serial=$1`, renewed.CertificateSerial).Scan(&issuer); err != nil {
		t.Fatal(err)
	}
	if issuer != reissued.Issuer() || renewed.CaChainPem != reissued.ChainPEM() {
		t.Fatal("renewal not registered under the reissued CA certificate")
	}
	if _, err = strict.Authenticate(ctx, pkitest.Certificate(t, renewed.CertificatePem)); err != nil {
		t.Fatal("renewed node refused once the first CA certificate is dropped", err)
	}
}
