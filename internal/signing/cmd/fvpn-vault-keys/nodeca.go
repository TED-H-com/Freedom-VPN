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
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/TED-H-com/Freedom-VPN/internal/signing"
	"golang.org/x/sys/unix"
)

// maxCommonName is the X.509 upper bound for a common name (RFC 5280).
const maxCommonName = 64

var (
	errKeyMismatch = errors.New("signer does not hold the vault key")
	errInVault     = errors.New("output directory is inside the vault")
)

type certificateDetails struct {
	KeyID        string    `json:"key_id"`
	CommonName   string    `json:"common_name"`
	NotBefore    time.Time `json:"not_before"`
	NotAfter     time.Time `json:"not_after"`
	SHA256       string    `json:"certificate_sha256"`
	PublicSHA256 string    `json:"public_sha256"`
}

func commonName(s string) bool {
	if s == "" || len(s) > maxCommonName || !utf8.ValidString(s) || strings.TrimSpace(s) != s {
		return false
	}
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

// outsideVault is the name check made while parsing. The write itself checks
// the directory it opened against the vault directory, through symlinks.
func outsideVault(vault, out string) bool {
	if out == "" || hasParentElement(out) || strings.HasSuffix(out, string(filepath.Separator)) {
		return false
	}
	if b := filepath.Base(out); b == "." || b == string(filepath.Separator) {
		return false
	}
	v, err := filepath.Abs(vault)
	if err != nil {
		return false
	}
	o, err := filepath.Abs(out)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(v, o)
	return err == nil && (rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// usableNodeCA returns the key record when id is the active node-ca key at now.
func usableNodeCA(s signing.FileSnapshot, id string, now time.Time) *signing.KeyRecord {
	for i := range s.Keys {
		k := &s.Keys[i]
		if k.ID != id {
			continue
		}
		if k.Purpose != signing.NodeCA || k.State != "active" || now.Before(k.NotBefore) || !now.Before(k.NotAfter) {
			return nil
		}
		return k
	}
	return nil
}

// nodeCACertificate writes a self-signed CA certificate for the active node-ca
// key. It changes nothing in the vault, and the certificate never outlives the
// key. The private key stays in the provider.
func nodeCACertificate(ctx context.Context, p changeProvider, o options, clock func() time.Time, stdout, stderr io.Writer) int {
	d := base(o)
	refused := func() int {
		d.Outcome, d.Message = "precondition_refused", "Nothing written. The key must be the active node-ca key, within its validity, and the certificate must end before the key does. Run fvpn-vault inspect before deciding what to do next."
		return writeResult(stdout, stderr, d, exitRefused)
	}
	s, err := p.Snapshot(ctx)
	if err != nil {
		return providerFailure(stderr, err)
	}
	now := clock().UTC()
	notBefore := now.Truncate(time.Second)
	notAfter := notBefore.Add(o.validity)
	key := usableNodeCA(s, o.keyID, now)
	if key == nil || notAfter.After(key.NotAfter) {
		return refused()
	}
	der, err := func() ([]byte, error) {
		signer, err := p.CertificateSigner(ctx, o.keyID)
		if err != nil {
			return nil, err
		}
		return createNodeCA(signer, o.commonName, notBefore, notAfter, key.Public)
	}()
	if err != nil {
		if ctx.Err() != nil {
			return providerFailure(stderr, ctx.Err())
		}
		if errors.Is(err, errKeyMismatch) {
			return fail(stderr, exitUnavailable, "vault unavailable")
		}
		// The key may have changed since the snapshot; refuse when it did.
		s, readErr := p.Snapshot(ctx)
		if readErr != nil {
			return providerFailure(stderr, readErr)
		}
		if usableNodeCA(s, o.keyID, clock().UTC()) == nil {
			return refused()
		}
		return fail(stderr, exitUnavailable, "vault unavailable")
	}
	raw := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	written, durable, err := writeCertificate(o.vault, o.out, raw)
	if errors.Is(err, errInVault) {
		return fail(stderr, exitUsage, usage)
	}
	if !written {
		d.Outcome, d.Message = "not_written", "Certificate file not written; nothing changed in the vault. Name a new file, in an existing directory outside the vault, that does not exist yet."
		return writeResult(stdout, stderr, d, exitNotApplied)
	}
	sum := sha256.Sum256(der)
	pub := sha256.Sum256(key.Public)
	d.Certificate = &certificateDetails{KeyID: key.ID, CommonName: o.commonName, NotBefore: notBefore, NotAfter: notAfter, SHA256: hex.EncodeToString(sum[:]), PublicSHA256: hex.EncodeToString(pub[:])}
	if !durable {
		d.Outcome, d.ReadBack = "durability_not_confirmed", "failed"
		d.Message = "Certificate file created but not confirmed on disk as written. Compare its SHA-256 with certificate_sha256 before using it; do not write it again under the same name."
		return writeResult(stdout, stderr, d, exitDurability)
	}
	d.Outcome = "written"
	d.Message = "Node CA certificate written. Point nodes.ca_certificate_file and ca_key_id at it, list the previous certificate in retired_ca_certificate_files and keep both in agent_ca_file, then restart control and the worker."
	return writeResult(stdout, stderr, d, exitOK)
}

// createNodeCA builds the certificate control accepts as a node CA (pki.NewCA):
// self-signed P-256, a CA, allowed to sign certificates, on the vault key. It
// checks the result against the key record before anything is written.
func createNodeCA(signer crypto.Signer, cn string, notBefore, notAfter time.Time, public []byte) ([]byte, error) {
	got, err := x509.MarshalPKIXPublicKey(signer.Public())
	if err != nil || !bytes.Equal(got, public) {
		return nil, errKeyMismatch
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, err
	}
	t := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: cn}, NotBefore: notBefore, NotAfter: notAfter, IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign, SignatureAlgorithm: x509.ECDSAWithSHA256}
	der, err := x509.CreateCertificate(rand.Reader, t, t, signer.Public(), signer)
	if err != nil {
		return nil, err
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, errKeyMismatch
	}
	pub, ok := c.PublicKey.(*ecdsa.PublicKey)
	if !ok || pub.Curve != elliptic.P256() || !c.IsCA || !c.BasicConstraintsValid || c.KeyUsage&x509.KeyUsageCertSign == 0 || c.CheckSignatureFrom(c) != nil || !bytes.Equal(c.RawSubjectPublicKeyInfo, public) {
		return nil, errKeyMismatch
	}
	return der, nil
}

func randomSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, new(big.Int).Sub(limit, big.NewInt(1)))
	if err != nil {
		return nil, err
	}
	return serial.Add(serial, big.NewInt(1)), nil
}

// writeCertificate opens the output directory once and works only through that
// descriptor. It refuses a directory that is the vault or lies below it (found
// through any symlink or bind mount by comparing device and inode), writes a
// temporary file, links it to the new name (link refuses an existing name, so
// nothing is ever replaced), syncs the directory and reads the file back.
// written reports whether the name now exists with our file; durable whether
// the sync and the read-back confirmed it.
func writeCertificate(vault, out string, raw []byte) (written, durable bool, err error) {
	dir, err := os.Open(filepath.Dir(out))
	if err != nil {
		return false, false, err
	}
	defer dir.Close()
	dfd := int(dir.Fd())
	in, err := belowVault(vault, dfd)
	if err != nil {
		return false, false, err
	}
	if in {
		return false, false, errInVault
	}
	name := filepath.Base(out)
	var b [12]byte
	if _, err = rand.Read(b[:]); err != nil {
		return false, false, err
	}
	tmp := ".node-ca-" + hex.EncodeToString(b[:])
	fd, err := unix.Openat(dfd, tmp, unix.O_CREAT|unix.O_EXCL|unix.O_WRONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return false, false, err
	}
	defer unix.Unlinkat(dfd, tmp, 0)
	f := os.NewFile(uintptr(fd), tmp)
	err = f.Chmod(0644)
	if err == nil {
		_, err = f.Write(raw)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return false, false, err
	}
	if err = unix.Linkat(dfd, tmp, dfd, name, 0); err != nil {
		return false, false, err
	}
	if unix.Fsync(dfd) != nil {
		return true, false, nil
	}
	rfd, err := unix.Openat(dfd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return true, false, nil
	}
	rf := os.NewFile(uintptr(rfd), name)
	defer rf.Close()
	back, err := io.ReadAll(io.LimitReader(rf, int64(len(raw))+1))
	return true, err == nil && bytes.Equal(back, raw), nil
}

// belowVault walks from the opened directory up to the root through "..",
// comparing each directory with the vault directory by device and inode.
func belowVault(vault string, dfd int) (bool, error) {
	var v unix.Stat_t
	if err := unix.Stat(vault, &v); err != nil {
		return false, err
	}
	cur, err := unix.Dup(dfd)
	if err != nil {
		return false, err
	}
	defer func() { unix.Close(cur) }()
	for {
		var st unix.Stat_t
		if err := unix.Fstat(cur, &st); err != nil {
			return false, err
		}
		if st.Dev == v.Dev && st.Ino == v.Ino {
			return true, nil
		}
		parent, err := unix.Openat(cur, "..", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
		if err != nil {
			return false, err
		}
		unix.Close(cur)
		cur = parent
		var ps unix.Stat_t
		if err := unix.Fstat(cur, &ps); err != nil {
			return false, err
		}
		if ps.Dev == st.Dev && ps.Ino == st.Ino {
			return false, nil
		}
	}
}
