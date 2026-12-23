package startcheck

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"
)

// freePort returns a loopback address whose port nothing listens on now.
func freePort(t *testing.T) string {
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

// syscallError is what the operating system returns for errno from bind.
func syscallError(errno syscall.Errno) error {
	return &net.OpError{Op: "listen", Net: "tcp", Err: os.NewSyscallError("bind", errno)}
}

// TestAPI01_ListenSaysWhyAnAddressCannotBeOpened opens addresses a start
// cannot use, and gives operating system errors a loopback test cannot cause,
// and reads the reason each gets: our own words, with the setting and the
// address, never the operating system's text.
func TestAPI01_ListenSaysWhyAnAddressCannotBeOpened(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	_, busyPort, _ := net.SplitHostPort(busy.Addr().String())
	for _, tc := range []struct {
		name    string
		address string
		opened  []Address
		reason  string
	}{
		{"empty", "", nil, "it is empty, so there is no address to listen on; set it to a host and port"},
		{"no port", "TEST-ONLY-host", nil, "it is not a host and port, such as 127.0.0.1:9091"},
		{"port out of range", "127.0.0.1:70000", nil, "its port is not a number from 0 to 65535"},
		{"unknown port name", "127.0.0.1:TEST-ONLY-port", nil, "its port is not a number or a service name this host knows"},
		{"not on this host", "192.0.2.1:0", nil, "no network interface on this host has that IP address"},
		{"another program", busy.Addr().String(), nil, "another program already listens on that port, such as an TEST-ONLY-program that is still running"},
		{"its own port", busy.Addr().String(), []Address{{Setting: "public_address", Address: "127.0.0.1:" + busyPort}}, "its port is the one public_address already listens on; give each setting its own port"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, err := Open(context.Background(), "TEST-ONLY-program", Address{Setting: "agent_address", Address: tc.address}, tc.opened)
			if l != nil {
				_ = l.Close()
			}
			var listen *ListenError
			if !errors.As(err, &listen) {
				t.Fatalf("Open(%q) = %v, want a *ListenError", tc.address, err)
			}
			if listen.Setting != "agent_address" || listen.Address != tc.address || listen.Reason != tc.reason || listen.Err == nil {
				t.Fatalf("Open(%q) = %+v, want reason %q", tc.address, listen, tc.reason)
			}
			want := "agent_address " + tc.address + ": " + tc.reason
			if tc.name == "empty" || tc.name == "no port" || tc.name == "port out of range" || tc.name == "unknown port name" {
				want = "agent_address: " + tc.reason
			}
			if err.Error() != want {
				t.Fatalf("Error() = %q, want %q", err.Error(), want)
			}
		})
	}

	for _, tc := range []struct {
		name    string
		address string
		err     error
		reason  string
	}{
		{"low port refused", "0.0.0.0:443", syscallError(syscall.EACCES), "a port below 1024 needs root or the CAP_NET_BIND_SERVICE capability, which the shipped systemd unit does not grant; give it a port of 1024 or above"},
		{"high port refused", "0.0.0.0:8443", syscallError(syscall.EACCES), "the operating system does not let this user listen there"},
		{"port 0 refused", "0.0.0.0:0", syscallError(syscall.EACCES), "the operating system does not let this user listen there"},
		{"no IPv6", "[::1]:8443", syscallError(syscall.EAFNOSUPPORT), "this host has no networking for that IP version"},
		{"host name", "TEST-ONLY-host:8443", &net.OpError{Op: "listen", Net: "tcp", Err: &net.DNSError{Err: "TEST ONLY no such host", Name: "TEST-ONLY-host", IsNotFound: true}}, "its host name did not resolve"},
		{"host name and a known port name", "TEST-ONLY-host:https", &net.OpError{Op: "listen", Net: "tcp", Err: &net.DNSError{Err: "TEST ONLY no such host", Name: "TEST-ONLY-host", IsNotFound: true}}, "its host name did not resolve"},
		{"host name and an unknown port name", "TEST-ONLY-host:TEST-ONLY-port", &net.OpError{Op: "listen", Net: "tcp", Err: &net.DNSError{Err: "TEST ONLY unknown port", Name: "tcp/TEST-ONLY-port", IsNotFound: true}}, "its port is not a number or a service name this host knows"},
		{"no host and an unknown port name", ":TEST-ONLY-port", &net.OpError{Op: "listen", Net: "tcp", Err: &net.DNSError{Err: "TEST ONLY unknown port", Name: "tcp/TEST-ONLY-port", IsNotFound: true}}, "its port is not a number or a service name this host knows"},
		{"anything else", "127.0.0.1:8443", errors.New("TEST ONLY operating system text"), "the operating system refused to listen there"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := listenReason("TEST-ONLY-program", Address{Setting: "public_address", Address: tc.address}, nil, tc.err)
			if got != tc.reason {
				t.Fatalf("reason = %q, want %q", got, tc.reason)
			}
		})
	}
}

// TestAPI01_ListenOpensEveryAddressTogetherAndClosesThem checks the addresses
// as a start opens them, all held at once, so a second setting with the same
// port fails, and closes every one after.
func TestAPI01_ListenOpensEveryAddressTogetherAndClosesThem(t *testing.T) {
	free, other := freePort(t), freePort(t)
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	results := Listen(context.Background(), "TEST-ONLY-program", []Address{
		{Setting: "public_address", Address: free},
		{Setting: "agent_address", Address: free},
		{Setting: "metrics_address", Address: other},
		{Setting: "extra_address", Address: busy.Addr().String()},
	})
	var out strings.Builder
	if _, err := Write(&out, "TEST-ONLY-program", results, ""); err != nil {
		t.Fatal(err)
	}
	want := "TEST-ONLY-program configuration check\n" +
		"ok    public_address " + free + "\n" +
		"FAIL  agent_address " + free + ": its port is the one public_address already listens on; give each setting its own port\n" +
		"ok    metrics_address " + other + "\n" +
		"FAIL  extra_address " + busy.Addr().String() + ": another program already listens on that port, such as an TEST-ONLY-program that is still running\n" +
		"2 of 4 checks failed; TEST-ONLY-program does not start until they pass.\n"
	if out.String() != want {
		t.Fatalf("output:\n%s\nwant:\n%s", out.String(), want)
	}
	for _, address := range []string{free, other} {
		l, err := net.Listen("tcp", address)
		if err != nil {
			t.Fatalf("%s is still held after the check: %v", address, err)
		}
		_ = l.Close()
	}
	if !errors.Is(results[1].Err, syscall.EADDRINUSE) {
		t.Fatalf("the duplicate's error does not keep what the operating system returned: %v", results[1].Err)
	}
}
