//go:build integration

package dnsrelay

import (
	"bytes"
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
}
