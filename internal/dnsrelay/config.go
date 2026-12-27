// Package dnsrelay connects the node's loopback policy adapter to one
// operator-selected AdGuard Home over mutually authenticated HTTPS.
package dnsrelay

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/pkg/canonjson"
)

type Relay struct {
	central               bool
	listen, dns, upstream string
	peer                  netip.Addr
	serverTLS             *tls.Config
	transport             *http.Transport
}

// readFile rejects links, devices, oversized input and shared private keys.
// Protect the parent directories against writes by untrusted users.
func readFile(path string, private bool) []byte {
	if !filepath.IsAbs(path) {
		return nil
	}
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(st, actual) || private && actual.Mode().Perm()&0077 != 0 {
		return nil
	}
	buf, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil || len(buf) > 65536 {
		return nil
	}
	return buf
}

// Load pins both ends by address and name. Only central listens off loopback.
func Load(path string) (*Relay, error) {
	var cfg map[string]string
	data, err := canonjson.Canonicalize(readFile(path, false))
	if err != nil || json.Unmarshal(data, &cfg) != nil {
		return nil, errors.New("expected a JSON object with unique string fields")
	}
	central := cfg["role"] == "central"
	if !central && cfg["role"] != "exit" {
		return nil, errors.New("role must be central or exit")
	}
	remote, err := netip.ParseAddrPort(cfg["relay_addr"])
	if err != nil || !remote.Addr().Is4() || remote.Port() == 0 || (!remote.Addr().IsGlobalUnicast() && !remote.Addr().IsLoopback()) {
		return nil, errors.New("relay_addr needs a fixed IPv4 address and port")
	}
	for _, k := range []string{"admin_addr", "dns_addr"} {
		addr, err := netip.ParseAddrPort(cfg[k])
		if err != nil || !addr.Addr().Is4() || !addr.Addr().IsLoopback() || addr.Port() == 0 || addr == remote {
			return nil, errors.New("admin_addr and dns_addr need separate IPv4 loopback endpoints")
		}
	}
	if cfg["admin_addr"] == cfg["dns_addr"] {
		return nil, errors.New("admin_addr must differ from dns_addr")
	}
	n := 8
	var peer netip.Addr
	if central {
		n++
		peer, err = netip.ParseAddr(cfg["exit_ip"])
		if err != nil || !peer.Is4() || (!peer.IsGlobalUnicast() && !peer.IsLoopback()) {
			return nil, errors.New("exit_ip must be the exit's source IPv4 address")
		}
	}
	name := cfg["peer_name"]
	if len(cfg) != n || name == "" || strings.ContainsAny(name, "* \t\r\n") {
		return nil, errors.New("unexpected field or missing peer_name")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(readFile(cfg["ca_file"], false)) {
		return nil, errors.New("cannot load relay CA")
	}
	cert, err := tls.X509KeyPair(readFile(cfg["cert_file"], false), readFile(cfg["key_file"], true))
	if err != nil {
		return nil, errors.New("check certificate, matching private key and key permissions")
	}
	usage := x509.ExtKeyUsageClientAuth
	if central {
		usage = x509.ExtKeyUsageServerAuth
	}
	chain := x509.NewCertPool()
	for _, der := range cert.Certificate[1:] {
		c, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, errors.New("invalid intermediate certificate")
		}
		chain.AddCert(c)
	}
	if cert.Leaf == nil {
		cert.Leaf, err = x509.ParseCertificate(cert.Certificate[0])
		if err != nil {
			return nil, errors.New("invalid relay certificate")
		}
	}
	if _, err := cert.Leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: chain, KeyUsages: []x509.ExtKeyUsage{usage}}); err != nil {
		return nil, errors.New("check relay certificate validity, issuer and role")
	}
	t := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}}
	r := &Relay{central: central, dns: cfg["dns_addr"], peer: peer, transport: &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
		TLSHandshakeTimeout: 3 * time.Second, MaxConnsPerHost: 16, IdleConnTimeout: 15 * time.Second,
		DisableCompression: true, MaxResponseHeaderBytes: 16 << 10,
	}}
	if central {
		r.listen = remote.String()
		r.upstream = "http://" + cfg["admin_addr"]
		t.ClientCAs = roots
		t.ClientAuth = tls.RequireAndVerifyClientCert
		t.VerifyConnection = func(cs tls.ConnectionState) error {
			return cs.PeerCertificates[0].VerifyHostname(name)
		}
		r.serverTLS = t
	} else {
		r.listen = cfg["admin_addr"]
		r.upstream = "https://" + remote.String()
		t.RootCAs = roots
		t.ServerName = name
		r.transport.TLSClientConfig = t
	}
	return r, nil
}
