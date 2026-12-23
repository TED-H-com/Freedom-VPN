package billing

import (
	"context"
	"errors"
)

// PriceProblem is what keeps a member's checkout from selling one configured
// price: Index is its place in price_ids and Why says it in words.
type PriceProblem struct {
	Index int
	Why   string
}

// CheckPrices reads each price in ids from Stripe once, as a member's
// checkout names one, and lists what keeps a checkout from selling each: a
// price Stripe does not have for this key, an archived price, a one-time
// price (checkout starts a subscription) or a metered one (checkout buys a
// quantity of 1, which Stripe refuses for a metered price). It changes
// nothing at Stripe. err is set instead when Stripe refused the key, did not
// answer or answered from the other mode, which every read would meet, so
// the reads stop there; Words says it. It never keeps or returns anything
// Stripe sent beyond these facts.
func (s *Stripe) CheckPrices(ctx context.Context, ids []string) ([]PriceProblem, error) {
	var out []PriceProblem
	for i, id := range ids {
		p, err := s.FetchPrice(ctx, id)
		var failure *ProviderFailure
		var mode *ModeMismatch
		why := ""
		switch {
		case errors.As(err, &failure), errors.As(err, &mode):
			return nil, err
		case !validExternal(id):
			why = "is not a price ID Stripe could have"
		case errors.Is(err, ErrNoSuchPrice):
			why = "is not a price Stripe has for the key in api_key_file, so it may belong to the other mode or to another account"
		case err != nil:
			why = "got an answer from Stripe that is not a price"
		case !p.Active:
			why = "is archived in Stripe, so a checkout cannot sell it"
		case !p.Recurring:
			why = "is a one-time price, but a member's checkout starts a subscription"
		case p.Metered:
			why = "is a metered price, but a member's checkout buys a quantity of 1, which Stripe refuses for a metered price"
		}
		if why != "" {
			out = append(out, PriceProblem{Index: i, Why: why})
		}
	}
	return out, nil
}
