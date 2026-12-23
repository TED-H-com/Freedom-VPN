package netbird

import (
	"context"
	"encoding/json"
	"net/http"
)

// CheckAccess reads the account's group list once with the configured token,
// so a start check can show that netbird_url answers, that this host trusts its
// certificate and that NetBird accepts the token, before the first real call
// needs them. It only reads: it takes no adapter lock, touches no binding and
// keeps nothing it read. Its errors are the adapter's own, which Words says in
// words.
func (c *Client) CheckAccess(ctx context.Context) error {
	var groups []json.RawMessage
	return c.call(ctx, http.MethodGet, endpoint("groups", ""), nil, &groups)
}
