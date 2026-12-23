package netbird

import (
	"context"
	"net/http"
	"strings"
	"time"
)

const paidGroupPrefix = "fvpn-paid-"

// IsPaidGroupName reports whether name is in the adapters' reserved paid-group
// namespace: the prefix followed by the 24-character stable suffix. Only such
// groups carry an entitlement (§12.2).
func IsPaidGroupName(name string) bool {
	return len(name) == len(paidGroupPrefix)+24 && strings.HasPrefix(name, paidGroupPrefix)
}

// InventoryGroup names one group a peer belongs to.
type InventoryGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// InventoryPeer is one NetBird peer as the post-restore peer inventory reads it
// (restore drill §5.2). CreatedAt and LastLogin are zero when NetBird omits them
// or sends a value that is not an RFC 3339 time.
type InventoryPeer struct {
	ID        string
	Name      string
	UserID    string
	IP        string
	Ephemeral bool
	CreatedAt time.Time
	LastLogin time.Time
	Groups    []InventoryGroup
}

// InventoryRoute is one NetBird route. PeerGroups is set for a route served
// through peer groups instead of one peer; the adapters never create those.
type InventoryRoute struct {
	Route
	PeerGroups []string `json:"peer_groups"`
}

// Inventory is every peer and route of the NetBird account, read in two GETs.
type Inventory struct {
	ObservedAt time.Time
	Peers      []InventoryPeer
	Routes     []InventoryRoute
}

// ReadRoutes reads only the account's routes. A null response or a route
// without an ID cannot confirm absence during revocation.
func (c *Client) ReadRoutes(ctx context.Context) ([]InventoryRoute, error) {
	var routes []InventoryRoute
	if err := c.call(ctx, http.MethodGet, endpoint("routes", ""), nil, &routes); err != nil {
		return nil, err
	}
	if routes == nil {
		return nil, failure(Unconfirmed)
	}
	for _, route := range routes {
		if !valid(route.ID) {
			return nil, failure(Unconfirmed)
		}
	}
	return routes, nil
}

// ReadInventory lists the account's peers, with their groups and times, and its
// routes. It only reads: it takes no adapter lock and touches no binding.
func (c *Client) ReadInventory(ctx context.Context) (Inventory, error) {
	var peers []struct {
		ID        string           `json:"id"`
		Name      string           `json:"name"`
		UserID    string           `json:"user_id"`
		IP        string           `json:"ip"`
		Ephemeral bool             `json:"ephemeral"`
		CreatedAt string           `json:"created_at"`
		LastLogin string           `json:"last_login"`
		Groups    []InventoryGroup `json:"groups"`
	}
	if e := c.call(ctx, http.MethodGet, endpoint("peers", ""), nil, &peers); e != nil {
		return Inventory{}, e
	}
	var routes []InventoryRoute
	if e := c.call(ctx, http.MethodGet, endpoint("routes", ""), nil, &routes); e != nil {
		return Inventory{}, e
	}
	inv := Inventory{ObservedAt: time.Now().UTC(), Routes: routes}
	for _, p := range peers {
		if p.ID == "" {
			return Inventory{}, failure(Unconfirmed)
		}
		inv.Peers = append(inv.Peers, InventoryPeer{
			ID: p.ID, Name: p.Name, UserID: p.UserID, IP: p.IP, Ephemeral: p.Ephemeral,
			CreatedAt: parseTime(p.CreatedAt), LastLogin: parseTime(p.LastLogin), Groups: p.Groups,
		})
	}
	return inv, nil
}

// parseTime reads an RFC 3339 time. NetBird reports "never" as the zero time
// 0001-01-01T00:00:00Z, which stays zero here.
func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}
