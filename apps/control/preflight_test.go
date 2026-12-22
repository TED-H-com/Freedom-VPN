package control

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAT28_OfflineChecksRejectInvalidInputsBeforeConnecting(t *testing.T) {
	c, _ := metricsConfig(t)
	c.DatabaseURLFile = filepath.Join(t.TempDir(), "database")
	c.PublicOrigin = "https://portal.example.invalid"
	c.OIDCIssuer = "https://id.example.invalid"
	c.OIDCClientID = "test"
	c.AdminClaim = "roles"
	c.AdminValue = "admin"
	c.MFAAMR = []string{" "}
	if _, err := CheckConfig(c); err == nil || !strings.Contains(err.Error(), "mfa_amr") {
		t.Fatalf("blank MFA accepted or misdiagnosed: %v", err)
	}
	c.MFAAMR = []string{"mfa"}
	if err := os.WriteFile(c.DatabaseURLFile, []byte("postgres://test:TEST-ONLY@db.example.invalid/db?sslmode=disable"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := CheckConfig(c); err == nil || !strings.Contains(err.Error(), "database_url_file") || strings.Contains(err.Error(), "TEST-ONLY") {
		t.Fatalf("insecure remote database accepted or secret leaked: %v", err)
	}
	if err := os.WriteFile(c.DatabaseURLFile, []byte("postgres://127.0.0.1:1/test?sslmode=disable"), 0600); err != nil {
		t.Fatal(err)
	}
	c.TLSKeyFile = filepath.Join(t.TempDir(), "absent")
	if _, err := CheckConfig(c); err == nil || !strings.Contains(err.Error(), "tls_key_file") || strings.Contains(err.Error(), c.TLSKeyFile) {
		t.Fatalf("missing TLS key accepted or path leaked: %v", err)
	}
}
