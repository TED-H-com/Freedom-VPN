package config

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func validMemberSettings() Members {
	zero := 0
	live := false
	return Members{Provider: "stripe", APIKeyFile: "TEST-ONLY-api-key", WebhookSecretFiles: []string{"TEST-ONLY-webhook"}, VaultActiveKey: "TEST-ONLY", VaultKeyFiles: map[string]string{"TEST-ONLY": "TEST-ONLY-vault-key"}, LiveMode: &live, PriceIDs: []string{"TEST-ONLY-price"}, ReturnURLs: []string{"https://portal.example.invalid/billing/return"}, FullRefundPolicy: "revoke_original_period", GraceSeconds: &zero, TrialMaxSeconds: &zero, GrantMaxSeconds: 86400, DeviceLimit: 3, PortalTTLSeconds: 60, BillingLeaseSeconds: 60, MaxWebhookBytes: 1 << 20, ReconcileSeconds: 300, DeviceSyncSeconds: 30, NetBirdURL: "https://netbird.example.invalid/api", NetBirdDeployment: "TEST-ONLY", NetBirdTokenFile: "TEST-ONLY-netbird-key", OverlayScope: "TEST-ONLY"}
}
func TestBILL01_ExplicitBusinessSettingsAndRedactedConfiguration(t *testing.T) {
	c := validMemberSettings()
	if e := c.Validate(); e != nil {
		t.Fatal(e)
	}
	for _, mutate := range []func(*Members){func(c *Members) { c.DeviceLimit = 0 }, func(c *Members) { c.GraceSeconds = nil }, func(c *Members) { c.TrialMaxSeconds = nil }, func(c *Members) { c.PriceIDs = nil }, func(c *Members) { c.LiveMode = nil }, func(c *Members) { c.FullRefundPolicy = "" }, func(c *Members) { c.NetBirdURL = "http://netbird.example.invalid/api" }} {
		bad := c
		mutate(&bad)
		if bad.Validate() == nil {
			t.Fatal("missing/unsafe business setting accepted")
		}
	}
	var logs bytes.Buffer
	slog.New(slog.NewJSONHandler(&logs, nil)).Info("config", "members", c)
	for _, v := range []string{c.APIKeyFile, c.NetBirdURL, c.NetBirdTokenFile, c.VaultKeyFiles[c.VaultActiveKey]} {
		if strings.Contains(logs.String(), v) {
			t.Fatal("configuration leaked secret location")
		}
	}
	if got := Defaults().MembersConfigFile; got != "" {
		t.Fatal("unexpected implicit member configuration")
	}
}

// TestMEM01_MemberConnectionSettings: members enter the NetBird management
// address, the scheme and host of netbird_url, and support_email is optional
// but must be a bare address when set (§7.3).
func TestMEM01_MemberConnectionSettings(t *testing.T) {
	c := validMemberSettings()
	if got := c.ManagementURL(); got != "https://netbird.example.invalid" {
		t.Fatalf("ManagementURL = %q", got)
	}
	c.NetBirdURL = "https://netbird.example.invalid:8443/api/"
	if got := c.ManagementURL(); got != "https://netbird.example.invalid:8443" {
		t.Fatalf("ManagementURL with a port = %q", got)
	}
	if got := (Members{NetBirdURL: "%"}).ManagementURL(); got != "" {
		t.Fatalf("ManagementURL of an unparsable URL = %q", got)
	}
	for _, ok := range []string{"", "support@example.invalid", "help.desk+vpn@example.invalid"} {
		c := validMemberSettings()
		c.SupportEmail = ok
		if e := c.Validate(); e != nil {
			t.Errorf("support_email %q refused: %v", ok, e)
		}
	}
	for _, bad := range []string{"support", "Support <support@example.invalid>", " support@example.invalid", "support@example.invalid, other@example.invalid", strings.Repeat("a", 250) + "@example.invalid"} {
		c := validMemberSettings()
		c.SupportEmail = bad
		if c.Validate() == nil {
			t.Errorf("support_email %q accepted", bad)
		}
	}
}

func TestBILL01_LiveModeRefusesFixtureSettings(t *testing.T) {
	c := validMemberSettings()
	c.LiveMode = nil
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "live_mode") {
		t.Fatalf("missing live_mode: %v", err)
	}
	live := true
	c.LiveMode = &live
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "live_mode=true") {
		t.Fatalf("accepted test example in live mode: %v", err)
	}
	c.APIKeyFile, c.NetBirdTokenFile = "api.key", "netbird.token"
	c.VaultActiveKey = "v1"
	c.VaultKeyFiles = map[string]string{"v1": "vault.key"}
	c.WebhookSecretFiles = []string{"webhook.key"}
	c.PriceIDs = []string{"price_reference"}
	c.NetBirdDeployment, c.OverlayScope = "deployment", "overlay"
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.VaultKeyFiles["previous"] = "TEST-ONLY-key"
	if err := c.Validate(); err == nil {
		t.Fatal("accepted test decryption key in live vault")
	}
}
