package httpwire

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/audit"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/exits"
	"github.com/TED-H-com/Freedom-VPN/internal/netbird"
	"github.com/TED-H-com/Freedom-VPN/internal/nodes"
	"github.com/TED-H-com/Freedom-VPN/internal/nodes/commandtx"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/canonjson"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// RevocationAdapter adds required identity cleanup before the exits executor
// finalizes withdrawal (§5.2). All external calls remain outside transactions.
type RevocationAdapter struct {
	exits.NetBirdAdapter
	runtime     *Runtime
	client      *netbird.Client
	operation   api.Operation
	incarnation uuid.UUID
}

func NewRevocationAdapter(r *Runtime, client *netbird.Client, base exits.NetBirdAdapter, op api.Operation, incarnation uuid.UUID) *RevocationAdapter {
	return &RevocationAdapter{NetBirdAdapter: base, runtime: r, client: client, operation: op, incarnation: incarnation}
}

func (a *RevocationAdapter) RevokedIncarnation() uuid.UUID { return a.incarnation }

// Read the route without requiring it to match today's groups or peer. A
// stale route belonging to the revoked peer must still be removable.
func (a *RevocationAdapter) readRoute(ctx context.Context, deployment string, exitID uuid.UUID, externalID string) (exits.ObservedExitState, error) {
	adapter, ok := a.NetBirdAdapter.(*PublicationAdapter)
	if !ok {
		return a.NetBirdAdapter.ReadExitState(ctx, deployment, exitID, externalID)
	}
	if err := adapter.check(deployment); err != nil {
		return exits.ObservedExitState{}, err
	}
	routes, err := adapter.client.ReadRoutes(ctx)
	if err != nil {
		return exits.ObservedExitState{}, err
	}
	var observed netbird.ObservedState
	for _, r := range routes {
		observed.Routes = append(observed.Routes, r.Route)
	}
	route, err := observedRoute(exitID, externalID, observed)
	if err != nil || route == nil {
		return exits.ObservedExitState{}, err
	}
	return exits.ObservedExitState{Exists: true, ExternalID: route.ID, PeerID: route.Peer}, nil
}

// WithdrawRevokedExit runs under the node publication lock. A later installation
// can own the stable route. Its peer is positive evidence that this route no
// longer serves the revoked peer. Unidentified owners require investigation.
func (a *RevocationAdapter) WithdrawRevokedExit(ctx context.Context, exitID uuid.UUID, externalID string) (ref string, err error) {
	defer publicationError(&err)
	deployment := a.runtime.Config.NetBirdDeployment
	var oldPeer, currentPeer string
	var currentDisabled bool
	err = a.runtime.Pool.QueryRow(ctx, `SELECT coalesce(old.peer_id,''),coalesce(cur.peer_id,''),
 n.current_incarnation_id=old.id AND n.lifecycle_state IN ('revoked','retired') AND e.publication_intent='disabled'
 FROM nodes n JOIN exits e ON e.node_id=n.id
 JOIN node_incarnations old ON old.node_id=n.id AND old.id=$2 AND old.revoked_at IS NOT NULL
 LEFT JOIN node_incarnations cur ON cur.id=n.current_incarnation_id AND cur.id<>old.id AND cur.deployment_id=$4
 WHERE n.id=$1 AND e.id=$3 AND (old.deployment_id IS NULL OR old.deployment_id=$4)`, a.operation.Resource.Id, a.incarnation, exitID, deployment).Scan(&oldPeer, &currentPeer, &currentDisabled)
	if err != nil {
		return "", err
	}
	route, err := a.readRoute(ctx, deployment, exitID, externalID)
	if err != nil {
		return "", err
	}
	// Before peer discovery the stable exit itself establishes ownership
	// only while the disabled node still points at the revoked installation.
	owned := route.PeerID == oldPeer && (oldPeer != "" || currentDisabled)
	switch {
	case route.Exists && route.PeerID != "" && route.PeerID == currentPeer:
		ref = "netbird:exit:" + exitID.String() + ":peer-replaced:" + a.incarnation.String()
	case !route.Exists || owned:
		if adapter, ok := a.NetBirdAdapter.(*PublicationAdapter); ok {
			// Normal withdrawal also lists policies. Revocation must reach
			// identity cleanup even when policy inventory is unavailable.
			err = adapter.client.WithdrawRevokedRoute(ctx, exitID.String(), route.ExternalID, route.PeerID)
			ref = "netbird:exit:" + exitID.String() + ":withdrawn"
		} else {
			ref, err = a.NetBirdAdapter.WithdrawExit(ctx, deployment, exitID, externalID)
		}
		if err != nil {
			return "", err
		}
		if route, err = a.readRoute(ctx, deployment, exitID, externalID); err != nil {
			return "", err
		}
		if route.Exists {
			return "", exits.PublicationEvidenceError("route_peer_mismatch")
		}
	default:
		return "", exits.PublicationEvidenceError("route_peer_mismatch")
	}
	done := false
	err = commandtx.InTx(ctx, a.runtime.Pool, db.TxOptions{}, func(tx pgx.Tx) error {
		step, e := a.lockCleanupStep(ctx, tx)
		done = step.Status == string(api.OperationStepStatusSucceeded)
		return e
	})
	if err != nil || done {
		return ref, err
	}
	peers, cleanupErr := a.cleanup(ctx)
	if err = a.recordCleanup(ctx, peers, cleanupErr); err != nil {
		return "", err
	}
	return ref, cleanupErr
}

func (a *RevocationAdapter) cleanup(ctx context.Context) ([]uuid.UUID, error) {
	if a.client == nil {
		return nil, errors.New("identity cleanup adapter required")
	}
	keyRows, err := a.runtime.Pool.Query(ctx, `SELECT e.operation_id,e.incarnation_id FROM node_enrollments e JOIN node_incarnations i ON i.id=e.incarnation_id WHERE e.node_id=$1 AND i.id=$2 AND i.revoked_at IS NOT NULL ORDER BY e.operation_id`, a.operation.Resource.Id, a.incarnation)
	if err != nil {
		return nil, err
	}
	type enrollmentKey struct{ operation, incarnation uuid.UUID }
	keys, err := pgx.CollectRows(keyRows, func(row pgx.CollectableRow) (k enrollmentKey, err error) {
		err = row.Scan(&k.operation, &k.incarnation)
		return
	})
	if err != nil {
		return nil, err
	}
	keyConfirmed := map[uuid.UUID]bool{}
	for _, key := range keys {
		// The client locates the stable enrollment key and reads back revoked
		// or absent, including recovery after a lost creation response.
		if err = a.client.RevokeNodeSetupKey(ctx, key.operation.String()); err != nil {
			return nil, err
		}
		keyConfirmed[key.incarnation] = true
	}
	type peer struct {
		id         uuid.UUID
		remote     string
		deployment string
	}
	rows, err := a.runtime.Pool.Query(ctx, `SELECT id,coalesce(peer_id,''),coalesce(deployment_id,'') FROM node_incarnations WHERE node_id=$1 AND id=$2 AND revoked_at IS NOT NULL ORDER BY id`, a.operation.Resource.Id, a.incarnation)
	if err != nil {
		return nil, err
	}
	peers, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (p peer, err error) {
		err = row.Scan(&p.id, &p.remote, &p.deployment)
		return
	})
	if err != nil {
		return nil, err
	}
	confirmed := []uuid.UUID{}
	for _, peer := range peers {
		if peer.deployment != "" && peer.deployment != a.runtime.Config.NetBirdDeployment {
			return nil, errors.New("identity cleanup deployment mismatch")
		}
		binding := "node:" + a.operation.Resource.Id.String() + ":" + peer.id.String()
		_, bound, err := (nodes.NetBirdBindings{Pool: a.runtime.Pool}).Get(ctx, a.runtime.Config.NetBirdDeployment, "peers", binding)
		if err != nil {
			return nil, err
		}
		if !keyConfirmed[peer.id] && peer.remote == "" && !bound {
			return nil, errors.New("identity cleanup has no withdrawal evidence")
		}
		if peer.remote != "" {
			if _, err = a.client.EnsureNodePeer(ctx, netbird.NodePeer{NodeID: a.operation.Resource.Id.String(), IncarnationID: peer.id.String(), PeerID: peer.remote}); err != nil && !netbird.IsKind(err, netbird.NotFound) {
				return nil, err
			}
		}
		// D-055: discovery may have persisted its adapter binding before a
		// crash or revocation fenced the central peer_id update. Cleanup must
		// also remove that binding, under the same deployment lock.
		if err = a.client.DeletePeer(ctx, binding); err != nil {
			return nil, err
		}
		confirmed = append(confirmed, peer.id)
	}
	return confirmed, nil
}

func (a *RevocationAdapter) lockCleanupStep(ctx context.Context, tx pgx.Tx) (step nodes.StoredStep, err error) {
	var raw []byte
	err = tx.QueryRow(ctx, `SELECT steps->$2 FROM operations WHERE id=$1 AND resource_type='node' AND resource_id=$3 AND kind IN ('node.revoke','node.retire') AND status NOT IN ('succeeded','superseded') FOR UPDATE`, a.operation.OperationId, nodes.StepNetBirdIdentityCleanup, a.operation.Resource.Id).Scan(&raw)
	if err != nil {
		return step, err
	}
	if err = json.Unmarshal(raw, &step); err != nil {
		return step, err
	}
	if !step.Required {
		return step, errors.New("required identity cleanup step missing")
	}
	return step, nil
}

func (a *RevocationAdapter) recordCleanup(ctx context.Context, peers []uuid.UUID, cleanupErr error) error {
	return commandtx.InTx(ctx, a.runtime.Pool, db.TxOptions{}, func(tx pgx.Tx) error {
		step, err := a.lockCleanupStep(ctx, tx)
		if err != nil || step.Status == string(api.OperationStepStatusSucceeded) {
			return err
		}
		now := time.Now().UTC()
		step.UpdatedAt = now
		step.ObservedRef, step.ObservedAt = "", nil
		step.ErrorCode, step.ErrorMessage = nil, nil
		var ref string
		if cleanupErr != nil {
			code, message := string(api.ErrorCodeDEPENDENCYUNAVAILABLE), "NetBird identity cleanup unconfirmed"
			if netbird.IsKind(cleanupErr, netbird.Conflict) {
				message = netbird.DiscoveryReason(cleanupErr)
			}
			step.Status, step.ErrorCode, step.ErrorMessage = string(api.OperationStepStatusFailed), &code, &message
			if err = audit.Append(ctx, tx, db.AuditEvent{ID: uuid.Must(uuid.NewV7()), Actor: nodes.SystemActorUUID.String(), ActorType: "system", Action: "node.identity_withdrawal_failed", Resource: "node:" + a.operation.Resource.Id.String(), OperationID: &a.operation.OperationId, Result: "failed"}, nil, map[string]any{"reason": netbird.DiscoveryReason(cleanupErr)}, "reason"); err != nil {
				return err
			}
		} else {
			var evidence uuid.UUID
			for _, incarnation := range peers {
				evidence = uuid.Must(uuid.NewV7())
				err = audit.Append(ctx, tx, db.AuditEvent{ID: evidence, Actor: nodes.SystemActorUUID.String(), ActorType: "system", Action: "node.identity_withdrawn", Resource: "node:" + a.operation.Resource.Id.String(), OperationID: &a.operation.OperationId, Result: "succeeded"}, nil,
					map[string]any{"incarnation_id": incarnation, "reason": "setup_key_and_peer_withdrawn"}, "incarnation_id", "reason")
				if err != nil {
					return err
				}
			}
			if evidence == uuid.Nil {
				return errors.New("identity cleanup has no withdrawal evidence")
			}
			step.Status, step.ObservedRef, step.ObservedAt = string(api.OperationStepStatusSucceeded), nodes.StepNetBirdIdentityCleanup, &now
			ref = "audit_event:" + evidence.String()
		}
		raw, err := canonjson.Marshal(step)
		if err != nil {
			return err
		}
		// Preserve the executor's step and reference representation. Only this
		// required step changes; the executor owns final operation status.
		_, err = tx.Exec(ctx, `UPDATE operations SET steps=jsonb_set(steps,ARRAY[$2],$3::jsonb),observed_refs=CASE WHEN $4::text='' THEN observed_refs-$2 ELSE jsonb_set(observed_refs,ARRAY[$2],to_jsonb($4::text)) END,resource_version=coalesce(resource_version,0)+1 WHERE id=$1`, a.operation.OperationId, nodes.StepNetBirdIdentityCleanup, raw, ref)
		return err
	})
}
