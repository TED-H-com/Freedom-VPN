// Command fvpn-e2e-origin serves release artifacts over HTTPS (§13.4).
// The address 192.0.3.10 is a routable unicast that the release fetcher
// accepts: RFC1918, loopback, documentation and CGNAT ranges are refused.
package main

import (
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/tests/e2e/internal/dnsrelay"
)

func main() {
	dnsTraceRole := flag.String("dns-trace-role", "", "TEST ONLY primary, secondary or authority metadata trace")
	dnsUpstream := flag.String("dns-upstream", "", "TEST ONLY DNS-only relay to the filtering resolver")
	udpAddr := flag.String("probe-udp-addr", "", "TEST ONLY authenticated UDP probe listener")
	memberTCP := flag.String("member-tcp-addr", "", "TEST ONLY persistent member TCP echo")
	memberUDP := flag.String("member-udp-addr", "", "TEST ONLY authenticated member UDP echo")
	addr := flag.String("addr", ":443", "listen address")
	cert := flag.String("cert", "", "TLS certificate")
	key := flag.String("key", "", "TLS private key")
	dir := flag.String("dir", "/var/lib/releases", "artifact root")
	secretFile := flag.String("secret-file", "", "upload secret")
	flag.Parse()
	noticeLabService()
	if *dnsUpstream != "" {
		var err error
		if *dnsTraceRole != "" {
			if *dnsTraceRole != "primary" && *dnsTraceRole != "secondary" && *dnsTraceRole != "authority" {
				os.Exit(2)
			}
			if os.MkdirAll("/var/lib/fvpn-dns", 0700) != nil {
				os.Exit(1)
			}
			f, e := os.OpenFile("/var/lib/fvpn-dns/events.jsonl", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
			if e != nil {
				os.Exit(1)
			}
			_ = f.Close()
			err = dnsrelay.ServeObserved(*addr, *dnsUpstream, "", &dnsrelay.Trace{Role: *dnsTraceRole, Path: "/var/lib/fvpn-dns/events.jsonl"})
		} else {
			err = dnsrelay.Serve(*addr, *dnsUpstream, "")
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "DNS relay failed")
			os.Exit(1)
		}
		return
	}
	if *cert == "" || *key == "" || *secretFile == "" {
		fmt.Fprintln(os.Stderr, "fvpn-e2e-origin: cert, key and secret are required")
		os.Exit(2)
	}
	secret, err := os.ReadFile(*secretFile)
	if err != nil || strings.TrimSpace(string(secret)) == "" {
		fmt.Fprintln(os.Stderr, "fvpn-e2e-origin: secret")
		os.Exit(1)
	}
	token := strings.TrimSpace(string(secret))
	if err := os.MkdirAll(*dir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "fvpn-e2e-origin: directory")
		os.Exit(1)
	}
	root, err := os.OpenRoot(*dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fvpn-e2e-origin: directory")
		os.Exit(1)
	}
	defer root.Close()
	mux := http.NewServeMux()
	probe := &trafficProbe{}
	probe.register(mux, token)
	if *udpAddr != "" {
		conn, err := net.ListenPacket("udp4", *udpAddr)
		if err != nil {
			fmt.Fprintln(os.Stderr, "fvpn-e2e-origin: probe listener")
			os.Exit(1)
		}
		defer conn.Close()
		go probe.serveUDP(conn, []byte(token))
	}
	// Member echo is a different listener from the updater probe. UDP replies
	// require a device the TCP hello registered.
	echo := newMemberEcho()
	if *memberTCP != "" {
		ln, err := net.Listen("tcp4", *memberTCP)
		if err != nil {
			fmt.Fprintln(os.Stderr, "fvpn-e2e-origin: member tcp")
			os.Exit(1)
		}
		defer ln.Close()
		go echo.serveTCP(ln)
	}
	if *memberUDP != "" {
		conn, err := net.ListenPacket("udp4", *memberUDP)
		if err != nil {
			fmt.Fprintln(os.Stderr, "fvpn-e2e-origin: member udp")
			os.Exit(1)
		}
		defer conn.Close()
		go echo.serveUDP(conn, []byte(token))
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		probe.observe(r)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	registerObjects(mux, root, token)
	srv := &http.Server{
		Addr: *addr, Handler: mux,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12},
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second,
	}
	if err := srv.ListenAndServeTLS(*cert, *key); err != nil {
		fmt.Fprintln(os.Stderr, "fvpn-e2e-origin: stopped")
		os.Exit(1)
	}
}

func registerObjects(mux *http.ServeMux, root *os.Root, token string) {
	// Release and feed directories are identifiers. Only the final file
	// may have extensions (including .tar.zst). Never normalize bad input.
	objectName := regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9_-]*/)*[A-Za-z0-9][A-Za-z0-9_-]*(\.[A-Za-z0-9_-]+)*$`)
	mux.HandleFunc("PUT /e2e/object", func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-E2E-Secret")), []byte(token)) != 1 {
			http.Error(w, "unauthorized\n", http.StatusUnauthorized)
			return
		}
		name := r.URL.Query().Get("name")
		if !objectName.MatchString(name) || !filepath.IsLocal(name) {
			http.Error(w, "bad path\n", http.StatusBadRequest)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 64<<20+1))
		if err != nil || len(body) == 0 || len(body) > 64<<20 {
			http.Error(w, "bad body\n", http.StatusBadRequest)
			return
		}
		if err := root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			http.Error(w, "unavailable\n", http.StatusInternalServerError)
			return
		}
		// Stage under an exclusive, non-public name, even for concurrent
		// replacements of the same object.
		tmp := ".upload-" + rand.Text()
		f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			http.Error(w, "unavailable\n", http.StatusInternalServerError)
			return
		}
		_, writeErr := f.Write(body)
		closeErr := f.Close()
		if writeErr != nil || closeErr != nil || root.Rename(tmp, name) != nil {
			_ = root.Remove(tmp)
			http.Error(w, "unavailable\n", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if !objectName.MatchString(name) || !filepath.IsLocal(name) {
			http.NotFound(w, r)
			return
		}
		f, err := root.Open(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, name, info.ModTime(), f)
	})
}
