//go:build integration

package dnsrelay

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestDNSRelayCLI exercises the actual two-process deployment with fresh
// certificates, authenticated HTTP and UDP-to-TCP probe fallback.
func TestDNSRelayCLI(t *testing.T) {
	var p pair
	p.setup(t)
	bin := filepath.Join(t.TempDir(), "fvpn-dns-relay")
	build := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-o", bin, "./cmd/fvpn-dns-relay")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	start := func(cfg map[string]string, addr string) func() {
		file := configFile(t, cfg)
		must(t, exec.CommandContext(t.Context(), bin, "-config", file, "-check-config").Run())
		cmd := exec.Command(bin, "-config", file)
		var log bytes.Buffer
		cmd.Stdout = &log
		cmd.Stderr = &log
		must(t, cmd.Start())
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		running := true
		stop := func() {
			if !running {
				return
			}
			running = false
			_ = cmd.Process.Signal(os.Interrupt)
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("child: %v (%s)", err, log.String())
				}
			case <-time.After(5 * time.Second):
				_ = cmd.Process.Kill()
				<-done
				t.Error("child did not stop")
			}
			if log.Len() != 0 {
				t.Error("unexpected relay log output")
			}
		}
		t.Cleanup(stop)
		waitForRelay(t, addr)
		return stop
	}
	stopCentral := start(p.central, p.central["relay_addr"])
	start(p.exit, p.exit["admin_addr"])
	p.verify(t)
	stopCentral()
	req, err := http.NewRequestWithContext(t.Context(), "GET", "http://"+p.exit["admin_addr"]+"/control/filtering/status", nil)
	must(t, err)
	req.SetBasicAuth("test", "only")
	c := http.Client{Timeout: 10 * time.Second}
	defer c.CloseIdleConnections()
	resp, err := c.Do(req)
	must(t, err)
	resp.Body.Close()
	if resp.StatusCode != 502 || p.hits.Load() != 3 {
		t.Fatal("failed central connection did not fail closed")
	}
	start(p.central, p.central["relay_addr"])
	p.hits.Store(0)
	p.verify(t)
	checkRelayUploads(t, &p, &c)
}

func checkRelayUploads(t *testing.T, p *pair, c *http.Client) {
	t.Helper()
	before := p.hits.Load()
	addr := p.exit["admin_addr"]
	// An interrupted upload must never reach the DNS policy backend.
	broken, err := net.DialTimeout("tcp4", addr, time.Second)
	must(t, err)
	auth, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+addr, nil)
	must(t, err)
	auth.SetBasicAuth("test", "only")
	_, err = fmt.Fprintf(broken, "POST /control/filtering/set_rules HTTP/1.1\r\nHost: %s\r\nAuthorization: %s\r\nContent-Type: application/json\r\nContent-Length: 5000\r\n\r\n{", addr, auth.Header.Get("Authorization"))
	must(t, err)
	must(t, broken.Close())
	post := func(body []byte, want int) error {
		req, err := http.NewRequestWithContext(t.Context(), "POST", "http://"+addr+"/control/filtering/set_rules", bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.SetBasicAuth("test", "only")
		req.Header.Set("Content-Type", "application/json")
		r, err := c.Do(req)
		if err != nil {
			return err
		}
		defer r.Body.Close()
		got, err := io.ReadAll(r.Body)
		if err != nil {
			return err
		}
		if r.StatusCode != want || (want == http.StatusOK && !bytes.Equal(got, body)) {
			return fmt.Errorf("status=%d bytes=%d wantStatus=%d input=%d", r.StatusCode, len(got), want, len(body))
		}
		return nil
	}
	must(t, post(bytes.Repeat([]byte(" "), adminLimit+1), http.StatusRequestEntityTooLarge))
	must(t, post(append(bytes.Repeat([]byte(" "), adminLimit-2), '{', '}'), http.StatusOK))
	const count = 24
	results := make(chan error, count)
	for i := range count {
		go func() {
			body := append(bytes.Repeat([]byte(" "), 128<<10), fmt.Sprintf(`{"id":%d}`, i)...)
			results <- post(body, http.StatusOK)
		}()
	}
	for range count {
		must(t, <-results)
	}
	if p.hits.Load() != before+1+count {
		t.Errorf("unexpected number of upstream requests: %d", p.hits.Load())
	}
}
