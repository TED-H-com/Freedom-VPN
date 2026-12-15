//go:build integration

package worker

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/dnspublish"
	dnsstore "github.com/TED-H-com/Freedom-VPN/internal/dnspublish/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// dnsSeries returns the DNS profile gauge by state and the threat feed gauge
// by feed code.
func dnsSeries(t *testing.T, metrics *prometheus.Registry) (profiles, feeds map[string]float64) {
	t.Helper()
	return gaugeSeries(t, metrics, "fvpn_worker_dns_profiles", "state"),
		gaugeSeries(t, metrics, "fvpn_worker_threat_feed_valid_until_seconds", "feed_code")
}

func observeDNS(t *testing.T, d *Dispatcher, metrics *prometheus.Registry) (profiles, feeds map[string]float64) {
	t.Helper()
	d.backlogNext.Store(0)
	d.observeBacklog(t.Context())
	return dnsSeries(t, metrics)
}

// dnsPolicy is a policy definition and the revisions written for it.
type dnsPolicy struct {
	def  uuid.UUID
	revs []uuid.UUID
}

// addRevision writes the next revision of a policy definition, creating the
// definition with its first one, and makes it the active revision.
func addRevision(t *testing.T, pool *pgxpool.Pool, p *dnsPolicy, typ string, payload any) uuid.UUID {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if p.def == uuid.Nil {
		p.def = uuid.New()
		if _, err := pool.Exec(t.Context(), `INSERT INTO policy_definitions(id,type,code,generation) VALUES($1,$2,$3,1)`, p.def, typ, typ+"-"+p.def.String()[:8]); err != nil {
			t.Fatal(typ, err)
		}
	}
	rev := uuid.New()
	sum := sha256.Sum256(raw)
	if _, err := pool.Exec(t.Context(), `INSERT INTO policy_revisions(id,definition_id,type,revision,schema_version,payload,payload_hash,signing_key_ref,created_by) VALUES($1,$2,$3,$4,1,$5::jsonb,$6,'TEST ONLY','TEST ONLY')`, rev, p.def, typ, len(p.revs)+1, string(raw), sum[:]); err != nil {
		t.Fatal(typ, err)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE policy_definitions SET active_revision_id=$2,generation=generation+1,resource_version=resource_version+1 WHERE id=$1`, p.def, rev); err != nil {
		t.Fatal(typ, err)
	}
	p.revs = append(p.revs, rev)
	return rev
}

// threatFeed activates a threat feed revision whose approval is valid from an
// hour before now until validUntil.
func threatFeed(t *testing.T, pool *pgxpool.Pool, p *dnsPolicy, code string, validUntil time.Time) uuid.UUID {
	t.Helper()
	return addRevision(t, pool, p, "threat_feed", map[string]any{"feed_code": code, "valid_from": time.Now().Add(-time.Hour).UTC(), "valid_until": validUntil.UTC()})
}

// dnsProfile activates a DNS profile revision that pins the given threat feed
// revisions.
func dnsProfile(t *testing.T, pool *pgxpool.Pool, p *dnsPolicy, feeds ...uuid.UUID) uuid.UUID {
	t.Helper()
	ids := []string{}
	for _, f := range feeds {
		ids = append(ids, f.String())
	}
	return addRevision(t, pool, p, "dns_profile", map[string]any{"profile_code": "TEST ONLY", "threat_feed_revision_ids": ids})
}

// publish writes a resolver document for a profile revision and the
// profile's first publication head, pointing at it with the given status.
func publish(t *testing.T, pool *pgxpool.Pool, p dnsPolicy, rev uuid.UUID, generation int, status string) {
	t.Helper()
	doc := []byte(fmt.Sprintf(`{"schema_version":1,"generation":%d}`, generation))
	sum := fmt.Sprintf("%x", sha256.Sum256(doc))
	if _, err := pool.Exec(t.Context(), `INSERT INTO dns_resolver_documents(profile_revision_id,definition_id,profile_code,policy_generation,document_sha256,document,canonical_bytes) VALUES($1,$2,'TEST ONLY',$3,$4,$5::jsonb,$6)`, rev, p.def, generation, sum, string(doc), doc); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO dns_publication_heads(definition_id,profile_revision_id,policy_generation,document_sha256,status) VALUES($1,$2,$3,$4,$5)`, p.def, rev, generation, sum, status); err != nil {
		t.Fatal(err)
	}
}

// The profile gauge counts an active profile as served exactly when the
// document lookup finds its resolver document, so a profile awaiting its
// first publication, a withdrawn head, a head left at an older revision and a
// pinned feed whose approval has ended each count as unserved, and an
// inactive profile is not counted. Each active threat feed code exports the
// end of its approval, the earliest when definitions share a code, and loses
// its series when no revision of it is active.
func TestDNSPublication_ProfilesFollowTheLookupAndFeedsExportTheirApprovalEnd(t *testing.T) {
	pool := dbtest.New(t)
	d, metrics, logs := backlogDispatcher(t, pool)
	profiles, feeds := observeDNS(t, d, metrics)
	for _, state := range DNSProfileStates {
		if v, ok := profiles[state]; !ok || v != 0 {
			t.Fatal("an empty state reads 0", state, profiles)
		}
	}
	if len(profiles) != len(DNSProfileStates) || len(feeds) != 0 {
		t.Fatal("before any policy", profiles, feeds)
	}

	now := time.Now().Truncate(time.Second)
	var current, shared, soon, expired, retired dnsPolicy
	currentRev := threatFeed(t, pool, &current, "feed-current", now.Add(30*24*time.Hour))
	threatFeed(t, pool, &shared, "feed-current", now.Add(20*24*time.Hour))
	soonRev := threatFeed(t, pool, &soon, "feed-soon", now.Add(2*24*time.Hour))
	expiredRev := addRevision(t, pool, &expired, "threat_feed", map[string]any{"feed_code": "feed-expired", "valid_from": now.Add(-48 * time.Hour).UTC(), "valid_until": now.Add(-time.Hour).UTC()})
	threatFeed(t, pool, &retired, "feed-retired", now.Add(time.Hour))
	if _, err := pool.Exec(t.Context(), `UPDATE policy_definitions SET active_revision_id=NULL,resource_version=resource_version+1 WHERE id=$1`, retired.def); err != nil {
		t.Fatal(err)
	}

	var served, awaiting, withdrawn, older, lapsed, inactive dnsPolicy
	publish(t, pool, served, dnsProfile(t, pool, &served, currentRev, soonRev), 2, "active")
	dnsProfile(t, pool, &awaiting, currentRev)
	publish(t, pool, withdrawn, dnsProfile(t, pool, &withdrawn, currentRev), 2, "withdrawn")
	publish(t, pool, older, dnsProfile(t, pool, &older), 2, "active")
	dnsProfile(t, pool, &older)
	publish(t, pool, lapsed, dnsProfile(t, pool, &lapsed, expiredRev), 2, "active")
	publish(t, pool, inactive, dnsProfile(t, pool, &inactive), 2, "active")
	if _, err := pool.Exec(t.Context(), `UPDATE policy_definitions SET active_revision_id=NULL,resource_version=resource_version+1 WHERE id=$1`, inactive.def); err != nil {
		t.Fatal(err)
	}

	profiles, feeds = observeDNS(t, d, metrics)
	if profiles["served"] != 1 || profiles["unserved"] != 4 || len(profiles) != 2 {
		t.Fatal("profiles", profiles)
	}
	// The fixtures' documents are not real resolver documents, so the lookup
	// refuses the one it finds; what must agree is whether it finds one.
	reader := dnsstore.NewDocumentReader(pool)
	for _, c := range []struct {
		name   string
		p      dnsPolicy
		served bool
	}{{"served", served, true}, {"awaiting", awaiting, false}, {"withdrawn", withdrawn, false}, {"older", older, false}, {"lapsed", lapsed, false}} {
		if _, err := reader.LatestPublished(t.Context(), c.p.def); errors.Is(err, dnspublish.ErrDocumentNotFound) == c.served {
			t.Fatal("the gauge and the document lookup disagree on", c.name, err)
		}
	}
	want := map[string]time.Time{"feed-current": now.Add(20 * 24 * time.Hour), "feed-soon": now.Add(2 * 24 * time.Hour), "feed-expired": now.Add(-time.Hour)}
	if len(feeds) != len(want) {
		t.Fatal("feed codes", feeds)
	}
	for code, at := range want {
		if feeds[code] != float64(at.Unix()) {
			t.Fatal("approval end", code, feeds)
		}
	}

	// A replaced feed revision moves its code's approval end; a code with no
	// active revision left loses its series.
	threatFeed(t, pool, &soon, "feed-soon", now.Add(90*24*time.Hour))
	if _, err := pool.Exec(t.Context(), `UPDATE policy_definitions SET active_revision_id=NULL,resource_version=resource_version+1 WHERE id=$1`, expired.def); err != nil {
		t.Fatal(err)
	}
	profiles, feeds = observeDNS(t, d, metrics)
	if _, ok := feeds["feed-expired"]; ok || len(feeds) != 2 || feeds["feed-soon"] != float64(now.Add(90*24*time.Hour).Unix()) {
		t.Fatal("after the feed changes", feeds)
	}
	// The served profile pins the replaced revision, which is no longer the
	// feed's active one; the lapsed profile's feed is now inactive.
	if profiles["served"] != 0 || profiles["unserved"] != 5 {
		t.Fatal("profiles after the feed changes", profiles)
	}
	if logs.Len() != 0 {
		t.Fatal("a successful read logs nothing", logs.String())
	}
}

// A failed DNS publication read removes only the DNS series, keeps the
// backlog, WAL archiver, retention purge and operations series, and logs once
// for each streak of failures without the error text; a cancelled read
// changes nothing.
func TestDNSPublication_ReadFailureRemovesSeriesAndLogsOncePerStreak(t *testing.T) {
	pool := dbtest.New(t)
	d, metrics, logs := backlogDispatcher(t, pool)
	var feed dnsPolicy
	threatFeed(t, pool, &feed, "feed-failure", time.Now().Add(24*time.Hour))
	if profiles, feeds := observeDNS(t, d, metrics); len(profiles) != len(DNSProfileStates) || len(feeds) != 1 {
		t.Fatal("first read not exported", profiles, feeds)
	}

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	d.readDNSPublication(cancelled, cancelled)
	if profiles, feeds := dnsSeries(t, metrics); len(profiles) == 0 || len(feeds) == 0 || logs.Len() != 0 {
		t.Fatal("a cancelled read changed the gauges", logs.String())
	}

	expired, cancelExpired := context.WithTimeout(t.Context(), -time.Second)
	defer cancelExpired()
	for streak := 1; streak <= 2; streak++ {
		for range 2 {
			d.readDNSPublication(t.Context(), expired)
			if profiles, feeds := dnsSeries(t, metrics); len(profiles)+len(feeds) != 0 {
				t.Fatal("a failed read left series", profiles, feeds)
			}
		}
		if _, _, ok := backlogSeries(t, metrics); !ok || len(walSeries(t, metrics)) == 0 || len(purgeSeries(t, metrics)) == 0 {
			t.Fatal("a DNS read failure removed the backlog, WAL or purge series")
		}
		if count, _, _ := operationsSeries(t, metrics); len(count) != len(OperationAttentionStatuses) {
			t.Fatal("a DNS read failure removed the operations series", count)
		}
		if n := strings.Count(logs.String(), "DNS_PUBLICATION_READ_FAILED"); n != streak {
			t.Fatalf("streak %d logged %d failures: %s", streak, n, logs.String())
		}
		d.readDNSPublication(t.Context(), t.Context())
		if profiles, feeds := dnsSeries(t, metrics); len(profiles) != len(DNSProfileStates) || len(feeds) != 1 {
			t.Fatal("not exported after recovery", profiles, feeds)
		}
		if n := strings.Count(logs.String(), "DNS publication read recovered"); n != streak {
			t.Fatalf("streak %d logged %d recoveries: %s", streak, n, logs.String())
		}
	}
	if strings.Contains(logs.String(), `"error"`) {
		t.Fatal("failure log carries the error text", logs.String())
	}
}
