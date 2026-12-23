package worker

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/config/startcheck"
)

// TestAPI01_WorkerNamesTheMetricsAddressItCannotOpen starts the worker with a
// metrics_address it cannot open: Run returns a *startcheck.ListenError that
// names the setting, the address and why, in our own words, before the
// dispatcher or any runner starts.
func TestAPI01_WorkerNamesTheMetricsAddressItCannotOpen(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	for _, tc := range []struct {
		name, address, reason string
	}{
		{"another program listens there", busy.Addr().String(), "another program already listens on that port, such as an fvpn-worker that is still running"},
		{"no interface has the address", "192.0.2.1:9091", "no network interface on this host has that IP address"},
		{"empty", "", "it is empty, so there is no address to listen on; set it to a host and port"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var started atomic.Bool
			app := &Application{
				server:   &http.Server{Addr: tc.address, ReadHeaderTimeout: time.Second},
				runners:  []func(context.Context) error{func(context.Context) error { started.Store(true); return nil }},
				shutdown: time.Second,
			}
			err := app.Run(context.Background())
			var listen *startcheck.ListenError
			if !errors.As(err, &listen) {
				t.Fatalf("Run error = %v, want a *startcheck.ListenError", err)
			}
			if listen.Setting != "metrics_address" || listen.Address != tc.address || listen.Reason != tc.reason {
				t.Fatalf("listen error = %+v, want metrics_address %q: %s", *listen, tc.address, tc.reason)
			}
			if started.Load() {
				t.Fatal("a runner started although metrics_address could not be opened")
			}
		})
	}
	err = (&Application{server: &http.Server{Addr: busy.Addr().String(), ReadHeaderTimeout: time.Second}, shutdown: time.Second}).Run(context.Background())
	if !errors.Is(err, syscall.EADDRINUSE) {
		t.Fatalf("Run error = %v, want one that wraps the operating system's address in use", err)
	}
}

// TestAPI01_WorkerCheckConnectionsOpensMetricsAddressAndClosesIt shows that
// -check-connections opens metrics_address as Run does, says why when it
// cannot, and closes it again, even when every other check was skipped.
func TestAPI01_WorkerCheckConnectionsOpensMetricsAddressAndClosesIt(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	unused := free.Addr().String()
	_ = free.Close()
	c := workerCheckFixture(t)
	c.DatabaseURLFile = filepath.Join(t.TempDir(), "absent")
	c.MembersConfigFile = filepath.Join(t.TempDir(), "absent")
	c.NodesConfigFile = filepath.Join(t.TempDir(), "absent")
	run := func(address string) string {
		c.MetricsAddress = address
		var out bytes.Buffer
		if _, err := startcheck.Write(&out, "fvpn-worker", CheckConnections(context.Background(), c, Clients{}, CheckConfig(t.Context(), c)...), CheckConnectionsNotReached); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	out := run(busy.Addr().String())
	want := "fvpn-worker configuration check\n" +
		"skip  database: database_url_file did not pass its check\n" +
		"skip  NetBird (members_config_file): members_config_file did not pass its check\n" +
		"skip  NetBird (nodes_config_file): nodes_config_file did not pass its check\n" +
		"skip  Stripe (members_config_file): members_config_file did not pass its check\n" +
		"skip  threat feeds: the database did not pass its check\n" +
		"skip  release storage: nodes_config_file did not pass its check\n" +
		"FAIL  metrics_address " + busy.Addr().String() + ": another program already listens on that port, such as an fvpn-worker that is still running\n" +
		"1 of 1 checks failed; fvpn-worker does not start until they pass.\n" +
		CheckConnectionsNotReached + "\n"
	if out != want {
		t.Fatalf("output:\n%s\nwant:\n%s", out, want)
	}
	out = run(unused)
	if line := "\nok    metrics_address " + unused + "\n"; !strings.Contains(out, line) {
		t.Fatalf("output:\n%s\nwant the line %q", out, strings.TrimSpace(line))
	}
	again, err := net.Listen("tcp", unused)
	if err != nil {
		t.Fatalf("the check left metrics_address open: %v", err)
	}
	_ = again.Close()
}
