//go:build integration

package worker

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/exits"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// runPublishedExits runs the production schedule loop with the gauges for
// one bounded cycle. The deadline leaves a slow host time for the cycle and
// the read; a read the deadline cancels would leave the gauges unset, which
// the caller's checks report.
func (f *d169Fixture) runPublishedExits(p *publishedExits) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(f.t.Context(), 2*time.Second)
	defer cancel()
	if err := runNodeSchedule(ctx, f.r, p); err != nil {
		f.t.Fatal("schedule:", err)
	}
}

func (f *d169Fixture) safety(node uuid.UUID) string {
	f.t.Helper()
	var s string
	if err := f.r.Pool.QueryRow(f.t.Context(), `SELECT safety_status FROM nodes WHERE id=$1`, node).Scan(&s); err != nil {
		f.t.Fatal(err)
	}
	return s
}

func (f *d169Fixture) observed(node uuid.UUID) string {
	f.t.Helper()
	var s string
	if err := f.r.Pool.QueryRow(f.t.Context(), `SELECT publication_observed FROM exits WHERE node_id=$1`, node).Scan(&s); err != nil {
		f.t.Fatal(err)
	}
	return s
}

func (f *d169Fixture) publish(node uuid.UUID) {
	f.t.Helper()
	_, etag, err := f.r.Nodes.GetNode(f.t.Context(), node)
	if err != nil {
		f.t.Fatal(err)
	}
	publication := exits.NewService(f.r.Pool, f.r.DesiredStateCompiler(), nil)
	if _, _, err := publication.SetPublication(f.t.Context(), exits.SetPublicationParams{NodeID: node, Principal: "admin:" + uuid.NewString(), IdempotencyKey: uuid.New(), IfMatch: etag, Request: api.PublicationRequest{PublicationIntent: api.PublicationIntentPublished, Reason: "TEST ONLY published exit gauge"}}); err != nil {
		f.t.Fatal(err)
	}
}

// wantPublished checks every series of both gauges: status lists the
// non-zero control/safety pairs and observed the non-zero publication state.
func wantPublished(t *testing.T, registry *prometheus.Registry, status map[string]float64, observed string) {
	t.Helper()
	got := publishedExitSeries(t, registry)
	if len(got) != 12 {
		t.Fatalf("series = %d, want 12: %v", len(got), got)
	}
	for key, value := range got {
		if value != status[key] {
			t.Errorf("%s = %v, want %v (all: %v)", key, value, status[key], got)
		}
	}
	states := publishedExitObserved(t, registry)
	if len(states) != 5 {
		t.Fatalf("observed series = %d, want 5: %v", len(states), states)
	}
	for key, value := range states {
		if want := map[string]float64{observed: 1}[key]; value != want {
			t.Errorf("observed %s = %v, want %v (all: %v)", key, value, want, states)
		}
	}
}

// A published exit is counted under its node's statuses, follows the node to
// offline when it stops reporting, and an unpublished exit is never counted.
func TestPublishedExits_RunnerExportsNodeStatuses(t *testing.T) {
	f := newD169(t)
	registry := prometheus.NewRegistry()
	p, err := newPublishedExits(registry, nil)
	if err != nil {
		t.Fatal(err)
	}
	published := f.submit(f.report)
	f.publish(published.NodeId)
	unpublished := f.submit(f.enroll())
	safety := f.safety(published.NodeId)

	observed := f.observed(published.NodeId)

	f.runPublishedExits(p)
	wantPublished(t, registry, map[string]float64{"online/" + safety: 1}, observed)

	// The unpublished node goes offline too; only the published one counts.
	f.now = f.now.Add(181 * time.Second)
	f.sweep(f.dispatcher(f.jobs()))
	f.status(published.NodeId, api.ControlStatusOffline)
	f.status(unpublished.NodeId, api.ControlStatusOffline)
	p.refresh(t.Context(), f.r.Pool)
	wantPublished(t, registry, map[string]float64{"offline/" + f.safety(published.NodeId): 1}, f.observed(published.NodeId))

	// A fresh report brings it back online.
	f.submit(published)
	p.refresh(t.Context(), f.r.Pool)
	wantPublished(t, registry, map[string]float64{"online/" + f.safety(published.NodeId): 1}, f.observed(published.NodeId))

	// The observed publication state is counted as stored: a failed
	// publication reads as error. TEST ONLY write of the observed column.
	f.sql(`UPDATE exits SET publication_observed='error',resource_version=resource_version+1 WHERE node_id=$1`, published.NodeId)
	p.refresh(t.Context(), f.r.Pool)
	wantPublished(t, registry, map[string]float64{"online/" + f.safety(published.NodeId): 1}, "error")
}

// The real read path: a failed query removes the series and logs once; a read
// that shutdown cancelled leaves the gauge as it was.
func TestPublishedExits_ReadFailureAndShutdown(t *testing.T) {
	f := newD169(t)
	report := f.submit(f.report)
	f.publish(report.NodeId)
	registry := prometheus.NewRegistry()
	var logs bytes.Buffer
	p, err := newPublishedExits(registry, slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	p.refresh(t.Context(), f.r.Pool)
	want, observed := map[string]float64{"online/" + f.safety(report.NodeId): 1}, f.observed(report.NodeId)
	wantPublished(t, registry, want, observed)

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	p.refresh(cancelled, f.r.Pool)
	wantPublished(t, registry, want, observed)
	if logs.Len() != 0 {
		t.Fatalf("a cancelled read logged:\n%s", logs.String())
	}

	closed, err := pgxpool.New(t.Context(), f.r.Pool.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	p.refresh(t.Context(), closed)
	p.refresh(t.Context(), closed)
	if got, states := publishedExitSeries(t, registry), publishedExitObserved(t, registry); len(got) != 0 || len(states) != 0 {
		t.Fatalf("a failed read kept series: %v %v", got, states)
	}
	if n := strings.Count(logs.String(), "PUBLISHED_EXITS_READ_FAILED"); n != 1 {
		t.Fatalf("failed reads logged %d warnings, want 1:\n%s", n, logs.String())
	}
	p.refresh(t.Context(), f.r.Pool)
	wantPublished(t, registry, want, observed)
}

// The nodes domain built by Open registers both gauges on the worker's
// registry and its runner refreshes them.
func TestPublishedExits_NodesDomainWiresTheGauges(t *testing.T) {
	f := newMemberPolicyFixture(t, true)
	registry := prometheus.NewRegistry()
	app, err := Open(t.Context(), Dependencies{Config: f.config, Pool: f.pool, Metrics: registry}, nodes())
	if err != nil {
		t.Fatal(err)
	}
	if len(app.runners) != 1 {
		t.Fatalf("nodes domain runners = %d, want 1", len(app.runners))
	}
	if got := publishedExitSeries(t, registry); len(got) != 0 {
		t.Fatalf("series before the runner ran: %v", got)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := app.runners[0](ctx); err != nil {
		t.Fatal("nodes.schedule:", err)
	}
	var published int
	if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM exits WHERE publication_intent='published'`).Scan(&published); err != nil {
		t.Fatal(err)
	}
	status, observed := publishedExitSeries(t, registry), publishedExitObserved(t, registry)
	if len(status) != 12 || len(observed) != 5 {
		t.Fatalf("series after the runner: %d status, %d observed; want 12 and 5", len(status), len(observed))
	}
	var sum, sumObserved float64
	for _, v := range status {
		sum += v
	}
	for _, v := range observed {
		sumObserved += v
	}
	if sum != float64(published) || sumObserved != float64(published) {
		t.Fatalf("gauges count %v and %v published exits, the database has %d", sum, sumObserved, published)
	}
}
