package startcheck

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"syscall"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
)

// Address is one listening address a program opens: the setting that names
// it and the address it holds.
type Address struct {
	Setting string
	Address string
}

// Label names a in a check's line, as the setting followed by the address.
func (a Address) Label() string {
	if config.DisplayAddress(a.Address) == "" {
		return a.Setting
	}
	return a.Setting + " " + a.Address
}

// ListenError says which listening address a start could not open and why.
// Reason is in words of our own, so it can be logged; it never carries the
// operating system's text. Err is what the operating system returned.
type ListenError struct {
	Setting string
	Address string
	Reason  string
	Err     error
}

func (e *ListenError) Error() string {
	return Address{Setting: e.Setting, Address: e.Address}.Label() + ": " + e.Reason
}
func (e *ListenError) Unwrap() error { return e.Err }

// Open opens a as program's start does, as one TCP listener from
// net.ListenConfig. opened are the addresses program already holds open, so
// that a port it holds itself is named as the reason. A failure is a
// *ListenError.
func Open(ctx context.Context, program string, a Address, opened []Address) (net.Listener, error) {
	if a.Address == "" {
		return nil, &ListenError{Setting: a.Setting, Reason: "it is empty, so there is no address to listen on; set it to a host and port", Err: errors.New("empty listening address")}
	}
	if _, _, err := net.SplitHostPort(a.Address); err != nil {
		return nil, &ListenError{Setting: a.Setting, Address: a.Address, Reason: "it is not a host and port, such as 127.0.0.1:9091", Err: err}
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", a.Address)
	if err != nil {
		return nil, &ListenError{Setting: a.Setting, Address: a.Address, Reason: listenReason(program, a, opened, err), Err: err}
	}
	return listener, nil
}

// Listen opens each of program's listening addresses as its start does,
// holding the ones it opened until the last is tried, so that two settings
// that name the same port fail as they would at a start, then closes them all.
// It sends and accepts nothing. One result each, labelled by Address.Label.
func Listen(ctx context.Context, program string, addresses []Address) []Result {
	var opened []Address
	var listeners []net.Listener
	defer func() {
		for _, l := range listeners {
			_ = l.Close()
		}
	}()
	out := make([]Result, 0, len(addresses))
	for _, a := range addresses {
		out = append(out, Run(a.Label(), func() error {
			l, err := Open(ctx, program, a, opened)
			if err != nil {
				return err
			}
			listeners = append(listeners, l)
			opened = append(opened, a)
			return nil
		}))
	}
	return out
}

// listenReason says in words why the operating system would not open a.
func listenReason(program string, a Address, opened []Address, err error) string {
	host, port, _ := net.SplitHostPort(a.Address)
	var dns *net.DNSError
	var addr *net.AddrError
	switch {
	case errors.Is(err, syscall.EADDRINUSE):
		for _, o := range opened {
			if _, p, e := net.SplitHostPort(o.Address); e == nil && p == port {
				return "its port is the one " + o.Setting + " already listens on; give each setting its own port"
			}
		}
		return "another program already listens on that port, such as an " + program + " that is still running"
	case errors.Is(err, syscall.EACCES):
		if n, e := strconv.ParseUint(port, 10, 16); e == nil && n > 0 && n < 1024 {
			return "a port below 1024 needs root or the CAP_NET_BIND_SERVICE capability, which the shipped systemd unit does not grant; give it a port of 1024 or above"
		}
		return "the operating system does not let this user listen there"
	case errors.Is(err, syscall.EADDRNOTAVAIL):
		return "no network interface on this host has that IP address"
	case errors.Is(err, syscall.EAFNOSUPPORT):
		return "this host has no networking for that IP version"
	case errors.As(err, &addr):
		return "its port is not a number from 0 to 65535"
	case errors.As(err, &dns):
		if _, e := netip.ParseAddr(host); e == nil {
			return "its port is not a number or a service name this host knows"
		}
		if _, e := strconv.ParseUint(port, 10, 16); e != nil {
			if _, e := net.LookupPort("tcp", port); e != nil {
				return "its port is not a number or a service name this host knows"
			}
		}
		return "its host name did not resolve"
	}
	return "the operating system refused to listen there"
}
