package pki_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/url"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/pki"
	"github.com/TED-H-com/Freedom-VPN/internal/pki/pkitest"
	"github.com/TED-H-com/Freedom-VPN/internal/signing"
	"github.com/google/uuid"
)

func chainDER(t *testing.T, ca *pki.CA) []byte {
	t.Helper()
	b, _ := pem.Decode([]byte(ca.ChainPEM()))
	if b == nil {
		t.Fatal("CA chain is not PEM")
	}
	return b.Bytes
}

// rolledCA rotates the node CA key in the same vault and returns the new CA,
// as a node CA rollover does.
func rolledCA(t *testing.T, vault *signing.FileProvider) *pki.CA {
	t.Helper()
	ctx := context.Background()
	key, err := vault.Rotate(ctx, signing.NodeCA, 30*24*time.Hour, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	der, err := pki.CreateDevCA(ctx, vault, key, 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := pki.NewCA(ctx, vault, key, der, pki.TestCertificateValidity)
	if err != nil {
		t.Fatal(err)
	}
	return ca
}

func TestNodeCARollover_RetiredCAVerifiesButNeverIssues(t *testing.T) {
	ctx := context.Background()
	vault, old := pkitest.Authority(t)
	id := pki.NodeIdentity{NodeID: uuid.New(), IncarnationID: uuid.New()}
	_, csr := pkitest.CSR(t)
	issuedOld, err := old.Issue(ctx, id, csr)
	if err != nil {
		t.Fatal(err)
	}
	current := rolledCA(t, vault)
	if _, err = current.Verify(issuedOld.Certificate); err == nil {
		t.Fatal("new CA alone accepted a certificate from the old CA")
	}
	rolling, err := current.WithRetired(chainDER(t, old))
	if err != nil {
		t.Fatal(err)
	}
	got, err := rolling.Verify(issuedOld.Certificate)
	if err != nil || got != id {
		t.Fatalf("retired CA certificate refused: %v %v", got, err)
	}
	if _, err = current.Verify(issuedOld.Certificate); err == nil {
		t.Fatal("WithRetired changed the CA it was called on")
	}
	if rolling.Issuer() != current.Issuer() || rolling.ChainPEM() != current.ChainPEM() || rolling.Issuer() == old.Issuer() {
		t.Fatal("retired CA became the issuer")
	}
	issuedNew, err := rolling.Issue(ctx, id, csr)
	if err != nil {
		t.Fatal(err)
	}
	if issuedNew.Issuer != current.Issuer() || issuedNew.CAChainPEM != current.ChainPEM() {
		t.Fatal("issued from the retired CA")
	}
	if issuedNew.Certificate.CheckSignatureFrom(pkitest.Certificate(t, current.ChainPEM())) != nil {
		t.Fatal("new certificate not signed by the active CA")
	}
	for _, c := range []*pki.CA{current, rolling} {
		if _, err = c.Verify(issuedNew.Certificate); err != nil {
			t.Fatal("active CA certificate refused", err)
		}
	}
	_, other := pkitest.Authority(t)
	foreign, err := other.Issue(ctx, id, csr)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = rolling.Verify(foreign.Certificate); err == nil {
		t.Fatal("a CA that is neither active nor retired was accepted")
	}
}

func TestNodeCARollover_WithRetiredRefusesBadCertificates(t *testing.T) {
	vault, old := pkitest.Authority(t)
	_, csr := pkitest.CSR(t)
	leaf, err := old.Issue(context.Background(), pki.NodeIdentity{NodeID: uuid.New(), IncarnationID: uuid.New()}, csr)
	if err != nil {
		t.Fatal(err)
	}
	current := rolledCA(t, vault)
	rolling, err := current.WithRetired(chainDER(t, old))
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		ca  *pki.CA
		der []byte
	}{
		"active CA":         {current, chainDER(t, current)},
		"retired twice":     {rolling, chainDER(t, old)},
		"same in one call":  {current, nil},
		"not a certificate": {current, []byte("TEST ONLY not DER")},
		"node certificate":  {current, leaf.Certificate.Raw},
	} {
		t.Run(name, func(t *testing.T) {
			ders := [][]byte{tc.der}
			if tc.der == nil {
				ders = [][]byte{chainDER(t, old), chainDER(t, old)}
			}
			if _, err := tc.ca.WithRetired(ders...); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

// An expired retired CA authenticates nothing, even with a matching signature.
func TestNodeCARollover_ExpiredRetiredCAAuthenticatesNothing(t *testing.T) {
	_, current := pkitest.Authority(t)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-48 * time.Hour).UTC().Truncate(time.Second)
	root := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "TEST ONLY expired node CA"}, NotBefore: past, NotAfter: past.Add(time.Hour), IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true, KeyUsage: x509.KeyUsageCertSign, SignatureAlgorithm: x509.ECDSAWithSHA256}
	rootDER, err := x509.CreateCertificate(rand.Reader, root, root, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	rootCert, err := x509.ParseCertificate(rootDER)
	if err != nil {
		t.Fatal(err)
	}
	nodeKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	// The leaf itself is still valid: only its CA has expired.
	leaf := &x509.Certificate{SerialNumber: big.NewInt(8), NotBefore: past, NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, BasicConstraintsValid: true, SignatureAlgorithm: x509.ECDSAWithSHA256, URIs: []*url.URL{{Scheme: "urn", Opaque: "fvpn:node:" + uuid.NewString()}, {Scheme: "urn", Opaque: "fvpn:incarnation:" + uuid.NewString()}}}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, rootCert, nodeKey.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	leafCert, err := x509.ParseCertificate(leafDER)
	if err != nil {
		t.Fatal(err)
	}
	rolling, err := current.WithRetired(rootDER)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = rolling.Verify(leafCert); err == nil {
		t.Fatal("expired retired CA authenticated a certificate")
	}
}
