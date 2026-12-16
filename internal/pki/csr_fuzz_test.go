package pki_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/x509"
	"crypto/x509/pkix"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/pki"
	"github.com/TED-H-com/Freedom-VPN/internal/pki/pkitest"
)

// FuzzAT28_CSRBoundary feeds ParseCSR the text a node sends to enroll or
// renew. Whatever it is given, ParseCSR must return, and a request it
// accepts carries only a self-signed P-256 key: no subject, no names and no
// extensions, so the CA alone chooses the certificate's identity (§16.2).
func FuzzAT28_CSRBoundary(f *testing.F) {
	k, good := pkitest.CSR(f)
	f.Add(good)
	f.Add(pkitest.CSRWith(f, k, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "node.example.invalid"}}))
	f.Add(pkitest.CSRWith(f, k, &x509.CertificateRequest{DNSNames: []string{"node.example.invalid"}}))
	f.Add(good + good)
	f.Fuzz(func(t *testing.T, input string) {
		csr, err := pki.ParseCSR(input)
		if err != nil {
			return
		}
		key, ok := csr.PublicKey.(*ecdsa.PublicKey)
		if !ok || key.Curve != elliptic.P256() {
			t.Fatalf("accepted a %T key", csr.PublicKey)
		}
		if len(input) > 8192 || csr.CheckSignature() != nil || csr.SignatureAlgorithm != x509.ECDSAWithSHA256 {
			t.Fatal("accepted an oversized or unsigned request")
		}
		if len(csr.Subject.Names) > 0 || len(csr.DNSNames)+len(csr.EmailAddresses)+len(csr.IPAddresses)+len(csr.URIs) > 0 || len(csr.Extensions) > 0 {
			t.Fatalf("accepted a request that names an identity: %+v", csr.Subject)
		}
	})
}
