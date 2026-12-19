package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/billing"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/jackc/pgx/v5"
)

// Price check actions.
const (
	actionMatch      = "match"
	actionMismatch   = "mismatch"
	actionNotOffered = "not_offered"
)

var (
	errPriceFindings = errors.New("at least one offered plan's price differs from Stripe's")
	errNoOffer       = errors.New("the member's page offers no plan")
)

// planSet is what the price check reads from the database and configuration:
// every active priced plan as member checkout sees it, and the configured
// price_ids.
type planSet struct {
	Candidates []billing.CheckoutCandidate
	PriceIDs   []string
}

type shownPrice struct {
	AmountMinor     int64  `json:"amount_minor"`
	Currency        string `json:"currency"`
	BillingInterval string `json:"billing_interval"`
}

type stripePrice struct {
	Active        bool   `json:"active"`
	Currency      string `json:"currency"`
	UnitAmount    *int64 `json:"unit_amount"`
	Recurring     bool   `json:"recurring"`
	Interval      string `json:"interval,omitempty"`
	IntervalCount int    `json:"interval_count,omitempty"`
}

type priceResult struct {
	PlanID  string       `json:"plan_id"`
	Code    string       `json:"code"`
	PriceID string       `json:"price_id"`
	Offered bool         `json:"offered"`
	Shown   *shownPrice  `json:"shown,omitempty"`
	Stripe  *stripePrice `json:"stripe,omitempty"`
	Action  string       `json:"action"`
	Reasons []string     `json:"reasons"`
}

type priceSummary struct {
	ObservedAt     string   `json:"observed_at"`
	Plans          int      `json:"plans"`
	Offered        int      `json:"offered"`
	Match          int      `json:"match"`
	Mismatch       int      `json:"mismatch"`
	NotOffered     int      `json:"not_offered"`
	UnusedPriceIDs []string `json:"unused_price_ids"`
}

// runPrices compares the price of every plan the member's page offers with
// the price Stripe charges for it at checkout. It reads every price before
// printing, so a failure prints nothing.
func runPrices(ctx context.Context, src source, now time.Time, stdout io.Writer) error {
	set, err := src.Plans(ctx)
	if err != nil {
		return fmt.Errorf("read plans: %w", db.Advise(err, ""))
	}
	fetched := map[string]billing.ProviderPrice{}
	missing := map[string]bool{}
	var results []priceResult
	sum := priceSummary{ObservedAt: stamp(now), Plans: len(set.Candidates), UnusedPriceIDs: []string{}}
	used := map[string]bool{}
	for _, c := range set.Candidates {
		used[c.PriceRef] = true
		r := priceResult{PlanID: c.Plan.PlanId.String(), Code: c.Plan.Code, PriceID: c.PriceRef, Offered: c.Excluded == "", Reasons: []string{}}
		if c.Excluded != "" {
			r.Action, r.Reasons = actionNotOffered, []string{"the member's page leaves it out: " + c.Excluded}
			sum.NotOffered++
			results = append(results, r)
			continue
		}
		sum.Offered++
		r.Shown = &shownPrice{AmountMinor: c.Plan.Price.AmountMinor, Currency: c.Plan.Price.Currency, BillingInterval: string(c.Plan.Price.BillingInterval)}
		p, seen := fetched[c.PriceRef]
		if !seen && !missing[c.PriceRef] {
			p, err = src.FetchPrice(ctx, c.PriceRef)
			switch {
			case errors.Is(err, billing.ErrNoSuchPrice):
				missing[c.PriceRef] = true
			case err != nil:
				return fmt.Errorf("read Stripe price %s for plan %s: %w", c.PriceRef, c.Plan.Code, err)
			default:
				fetched[c.PriceRef] = p
			}
		}
		if missing[c.PriceRef] {
			r.Reasons = []string{"Stripe has no price with this ID for the configured API key and mode"}
		} else {
			r.Stripe = &stripePrice{Active: p.Active, Currency: p.Currency, UnitAmount: p.UnitAmount, Recurring: p.Recurring, Interval: p.Interval, IntervalCount: p.IntervalCount}
			if why := billing.ComparePrice(c.Plan.Price, p); why != nil {
				r.Reasons = why
			}
		}
		if len(r.Reasons) == 0 {
			r.Action = actionMatch
			sum.Match++
		} else {
			r.Action = actionMismatch
			sum.Mismatch++
		}
		results = append(results, r)
	}
	for _, id := range set.PriceIDs {
		if !used[id] && !slices.Contains(sum.UnusedPriceIDs, id) {
			sum.UnusedPriceIDs = append(sum.UnusedPriceIDs, id)
		}
	}
	slices.Sort(sum.UnusedPriceIDs)
	enc := json.NewEncoder(stdout)
	for _, r := range results {
		if err := enc.Encode(map[string]priceResult{"plan": r}); err != nil {
			return err
		}
	}
	if err := enc.Encode(map[string]priceSummary{"summary": sum}); err != nil {
		return err
	}
	switch {
	case sum.Mismatch > 0:
		return errPriceFindings
	case sum.Offered == 0:
		return errNoOffer
	}
	return nil
}

func (s dbSource) Plans(ctx context.Context) (planSet, error) {
	return readPlans(ctx, s.pool, s.stripe.Name(), s.priceIDs)
}

// readPlans reads the provider's active priced plans in one read-only
// transaction, with the same query and price allowlist member checkout uses.
func readPlans(ctx context.Context, pool queryer, provider string, priceIDs []string) (planSet, error) {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return planSet{}, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	candidates, err := billing.CheckoutCandidates(ctx, tx, provider, priceIDs)
	if err != nil {
		return planSet{}, err
	}
	return planSet{Candidates: candidates, PriceIDs: priceIDs}, tx.Commit(ctx)
}

func (s dbSource) FetchPrice(ctx context.Context, id string) (billing.ProviderPrice, error) {
	return s.stripe.FetchPrice(ctx, id)
}
