//go:build integration

package httpwire_test

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"log/slog"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/enrollment"
	"github.com/TED-H-com/Freedom-VPN/internal/nodes/httpwire"
	"github.com/TED-H-com/Freedom-VPN/internal/nodes/nodestest"
	"github.com/TED-H-com/Freedom-VPN/internal/pki"
	"github.com/TED-H-com/Freedom-VPN/internal/pki/pkitest"
	"github.com/TED-H-com/Freedom-VPN/internal/signing"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/google/uuid"
)

// Open reads retired_ca_certificate_files, so a node enrolled under the old
// node CA authenticates and renews onto the new CA after control restarts
// with the new CA active.
func TestNodeCARollover_OpenTrustsRetiredCAFiles(t *testing.T) {
	ctx := t.Context()
	pool := dbtest.New(t)
	n := nodestest.New(t, nodestest.NetBird{}).Nodes
	before, e := httpwire.Open(ctx, pool, n, nil)
	if e != nil {
		t.Fatal(e)
	}
	token, e := before.Enrollment.CreateEnrollment(ctx, enrollment.Command{Principal: "admin:" + uuid.NewString(), Key: uuid.New()}, api.EnrollmentCreateRequest{Delivery: "installer"})
	if e != nil {
		t.Fatal(e)
	}
	request, _ := pkitest.Request(t)
	enrolled, e := before.Enrollment.Enroll(ctx, mustValue(t, token.Token), request)
	if e != nil {
		t.Fatal(e)
	}
	oldCert := pkitest.Certificate(t, enrolled.Response.CertificatePem)

	vault, ok := before.Provider.(*signing.FileProvider)
	if !ok {
		t.Fatal("runtime provider is not the file provider")
	}
	key, e := vault.Rotate(ctx, signing.NodeCA, 48*time.Hour, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	der, e := pki.CreateDevCA(ctx, vault, key, 48*time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	newCAFile := writeFixture(t, dir, "node-ca-2.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	rolled := n
	rolled.CACertificateFile, rolled.CAKeyID = newCAFile, key
	if e = rolled.Validate(); e != nil {
		t.Fatal(e)
	}
	strict, e := httpwire.Open(ctx, pool, rolled, nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = strict.PKI.Authenticate(ctx, oldCert); e == nil {
		t.Fatal("new CA alone accepted the old node certificate")
	}
	rolled.RetiredCACertificateFiles = []string{n.CACertificateFile}
	after, e := httpwire.Open(ctx, pool, rolled, nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = after.PKI.Authenticate(ctx, oldCert); e != nil {
		t.Fatal("retired CA file not trusted", e)
	}
	_, csr := pkitest.CSR(t)
	renewed, e := after.PKI.Renew(ctx, oldCert, api.CertificateRenewRequest{NodeId: enrolled.Response.NodeId, NodeIncarnationId: request.NodeIncarnationId, RenewalRequestId: uuid.New(), CsrPem: csr})
	if e != nil {
		t.Fatal(e)
	}
	newCA, e := x509.ParseCertificate(der)
	if e != nil {
		t.Fatal(e)
	}
	newCert := pkitest.Certificate(t, renewed.CertificatePem)
	if newCert.CheckSignatureFrom(newCA) != nil {
		t.Fatal("renewal not issued by the new CA")
	}
	if _, e = strict.PKI.Authenticate(ctx, newCert); e != nil {
		t.Fatal("renewed node refused once the old CA is dropped", e)
	}
}

func TestNodeCARollover_OpenRefusesBadRetiredCAFiles(t *testing.T) {
	ctx := t.Context()
	pool := dbtest.New(t)
	n := nodestest.New(t, nodestest.NetBird{}).Nodes
	active, e := os.ReadFile(n.CACertificateFile)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := httpwire.Open(ctx, pool, n, nil); e != nil {
		t.Fatal("fixture does not open without retired CAs", e)
	}
	dir := t.TempDir()
	for name, tc := range map[string]struct{ path, want string }{
		"missing":          {filepath.Join(dir, "missing.pem"), "cannot read"},
		"not PEM":          {writeFixture(t, dir, "not.pem", []byte("TEST ONLY not a certificate")), "invalid retired node CA PEM"},
		"two blocks":       {writeFixture(t, dir, "two.pem", append(append([]byte{}, active...), active...)), "invalid retired node CA PEM"},
		"copy of active":   {writeFixture(t, dir, "copy.pem", active), "listed twice"},
		"private key type": {writeFixture(t, dir, "key.pem", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("TEST ONLY")})), "invalid retired node CA PEM"},
	} {
		t.Run(name, func(t *testing.T) {
			c := n
			c.RetiredCACertificateFiles = []string{tc.path}
			_, e := httpwire.Open(ctx, pool, c, nil)
			if e == nil || !strings.Contains(e.Error(), tc.want) || strings.Contains(e.Error(), tc.path) || !strings.Contains(e.Error(), "retired_ca_certificate_files[0]") {
				t.Fatalf("want a path-free indexed error with %q", tc.want)
			}
		})
	}
}

// An expired retired CA does not stop startup; it authenticates nothing, and
// control says so once at startup.
func TestNodeCARollover_OpenWarnsAboutExpiredRetiredCA(t *testing.T) {
	ctx := t.Context()
	pool := dbtest.New(t)
	n := nodestest.New(t, nodestest.NetBird{}).Nodes
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	past := time.Now().Add(-48 * time.Hour).UTC().Truncate(time.Second)
	root := &x509.Certificate{SerialNumber: big.NewInt(9), Subject: pkix.Name{CommonName: "TEST ONLY expired node CA"}, NotBefore: past, NotAfter: past.Add(time.Hour), IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true, KeyUsage: x509.KeyUsageCertSign, SignatureAlgorithm: x509.ECDSAWithSHA256}
	der, e := x509.CreateCertificate(rand.Reader, root, root, key.Public(), key)
	if e != nil {
		t.Fatal(e)
	}
	n.RetiredCACertificateFiles = []string{writeFixture(t, t.TempDir(), "MARK-expired.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))}
	logs := new(bytes.Buffer)
	if _, e = httpwire.Open(ctx, pool, n, slog.New(slog.NewTextHandler(logs, nil))); e != nil {
		t.Fatal(e)
	}
	if strings.Count(logs.String(), "retired node CA certificate is not valid now") != 1 || strings.Contains(logs.String(), "MARK-") || !strings.Contains(logs.String(), "retired_ca_certificate_files[0]") {
		t.Fatalf("expired retired CA not reported: %s", logs.String())
	}
}
