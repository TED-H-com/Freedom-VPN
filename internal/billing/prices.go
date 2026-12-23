package billing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/TED-H-com/Freedom-VPN/pkg/api"
)

// ErrNoSuchPrice is the provider answering that it has no price with the ID,
// for the configured API key and mode.
var ErrNoSuchPrice = errors.New("the payment provider has no such price")

// ProviderPrice is the provider's own record of one price: what a checkout
// session for it charges.
type ProviderPrice struct {
	ID       string
	Active   bool
	Currency string // ISO 4217, upper case
	// UnitAmount is the amount in the currency's minor unit, or nil when the
	// price has no fixed unit amount, as with tiered or customer-chosen prices.
	UnitAmount    *int64
	Recurring     bool
	Interval      string // day, week, month or year; empty for a one-time price
	IntervalCount int
	PerUnit       bool // billing_scheme per_unit
	Metered       bool // recurring.usage_type metered
	// TransformsQuantity is set when the price divides the quantity before
	// charging, so one seat may not cost the unit amount.
	TransformsQuantity bool
}

// FetchPrice reads one price from Stripe. It changes nothing at Stripe.
func (s *Stripe) FetchPrice(ctx context.Context, id string) (ProviderPrice, error) {
	if !validExternal(id) {
		return ProviderPrice{}, ErrPayload
	}
	var wire struct {
		ID, Currency, Type string
		Active             bool
		Live               bool   `json:"livemode"`
		Scheme             string `json:"billing_scheme"`
		UnitAmount         *int64 `json:"unit_amount"`
		Transform          *struct {
			DivideBy int64 `json:"divide_by"`
		} `json:"transform_quantity"`
		Recurring *struct {
			Interval  string
			Count     int    `json:"interval_count"`
			UsageType string `json:"usage_type"`
		}
	}
	status, err := s.send(ctx, http.MethodGet, "/v1/prices/"+url.PathEscape(id), nil, "", &wire)
	if status == http.StatusNotFound {
		return ProviderPrice{}, ErrNoSuchPrice
	}
	if err != nil {
		return ProviderPrice{}, err
	}
	if wire.Live != s.live {
		return ProviderPrice{}, &ModeMismatch{Live: s.live}
	}
	if wire.ID != id || wire.Currency == "" || (wire.UnitAmount != nil && *wire.UnitAmount < 0) {
		return ProviderPrice{}, ErrAnomaly
	}
	out := ProviderPrice{ID: wire.ID, Active: wire.Active, Currency: strings.ToUpper(wire.Currency), UnitAmount: wire.UnitAmount,
		PerUnit: wire.Scheme == "per_unit", TransformsQuantity: wire.Transform != nil}
	if wire.Type == "recurring" && wire.Recurring != nil {
		out.Recurring, out.Interval, out.IntervalCount, out.Metered = true, wire.Recurring.Interval, wire.Recurring.Count, wire.Recurring.UsageType == "metered"
	}
	return out, nil
}

// ComparePrice lists, in plain words, every way the provider's price differs
// from what the member's page shows for a plan. It returns nil when a member
// who picks the plan is charged exactly the shown amount, in the shown
// currency, once every shown billing interval.
func ComparePrice(shown api.OfferedPrice, p ProviderPrice) []string {
	var out []string
	if !p.Active {
		out = append(out, "the price is archived at Stripe, so checkout cannot use it")
	}
	if p.Currency != shown.Currency {
		out = append(out, fmt.Sprintf("Stripe charges in %s but the member's page shows %s", p.Currency, shown.Currency))
	}
	switch {
	case !p.PerUnit || p.UnitAmount == nil:
		out = append(out, "the price has no fixed amount per subscription, for example it is tiered or lets the customer choose")
	case p.Currency == shown.Currency && *p.UnitAmount != shown.AmountMinor:
		out = append(out, fmt.Sprintf("Stripe charges %s but the member's page shows %s", amountWords(*p.UnitAmount, p.Currency), amountWords(shown.AmountMinor, shown.Currency)))
	}
	if p.TransformsQuantity {
		out = append(out, "the price divides the quantity before charging, so one subscription may not cost its unit amount")
	}
	switch {
	case !p.Recurring:
		out = append(out, "the price is a one-time charge, not a subscription")
	case p.Metered:
		out = append(out, "the price is metered, so Stripe charges for reported usage rather than the shown amount")
	case p.Interval != string(shown.BillingInterval) || p.IntervalCount != 1:
		out = append(out, fmt.Sprintf("Stripe bills %s but the member's page shows every %s", intervalWords(p.Interval, p.IntervalCount), shown.BillingInterval))
	}
	return out
}

func amountWords(amount int64, currency string) string {
	if s, err := FormatAmount(amount, currency); err == nil {
		return s
	}
	return currency + " " + strconv.FormatInt(amount, 10) + " in minor units"
}

func intervalWords(interval string, count int) string {
	if count == 1 {
		return "every " + interval
	}
	return fmt.Sprintf("every %d %ss", count, interval)
}
