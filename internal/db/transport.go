package db

import (
	"net/netip"
	"strings"
)

// UnverifiedTransportWarning is what a service logs at startup and explains
// why -check-config and -check-connections reject the DSN.
const UnverifiedTransportWarning = "database connection can leave this host without verified TLS; for a database on another host use sslmode=verify-full with sslrootcert"

// UnverifiedNetworkTransport reports whether a connection made from dsn can
// leave this host without TLS that verifies the server's certificate and name.
// A Unix socket or a loopback host never leaves the host. Any other host needs
// sslmode=verify-full; require, verify-ca, prefer, allow and disable all count
// as unverified, and so does a host list in which any one host would. The
// check reads the configuration only: it opens no connection and resolves no
// name. Errors omit the DSN, which may contain credentials.
func UnverifiedNetworkTransport(dsn string) (bool, error) {
	pool, err := poolConfig(dsn, OpenOptions{})
	if err != nil {
		return false, err
	}
	cfg := pool.ConnConfig
	if unverified(cfg.Host, cfg.TLSConfig != nil && !cfg.TLSConfig.InsecureSkipVerify) {
		return true, nil
	}
	for _, f := range cfg.Fallbacks {
		if unverified(f.Host, f.TLSConfig != nil && !f.TLSConfig.InsecureSkipVerify) {
			return true, nil
		}
	}
	return false, nil
}

func unverified(host string, verifiedTLS bool) bool {
	return !localHost(host) && !verifiedTLS
}

func localHost(host string) bool {
	if strings.HasPrefix(host, "/") || host == "localhost" {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.Unmap().IsLoopback()
}
