package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"slices"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/netbird"
)

type stub struct {
	paid      []string
	removeErr error
	access    []netbird.AccessConfig
	removed   int
	closed    int
}

func (s *stub) RemoveDefaultPolicy(context.Context) error { s.removed++; return s.removeErr }
func (s *stub) KnownPaidGroups(context.Context) ([]string, error) {
	return append([]string(nil), s.paid...), nil
}
func (s *stub) BootstrapAccess(_ context.Context, a netbird.AccessConfig) error {
	s.access = append(s.access, a)
	return nil
}

func (s *stub) open(t *testing.T) opener {
	return func(_ context.Context, file string) (bootstrapper, func(), error) {
		if file != "/etc/fvpn/control.json" {
			t.Fatalf("opened %q", file)
		}
		return s, func() { s.closed++ }, nil
	}
}

func TestAT08_BootstrapCommandAccess(t *testing.T) {
	s := &stub{paid: []string{"TEST-paid-a", "TEST-paid-b"}}
	var out bytes.Buffer
	args := []string{"-config", "/etc/fvpn/control.json", "access", "-resolver", "TEST-peer-1=100.64.0.53", "-resolver", "TEST-peer-2=100.64.0.54", "-ops-port", "22", "-admin-peer", "TEST-admin", "-ops-peer", "TEST-ops", "-ops-peer", "TEST-ops"}
	if err := run(t.Context(), args, &out, s.open(t)); err != nil {
		t.Fatal(err)
	}
	if len(s.access) != 1 || s.closed != 1 {
		t.Fatalf("access calls %d, closes %d", len(s.access), s.closed)
	}
	a := s.access[0]
	if !slices.Equal(a.PaidGroupIDs, s.paid) || !slices.Equal(a.ResolverPeerIDs, []string{"TEST-peer-1", "TEST-peer-2"}) || !slices.Equal(a.ResolverIPs, []string{"100.64.0.53", "100.64.0.54"}) || !slices.Equal(a.OpsPorts, []string{"22"}) || !slices.Equal(a.AdminPeerIDs, []string{"TEST-admin"}) || !slices.Equal(a.OpsPeerIDs, []string{"TEST-ops"}) {
		t.Fatalf("unexpected access config %+v", a)
	}
	var report map[string]any
	if err := json.Unmarshal(out.Bytes(), &report); err != nil || report["step"] != "access" || report["status"] != "done" || report["paid_groups"] != float64(2) {
		t.Fatalf("report %s: %v", out.String(), err)
	}
}

func TestAT08_BootstrapCommandRemoveDefaultPolicy(t *testing.T) {
	s := &stub{}
	var out bytes.Buffer
	if err := run(t.Context(), []string{"-config", "/etc/fvpn/control.json", "remove-default-policy"}, &out, s.open(t)); err != nil {
		t.Fatal(err)
	}
	if s.removed != 1 || s.closed != 1 || !strings.Contains(out.String(), `"status":"done"`) {
		t.Fatalf("removed %d closed %d output %q", s.removed, s.closed, out.String())
	}
	s.removeErr = &netbird.Error{Kind: netbird.Conflict}
	if err := run(t.Context(), []string{"-config", "/etc/fvpn/control.json", "remove-default-policy"}, &out, s.open(t)); err == nil || !strings.Contains(err.Error(), "other than Default") {
		t.Fatalf("conflict error = %v", err)
	}
}

func TestAT08_BootstrapCommandRefusesBadInputBeforeNetBird(t *testing.T) {
	cfg := []string{"-config", "/etc/fvpn/control.json"}
	for name, args := range map[string][]string{
		"no config":           {"access"},
		"no subcommand":       cfg,
		"unknown subcommand":  append(append([]string{}, cfg...), "publish"),
		"extra argument":      append(append([]string{}, cfg...), "remove-default-policy", "now"),
		"no resolver":         append(append([]string{}, cfg...), "access", "-ops-port", "22"),
		"no ops port":         append(append([]string{}, cfg...), "access", "-resolver", "TEST-peer=100.64.0.53"),
		"public resolver":     append(append([]string{}, cfg...), "access", "-resolver", "TEST-peer=192.0.2.53", "-ops-port", "22"),
		"IPv6 resolver":       append(append([]string{}, cfg...), "access", "-resolver", "TEST-peer=2001:db8::53", "-ops-port", "22"),
		"resolver without id": append(append([]string{}, cfg...), "access", "-resolver", "100.64.0.53", "-ops-port", "22"),
		"duplicate resolver":  append(append([]string{}, cfg...), "access", "-resolver", "TEST-peer=100.64.0.53", "-resolver", "TEST-peer=100.64.0.54", "-ops-port", "22"),
		"port zero":           append(append([]string{}, cfg...), "access", "-resolver", "TEST-peer=100.64.0.53", "-ops-port", "0"),
		"padded port":         append(append([]string{}, cfg...), "access", "-resolver", "TEST-peer=100.64.0.53", "-ops-port", "022"),
		"bad admin peer":      append(append([]string{}, cfg...), "access", "-resolver", "TEST-peer=100.64.0.53", "-ops-port", "22", "-admin-peer", "a b"),
	} {
		t.Run(name, func(t *testing.T) {
			opened := false
			open := func(context.Context, string) (bootstrapper, func(), error) {
				opened = true
				return &stub{}, func() {}, nil
			}
			var u usageError
			if err := run(t.Context(), args, &bytes.Buffer{}, open); !errors.As(err, &u) {
				t.Fatalf("error = %v, want a usage error", err)
			}
			if opened {
				t.Fatal("NetBird was opened for invalid input")
			}
		})
	}
}

func TestAT08_BootstrapCommandNeedsPaidGroups(t *testing.T) {
	s := &stub{}
	args := []string{"-config", "/etc/fvpn/control.json", "access", "-resolver", "TEST-peer=100.64.0.53", "-ops-port", "22"}
	if err := run(t.Context(), args, &bytes.Buffer{}, s.open(t)); err == nil || !strings.Contains(err.Error(), "no paid groups") {
		t.Fatalf("error = %v", err)
	}
	if len(s.access) != 0 {
		t.Fatal("BootstrapAccess ran without paid groups")
	}
}

// TestBootstrapHelp proves -h, before the subcommand or after access, asks for
// the usage without opening NetBird or writing anything; main prints the usage
// on stderr and exits 0.
func TestBootstrapHelp(t *testing.T) {
	for _, args := range [][]string{{"-h"}, {"-help"}, {"-config", "/etc/fvpn/control.json", "access", "-h"}} {
		opened := false
		open := func(context.Context, string) (bootstrapper, func(), error) {
			opened = true
			return &stub{}, func() {}, nil
		}
		var out bytes.Buffer
		if err := run(t.Context(), args, &out, open); !errors.Is(err, flag.ErrHelp) {
			t.Fatalf("args %v: error = %v, want flag.ErrHelp", args, err)
		}
		if opened || out.Len() != 0 {
			t.Fatalf("args %v: opened %v, output %q", args, opened, out.String())
		}
	}
}
