package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"path/filepath"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/pki"
	"github.com/TED-H-com/Freedom-VPN/internal/signing"
	"github.com/google/uuid"
)

func nodeCSR(t *testing.T) string {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, k)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csr}))
}

// The whole rollover with nothing but the two subcommands: a node holding a
// certificate from the old CA still authenticates once the old certificate is
// listed as retired, renews onto the new CA, and the old CA issues nothing.
func TestNodeCA_RolloverKeepsEnrolledNodesWorking(t *testing.T) {
	ctx := context.Background()
	f := setup(t, signing.NodeCA)
	oldDER, err := pki.CreateDevCA(ctx, f.p, f.id, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	oldCA, err := pki.NewCA(ctx, f.p, f.id, oldDER, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	node := pki.NodeIdentity{NodeID: uuid.New(), IncarnationID: uuid.New()}
	held, err := oldCA.Issue(ctx, node, nodeCSR(t))
	if err != nil {
		t.Fatal(err)
	}

	d := invoke(t, command{}, flagValue(f.args("rotate"), "purpose", "node-ca"), exitOK, "applied")
	newID := d.Change.Key.ID
	out := filepath.Join(t.TempDir(), "node-ca-2.pem")
	invokeCert(t, command{}, f.certArgs(newID, out), exitOK, "written")
	newDER := readCertificate(t, out)

	// Control and the worker cannot start on the old configuration.
	if _, err := pki.NewCA(ctx, f.p, f.id, oldDER, time.Hour); err == nil {
		t.Fatal("old node CA configuration still starts")
	}
	ca, err := pki.NewCA(ctx, f.p, newID, newDER, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ca.Verify(held.Certificate); err == nil {
		t.Fatal("old node certificate accepted without the retired CA")
	}
	rolled, err := ca.WithRetired(oldDER)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := rolled.Verify(held.Certificate); err != nil || got != node {
		t.Fatal("node on the old CA cannot renew during the rollover", err)
	}
	renewed, err := rolled.Issue(ctx, node, nodeCSR(t))
	if err != nil {
		t.Fatal(err)
	}
	if renewed.Issuer != ca.Issuer() || rolled.ChainPEMFor(renewed.Certificate) != ca.ChainPEM() {
		t.Fatal("renewal not issued by the new node CA")
	}
	// Once every node has renewed, the retired entry goes and the new CA alone works.
	if got, err := ca.Verify(renewed.Certificate); err != nil || got != node {
		t.Fatal("renewed certificate does not verify on the new CA alone", err)
	}
}
