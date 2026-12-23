package db

import (
	"strings"
	"testing"
)

func TestSEC02_UnverifiedNetworkTransportNeedsVerifyFullOffHost(t *testing.T) {
	for _, name := range []string{"PGHOST", "PGSSLMODE", "PGSSLROOTCERT", "PGSERVICE", "PGSERVICEFILE"} {
		t.Setenv(name, "")
	}
	for _, tc := range []struct {
		name string
		dsn  string
		want bool
	}{
		{"unix socket url", "postgres:///fvpn?host=/var/run/postgresql&user=fvpn_control", false},
		{"unix socket keyword form", "host=/var/run/postgresql dbname=fvpn user=fvpn_worker", false},
		{"localhost without tls", "postgres://fvpn_test@localhost:5432/postgres?sslmode=disable", false},
		{"ipv4 loopback without tls", "postgres://fvpn_test@127.0.0.1:55432/postgres?sslmode=disable", false},
		{"ipv6 loopback without tls", "postgres://fvpn_test@[::1]:5432/postgres?sslmode=disable", false},
		{"remote verify-full", "postgres://fvpn_control:TEST_ONLY@db.internal.example.com:5432/fvpn?sslmode=verify-full", false},
		{"remote address verify-full", "postgres://fvpn_control:TEST_ONLY@198.51.100.10:5432/fvpn?sslmode=verify-full", false},
		{"remote default sslmode", "postgres://fvpn_control:TEST_ONLY@db.internal.example.com:5432/fvpn", true},
		{"remote disable", "postgres://fvpn_control:TEST_ONLY@db.internal.example.com:5432/fvpn?sslmode=disable", true},
		{"remote allow", "postgres://fvpn_control:TEST_ONLY@db.internal.example.com:5432/fvpn?sslmode=allow", true},
		{"remote prefer", "postgres://fvpn_control:TEST_ONLY@db.internal.example.com:5432/fvpn?sslmode=prefer", true},
		{"remote require", "postgres://fvpn_control:TEST_ONLY@db.internal.example.com:5432/fvpn?sslmode=require", true},
		{"remote verify-ca skips the name", "postgres://fvpn_control:TEST_ONLY@db.internal.example.com:5432/fvpn?sslmode=verify-ca", true},
		{"compose service name", "postgres://fvpn:TEST_ONLY@postgres:5432/fvpn?sslmode=disable", true},
		{"one weak host in a list", "postgres://fvpn_control:TEST_ONLY@localhost:5432,db.internal.example.com:5432/fvpn?sslmode=disable", true},
		{"host list all verified", "postgres://fvpn_control:TEST_ONLY@db1.internal.example.com:5432,db2.internal.example.com:5432/fvpn?sslmode=verify-full", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := UnverifiedNetworkTransport(tc.dsn)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSEC02_UnverifiedNetworkTransportRedactsMalformedDSN(t *testing.T) {
	for _, dsn := range []string{
		"postgres://test:TEST_ONLY@[%invalid",
		"postgres://test:TEST_ONLY@db.internal.example.com/fvpn?sslmode=TEST_ONLY_MODE",
	} {
		_, err := UnverifiedNetworkTransport(dsn)
		if err == nil || strings.Contains(err.Error(), "TEST_ONLY") {
			t.Fatalf("DSN was not redacted: %v", err)
		}
	}
}

func TestSEC02_PoolSettingsRejectedOffline(t *testing.T) {
	clearPGEnv(t)
	dsn := "postgres://127.0.0.1/test?sslmode=disable&pool_max_conns=TEST-ONLY-invalid"
	if _, err := UnverifiedNetworkTransport(dsn); err == nil || err.Error() != "invalid database configuration" {
		t.Errorf("offline parser: %v", err)
	}
}
