package control

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/auth"
	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/config/startcheck"
	"github.com/jackc/pgx/v5/pgxpool"
)

// unusedLoopback returns a loopback address whose port nothing listens on now.
func unusedLoopback(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	return address
}

// TestAPI01_ControlNamesTheListeningAddressItCannotOpen starts control with
// one listening address it cannot open at a time. Run returns a
// *startcheck.ListenError naming the setting, the address and why in words,
// starts no runner and leaves no address it opened held.
func TestAPI01_ControlNamesTheListeningAddressItCannotOpen(t *testing.T) {
	shared := unusedLoopback(t)
	for _, tc := range []struct {
		name, setting, reason string
		set                   func(*config.Config)
	}{
		{"two settings with one port", "agent_address", "its port is the one public_address already listens on; give each setting its own port", func(c *config.Config) {
			c.PublicAddress, c.AgentAddress = shared, shared
		}},
		{"an address this host does not have", "agent_address", "no network interface on this host has that IP address", func(c *config.Config) {
			c.PublicAddress, c.AgentAddress = shared, "192.0.2.1:9443"
		}},
		{"an empty address", "public_address", "it is empty, so there is no address to listen on; set it to a host and port", func(c *config.Config) { c.PublicAddress = "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := metricsConfig(t)
			tc.set(&c)
			var started atomic.Bool
			app, err := Servers(t.Context(), Dependencies{Config: c, Pool: &pgxpool.Pool{}, Browser: &auth.Browser{}}, Domain{Name: "TEST-runner", Build: func(context.Context, Dependencies) (Built, error) {
				return Built{Runners: []func(context.Context) error{func(context.Context) error { started.Store(true); return nil }}}, nil
			}})
			if err != nil {
				t.Fatal(err)
			}
			err = Run(t.Context(), app)
			var listen *startcheck.ListenError
			if !errors.As(err, &listen) || listen.Setting != tc.setting || listen.Reason != tc.reason {
				t.Fatalf("Run = %v, want %s: %s", err, tc.setting, tc.reason)
			}
			if started.Load() {
				t.Fatal("a runner started although a listening address could not be opened")
			}
			l, err := net.Listen("tcp", shared)
			if err != nil {
				t.Fatalf("the address control opened first is still held: %v", err)
			}
			_ = l.Close()
		})
	}
}

// TestAPI01_ControlCheckConnectionsOpensEachListeningAddressAndClosesIt opens
// control's three listening addresses as a start does, all at once, and says
// why one cannot be opened: another program holds it or a second setting
// names its port. A metrics_address that fails its own check is skipped, and
// every address the check opened is closed after it.
func TestAPI01_ControlCheckConnectionsOpensEachListeningAddressAndClosesIt(t *testing.T) {
	stripe, _ := stripeFake(t, "TEST-ONLY-price", 0)
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	shared := unusedLoopback(t)

	c, client := connectionsFixture(t, "")
	c.PublicAddress, c.AgentAddress, c.MetricsAddress = shared, shared, busy.Addr().String()
	out := connectionLines(t, CheckConnections(context.Background(), c, client, stripe))
	for _, line := range []string{
		"ok    public_address " + shared,
		"FAIL  agent_address " + shared + ": its port is the one public_address already listens on; give each setting its own port",
		"FAIL  metrics_address " + busy.Addr().String() + ": another program already listens on that port, such as an fvpn-control that is still running",
		"3 of 6 checks failed; fvpn-control does not start until they pass.",
	} {
		if !strings.Contains(out, "\n"+line+"\n") {
			t.Fatalf("output:\n%s\nwant the line %q", out, line)
		}
	}
	l, err := net.Listen("tcp", shared)
	if err != nil {
		t.Fatalf("public_address is still held after the check: %v", err)
	}
	_ = l.Close()

	c.AgentAddress, c.MetricsAddress = unusedLoopback(t), "0.0.0.0:9091"
	out = connectionLines(t, CheckConnections(context.Background(), c, client, stripe))
	for _, line := range []string{
		"ok    public_address " + shared,
		"ok    agent_address " + c.AgentAddress,
		"skip  metrics_address 0.0.0.0:9091: metrics_address did not pass its check",
		"1 of 5 checks failed; fvpn-control does not start until they pass.",
	} {
		if !strings.Contains(out, "\n"+line+"\n") {
			t.Fatalf("output:\n%s\nwant the line %q", out, line)
		}
	}
}
