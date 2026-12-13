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

// runPublishedExits runs the production schedule loop with the gauge for one
// bounded cycle, as the nodes.schedule runner does after Build.
func (f *d169Fixture) runPublishedExits(p *publishedExits) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(f.t.Context(), 250*time.Millisecond)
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
	f.runPublishedExits(p)
	wantPublished(t, registry, map[string]float64{"offline/" + f.safety(published.NodeId): 1}, f.observed(published.NodeId))

	// A fresh report brings it back online.
	f.submit(published)
	f.runPublishedExits(p)
	wantPublished(t, registry, map[string]float64{"online/" + f.safety(published.NodeId): 1}, f.observed(published.NodeId))

	// The observed publication state is counted as stored: a failed
	// publication reads as error. TEST ONLY write of the observed column.
	f.sql(`UPDATE exits SET publication_observed='error',resource_version=resource_version+1 WHERE node_id=$1`, published.NodeId)
	f.runPublishedExits(p)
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
