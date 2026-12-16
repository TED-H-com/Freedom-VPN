package billing

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// MaxOfferedPlans and MaxOfferedReturnURLs bound MemberCheckoutOptions
// (contract revision 16).
const (
	MaxOfferedPlans      = 50
	MaxOfferedReturnURLs = 16
)

// CheckoutCandidate is one active plan revision of a provider that names a
// provider price, as member checkout sees it. Excluded is empty for a plan
// Offer lists, and otherwise says in plain words why the member's page leaves
// it out. Plan.Price and Plan.DisplayName are empty when the stored plan
// cannot be read.
type CheckoutCandidate struct {
	Plan     api.OfferedPlan
	PriceRef string
	Excluded string
}

// PlanQuerier is the part of a pool or transaction CheckoutCandidates needs.
type PlanQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// CheckoutCandidates lists, in plan code order, every active plan revision of
// the provider that names a provider price, and marks the ones Offer leaves
// out: a price outside allowed (nil allows every price), a stored plan the
// member cannot read or that allows no device, and plans past the first
// MaxOfferedPlans offered ones.
func CheckoutCandidates(ctx context.Context, q PlanQuerier, provider string, allowed []string) ([]CheckoutCandidate, error) {
	rows, err := q.Query(ctx, `SELECT p.id,p.code,r.device_limit,r.provider_price_ref,r.payload FROM plans p JOIN plan_revisions r ON r.id=p.active_revision_id WHERE r.provider=$1 AND r.provider_price_ref IS NOT NULL ORDER BY p.code`, provider)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var (
		out     []CheckoutCandidate
		offered int
	)
	for rows.Next() {
		var (
			id     uuid.UUID
			code   string
			limit  int
			price  string
			raw    []byte
			stored api.PlanPayload
		)
		if err = rows.Scan(&id, &code, &limit, &price, &raw); err != nil {
			return nil, err
		}
		c := CheckoutCandidate{Plan: api.OfferedPlan{PlanId: id, Code: code, DeviceLimit: limit}, PriceRef: price}
		readable := json.Unmarshal(raw, &stored) == nil
		if readable {
			c.Plan.DisplayName = stored.DisplayName
			c.Plan.Price = api.OfferedPrice{AmountMinor: stored.Price.AmountMinor, Currency: stored.Price.Currency,
				BillingInterval: api.OfferedPriceBillingInterval(stored.Price.BillingInterval)}
		}
		// A plan whose stored price the member cannot read, or that allows
		// no device, is left out rather than failing the member's page.
		_, digitsErr := CurrencyDigits(stored.Price.Currency)
		switch {
		case allowed != nil && !slices.Contains(allowed, price):
			c.Excluded = "its price is not in the members configuration's price_ids"
		case !readable:
			c.Excluded = "its stored plan cannot be read"
		case limit < 1 || limit > 100:
			c.Excluded = "its device limit is outside 1 to 100"
		case stored.Price.AmountMinor < 0:
			c.Excluded = "its stored amount is negative"
		case !stored.Price.BillingInterval.Valid():
			c.Excluded = "its stored billing interval is neither month nor year"
		case stored.DisplayName.ZhTW == "":
			c.Excluded = "it has no zh-TW name"
		case digitsErr != nil:
			c.Excluded = "its stored currency is not one billing supports"
		case offered == MaxOfferedPlans:
			c.Excluded = "the member's page lists the first 50 offered plans in code order only"
		default:
			offered++
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Offer lists what a member checkout accepts: the active plan revisions that
// prepareSession would turn into a provider session, and the exact return URL
// allowlist. It uses the same plan query and price allowlist as checkout, so a
// plan listed here is never refused as unknown. It does not look at the
// member: a checkout is still refused while their subscription is open.
func (s *Service) Offer(ctx context.Context) (api.MemberCheckoutOptions, error) {
	out := api.MemberCheckoutOptions{Plans: []api.OfferedPlan{}, ReturnUrls: []string{}}
	candidates, err := CheckoutCandidates(ctx, s.Pool, s.Provider.Name(), s.Config.AllowedPriceIDs)
	if err != nil {
		return out, err
	}
	for _, c := range candidates {
		if c.Excluded == "" {
			out.Plans = append(out.Plans, c.Plan)
		}
	}
	// Cheapest first within each billing interval, monthly before yearly.
	slices.SortStableFunc(out.Plans, func(a, b api.OfferedPlan) int {
		if c := strings.Compare(intervalRank(a.Price.BillingInterval), intervalRank(b.Price.BillingInterval)); c != 0 {
			return c
		}
		switch {
		case a.Price.AmountMinor < b.Price.AmountMinor:
			return -1
		case a.Price.AmountMinor > b.Price.AmountMinor:
			return 1
		}
		return strings.Compare(a.Code, b.Code)
	})
	for _, u := range s.Config.ReturnURLs {
		if len(out.ReturnUrls) == MaxOfferedReturnURLs {
			break
		}
		out.ReturnUrls = append(out.ReturnUrls, u)
	}
	return out, nil
}

func intervalRank(i api.OfferedPriceBillingInterval) string {
	if i == api.OfferedPriceBillingIntervalMonth {
		return "0"
	}
	return "1"
}
