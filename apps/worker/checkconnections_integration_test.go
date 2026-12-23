//go:build integration

package worker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/config/startcheck"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/dnsfeeds"
	policystore "github.com/TED-H-com/Freedom-VPN/internal/policies"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/api/presence"
	"github.com/google/uuid"
)

// TestAPI01_WorkerCheckConnectionsFetchesEachActiveThreatFeed runs the
// worker's connection check against a migrated database. With no active
// threat feed there is no source to fetch, which is not a failure. With one,
// the check fetches its source once and prints one line for it; a source that
// sends what a refresh would refuse is a failure that lets the worker start
// and says what waits, and once a refresh has stored a list the check bounds
// changes with feed_max_removal_percent from dns_config_file. The check
// stores no list and writes no refresh state, audit row or event, and a
// dns_config_file that did not pass skips it.
func TestAPI01_WorkerCheckConnectionsFetchesEachActiveThreatFeed(t *testing.T) {
	pool, dsn := dbtest.NewUnmigratedWithDSN(t)
	ctx := context.Background()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	c := workerCheckFixture(t)
	c.MetricsAddress = "127.0.0.1:0"
	if err := os.WriteFile(c.DatabaseURLFile, []byte(dsn), 0o600); err != nil {
		t.Fatal(err)
	}
	nb, _ := netbirdFake(t)
	pointAtNetBird(t, &c, nb)
	stripe, _ := stripeFake(t, 0)
	storage, _ := storageFake(t, false)

	var body atomic.Value
	body.Store("malware.example.com\nphishing.example.com\n")
	var fetches atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fetches.Add(1)
		_, _ = fmt.Fprint(w, body.Load().(string))
	}))
	t.Cleanup(server.Close)
	feeds := server.Client()
	tr := feeds.Transport.(*http.Transport).Clone()
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	feeds.Transport = tr

	run := func(t *testing.T, c config.Config) string {
		t.Helper()
		var out bytes.Buffer
		if _, err := startcheck.Write(&out, "fvpn-worker", CheckConnections(ctx, c, Clients{NetBird: nb.Client(), Stripe: stripe, Feeds: feeds, Storage: storage}), CheckConnectionsNotReached); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), dsn) || strings.Contains(out.String(), "example.com") {
			t.Fatalf("output prints the database URL or the feed's source:\n%s", out.String())
		}
		return out.String()
	}
	wantLines := func(t *testing.T, out string, lines ...string) {
		t.Helper()
		for _, line := range lines {
			if !strings.Contains(out, "\n"+line+"\n") {
				t.Fatalf("output:\n%s\nwant the line %q", out, line)
			}
		}
	}

	wantLines(t, run(t, c), "skip  threat feeds: no threat feed is active, so there is no source to fetch", "All 5 checks passed.")

	now := time.Now().UTC()
	payload := api.ThreatFeedPayload{Provider: "TEST ONLY", FeedCode: "local-feed", LicenseName: "TEST ONLY", LicenseUrl: "https://example.com/license", CommercialUseBasis: "TEST ONLY fixture approval", Attribution: presence.NewNullNullable[string](), SourceUrl: "https://example.com/feed", Format: api.ThreatFeedPayloadFormatDomainList, Categories: []api.ThreatFeedPayloadCategories{api.ThreatFeedPayloadCategoriesMalware}, ContentSha256: fmt.Sprintf("%x", sha256.Sum256([]byte(body.Load().(string)))), MaxSizeBytes: 4096, ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(48 * time.Hour), UpdateIntervalSeconds: 300}
	raw, _ := json.Marshal(payload)
	code := "local-feed"
	actor := uuid.New()
	ps := policystore.NewStore(pool)
	rev, err := ps.CreateRevision(ctx, policystore.CreateRevisionInput{Code: &code, Type: api.PolicyTypeThreatFeed, SchemaVersion: 1, Payload: raw, Reason: "TEST ONLY feed", ActorID: actor})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ps.ActivateRevision(ctx, policystore.ActivateRevisionInput{DefinitionID: rev.DefinitionID, RevisionID: rev.RevisionID, ExpectedVersion: "1", Reason: "TEST ONLY approval", ActorID: actor}); err != nil {
		t.Fatal(err)
	}
	stored := func() string {
		t.Helper()
		var s string
		if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM dns_feed_contents)::text||' contents, '||(SELECT count(*) FROM audit_events)::text||' audit rows, '||(SELECT count(*) FROM outbox_events)::text||' events, state '||coalesce((SELECT string_agg(row_to_json(s)::text,';') FROM dns_feed_refresh_state s),'none')`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := stored()

	wantLines(t, run(t, c), "ok    threat feed local-feed", "All 6 checks passed.")
	if n := fetches.Load(); n != 1 {
		t.Fatalf("the source was fetched %d times, want once", n)
	}
	body.Store("other.example.com\n")
	wantLines(t, run(t, c),
		"FAIL  threat feed local-feed: its source sends content other than the content approved for this revision (the SHA-256 digest differs), and no good list is stored for it yet; review what the source sends and approve a revision with that content's digest (content_mismatch)",
		"1 of 6 checks failed; fvpn-worker starts, but until it passes, "+FeedLater+".")
	if after := stored(); after != before {
		t.Fatalf("the check changed what is stored:\nbefore %s\nafter  %s", before, after)
	}

	// After a refresh stores the approved list, the check judges a change
	// with the removal bound in dns_config_file.
	body.Store("malware.example.com\nphishing.example.com\n")
	refresh, err := dnsfeeds.New(pool, dnsfeeds.Options{Client: feeds})
	if err != nil {
		t.Fatal(err)
	}
	event, _ := json.Marshal(map[string]string{"revision_id": rev.RevisionID.String()})
	if _, err := refresh.Handle(ctx, db.ClaimedEvent{OutboxEvent: db.OutboxEvent{ID: uuid.New(), EventType: dnsfeeds.EventRefresh, SchemaVersion: 1, Payload: event}}); err != nil {
		t.Fatal(err)
	}
	body.Store("malware.example.com\n")
	wantLines(t, run(t, c), "ok    threat feed local-feed")
	strict := filepath.Join(t.TempDir(), "dns.json")
	// TEST ONLY documentation prefix.
	if err := os.WriteFile(strict, []byte(`{"upstreams":["192.0.2.53:53"],"feed_max_removal_percent":20}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c.DNSConfigFile = strict
	before = stored()
	wantLines(t, run(t, c), "FAIL  threat feed local-feed: its source's list removes more than 20% of the last good or the approved list, or adds more domains than the approved list has, so a refresh keeps the last good list; review the change and approve a new revision of the feed if it is right (delta_breach)")
	if after := stored(); after != before {
		t.Fatalf("the check changed what is stored:\nbefore %s\nafter  %s", before, after)
	}

	fetched := fetches.Load()
	c.DNSConfigFile = filepath.Join(t.TempDir(), "absent")
	wantLines(t, run(t, c), "skip  threat feeds: dns_config_file did not pass its check")
	if fetches.Load() != fetched {
		t.Fatal("a dns_config_file that did not pass still fetched the source")
	}
}
