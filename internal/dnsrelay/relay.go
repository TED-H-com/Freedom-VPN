package dnsrelay

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"time"

	"golang.org/x/net/netutil"
)

// Both ends enforce the applier's method/path pairs. No browser pages,
// generic HTTP forwarding, redirects, cookies or proxy environment.
var adminRoutes = map[string]string{
	"/control/dns_info":               "GET",
	"/control/filtering/status":       "GET",
	"/control/querylog/config":        "GET",
	"/control/stats/config":           "GET",
	"/control/safesearch/status":      "GET",
	"/control/querylog/config/update": "PUT",
	"/control/stats/config/update":    "PUT",
	"/control/safesearch/settings":    "PUT",
	"/control/filtering/config":       "POST",
	"/control/dns_config":             "POST",
	"/control/filtering/set_rules":    "POST",
	"/control/filtering/remove_url":   "POST",
	"/control/cache_clear":            "POST",
}

const (
	adminLimit    = 4 << 20
	wireLimit     = 65535
	questionLimit = 271 // Header, name (up to 255 wire bytes), type and class.
	dnsType       = "application/dns-message"
)

// The caller chooses the path from fixed routes. Rebuild each request so
// user-supplied hosts, forwarding headers and request framing cannot cross.
func (r *Relay) exchange(ctx context.Context, method, path, auth, contentType string, data []byte, limit int) (int, []byte) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, r.upstream+path, bytes.NewReader(data))
	if err != nil {
		return http.StatusBadGateway, nil
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	if len(data) > 0 {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := r.transport.RoundTrip(req)
	if err != nil {
		return http.StatusBadGateway, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return resp.StatusCode, nil
		}
		return http.StatusBadGateway, nil
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil || len(b) > limit {
		return http.StatusBadGateway, nil
	}
	return resp.StatusCode, b
}

func (r *Relay) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	// Even errors on these machine-only endpoints must not be interpreted as pages.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "no-store")
	path := req.RequestURI
	if r.central && req.Method == "POST" && (path == "/dns/udp" || path == "/dns/tcp") {
		raw, err := io.ReadAll(http.MaxBytesReader(w, req.Body, questionLimit))
		q := canonicalQuestion(raw)
		if err != nil || req.Header.Get("Content-Type") != dnsType || q == nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		answer := r.resolve(req.Context(), path[5:], q)
		if answer == nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", dnsType)
		w.Header().Set("Content-Disposition", "attachment")
		_, _ = w.Write(answer)
		return
	}
	if adminRoutes[path] != req.Method {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if u, p, ok := req.BasicAuth(); !ok || u == "" || p == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, req.Body, adminLimit))
	if err != nil {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	if req.Method == "GET" && len(data) > 0 || req.Method != "GET" && req.Header.Get("Content-Type") != "application/json" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	status, body := r.exchange(req.Context(), req.Method, path, req.Header.Get("Authorization"), "application/json", data, adminLimit)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// Reject other sources before allocating TLS state.
type peerListener struct {
	net.Listener
	ip netip.Addr
}

func (l peerListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		ip := c.RemoteAddr().(*net.TCPAddr).AddrPort().Addr().Unmap()
		if ip == l.ip || !l.ip.IsValid() && ip.IsLoopback() {
			return c, nil
		}
		c.Close()
	}
}

// Run binds every required socket before serving. Loss of any listener
// stops the whole service so systemd can restart it as a unit.
func (r *Relay) Run(ctx context.Context) error {
	listener, err := net.Listen("tcp4", r.listen)
	if err != nil {
		return errors.New("cannot listen on relay HTTP endpoint")
	}
	defer listener.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer r.transport.CloseIdleConnections()
	var udp net.PacketConn
	var tcp net.Listener
	if r.central {
		listener = tls.NewListener(peerListener{listener, r.peer}, r.serverTLS)
	} else {
		listener = peerListener{Listener: listener}
		udp, err = net.ListenPacket("udp4", r.dns)
		if err != nil {
			return errors.New("cannot listen on local UDP DNS endpoint")
		}
		defer udp.Close()
		tcp, err = net.Listen("tcp4", r.dns)
		if err != nil {
			return errors.New("cannot listen on local TCP DNS endpoint")
		}
		defer tcp.Close()
	}
	s := &http.Server{
		Handler:           r,
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      12 * time.Second,
		IdleTimeout:       15 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          log.New(io.Discard, "", 0),
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	defer s.Close()
	done := make(chan struct{}, 3)
	go func() { _ = s.Serve(netutil.LimitListener(listener, 16)); done <- struct{}{} }()
	if !r.central {
		go func() { r.serveTCP(ctx, tcp); done <- struct{}{} }()
		go func() { r.serveUDP(ctx, udp); done <- struct{}{} }()
	}
	select {
	case <-ctx.Done():
		return nil
	case <-done:
		return errors.New("relay listener stopped")
	}
}
