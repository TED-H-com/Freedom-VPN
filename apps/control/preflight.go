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
	data, err := readPEM(path, "agent_ca_file", errors.New("cannot read agent CA"))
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

// Every TLS chain, private key and agent CA bundle is a regular file of at
// most 1 MiB, both at startup and on rotation. Never expose the file path.
func readPEM(path, setting string, unreadable error) ([]byte, error) {
	data, err := secretfile.Read(path, 1<<20, 0)
	if err == nil {
		return data, nil
	}
	if errors.Is(err, secretfile.ErrTooLarge) || errors.Is(err, secretfile.ErrNotRegular) {
		return nil, &config.SettingError{Name: setting, Err: errors.New("must be a regular PEM file of at most 1 MiB")}
	}
	return nil, unreadable
}
