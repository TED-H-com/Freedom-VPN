package main

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/pki"
	"github.com/TED-H-com/Freedom-VPN/internal/signing"
	"github.com/google/uuid"
)

const certKind = "fvpn-file-vault-node-ca-certificate-v1"

func (f fixture) certArgs(keyID, out string) []string {
	return []string{"node-ca-certificate", "-vault", f.dir, "-key-id", keyID, "-common-name", "Freedom VPN node CA (TEST ONLY)", "-validity", "30m", "-out", out}
}

// invokeCert runs node-ca-certificate and decodes its one result document.
func invokeCert(t *testing.T, c command, args []string, code int, outcome string) document {
	t.Helper()
	var out, errOut bytes.Buffer
	got := c.run(args, &out, &errOut)
	wantErr := ""
	switch code {
	case exitUsage:
		wantErr = "fvpn-vault-keys: " + usage + "\n"
	case exitUnavailable:
		wantErr = "fvpn-vault-keys: vault unavailable\n"
	case exitTimeout:
		wantErr = "fvpn-vault-keys: vault lock deadline exceeded\n"
	}
	if got != code || errOut.String() != wantErr {
		t.Fatalf("code=%d stderr=%q; want %d %q; stdout=%s", got, errOut.String(), code, wantErr, out.String())
	}
	var d document
	if outcome == "" {
		if out.Len() != 0 {
			t.Fatalf("unexpected document: %s", out.String())
		}
		return d
	}
	dec := json.NewDecoder(strings.NewReader(out.String()))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		t.Fatal("no result document", err)
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		t.Fatal("more than one document")
	}
	if d.Kind != certKind || d.Outcome != outcome || d.Message == "" || d.Change != nil {
		t.Fatalf("unexpected document: %+v", d)
	}
	if (outcome == "written") != (d.Certificate != nil) {
		t.Fatalf("certificate details: %+v", d)
	}
	return d
}

func readCertificate(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	block, rest := pem.Decode(raw)
	if block == nil || block.Type != "CERTIFICATE" || len(rest) != 0 {
		t.Fatal("certificate file is not one PEM certificate")
	}
	return block.Bytes
}

// The rollover a node CA needs: rotate the key conditionally, then write the
// new key's certificate. Control accepts that certificate for the new key.
func TestNodeCA_RotateThenWriteCertificate(t *testing.T) {
	ctx := context.Background()
	f := setup(t, signing.NodeCA)
	rotate := flagValue(f.args("rotate"), "purpose", "node-ca")
	d := invoke(t, command{}, rotate, exitOK, "applied")
	c := d.Change
	if c.Key.Purpose != signing.NodeCA || c.Key.State != "active" || c.Previous.ID != f.id || c.Previous.State != "retired" || c.OldRevision != 1 || c.NewRevision != 2 {
		t.Fatalf("rotation facts %+v", c)
	}
	if c.NodeTrust != "node_bundle_unchanged" || c.NoSigner || !strings.Contains(d.Message, "node-ca-certificate") {
		t.Fatalf("node CA rotation advice %+v %q", c, d.Message)
	}
	newID := c.Key.ID
	if _, err := f.p.CertificateSigner(ctx, f.id); err == nil {
		t.Fatal("retired node CA key still issues")
	}

	out := filepath.Join(t.TempDir(), "node-ca-2.pem")
	vaultBefore := manifest(t, f.dir)
	start := time.Now().UTC()
	d = invokeCert(t, command{}, f.certArgs(newID, out), exitOK, "written")
	end := time.Now().UTC()
	unchanged(t, f.dir, vaultBefore)
	info, err := os.Stat(out)
	if err != nil || info.Mode().Perm() != 0644 {
		t.Fatalf("certificate file mode %v %v", info, err)
	}
	der := readCertificate(t, out)
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := pki.NewCA(ctx, f.p, newID, der, time.Hour)
	if err != nil {
		t.Fatal("control refuses the written certificate:", err)
	}
	if ca.Issuer() != d.Certificate.SHA256 {
		t.Fatal("certificate_sha256 is not the issuer control stores")
	}
	key := getSnapshot(t, f.p).Keys[1]
	pub := sha256.Sum256(key.Public)
	cd := d.Certificate
	if cd.KeyID != newID || cd.CommonName != "Freedom VPN node CA (TEST ONLY)" || cd.PublicSHA256 != hex.EncodeToString(pub[:]) || !bytes.Equal(cert.RawSubjectPublicKeyInfo, key.Public) {
		t.Fatalf("certificate details %+v", cd)
	}
	if cert.Subject.CommonName != cd.CommonName || !cert.NotBefore.Equal(cd.NotBefore) || !cert.NotAfter.Equal(cd.NotAfter) || cert.NotAfter.Sub(cert.NotBefore) != 30*time.Minute {
		t.Fatalf("certificate window %v..%v, details %+v", cert.NotBefore, cert.NotAfter, cd)
	}
	if cert.NotBefore.Before(start.Truncate(time.Second)) || cert.NotBefore.After(end) || cert.NotAfter.After(key.NotAfter) {
		t.Fatal("certificate outside the key's window")
	}
	if !cert.IsCA || !cert.MaxPathLenZero || cert.KeyUsage != x509.KeyUsageCertSign|x509.KeyUsageCRLSign || len(cert.ExtKeyUsage) != 0 {
		t.Fatal("certificate is not a node CA")
	}

	// The new CA issues node certificates.
	nodeKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, nodeKey)
	if err != nil {
		t.Fatal(err)
	}
	id := pki.NodeIdentity{NodeID: uuid.New(), IncarnationID: uuid.New()}
	issued, err := ca.Issue(ctx, id, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csr})))
	if err != nil {
		t.Fatal("new node CA does not issue:", err)
	}
	if got, err := ca.Verify(issued.Certificate); err != nil || got != id {
		t.Fatal("issued certificate does not verify", err)
	}

	// The file is never replaced, and the vault stays as it was.
	certBefore, _ := os.ReadFile(out)
	invokeCert(t, command{}, f.certArgs(newID, out), exitNotApplied, "not_written")
	unchanged(t, f.dir, vaultBefore)
	if certAfter, _ := os.ReadFile(out); !bytes.Equal(certBefore, certAfter) {
		t.Fatal("existing certificate replaced")
	}
	if entries, _ := os.ReadDir(filepath.Dir(out)); len(entries) != 1 {
		t.Fatal("temporary file left behind")
	}
}

func TestNodeCA_CertificateRefusals(t *testing.T) {
	ctx := context.Background()
	f := setup(t, signing.NodeCA)
	lease, err := f.p.Rotate(ctx, signing.Lease, time.Hour, 0)
	if err != nil {
		t.Fatal(err)
	}
	retired, err := f.p.Rotate(ctx, signing.NodeCA, time.Hour, 0)
	if err != nil {
		t.Fatal(err)
	}
	// f.id is now retired; retired is the active node CA key.
	revoked := setup(t, signing.NodeCA)
	if err := revoked.p.Revoke(ctx, revoked.id); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, tc := range []struct {
		name string
		f    fixture
		args []string
	}{
		{"retired key", f, f.certArgs(f.id, filepath.Join(dir, "a.pem"))},
		{"unknown key", f, f.certArgs(uuid.NewString(), filepath.Join(dir, "b.pem"))},
		{"lease key", f, f.certArgs(lease, filepath.Join(dir, "c.pem"))},
		{"outlives the key", f, flagValue(f.certArgs(retired, filepath.Join(dir, "d.pem")), "validity", "2h")},
		{"revoked key", revoked, revoked.certArgs(revoked.id, filepath.Join(dir, "e.pem"))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := manifest(t, tc.f.dir)
			invokeCert(t, command{}, tc.args, exitRefused, "precondition_refused")
			unchanged(t, tc.f.dir, before)
			if entries, _ := os.ReadDir(dir); len(entries) != 0 {
				t.Fatal("refusal wrote a file")
			}
		})
	}

	// Outside the key's window by the clock, nothing is written either.
	for name, clock := range map[string]func() time.Time{
		"key expired":   func() time.Time { return time.Now().Add(2 * time.Hour) },
		"key not valid": func() time.Time { return time.Now().Add(-time.Hour) },
	} {
		t.Run(name, func(t *testing.T) {
			o, ok := parse(f.certArgs(retired, filepath.Join(dir, "f.pem")))
			if !ok {
				t.Fatal("arguments refused")
			}
			var stdout, stderr bytes.Buffer
			if code := nodeCACertificate(ctx, f.p, o, clock, &stdout, &stderr); code != exitRefused || stderr.Len() != 0 || !strings.Contains(stdout.String(), "precondition_refused") {
				t.Fatalf("code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
			}
			if entries, _ := os.ReadDir(dir); len(entries) != 0 {
				t.Fatal("refusal wrote a file")
			}
		})
	}
}

// otherSigner answers for a key that is not the vault's key.
type otherSigner struct {
	changeProvider
	signer crypto.Signer
}

func (p otherSigner) CertificateSigner(context.Context, string) (crypto.Signer, error) {
	return p.signer, nil
}

func TestNodeCA_CertificateProviderFailures(t *testing.T) {
	f := setup(t, signing.NodeCA)
	dir := t.TempDir()
	out := filepath.Join(dir, "ca.pem")
	invokeCert(t, withProvider(&faultProvider{changeProvider: f.p, readFail: true}), f.certArgs(f.id, out), exitUnavailable, "")
	foreign, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	invokeCert(t, withProvider(otherSigner{f.p, foreign}), f.certArgs(f.id, out), exitUnavailable, "")
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatal("failure wrote a file")
	}
}

func TestNodeCA_CertificateArguments(t *testing.T) {
	f := setup(t, signing.NodeCA)
	dir := t.TempDir()
	base := f.certArgs(f.id, filepath.Join(dir, "ca.pem"))
	cases := [][]string{
		append(append([]string{}, base...), "extra"),
		append(append([]string{}, base...), "-expect-revision", "1"),
		append(append([]string{}, base...), "-key-id", f.id),
		append(append([]string{}, base...), "-lock-timeout", "0"),
		flagValue(base, "key-id", "bad"),
		flagValue(base, "key-id", strings.ReplaceAll(f.id, "-", "")),
		flagValue(base, "common-name", ""),
		flagValue(base, "common-name", strings.Repeat("n", maxCommonName+1)),
		flagValue(base, "common-name", " leading space"),
		flagValue(base, "common-name", "line\nbreak"),
		flagValue(base, "common-name", "bad\xffutf8"),
		flagValue(base, "validity", "0"),
		flagValue(base, "validity", "500ms"),
		flagValue(base, "validity", "-1h"),
		flagValue(base, "validity", "bad"),
		flagValue(base, "out", ""),
		flagValue(base, "out", filepath.Join(f.dir, "ca.pem")),
		flagValue(base, "out", f.dir),
		flagValue(base, "out", dir+"/../ca.pem"),
		flagValue(base, "out", dir+string(filepath.Separator)),
	}
	for i := 1; i < len(base); i += 2 {
		without := append([]string{}, base[:i]...)
		cases = append(cases, append(without, base[i+2:]...))
	}
	before := manifest(t, f.dir)
	for i, a := range cases {
		t.Run(string(rune('A'+i)), func(t *testing.T) {
			invokeCert(t, command{}, a, exitUsage, "")
			unchanged(t, f.dir, before)
		})
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatal("usage error wrote a file")
	}
	if _, ok := parse(flagValue(base, "common-name", strings.Repeat("n", maxCommonName))); !ok {
		t.Fatal("longest common name refused")
	}
}

func emptyDir(t *testing.T, dir string) {
	t.Helper()
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("directory %s holds %d entries (%v)", dir, len(entries), err)
	}
}

// The certificate never lands in the vault directory, whatever symlink names it.
func TestNodeCA_CertificateNeverInsideTheVault(t *testing.T) {
	f := setup(t, signing.NodeCA)
	before := manifest(t, f.dir)
	alias := filepath.Join(t.TempDir(), "parent")
	if err := os.Symlink(filepath.Dir(f.dir), alias); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "vault-link")
	if err := os.Symlink(f.dir, link); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"vault named through a symlinked parent":     flagValue(f.certArgs(f.id, filepath.Join(f.dir, "ca.pem")), "vault", filepath.Join(alias, "vault")),
		"output directory is a symlink to the vault": f.certArgs(f.id, filepath.Join(link, "ca.pem")),
	} {
		t.Run(name, func(t *testing.T) {
			invokeCert(t, command{}, args, exitUsage, "")
			unchanged(t, f.dir, before)
		})
	}
	// The same symlinked vault name still works with an output outside it.
	out := filepath.Join(t.TempDir(), "ca.pem")
	invokeCert(t, command{}, flagValue(f.certArgs(f.id, out), "vault", filepath.Join(alias, "vault")), exitOK, "written")
	unchanged(t, f.dir, before)
}

func TestNodeCA_CertificateMissingDirectoryAndHeldLock(t *testing.T) {
	f := setup(t, signing.NodeCA)
	before := manifest(t, f.dir)
	invokeCert(t, command{}, f.certArgs(f.id, filepath.Join(t.TempDir(), "missing", "ca.pem")), exitNotApplied, "not_written")
	unchanged(t, f.dir, before)

	lock, err := os.OpenFile(filepath.Join(f.dir, "lock"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	args := append(f.certArgs(f.id, filepath.Join(dir, "ca.pem")), "-lock-timeout", "20ms")
	invokeCert(t, command{}, args, exitTimeout, "")
	emptyDir(t, dir)
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	// Once the lock is free the write goes ahead under the default lock
	// timeout; 20ms covers the whole command and a loaded runner can miss it.
	invokeCert(t, command{}, f.certArgs(f.id, filepath.Join(dir, "ca.pem")), exitOK, "written")
	unchanged(t, f.dir, before)
}

// The certificate may end exactly when the key does, and not a second later.
func TestNodeCA_CertificateEndsWithTheKey(t *testing.T) {
	ctx := context.Background()
	f := setup(t, signing.NodeCA)
	end := time.Now().UTC().Add(30 * time.Minute).Truncate(time.Second)
	p := &faultProvider{changeProvider: f.p, alterSnapshot: func(s *signing.FileSnapshot) {
		for i := range s.Keys {
			if s.Keys[i].ID == f.id {
				s.Keys[i].NotAfter = end
			}
		}
	}}
	dir := t.TempDir()
	for _, tc := range []struct {
		name  string
		start time.Time
		code  int
	}{{"one second late", end.Add(-10*time.Minute + time.Second), exitRefused}, {"exactly at the end", end.Add(-10 * time.Minute), exitOK}} {
		t.Run(tc.name, func(t *testing.T) {
			o, ok := parse(flagValue(f.certArgs(f.id, filepath.Join(dir, "ca.pem")), "validity", "10m"))
			if !ok {
				t.Fatal("arguments refused")
			}
			var stdout, stderr bytes.Buffer
			code := nodeCACertificate(ctx, p, o, func() time.Time { return tc.start }, &stdout, &stderr)
			if code != tc.code || stderr.Len() != 0 {
				t.Fatalf("code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
			}
		})
	}
	cert, err := x509.ParseCertificate(readCertificate(t, filepath.Join(dir, "ca.pem")))
	if err != nil || !cert.NotAfter.Equal(end) {
		t.Fatalf("certificate ends %v, want %v (%v)", cert.NotAfter, end, err)
	}
	if _, ok := parse(flagValue(f.certArgs(f.id, filepath.Join(dir, "x.pem")), "validity", "1.5s")); ok {
		t.Fatal("fraction of a second accepted")
	}
}

// signerRace changes the vault, or waits out the lock deadline, after the
// command has read its snapshot.
type signerRace struct {
	changeProvider
	vault    *signing.FileProvider
	early    bool // rotate before the signer is handed out
	deadline bool // block in Sign until the command's deadline
}

type raceSigner struct {
	crypto.Signer
	ctx  context.Context
	race signerRace
}

func (p signerRace) CertificateSigner(ctx context.Context, id string) (crypto.Signer, error) {
	if p.early {
		if _, err := p.vault.Rotate(context.Background(), signing.NodeCA, time.Hour, 0); err != nil {
			return nil, err
		}
	}
	s, err := p.changeProvider.CertificateSigner(ctx, id)
	if err != nil {
		return nil, err
	}
	return raceSigner{s, ctx, p}, nil
}

func (s raceSigner) Sign(r io.Reader, digest []byte, opts crypto.SignerOpts) ([]byte, error) {
	if s.race.deadline {
		<-s.ctx.Done()
		return nil, s.ctx.Err()
	}
	if !s.race.early {
		if _, err := s.race.vault.Rotate(context.Background(), signing.NodeCA, time.Hour, 0); err != nil {
			return nil, err
		}
	}
	return s.Signer.Sign(r, digest, opts)
}

func TestNodeCA_CertificateKeyChangesOrDeadline(t *testing.T) {
	for _, tc := range []struct {
		name    string
		race    func(f fixture) signerRace
		timeout string
		code    int
		outcome string
	}{
		{"key rotated before the signer", func(f fixture) signerRace { return signerRace{f.p, f.p, true, false} }, "5s", exitRefused, "precondition_refused"},
		{"key rotated before signing", func(f fixture) signerRace { return signerRace{f.p, f.p, false, false} }, "5s", exitRefused, "precondition_refused"},
		{"deadline while signing", func(f fixture) signerRace { return signerRace{f.p, f.p, false, true} }, "50ms", exitTimeout, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t, signing.NodeCA)
			dir := t.TempDir()
			args := append(f.certArgs(f.id, filepath.Join(dir, "ca.pem")), "-lock-timeout", tc.timeout)
			invokeCert(t, withProvider(tc.race(f)), args, tc.code, tc.outcome)
			emptyDir(t, dir)
		})
	}
}
