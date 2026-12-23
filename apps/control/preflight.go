package control

import (
	"crypto/x509"
	"errors"
	"os"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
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
	data, err := os.ReadFile(path)
	if err != nil {
		return errors.New("cannot read agent CA")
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
