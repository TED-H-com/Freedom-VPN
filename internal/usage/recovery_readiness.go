package usage

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
)

// Readiness reasons, in the order the report lists them. The first two are the
// checks complete-recovery makes; the last three are left to the operator by
// complete-recovery (§17.4 step 5) and are what this report adds.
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
	UsageCaughtUp = "caught_up"
	UsageNoReport = "no_report"
	UsageBlocked  = "blocked"
	UsageGap      = "gap"
	UsageBehind   = "behind"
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
// a safe complete-recovery. It changes nothing.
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
//   - reported a usage outbox since then whose last durable event central now
//     holds contiguously, with no blocked sequence and no gap;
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
	r.CompleteRecoveryOK = !waiting[ReadinessReplay] && !waiting[ReadinessCatchUp]
	r.Ready = len(r.WaitingFor) == 0
	return r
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

	if row.usageOutbox != nil && row.usageAt != nil && row.usageAt.After(row.cutoff) {
		n.UsageReportedAt = utcPtr(row.usageAt)
		n.NodeDurableSeq = row.usageOutbox.LastDurableEventSeq.String()
		n.Usage = usageState(*row.usageOutbox, row.contiguous, row.maxSeen)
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

// usageState compares the node's last reported outbox with central's
// checkpoint for the stream. The node's events are durable through
// last_durable_event_seq; central has replayed them only when its contiguous
// watermark reaches that sequence. A node whose events are all acknowledged in
// an older epoch uploads nothing until it has a new event, so "behind" can
// last until the node sees traffic.
func usageState(u api.UsageOutboxStatus, contiguous, maxSeen uint64) string {
	if _, err := u.BlockedSeq.Get(); err == nil {
		return UsageBlocked
	}
	if contiguous < maxSeen {
		return UsageGap
	}
	if decstr.U64(contiguous) < u.LastDurableEventSeq {
		return UsageBehind
	}
	return UsageCaughtUp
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
