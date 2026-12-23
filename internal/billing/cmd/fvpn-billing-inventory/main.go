// Command fvpn-billing-inventory compares every Stripe subscription with the
// central database, for the post-restore payment check in restore drill step
// 4.1. A restored database knows nothing of subscriptions started after its
// restore point, and the worker's billing.reconcile sweep only reads
// subscriptions the database already holds. This command lists them all and
// marks each one:
//
//   - expected: the database holds the subscription, so billing.reconcile reads
//     its current state.
//   - replay: the database lacks the subscription, but holds the checkout intent
//     its metadata names, so a billing event that names the subscription binds
//     it to that member through the normal path.
//   - manual: the database lacks the subscription and cannot bind it by itself,
//     for example because its checkout intent was created after the restore
//     point. An operator has to decide which member it belongs to.
//   - review: nothing to grant, such as a subscription whose first payment never
//     completed, or a stored subscription the provider's list does not include.
//
// It reads Stripe settings from the members configuration that control.json
// names, and reads the database in one read-only transaction. It changes
// nothing at Stripe. Without -replay it changes nothing in the database
// either. With -replay it queues one synthetic billing event for each replay
// subscription, through the same inbox a webhook uses; the worker's processing
// binds it, so rerun the command once the worker has run to see those lines
// turn expected. Exit status 3 means at least one subscription is marked
// replay or manual.
//
// With -events and a -restore-point, it checks Stripe's events instead: every
// event of a routed type created from three days before the restore point,
// when Stripe could still have been retrying a delivery, compared with the
// restored inbox. Each event is marked expected (in the inbox and processed),
// pending (in the inbox, not processed yet), replay (absent, and its
// subscription or customer is stored, so processing it reads the stored
// subscriptions' current state) or review (absent, but processing it would
// bind or grant nothing; the subscription inventory covers subscriptions the
// database does not hold). -replay queues one synthetic billing event per
// replay line through the same inbox, under an ID of its own, so Stripe's own
// late delivery of the event is still accepted. Exit status 3 then means at
// least one event is marked replay or pending.
//
// With -prices, it checks plan prices instead of subscriptions: every active
// plan priced with Stripe, as the member's checkout page sees it. For each plan
// the page offers it reads the Stripe price the plan names and marks the plan
// match, or mismatch with every way a checkout would charge something other
// than the page shows: another amount, currency or billing interval, an
// archived or missing price, or a price without one fixed amount. A plan the
// page leaves out is marked not_offered with the reason. The summary also
// lists price_ids no active plan uses. It changes nothing at Stripe or in the
// database. Exit status 3 means at least one offered plan is marked mismatch,
// or the page offers no plan at all.
//
// A Stripe call that fails is printed on stderr in plain words, followed by
// the HTTP status Stripe answered with or "no answer" (billing.Words), and the
// command exits 1. A database statement that fails is printed in words too
// (db.StatementWordsIn), never with the database's address, role or database
// name, followed by what the operator can do next: after a failed read, or a
// refusal that changed nothing, the command can simply run again; after a
// failed -replay queue, which replays or recoveries it had already queued, and
// that running the same command again is safe, because a replay or recovery
// already queued is reported as such and never queued twice.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/billing"
	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/entitlement"
	membersruntime "github.com/TED-H-com/Freedom-VPN/internal/members/runtime"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const usage = `usage: fvpn-billing-inventory -config FILE [-restore-point RFC3339] [-replay]
       fvpn-billing-inventory -config FILE -restore-point RFC3339 -events [-replay]
       fvpn-billing-inventory -config FILE -prices`

// Actions, in increasing order of concern.
const (
	actionExpected = "expected"
	actionReview   = "review"
	actionReplay   = "replay"
	actionManual   = "manual"
)

// stored is a subscriptions row.
type stored struct {
	SubscriptionID, MemberID, CustomerID, Status string
}

// checkout is a checkout billing_sessions row with its plan revision's price
// and its member's status.
type checkout struct {
	MemberID, PriceID, MemberStatus string
}

// records are the database rows that can explain a provider subscription.
type records struct {
	Subscriptions   map[string]stored      // by external subscription ID
	Checkouts       map[uuid.UUID]checkout // by billing session ID
	Customers       map[string]string      // external customer ID to member ID
	MemberCustomers map[string]string      // member ID to external customer ID
	ActivePrimary   map[string]string      // member ID to the external ID of its active primary subscription, of any provider
}

type source interface {
	ListSubscriptions(context.Context) ([]billing.ProviderSubscription, error)
	Records(context.Context) (records, error)
	// QueueReplay queues a synthetic billing event for one subscription. Only
	// a source opened for replay supports it.
	QueueReplay(context.Context, string) (billing.IngestResult, error)
	// ListEvents reads the provider's routed events created at or after a time.
	ListEvents(context.Context, time.Time) ([]billing.ProviderEvent, error)
	// Received maps each of the given inbox event IDs the inbox holds to its
	// processing status.
	Received(context.Context, []string) (map[string]string, error)
	// QueueEvent queues a synthetic billing event for one provider event. Only
	// a source opened for replay supports it.
	QueueEvent(context.Context, billing.ProviderEvent) (billing.IngestResult, error)
	// Plans reads every active plan priced with the provider, as member
	// checkout sees it, and the configured price_ids.
	Plans(context.Context) (planSet, error)
	// FetchPrice reads one price from the provider.
	FetchPrice(context.Context, string) (billing.ProviderPrice, error)
}

type opener func(ctx context.Context, configFile string, replay bool) (source, func(), error)

type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

var (
	errFindings      = errors.New("at least one subscription is marked replay or manual")
	errEventFindings = errors.New("at least one provider event is marked replay or pending")
)

// clock is the current time; tests replace it.
var clock = func() time.Time { return time.Now().UTC() }

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	err := run(ctx, os.Args[1:], os.Stdout, openSource)
	cancel()
	os.Exit(finish(os.Stderr, err))
}

// finish prints err to w, with a failed Stripe call (billing.Words) and a
// failed database statement (db.StatementWordsIn, as fvpn_control) said in
// plain words, and returns the exit status: 0 for none or -h, 2 for a usage
// mistake, 3 for findings and 1 for anything else.
func finish(w io.Writer, err error) int {
	if err == nil {
		return 0
	}
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(w, usage)
		return 0
	}
	fmt.Fprintf(w, "fvpn-billing-inventory: %s\n", db.StatementWordsIn(config.WordsIn(billing.Words(err), err), err, "fvpn_control"))
	var u usageError
	switch {
	case errors.As(err, &u):
		fmt.Fprintln(w, usage)
		return 2
	case errors.Is(err, errFindings), errors.Is(err, errEventFindings), errors.Is(err, errPriceFindings), errors.Is(err, errNoOffer):
		return 3
	default:
		return 1
	}
}

func run(ctx context.Context, args []string, stdout io.Writer, open opener) error {
	fs := flag.NewFlagSet("fvpn-billing-inventory", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	configFile := fs.String("config", "", "control configuration file")
	restorePoint := fs.String("restore-point", "", "restore point, RFC 3339")
	replay := fs.Bool("replay", false, "queue a billing event for each replay subscription or event")
	events := fs.Bool("events", false, "check provider events after the restore point against the inbox")
	prices := fs.Bool("prices", false, "check each offered plan's price against the provider")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return flag.ErrHelp
		}
		return usageError{err.Error()}
	}
	if fs.NArg() != 0 {
		return usageError{"unexpected argument " + fs.Arg(0)}
	}
	if *configFile == "" {
		return usageError{"-config is required"}
	}
	var point time.Time
	if *restorePoint != "" {
		t, err := time.Parse(time.RFC3339, *restorePoint)
		if err != nil {
			return usageError{"-restore-point must be an RFC 3339 time, for example 2027-01-15T03:00:00Z"}
		}
		point = t.UTC()
	}
	if *prices && (*events || *replay || *restorePoint != "") {
		return usageError{"-prices takes no other flag than -config"}
	}
	now := clock()
	if *events {
		if point.IsZero() {
			return usageError{"-events needs -restore-point"}
		}
		if point.After(now) {
			return usageError{"-restore-point is in the future"}
		}
		if now.Sub(point) > billing.EventRetention {
			return fmt.Errorf("the restore point %s is more than 30 days ago and Stripe lists events for 30 days only; rely on the subscription inventory and billing.reconcile instead", stamp(point))
		}
	}
	src, closeSource, err := open(ctx, *configFile, *replay)
	if err != nil {
		return err
	}
	defer closeSource()
	if *prices {
		return runPrices(ctx, src, now, stdout)
	}
	if *events {
		return runEvents(ctx, src, point, now, *replay, stdout)
	}
	recs, err := src.Records(ctx)
	if err != nil {
		return fmt.Errorf("read database records: %w", db.Advise(err, ""))
	}
	subs, err := src.ListSubscriptions(ctx)
	if err != nil {
		return fmt.Errorf("read Stripe subscriptions: %w", err)
	}
	report := classify(subs, recs, point, now)
	if *replay {
		// Queue every replay line before printing, so a failure prints nothing;
		// queuing is idempotent, so a rerun picks up where this one stopped.
		for i, r := range report.Subscriptions {
			if r.Action != actionReplay {
				continue
			}
			res, err := src.QueueReplay(ctx, r.SubscriptionID)
			if err != nil {
				return fmt.Errorf("queue replay for %s: %w", r.SubscriptionID, queueAdvice(err, report.Summary.Queued, replayWords))
			}
			report.Subscriptions[i].Queued, report.Subscriptions[i].InboxID, report.Subscriptions[i].AlreadyQueued = true, res.ID.String(), res.Duplicate
			report.Summary.Queued++
		}
	}
	enc := json.NewEncoder(stdout)
	for _, s := range report.Subscriptions {
		if err := enc.Encode(map[string]result{"subscription": s}); err != nil {
			return err
		}
	}
	if err := enc.Encode(map[string]summary{"summary": report.Summary}); err != nil {
		return err
	}
	if report.Summary.Replay > 0 || report.Summary.Manual > 0 {
		return errFindings
	}
	return nil
}

// queueWords name what a -replay run queues, for queueAdvice.
type queueWords struct {
	one, many string // the thing queued, singular and plural
	rerun     string // why running the same command again is safe
}

var (
	replayWords = queueWords{"replay", "replays",
		"running the same command again is safe, because it reports a replay that is already queued with already_queued true instead of queuing it again"}
	recoveryWords = queueWords{"recovery", "recoveries",
		"running the same command again is safe, because it lists an event whose recovery is already queued with inbox recovered instead of queuing it again"}
)

// queueAdvice adds to a failed -replay queue's error what the operator can do
// next. earlier is how many lines the run queued before this one: they stay
// queued whatever the failure was, so the words say so and never that nothing
// was changed. With none queued before it, a database failure after which this
// queue may or may not be kept says so, one that changed nothing says the
// command can be run again (db.Advise), and any other error is returned as it
// is.
func queueAdvice(err error, earlier int, w queueWords) error {
	switch {
	case earlier == 1:
		return fmt.Errorf("%w; the %s before it is queued; %s", err, w.one, w.rerun)
	case earlier > 1:
		return fmt.Errorf("%w; the %d %s before it are queued; %s", err, earlier, w.many, w.rerun)
	}
	return db.Advise(err, "the "+w.one+" may or may not be queued; "+w.rerun)
}

type result struct {
	SubscriptionID    string `json:"subscription_id"`
	CustomerID        string `json:"customer_id,omitempty"`
	Status            string `json:"status,omitempty"`
	PriceID           string `json:"price_id,omitempty"`
	Created           string `json:"created,omitempty"`
	AfterRestorePoint *bool  `json:"created_after_restore_point,omitempty"`
	CheckoutID        string `json:"checkout_id,omitempty"`
	Record            string `json:"record"`
	StoredStatus      string `json:"stored_status,omitempty"`
	MemberID          string `json:"member_id,omitempty"`
	Action            string `json:"action"`
	Reason            string `json:"reason"`
	Queued            bool   `json:"queued,omitempty"`
	AlreadyQueued     bool   `json:"already_queued,omitempty"`
	InboxID           string `json:"inbox_id,omitempty"`
}

type summary struct {
	ObservedAt string `json:"observed_at"`
	Provider   int    `json:"provider_subscriptions"`
	Stored     int    `json:"stored_subscriptions"`
	Expected   int    `json:"expected"`
	Review     int    `json:"review"`
	Replay     int    `json:"replay"`
	Manual     int    `json:"manual"`
	Queued     int    `json:"queued,omitempty"`
}

type report struct {
	Subscriptions []result
	Summary       summary
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// bindable mirrors the checks billing's bindSubscription makes before it binds
// a subscription the database does not hold. It returns the member the
// subscription would be bound to, or why it would be refused.
func bindable(p billing.ProviderSubscription, recs records) (member string, ok bool, why string) {
	if !p.SingleItem {
		return "", false, "it does not have exactly one item of quantity one, which binding requires"
	}
	if strings.TrimSpace(p.CustomerID) == "" {
		return "", false, "it names no provider customer"
	}
	if p.CheckoutRef == "" {
		return "", false, "it has no fvpn_checkout_id metadata, so nothing ties it to a member"
	}
	id, err := uuid.Parse(p.CheckoutRef)
	if err != nil || id == uuid.Nil {
		return "", false, "its fvpn_checkout_id metadata is not a checkout ID"
	}
	c, found := recs.Checkouts[id]
	if !found {
		return "", false, "its checkout intent is not in the database, for example one created after the restore point"
	}
	if c.PriceID != p.PriceID {
		return c.MemberID, false, "its price differs from the checkout's plan revision"
	}
	if c.MemberStatus == "closed" {
		return c.MemberID, false, "the checkout's member is closed"
	}
	if other, active := recs.ActivePrimary[c.MemberID]; active && other != p.ID {
		return c.MemberID, false, "the checkout's member already has another active subscription (" + other + "), for example after paying two checkouts; binding is refused while that one is active"
	}
	if have, mapped := recs.MemberCustomers[c.MemberID]; mapped && have != p.CustomerID {
		return c.MemberID, false, "the checkout's member is mapped to another provider customer"
	}
	if other, mapped := recs.Customers[p.CustomerID]; mapped && other != c.MemberID {
		return c.MemberID, false, "its provider customer is mapped to another member"
	}
	return c.MemberID, true, ""
}

func classify(subs []billing.ProviderSubscription, recs records, point, now time.Time) report {
	var out report
	list := slices.Clone(subs)
	slices.SortFunc(list, func(a, b billing.ProviderSubscription) int { return strings.Compare(a.ID, b.ID) })
	seen := map[string]bool{}
	for _, p := range list {
		seen[p.ID] = true
		r := result{SubscriptionID: p.ID, CustomerID: p.CustomerID, Status: p.Status, PriceID: p.PriceID,
			Created: stamp(p.Created), CheckoutID: p.CheckoutRef, Record: "none"}
		if !point.IsZero() && !p.Created.IsZero() {
			after := p.Created.After(point)
			r.AfterRestorePoint = &after
		}
		if st, ok := recs.Subscriptions[p.ID]; ok {
			r.Record, r.StoredStatus, r.MemberID = "subscription", st.Status, st.MemberID
			if st.CustomerID != p.CustomerID {
				r.Action, r.Reason = actionReview, "stored with another provider customer; billing.reconcile still reads it"
			} else {
				r.Action, r.Reason = actionExpected, "stored; billing.reconcile reads its current state"
			}
			out.Subscriptions = append(out.Subscriptions, r)
			continue
		}
		member, ok, why := bindable(p, recs)
		r.MemberID = member
		switch {
		case p.Status == "incomplete_expired":
			r.Action, r.Reason = actionReview, "absent from the database; its first payment never completed, so it grants nothing"
		case ok:
			r.Action, r.Reason = actionReplay, "absent from the database; its checkout intent is stored, so a billing event that names it binds it to that member"
		default:
			if r.MemberID == "" {
				r.MemberID = recs.Customers[p.CustomerID]
			}
			r.Action, r.Reason = actionManual, "absent from the database and cannot be bound: "+why
		}
		out.Subscriptions = append(out.Subscriptions, r)
	}
	var missing []stored
	for id, st := range recs.Subscriptions {
		if !seen[id] {
			st.SubscriptionID = id
			missing = append(missing, st)
		}
	}
	slices.SortFunc(missing, func(a, b stored) int { return strings.Compare(a.SubscriptionID, b.SubscriptionID) })
	for _, st := range missing {
		out.Subscriptions = append(out.Subscriptions, result{SubscriptionID: st.SubscriptionID, CustomerID: st.CustomerID,
			Record: "subscription", StoredStatus: st.Status, MemberID: st.MemberID, Action: actionReview,
			Reason: "stored, but Stripe's list for this API key and mode does not include it"})
	}
	out.Summary = summary{ObservedAt: stamp(now), Provider: len(list), Stored: len(recs.Subscriptions)}
	for _, r := range out.Subscriptions {
		switch r.Action {
		case actionExpected:
			out.Summary.Expected++
		case actionReview:
			out.Summary.Review++
		case actionReplay:
			out.Summary.Replay++
		case actionManual:
			out.Summary.Manual++
		}
	}
	return out
}

type dbSource struct {
	stripe   *billing.Stripe
	pool     queryer
	billing  *billing.Service // nil unless opened for replay
	priceIDs []string         // the members configuration's price_ids, never nil
}

// queryer is the part of a pgx pool Records needs.
type queryer interface {
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
}

func (s dbSource) ListSubscriptions(ctx context.Context) ([]billing.ProviderSubscription, error) {
	return s.stripe.ListSubscriptions(ctx)
}

func (s dbSource) Records(ctx context.Context) (records, error) {
	return readRecords(ctx, s.pool, s.stripe.Name())
}

func (s dbSource) QueueReplay(ctx context.Context, id string) (billing.IngestResult, error) {
	if s.billing == nil {
		return billing.IngestResult{}, errors.New("source not opened for replay")
	}
	return s.billing.QueueSubscriptionReplay(ctx, id)
}

func (s dbSource) ListEvents(ctx context.Context, since time.Time) ([]billing.ProviderEvent, error) {
	return s.stripe.ListEvents(ctx, since)
}

func (s dbSource) Received(ctx context.Context, ids []string) (map[string]string, error) {
	return readReceived(ctx, s.pool, s.stripe.Name(), ids)
}

func (s dbSource) QueueEvent(ctx context.Context, e billing.ProviderEvent) (billing.IngestResult, error) {
	if s.billing == nil {
		return billing.IngestResult{}, errors.New("source not opened for replay")
	}
	return s.billing.QueueEventRecovery(ctx, e)
}

// readRecords reads subscriptions, checkout intents and customer mappings of
// one provider, and the active primary subscriptions of every provider, in one
// read-only, repeatable-read transaction, so all of them come from the same
// snapshot.
func readRecords(ctx context.Context, pool queryer, provider string) (records, error) {
	recs := records{Subscriptions: map[string]stored{}, Checkouts: map[uuid.UUID]checkout{}, Customers: map[string]string{}, MemberCustomers: map[string]string{}, ActivePrimary: map[string]string{}}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return recs, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	rows, err := tx.Query(ctx, `SELECT external_subscription_id, member_id::text, external_customer_id, provider_status
		FROM subscriptions WHERE provider = $1`, provider)
	if err != nil {
		return recs, err
	}
	for rows.Next() {
		var s stored
		if err := rows.Scan(&s.SubscriptionID, &s.MemberID, &s.CustomerID, &s.Status); err != nil {
			rows.Close()
			return recs, err
		}
		recs.Subscriptions[s.SubscriptionID] = s
	}
	if err := rows.Err(); err != nil {
		return recs, err
	}
	rows, err = tx.Query(ctx, `SELECT s.id, s.member_id::text, COALESCE(p.provider_price_ref, ''), m.status
		FROM billing_sessions s JOIN plan_revisions p ON p.id = s.plan_revision_id JOIN members m ON m.id = s.member_id
		WHERE s.provider = $1 AND s.kind = 'checkout'`, provider)
	if err != nil {
		return recs, err
	}
	for rows.Next() {
		var id uuid.UUID
		var c checkout
		if err := rows.Scan(&id, &c.MemberID, &c.PriceID, &c.MemberStatus); err != nil {
			rows.Close()
			return recs, err
		}
		recs.Checkouts[id] = c
	}
	if err := rows.Err(); err != nil {
		return recs, err
	}
	rows, err = tx.Query(ctx, `SELECT member_id::text, external_customer_id FROM billing_customers WHERE provider = $1`, provider)
	if err != nil {
		return recs, err
	}
	for rows.Next() {
		var member, customer string
		if err := rows.Scan(&member, &customer); err != nil {
			rows.Close()
			return recs, err
		}
		recs.Customers[customer] = member
		recs.MemberCustomers[member] = customer
	}
	if err := rows.Err(); err != nil {
		return recs, err
	}
	// billing's bindSubscription refuses a second subscription for a member
	// whose primary subscription is active, under any provider, as the
	// subscriptions_primary_active_key index does.
	rows, err = tx.Query(ctx, `SELECT member_id::text, external_subscription_id FROM subscriptions WHERE is_primary AND is_active`)
	if err != nil {
		return recs, err
	}
	for rows.Next() {
		var member, sub string
		if err := rows.Scan(&member, &sub); err != nil {
			rows.Close()
			return recs, err
		}
		recs.ActivePrimary[member] = sub
	}
	if err := rows.Err(); err != nil {
		return recs, err
	}
	return recs, tx.Commit(ctx)
}

// openSource builds the Stripe client from the members configuration that
// control.json names, and the database pool from control's DSN, as
// fvpn-netbird-inventory does. For replay it also builds the billing service,
// which needs the members configuration's vault keys.
func openSource(ctx context.Context, configFile string, replay bool) (source, func(), error) {
	c, err := config.Load(configFile)
	if err != nil {
		return nil, nil, err
	}
	if c.MembersConfigFile == "" {
		return nil, nil, errors.New("control configuration names no members_config_file")
	}
	m, err := config.LoadMembersForIssuer(c.MembersConfigFile, c.OIDCIssuer)
	if err != nil {
		return nil, nil, err
	}
	if m.Provider != "stripe" || m.LiveMode == nil {
		return nil, nil, errors.New("members configuration must name the stripe provider and live_mode")
	}
	if err := membersruntime.CheckStripeFiles(m); err != nil {
		return nil, nil, fmt.Errorf("members configuration: %w", err)
	}
	stripe, err := billing.NewStripe(billing.StripeConfig{APIKeyFile: m.APIKeyFile, WebhookSecretFiles: m.WebhookSecretFiles,
		LiveMode: *m.LiveMode, PortalSessionTTL: time.Duration(m.PortalTTLSeconds) * time.Second})
	if err != nil {
		return nil, nil, errors.New("cannot build the Stripe client from the members configuration. Check api_key_file and live_mode")
	}
	dsn, err := config.ReadSecretSetting("database_url_file", c.DatabaseURLFile)
	if err != nil {
		return nil, nil, err
	}
	pool, err := db.OpenWithReason(ctx, dsn, db.OpenOptions{MaxConns: 1})
	if err != nil {
		return nil, nil, err
	}
	// Control refuses to start without price_ids; an empty list here offers
	// nothing, where nil would allow every price.
	src := dbSource{stripe: stripe, pool: pool, priceIDs: append([]string{}, m.PriceIDs...)}
	if replay {
		if err := m.Validate(); err != nil {
			pool.Close()
			return nil, nil, err
		}
		ec, err := m.Entitlements()
		if err != nil {
			pool.Close()
			return nil, nil, err
		}
		engine, err := entitlement.NewStore(ec)
		if err != nil {
			pool.Close()
			return nil, nil, err
		}
		if src.billing, err = membersruntime.NewBilling(pool, m, engine); err != nil {
			pool.Close()
			return nil, nil, errors.New("cannot build the billing service from the members configuration")
		}
	}
	return src, pool.Close, nil
}
