package control

import (
	"crypto/x509"
	"errors"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/secretfile"
)

// Check validity as well as key agreement before systemd starts control.
func checkIdentity(c config.Config) error {
	identity, err := loadServerIdentity(c.TLSCertificateFile, c.TLSKeyFile)
	if err != nil {
		return err
	}
	now := time.Now()
	for _, raw := range identity.certificate().Certificate {
		cert, err := x509.ParseCertificate(raw)
		switch {
		case err != nil:
			return errIdentityNotAPair
		case now.Before(cert.NotBefore):
			return errIdentityNotYet
		case !now.Before(cert.NotAfter):
			return errIdentityExpired
		}
	}
	return nil
}

func checkAgentCA(path string) error {
	data, err := readPEM(path, errAgentCABounds, errors.New("cannot read agent CA"))
	if err != nil {
		return err
	}
	roots, err := parseAgentCA(data)
	if err != nil {
		return errors.New("invalid agent CA")
	}
	if !hasCurrentAgentCA(roots, time.Now()) {
		return errors.New("no currently valid agent CA")
	}
	return nil
}

// Stable per-setting errors let the reloaders recognize an unchanged
// failure across polls and report a new failure after recovery.
var (
	errPEMBounds     = errors.New("must be a regular PEM file of at most 1 MiB")
	errAgentCABounds = &config.SettingError{Name: "agent_ca_file", Err: errPEMBounds}
	errTLSKeyBounds  = &config.SettingError{Name: "tls_key_file", Err: errPEMBounds}
	errTLSCertBounds = &config.SettingError{Name: "tls_certificate_file", Err: errPEMBounds}
)

// Every TLS chain, private key and agent CA bundle is a regular file of at
// most 1 MiB, both at startup and on rotation. Never expose the file path.
func readPEM(path string, bounds, unreadable error) ([]byte, error) {
	data, err := secretfile.Read(path, 1<<20, 0)
	if err == nil {
		return data, nil
	}
	if errors.Is(err, secretfile.ErrTooLarge) || errors.Is(err, secretfile.ErrNotRegular) {
		return nil, bounds
	}
	return nil, unreadable
}
