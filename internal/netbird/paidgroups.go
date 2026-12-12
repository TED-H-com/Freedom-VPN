package netbird

import (
	"context"
	"slices"
	"strings"
)

// BindingLister is the optional read the bootstrap command needs: every binding
// of one kind for a deployment. Stores that cannot list return Invalid from
// KnownPaidGroups.
type BindingLister interface {
	List(ctx context.Context, deployment, kind string) ([]Binding, error)
}

// KnownPaidGroups returns the NetBird IDs of the paid groups this deployment's
// adapters created and read back, sorted. BootstrapAccess distributes DNS to
// exactly these groups, so a plan published later is picked up by running the
// bootstrap again (§12.2).
func (c *Client) KnownPaidGroups(ctx context.Context) ([]string, error) {
	lister, ok := c.store.(BindingLister)
	if !ok {
		return nil, failure(Invalid)
	}
	unlock, e := c.lock(ctx)
	if e != nil {
		return nil, e
	}
	defer unlock()
	bindings, e := lister.List(ctx, c.deployment, "groups")
	if e != nil {
		return nil, e
	}
	var groups []string
	for _, b := range bindings {
		// An empty observation marks a write the adapter has not read back yet.
		if strings.HasPrefix(b.InternalID, "paid:") && b.ExternalID != "" && !b.LastObservedAt.IsZero() {
			groups = append(groups, b.ExternalID)
		}
	}
	slices.Sort(groups)
	return slices.Compact(groups), nil
}

// List implements BindingLister for tests and single-process tools.
func (s *MemoryBindingStore) List(ctx context.Context, deployment, kind string) ([]Binding, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Binding
	for _, b := range s.bindings {
		if b.DeploymentID == deployment && b.Kind == kind {
			out = append(out, b)
		}
	}
	return out, nil
}
