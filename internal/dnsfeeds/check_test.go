package dnsfeeds

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/dnspolicy"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
)

// TestD054_CheckWordsSayWhyARefreshRefusesTheSource gives every result a
// refresh can record, and Check's own stored_unreadable, the words
// -check-connections prints: each names what is wrong and ends with the
// result in brackets, as the refresh metric labels it, and none repeats the
// source address, which can carry the provider's account details. A feed a
// refresh would accept has no words.
func TestD054_CheckWordsSayWhyARefreshRefusesTheSource(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	p := testPayload("a.example.com\n", now)
	p.SourceUrl = "https://example.com/TEST-ONLY-account-token/feed"
	checked := func(reason string) feedCheck {
		return feedCheck{Checked: Checked{FeedCode: p.FeedCode, Reason: reason}, payload: p, removal: DefaultMaxRemovalPercent, now: now}
	}
	if words := checked("").describe(); words != "" {
		t.Fatalf("accepted feed has words %q", words)
	}
	for reason, want := range map[string]string{
		"ssrf_refused":         "must be an https address on port 443 with a host name, not an IP address",
		"fetch_failed":         "within " + dnspolicy.DefaultFetchTimeout.String(),
		"http_status":          "other than 200 OK",
		"read_failed":          "stopped sending",
		"parse_error":          "not valid in a domain list, or more than 12000 domains",
		"invalid_size":         "maximum download size is 0",
		"oversize":             "more than the 4096 bytes",
		"content_mismatch":     "the SHA-256 digest differs",
		"zero_rules":           "no domains in it",
		"delta_breach":         "removes more than 50% of the last good or the approved list",
		"content_too_large":    "over 512 KiB",
		ReasonStoredUnreadable: "could not be read from the database",
		"invalid_config":       "a refresh cannot use its settings",
		"a_new_result":         "a refresh would refuse what its source sends",
	} {
		words := checked(reason).describe()
		if !strings.Contains(words, want) || !strings.HasSuffix(words, " ("+reason+")") {
			t.Errorf("%s: words %q, want them to contain %q and end with the result", reason, words, want)
		}
		if strings.Contains(words, "TEST-ONLY-account-token") || strings.Contains(words, "example.com") {
			t.Errorf("%s: words repeat the source address: %q", reason, words)
		}
	}

	hosts := checked("parse_error")
	hosts.payload.Format = api.ThreatFeedPayloadFormatHosts
	if words := hosts.describe(); !strings.Contains(words, "not valid in a hosts file") {
		t.Errorf("hosts parse_error: %q", words)
	}
	early := checked("outside_validity")
	early.now = p.ValidFrom.Add(-time.Minute)
	if words := early.describe(); !strings.Contains(words, "approval period starts at "+p.ValidFrom.Format(time.RFC3339)) {
		t.Errorf("not yet valid: %q", words)
	}
	late := checked("outside_validity")
	late.now = p.ValidUntil
	if words := late.describe(); !strings.Contains(words, "approval period ended at "+p.ValidUntil.Format(time.RFC3339)) || !strings.Contains(words, "approve a new revision") {
		t.Errorf("expired: %q", words)
	}
	blank := checked("invalid_config")
	blank.payload.Attribution.Set(" ")
	if words := blank.describe(); !strings.Contains(words, "attribution note is blank") {
		t.Errorf("blank attribution: %q", words)
	}
	empty := checked("invalid_config")
	empty.previous = &Content{}
	if words := empty.describe(); !strings.Contains(words, "approved list stored for it is empty") {
		t.Errorf("empty approved list: %q", words)
	}
	bound := checked("invalid_config")
	bound.removal = 80
	if words := bound.describe(); !strings.Contains(words, "removal bound of 80% is outside 0 to 50%") || !strings.Contains(words, "feed_max_removal_percent") {
		t.Errorf("removal bound: %q", words)
	}
}

// TestD054_CheckWithoutADatabaseSaysSo refuses to read the feeds without a
// connection pool, saying so in words.
func TestD054_CheckWithoutADatabaseSaysSo(t *testing.T) {
	_, err := Check(context.Background(), nil, nil, DefaultMaxRemovalPercent, time.Now())
	if err == nil || err.Error() != "could not read the active threat feeds: no database connection" {
		t.Fatalf("err = %v", err)
	}
}
