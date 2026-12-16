package httpapi

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/auth"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/httpapi/gen"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
	"github.com/TED-H-com/Freedom-VPN/pkg/canonjson"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ReplayHandler re-reads only persisted references, with caller authorization.
// Return the generated response type for operationID. Enrollment replays MUST
// return secret_available=false; secret-bearing responses must never persist.
type ReplayHandler interface {
	Replay(context.Context, string, db.IdempotencyRecord) (any, error)
}

// Commands runs each keyed command in one transaction from Pool. At most
// TransactionLimit of those transactions are open at once, one fewer than
// the pool's maximum size, because some command handlers take a second
// connection from the same pool while their command transaction is open: a
// usage upload records a rejected batch in a transaction that commits even
// when the command rolls back (D-105), and node certificate and device
// revocation commands read through the pool. Without the limit, commands can
// hold every connection and each wait for a second until their request
// deadline ends them. With it, at least one connection is never held by a
// command transaction, so a command's second acquire waits only for work
// outside the limit: reads, agent posts sent without an Idempotency-Key and
// control's own background loops. That holds while no command holds more
// than two connections at once, which control's
// fvpn_control_db_request_connections histogram shows, and while no work
// outside the limit waits for a row lock that a command transaction holds as
// it waits for its second connection. No such path is known. PostgreSQL could
// not see that wait as a deadlock, so it would last until the waiting work's
// lock_timeout (five seconds in control) or its own deadline ended the row
// lock wait and freed that connection. A command that finds every slot taken
// waits for one, in arrival order, until its request context ends.
type Commands struct {
	Pool      *pgxpool.Pool
	Retention time.Duration
	// MaxTransactions is TransactionLimit when it is positive; otherwise the
	// limit is one fewer than Pool's MaxConns, and at least one. It is read
	// once, when the first command or limit read needs it, so set it before
	// serving. Control sets it from control_db_max_connections, which sizes
	// its pool.
	MaxTransactions int

	slotsOnce sync.Once
	slots     chan struct{}
	waits     atomic.Uint64
}

// commandSlots sizes the slots on first use, so every listener sharing this
// Commands shares one limit.
func (c *Commands) commandSlots() chan struct{} {
	c.slotsOnce.Do(func() {
		n := c.MaxTransactions
		if n < 1 {
			n = 1
			if c.Pool != nil {
				n = max(n, int(c.Pool.Config().MaxConns)-1)
			}
		}
		c.slots = make(chan struct{}, n)
	})
	return c.slots
}

// openTransactionSlot waits for a command transaction slot and returns the
// function that gives it back.
func (c *Commands) openTransactionSlot(ctx context.Context) (func(), error) {
	slots := c.commandSlots()
	select {
	case slots <- struct{}{}:
		return func() { <-slots }, nil
	default:
	}
	c.waits.Add(1)
	select {
	case slots <- struct{}{}:
		return func() { <-slots }, nil
	case <-ctx.Done():
		return nil, apierr.Wrap(ctx.Err(), apierr.DependencyUnavailable, "Command persistence is unavailable.")
	}
}

// TransactionLimit is how many command transactions may be open at once.
func (c *Commands) TransactionLimit() int { return cap(c.commandSlots()) }

// OpenTransactions is how many command transactions are open now, counting
// from when a command takes its slot until its transaction has ended.
func (c *Commands) OpenTransactions() int { return len(c.commandSlots()) }

// TransactionWaits counts commands that found every slot taken and waited,
// whether or not they got one before their request ended.
func (c *Commands) TransactionWaits() uint64 { return c.waits.Load() }

type commandState struct {
	tx           pgx.Tx
	record       db.IdempotencyRecord
	result       *db.IdempotencyResult
	agentReceipt bool
}
type commandKey struct{}

func Transaction(ctx context.Context) (pgx.Tx, error) {
	s, ok := ctx.Value(commandKey{}).(*commandState)
	if !ok {
		return nil, errors.New("command transaction unavailable")
	}
	return s.tx, nil
}

// CommandRecord returns the reservation owned by Transaction(ctx), including its
// ID and expiry. It is available only while handling a new keyed command; Replay
// receives its record separately. Persisted nonsecret replay bodies must use this
// record's ID and expiry, not reconstruct its principal/method/route/key scope.
func CommandRecord(ctx context.Context) (db.IdempotencyRecord, bool) {
	s, ok := ctx.Value(commandKey{}).(*commandState)
	if !ok || s == nil || s.tx == nil {
		return db.IdempotencyRecord{}, false
	}
	return s.record, true
}

// SetResult must accompany desired state, operation, audit and outbox writes in
// Transaction(ctx). No external network calls are allowed inside this boundary.
func SetResult(ctx context.Context, r db.IdempotencyResult) error {
	s, ok := ctx.Value(commandKey{}).(*commandState)
	if !ok {
		return errors.New("command transaction unavailable")
	}
	if r.ResponseStatus < 200 || r.ResponseStatus >= 300 || (r.ResponseStatus == 202 && r.OperationID == nil && !s.agentReceipt) || (r.ResourceID == nil && r.OperationID == nil) {
		return errors.New("command result must reference an accepted success")
	}
	if s.result != nil {
		return errors.New("command result already recorded")
	}
	s.result = &r
	return nil
}
func (c *Composite) owner(name string) any {
	m, ok := reflect.TypeFor[gen.StrictServerInterface]().MethodByName(name)
	if !ok {
		return nil
	}
	for _, s := range c.sets {
		v := reflect.ValueOf(s)
		if !v.IsValid() {
			continue
		}
		fn := v.MethodByName(name)
		if fn.IsValid() && fn.Type() == m.Type {
			return s
		}
	}
	return nil
}
func mutation(r *http.Request) bool {
	return r.Method != "GET" && r.Method != "HEAD" && r.Method != "OPTIONS"
}
func commandNeeded(r *http.Request) bool {
	p, _ := auth.FromContext(r.Context())
	return mutation(r) && (p.Role == auth.Admin || p.Role == auth.Member || (p.Role == auth.Agent || r.URL.Path == "/api/v1/agent/enroll") && r.Header.Get("Idempotency-Key") != "")
}
func requireCommandBoundary(next gen.StrictHandlerFunc, _ string) gen.StrictHandlerFunc {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
		if commandNeeded(r) {
			return nil, apierr.New(apierr.DependencyUnavailable, "Command persistence is unavailable.")
		}
		return next(ctx, w, r, request)
	}
}
func (c *Commands) middleware(handlers *Composite) gen.StrictMiddlewareFunc {
	return func(next gen.StrictHandlerFunc, operationID string) gen.StrictHandlerFunc {
		return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (response any, err error) {
			owner := handlers.owner(operationID)
			if owner == nil {
				return nil, errNotImplemented
			}
			if !commandNeeded(r) {
				return next(ctx, w, r, request)
			}
			if c.Pool == nil {
				return nil, apierr.New(apierr.DependencyUnavailable, "Command persistence is unavailable.")
			}
			replay, ok := owner.(ReplayHandler)
			if !ok {
				return nil, errors.New("command handler needs Replay")
			}
			key, e := uuid.Parse(r.Header.Get("Idempotency-Key"))
			if e != nil {
				return nil, apierr.New(apierr.MalformedRequest, "UUID Idempotency-Key is required.")
			}
			m, ok := ctx.Value(metaKey{}).(*requestMeta)
			if !ok {
				return nil, errors.New("validated request metadata missing")
			}
			raw := m.raw
			if len(raw) == 0 {
				raw = []byte(`{}`)
			}
			hash, e := canonjson.Hash(raw)
			if e != nil {
				return nil, e
			}
			kh := sha256.Sum256([]byte(key.String()))
			p, _ := auth.FromContext(ctx)
			principalScope := p.Scope()
			if p.Role == "" {
				credential := sha256.Sum256([]byte(r.Header.Get("Authorization")))
				principalScope = "enrollment:" + fmt.Sprintf("%x", credential)
			}
			var record db.IdempotencyRecord
			err = c.inCommandTx(ctx, func(tx pgx.Tx) error {
				var e error
				record, e = db.BeginIdempotent(ctx, tx, db.IdempotencyScope{Principal: principalScope, Method: r.Method, Route: m.scope, KeyHash: kh[:], RequestHash: hash[:]}, c.Retention)
				if e != nil {
					return e
				}
				if !record.New {
					return nil
				}
				state := &commandState{tx: tx, record: record, agentReceipt: p.Role == auth.Agent && (operationID == "SubmitObservation" || operationID == "SubmitUpdateResult")}
				commandCtx := context.WithValue(ctx, commandKey{}, state)
				response, e = next(commandCtx, w, r, request)
				if e != nil {
					return e
				}
				if state.result == nil || response == nil {
					return errors.New("command did not record a durable result")
				}
				return db.CompleteIdempotent(ctx, tx, record.ID, *state.result)
			})
			if errors.Is(err, db.ErrIdempotencyConflict) {
				return nil, apierr.New(apierr.IdempotencyConflict, "Key was already used with a different payload.")
			}
			if err != nil {
				return nil, err
			}
			if !record.New {
				response, err := replay.Replay(ctx, operationID, record)
				if err != nil {
					return nil, err
				}
				return sanitizeReplay(operationID, response)
			}
			return response, nil
		}
	}
}

// inCommandTx runs fn in a command transaction once a slot is free and gives
// the slot back when the transaction has ended, also when fn panics.
func (c *Commands) inCommandTx(ctx context.Context, fn func(pgx.Tx) error) error {
	release, err := c.openTransactionSlot(ctx)
	if err != nil {
		return err
	}
	defer release()
	return db.InTx(ctx, c.Pool, db.TxOptions{}, fn)
}

// ETag is the strong representation of a mutable resource's version (§14.5).
func ETag(version decstr.U64) string { return `"` + version.String() + `"` }

// CheckIfMatch must run under the same row lock or conditional UPDATE as the
// mutation; checking a previously read version outside the transaction is unsafe.
func CheckIfMatch(value string, current decstr.U64) error {
	if value == "" {
		return apierr.New(apierr.PreconditionRequired, "If-Match is required.")
	}
	if value != ETag(current) {
		return apierr.New(apierr.ResourceVersionConflict, "Resource has changed; reload before saving.").WithDetail("current_resource_version", current)
	}
	return nil
}
func NotModified(w http.ResponseWriter, r *http.Request, etag string) bool {
	w.Header().Set("ETag", etag)
	for _, v := range strings.Split(r.Header.Get("If-None-Match"), ",") {
		v = strings.TrimSpace(v)
		if v == "*" || strings.TrimPrefix(v, "W/") == etag {
			w.WriteHeader(http.StatusNotModified)
			return true
		}
	}
	return false
}

// Cleanup deletes expired references, never resources, operations or audit rows.
func (c *Commands) Cleanup(ctx context.Context) error {
	_, e := c.Pool.Exec(ctx, `DELETE FROM idempotency_requests WHERE expiry<=clock_timestamp()`)
	return e
}

func sanitizeReplay(operationID string, response any) (any, error) {
	if operationID != "CreateEnrollment" {
		return response, nil
	}
	switch v := response.(type) {
	case gen.CreateEnrollment201JSONResponse:
		v.Body.SecretAvailable = false
		v.Body.Token.SetNull()
		return v, nil
	case *gen.CreateEnrollment201JSONResponse:
		if v != nil {
			copy := *v
			copy.Body.SecretAvailable = false
			copy.Body.Token.SetNull()
			return copy, nil
		}
	}
	return nil, errors.New("invalid enrollment replay response")
}

func validateHandlerSets(sets []any) error {
	contract := reflect.TypeFor[gen.StrictServerInterface]()
	for _, set := range sets {
		v := reflect.ValueOf(set)
		if !v.IsValid() || (v.Kind() == reflect.Pointer && v.IsNil()) {
			return errors.New("nil handler set")
		}
		matched := false
		for i := 0; i < contract.NumMethod(); i++ {
			method := contract.Method(i)
			actual := v.MethodByName(method.Name)
			if actual.IsValid() && actual.Type() == method.Type {
				matched = true
				break
			}
		}
		if !matched {
			return errors.New("handler set implements no contract operation")
		}
	}
	return nil
}
