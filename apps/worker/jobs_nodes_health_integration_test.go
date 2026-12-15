//go:build integration

package worker

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/api/presence"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// runNodeGauges runs the production schedule loop with both node gauges for
// one bounded cycle, as the built runner does.
func (f *d169Fixture) runNodeGauges(p *publishedExits, r *registeredNodes) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(f.t.Context(), 2*time.Second)
	defer cancel()
	if err := runNodeSchedule(ctx, f.r, p, r); err != nil {
		f.t.Fatal("schedule:", err)
	}
}

// fromNodeAPI builds the counts the gauges should show from the admin node
// detail of each node: registered nodes only, with the checks the detail
// shows.
func (f *d169Fixture) fromNodeAPI(nodes ...uuid.UUID) (status, health, checks map[string]float64) {
	f.t.Helper()
	status, health, checks = map[string]float64{}, map[string]float64{}, map[string]float64{}
	for _, id := range nodes {
		detail, _, err := f.r.Nodes.GetNode(f.t.Context(), id)
		if err != nil {
			f.t.Fatal(err)
		}
		if detail.LifecycleState != api.LifecycleStateRegistered {
			continue
		}
		status[string(detail.ControlStatus)+"/"+string(detail.SafetyStatus)]++
		health[string(detail.DataHealth)]++
		seen := map[string]bool{}
		for _, c := range detail.Checks {
			if key := string(c.Name) + "/" + string(c.Status); !seen[key] {
				seen[key] = true
				checks[key]++
			}
		}
	}
	return status, health, checks
}

// wantRegistered checks every series of the three gauges against the counts
// given, which list only the non-zero series.
func wantRegistered(t *testing.T, registry *prometheus.Registry, status, health, checks map[string]float64) {
	t.Helper()
	gotStatus, gotHealth, gotChecks := registeredNodeSeries(t, registry)
	for _, g := range []struct {
		name      string
		got, want map[string]float64
		series    int
	}{{"status", gotStatus, status, 12}, {"data health", gotHealth, health, 4}, {"checks", gotChecks, checks, 30}} {
		if len(g.got) != g.series {
			t.Fatalf("%s series = %d, want %d: %v", g.name, len(g.got), g.series, g.got)
		}
		for key := range g.want {
			if _, ok := g.got[key]; !ok {
				t.Errorf("%s has no series %s: %v", g.name, key, g.got)
			}
		}
		for key, value := range g.got {
			if value != g.want[key] {
				t.Errorf("%s %s = %v, want %v (all: %v)", g.name, key, value, g.want[key], g.got)
			}
		}
	}
}

// Every registered node is counted, published or not, under the statuses and
// checks the admin node detail shows for it; a node that has not registered,
// or was revoked, is not; and a node that stops reporting moves to offline
// while keeping its last checks.
func TestRegisteredNodes_RunnerCountsEveryRegisteredNodeAsTheNodeAPIShows(t *testing.T) {
	f := newD169(t)
	registry := prometheus.NewRegistry()
	p, err := newPublishedExits(registry, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := newRegisteredNodes(registry, nil)
	if err != nil {
		t.Fatal(err)
	}

	published := f.submit(f.report)
	f.publish(published.NodeId)
	// An unpublished node whose report fails one of its own checks and did
	// not run another.
	failing := f.enroll()
	failing.Checks = slices.Clone(failing.Checks)
	detail := "TEST ONLY storage check failed."
	failing.Checks = append(failing.Checks,
		api.NodeCheck{Name: api.NodeCheckNameStorage, Status: api.HealthCheckStatusFailed, ErrorCode: presence.NewNullableWithValue(api.ErrorCodeVALIDATIONFAILED), Detail: &detail},
		api.NodeCheck{Name: api.NodeCheckNameDnsPolicy, Status: api.HealthCheckStatusNotRun, ErrorCode: presence.NewNullNullable[api.ErrorCode]()})
	failing = f.submit(failing)
	revoked := f.submit(f.enroll())
	// TEST ONLY: revoke the node directly; revocation itself is tested in
	// the enrollment package.
	f.sql(`UPDATE nodes SET resource_version=resource_version+1,lifecycle_state='revoked' WHERE id=$1`, revoked.NodeId)
	// Enrolled and registered, but never reported.
	waiting := f.enroll()
	all := []uuid.UUID{published.NodeId, failing.NodeId, revoked.NodeId, waiting.NodeId}

	f.runNodeGauges(p, r)
	status, health, checks := f.fromNodeAPI(all...)
	wantRegistered(t, registry, status, health, checks)
	// The cross-check is not vacuous: the failed and not-run checks are
	// counted once, for the one node that reported them, and the revoked node
	// is in no series.
	_, _, got := registeredNodeSeries(t, registry)
	if got["storage/failed"] != 1 || got["dns_policy/not_run"] != 1 {
		t.Fatalf("the failing node's checks are not counted: %v", got)
	}
	var total float64
	for _, v := range status {
		total += v
	}
	if total != 3 {
		t.Fatalf("registered nodes = %v, want 3 of the 4 created, one revoked: %v", total, status)
	}
	if detail, _, err := f.r.Nodes.GetNode(t.Context(), revoked.NodeId); err != nil || detail.LifecycleState != api.LifecycleStateRevoked {
		t.Fatal("the revoked node", detail.LifecycleState, err)
	}
	// The published exit gauge still counts only the published exit.
	var exitsTotal float64
	for _, v := range publishedExitSeries(t, registry) {
		exitsTotal += v
	}
	if exitsTotal != 1 {
		t.Fatalf("published exits = %v, want 1", exitsTotal)
	}

	// Both reporting nodes stop reporting: they move to offline and keep the
	// checks of their last report.
	f.now = f.now.Add(181 * time.Second)
	f.sweep(f.dispatcher(f.jobs()))
	f.status(published.NodeId, api.ControlStatusOffline)
	f.status(failing.NodeId, api.ControlStatusOffline)
	r.refresh(t.Context(), f.r.Pool)
	status, health, checks = f.fromNodeAPI(all...)
	wantRegistered(t, registry, status, health, checks)
	if gotStatus, _, gotChecks := registeredNodeSeries(t, registry); gotStatus["online/"+f.safety(published.NodeId)] != 0 || gotChecks["storage/failed"] != 1 {
		t.Fatalf("after the nodes went offline: %v %v", gotStatus, gotChecks)
	}

	// A new report from the failing node without those two checks replaces
	// its checks.
	f.submit(f.withoutChecks(failing, api.NodeCheckNameStorage, api.NodeCheckNameDnsPolicy))
	r.refresh(t.Context(), f.r.Pool)
	status, health, checks = f.fromNodeAPI(all...)
	wantRegistered(t, registry, status, health, checks)
	if _, _, gotChecks := registeredNodeSeries(t, registry); gotChecks["storage/failed"] != 0 || gotChecks["dns_policy/not_run"] != 0 {
		t.Fatalf("a new report left the old checks counted: %v", gotChecks)
	}
}

// withoutChecks is the report without the named checks.
func (f *d169Fixture) withoutChecks(report api.ObservationReport, names ...api.NodeCheckName) api.ObservationReport {
	report.Checks = slices.DeleteFunc(slices.Clone(report.Checks), func(c api.NodeCheck) bool { return slices.Contains(names, c.Name) })
	return report
}

// A failed read removes every series of the three gauges and logs once per
// streak, and the next good read restores them.
func TestRegisteredNodes_ReadFailureRemovesSeries(t *testing.T) {
	f := newD169(t)
	registry := prometheus.NewRegistry()
	var logs bytes.Buffer
	r, err := newRegisteredNodes(registry, slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	node := f.submit(f.report)
	r.refresh(t.Context(), f.r.Pool)
	status, health, checks := f.fromNodeAPI(node.NodeId)
	wantRegistered(t, registry, status, health, checks)

	closed, err := pgxpool.New(t.Context(), f.r.Pool.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	for range 2 {
		r.refresh(t.Context(), closed)
	}
	if s, h, c := registeredNodeSeries(t, registry); len(s)+len(h)+len(c) != 0 {
		t.Fatalf("a failed read kept series: %v %v %v", s, h, c)
	}
	if n := strings.Count(logs.String(), "REGISTERED_NODES_READ_FAILED"); n != 1 {
		t.Fatalf("a failing streak logged %d warnings, want 1:\n%s", n, logs.String())
	}
	r.refresh(t.Context(), f.r.Pool)
	wantRegistered(t, registry, status, health, checks)
}
