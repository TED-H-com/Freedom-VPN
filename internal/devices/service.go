// Package devices authorizes verified NetBird peers under the member row lock.
package devices

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/netip"
	"time"

	"github.com/TED-H-com/Freedom-VPN/pkg/api"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/entitlement"
	"github.com/TED-H-com/Freedom-VPN/pkg/canonjson"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrLimit       = errors.New("device limit reached")
	ErrEntitlement = errors.New("entitlement expired or unavailable")
	ErrUnmapped    = errors.New("peer identity has no verified member mapping")
)

// Peer is observed through a trusted adapter, never accepted from a member body.
// Setup-key/server peers have no ExternalUserID and cannot be authorized here.
type Peer struct {
	DeploymentID, ID, ExternalUserID, Name, Platform, OverlayScope string
	OverlayIP                                                      netip.Addr
	Authorized                                                     bool
	// IdentityUnmapped denies admission while preserving the peer for withdrawal.
	IdentityUnmapped bool
	Groups           []uuid.UUID
}

// Adapter is the narrow seam for the Wave 3 internal/netbird integration. Implementations preserve all groups outside platform ownership.
type Adapter interface {
	ObservePeer(context.Context, string, string) (Peer, error)
	SetAuthorization(context.Context, string, string, bool, []uuid.UUID) error
}
type Service struct {
	Pool         *pgxpool.Pool
	Entitlements *entitlement.Store
	Adapter      Adapter
	// Logger receives fence decisions. Nil uses slog.Default.
	Logger *slog.Logger
	fences *fenceAccounting
}
type Device struct {
	ID                                  uuid.UUID `json:"device_id"`
	MemberID                            uuid.UUID `json:"-"`
	Name                                string    `json:"name"`
	Platform                            string    `json:"platform"`
	Status                              string    `json:"status"`
	AuthorizedAt, RevokedAt, LastSeenAt *time.Time
	CreatedAt                           time.Time
	Version                             decstr.U64 `json:"resource_version"`
	ObservedAuthorized                  bool       `json:"observed_authorized"`
	// AuthorizationUnconfirmed is true exactly while a device_authorization_fences row exists.
	AuthorizationUnconfirmed bool
	// FencedAt is that row's fenced_at, nil when the device is not fenced.
	FencedAt *time.Time
	// Only populated by ListAdmin. Member projections must never include these fields.
	MemberDisplayName   string     `json:"-"`
	LastPeerConnectedAt *time.Time `json:"-"`
	LastTraffic         *Traffic   `json:"-"`
}

// Traffic identifies the latest retained interval with nonzero metered bytes.
type Traffic struct {
	NodeID      uuid.UUID
	IntervalEnd time.Time
}

// PublicStatus is the contract DeviceStatus. An authorized device whose
// read-back is not current, including a fenced device, stays pending.
func (d Device) PublicStatus() string {
	if d.Status == "authorized" && !d.ObservedAuthorized {
		return "pending"
	}
	return d.Status
}

type Change struct {
	DeviceID, MemberID uuid.UUID
	OperationID        *uuid.UUID
	Revision           decstr.U64
	Replayed           bool
}
type Event struct {
	MemberID            uuid.UUID  `json:"member_id"`
	DeviceID            uuid.UUID  `json:"device_id"`
	DeviceVersion       decstr.U64 `json:"device_version"`
	EntitlementRevision decstr.U64 `json:"entitlement_revision"`
	DeploymentID        string     `json:"deployment_id"`
	PeerID              string     `json:"peer_id"`
	BindingRevision     decstr.U64 `json:"binding_revision"`
	OperationID         *uuid.UUID `json:"operation_id"`
}

func enqueue(ctx context.Context, tx pgx.Tx, typ string, event Event) error {
	raw, err := canonjson.Marshal(event)
	if err != nil {
		return err
	}
	for _, name := range []string{typ, "netbird.device_sync"} {
		if err = db.EnqueueOutbox(ctx, tx, db.OutboxEvent{AggregateID: event.DeviceID, AggregateType: "device", AggregateVersion: event.DeviceVersion.String(), EventType: name, SchemaVersion: 1, Payload: raw}); err != nil {
			return err
		}
	}
	return nil
}

// ObserveAndAuthorize always re-observes by external ID, then verifies the
// explicit cross-client identity binding. Email is never read (§2, §15.2).
func (s *Service) ObserveAndAuthorize(ctx context.Context, c entitlement.Command, deployment, peerID string) (Change, error) {
	return s.observeAndAuthorize(ctx, c, deployment, peerID, false)
}

func (s *Service) observeAndAuthorize(ctx context.Context, c entitlement.Command, deployment, peerID string, discovery bool) (Change, error) {
	if s.Adapter == nil {
		return Change{}, entitlement.ErrInvalid
	}
	p, err := s.Adapter.ObservePeer(ctx, deployment, peerID)
	if err == nil && (p.DeploymentID != deployment || p.ID != peerID) {
		err = ErrUnmapped
	}
	if err != nil {
		if auditErr := s.writeDenial(ctx, c, p, uuid.Nil, err, discovery); auditErr != nil {
			return Change{}, auditErr
		}
		return Change{}, err
	}
	return s.authorizeDevice(ctx, c, p, discovery)
}

func (s *Service) AuthorizeDevice(ctx context.Context, c entitlement.Command, p Peer) (Change, error) {
	return s.authorizeDevice(ctx, c, p, false)
}

func (s *Service) authorizeDevice(ctx context.Context, c entitlement.Command, p Peer, discovery bool) (result Change, retErr error) {
	defer func() {
		var pgerr *pgconn.PgError
		if errors.As(retErr, &pgerr) && pgerr.Code == "23P01" {
			retErr = entitlement.ErrConflict
		}
		if retErr != nil && !discovery {
			if auditErr := s.recordDenial(ctx, c, p, result.MemberID, retErr); auditErr != nil {
				// Audit failure must remain retryable, not get swallowed as an expected denial.
				retErr = auditErr
			}
		}
	}()
	if c.Actor.ID == uuid.Nil || (c.Actor.Role != "system" && c.Actor.Role != "admin") {
		return result, entitlement.ErrForbidden
	}
	if p.ExternalUserID == "" || p.IdentityUnmapped {
		if discovery {
			if err := s.recordDiscoveryDenial(ctx, c, p, uuid.Nil, ErrUnmapped); err != nil {
				return result, err
			}
		}
		return result, ErrUnmapped
	}
	if !entitlement.Reason(p.DeploymentID, 1000) || !entitlement.Reason(p.ID, 1000) || !entitlement.Reason(p.ExternalUserID, 1000) || !entitlement.Reason(p.OverlayScope, 1000) || !netip.MustParsePrefix("100.64.0.0/10").Contains(p.OverlayIP) || len([]rune(p.Name)) > 100 {
		return result, entitlement.ErrInvalid
	}
	switch p.Platform {
	case "windows", "macos", "ios", "android", "linux", "unknown":
	default:
		p.Platform = "unknown"
	}
	authorize := func(tx pgx.Tx) error {
		record, err := c.Begin(ctx, tx, "POST", "device.authorize", map[string]any{"deployment_id": p.DeploymentID, "peer_id": p.ID, "external_user_id": p.ExternalUserID, "overlay_scope": p.OverlayScope, "overlay_ip": p.OverlayIP.String()})
		if err != nil {
			return err
		}
		if !record.New {
			result.DeviceID = *record.ResourceID
			result.OperationID = record.OperationID
			result.Replayed = true
			return nil
		}
		var member uuid.UUID
		err = tx.QueryRow(ctx, `SELECT b.member_id FROM netbird_user_bindings b JOIN identity_bindings i ON i.id=b.identity_binding_id AND i.member_id=b.member_id WHERE b.deployment_id=$1 AND b.external_user_id=$2 AND b.mapping_proof='shared_issuer_public_subject:' || i.issuer AND i.subject=b.external_user_id AND b.revision>0 AND i.stable_claim_ref='sub' AND i.binding_method='oidc' AND b.verified_at<=clock_timestamp() AND i.verified_at<=clock_timestamp()`, p.DeploymentID, p.ExternalUserID).Scan(&member)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUnmapped
		}
		if err != nil {
			return err
		}
		result.MemberID = member
		projection, err := s.Entitlements.Recompute(ctx, tx, member)
		if err != nil {
			return err
		}
		if !projection.Allows(s.Entitlements.Time()) {
			return ErrEntitlement
		}
		var existing uuid.UUID
		var owner uuid.UUID
		var status string
		err = tx.QueryRow(ctx, `SELECT id,member_id,status FROM member_devices WHERE deployment_id=$1 AND peer_id=$2`, p.DeploymentID, p.ID).Scan(&existing, &owner, &status)
		if err == nil {
			if owner != member {
				return ErrUnmapped
			}
			if status != "authorized" {
				return entitlement.ErrConflict
			}
			var bindingMatches bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM device_bindings WHERE device_id=$1 AND overlay_scope=$2 AND overlay_ip=$3::inet AND valid_from<=clock_timestamp() AND valid_until>clock_timestamp())`, existing, p.OverlayScope, p.OverlayIP.String()).Scan(&bindingMatches); err != nil {
				return err
			}
			if !bindingMatches {
				return entitlement.ErrConflict
			}

			var versionBefore decstr.U64
			if err = tx.QueryRow(ctx, `SELECT resource_version::text FROM member_devices WHERE id=$1`, existing).Scan(&versionBefore); err != nil {
				return err
			}
			op, err := s.targetOperation(ctx, tx, c.Actor, existing, member, api.OperationKindMemberDeviceAuthorize, "device.authorized", projection.Revision)
			if err != nil {
				return err
			}
			cleared, err := clearAuthorizationFence(ctx, tx, existing)
			if err != nil {
				return err
			}
			if cleared {
				// A replay of the original idempotency key never reaches this
				// branch. If that command already has an outbox row at this
				// version, bump so the grant sync has its own identity.
				var version, binding decstr.U64
				var deployment, peerID string
				if err = tx.QueryRow(ctx, `SELECT resource_version::text,deployment_id,peer_id FROM member_devices WHERE id=$1`, existing).Scan(&version, &deployment, &peerID); err != nil {
					return err
				}
				if version == versionBefore {
					if err = tx.QueryRow(ctx, `UPDATE member_devices SET resource_version=resource_version+1 WHERE id=$1 RETURNING resource_version::text,deployment_id,peer_id`, existing).Scan(&version, &deployment, &peerID); err != nil {
						return err
					}
					if err = tx.QueryRow(ctx, `SELECT coalesce(max(binding_revision),0)::text FROM device_bindings WHERE device_id=$1`, existing).Scan(&binding); err != nil {
						return err
					}
					if err = enqueue(ctx, tx, "device.authorized", Event{MemberID: member, DeviceID: existing, DeviceVersion: version, EntitlementRevision: projection.Revision, DeploymentID: deployment, PeerID: peerID, BindingRevision: binding, OperationID: &op}); err != nil {
						return err
					}
				}
			}
			result = Change{DeviceID: existing, MemberID: member, Revision: projection.Revision, OperationID: &op, Replayed: true}
			return entitlement.Complete(ctx, tx, record, api.ResourceTypeMemberDevice, existing, &op, 202)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var count int
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM member_devices WHERE member_id=$1 AND status='authorized'`, member).Scan(&count); err != nil {
			return err
		}
		if count >= projection.DeviceLimit {
			return ErrLimit
		}
		device, err := uuid.NewV7()
		if err != nil {
			return err
		}
		binding, err := uuid.NewV7()
		if err != nil {
			return err
		}
		now := s.Entitlements.Time()
		_, err = tx.Exec(ctx, `INSERT INTO member_devices(id,member_id,deployment_id,peer_id,name,status,authorized_at,platform,last_seen_at) VALUES($1,$2,$3,$4,$5,'authorized',$6,$7,$6)`, device, member, p.DeploymentID, p.ID, p.Name, now, p.Platform)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO device_bindings(id,device_id,member_id,overlay_scope,overlay_ip,binding_revision,valid_from,valid_until,peer_ref) VALUES($1,$2,$3,$4,$5::inet,1,$6,$8,$7)`, binding, device, member, p.OverlayScope, p.OverlayIP.String(), now, p.ID, projection.EffectiveServiceEnd)
		if err != nil {
			return err
		}
		opActor := entitlement.Actor{ID: member, Role: string(api.AuditEventActorTypeMember), RequestID: c.Actor.RequestID}
		op, err := entitlement.Operation(ctx, tx, opActor, api.OperationKindMemberDeviceAuthorize, api.ResourceTypeMemberDevice, device, 1)
		if err != nil {
			return err
		}
		evt := Event{MemberID: member, DeviceID: device, DeviceVersion: 1, EntitlementRevision: projection.Revision, DeploymentID: p.DeploymentID, PeerID: p.ID, BindingRevision: 1, OperationID: &op}
		if err = enqueue(ctx, tx, "device.authorized", evt); err != nil {
			return err
		}
		if err = entitlement.Audit(ctx, tx, c.Actor, "device.authorize", api.ResourceTypeMemberDevice, device, nil, map[string]any{"member_id": member, "status": "authorized"}, &op); err != nil {
			return err
		}
		result = Change{DeviceID: device, MemberID: member, OperationID: &op, Revision: projection.Revision}
		return entitlement.Complete(ctx, tx, record, api.ResourceTypeMemberDevice, device, &op, 202)
	}
	if !discovery {
		err := c.InTx(ctx, s.Pool, authorize)
		return result, err
	}

	// Keep the decision lock through rollback of the authorization savepoint.
	// A later poll must not admit the peer before this denial is durable.
	err := db.InTx(ctx, s.Pool, db.TxOptions{}, func(tx pgx.Tx) error {
		result = Change{}
		key := "peer:" + p.ID
		if err := lockDiscoveryDecisions(ctx, tx, p.DeploymentID, key); err != nil {
			return err
		}
		decisionErr := pgx.BeginFunc(ctx, tx, authorize)
		if decisionErr == nil {
			return relaxDiscoveryDecision(ctx, tx, p.DeploymentID, key)
		}
		reason := denialReason(decisionErr)
		if reason == "" {
			return decisionErr
		}
		auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := recordDenialTx(auditCtx, tx, c, p, result.MemberID, reason, true); err != nil {
			return err
		}
		// Discovery owns this transaction. Commit the denial within the same
		// detached budget, then return the non-nil decision so InTx does not
		// try to commit with the worker context. Its deferred rollback is safe.
		if err := tx.Commit(auditCtx); err != nil {
			return err
		}
		return decisionErr
	})
	return result, err
}

// observedAuthorizedSQL is the read-back used for DeviceStatus. It is not the fence.
const observedAuthorizedSQL = `coalesce((SELECT o.observed_authorized AND o.observed_version=member_devices.resource_version AND o.observed_entitlement_revision=e.revision AND e.valid_from<=clock_timestamp() AND e.effective_service_end>clock_timestamp() AND NOT e.admin_suspended FROM device_authorization_observations o JOIN entitlements e ON e.member_id=member_devices.member_id WHERE o.device_id=member_devices.id),false)`

const deviceColumns = `id,member_id,name,platform,status,authorized_at,coalesce(revoked_at,closed_at),last_seen_at,created_at,resource_version::text,` + observedAuthorizedSQL + `,EXISTS(SELECT 1 FROM device_authorization_fences f WHERE f.device_id=member_devices.id),(SELECT f.fenced_at FROM device_authorization_fences f WHERE f.device_id=member_devices.id)`

func scan(row pgx.Row, admin bool) (Device, error) {
	var d Device
	dest := []any{&d.ID, &d.MemberID, &d.Name, &d.Platform, &d.Status, &d.AuthorizedAt, &d.RevokedAt, &d.LastSeenAt, &d.CreatedAt, &d.Version, &d.ObservedAuthorized, &d.AuthorizationUnconfirmed, &d.FencedAt}
	var end *time.Time
	var node *uuid.UUID
	if admin {
		dest = append(dest, &d.MemberDisplayName, &end, &node, &d.LastPeerConnectedAt)
	}
	err := row.Scan(dest...)
	if d.LastPeerConnectedAt != nil {
		utc := d.LastPeerConnectedAt.UTC()
		d.LastPeerConnectedAt = &utc
	}
	if end != nil && node != nil {
		d.LastTraffic = &Traffic{NodeID: *node, IntervalEnd: end.UTC()}
	}
	if d.Status == "closed" {
		d.Status = "revoked"
	}
	return d, db.MapError(err)
}
func (s *Service) Get(ctx context.Context, actor entitlement.Actor, id uuid.UUID) (Device, error) {
	if actor.ID == uuid.Nil || actor.Role != "member" && actor.Role != "admin" {
		return Device{}, db.ErrNotFound
	}
	return scan(s.Pool.QueryRow(ctx, `SELECT `+deviceColumns+` FROM member_devices WHERE id=$1 AND ($2='admin' OR member_id=$3)`, id, actor.Role, actor.ID), false)
}

type Page struct {
	Items                        []Device
	NextCursor                   string
	AuthorizedCount, DeviceLimit int
}

// Both queries fetch one extra row. Close the result before the member
// count query can ask the pool for a connection.
func collectPage(rows pgx.Rows, limit int, admin bool, cursor func(Device) string) (Page, error) {
	defer rows.Close()
	page := Page{Items: []Device{}}
	for rows.Next() {
		d, err := scan(rows, admin)
		if err != nil {
			return page, err
		}
		if len(page.Items) == limit {
			page.NextCursor = cursor(page.Items[limit-1])
			continue
		}
		page.Items = append(page.Items, d)
	}
	return page, rows.Err()
}

func (s *Service) List(ctx context.Context, actor entitlement.Actor, member uuid.UUID, cursor string, limit int) (Page, error) {
	out := Page{Items: []Device{}}
	if err := actor.Own(member); err != nil {
		return out, err
	}
	if limit == 0 {
		limit = 50
	}
	if limit < 1 || limit > 100 {
		return out, entitlement.ErrInvalid
	}
	after := uuid.Nil
	if cursor != "" {
		raw, e := base64.RawURLEncoding.DecodeString(cursor)
		if e != nil || len(raw) != 16 {
			return out, entitlement.ErrInvalid
		}
		copy(after[:], raw)
	}
	rows, err := s.Pool.Query(ctx, `SELECT `+deviceColumns+` FROM member_devices WHERE member_id=$1 AND id>$2 ORDER BY id LIMIT $3`, member, after, limit+1)
	if err != nil {
		return out, err
	}
	out, err = collectPage(rows, limit, false, func(last Device) string {
		return base64.RawURLEncoding.EncodeToString(last.ID[:])
	})
	if err != nil {
		return out, err
	}
	err = s.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM member_devices WHERE member_id=$1 AND status='authorized'),coalesce((SELECT device_limit FROM entitlements WHERE member_id=$1),0)`, member).Scan(&out.AuthorizedCount, &out.DeviceLimit)
	return out, err
}
func (s *Service) RevokeDevice(ctx context.Context, c entitlement.Command, id uuid.UUID) (Change, error) {
	result := Change{DeviceID: id}
	d, err := s.Get(ctx, c.Actor, id)
	if err != nil {
		return result, err
	}
	err = c.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		record, err := c.Begin(ctx, tx, "DELETE", "/member/devices/"+id.String(), map[string]any{})
		if err != nil {
			return err
		}
		if !record.New {
			result.OperationID = record.OperationID
			result.Replayed = true
			return nil
		}
		projection, err := s.Entitlements.Recompute(ctx, tx, d.MemberID)
		if err != nil {
			return err
		}
		var deployment, peer, status string
		var version decstr.U64
		err = tx.QueryRow(ctx, `SELECT deployment_id,peer_id,status,resource_version::text FROM member_devices WHERE id=$1 AND member_id=$2 FOR UPDATE`, id, d.MemberID).Scan(&deployment, &peer, &status, &version)
		if err != nil {
			return db.MapError(err)
		}
		if status == "revoked" || status == "closed" {
			result.Replayed = true
			if err = deleteAuthorizationFence(ctx, tx, id); err != nil {
				return err
			}
			op, err := s.targetOperation(ctx, tx, c.Actor, id, d.MemberID, api.OperationKindMemberDeviceRevoke, "device.revoked", projection.Revision)
			if err != nil {
				return err
			}
			result.OperationID = &op
			return entitlement.Complete(ctx, tx, record, api.ResourceTypeMemberDevice, id, &op, 202)
		}
		now := s.Entitlements.Time()
		_, err = tx.Exec(ctx, `UPDATE member_devices SET status='revoked',revoked_at=$2,resource_version=resource_version+1 WHERE id=$1`, id, now)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE device_bindings SET valid_until=greatest(valid_from+interval '1 microsecond',$2) WHERE device_id=$1 AND valid_until>$2`, id, now)
		if err != nil {
			return err
		}
		version, err = version.Add(1)
		if err != nil {
			return err
		}
		op, err := entitlement.Operation(ctx, tx, entitlement.Actor{ID: d.MemberID, Role: string(api.AuditEventActorTypeMember), RequestID: c.Actor.RequestID}, api.OperationKindMemberDeviceRevoke, api.ResourceTypeMemberDevice, id, version)
		if err != nil {
			return err
		}
		var binding decstr.U64
		if err = tx.QueryRow(ctx, `SELECT coalesce(max(binding_revision),0)::text FROM device_bindings WHERE device_id=$1`, id).Scan(&binding); err != nil {
			return err
		}
		if err = enqueue(ctx, tx, "device.revoked", Event{MemberID: d.MemberID, DeviceID: id, DeviceVersion: version, EntitlementRevision: projection.Revision, DeploymentID: deployment, PeerID: peer, BindingRevision: binding, OperationID: &op}); err != nil {
			return err
		}
		if err = entitlement.Audit(ctx, tx, c.Actor, "device.revoke", api.ResourceTypeMemberDevice, id, map[string]any{"status": status}, map[string]any{"status": "revoked"}, &op); err != nil {
			return err
		}
		// D-077: revocation clears the fence in the same transaction. Quota withdrawal does not.
		if err = deleteAuthorizationFence(ctx, tx, id); err != nil {
			return err
		}
		result.MemberID = d.MemberID
		result.OperationID = &op
		result.Revision = projection.Revision
		return entitlement.Complete(ctx, tx, record, api.ResourceTypeMemberDevice, id, &op, 202)
	})
	return result, err
}

// D-029 / review finding 15: device operations belong to the member; admins can read them too.
// A new key for an achieved state returns its original operation. Legacy rows
// without one enqueue a fresh read-back reconciliation, never an empty 202.
func (s *Service) targetOperation(ctx context.Context, tx pgx.Tx, actor entitlement.Actor, device, member uuid.UUID, kind api.OperationKind, event string, revision decstr.U64) (uuid.UUID, error) {
	if !kind.Valid() {
		return uuid.Nil, entitlement.ErrInvalid
	}
	var op uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM operations WHERE resource_type=$1 AND resource_id=$2 AND kind=$3 AND principal=$4 AND desired_generation=(SELECT resource_version FROM member_devices WHERE id=$2) ORDER BY created_at DESC,id DESC LIMIT 1`, api.ResourceTypeMemberDevice, device, kind, string(api.AuditEventActorTypeMember)+":"+member.String()).Scan(&op)
	if err == nil {
		return op, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, err
	}
	var version, binding decstr.U64
	var deployment, peer string
	if err = tx.QueryRow(ctx, `UPDATE member_devices SET resource_version=resource_version+1 WHERE id=$1 RETURNING resource_version::text,deployment_id,peer_id`, device).Scan(&version, &deployment, &peer); err != nil {
		return uuid.Nil, err
	}
	if err = tx.QueryRow(ctx, `SELECT coalesce(max(binding_revision),0)::text FROM device_bindings WHERE device_id=$1`, device).Scan(&binding); err != nil {
		return uuid.Nil, err
	}
	op, err = entitlement.Operation(ctx, tx, entitlement.Actor{ID: member, Role: string(api.AuditEventActorTypeMember), RequestID: actor.RequestID}, kind, api.ResourceTypeMemberDevice, device, version)
	if err != nil {
		return uuid.Nil, err
	}
	err = enqueue(ctx, tx, event, Event{MemberID: member, DeviceID: device, DeviceVersion: version, EntitlementRevision: revision, DeploymentID: deployment, PeerID: peer, BindingRevision: binding, OperationID: &op})
	return op, err
}
