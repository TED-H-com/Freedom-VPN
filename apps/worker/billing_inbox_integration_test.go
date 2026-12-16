//go:build integration

package worker

import (
	"context"
	"crypto/rand"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/billing"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/entitlement"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

func billingInboxSeries(t *testing.T, metrics *prometheus.Registry) (count, oldest map[string]float64) {
	t.Helper()
	return gaugeSeries(t, metrics, "fvpn_worker_billing_inbox", "status"),
		gaugeSeries(t, metrics, "fvpn_worker_billing_inbox_oldest_seconds", "status")
}

func observeBillingInbox(t *testing.T, d *Dispatcher, metrics *prometheus.Registry) (count, oldest map[string]float64) {
	t.Helper()
	d.backlogNext.Store(0)
	d.observeBacklog(t.Context())
	count, oldest = billingInboxSeries(t, metrics)
	if len(count) != len(BillingInboxStatuses) || len(oldest) != len(BillingInboxStatuses) {
		t.Fatal("not exported", count, oldest)
	}
	return count, oldest
}

// inboxWant is what one status should read: its count and the bounds of the
// oldest event's age in seconds.
type inboxWant struct {
	count          float64
	minAge, maxAge float64
}

// wantBillingInbox checks every status; a status not in want reads 0 and 0.
func wantBillingInbox(t *testing.T, count, oldest map[string]float64, want map[string]inboxWant) {
	t.Helper()
	for _, s := range BillingInboxStatuses {
		w := want[s]
		if count[s] != w.count || oldest[s] < w.minAge || oldest[s] > w.maxAge {
			t.Fatalf("status %s reads %v events, oldest %v seconds; want %v events, oldest between %v and %v: %v %v", s, count[s], oldest[s], w.count, w.minAge, w.maxAge, count, oldest)
		}
	}
}

// backdateInboxEvent moves an inbox event's received_at back by ago, past the
// trigger that keeps it immutable, in this disposable database only.
func backdateInboxEvent(t *testing.T, pool *pgxpool.Pool, id uuid.UUID, ago time.Duration) {
	t.Helper()
	for _, q := range []string{
		`ALTER TABLE inbox_events DISABLE TRIGGER inbox_events_identity`,
		`UPDATE inbox_events SET received_at=clock_timestamp()-make_interval(secs=>` + strconv.Itoa(int(ago.Seconds())) + `) WHERE id='` + id.String() + `'`,
		`ALTER TABLE inbox_events ENABLE TRIGGER inbox_events_identity`,
	} {
		if _, err := pool.Exec(t.Context(), q); err != nil {
			t.Fatal(q, err)
		}
	}
}

// billingInboxFixture is a member with an active paid subscription at the fake
// provider, and the billing service the worker's billing job uses.
func billingInboxFixture(t *testing.T) (*memberPolicyFixture, *billing.Service, *billing.FakeProvider) {
	t.Helper()
	f := newMemberPolicyFixture(t, true)
	f.member = uuid.New()
	f.sql(`INSERT INTO members(id) VALUES($1)`, f.member)
	now := time.Now().UTC().Truncate(time.Second)
	provider := billing.NewFakeProvider()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	vault, err := billing.NewVault("TEST ONLY", map[string][]byte{"TEST ONLY": key})
	clear(key)
	if err != nil {
		t.Fatal(err)
	}
	plan, revision, sub := uuid.New(), uuid.New(), uuid.New()
	f.sql(`INSERT INTO plans(id,code) VALUES($1,'TEST ONLY billing inbox')`, plan)
	var groups []uuid.UUID
	if err := f.pool.QueryRow(t.Context(), `SELECT exit_group_ids FROM plan_revisions LIMIT 1`).Scan(&groups); err != nil {
		t.Fatal(err)
	}
	f.sql(`INSERT INTO plan_revisions(id,plan_id,revision,device_limit,exit_group_ids,provider,provider_price_ref,schema_version,payload) VALUES($1,$2,1,3,$3,'fake','TEST-price',1,'{}')`, revision, plan, groups)
	f.sql(`INSERT INTO billing_customers(id,member_id,provider,external_customer_id) VALUES($1,$2,'fake','TEST-customer')`, uuid.New(), f.member)
	f.sql(`INSERT INTO subscriptions(id,member_id,provider,external_subscription_id,external_customer_id,plan_revision_id,provider_status,is_active) VALUES($1,$2,'fake','TEST-subscription','TEST-customer',$3,'incomplete',true)`, sub, f.member, revision)
	subscription := billing.Subscription{ID: "TEST-subscription", CustomerID: "TEST-customer", PriceID: "TEST-price", Status: "active"}
	provider.SetState(subscription, []billing.Invoice{{ID: "TEST-invoice", SubscriptionID: subscription.ID, CustomerID: subscription.CustomerID, Status: "paid", AmountMinor: 1000, Currency: "TWD", Period: entitlement.Period{Start: now.Add(-time.Hour), End: now.Add(24 * time.Hour)}}})
	service, err := billing.NewService(f.pool, provider, vault, f.services.HTTP.Members.Entitlements, billing.TestConfig())
	if err != nil {
		t.Fatal(err)
	}
	f.services.HTTP.Billing = service
	return f, service, provider
}

// ingestBillingEvent accepts a signed webhook as control does and returns the
// inbox row and the billing.inbox_received event queued with it.
func ingestBillingEvent(t *testing.T, f *memberPolicyFixture, service *billing.Service, provider *billing.FakeProvider, event billing.Event) (uuid.UUID, db.ClaimedEvent) {
	t.Helper()
	raw := budgetJSON(t, event)
	out, err := service.Ingest(t.Context(), raw, provider.Sign(raw))
	if err != nil {
		t.Fatal(err)
	}
	queued := loadLatestOutbox(t, t.Context(), f.pool, "billing.inbox_received")
	if queued.AggregateID != out.ID {
		t.Fatal("the latest billing.inbox_received is not this webhook's", queued.AggregateID, out.ID)
	}
	return out.ID, queued
}

// The gauges follow webhooks through the worker's billing job: an accepted
// webhook is pending until the job applies it, an event the job cannot apply
// is failed, and a claimed event is processing; the age is that of the oldest
// event in each status, from when it was received.
func TestBillingInbox_FollowsWebhooksThroughTheBillingJob(t *testing.T) {
	f, service, provider := billingInboxFixture(t)
	d, metrics, logs := backlogDispatcher(t, f.pool)
	apply := MemberJobs()["billing.inbox_received"]

	count, oldest := observeBillingInbox(t, d, metrics)
	wantBillingInbox(t, count, oldest, nil)

	paid, paidEvent := ingestBillingEvent(t, f, service, provider, billing.Event{ID: "TEST-paid", Type: "invoice.paid", SubscriptionID: "TEST-subscription"})
	count, oldest = observeBillingInbox(t, d, metrics)
	wantBillingInbox(t, count, oldest, map[string]inboxWant{"pending": {1, 0, 60}})
	backdateInboxEvent(t, f.pool, paid, 2*time.Hour)
	// The provider does not know this subscription, so applying it fails.
	unknown, unknownEvent := ingestBillingEvent(t, f, service, provider, billing.Event{ID: "TEST-unknown", Type: "customer.subscription.updated", SubscriptionID: "TEST-unknown-subscription"})
	count, oldest = observeBillingInbox(t, d, metrics)
	wantBillingInbox(t, count, oldest, map[string]inboxWant{"pending": {2, 7200, 7260}})

	if _, err := apply(WithMembers(t.Context(), f.services), paidEvent); err != nil {
		t.Fatal(err)
	}
	count, oldest = observeBillingInbox(t, d, metrics)
	wantBillingInbox(t, count, oldest, map[string]inboxWant{"pending": {1, 0, 60}})

	if _, err := apply(WithMembers(t.Context(), f.services), unknownEvent); err == nil {
		t.Fatal("an event for a subscription the provider does not know was applied")
	}
	count, oldest = observeBillingInbox(t, d, metrics)
	wantBillingInbox(t, count, oldest, map[string]inboxWant{"failed": {1, 0, 60}})
	backdateInboxEvent(t, f.pool, unknown, time.Hour)

	// A worker that claimed an event and has not finished holds it as
	// processing, with the claim's lease.
	claimed, _ := ingestBillingEvent(t, f, service, provider, billing.Event{ID: "TEST-claimed", Type: "invoice.paid", SubscriptionID: "TEST-subscription"})
	f.sql(`UPDATE inbox_events SET processing_status='processing',lease_token=$2,lease_until=clock_timestamp()+interval '1 minute' WHERE id=$1`, claimed, uuid.New())
	count, oldest = observeBillingInbox(t, d, metrics)
	wantBillingInbox(t, count, oldest, map[string]inboxWant{"failed": {1, 3600, 3660}, "processing": {1, 0, 60}})

	var stored int
	if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM inbox_events WHERE processing_status='succeeded'`).Scan(&stored); err != nil || stored != 1 {
		t.Fatal("applied events", stored, err)
	}
	if logs.Len() != 0 {
		t.Fatal("successful reads logged", logs.String())
	}
}

func TestBillingInbox_ReadFailureRemovesSeriesAndLogsOncePerStreak(t *testing.T) {
	f, service, provider := billingInboxFixture(t)
	d, metrics, logs := backlogDispatcher(t, f.pool)
	ingestBillingEvent(t, f, service, provider, billing.Event{ID: "TEST-pending", Type: "invoice.paid", SubscriptionID: "TEST-subscription"})
	count, oldest := observeBillingInbox(t, d, metrics)
	wantBillingInbox(t, count, oldest, map[string]inboxWant{"pending": {1, 0, 60}})

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	d.readBillingInbox(cancelled, cancelled)
	if count, _ := billingInboxSeries(t, metrics); count["pending"] != 1 || logs.Len() != 0 {
		t.Fatal("a cancelled read changed the gauges", count, logs.String())
	}

	expired, cancelExpired := context.WithTimeout(t.Context(), -time.Second)
	defer cancelExpired()
	for streak := 1; streak <= 2; streak++ {
		for range 2 {
			d.readBillingInbox(t.Context(), expired)
			if count, oldest := billingInboxSeries(t, metrics); len(count) != 0 || len(oldest) != 0 {
				t.Fatal("a failed read left series", count, oldest)
			}
		}
		if _, _, ok := backlogSeries(t, metrics); !ok || len(walSeries(t, metrics)) == 0 || len(purgeSeries(t, metrics)) == 0 {
			t.Fatal("a billing inbox read failure removed the backlog, WAL or purge series")
		}
		if count, _, _ := operationsSeries(t, metrics); len(count) != len(OperationAttentionStatuses) {
			t.Fatal("a billing inbox read failure removed the operations series", count)
		}
		if profiles, _ := dnsSeries(t, metrics); len(profiles) != len(DNSProfileStates) {
			t.Fatal("a billing inbox read failure removed the DNS profile series", profiles)
		}
		if count, _ := updateTargetSeries(t, metrics); len(count) != len(UpdateTargetStates) {
			t.Fatal("a billing inbox read failure removed the update target series", count)
		}
		if modes, _, ok := usageLedgerSeries(t, metrics); len(modes) != len(UsageLedgerModes) || !ok {
			t.Fatal("a billing inbox read failure removed the usage ledger series", modes)
		}
		if n := strings.Count(logs.String(), "BILLING_INBOX_READ_FAILED"); n != streak {
			t.Fatalf("streak %d logged %d failures: %s", streak, n, logs.String())
		}
		d.readBillingInbox(t.Context(), t.Context())
		if count, _ := billingInboxSeries(t, metrics); len(count) != len(BillingInboxStatuses) || count["pending"] != 1 {
			t.Fatal("not exported after recovery", count)
		}
		if n := strings.Count(logs.String(), "billing inbox read recovered"); n != streak {
			t.Fatalf("streak %d logged %d recoveries: %s", streak, n, logs.String())
		}
	}
	if strings.Contains(logs.String(), "deadline") {
		t.Fatal("the log carries the database error", logs.String())
	}
}
