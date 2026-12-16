package billing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/pkg/api"
)

func priceJSON(id string, live bool, extra string) string {
	return fmt.Sprintf(`{"id":%q,"object":"price","active":true,"billing_scheme":"per_unit","currency":"twd","livemode":%t,"type":"recurring","unit_amount":15000,"recurring":{"interval":"month","interval_count":1,"usage_type":"licensed"},"transform_quantity":null%s}`, id, live, extra)
}

// TestBILL01_FetchPriceReadsWhatCheckoutCharges checks that FetchPrice asks
// for the escaped price ID with a GET and maps the facts a comparison needs.
func TestBILL01_FetchPriceReadsWhatCheckoutCharges(t *testing.T) {
	var asked []string
	s, _ := stripeTest(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.EscapedPath())
		switch r.URL.Path {
		case "/v1/prices/test-price-month":
			fmt.Fprint(w, priceJSON("test-price-month", false, ""))
		case "/v1/prices/test price/tiered":
			fmt.Fprint(w, `{"id":"test price/tiered","active":false,"billing_scheme":"tiered","currency":"usd","livemode":false,"type":"one_time","unit_amount":null,"transform_quantity":{"divide_by":10,"round":"up"}}`)
		default:
			http.Error(w, `{"error":{"code":"resource_missing"}}`, http.StatusNotFound)
		}
	}))
	ctx := context.Background()
	got, err := s.FetchPrice(ctx, "test-price-month")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "test-price-month" || !got.Active || got.Currency != "TWD" || got.UnitAmount == nil || *got.UnitAmount != 15000 ||
		!got.Recurring || got.Interval != "month" || got.IntervalCount != 1 || !got.PerUnit || got.Metered || got.TransformsQuantity {
		t.Fatalf("price = %+v", got)
	}
	got, err = s.FetchPrice(ctx, "test price/tiered")
	if err != nil {
		t.Fatal(err)
	}
	if got.Active || got.Currency != "USD" || got.UnitAmount != nil || got.Recurring || got.PerUnit || !got.TransformsQuantity {
		t.Fatalf("tiered one-time price = %+v", got)
	}
	if _, err = s.FetchPrice(ctx, "test-price-gone"); !errors.Is(err, ErrNoSuchPrice) {
		t.Fatalf("missing price: err = %v, want ErrNoSuchPrice", err)
	}
	want := []string{"GET /v1/prices/test-price-month", "GET /v1/prices/test%20price%2Ftiered", "GET /v1/prices/test-price-gone"}
	if !slices.Equal(asked, want) {
		t.Fatalf("requests = %v, want %v", asked, want)
	}
}

// TestBILL01_FetchPriceRefusesAnotherModeOrID checks that an answer for
// another mode or another price, an empty ID or a provider failure is an
// error, never a price to compare.
func TestBILL01_FetchPriceRefusesAnotherModeOrID(t *testing.T) {
	for name, body := range map[string]string{
		"live price in test mode": priceJSON("test-price", true, ""),
		"another price":           priceJSON("test-price-other", false, ""),
		"no currency":             strings.Replace(priceJSON("test-price", false, ""), `"currency":"twd"`, `"currency":""`, 1),
		"negative amount":         strings.Replace(priceJSON("test-price", false, ""), `"unit_amount":15000`, `"unit_amount":-1`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := stripeTest(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
			if p, err := s.FetchPrice(context.Background(), "test-price"); !errors.Is(err, ErrAnomaly) {
				t.Fatalf("price = %+v, err = %v, want ErrAnomaly", p, err)
			}
		})
	}
	s, _ := stripeTest(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"message":"TEST ONLY"}}`, http.StatusUnauthorized)
	}))
	if _, err := s.FetchPrice(context.Background(), "test-price"); !errors.Is(err, ErrProvider) || errors.Is(err, ErrNoSuchPrice) {
		t.Fatalf("provider error = %v, want ErrProvider", err)
	}
	if _, err := s.FetchPrice(context.Background(), " "); !errors.Is(err, ErrPayload) {
		t.Fatalf("blank ID = %v, want ErrPayload", err)
	}
}

// TestBILL01_ComparePriceNamesEveryDifference checks that a matching price
// gives no reason and that each way a checkout would charge something other
// than the member's page shows is named.
func TestBILL01_ComparePriceNamesEveryDifference(t *testing.T) {
	amount := func(v int64) *int64 { return &v }
	shown := api.OfferedPrice{AmountMinor: 15000, Currency: "TWD", BillingInterval: api.OfferedPriceBillingIntervalMonth}
	match := ProviderPrice{ID: "test-price", Active: true, Currency: "TWD", UnitAmount: amount(15000), Recurring: true, Interval: "month", IntervalCount: 1, PerUnit: true}
	if got := ComparePrice(shown, match); got != nil {
		t.Fatalf("matching price: %v", got)
	}
	for name, tc := range map[string]struct {
		change func(*ProviderPrice)
		want   []string
	}{
		"archived":         {func(p *ProviderPrice) { p.Active = false }, []string{"the price is archived at Stripe, so checkout cannot use it"}},
		"amount":           {func(p *ProviderPrice) { p.UnitAmount = amount(18000) }, []string{"Stripe charges TWD 180.00 but the member's page shows TWD 150.00"}},
		"currency":         {func(p *ProviderPrice) { p.Currency = "USD" }, []string{"Stripe charges in USD but the member's page shows TWD"}},
		"interval":         {func(p *ProviderPrice) { p.Interval = "year" }, []string{"Stripe bills every year but the member's page shows every month"}},
		"interval count":   {func(p *ProviderPrice) { p.IntervalCount = 3 }, []string{"Stripe bills every 3 months but the member's page shows every month"}},
		"one-time":         {func(p *ProviderPrice) { p.Recurring, p.Interval, p.IntervalCount = false, "", 0 }, []string{"the price is a one-time charge, not a subscription"}},
		"metered":          {func(p *ProviderPrice) { p.Metered = true }, []string{"the price is metered, so Stripe charges for reported usage rather than the shown amount"}},
		"tiered":           {func(p *ProviderPrice) { p.PerUnit, p.UnitAmount = false, nil }, []string{"the price has no fixed amount per subscription, for example it is tiered or lets the customer choose"}},
		"transform":        {func(p *ProviderPrice) { p.TransformsQuantity = true }, []string{"the price divides the quantity before charging, so one subscription may not cost its unit amount"}},
		"unknown currency": {func(p *ProviderPrice) { p.Currency, p.UnitAmount = "ISK", amount(100) }, []string{"Stripe charges in ISK but the member's page shows TWD"}},
	} {
		t.Run(name, func(t *testing.T) {
			p := match
			tc.change(&p)
			if got := ComparePrice(shown, p); !slices.Equal(got, tc.want) {
				t.Fatalf("reasons = %q, want %q", got, tc.want)
			}
		})
	}
}
