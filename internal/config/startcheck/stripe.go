package startcheck

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/billing"
	"github.com/TED-H-com/Freedom-VPN/internal/config"
)

// StripePriceLater is what does not work while Stripe accepts the key but a
// price in price_ids fails its check.
const StripePriceLater = "a member's checkout for a plan with one of those prices fails"

// priceProblems is the failure for prices a checkout cannot sell.
type priceProblems []billing.PriceProblem

func (p priceProblems) Error() string {
	parts := make([]string, len(p))
	for i, q := range p {
		parts[i] = fmt.Sprintf("price_ids[%d] %s", q.Index, q.Why)
	}
	return strings.Join(parts, "; ")
}

// Stripe reads each price in price_ids from Stripe once with the key in
// api_key_file, as a member's checkout names one: it shows that this host
// reaches Stripe and trusts its certificate, that Stripe accepts the key in
// the configured live_mode and that a checkout can sell each price. It
// changes nothing at Stripe. m is setting's loaded members configuration, or
// nil when the file did not pass its own check, which skips this one, as a
// key or webhook secret file that failed its check does. A failure says in
// words what Stripe answered, names a price by its place in price_ids and
// never prints the key or anything Stripe sent. A start does not call Stripe,
// so a failed result carries what does not work meanwhile: later when Stripe
// refused the key or did not answer, StripePriceLater when only prices
// failed. client reaches Stripe; nil uses the client a start uses.
func Stripe(ctx context.Context, setting string, m *config.Members, client *http.Client, later string) Result {
	label := "Stripe (" + setting + ")"
	if m == nil || m.LiveMode == nil {
		return Skipped(label, setting+" did not pass its check")
	}
	if billing.CheckSecretFile(m.APIKeyFile) != nil {
		return Skipped(label, "api_key_file in "+setting+" did not pass its check")
	}
	for _, path := range m.WebhookSecretFiles {
		if billing.CheckSecretFile(path) != nil {
			return Skipped(label, "webhook_secret_files in "+setting+" did not pass its check")
		}
	}
	s, err := billing.NewStripe(billing.StripeConfig{APIKeyFile: m.APIKeyFile, WebhookSecretFiles: m.WebhookSecretFiles, Client: client,
		LiveMode: *m.LiveMode, PortalSessionTTL: time.Duration(m.PortalTTLSeconds) * time.Second})
	if err != nil {
		return Skipped(label, "the Stripe settings in "+setting+" did not pass their check")
	}
	r := Run(label, func() error {
		problems, err := s.CheckPrices(ctx, m.PriceIDs)
		switch {
		case ctx.Err() != nil:
			return errors.New("the check was stopped before Stripe answered")
		case err != nil:
			return errors.New(billing.Words(err))
		case len(problems) > 0:
			return priceProblems(problems)
		}
		return nil
	})
	var prices priceProblems
	switch {
	case r.Err == nil:
	case errors.As(r.Err, &prices):
		r.Later = StripePriceLater
	default:
		r.Later = later
	}
	return r
}
