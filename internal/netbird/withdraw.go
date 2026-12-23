package netbird

import (
	"context"
	"slices"
)

// WithdrawPaidGroups removes one peer from every paid group it belongs to and
// returns the names of the groups it was in, sorted. It is the post-restore
// withdrawal for a peer the restored database does not explain (restore drill
// §5.2): it takes the adapter lock, reads the groups afresh, and removes the
// peer through the same read-back path a device revocation uses, so each
// changed group is confirmed by a GET and its binding, when it has one, is
// refreshed. It never adds a peer to a group, touches no other group and leaves
// the peer itself in place. A peer in no paid group returns nil and writes
// nothing.
func (c *Client) WithdrawPaidGroups(ctx context.Context, peer string) ([]string, error) {
	if !valid(peer) {
		return nil, failure(Invalid)
	}
	unlock, e := c.lock(ctx)
	if e != nil {
		return nil, e
	}
	defer unlock()
	all, e := c.list(ctx, "groups")
	if e != nil {
		return nil, e
	}
	var held []string
	for _, g := range all {
		if name := stringField(g, "name"); IsPaidGroupName(name) && slices.Contains(ids(g["peers"]), peer) {
			held = append(held, name)
		}
	}
	if len(held) == 0 {
		return nil, nil
	}
	if e = c.authorize(ctx, peer, nil); e != nil {
		return nil, e
	}
	slices.Sort(held)
	return slices.Compact(held), nil
}

// WithdrawRevokedRoute removes only the route observed by the revocation
// worker. Check the binding, stable name and owner again under the deployment
// lock. An empty routeID means the worker observed absence.
func (c *Client) WithdrawRevokedRoute(ctx context.Context, exitID, routeID, peerID string) error {
	if !valid(exitID) {
		return failure(Invalid)
	}
	unlock, err := c.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	route, err := c.locate(ctx, "routes", exitID, stableName("exit", exitID))
	if err != nil {
		return err
	}
	if route != nil {
		if !valid(routeID) || stringField(route, "id") != routeID || stringField(route, "peer") != peerID {
			return failure(Conflict)
		}
		if err = c.remove(ctx, "routes", routeID); err != nil {
			return err
		}
	}
	return c.store.Delete(ctx, c.deployment, "routes", exitID)
}

// DisableRoute turns one route off and confirms the change by a GET. It keeps
// every other field of the route, and the route's binding, as they are, so an
// exit the database publishes again later is re-enabled by PublishExit. It
// reports whether it wrote anything: a route that is already disabled is left
// alone. A route NetBird does not have is NotFound.
func (c *Client) DisableRoute(ctx context.Context, routeID string) (bool, error) {
	if !valid(routeID) {
		return false, failure(Invalid)
	}
	unlock, e := c.lock(ctx)
	if e != nil {
		return false, e
	}
	defer unlock()
	current, e := c.get(ctx, "routes", routeID)
	if e != nil {
		return false, e
	}
	if enabled, _ := current["enabled"].(bool); !enabled {
		return false, nil
	}
	want := projection("routes", current)
	want["enabled"] = false
	wh, e := hash(want)
	if e != nil {
		return false, e
	}
	if e = c.call(ctx, "PUT", endpoint("routes", routeID), routeRequest(want), &object{}); e != nil {
		return false, e
	}
	read, e := c.get(ctx, "routes", routeID)
	if e != nil {
		return false, e
	}
	oh, e := hash(projection("routes", read))
	if e != nil {
		return false, e
	}
	if oh != wh {
		return false, failure(Unconfirmed)
	}
	return true, nil
}

// routeRequest is a route's request body from its projection. NetBird takes
// either one routing peer or peer groups, and either a network or domains, so
// the empty member of each pair is left out rather than sent empty.
func routeRequest(p object) object {
	r := object{}
	for k, v := range p {
		r[k] = v
	}
	for _, k := range []string{"peer", "network"} {
		if s, _ := r[k].(string); s == "" {
			delete(r, k)
		}
	}
	for _, k := range []string{"peer_groups", "domains"} {
		if len(ids(r[k])) == 0 {
			delete(r, k)
		}
	}
	return r
}
