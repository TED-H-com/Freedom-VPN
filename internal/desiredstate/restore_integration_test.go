//go:build integration

package desiredstate

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/nodes"
	"github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/TED-H-com/Freedom-VPN/internal/usage/usagetest"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type restoreFixture struct {
	t           *testing.T
	pool        *pgxpool.Pool
	compiler    *Compiler
	usage       *usage.Service
	nodes       *nodes.Service
	node, inc   uuid.UUID
	now         time.Time
	oldReport   api.ObservationReport
	oldEnvelope []byte
}

func newRestoreFixture(t *testing.T) *restoreFixture {
	t.Helper()
	f := &restoreFixture{t: t, pool: dbtest.New(t), now: time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)}
	f.node, f.inc, _, _ = seedCompilerTestNode(t, t.Context(), f.pool, uuid.Nil, api.PublicationIntentUnpublished, nil)
	signer, _ := testDesiredStateSignerAndTrustStore(t, f.now)
	f.compiler = NewCompiler(f.pool, signer, WithClock(func() time.Time { return f.now }),
		WithEntitlementReader(NewFakeEntitlementReader()), WithPolicyReader(NewFakePolicyReader(PolicySnapshot{})))
	setNodeGenerationHistory(t, t.Context(), f.pool, f.node, f.inc, 10, 10)
	if _, err := f.compiler.Compile(t.Context(), f.node); err != nil {
		t.Fatal(err)
	}
	setNodeGenerationHistory(t, t.Context(), f.pool, f.node, f.inc, 11, 11, 12, 13)
	if err := f.pool.QueryRow(t.Context(), `SELECT envelope FROM desired_state_envelopes WHERE node_id=$1`, f.node).Scan(&f.oldEnvelope); err != nil {
		t.Fatal(err)
	}
	f.nodes = nodes.NewService(f.pool, nodes.WithClock(func() time.Time { return f.now }))
	f.oldReport = f.report(11)
	f.submit(f.oldReport)
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	f.usage, err = usage.NewService(usage.Config{Pool: f.pool,
		LedgerEpochSigner: usage.NewLedgerEpochSigner("test-restore-epoch", key), Clock: func() time.Time { return f.now }})
	if err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(time.Minute)
	return f
}

func (f *restoreFixture) report(generation uint64) api.ObservationReport {
	f.t.Helper()
	raw, err := os.ReadFile("../../contracts/examples/valid/ObservationReport.json")
	if err != nil {
		f.t.Fatal(err)
	}
	var r api.ObservationReport
	if err := json.Unmarshal(raw, &r); err != nil {
		f.t.Fatal(err)
	}
	r.ReportId, r.NodeId, r.NodeIncarnationId = uuid.New(), f.node, f.inc
	r.ObservedAt = f.now
	r.CurrentReleaseId.SetNull()
	r.LastGoodReleaseId.SetNull()
	r.ProvisioningState = api.ProvisioningStateApplying
	r.SafetyStatus, r.DataHealth = api.SafetyStatusUnknown, api.DataHealthUnknown
	r.Checks, r.Errors, r.ForwardingBlockReasons = []api.NodeCheck{}, []api.NodeError{}, []api.ForwardingBlockReason{}
	r.Netbird.PeerId.SetNull()
	r.Netbird.Backend = api.ObservationReportNetbirdBackendKernel
	r.AppliedConfigGeneration.Set(decstr.U64(generation))
	return r
}

func (f *restoreFixture) submit(r api.ObservationReport) {
	f.t.Helper()
	if _, err := f.nodes.SubmitObservation(f.t.Context(), f.node, f.inc, r); err != nil {
		f.t.Fatal(err)
	}
}

func (f *restoreFixture) freeze() {
	f.t.Helper()
	if err := f.usage.FreezeIngest(f.t.Context(), nodes.SystemActorUUID.String(), "TEST ONLY restore"); err != nil {
		f.t.Fatal(err)
	}
}

func (f *restoreFixture) begin() {
	f.t.Helper()
	f.now = f.now.Add(time.Minute)
	if _, err := f.usage.BeginRecovery(f.t.Context(), usage.RecoveryRequest{
		Actor: nodes.SystemActorUUID.String(), Reason: "TEST ONLY restore", RestoredTo: f.now.Add(-time.Hour),
	}); err != nil {
		f.t.Fatal(err)
	}
}

// complete runs complete-recovery, accepting the fixture's node while it still
// waits, as an operator completing without a node's report would.
func (f *restoreFixture) complete() usage.RecoveryCompletion {
	f.t.Helper()
	f.now = f.now.Add(time.Minute)
	usagetest.CompleteRecoveryCatchUp(f.t, f.pool)
	done, err := usagetest.CompleteRecoveryAcceptingNodes(f.t, f.usage, nodes.SystemActorUUID.String())
	if err != nil {
		f.t.Fatal(err)
	}
	return done
}

func (f *restoreFixture) assertHeld() {
	f.t.Helper()
	for range 2 {
		out, err := f.compiler.Compile(f.t.Context(), f.node)
		var hold *apierr.Error
		if !errors.As(err, &hold) || hold.Code != apierr.DependencyUnavailable || !hold.IsRetryable() || hold.Message != usage.RestoreObservationStatus || out.Generation != 0 {
			f.t.Fatalf("compile hold = (%+v, %v)", out, err)
		}
	}
	var desired string
	var count int
	var raw []byte
	if err := f.pool.QueryRow(f.t.Context(), `SELECT n.desired_config_generation::text,
		(SELECT count(*) FROM desired_states WHERE node_id=n.id), e.envelope
		FROM nodes n JOIN desired_state_envelopes e ON e.node_id=n.id WHERE n.id=$1`, f.node).Scan(&desired, &count, &raw); err != nil {
		f.t.Fatal(err)
	}
	if desired != "11" || count != 3 || !bytes.Equal(raw, f.oldEnvelope) {
		f.t.Fatalf("hold changed desired state: desired=%s rows=%d envelope unchanged=%v", desired, count, bytes.Equal(raw, f.oldEnvelope))
	}
	detail, _, err := f.nodes.GetNode(f.t.Context(), f.node)
	if err != nil || len(detail.Drift) != 1 {
		f.t.Fatalf("node hold view: %+v, %v", detail.Drift, err)
	}
	if message, err := detail.Drift[0].Observed.Get(); err != nil || message != usage.RestoreObservationStatus {
		f.t.Fatalf("node hold status = %q, %v", message, err)
	}
	var id uuid.UUID
	if err := f.pool.QueryRow(f.t.Context(), `SELECT id FROM operations WHERE resource_id=$1 AND principal=$2 ORDER BY created_at DESC LIMIT 1`,
		f.node, usage.RestoreObservationPrincipal).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	op, err := nodes.GetOperation(f.t.Context(), f.pool, id)
	if err != nil || op.Status != api.OperationStatusPending || len(op.Steps) != 1 {
		f.t.Fatalf("hold operation = %+v, %v", op, err)
	}
	if message, err := op.Steps[0].Message.Get(); err != nil || message != usage.RestoreObservationStatus {
		f.t.Fatalf("operation hold status = %q, %v", message, err)
	}
}

func (f *restoreFixture) assertFirstOffer() {
	f.t.Helper()
	out, err := f.compiler.Compile(f.t.Context(), f.node)
	if err != nil || out.Generation != 15 || uint64(out.Envelope.Signed.ConfigGeneration) != 15 {
		f.t.Fatalf("first post-restore offer = %d, %v; want 15", out.Generation, err)
	}
	// node/internal/agentstore/state.go: ErrStaleGeneration rejects an offer
	// older than the retained generation. SECOPS-21 requires the FIRST offer
	// after restore to satisfy that contract, without a rejected 12/13/14 first.
	if !agentAcceptsDesired(14, true, out.Generation) {
		f.t.Fatal("first offer would hit ErrStaleGeneration")
	}
	var offers int
	if err := f.pool.QueryRow(f.t.Context(), `SELECT count(*) FROM desired_states WHERE node_id=$1 AND generation>13`, f.node).Scan(&offers); err != nil || offers != 1 {
		f.t.Fatalf("post-restore offers = %d, %v; want exactly one", offers, err)
	}
	detail, _, err := f.nodes.GetNode(f.t.Context(), f.node)
	if err != nil || len(detail.Drift) != 0 {
		f.t.Fatalf("hold did not clear: %+v, %v", detail.Drift, err)
	}
	var pending int
	if err := f.pool.QueryRow(f.t.Context(), `SELECT count(*) FROM operations WHERE resource_id=$1 AND principal=$2 AND status<>'succeeded'`, f.node, usage.RestoreObservationPrincipal).Scan(&pending); err != nil || pending != 0 {
		f.t.Fatalf("pending hold operations = %d, %v", pending, err)
	}
}

func TestAT30_D095_FirstOfferWaitsForFreshCurrentIncarnation(t *testing.T) {
	f := newRestoreFixture(t)
	f.freeze()
	f.assertHeld() // frozen, not only reconciling
	f.begin()
	f.assertHeld()
	// A duplicate received after freeze keeps its original receipt timestamp.
	f.submit(f.oldReport)
	f.assertHeld()
	// A different incarnation's post-freeze observation cannot release this node.
	other := uuid.New()
	if _, err := f.pool.Exec(t.Context(), `INSERT INTO node_incarnations
		(id,node_id,public_key_fingerprint,os,arch,revoked_at)
		VALUES($1,$2,decode(repeat('ab',32),'hex'),'ubuntu','amd64',now())`, other, f.node); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(t.Context(), `INSERT INTO node_observations
		(node_id,incarnation_id,report_id,payload_hash,observed_at,received_at,applied_generation,
		schema_version,checks,control_status,data_health,safety_status)
		VALUES($1,$2,$3,decode(repeat('cd',32),'hex'),$4,$4,99,1,'{}','online','unknown','unknown')`,
		f.node, other, uuid.New(), f.now); err != nil {
		t.Fatal(err)
	}
	f.assertHeld()
	// An outbox retry must expose the hold, not count it as a compiled node.
	batch, err := f.compiler.RecompileBatch(t.Context(), []db.ClaimedEvent{{EventType: EventNodeUpdated, AggregateID: f.node, Payload: []byte(`{"node_id":"` + f.node.String() + `"}`)}})
	if len(batch) != 0 || err == nil {
		t.Fatalf("held batch = %d, %v", len(batch), err)
	}
	f.now = f.now.Add(time.Second)
	f.submit(f.report(14))
	f.assertFirstOffer()
}

func TestAT30_D095_CompleteRecoveryDoesNotReleaseUnreportedNode(t *testing.T) {
	for _, visited := range []bool{false, true} {
		t.Run(map[bool]string{false: "never compiled during recovery", true: "already held"}[visited], func(t *testing.T) {
			f := newRestoreFixture(t)
			f.freeze()
			f.begin()
			if visited {
				f.assertHeld()
			}
			done := f.complete()
			if ids := usagetest.AcceptedNodeIDs(done); len(ids) != 1 || ids[0] != f.node ||
				done.AcceptedWaitingNodes[0].WaitingFor[0] != usage.ReadinessObservation {
				t.Fatalf("complete-recovery accepted %+v, want the unreported node waiting for its observation", done.AcceptedWaitingNodes)
			}
			f.assertHeld()
			f.now = f.now.Add(time.Second)
			f.submit(f.report(14))
			f.assertFirstOffer()
		})
	}
}

func TestAT30_D095_FreezeBoundarySurvivesBeginAndComplete(t *testing.T) {
	f := newRestoreFixture(t)
	f.freeze()
	// Equal central receipt time is not after freeze, regardless of node time.
	r := f.report(11)
	r.ObservedAt = f.now.Add(time.Hour)
	f.submit(r)
	f.assertHeld()
	f.now = f.now.Add(time.Second)
	fresh := f.report(14)
	fresh.ObservedAt = r.ObservedAt.Add(time.Second)
	f.submit(fresh)
	// Repeating freeze must not move the cutoff past an already-fresh report.
	f.now = f.now.Add(time.Second)
	f.freeze()
	f.begin()
	f.complete()
	f.assertFirstOffer()
}

func TestAT30_D095_NormalWithoutRestoreUnchanged(t *testing.T) {
	f := newRestoreFixture(t)
	out, err := f.compiler.Compile(t.Context(), f.node)
	if err != nil || out.Generation != 14 {
		t.Fatalf("normal compile = %d, %v; want existing max+1 behavior", out.Generation, err)
	}
}

func TestAT30_D095_DirectBeginRecoveryAlsoHolds(t *testing.T) {
	f := newRestoreFixture(t)
	f.begin()
	f.assertHeld()
	f.now = f.now.Add(time.Second)
	f.submit(f.report(14))
	f.assertFirstOffer()
}

func TestAT30_D095_FreshReceiptWithOlderNodeClock(t *testing.T) {
	f := newRestoreFixture(t)
	f.freeze()
	f.begin()
	f.now = f.now.Add(time.Second)
	r := f.report(14)
	r.ObservedAt = f.oldReport.ObservedAt.Add(-time.Minute)
	f.submit(r)
	// The observation writer intentionally leaves projected node fields alone
	// for older observed_at. The fresh receipt still reports the retained 14.
	var applied string
	if err := f.pool.QueryRow(t.Context(), `SELECT applied_config_generation::text FROM nodes WHERE id=$1`, f.node).Scan(&applied); err != nil || applied != "11" {
		t.Fatalf("older node-clock projection = %s, %v; want unchanged 11", applied, err)
	}
	f.assertFirstOffer()
}

// freshObservation records a central receipt after the freeze for one node.
func (f *restoreFixture) freshObservation(node, inc uuid.UUID, applied uint64) {
	f.t.Helper()
	if _, err := f.pool.Exec(f.t.Context(), `INSERT INTO node_observations
		(node_id,incarnation_id,report_id,payload_hash,observed_at,received_at,applied_generation,
		schema_version,checks,control_status,data_health,safety_status)
		VALUES($1,$2,$3,decode(repeat('cd',32),'hex'),$4,$4,$5::numeric,1,'{}','online','unknown','unknown')`,
		node, inc, uuid.New(), f.now, strconv.FormatUint(applied, 10)); err != nil {
		f.t.Fatal(err)
	}
}

func (f *restoreFixture) storedGenerations(node uuid.UUID) int {
	f.t.Helper()
	var n int
	if err := f.pool.QueryRow(f.t.Context(), `SELECT count(*) FROM desired_states WHERE node_id=$1`, node).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

// 2b-3: while the ledger is frozen or reconciling, the worker retries a held
// batch without using up its attempts. A batch that touches a node still
// waiting for its fresh observation therefore compiles nothing, so the nodes
// that already reported do not get a new generation on every retry. They still
// converge through their own desired-state requests.
func TestAT30_D095_BatchWaitsForEveryHeldNodeDuringRecovery(t *testing.T) {
	f := newRestoreFixture(t)
	other, otherInc, _, _ := seedCompilerTestNode(t, t.Context(), f.pool, uuid.Nil, api.PublicationIntentUnpublished, nil)
	if _, err := f.compiler.Compile(t.Context(), other); err != nil {
		t.Fatal(err)
	}
	// The old code compiled the nodes it reached before the held one, so put
	// the node that reports first in compile order.
	reported, reportedInc, reportedGen, held, heldInc := other, otherInc, uint64(1), f.node, f.inc
	if f.node.String() < other.String() {
		reported, reportedInc, reportedGen, held, heldInc = f.node, f.inc, 14, other, otherInc
	}
	batch := []db.ClaimedEvent{
		{EventType: EventNodeUpdated, AggregateID: f.node},
		{EventType: EventNodeUpdated, AggregateID: other},
	}
	f.freeze()
	f.now = f.now.Add(time.Second)
	f.freshObservation(reported, reportedInc, reportedGen)
	before := map[uuid.UUID]int{reported: f.storedGenerations(reported), held: f.storedGenerations(held)}
	for _, mode := range []string{"frozen", "reconciling"} {
		if mode == "reconciling" {
			f.begin()
		}
		for range 3 {
			out, err := f.compiler.RecompileBatch(t.Context(), batch)
			if len(out) != 0 || !usage.IsRestoreObservationHold(err) {
				t.Fatalf("%s: batch with a held node = %d compiled, %v; want the restore hold", mode, len(out), err)
			}
		}
		for node, want := range before {
			if got := f.storedGenerations(node); got != want {
				t.Fatalf("%s: node %s has %d stored generations, want %d unchanged", mode, node, got, want)
			}
		}
	}
	f.now = f.now.Add(time.Second)
	f.freshObservation(held, heldInc, map[bool]uint64{true: 14, false: 1}[held == f.node])
	out, err := f.compiler.RecompileBatch(t.Context(), batch)
	if err != nil || len(out) != 2 {
		t.Fatalf("batch after both nodes reported = %d compiled, %v; want 2", len(out), err)
	}
}
