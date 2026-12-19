package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/TED-H-com/Freedom-VPN/internal/audit"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/netbird"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/google/uuid"
)

// fleetConfigID is the fleet_config singleton that audit events name when the
// database has no record of the peer they are about.
const fleetConfigID = "00000000-0000-0000-0000-000000000001"

// Audit actions for the two changes.
const (
	actionWithdrawPaidGroups = "netbird_peer.withdraw_paid_groups"
	actionDisableRoute       = "netbird_route.disable"
)

// withdrawal is one run's requested changes.
type withdrawal struct {
	peers, routes []string
	actor         uuid.UUID
	reason        string
}

// parseWithdrawal validates the change flags. It returns nil, nil when no change
// is named, and then refuses -actor and -reason, so a read-only run stays one.
func parseWithdrawal(peers, routes []string, actor, reason string) (*withdrawal, error) {
	if len(peers) == 0 && len(routes) == 0 {
		if actor != "" || reason != "" {
			return nil, usageError{"-actor and -reason go with -withdraw-peer or -disable-route"}
		}
		return nil, nil
	}
	if actor == "" {
		return nil, usageError{"-actor is required with -withdraw-peer or -disable-route"}
	}
	id, err := uuid.Parse(actor)
	if err != nil || id == uuid.Nil {
		return nil, usageError{"-actor must be an administrator identity UUID"}
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, usageError{"-reason is required with -withdraw-peer or -disable-route"}
	}
	if len(reason) > maxReason {
		return nil, usageError{fmt.Sprintf("-reason is longer than %d bytes", maxReason)}
	}
	uniq := func(v []string) []string {
		out := slices.Clone(v)
		slices.Sort(out)
		return slices.Compact(out)
	}
	return &withdrawal{peers: uniq(peers), routes: uniq(routes), actor: id, reason: reason}, nil
}

// check refuses the run, before any change, unless every named peer is marked
// withdraw and holds a paid group and every named route is marked withdraw. A
// peer marked withdraw only for the routes it serves holds nothing to remove:
// its routes are named instead.
func (w *withdrawal) check(rep report) error {
	var problems []string
	for _, id := range w.peers {
		i := slices.IndexFunc(rep.Peers, func(p peerResult) bool { return p.PeerID == id })
		switch {
		case i < 0:
			problems = append(problems, fmt.Sprintf("peer %s is not in NetBird", id))
		case rep.Peers[i].Action != actionWithdraw:
			problems = append(problems, fmt.Sprintf("peer %s is marked %s (%s)", id, rep.Peers[i].Action, rep.Peers[i].Reason))
		case len(rep.Peers[i].PaidGroups) == 0:
			problems = append(problems, fmt.Sprintf("peer %s holds no paid group; it is marked withdraw for its routes %s, which -disable-route turns off", id, strings.Join(rep.Peers[i].Routes, ", ")))
		}
	}
	for _, id := range w.routes {
		i := slices.IndexFunc(rep.Routes, func(r routeResult) bool { return r.RouteID == id })
		switch {
		case i < 0:
			problems = append(problems, fmt.Sprintf("route %s is not in NetBird", id))
		case rep.Routes[i].Action != actionWithdraw:
			problems = append(problems, fmt.Sprintf("route %s is marked %s (%s)", id, rep.Routes[i].Action, rep.Routes[i].Reason))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("nothing was changed: %s", strings.Join(problems, "; "))
	}
	return nil
}

// withdrawnLine and disabledLine are the lines printed for each change.
type withdrawnLine struct {
	PeerID     string   `json:"peer_id"`
	PaidGroups []string `json:"paid_groups"`
}

type disabledLine struct {
	RouteID   string `json:"route_id"`
	NetworkID string `json:"network_id,omitempty"`
	PeerID    string `json:"peer_id,omitempty"`
	Changed   bool   `json:"changed"`
}

// apply makes the changes check accepted, peers first, then routes. Each change
// gets one audit event, written after NetBird confirmed it or refused it; the
// first failure stops the run.
func (w *withdrawal) apply(ctx context.Context, ch changer, rep report, enc *json.Encoder) error {
	for _, id := range w.peers {
		p := rep.Peers[slices.IndexFunc(rep.Peers, func(p peerResult) bool { return p.PeerID == id })]
		left, err := ch.WithdrawPaidGroups(ctx, id)
		after := map[string]any{"peer_id": id, "record": p.Record, "inventory_reason": p.Reason, "reason": w.reason, "paid_groups": []string{}, "withdrawn_paid_groups": orEmpty(left)}
		if err != nil {
			after["paid_groups"] = p.PaidGroups
			after["error_kind"] = errorKind(err)
		}
		if aerr := w.audit(ctx, ch, actionWithdrawPaidGroups, peerResource(p), err,
			map[string]any{"paid_groups": p.PaidGroups}, after); aerr != nil {
			return errors.Join(changeError("withdraw peer "+id, err), auditError("peer "+id, err, aerr))
		}
		if err != nil {
			return changeError("withdraw peer "+id, err)
		}
		if err := enc.Encode(map[string]withdrawnLine{"withdrawn": {PeerID: id, PaidGroups: orEmpty(left)}}); err != nil {
			return err
		}
	}
	for _, id := range w.routes {
		r := rep.Routes[slices.IndexFunc(rep.Routes, func(r routeResult) bool { return r.RouteID == id })]
		changed, err := ch.DisableRoute(ctx, id)
		after := map[string]any{"enabled": false, "route_id": id, "network_id": r.NetworkID, "network": r.Network, "peer_id": r.PeerID,
			"inventory_reason": r.Reason, "reason": w.reason, "changed": changed}
		if err != nil {
			after["enabled"] = r.Enabled
			after["error_kind"] = errorKind(err)
		}
		if aerr := w.audit(ctx, ch, actionDisableRoute, routeResource(r, rep), err,
			map[string]any{"enabled": r.Enabled}, after); aerr != nil {
			return errors.Join(changeError("disable route "+id, err), auditError("route "+id, err, aerr))
		}
		if err != nil {
			return changeError("disable route "+id, err)
		}
		if err := enc.Encode(map[string]disabledLine{"disabled": {RouteID: id, NetworkID: r.NetworkID, PeerID: r.PeerID, Changed: changed}}); err != nil {
			return err
		}
	}
	return nil
}

func (w *withdrawal) audit(ctx context.Context, ch changer, action string, resource api.ResourceRef, failed error, before, after map[string]any) error {
	result := api.AuditEventResultSucceeded
	if failed != nil {
		result = api.AuditEventResultFailed
	}
	fields := make([]string, 0, len(after))
	for k := range after {
		fields = append(fields, k)
	}
	slices.Sort(fields)
	return ch.Audit(ctx, audit.Entry{
		Actor:    audit.Actor{Type: api.AuditEventActorTypeAdmin, ID: w.actor},
		Action:   action,
		Resource: resource,
		Result:   result,
		Before:   before,
		After:    after,
		Fields:   fields,
	})
}

// changeError wraps a failed change, or returns nil for one that succeeded.
// afterStop says, once a change has failed or been left without its audit
// event, what is done, what was not tried and how to see where each peer and
// route stands. A run again with the same flags is refused whole once any
// peer it names has left every paid group or any route it names is off, so it
// never repeats a finished change.
const afterStop = "changes printed above this line are done and audited, and the changes after this one were not tried; " + seeReport

// changeError says which change failed and what that leaves.
func changeError(what string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w; %s", what, err, afterStop)
}

// auditFailure is a failed audit write said in words; it wraps the write's
// own error.
type auditFailure struct {
	text string
	err  error
}

func (e auditFailure) Error() string { return e.text }
func (e auditFailure) Unwrap() error { return e.err }

// auditError says that the audit write for the change to what failed, and
// what that leaves: after a change that was made, that the change is done in
// NetBird but has no audit event, or may or may not have one when the
// database connection broke during the write, and what afterStop says; after
// a change that failed, that the failure's own event is missing. A failed
// database statement is put in words here (db.StatementWordsIn), so a run that
// stops on both a failed change and its audit write says both in words.
func auditError(what string, failed, aerr error) error {
	written := "was not written"
	if db.Unsure(aerr) {
		written = "may or may not have been written"
	}
	text := "write audit event for " + what + ": " + db.StatementWordsIn(aerr.Error(), aerr, role)
	if failed != nil {
		text += "; the audit event of this failed change " + written
	} else {
		text += "; the change is done in NetBird, but its audit event " + written + "; " + afterStop
	}
	return auditFailure{text: text, err: aerr}
}

func errorKind(err error) string {
	var e *netbird.Error
	if errors.As(err, &e) {
		return string(e.Kind)
	}
	return "error"
}

func orEmpty(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// peerResource names the device or node record the peer belongs to, or the
// fleet_config singleton for a peer the database has no record of.
func peerResource(p peerResult) api.ResourceRef {
	if id, err := uuid.Parse(p.DeviceID); err == nil && p.Record == "device" {
		return api.ResourceRef{Type: api.ResourceTypeMemberDevice, Id: id}
	}
	if id, err := uuid.Parse(p.NodeID); err == nil && p.Record == "node" {
		return api.ResourceRef{Type: api.ResourceTypeNode, Id: id}
	}
	return api.ResourceRef{Type: api.ResourceTypeFleetConfig, Id: uuid.MustParse(fleetConfigID)}
}

// routeResource names the node whose peer serves the route, when the database
// records that peer as a node, and the fleet_config singleton otherwise.
func routeResource(r routeResult, rep report) api.ResourceRef {
	if i := slices.IndexFunc(rep.Peers, func(p peerResult) bool { return r.PeerID != "" && p.PeerID == r.PeerID }); i >= 0 {
		if id, err := uuid.Parse(rep.Peers[i].NodeID); err == nil && rep.Peers[i].Record == "node" {
			return api.ResourceRef{Type: api.ResourceTypeNode, Id: id}
		}
	}
	return api.ResourceRef{Type: api.ResourceTypeFleetConfig, Id: uuid.MustParse(fleetConfigID)}
}
