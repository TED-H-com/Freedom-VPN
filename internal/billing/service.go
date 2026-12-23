package billing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/entitlement"
	"github.com/TED-H-com/Freedom-VPN/pkg/canonjson"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Service struct {
	Pool         *pgxpool.Pool
	Provider     Provider
	Vault        *Vault
	Entitlements *entitlement.Store
	Config       Config
}

func NewService(pool *pgxpool.Pool, provider Provider, vault *Vault, engine *entitlement.Store, config Config) (*Service, error) {
	if pool == nil || provider == nil || !validExternal(provider.Name()) || vault == nil || engine == nil || (config.FullRefundPolicy != RevokeRefundedPeriod && config.FullRefundPolicy != KeepRefundedPeriod) || config.LeaseDuration < time.Second || config.LeaseDuration > 10*time.Minute || config.MaxWebhookBytes < 1024 || config.MaxWebhookBytes > 4<<20 {
		return nil, ErrPayload
	}
	if err := ValidateReturnURLs(config.ReturnURLs); err != nil {
		return nil, err
	}
	config.ReturnURLs = slices.Clone(config.ReturnURLs)
	return &Service{Pool: pool, Provider: provider, Vault: vault, Entitlements: engine, Config: config}, nil
}

// ValidateReturnURLs checks the exact URLs allowed for checkout and portal
// sessions (§16.2) before startup or any provider call.
func ValidateReturnURLs(urls []string) error {
	if len(urls) < 1 || len(urls) > MaxOfferedReturnURLs {
		return ErrReturnURL
	}
	for _, raw := range urls {
		u, e := url.Parse(raw)
		// The request schemas require the literal prefix. url.Parse folds case.
		if e != nil || !strings.HasPrefix(raw, "https://") || u.Host == "" || u.User != nil || u.Fragment != "" || len(raw) > 2048 {
			return ErrReturnURL
		}
	}
	return nil
}

type IngestResult struct {
	ID        uuid.UUID
	Duplicate bool
}

// Ingest returns success only after the authenticated, minimized payload is
// encrypted and durably committed. Map ErrSignature to contract 401 WEBHOOK_SIGNATURE_INVALID in pkg/apierr at the HTTP boundary.
func (s *Service) Ingest(ctx context.Context, raw []byte, signature string) (IngestResult, error) {
	var out IngestResult
	if len(raw) == 0 || len(raw) > s.Config.MaxWebhookBytes {
		return out, ErrPayload
	}
	if err := s.Provider.VerifyWebhook(raw, signature, s.Entitlements.Time()); err != nil {
		return out, ErrSignature
	}

	// Signature verification precedes minimization. Standard Stripe charge
	// notifications include card metadata without expansion; remove it before
	// encrypted persistence while retaining the digest of authenticated bytes.
	minimized, err := minimizePayload(raw)
	if err != nil {
		return out, err
	}
	event, err := s.Provider.ParseEvent(raw)
	if err != nil {
		return out, err
	}
	if !validExternal(event.ID) || !validExternal(event.Type) {
		return out, ErrPayload
	}
	if !event.Routed {
		// Billing acknowledges an event it does not route without reading the
		// event's object, so it keeps only the members that identify the event.
		// They come from the signed bytes, whose member order the minimized
		// copy may not keep.
		if minimized, err = eventIdentity(raw); err != nil {
			return out, err
		}
	}
	return s.insertInbox(ctx, event, minimized, raw)
}

// eventIdentity returns the payload's top-level members that identify the
// event, in their original order: id, object, type and api_version when their
// value is a string, livemode when it is true or false, and created when it is
// a number, with names compared as nameIn compares them. A member of another
// name or value is dropped, so no object or array is kept. Keeping the order
// keeps the member the decoder reads when a name repeats in another case. The
// provider parses an event it does not route from these members alone.
func eventIdentity(payload []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(payload))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, ErrPayload
	}
	var out bytes.Buffer
	out.WriteByte('{')
	for dec.More() {
		key, err := dec.Token()
		name, ok := key.(string)
		if err != nil || !ok {
			return nil, ErrPayload
		}
		var value json.RawMessage
		if err = dec.Decode(&value); err != nil {
			return nil, ErrPayload
		}
		if !identityMember(name, value) {
			continue
		}
		encoded, err := json.Marshal(name)
		if err != nil {
			return nil, ErrPayload
		}
		if out.Len() > 1 {
			out.WriteByte(',')
		}
		out.Write(encoded)
		out.WriteByte(':')
		out.Write(value)
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

// identityMember reports whether eventIdentity keeps a member with this name
// and value.
func identityMember(name string, value json.RawMessage) bool {
	if len(value) == 0 {
		return false
	}
	switch {
	case nameIn(name, "id", "object", "type", "api_version"):
		return value[0] == '"'
	case nameIn(name, "livemode"):
		return string(value) == "true" || string(value) == "false"
	case nameIn(name, "created"):
		return value[0] == '-' || ('0' <= value[0] && value[0] <= '9')
	}
	return false
}

// minimizePayload retains the exact bytes if no sensitive fields occur. Card
// metadata is removed; unexpected credentials or full card inputs are rejected.
// A payload must be one JSON value whose objects never repeat a member name:
// the decoder keeps only the last of repeated members, so the scrub would not
// see card data in an earlier copy that the retained bytes still hold.
func minimizePayload(raw []byte) ([]byte, error) {
	var value any
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	if dec.Decode(&value) != nil || !singleValueUniqueMembers(raw) {
		return nil, ErrPayload
	}
	changed := false
	var scrub func(any) (any, error)
	scrub = func(v any) (any, error) {
		switch x := v.(type) {
		case map[string]any:
			for k, v := range x {
				if v != nil && nameIn(k, "card_number", "cvc", "cvv", "pan", "webhook_secret", "api_key", "authorization") {
					return nil, ErrPayload
				}
				child, err := scrub(v)
				if err != nil {
					return nil, err
				}
				x[k] = child
				if nameIn(k, "card", "payment_method_details", "last4", "fingerprint") {
					if card, ok := v.(map[string]any); ok && memberFold(card, "number") {
						return nil, ErrPayload
					}
					delete(x, k)
					changed = true
				}
			}
			if cardObject(x) {
				if memberFold(x, "number") {
					return nil, ErrPayload
				}
				changed = true
				return nil, nil
			}
		case []any:
			for i, v := range x {
				child, err := scrub(v)
				if err != nil {
					return nil, err
				}
				x[i] = child
			}
		}
		return v, nil
	}
	scrubbed, err := scrub(value)
	if err != nil {
		return nil, err
	}
	if scrubbed == nil {
		// The payload was itself a card object (or null): nothing is left to keep.
		return nil, ErrPayload
	}
	if !changed {
		return raw, nil
	}
	minimized, err := json.Marshal(scrubbed)
	if err != nil {
		return nil, ErrPayload
	}
	return minimized, nil
}

// nameIn reports whether the member name equals one of names under
// strings.EqualFold, the comparison Go's JSON decoder uses to match member
// names to struct fields. Unicode folding makes "laſt4" (with a long s) the
// same name as "last4", which a lower-case comparison would miss.
func nameIn(name string, names ...string) bool {
	for _, n := range names {
		if strings.EqualFold(name, n) {
			return true
		}
	}
	return false
}

// memberFold reports whether m has a non-null member named name, compared as
// nameIn compares names.
func memberFold(m map[string]any, name string) bool {
	for k, v := range m {
		if v != nil && nameIn(k, name) {
			return true
		}
	}
	return false
}

// cardObject reports whether m is a Stripe card object: a member named
// "object", compared as nameIn compares names, whose value is "card" in any case.
func cardObject(m map[string]any) bool {
	for k, v := range m {
		if s, ok := v.(string); ok && strings.EqualFold(s, "card") && nameIn(k, "object") {
			return true
		}
	}
	return false
}

// singleValueUniqueMembers reports whether raw holds exactly one JSON value
// and no object in it names a member twice. Callers decode raw first, which
// bounds its nesting depth.
func singleValueUniqueMembers(raw []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	var value func() bool
	value = func() bool {
		tok, err := dec.Token()
		if err != nil {
			return false
		}
		switch tok {
		case json.Delim('{'):
			seen := map[string]bool{}
			for dec.More() {
				key, err := dec.Token()
				name, ok := key.(string)
				if err != nil || !ok || seen[name] {
					return false
				}
				seen[name] = true
				if !value() {
					return false
				}
			}
		case json.Delim('['):
			for dec.More() {
				if !value() {
					return false
				}
			}
		default:
			return true
		}
		_, err = dec.Token()
		return err == nil
	}
	if !value() {
		return false
	}
	_, err := dec.Token()
	return err == io.EOF
}

func (s *Service) insertInbox(ctx context.Context, event Event, raw, digestSource []byte) (IngestResult, error) {
	out := IngestResult{}
	id, err := uuid.NewV7()
	if err != nil {
		return out, err
	}
	hash, err := payloadHash(digestSource)
	if err != nil {
		return out, ErrPayload
	}
	encrypted, err := s.Vault.Seal(raw, aad(s.Provider.Name(), event.ID))
	if err != nil {
		return out, err
	}
	err = db.InTx(ctx, s.Pool, db.TxOptions{}, func(tx pgx.Tx) error {
		err = tx.QueryRow(ctx, `INSERT INTO inbox_events(id,source,external_event_id,payload_hash,encrypted_payload,subscription_ref,event_type) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(source,external_event_id) DO NOTHING RETURNING id`, id, s.Provider.Name(), event.ID, hash, encrypted, event.SubscriptionID, event.Type).Scan(&out.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			out.Duplicate = true
			err = tx.QueryRow(ctx, `SELECT id FROM inbox_events WHERE source=$1 AND external_event_id=$2 AND payload_hash=$3`, s.Provider.Name(), event.ID, hash).Scan(&out.ID)
			if errors.Is(err, pgx.ErrNoRows) {
				return db.ErrIdempotencyConflict
			}
		}
		if err != nil {
			return err
		}
		if out.Duplicate {
			return nil
		}
		payload, err := canonjson.Marshal(map[string]any{"inbox_id": out.ID})
		if err != nil {
			return err
		}
		return db.EnqueueOutbox(ctx, tx, db.OutboxEvent{AggregateID: out.ID, AggregateType: "billing_inbox", AggregateVersion: "1", EventType: "billing.inbox_received", SchemaVersion: 1, Payload: payload})
	})
	return out, err
}

// BindSubscription is used only with provider-fetched current state. A new
// subscription must name a central checkout intent in server-owned metadata.
func (s *Service) bindSubscription(ctx context.Context, sub Subscription) (uuid.UUID, error) {
	var id uuid.UUID
	err := s.Pool.QueryRow(ctx, `SELECT id FROM subscriptions WHERE provider=$1 AND external_subscription_id=$2`, s.Provider.Name(), sub.ID).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, err
	}
	if sub.CheckoutID == uuid.Nil || !validExternal(sub.ID) || !validExternal(sub.CustomerID) {
		return id, ErrAnomaly
	}
	err = db.InTx(ctx, s.Pool, db.TxOptions{}, func(tx pgx.Tx) error {
		var member, plan uuid.UUID
		var price string
		err := tx.QueryRow(ctx, `SELECT s.member_id,s.plan_revision_id,p.provider_price_ref FROM billing_sessions s JOIN plan_revisions p ON p.id=s.plan_revision_id WHERE s.id=$1 AND s.provider=$2 AND s.kind='checkout'`, sub.CheckoutID, s.Provider.Name()).Scan(&member, &plan, &price)
		if err != nil {
			return ErrAnomaly
		}
		if price != sub.PriceID {
			return ErrAnomaly
		}
		var status string
		if err = tx.QueryRow(ctx, `SELECT status FROM members WHERE id=$1 FOR UPDATE`, member).Scan(&status); err != nil {
			return err
		}
		if status == "closed" {
			return ErrAnomaly
		}
		// The same condition as subscriptions_primary_active_key, under the
		// member lock above, so a second paid subscription is refused by name
		// rather than by the index. This subscription itself is excluded: a
		// concurrent delivery for it may have bound it since the lookup above.
		var other bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM subscriptions WHERE member_id=$1 AND is_primary AND is_active AND NOT (provider=$2 AND external_subscription_id=$3))`, member, s.Provider.Name(), sub.ID).Scan(&other); err != nil {
			return err
		}
		if other {
			return ErrSecondSubscription
		}
		customerID, err := uuid.NewV7()
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO billing_customers(id,member_id,provider,external_customer_id) VALUES($1,$2,$3,$4) ON CONFLICT(member_id,provider) DO NOTHING`, customerID, member, s.Provider.Name(), sub.CustomerID)
		if err != nil {
			return err
		}
		var customer string
		if err = tx.QueryRow(ctx, `SELECT external_customer_id FROM billing_customers WHERE member_id=$1 AND provider=$2`, member, s.Provider.Name()).Scan(&customer); err != nil {
			return err
		}
		if customer != sub.CustomerID {
			return ErrAnomaly
		}
		id, err = uuid.NewV7()
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO subscriptions(id,member_id,provider,external_subscription_id,external_customer_id,plan_revision_id,provider_status,is_active) VALUES($1,$2,$3,$4,$5,$6,$7,true) ON CONFLICT(provider,external_subscription_id) DO NOTHING`, id, member, s.Provider.Name(), sub.ID, sub.CustomerID, plan, sub.Status)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT id FROM subscriptions WHERE provider=$1 AND external_subscription_id=$2`, s.Provider.Name(), sub.ID).Scan(&id)
	})
	return id, err
}
