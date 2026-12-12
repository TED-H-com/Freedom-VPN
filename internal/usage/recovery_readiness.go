package usage

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
)

// Readiness reasons, in the order the report lists them. complete-recovery
// waits for all five (§17.4 step 5): the replay gaps and catch-up runs for the
// whole fleet, and observation, usage and policy for each serving node.
const (
	ReadinessReplay      = "replay"
	ReadinessCatchUp     = "catch_up"
	ReadinessObservation = "observation"
	ReadinessUsage       = "usage"
	ReadinessPolicy      = "policy"
)

// Node observation states.
const (
	ObservationFresh   = "fresh"
	ObservationPending = "pending"
)

// Node usage states.
const (
	UsageCaughtUp   = "caught_up"
	UsageNoReport   = "no_report"
	UsageUnreadable = "unreadable"
	UsageBlocked    = "blocked"
	UsageGap        = "gap"
	UsageBehind     = "behind"
)

// Node policy states.
const (
	PolicyApplied        = "applied"
	PolicyUnknown        = "unknown"
	PolicyBehind         = "behind"
	PolicyAhead          = "ahead"
	PolicyGenerationHold = "generation_hold"
)

// RecoveryReadiness reports what still stands between a reconciling ledger and
// a safe complete-recovery. It changes nothing. CompleteRecoveryOK equals
// Ready, since complete-recovery makes every check this report does; it stays
// for readers of the earlier report.
type RecoveryReadiness struct {
	ReadAt                time.Time          `json:"read_at"`
	Mode                  LedgerMode         `json:"mode"`
	LedgerEpoch           uuid.UUID          `json:"ledger_epoch"`
	RecoveryID            uuid.UUID          `json:"recovery_id"`
	RecoveryBeganAt       time.Time          `json:"recovery_began_at"`
	Ready                 bool               `json:"ready"`
	CompleteRecoveryOK    bool               `json:"complete_recovery_ok"`
	WaitingFor            []string           `json:"waiting_for"`
	OpenReplayStreamCount int                `json:"open_replay_stream_count"`
	OpenReplayStreams     []openReplayStream `json:"open_replay_streams"`
	CatchUp               []CatchUpStep      `json:"catch_up"`
	NodesWaiting          int                `json:"nodes_waiting"`
	Nodes                 []NodeReadiness    `json:"nodes"`
}

// NodeReadiness is one serving node's state since the restore.
type NodeReadiness struct {
	NodeID            uuid.UUID  `json:"node_id"`
	NodeIncarnationID uuid.UUID  `json:"node_incarnation_id"`
	LifecycleState    string     `json:"lifecycle_state"`
	RestoreCutoff     time.Time  `json:"restore_cutoff"`
	Observation       string     `json:"observation"`
	LastObservationAt *time.Time `json:"last_observation_at"`
	Usage             string     `json:"usage"`
	UsageReportedAt   *time.Time `json:"usage_reported_at"`
	NodeDurableSeq    string     `json:"node_last_durable_event_seq,omitempty"`
	NodeAckedThrough  string     `json:"node_central_acked_through,omitempty"`
	NodeUnacked       *int       `json:"node_unacked_event_count,omitempty"`
	NodeOldestUnacked *time.Time `json:"node_oldest_unacked_at,omitempty"`
	CentralContiguous string     `json:"central_highest_contiguous_seq"`
	CentralMaxSeen    string     `json:"central_max_seen_seq"`
	Policy            string     `json:"policy"`
	AppliedGeneration string     `json:"applied_generation,omitempty"`
	DesiredGeneration string     `json:"desired_generation"`
	WaitingFor        []string   `json:"waiting_for"`
}

// nodeReadinessRow is what the database holds for one node.
type nodeReadinessRow struct {
	nodeID, incarnationID uuid.UUID
	lifecycle             string
	cutoff                time.Time
	observedAt            *time.Time
	applied               *uint64
	desired               uint64
	generationHold        bool
	usageOutbox           *api.UsageOutboxStatus
	usageAt               *time.Time
	contiguous, maxSeen   uint64
}

// RecoveryReadiness reads, in one read-only snapshot, everything §17.4 step 5
// asks to be finished before the worker runs freely: the replay gaps and
// catch-up runs complete-recovery waits for, and for every enrolling or
// registered node with a current incarnation, whether it has
//   - reported to central since its restore cutoff (the same cutoff the
//     desired-state compiler uses: the node's restore-observation operation, or
//     the recovery record when the node has none);
//   - reported a usage outbox since then showing that central again holds
//     every event the restore lost from its stream, with no blocked sequence
//     and no gap (see usageState);
//   - applied the newest desired state stored for that incarnation, with no
//     open generation hold. A node ahead of every stored generation runs a
//     configuration this database lost, and waits for a newer compile.
//
// It refuses with STATE_CONFLICT unless the ledger is reconciling under an
// open recovery record. Revoked incarnations and retired or revoked nodes are
// left out, as complete-recovery leaves out their streams.
func (s *Service) RecoveryReadiness(ctx context.Context) (RecoveryReadiness, error) {
	var out RecoveryReadiness
	opts := db.TxOptions{TxOptions: pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}}
	err := db.InTx(ctx, s.pool, opts, func(tx pgx.Tx) error {
		state, err := s.getLedgerStateInTx(ctx, tx)
		if err != nil {
			return err
		}
		if state.Mode != LedgerModeReconciling || state.ActiveRecoveryID == nil {
			return apierr.Newf(apierr.StateConflict,
				"usage ledger is %s, not reconciling: recovery-status runs between begin-recovery and complete-recovery", state.Mode).
				WithDetail("mode", string(state.Mode))
		}
		var began time.Time
		if err := tx.QueryRow(ctx, `SELECT created_at FROM usage_recovery_records WHERE id = $1`, *state.ActiveRecoveryID).Scan(&began); err != nil {
			return fmt.Errorf("usage: read recovery record: %w", err)
		}
		open, err := openReplayStreamsInTx(ctx, tx, state.LedgerEpoch)
		if err != nil {
			return err
		}
		steps, caughtUp, err := recoveryCatchUpInTx(ctx, tx, *state.ActiveRecoveryID)
		if err != nil {
			return err
		}
		rows, err := nodeReadinessRowsInTx(ctx, tx, state.LedgerEpoch, began)
		if err != nil {
			return err
		}
		out = buildRecoveryReadiness(state, *state.ActiveRecoveryID, began, open, steps, caughtUp, rows)
		out.ReadAt = s.now().UTC()
		return nil
	})
	if err != nil {
		return RecoveryReadiness{}, err
	}
	return out, nil
}

func nodeReadinessRowsInTx(ctx context.Context, tx pgx.Tx, epoch uuid.UUID, began time.Time) ([]nodeReadinessRow, error) {
	rows, err := tx.Query(ctx, `
		SELECT n.id, i.id, n.lifecycle_state,
		       coalesce((SELECT max(op.created_at) FROM operations op
		                 WHERE op.principal = $1 AND op.resource_type = 'node' AND op.resource_id = n.id), $2),
		       o.received_at, o.applied_generation::text,
		       coalesce((SELECT max(d.generation) FROM desired_states d
		                 WHERE d.node_id = n.id AND d.incarnation_id = i.id), 0)::text,
		       EXISTS (SELECT 1 FROM node_generation_holds h
		               WHERE h.node_id = n.id AND h.incarnation_id = i.id AND h.ended_at IS NULL),
		       i.usage_outbox, i.usage_outbox_observed_at,
		       coalesce(c.highest_contiguous_seq, 0)::text, coalesce(c.max_seen_seq, 0)::text
		FROM nodes n
		JOIN node_incarnations i ON i.node_id = n.id AND i.id = n.current_incarnation_id
		LEFT JOIN LATERAL (SELECT ob.received_at, ob.applied_generation FROM node_observations ob
		                   WHERE ob.node_id = n.id AND ob.incarnation_id = i.id
		                   ORDER BY ob.received_at DESC, ob.id DESC LIMIT 1) o ON true
		LEFT JOIN usage_checkpoints c ON c.node_id = n.id AND c.incarnation_id = i.id AND c.ledger_epoch = $3
		WHERE n.lifecycle_state IN ('enrolling', 'registered') AND i.revoked_at IS NULL
		ORDER BY n.id
	`, RestoreObservationPrincipal, began, epoch)
	if err != nil {
		return nil, fmt.Errorf("usage: read node readiness: %w", err)
	}
	defer rows.Close()
	var out []nodeReadinessRow
	for rows.Next() {
		var (
			r                            nodeReadinessRow
			applied                      *string
			desired, contiguous, maxSeen string
			outbox                       []byte
		)
		if err := rows.Scan(&r.nodeID, &r.incarnationID, &r.lifecycle, &r.cutoff, &r.observedAt, &applied,
			&desired, &r.generationHold, &outbox, &r.usageAt, &contiguous, &maxSeen); err != nil {
			return nil, fmt.Errorf("usage: scan node readiness: %w", err)
		}
		if len(outbox) > 0 {
			var u api.UsageOutboxStatus
			if err := json.Unmarshal(outbox, &u); err != nil {
				return nil, fmt.Errorf("usage: decode usage outbox of node %s: %w", r.nodeID, err)
			}
			r.usageOutbox = &u
		}
		if applied != nil {
			v, err := parseNumericUint64(*applied)
			if err != nil {
				return nil, fmt.Errorf("usage: parse applied generation of node %s: %w", r.nodeID, err)
			}
			r.applied = &v
		}
		for _, f := range []struct {
			text string
			dst  *uint64
		}{{desired, &r.desired}, {contiguous, &r.contiguous}, {maxSeen, &r.maxSeen}} {
			v, err := parseNumericUint64(f.text)
			if err != nil {
				return nil, fmt.Errorf("usage: parse readiness value of node %s: %w", r.nodeID, err)
			}
			*f.dst = v
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("usage: read node readiness: %w", err)
	}
	return out, nil
}

// buildRecoveryReadiness turns the snapshot into the report. It has no I/O so
// the decisions can be tested without a database.
func buildRecoveryReadiness(state LedgerState, recoveryID uuid.UUID, began time.Time, open []openReplayStream,
	steps []CatchUpStep, caughtUp bool, rows []nodeReadinessRow) RecoveryReadiness {
	r := RecoveryReadiness{
		Mode:                  state.Mode,
		LedgerEpoch:           state.LedgerEpoch,
		RecoveryID:            recoveryID,
		RecoveryBeganAt:       began.UTC(),
		WaitingFor:            []string{},
		OpenReplayStreamCount: len(open),
		OpenReplayStreams:     open,
		CatchUp:               steps,
		Nodes:                 make([]NodeReadiness, 0, len(rows)),
	}
	if r.OpenReplayStreams == nil {
		r.OpenReplayStreams = []openReplayStream{}
	}
	if len(r.OpenReplayStreams) > maxReportedOpenStreams {
		r.OpenReplayStreams = r.OpenReplayStreams[:maxReportedOpenStreams]
	}
	waiting := map[string]bool{
		ReadinessReplay:  len(open) > 0,
		ReadinessCatchUp: !caughtUp,
	}
	for _, row := range rows {
		n := nodeReadiness(row)
		for _, w := range n.WaitingFor {
			waiting[w] = true
		}
		if len(n.WaitingFor) > 0 {
			r.NodesWaiting++
		}
		r.Nodes = append(r.Nodes, n)
	}
	for _, reason := range []string{ReadinessReplay, ReadinessCatchUp, ReadinessObservation, ReadinessUsage, ReadinessPolicy} {
		if waiting[reason] {
			r.WaitingFor = append(r.WaitingFor, reason)
		}
	}
	r.Ready = len(r.WaitingFor) == 0
	r.CompleteRecoveryOK = r.Ready
	return r
}

// WaitingNode is a serving node that complete-recovery found still waiting,
// with what it waits for (observation, usage, policy).
type WaitingNode struct {
	NodeID            uuid.UUID `json:"node_id"`
	NodeIncarnationID uuid.UUID `json:"node_incarnation_id"`
	WaitingFor        []string  `json:"waiting_for"`
}

// splitWaitingNodes returns the waiting nodes accept does not name, and those
// it does. Both are non-nil and in node order.
func splitWaitingNodes(rows []nodeReadinessRow, accept map[uuid.UUID]bool) (refused, accepted []WaitingNode) {
	refused, accepted = []WaitingNode{}, []WaitingNode{}
	for _, row := range rows {
		n := nodeReadiness(row)
		if len(n.WaitingFor) == 0 {
			continue
		}
		w := WaitingNode{NodeID: n.NodeID, NodeIncarnationID: n.NodeIncarnationID, WaitingFor: n.WaitingFor}
		if accept[n.NodeID] {
			accepted = append(accepted, w)
		} else {
			refused = append(refused, w)
		}
	}
	return refused, accepted
}

// nodesNotCaughtUpError is complete-recovery's refusal while nodes it was not
// told to accept still wait.
func nodesNotCaughtUpError(waiting []WaitingNode) error {
	noun := "nodes have"
	if len(waiting) == 1 {
		noun = "node has"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d serving %s not caught up since the restore (", len(waiting), noun)
	for i, w := range waiting {
		if i == maxStreamsInMessage {
			fmt.Fprintf(&b, "; and %d more", len(waiting)-maxStreamsInMessage)
			break
		}
		if i > 0 {
			b.WriteString("; ")
		}
		fmt.Fprintf(&b, "node %s waits for %s", w.NodeID, strings.Join(w.WaitingFor, ", "))
	}
	b.WriteString("). recovery-status shows each node's state. Wait for the nodes to report (an idle node reads its " +
		"checkpoint after five minutes without upload), revoke a node that will not return, or accept each waiting " +
		"node by its ID with a reason; the nodes and the reason are audited")
	reported := waiting
	if len(reported) > maxReportedOpenStreams {
		reported = reported[:maxReportedOpenStreams]
	}
	return apierr.New(apierr.StateConflict, b.String()).
		WithDetail("waiting_for", "nodes").
		WithDetail("waiting_node_count", len(waiting)).
		WithDetail("waiting_nodes", reported)
}

func nodeReadiness(row nodeReadinessRow) NodeReadiness {
	n := NodeReadiness{
		NodeID:            row.nodeID,
		NodeIncarnationID: row.incarnationID,
		LifecycleState:    row.lifecycle,
		RestoreCutoff:     row.cutoff.UTC(),
		Observation:       ObservationPending,
		LastObservationAt: utcPtr(row.observedAt),
		Usage:             UsageNoReport,
		CentralContiguous: formatUint64(row.contiguous),
		CentralMaxSeen:    formatUint64(row.maxSeen),
		Policy:            PolicyUnknown,
		DesiredGeneration: formatUint64(row.desired),
		WaitingFor:        []string{},
	}
	if row.applied != nil {
		n.AppliedGeneration = formatUint64(*row.applied)
	}
	if row.observedAt != nil && row.applied != nil && row.observedAt.After(row.cutoff) {
		n.Observation = ObservationFresh
		n.Policy = policyState(*row.applied, row.desired, row.generationHold)
	}

	if u := row.usageOutbox; u != nil && row.usageAt != nil && row.usageAt.After(row.cutoff) {
		n.UsageReportedAt = utcPtr(row.usageAt)
		n.Usage = usageState(*u, row.contiguous, row.maxSeen, row.cutoff)
		if n.Usage != UsageUnreadable {
			n.NodeDurableSeq = u.LastDurableEventSeq.String()
			n.NodeAckedThrough = u.CentralAckedThrough.String()
			unacked := u.UnackedEventCount
			n.NodeUnacked = &unacked
			if at, err := u.OldestUnackedAt.Get(); err == nil {
				n.NodeOldestUnacked = utcPtr(&at)
			}
		}
	}

	if n.Observation != ObservationFresh {
		n.WaitingFor = append(n.WaitingFor, ReadinessObservation)
	}
	if n.Usage != UsageCaughtUp {
		n.WaitingFor = append(n.WaitingFor, ReadinessUsage)
	}
	if n.Policy != PolicyApplied {
		n.WaitingFor = append(n.WaitingFor, ReadinessPolicy)
	}
	return n
}

// usageState decides whether central again holds every event the restore
// lost from this stream. It measures that loss, not the live upload backlog,
// so a node carrying traffic is not held back by events it has yet to send:
//   - central_acked_through is the highest sequence a central acknowledged to
//     the node. Central holding less than that means the restore dropped
//     events the node had already handed over. The node keeps the value after
//     it purges its archive, and lowers it to central's restored watermark
//     only when it adopts the new epoch's checkpoint.
//   - adopting that checkpoint returns the lost events to the node's outbox
//     with their original times, and events made while ingest was frozen wait
//     there too. An unacknowledged event made at or before the cutoff is one
//     central still has to receive. Newer unacknowledged events are ordinary
//     backlog and do not count.
//
// A node uploads only when it has unacknowledged events, so a node whose lost
// events were all acknowledged before the restore stays behind until it sees
// traffic again.
//
// The agent sends an outbox with every count zero and every epoch null when
// its usage store cannot be read. Central then knows nothing about the node's
// events, so the report counts as unreadable unless central holds nothing for
// the stream either: an empty store and an unreadable one look the same, and
// with nothing on either side there is nothing to replay.
func usageState(u api.UsageOutboxStatus, contiguous, maxSeen uint64, cutoff time.Time) string {
	if placeholderOutbox(u) && (contiguous > 0 || maxSeen > 0) {
		return UsageUnreadable
	}
	if _, err := u.BlockedSeq.Get(); err == nil {
		return UsageBlocked
	}
	if contiguous < maxSeen {
		return UsageGap
	}
	if decstr.U64(contiguous) < u.CentralAckedThrough {
		return UsageBehind
	}
	if u.UnackedEventCount > 0 {
		at, err := u.OldestUnackedAt.Get()
		if err != nil || !at.After(cutoff) {
			return UsageBehind
		}
	}
	return UsageCaughtUp
}

// placeholderOutbox reports whether u is the zero shape the agent sends before
// its usage store is open or when a read fails.
func placeholderOutbox(u api.UsageOutboxStatus) bool {
	_, blockedErr := u.BlockedSeq.Get()
	_, ledgerErr := u.LedgerEpoch.Get()
	_, meterErr := u.MeterEpochId.Get()
	_, oldestErr := u.OldestUnackedAt.Get()
	return blockedErr != nil && ledgerErr != nil && meterErr != nil && oldestErr != nil &&
		u.AckedArchiveBytes == 0 && u.CentralAckedThrough == 0 && u.LastDurableEventSeq == 0 &&
		u.UnackedEventCount == 0 && u.UnackedPayloadBytes == 0
}

func policyState(applied, desired uint64, hold bool) string {
	switch {
	case hold:
		return PolicyGenerationHold
	case applied < desired:
		return PolicyBehind
	case applied > desired:
		return PolicyAhead
	}
	return PolicyApplied
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
