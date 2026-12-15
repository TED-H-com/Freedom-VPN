//go:build integration

package worker

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/fleetupdate"
	"github.com/TED-H-com/Freedom-VPN/internal/releases"
	"github.com/TED-H-com/Freedom-VPN/internal/releases/releasetest"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/api/presence"
	"github.com/TED-H-com/Freedom-VPN/pkg/canonjson"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// updateTargetSeries returns the update target gauges by state.
func updateTargetSeries(t *testing.T, metrics *prometheus.Registry) (count, oldest map[string]float64) {
	t.Helper()
	return gaugeSeries(t, metrics, "fvpn_worker_update_targets", "state"),
		gaugeSeries(t, metrics, "fvpn_worker_update_targets_oldest_phase_seconds", "state")
}

func observeUpdateTargets(t *testing.T, d *Dispatcher, metrics *prometheus.Registry) (count, oldest map[string]float64) {
	t.Helper()
	d.backlogNext.Store(0)
	d.observeBacklog(t.Context())
	return updateTargetSeries(t, metrics)
}

// updLab is a fleet update service over two registered and supported
// releases: every node starts on old and the batches move nodes to new.
type updLab struct {
	t        *testing.T
	pool     *pgxpool.Pool
	fleet    *fleetupdate.Service
	old, new uuid.UUID
}

func newUpdLab(t *testing.T, pool *pgxpool.Pool) *updLab {
	t.Helper()
	f := releasetest.New(t)
	r := &releases.Service{Pool: pool, Validator: f.Validator}
	fleet, err := fleetupdate.New(pool, r, fleetupdate.Config{AuthorizationTTL: time.Hour, OnlineWindow: time.Minute, StuckWindow: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	l := &updLab{t: t, pool: pool, fleet: fleet, old: f.Manifest.ReleaseId}
	if _, err = r.Register(t.Context(), releasetest.Command(), f.Request(t, f.Manifest)); err != nil {
		t.Fatal(err)
	}
	f.Manifest.ReleaseId = uuid.Must(uuid.NewV7())
	f.Manifest.ProductVersion = "1.2.0-test"
	f.Manifest.Rollback.AllowedReleaseIds = []uuid.UUID{l.old}
	l.new = f.Manifest.ReleaseId
	if _, err = r.Register(t.Context(), releasetest.Command(), f.Request(t, f.Manifest)); err != nil {
		t.Fatal(err)
	}
	p := api.ReleaseSupportPayload{ApprovedReleaseIds: []uuid.UUID{l.old, l.new}, RevokedReleaseIds: []uuid.UUID{}}
	p.MinimumServingVersion.ServingReleaseIds = p.ApprovedReleaseIds
	if err = db.InTx(t.Context(), pool, db.TxOptions{}, func(tx pgx.Tx) error {
		return r.ApplySupportTx(t.Context(), tx, uuid.New(), p, "TEST ONLY policy")
	}); err != nil {
		t.Fatal(err)
	}
	return l
}

// node writes a node on the old release. A registered node has an
// incarnation and, when online, a fresh observation; an enrolling node has
// neither, so its batch target waits unbound.
func (l *updLab) node(lifecycle string, online bool) fleetupdate.Identity {
	l.t.Helper()
	ctx := l.t.Context()
	i := fleetupdate.Identity{NodeID: uuid.Must(uuid.NewV7())}
	if _, err := l.pool.Exec(ctx, `INSERT INTO nodes(id,lifecycle_state,current_release_id,last_good_release_id) VALUES($1,$2,$3,$3)`, i.NodeID, lifecycle, l.old); err != nil {
		l.t.Fatal(err)
	}
	if _, err := l.pool.Exec(ctx, `INSERT INTO exits(node_id,display_name,region,publication_intent) VALUES($1,'TEST ONLY node','test','disabled')`, i.NodeID); err != nil {
		l.t.Fatal(err)
	}
	if lifecycle == "enrolling" {
		return i
	}
	i.IncarnationID = uuid.Must(uuid.NewV7())
	var fp [32]byte
	_, _ = rand.Read(fp[:])
	if _, err := l.pool.Exec(ctx, `INSERT INTO node_incarnations(id,node_id,public_key_fingerprint,os,arch) VALUES($1,$2,$3,'ubuntu/24.04','amd64')`, i.IncarnationID, i.NodeID, fp[:]); err != nil {
		l.t.Fatal(err)
	}
	if _, err := l.pool.Exec(ctx, `UPDATE nodes SET resource_version=resource_version+1,current_incarnation_id=$2 WHERE id=$1`, i.NodeID, i.IncarnationID); err != nil {
		l.t.Fatal(err)
	}
	if online {
		if err := l.fleet.Observe(ctx, i, fleetupdate.Observation{Sequence: 1, CurrentReleaseID: &l.old, LastGoodReleaseID: &l.old, ObservedAt: time.Now().UTC()}); err != nil {
			l.t.Fatal(err)
		}
	}
	return i
}

// batch moves every node to the new release.
func (l *updLab) batch() uuid.UUID {
	l.t.Helper()
	var g string
	if err := l.pool.QueryRow(l.t.Context(), `SELECT generation::text FROM fleet_config`).Scan(&g); err != nil {
		l.t.Fatal(err)
	}
	generation, err := decstr.Parse(g)
	if err != nil {
		l.t.Fatal(err)
	}
	b, err := l.fleet.CreateBatch(l.t.Context(), releasetest.Command(), api.UpdateBatchCreateRequest{ExpectedGeneration: generation, ReleaseId: l.new, Reason: "TEST ONLY update", Scope: "all_nodes", SetFleetDefault: true})
	if err != nil {
		l.t.Fatal(err)
	}
	return b.BatchId
}

func (l *updLab) intent(i fleetupdate.Identity) *fleetupdate.Work {
	l.t.Helper()
	w, err := l.fleet.NodeUpdateIntent(l.t.Context(), i)
	if err != nil || w == nil {
		l.t.Fatal("intent", w, err)
	}
	return w
}

// report submits the node's result for its issued job in the given state.
func (l *updLab) report(i fleetupdate.Identity, w *fleetupdate.Work, state string) {
	l.t.Helper()
	now := time.Now().UTC()
	in := w.Intent
	r := api.UpdateResult{ResultId: uuid.Must(uuid.NewV7()), NodeId: in.NodeId, IncarnationId: in.IncarnationId, BootId: uuid.New(), BatchId: in.BatchId, TargetId: in.TargetId, JobId: in.JobId, Attempt: in.Attempt, Generation: in.Generation, State: api.UpdateResultState(state), RequestedReleaseId: in.ReleaseId, CurrentReleaseId: presence.NewNullableWithValue(in.ReleaseId), ManifestSha256: in.ManifestSha256, PublicationIntent: in.PublicationIntent, StartedAt: now, StateSchemaVersion: 1,
		Health:            presence.NewNullableWithValue(api.UpdateHealth{Processes: "passed", IdentityAndState: "passed", InternetOnly: "passed", DnsPolicy: "passed", TunnelProbe: "passed"}),
		UsageCheckpoint:   presence.NewNullableWithValue(api.UpdateUsageCheckpoint{LastDurableEventSeq: 10, CentralAckedThrough: 9, ClosedMeterEpochId: presence.NewNullNullable[uuid.UUID](), NewMeterEpochId: presence.NewNullNullable[uuid.UUID]()}),
		ErrorCode:         presence.NewNullNullable[api.ErrorCode](),
		FinishedAt:        presence.NewNullNullable[time.Time](),
		PreviousReleaseId: presence.NewNullNullable[uuid.UUID](),
		RecoveryRequired:  presence.NewRequired(false),
		Stage:             presence.NewNullNullable[api.UpdateStage]()}
	switch state {
	case "succeeded":
		r.FinishedAt.Set(now)
	case "failed":
		r.FinishedAt.Set(now)
		r.CurrentReleaseId.Set(l.old)
		r.ErrorCode.Set(api.ErrorCode("DOWNLOAD_TIMEOUT"))
	}
	raw, err := json.Marshal(r)
	if err != nil {
		l.t.Fatal(err)
	}
	if r.PayloadHash, err = canonjson.HashHex(raw, "payload_hash"); err != nil {
		l.t.Fatal(err)
	}
	if raw, err = json.Marshal(r); err != nil {
		l.t.Fatal(err)
	}
	if _, err = l.fleet.SubmitResult(l.t.Context(), i, raw); err != nil {
		l.t.Fatal(state, err)
	}
}

// setPhaseSince moves the start of a job's current phase back by ago.
func (l *updLab) setPhaseSince(job uuid.UUID, ago time.Duration) {
	l.t.Helper()
	if _, err := l.pool.Exec(l.t.Context(), `UPDATE update_jobs SET phase_since=clock_timestamp()-$2::bigint*interval '1 millisecond' WHERE id=$1`, job, ago.Milliseconds()); err != nil {
		l.t.Fatal(err)
	}
}

// fromBatchAPI counts the targets of the given batches the way the gauge
// does, from what GetBatch reports: only batches that are waiting or running,
// never a cancelled target, needs_attention whenever GetBatch marks the
// target, otherwise by its state.
func (l *updLab) fromBatchAPI(batches ...uuid.UUID) map[string]float64 {
	l.t.Helper()
	out := map[string]float64{}
	for _, state := range UpdateTargetStates {
		out[state] = 0
	}
	for _, id := range batches {
		b, err := l.fleet.GetBatch(l.t.Context(), id, "", 100)
		if err != nil {
			l.t.Fatal(err)
		}
		if b.State != "waiting" && b.State != "running" {
			continue
		}
		for _, target := range b.Targets {
			state := string(target.State)
			switch {
			case strings.HasPrefix(state, "cancelled"):
			case target.NeedsAttention:
				out["needs_attention"]++
			case state == "waiting_online":
				out["waiting_online"]++
			case state == "queued" || state == "downloading" || state == "verifying" || state == "applying" || state == "checking":
				out["in_progress"]++
			}
		}
	}
	return out
}

// The gauge counts the active targets of a batch still in progress by what
// each needs, in agreement with what the batch API reports for every target:
// a failed target and one the watchdog finds stuck applying need attention, a
// node that is offline or not yet enrolled waits online, a queued or
// downloading target is in progress, and a succeeded target or one whose node
// is revoked is not counted, even one the watchdog marked before the node was
// revoked. The oldest phase age follows the target that
// entered its current phase earliest.
func TestUpdateTargets_CountsAgreeWithTheBatchAPI(t *testing.T) {
	pool := dbtest.New(t)
	d, metrics, logs := backlogDispatcher(t, pool)
	count, oldest := observeUpdateTargets(t, d, metrics)
	for _, state := range UpdateTargetStates {
		if v, ok := count[state]; !ok || v != 0 || oldest[state] != 0 {
			t.Fatal("an empty state reads 0", state, count, oldest)
		}
	}
	if len(count) != len(UpdateTargetStates) || len(oldest) != len(UpdateTargetStates) {
		t.Fatal("before any batch", count, oldest)
	}

	l := newUpdLab(t, pool)
	failed := l.node("registered", true)
	stuck := l.node("registered", true)
	downloading := l.node("registered", true)
	queued := l.node("registered", true)
	succeeded := l.node("registered", true)
	revoked := l.node("registered", true)
	stuckRevoked := l.node("registered", true)
	offline := l.node("registered", false)
	l.node("enrolling", false)
	batch := l.batch()

	l.report(failed, l.intent(failed), "failed")
	stuckWork := l.intent(stuck)
	l.report(stuck, stuckWork, "applying")
	l.setPhaseSince(stuckWork.Intent.JobId, 2*time.Minute)
	downloadingWork := l.intent(downloading)
	l.report(downloading, downloadingWork, "downloading")
	l.intent(queued)
	l.report(succeeded, l.intent(succeeded), "succeeded")
	l.intent(revoked)
	stuckRevokedWork := l.intent(stuckRevoked)
	l.report(stuckRevoked, stuckRevokedWork, "applying")
	l.setPhaseSince(stuckRevokedWork.Intent.JobId, 2*time.Minute)
	if err := l.fleet.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, i := range []fleetupdate.Identity{revoked, stuckRevoked} {
		if _, err := pool.Exec(t.Context(), `UPDATE nodes SET resource_version=resource_version+1,lifecycle_state='revoked' WHERE id=$1`, i.NodeID); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.fleet.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	var marked bool
	if err := pool.QueryRow(t.Context(), `SELECT needs_attention FROM update_jobs WHERE id=$1`, stuckRevokedWork.Intent.JobId).Scan(&marked); err != nil || !marked {
		t.Fatal("the revoked node's job keeps the watchdog's mark", marked, err)
	}

	want := map[string]float64{"needs_attention": 2, "waiting_online": 2, "in_progress": 2}
	if api := l.fromBatchAPI(batch); !maps.Equal(api, want) {
		t.Fatalf("the batch API reports %v, the scenario expects %v", api, want)
	}
	count, oldest = observeUpdateTargets(t, d, metrics)
	if !maps.Equal(count, want) {
		t.Fatalf("the gauge reads %v, the batch API reports %v", count, want)
	}
	if oldest["needs_attention"] < 120 || oldest["needs_attention"] > 180 {
		t.Fatal("the stuck target's phase age", oldest)
	}

	// The oldest age follows whichever target entered its phase earliest,
	// and the offline node's job waits from its own phase start.
	l.setPhaseSince(downloadingWork.Intent.JobId, time.Hour)
	var offlineJob uuid.UUID
	if err := pool.QueryRow(t.Context(), `SELECT j.id FROM update_jobs j JOIN update_targets t ON t.id=j.target_id WHERE t.batch_id=$1 AND t.node_id=$2`, batch, offline.NodeID).Scan(&offlineJob); err != nil {
		t.Fatal(err)
	}
	l.setPhaseSince(offlineJob, 3*time.Hour)
	count, oldest = observeUpdateTargets(t, d, metrics)
	if !maps.Equal(count, want) {
		t.Fatal("moving phase starts changed the counts", count)
	}
	for state, at := range map[string]float64{"in_progress": 3600, "waiting_online": 3 * 3600} {
		if oldest[state] < at || oldest[state] > at+60 {
			t.Fatal("oldest phase age", state, oldest)
		}
	}
	if logs.Len() != 0 {
		t.Fatal("a successful read logged", logs.String())
	}
}

// A batch that finished is not counted even when GetBatch still marks a
// failed target: its operation reports the failure. A retry puts the batch
// back in progress, and the retried target is in progress again, not in need
// of attention.
func TestUpdateTargets_FinishedBatchesAreNotCountedUntilRetried(t *testing.T) {
	pool := dbtest.New(t)
	d, metrics, _ := backlogDispatcher(t, pool)
	l := newUpdLab(t, pool)
	failed := l.node("registered", true)
	succeeded := l.node("registered", true)
	batch := l.batch()
	l.report(failed, l.intent(failed), "failed")
	l.report(succeeded, l.intent(succeeded), "succeeded")

	b, err := l.fleet.GetBatch(t.Context(), batch, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	marked := 0
	for _, target := range b.Targets {
		if target.NeedsAttention {
			marked++
		}
	}
	if b.State != "completed_with_exceptions" || marked != 1 {
		t.Fatal("the batch should finish with the failed target marked", b.State, marked)
	}
	zero := map[string]float64{"needs_attention": 0, "waiting_online": 0, "in_progress": 0}
	if count, _ := observeUpdateTargets(t, d, metrics); !maps.Equal(count, zero) {
		t.Fatal("a finished batch is counted", count)
	}

	if _, err = l.fleet.Retry(t.Context(), releasetest.Command(), batch, api.UpdateBatchRetryRequest{Reason: "TEST ONLY retry"}); err != nil {
		t.Fatal(err)
	}
	if w := l.intent(failed); w.Intent.Attempt != 2 {
		t.Fatal("retry attempt", w.Intent.Attempt)
	}
	want := map[string]float64{"needs_attention": 0, "waiting_online": 0, "in_progress": 1}
	if api := l.fromBatchAPI(batch); !maps.Equal(api, want) {
		t.Fatal("the batch API after the retry", api)
	}
	if count, _ := observeUpdateTargets(t, d, metrics); !maps.Equal(count, want) {
		t.Fatal("the gauge after the retry", count)
	}
}

// A failed update target read removes only the update target series, keeps
// the other read-with-the-backlog series, and logs once for each streak of
// failures; a cancelled read changes nothing.
func TestUpdateTargets_ReadFailureRemovesSeriesAndLogsOncePerStreak(t *testing.T) {
	pool := dbtest.New(t)
	d, metrics, logs := backlogDispatcher(t, pool)
	if count, _ := observeUpdateTargets(t, d, metrics); len(count) != len(UpdateTargetStates) {
		t.Fatal("first read not exported", count)
	}

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	d.readUpdateTargets(cancelled, cancelled)
	if count, _ := updateTargetSeries(t, metrics); len(count) == 0 || logs.Len() != 0 {
		t.Fatal("a cancelled read changed the gauges", logs.String())
	}

	expired, cancelExpired := context.WithTimeout(t.Context(), -time.Second)
	defer cancelExpired()
	for streak := 1; streak <= 2; streak++ {
		for range 2 {
			d.readUpdateTargets(t.Context(), expired)
			if count, oldest := updateTargetSeries(t, metrics); len(count)+len(oldest) != 0 {
				t.Fatal("a failed read left series", count, oldest)
			}
		}
		if _, _, ok := backlogSeries(t, metrics); !ok || len(walSeries(t, metrics)) == 0 || len(purgeSeries(t, metrics)) == 0 {
			t.Fatal("an update target read failure removed the backlog, WAL or purge series")
		}
		if count, _, _ := operationsSeries(t, metrics); len(count) != len(OperationAttentionStatuses) {
			t.Fatal("an update target read failure removed the operations series", count)
		}
		if profiles, _ := dnsSeries(t, metrics); len(profiles) != len(DNSProfileStates) {
			t.Fatal("an update target read failure removed the DNS profile series", profiles)
		}
		if n := strings.Count(logs.String(), "UPDATE_TARGETS_READ_FAILED"); n != streak {
			t.Fatalf("streak %d logged %d failures: %s", streak, n, logs.String())
		}
		d.readUpdateTargets(t.Context(), t.Context())
		if count, _ := updateTargetSeries(t, metrics); len(count) != len(UpdateTargetStates) {
			t.Fatal("not exported after recovery", count)
		}
		if n := strings.Count(logs.String(), "update targets read recovered"); n != streak {
			t.Fatalf("streak %d logged %d recoveries: %s", streak, n, logs.String())
		}
	}
	if strings.Contains(logs.String(), `"error"`) {
		t.Fatal("failure log carries the error text", logs.String())
	}
}
