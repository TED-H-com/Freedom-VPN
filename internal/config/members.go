package config

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/mail"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/billing"
	"github.com/TED-H-com/Freedom-VPN/internal/entitlement"
)

// Members contains explicit approved business settings. Zero grace/trial means
// disabled only when explicitly supplied; there are no production business defaults.
// The main configuration points to this separately protected JSON file.
type Members struct {
	Provider            string               `json:"provider"`
	APIKeyFile          string               `json:"api_key_file"`
	WebhookSecretFiles  []string             `json:"webhook_secret_files"`
	VaultActiveKey      string               `json:"vault_active_key"`
	VaultKeyFiles       map[string]string    `json:"vault_key_files"`
	LiveMode            *bool                `json:"live_mode"`
	PriceIDs            []string             `json:"price_ids"`
	ReturnURLs          []string             `json:"return_urls"`
	FullRefundPolicy    billing.RefundPolicy `json:"full_refund_policy"`
	GraceSeconds        *int                 `json:"grace_seconds"`
	GraceReason         string               `json:"grace_reason"`
	TrialMaxSeconds     *int                 `json:"trial_max_seconds"`
	GrantMaxSeconds     int                  `json:"grant_max_seconds"`
	DeviceLimit         int                  `json:"device_limit"`
	PortalTTLSeconds    int                  `json:"portal_ttl_seconds"`
	BillingLeaseSeconds int                  `json:"billing_lease_seconds"`
	MaxWebhookBytes     int                  `json:"max_webhook_bytes"`
	ReconcileSeconds    int                  `json:"reconcile_seconds"`
	DeviceSyncSeconds   int                  `json:"device_sync_seconds"`
	NetBirdURL          string               `json:"netbird_url"`
	NetBirdDeployment   string               `json:"netbird_deployment"`
	NetBirdTokenFile    string               `json:"netbird_token_file"`
	OverlayScope        string               `json:"overlay_scope"`
	// SupportEmail is the optional address members are given for help; the
	// portal shows it, for example beside DNS protection.
	SupportEmail string `json:"support_email"`
}

func (c Members) Entitlements() (entitlement.Config, error) {
	if c.GraceSeconds == nil || c.TrialMaxSeconds == nil {
		return entitlement.Config{}, errors.New("grace_seconds and trial_max_seconds required")
	}
	const maxSeconds = int((366 * 24 * time.Hour) / time.Second)
	if *c.GraceSeconds < 0 || *c.GraceSeconds > maxSeconds || c.GrantMaxSeconds <= 0 || c.GrantMaxSeconds > maxSeconds || *c.TrialMaxSeconds < 0 || *c.TrialMaxSeconds > c.GrantMaxSeconds {
		return entitlement.Config{}, entitlement.ErrInvalid
	}
	out := entitlement.Config{GraceDuration: time.Duration(*c.GraceSeconds) * time.Second, GraceReason: c.GraceReason, MaxTrialDuration: time.Duration(*c.TrialMaxSeconds) * time.Second, MaxGrantDuration: time.Duration(c.GrantMaxSeconds) * time.Second, DefaultDeviceLimit: c.DeviceLimit}
	return out, out.Validate()
}
func (c Members) Validate() error {
	if _, e := c.Entitlements(); e != nil {
		return errors.New("invalid member business settings")
	}
	if c.LiveMode == nil {
		return errors.New("live_mode is required (false for test payments, true for live payments)")
	}
	if *c.LiveMode {
		// The published example is usable only in a separate test deployment.
		// Reject its marked references before the runtime opens any of them.
		refs := []string{c.APIKeyFile, c.VaultActiveKey, c.NetBirdTokenFile, c.NetBirdDeployment, c.OverlayScope, c.GraceReason}
		refs = append(refs, c.WebhookSecretFiles...)
		refs = append(refs, c.PriceIDs...)
		for id, path := range c.VaultKeyFiles {
			refs = append(refs, id, path)
		}
		for _, ref := range refs {
			upper := strings.ToUpper(ref)
			if strings.Contains(upper, "TEST-ONLY") || strings.Contains(upper, "TEST ONLY") {
				return errors.New("live_mode=true refuses TEST ONLY settings in members_config_file")
			}
		}
	}
	if c.Provider != "stripe" || c.APIKeyFile == "" || len(c.WebhookSecretFiles) == 0 || c.VaultActiveKey == "" || c.VaultKeyFiles[c.VaultActiveKey] == "" || len(c.PriceIDs) == 0 || len(c.ReturnURLs) == 0 || c.NetBirdDeployment == "" || c.NetBirdTokenFile == "" || c.OverlayScope == "" {
		return errors.New("member provider and NetBird settings required")
	}
	if c.FullRefundPolicy != billing.RevokeRefundedPeriod && c.FullRefundPolicy != billing.KeepRefundedPeriod {
		return errors.New("refund policy required")
	}
	if c.PortalTTLSeconds < 1 || c.PortalTTLSeconds > 300 || c.BillingLeaseSeconds < 1 || c.BillingLeaseSeconds > 600 || c.MaxWebhookBytes < 1024 || c.MaxWebhookBytes > 4<<20 || c.ReconcileSeconds < 1 || c.ReconcileSeconds > 86400 || c.DeviceSyncSeconds < 1 || c.DeviceSyncSeconds > 3600 {
		return errors.New("invalid member timing bounds")
	}
	for _, id := range c.PriceIDs {
		if strings.TrimSpace(id) == "" || len(id) > 255 {
			return errors.New("invalid price reference")
		}
	}
	for _, raw := range append(append([]string{}, c.ReturnURLs...), c.NetBirdURL) {
		u, e := url.Parse(raw)
		if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" {
			return errors.New("member URLs must use HTTPS")
		}
	}
	u, _ := url.Parse(c.NetBirdURL)
	if strings.Trim(u.Path, "/") != "api" || u.RawQuery != "" {
		return errors.New("invalid NetBird API URL")
	}
	if c.SupportEmail != "" {
		a, e := mail.ParseAddress(c.SupportEmail)
		if e != nil || a.Name != "" || a.Address != c.SupportEmail || len(c.SupportEmail) > 254 {
			return errors.New("invalid member support email")
		}
	}
	return nil
}

// ManagementURL is the NetBird management address that members enter in the
// NetBird app: the scheme and host of netbird_url, whose path Validate fixes
// to /api. It is empty when netbird_url does not parse.
func (c Members) ManagementURL() string {
	u, e := url.Parse(c.NetBirdURL)
	if e != nil || u.Host == "" {
		return ""
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host}).String()
}
func LoadMembers(path string) (Members, error) {
	var c Members
	f, e := os.Open(path)
	if e != nil {
		return c, fileFailed("cannot open member configuration", "member configuration", "members_config_file", stepOpen, e, nil, 1<<20)
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, 1<<20))
	d.DisallowUnknownFields()
	if e := d.Decode(&c); e != nil {
		return c, fileFailed("invalid member configuration", "member configuration", "members_config_file", stepDecode, e, f, 1<<20)
	}
	var extra any
	if e := d.Decode(&extra); e != io.EOF {
		return c, fileFailed("trailing member configuration", "member configuration", "members_config_file", stepTrailing, e, f, 1<<20)
	}
	return c, c.Validate()
}

// LogValue prevents accidental formatting of deployment details and secret paths.
func (c Members) String() string       { return "[REDACTED member configuration]" }
func (c Members) LogValue() slog.Value { return slog.StringValue(c.String()) }
