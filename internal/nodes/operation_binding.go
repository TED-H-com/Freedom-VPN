package nodes

import (
	"context"
	"errors"
	"time"

	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// RecoverOperationBindingTx handles steps saved by a previous build, including
// rewrites after a rolling upgrade. The caller holds the fleet lock. Never use
// a replacement's report to validate old route evidence. The outbox timestamp
// is database time and can disprove ownership if the command clock was ahead.
// Revocation and retirement use the explicit target on their cleanup event.
func RecoverOperationBindingTx(ctx context.Context, tx pgx.Tx, nodeID, opID uuid.UUID, now time.Time) (bound *uuid.UUID, superseded bool, err error) {
	var current uuid.UUID
	var kind string
	var status api.OperationStatus
	var proven bool
	err = tx.QueryRow(ctx, `SELECT o.kind,o.status,i.id,
		(o.kind='node.update' AND NOT EXISTS(SELECT 1 FROM node_incarnations p WHERE p.node_id=n.id AND p.id<>i.id))
		OR (o.created_at>=greatest(i.created_at,e.consumed_at)
		AND NOT EXISTS(SELECT 1 FROM node_incarnations p WHERE p.node_id=n.id AND p.id<>i.id
		AND (p.revoked_at IS NULL OR p.revoked_at>o.created_at OR p.created_at>=o.created_at))
		AND NOT EXISTS(SELECT 1 FROM outbox_events x WHERE x.aggregate_id=n.id AND x.aggregate_type='node'
		AND x.event_type IN ('node.publication_changed','node.updated') AND x.payload->>'operation_id'=o.id::text
		AND x.created_at<greatest(i.created_at,e.consumed_at)))
		FROM operations o JOIN nodes n ON n.id=o.resource_id
		JOIN node_incarnations i ON i.node_id=n.id AND i.id=n.current_incarnation_id
		LEFT JOIN node_enrollments e ON e.node_id=n.id AND e.incarnation_id=i.id
		WHERE n.id=$1 AND o.id=$2 AND o.resource_type='node'
		AND o.kind IN ('node.update','node.publish','node.disable','node.unpublish')
		AND o.status IN ('pending','running','partially_succeeded','failed')
		AND o.steps ? 'agent_policy' AND o.steps #>> '{agent_policy,incarnation_id}' IS NULL
		FOR UPDATE OF o`, nodeID, opID).Scan(&kind, &status, &current, &proven)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if proven {
		_, err = tx.Exec(ctx, `UPDATE operations SET steps=jsonb_set(steps,'{agent_policy,incarnation_id}',to_jsonb($2::uuid)),
		resource_version=coalesce(resource_version,0)+1 WHERE id=$1`, opID, current)
		return &current, false, err
	}
	// Preserve confirmed central withdrawal and leave the old agent unconfirmed.
	if status == api.OperationStatusPartiallySucceeded {
		return nil, false, nil
	}
	if status == api.OperationStatusFailed {
		if _, err = tx.Exec(ctx, `UPDATE operations SET status='running',resource_version=coalesce(resource_version,0)+1 WHERE id=$1 AND status='failed'`, opID); err != nil {
			return nil, false, err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE operations SET status='superseded',completed_at=greatest(created_at,$2),
		resource_version=coalesce(resource_version,0)+1 WHERE id=$1`, opID, now); err != nil {
		return nil, false, err
	}
	if kind != OpKindUpdate {
		err = QueueCurrentPublicationTx(ctx, tx, nodeID, now)
	}
	return nil, true, err
}

// QueueCurrentPublicationTx replaces unverifiable work with a fresh read-back
// of today's intent. Concurrent repairs serialize on the fleet row.
func QueueCurrentPublicationTx(ctx context.Context, tx pgx.Tx, nodeID uuid.UUID, now time.Time) error {
	var generation decstr.U64
	var kind string
	err := tx.QueryRow(ctx, `SELECT n.desired_config_generation::text,w.kind
		FROM nodes n JOIN exits e ON e.node_id=n.id
		JOIN (VALUES ('published','node.publish'),('unpublished','node.unpublish'),('disabled','node.disable')) w(intent,kind)
		ON w.intent=e.publication_intent
		WHERE n.id=$1 AND n.current_incarnation_id IS NOT NULL
		AND (w.kind<>'node.publish' OR n.lifecycle_state='registered')
		AND NOT EXISTS(SELECT 1 FROM operations o WHERE o.resource_type='node' AND o.resource_id=n.id
		AND o.kind=w.kind AND o.status IN ('pending','running')
		AND o.steps #>> '{agent_policy,incarnation_id}'=n.current_incarnation_id::text)`, nodeID).Scan(&generation, &kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return enqueuePublicationTx(ctx, tx, nodeID, kind, "system", generation, now)
}
