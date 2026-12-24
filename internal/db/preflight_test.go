package db

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func postgresPreflightHome(t *testing.T) string {
	t.Helper()
	clearPGEnv(t)
	for _, name := range []string{"PGSSLKEY", "PGSSLCERT", "SSL_CERT_FILE", "SSL_CERT_DIR"} {
		t.Setenv(name, "")
	}
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	return dir
}

func TestSEC01_PostgresInvalidURI(t *testing.T) {
	dir := postgresPreflightHome(t)
	path := filepath.Join(dir, "MARK-pass")
	if err := os.WriteFile(path, make([]byte, 1<<20+1), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PGPASSFILE", path)
	for _, tc := range []struct{ name, rest string }{
		{"question", "[x?y]/db?host=%2Fsocket"},
		{"slash", "[x/y]/db"},
		{"comma", "[x,y]/db"},
		{"second host", "example.invalid,[x?y]/db"},
		{"unclosed", "[2001:db8::1/db"},
		{"empty brackets", "[]/db"},
		{"trailing text", "[2001:db8::1]extra/db"},
		{"extra bracket", "[2001:db8::1]]/db"},
		{"invalid IPv6", "[2001:db8:::1]/db"},
		{"bad port", "[2001:db8::1]:MARK/db"},
		{"port out of range", "example.invalid/db?port=65536"},
		{"port count", "example.invalid/db?port=5432,5433"},
		{"bad user", "MARK%zz@example.invalid/db"},
		{"bad password", "user:MARK%00@example.invalid/db"},
		{"bad path", "example.invalid/MARK%xx"},
		{"bad query", "example.invalid/db?MARK"},
		{"extra equals", "example.invalid/db?x=MARK=y"},
		{"space", "example.invalid/db?x=MARK y"},
		{"NUL", "example.invalid/db?x=MARK%00"},
		{"literal NUL", "example.invalid/db?x=MARK\x00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, scheme := range []string{"postgres", "postgresql"} {
				_, err := parsePostgresConfig(scheme+"://"+tc.rest, func(string) (*pgxpool.Config, error) {
					t.Fatal("invalid URI reached the driver")
					return nil, nil
				})
				if err == nil || err.Error() != "invalid database configuration" {
					t.Error("expected a redacted syntax failure before file checks")
				}
			}
		})
	}
}

func TestSEC01_PostgresValidURI(t *testing.T) {
	dir := postgresPreflightHome(t)
	path := filepath.Join(dir, "MARK-test + file")
	if err := os.WriteFile(path, []byte("*:*:*:*:TEST-ONLY\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, rest string }{
		{"IPv6", "[2001:db8::1]/db"},
		{"IPv6 with zone", "[2001:db8::1%25zone]:5433/db"},
		{"mixed", "%2Fsocket:5432,[2001:db8::2]:5433,example.invalid/db"},
		{"encoded", "u%40ser@%2Fsocket/db%20name"},
		{"empty host", ":5432/db"},
		{"query", "[2001:db8::1]/db?host=%2Fsocket&application_name=one+two"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sep := "?"
			if strings.Contains(tc.rest, "?") {
				sep = "&"
			}
			dsn := "postgresql://" + tc.rest + sep + "%70assfile=" + url.PathEscape(path)
			want, err := pgxpool.ParseConfig(dsn)
			if err != nil {
				t.Fatal("invalid pgx fixture")
			}
			p, err := Prepare(dsn, OpenOptions{})
			if err != nil {
				t.Fatal("rejected valid URI")
			}
			a, b := p.cfg.ConnConfig, want.ConnConfig
			if p.cfg.ConnString() != dsn || a.Host != b.Host || a.Port != b.Port || a.Password == "" ||
				a.Password != b.Password || a.Database != b.Database || len(a.Fallbacks) != len(b.Fallbacks) {
				t.Error("configuration differs from pgx")
			}
		})
	}
}

func TestSEC01_PostgresSystemCA(t *testing.T) {
	for _, setting := range []string{"SSL_CERT_FILE", "SSL_CERT_DIR"} {
		for _, kind := range []string{"large", "FIFO"} {
			t.Run(setting+"/"+kind, func(t *testing.T) {
				dir := postgresPreflightHome(t)
				path := filepath.Join(dir, "MARK-ca")
				if setting == "SSL_CERT_DIR" {
					t.Setenv(setting, t.TempDir()+string(os.PathListSeparator)+dir)
				} else {
					t.Setenv(setting, path)
				}
				const dsn = "host=example.invalid sslmode=disable sslrootcert=system user=MARK"
				var err error
				if kind == "FIFO" {
					err = prepareWithFIFO(t, dsn, path)
				} else {
					if err := os.WriteFile(path, make([]byte, 1<<20+1), 0600); err != nil {
						t.Fatal(err)
					}
					_, err = Prepare(dsn, OpenOptions{})
				}
				if err == nil || err.Error() != setting+" must be a regular file of at most 1 MiB" {
					t.Error("expected a path-free refusal naming the CA setting")
				}
			})
		}
	}
}

// Use pgx's real home defaults, with a client identity generated just for this test.
func postgresHomeFiles(t *testing.T) map[string]string {
	t.Helper()
	dir := postgresPreflightHome(t)
	t.Setenv("PGSERVICE", "selected")
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1)}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	crt := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	tlsDir := filepath.Join(dir, ".postgresql")
	if err := os.Mkdir(tlsDir, 0700); err != nil {
		t.Fatal(err)
	}
	paths := make(map[string]string)
	for _, file := range []struct {
		setting, path string
		data          []byte
	}{
		{"sslrootcert", filepath.Join(tlsDir, "root.crt"), crt},
		{"sslcert", filepath.Join(tlsDir, "postgresql.crt"), crt},
		{"sslkey", filepath.Join(tlsDir, "postgresql.key"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8})},
		{"servicefile", filepath.Join(dir, ".pg_service.conf"), []byte("[selected]\nhost=example.invalid\nsslmode=verify-full\n")},
		{"passfile", filepath.Join(dir, ".pgpass"), []byte("*:*:*:*:TEST-ONLY\n")},
	} {
		if err := os.WriteFile(file.path, file.data, 0600); err != nil {
			t.Fatal(err)
		}
		paths[file.setting] = file.path
	}
	return paths
}

func TestSEC01_PostgresFileReplacement(t *testing.T) {
	paths := postgresHomeFiles(t)
	const dsn = "user=MARK"
	p, err := Prepare(dsn, OpenOptions{})
	if err != nil {
		t.Fatal("default files rejected")
	}
	c := p.cfg.ConnConfig
	if c.Host != "example.invalid" || c.Password == "" || c.TLSConfig == nil || c.TLSConfig.RootCAs == nil ||
		c.TLSConfig.InsecureSkipVerify || len(c.TLSConfig.Certificates) != 1 {
		t.Fatal("pgx did not load all five default files")
	}
	for _, setting := range []string{"servicefile", "passfile", "sslrootcert", "sslcert", "sslkey", "SSL_CERT_FILE", "SSL_CERT_DIR"} {
		t.Run(setting, func(t *testing.T) {
			path := paths[setting]
			input := dsn
			if setting == "SSL_CERT_FILE" || setting == "SSL_CERT_DIR" {
				// Use the deferred system pool so the test never changes
				// crypto/x509's process-wide cache.
				input += " sslrootcert=''"
				dir := t.TempDir()
				path = filepath.Join(dir, "MARK-ca")
				if err := os.WriteFile(path, nil, 0600); err != nil {
					t.Fatal(err)
				}
				if setting == "SSL_CERT_FILE" {
					t.Setenv(setting, path)
				} else {
					t.Setenv(setting, dir)
				}
			}
			// Preserve contents, size and mtime. Only the identity changes.
			st, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			replacement := path + ".MARK"
			if err := os.WriteFile(replacement, b, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(replacement, st.ModTime(), st.ModTime()); err != nil {
				t.Fatal(err)
			}
			parsed := false
			cfg, err := parsePostgresConfig(input, func(s string) (*pgxpool.Config, error) {
				if err := os.Rename(replacement, path); err != nil {
					t.Fatal(err)
				}
				cfg, err := pgxpool.ParseConfig(s)
				parsed = err == nil
				return cfg, err
			})
			if !parsed || cfg != nil || err == nil || err.Error() != "database configuration files changed during parsing" {
				t.Error("expected a redacted refusal despite successful driver parsing")
			}
		})
	}
}

func TestSEC01_PostgresFilePrecedence(t *testing.T) {
	dir := postgresPreflightHome(t)
	large := filepath.Join(dir, "MARK-large")
	if err := os.WriteFile(large, make([]byte, 1<<20+1), 0600); err != nil {
		t.Fatal(err)
	}
	svc := filepath.Join(dir, "MARK-service")
	data := "[selected]\nhost=example.invalid\nsslrootcert=" + large + "\n" +
		"[remote]\nhost=example.invalid\nsslrootcert=system\n" +
		"[selected]\nhost=/socket\npassfile=" + large + "\npassfile=\n" +
		"[auth]\nhost=/socket\npassword=TEST-ONLY\n"
	if err := os.WriteFile(svc, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PGSERVICE", "selected")
	t.Setenv("PGSERVICEFILE", svc)
	t.Setenv("PGHOST", "example.invalid")
	t.Setenv("PGPASSFILE", large)
	t.Setenv("PGSSLROOTCERT", large)
	t.Setenv("SSL_CERT_FILE", large)
	for _, tc := range []struct{ name, dsn, want string }{
		{"last section and key", "", ""},
		{"explicit host", "host=example.invalid", "sslrootcert"},
		{"service beats environment", "service=remote", "SSL_CERT_FILE"},
		{"DSN clears service CA", "service=remote sslrootcert=''", "passfile"},
		{"DSN clears both", "service=remote sslrootcert='' passfile=''", ""},
		{"service password", "service=auth", ""},
		{"URI clears password", "postgresql:///db?service=auth&password=", "passfile"},
		{"explicit service file", "servicefile='" + large + "'", "servicefile"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Prepare(tc.dsn, OpenOptions{})
			if tc.want != "" {
				if err == nil || err.Error() != tc.want+" must be a regular file of at most 1 MiB" {
					t.Error("wrong selected file or unredacted refusal")
				}
				return
			}
			if err != nil || p.cfg.ConnString() != tc.dsn {
				t.Fatal("unused file changed the configuration")
			}
			if tc.dsn == "" && p.cfg.ConnConfig.Host != "/socket" {
				t.Error("expected pgx to select the last service section")
			}
		})
	}
	t.Setenv("PGSERVICEFILE", large)
	if _, err := Prepare("servicefile='"+svc+"'", OpenOptions{}); err != nil {
		t.Error("environment service file took priority over DSN")
	}
}

func TestSEC01_PostgresSystemCASelection(t *testing.T) {
	dir := postgresPreflightHome(t)
	file := filepath.Join(dir, "MARK")
	if err := os.WriteFile(file, make([]byte, 1<<20), 0600); err != nil {
		t.Fatal(err)
	}
	roots := t.TempDir()
	if err := os.Symlink(file, filepath.Join(roots, "ca")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("ca", filepath.Join(roots, "alias")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(roots, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSL_CERT_DIR", roots)
	// Verification with no explicit root uses the system pool at handshake
	// time. Prepare must not populate or replace Go's global trust cache.
	const dsn = "host=example.invalid sslmode=verify-full"
	p, err := Prepare(dsn, OpenOptions{})
	if err != nil || p.cfg.ConnConfig.TLSConfig == nil || p.cfg.ConnConfig.TLSConfig.RootCAs != nil {
		t.Fatal("1 MiB CA or system trust handling changed")
	}
	if err := os.Truncate(file, 1<<20+1); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"verify-ca", "verify-full"} {
		if _, err := Prepare("host=example.invalid sslmode="+mode, OpenOptions{}); err == nil || !strings.HasPrefix(err.Error(), "SSL_CERT_DIR ") {
			t.Error("external symlink to oversized CA was missed")
		}
	}
	t.Setenv("SSL_CERT_FILE", file)
	for _, unused := range []string{"host=/socket sslrootcert=system", "host=example.invalid sslmode=disable", "host=example.invalid"} {
		if _, err := Prepare(unused, OpenOptions{}); err != nil {
			t.Error("unused CA override caused a refusal")
		}
	}
}

func TestSEC01_PostgresDefaults(t *testing.T) {
	postgresPreflightHome(t)
	want, err := pgxpool.ParseConfig("")
	if err != nil {
		t.Fatal("pgx defaults unavailable")
	}
	p, err := Prepare("", OpenOptions{})
	if err != nil {
		t.Fatal("empty configuration was rejected")
	}
	a, b := p.cfg.ConnConfig, want.ConnConfig
	if a.Host != b.Host || a.User != b.User || a.Port != b.Port || a.Database != b.Database ||
		a.Password != b.Password || (a.TLSConfig == nil) != (b.TLSConfig == nil) || len(a.Fallbacks) != len(b.Fallbacks) ||
		p.cfg.MaxConns != 10 || a.ConnectTimeout != DefaultConnectTimeout || a.RuntimeParams["timezone"] != "UTC" {
		t.Error("unexpected defaults")
	}
}
