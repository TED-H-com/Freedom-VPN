package db

import (
	"encoding/pem"
	"net"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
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

func TestSEC02_PoolMaintenanceBounds(t *testing.T) {
	clearPGEnv(t)
	for _, setting := range []string{"pool_health_check_period=0s", "pool_health_check_period=-1s", "pool_min_conns=-1", "pool_min_idle_conns=-1"} {
		t.Run(setting, func(t *testing.T) {
			dsn := "host=127.0.0.1 user=TEST-ONLY-pool " + setting
			name, _, _ := strings.Cut(setting, "=")
			if _, err := poolConfig(dsn, OpenOptions{}); err == nil || !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), "TEST-ONLY-pool") {
				t.Errorf("expected redacted pool validation error, got %v", err)
			}
		})
	}
}

func TestSEC02_PostgresTLSFileSources(t *testing.T) {
	clearPGEnv(t)
	for _, setting := range []string{"sslrootcert", "sslcert", "sslkey", "servicefile"} {
		for _, source := range []string{"keyword", "URI", "environment", "home", "service"} {
			if setting == "servicefile" && source == "service" {
				continue
			}
			t.Run(setting+"/"+source, func(t *testing.T) {
				dsn, path := postgresFileSource(t, setting, source)
				if err := os.WriteFile(path, make([]byte, 1<<20+1), 0600); err != nil {
					t.Fatal(err)
				}
				requireFileError := func(err error) {
					t.Helper()
					if err == nil || !strings.Contains(err.Error(), setting) || strings.Contains(err.Error(), path) || strings.Contains(err.Error(), "MARK-") {
						t.Error("expected a path-free refusal naming the setting")
					}
				}
				_, err := Prepare(dsn, OpenOptions{})
				requireFileError(err)
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				requireFileError(prepareWithFIFO(t, dsn, path))
			})
		}
	}
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	path := filepath.Join(dir, "MARK-signed+root.crt")
	if err := os.WriteFile(path, make([]byte, 1<<20+1), 0600); err != nil {
		t.Fatal(err)
	}
	service := filepath.Join(dir, "service.conf")
	if err := os.WriteFile(service, []byte("[test]\nhost=localhost\nsslrootcert="+path+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PGSERVICEFILE", service)
	for _, dsn := range []string{"service=test", "postgres://localhost/test?%73slrootcert=" + url.PathEscape(path), "host=localhost sslrootcert='' sslrootcert='" + path + "'", "host=localhost"} {
		if dsn == "host=localhost" {
			t.Setenv("PGSSLROOTCERT", path)
		}
		_, err := Prepare(dsn, OpenOptions{})
		if err == nil || !strings.Contains(err.Error(), "sslrootcert") || strings.Contains(err.Error(), "MARK-") {
			t.Error("expected path-free sslrootcert refusal")
		}
	}
	for _, dsn := range []string{"service=test sslrootcert=''", "postgres://localhost/test?sslrootcert=", "host=localhost sslrootcert="} {
		if _, err := Prepare(dsn, OpenOptions{}); err != nil {
			t.Errorf("explicit setting must override defaults: %v", err)
		}
	}
}

func TestSEC02_PostgresFileOverridesPreserveDSN(t *testing.T) {
	clearPGEnv(t)
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	root := filepath.Join(dir, "test + root.crt")
	service := filepath.Join(dir, "test service.conf")
	if err := os.WriteFile(service, []byte("[test]\nhost=localhost,127.0.0.1\nsslmode=verify-full\nsslrootcert="+root+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(nil)
	server.Close()
	if err := os.WriteFile(root, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	for _, dsn := range []string{
		"host=localhost,127.0.0.1 sslmode=verify-full sslrootcert='" + root + "' application_name=probe\\",
		"service=test servicefile='" + service + "' application_name=probe",
		"postgres://localhost,127.0.0.1/test?application_name=%70robe&sslmode=verify-full&%73slrootcert=" + url.PathEscape(root),
	} {
		p, err := Prepare(dsn, OpenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		cfg := p.cfg.ConnConfig
		if p.cfg.ConnString() != dsn {
			t.Error("driver received a changed connection string")
		}
		if cfg.RuntimeParams["application_name"] != "probe" {
			t.Error("file pre-check changed a session parameter")
		}
		if p.UnverifiedNetworkTransport() || len(cfg.Fallbacks) != 1 || cfg.TLSConfig == nil || cfg.TLSConfig.RootCAs == nil || cfg.Fallbacks[0].TLSConfig == nil || !cfg.TLSConfig.RootCAs.Equal(cfg.Fallbacks[0].TLSConfig.RootCAs) {
			t.Error("root CA unavailable on a fallback")
		}
	}
}

// postgresFileSource points exactly one source at the path under test.
func postgresFileSource(t *testing.T, setting, source string) (string, string) {
	t.Helper()
	clearPGEnv(t)
	t.Setenv("PGSSLCERT", "")
	t.Setenv("PGSSLKEY", "")
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	path := filepath.Join(dir, "MARK-test + file")
	dsn := "host=localhost"
	if setting == "servicefile" {
		t.Setenv("PGSERVICE", "test")
	}
	switch source {
	case "keyword":
		dsn += " " + setting + "='' " + setting + "='" + path + "'"
	case "URI":
		dsn = "postgres://localhost/test?" + setting + "=" + url.PathEscape(path)
	case "environment":
		t.Setenv("PG"+strings.ToUpper(setting), path)
	case "service":
		svc := filepath.Join(dir, "test.conf")
		data := "[other]\nsslmode=disable\n[test]\n" + setting + "=" + path + "\n"
		if err := os.WriteFile(svc, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PGSERVICEFILE", svc)
		dsn += " service=test"
	case "home":
		if setting == "passfile" {
			return dsn, filepath.Join(dir, ".pgpass")
		}
		if setting == "servicefile" {
			return dsn, filepath.Join(dir, ".pg_service.conf")
		}
		dir = filepath.Join(dir, ".postgresql")
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		names := map[string]string{"sslrootcert": "root.crt", "sslcert": "postgresql.crt", "sslkey": "postgresql.key"}
		path = filepath.Join(dir, names[setting])
		// pgx only selects the default client files as a pair.
		if setting != "sslrootcert" {
			other := "sslkey"
			if setting == other {
				other = "sslcert"
			}
			if err := os.WriteFile(filepath.Join(dir, names[other]), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	return dsn, path
}

func prepareWithFIFO(t *testing.T, dsn, path string) error {
	t.Helper()
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := Prepare(dsn, OpenOptions{}); done <- err }()
	select {
	case err := <-done:
		return err
	case <-time.After(2 * time.Second):
		if f, err := os.OpenFile(path, os.O_RDWR|syscall.O_NONBLOCK, 0); err == nil {
			f.Close()
		}
		t.Fatal("database parsing blocked on a FIFO")
		return nil
	}
}

func TestSEC02_MissingPostgresFilesKeepDriverError(t *testing.T) {
	for _, setting := range []string{"sslrootcert", "sslcert", "sslkey", "servicefile"} {
		dsn, _ := postgresFileSource(t, setting, "keyword")
		if _, err := Prepare(dsn, OpenOptions{}); err == nil || err.Error() != "invalid database configuration" {
			t.Errorf("%s changed the original redacted driver error", setting)
		}
	}
}

func TestSEC02_DisabledPostgresTLSFileReads(t *testing.T) {
	for _, setting := range []string{"sslcert", "sslkey", "sslrootcert"} {
		for _, source := range []string{"home", "keyword", "URI", "environment", "service"} {
			t.Run(setting+"/"+source, func(t *testing.T) {
				dsn, path := postgresFileSource(t, setting, source)
				if source == "URI" {
					dsn += "&sslmode=disable"
				} else if source == "environment" {
					t.Setenv("PGSSLMODE", "disable")
				} else if source == "service" {
					if err := os.WriteFile(os.Getenv("PGSERVICEFILE"), []byte("[test]\nsslmode=disable\n"+setting+"="+path+"\n"), 0600); err != nil {
						t.Fatal(err)
					}
				} else {
					dsn += " sslmode=disable"
				}
				err := prepareWithFIFO(t, dsn, path)
				// pgx v5.11 reads the root CA before it branches on sslmode.
				if setting == "sslrootcert" {
					if err == nil || !strings.Contains(err.Error(), setting) || strings.Contains(err.Error(), path) {
						t.Error("unsafe root CA not refused safely")
					}
				} else if err != nil {
					t.Error("refused an unused client file")
				}
			})
		}
	}
	// Both settings below re-enable TLS in pgx. The client files then
	// need the same bounds as an ordinary TLS connection.
	for _, suffix := range []string{"&sslmode=disable&ssl=true", "&sslmode=disable&sslrootcert=system"} {
		dsn, path := postgresFileSource(t, "sslkey", "URI")
		if err := prepareWithFIFO(t, dsn+suffix, path); err == nil || !strings.Contains(err.Error(), "sslkey") || strings.Contains(err.Error(), path) {
			t.Error("missed an enabled client key")
		}
	}

}

func TestSEC02_SocketOnlySkipsPostgresTLSFiles(t *testing.T) {
	dsn, path := postgresFileSource(t, "sslrootcert", "keyword")
	if err := prepareWithFIFO(t, dsn+" host=/var/run/postgresql", path); err != nil {
		t.Error("refused unused TLS files for a socket-only connection")
	}
}

func TestSEC02_PostgresTLSPrecheckMatchesDriverHosts(t *testing.T) {
	clearPGEnv(t)
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("PGSSLCERT", "")
	t.Setenv("PGSSLKEY", "")
	t.Setenv("PGSSLMODE", "verify-full")
	t.Setenv("PGSERVICEFILE", filepath.Join(dir, "service.conf"))
	if err := os.WriteFile(os.Getenv("PGSERVICEFILE"), []byte("[local]\nhost=/socket,\n[remote]\nhost=example.invalid\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, dsn, pgHost string }{
		{"omitted", "dbname=fvpn", ""},
		{"empty keyword", "host=''", "example.invalid"},
		{"empty list entries", "host=,/socket,", ""},
		{"mixed", "host=/socket,,example.invalid", ""},
		{"environment sockets", "dbname=fvpn", "/socket,"},
		{"environment mixed", "dbname=fvpn", ",example.invalid"},
		{"service sockets", "service=local", "example.invalid"},
		{"service TCP", "service=remote", "/socket"},
		{"URI omitted", "postgres:///fvpn", ""},
		{"port only", "postgresql://:5432/fvpn", ""},
		{"port inherits socket", "postgres://:5432/fvpn", "/socket"},
		{"port inherits TCP", "postgres://:5432/fvpn", "example.invalid"},
		{"port list", "postgres://:5432,:5433/fvpn", "example.invalid"},
		{"URI sockets", "postgres://%2Fsocket:5432,:5433/fvpn", ""},
		{"URI mixed", "postgres://%2Fsocket:5432,[::1]:5433/fvpn", ""},
		{"encoded comma", "postgres://%2Fsocket%2Cexample.invalid/fvpn", ""},
		{"URI query empty", "postgres://example.invalid/fvpn?host=", "example.invalid"},
		{"URI query sockets", "postgres://[::1]:5432/fvpn?host=%2Fsocket,", ""},
		{"IPv6 with zone", "postgres://[2001:db8::1%25zone]/fvpn?host=%2Fsocket", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PGHOST", tc.pgHost)
			// With verify-full, pgx builds a TLS config for every TCP target.
			cfg, err := pgxpool.ParseConfig(tc.dsn)
			if err != nil {
				t.Fatal("pgx rejected host fixture")
			}
			usesTLS := cfg.ConnConfig.TLSConfig != nil
			for _, fallback := range cfg.ConnConfig.Fallbacks {
				usesTLS = usesTLS || fallback.TLSConfig != nil
			}
			t.Setenv("PGSSLROOTCERT", dir)
			_, err = Prepare(tc.dsn, OpenOptions{})
			if (err != nil) != usesTLS || (err != nil && !strings.Contains(err.Error(), "sslrootcert")) {
				t.Errorf("driver uses TLS = %t, file check returned %v", usesTLS, err)
			}
		})
	}
}

func TestSEC02_PostgresOptionalPasswordFile(t *testing.T) {
	clearPGEnv(t)
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Chdir(dir) // Keep the Unix socket path short on every build host.
	socket, err := net.Listen("unix", "pass.sock")
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	if err := os.WriteFile("unreadable", nil, 0); err != nil {
		t.Fatal(err)
	}
	for _, file := range []struct{ name, path string }{
		{"null", os.DevNull}, {"directory", dir}, {"socket", "pass.sock"},
		{"missing", "missing"}, {"unreadable", "unreadable"},
	} {
		t.Run(file.name, func(t *testing.T) {
			t.Setenv("PGPASSFILE", file.path)
			for _, dsn := range []string{
				"host=localhost", "postgres://localhost/fvpn",
				"host=/socket", "postgres:///fvpn?host=%2Fsocket",
			} {
				if _, err := pgxpool.ParseConfig(dsn); err != nil {
					t.Fatal("pgx rejected password file fixture")
				}
				_, err := Prepare(dsn, OpenOptions{})
				switch file.name {
				case "missing", "unreadable":
					if err != nil {
						t.Error("pre-check rejected optional passfile")
					}
				default:
					if err == nil || err.Error() != "passfile must be a regular file of at most 1 MiB" {
						t.Error("expected redacted rejection of a nonregular password file")
					}
				}
			}
		})
	}
}

func TestSEC02_PostgresPasswordFileBounds(t *testing.T) {
	for _, source := range []string{"keyword", "URI", "environment", "service", "home"} {
		t.Run(source, func(t *testing.T) {
			dsn, path := postgresFileSource(t, "passfile", source)
			if err := os.WriteFile(path, make([]byte, 1<<20+1), 0600); err != nil {
				t.Fatal(err)
			}
			requireRefusal := func(err error) {
				t.Helper()
				if err == nil || !strings.Contains(err.Error(), "passfile") || strings.Contains(err.Error(), path) || strings.Contains(err.Error(), "MARK-") {
					t.Error("expected a path-free refusal naming passfile")
				}
			}
			_, err := Prepare(dsn, OpenOptions{})
			requireRefusal(err)
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			requireRefusal(prepareWithFIFO(t, dsn, path))
		})
	}

	clearPGEnv(t)
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	// A supplied password bypasses the size check. Clearing it restores it.
	path := filepath.Join(dir, "MARK-large")
	if err := os.WriteFile(path, make([]byte, 1<<20+1), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PGPASSFILE", path)
	t.Setenv("PGSERVICEFILE", filepath.Join(dir, "service.conf"))
	if err := os.WriteFile(os.Getenv("PGSERVICEFILE"), []byte("[test]\npassword=TEST-ONLY\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, dsn := range []string{
		"host=/socket password=TEST-ONLY", "service=test", "postgres://test:TEST-ONLY@localhost/fvpn",
		"postgres:///fvpn?password=TEST-ONLY", "host=/socket passfile=''",
	} {
		if _, err := Prepare(dsn, OpenOptions{}); err != nil {
			t.Errorf("refused an unused password file: %v", err)
		}
	}
	t.Setenv("PGPASSWORD", "TEST-ONLY")
	if _, err := Prepare("host=/socket", OpenOptions{}); err != nil {
		t.Errorf("refused an unused password file with PGPASSWORD: %v", err)
	}
	for _, dsn := range []string{"host=/socket password=''", "service=test password=''", "postgres://test:TEST-ONLY@localhost/fvpn?password="} {
		if _, err := Prepare(dsn, OpenOptions{}); err == nil || !strings.Contains(err.Error(), "passfile") {
			t.Error("an explicitly cleared password must re-enable the file check")
		}
	}
}
