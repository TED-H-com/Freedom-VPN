package billing

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/google/uuid"
)

// MaxOfferedPlans and MaxOfferedReturnURLs bound MemberCheckoutOptions
// (contract revision 16).
const (
	MaxOfferedPlans      = 50
	MaxOfferedReturnURLs = 16
)

// Offer lists what a member checkout accepts: the active plan revisions that
// prepareSession would turn into a provider session, and the exact return URL
// allowlist. It uses the same plan query and price allowlist as checkout, so a
// plan listed here is never refused as unknown. It does not look at the
// member: a checkout is still refused while their subscription is open.
func (s *Service) Offer(ctx context.Context) (api.MemberCheckoutOptions, error) {
	out := api.MemberCheckoutOptions{Plans: []api.OfferedPlan{}, ReturnUrls: []string{}}
	rows, err := s.Pool.Query(ctx, `SELECT p.id,p.code,r.device_limit,r.provider_price_ref,r.payload FROM plans p JOIN plan_revisions r ON r.id=p.active_revision_id WHERE r.provider=$1 AND r.provider_price_ref IS NOT NULL ORDER BY p.code`, s.Provider.Name())
	if err != nil {
		return out, err
	}
	defer rows.Close()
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
			return out, err
		}
		if s.Config.AllowedPriceIDs != nil && !slices.Contains(s.Config.AllowedPriceIDs, price) {
			continue
		}
		// A plan whose stored price the member cannot read, or that allows
		// no device, is left out rather than failing the member's page.
		if json.Unmarshal(raw, &stored) != nil || limit < 1 || limit > 100 || stored.Price.AmountMinor < 0 || !stored.Price.BillingInterval.Valid() || stored.DisplayName.ZhTW == "" {
			continue
		}
		if _, digitsErr := CurrencyDigits(stored.Price.Currency); digitsErr != nil {
			continue
		}
		out.Plans = append(out.Plans, api.OfferedPlan{
			PlanId:      id,
			Code:        code,
			DisplayName: stored.DisplayName,
			DeviceLimit: limit,
			Price: api.OfferedPrice{
				AmountMinor:     stored.Price.AmountMinor,
				Currency:        stored.Price.Currency,
				BillingInterval: api.OfferedPriceBillingInterval(stored.Price.BillingInterval),
			},
		})
		if len(out.Plans) == MaxOfferedPlans {
			break
		}
	}
	if err = rows.Err(); err != nil {
		return out, err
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
