package billing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// TestBILL01_CheckPricesListsWhatKeepsACheckoutFromSellingEachPrice checks
// that CheckPrices reads each configured price once with a GET and names, by
// place, each one Stripe does not have, has archived, sells once or meters,
// and that a refused key or the other mode stops the reads with an error
// Words can say.
func TestBILL01_CheckPricesListsWhatKeepsACheckoutFromSellingEachPrice(t *testing.T) {
	var asked []string
	status := http.StatusOK
	s, _ := stripeTest(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path)
		if status != http.StatusOK {
			http.Error(w, `{"error":{"message":"TEST ONLY secret detail"}}`, status)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/v1/prices/")
		switch id {
		case "test-price-month":
			fmt.Fprint(w, priceJSON(id, false, ""))
		case "test-price-archived":
			fmt.Fprint(w, strings.Replace(priceJSON(id, false, ""), `"active":true`, `"active":false`, 1))
		case "test-price-once":
			fmt.Fprintf(w, `{"id":%q,"active":true,"billing_scheme":"per_unit","currency":"twd","livemode":false,"type":"one_time","unit_amount":15000}`, id)
		case "test-price-metered":
			fmt.Fprint(w, strings.Replace(priceJSON(id, false, ""), `"licensed"`, `"metered"`, 1))
		case "test-price-live":
			fmt.Fprint(w, priceJSON(id, true, ""))
		case "test-price-other":
			fmt.Fprint(w, priceJSON("test-price-month", false, ""))
		default:
			http.Error(w, `{"error":{"code":"resource_missing"}}`, http.StatusNotFound)
		}
	}))
	ctx := context.Background()
	ids := []string{"test-price-month", "test-price-gone", "test-price-archived", "test-price-once", "test-price-metered", "test-price-other", "bad\nid"}
	got, err := s.CheckPrices(ctx, ids)
	if err != nil {
		t.Fatal(err)
	}
	want := []PriceProblem{
		{1, "is not a price Stripe has for the key in api_key_file, so it may belong to the other mode or to another account"},
		{2, "is archived in Stripe, so a checkout cannot sell it"},
		{3, "is a one-time price, but a member's checkout starts a subscription"},
		{4, "is a metered price, but a member's checkout buys a quantity of 1, which Stripe refuses for a metered price"},
		{5, "got an answer from Stripe that is not a price"},
		{6, "is not a price ID Stripe could have"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("problems = %+v\nwant %+v", got, want)
	}
	wantAsked := []string{"GET /v1/prices/test-price-month", "GET /v1/prices/test-price-gone", "GET /v1/prices/test-price-archived", "GET /v1/prices/test-price-once", "GET /v1/prices/test-price-metered", "GET /v1/prices/test-price-other"}
	if !slices.Equal(asked, wantAsked) {
		t.Fatalf("requests = %v, want %v", asked, wantAsked)
	}
	if got, err = s.CheckPrices(ctx, []string{"test-price-month"}); err != nil || got != nil {
		t.Fatalf("a sellable price: problems = %+v, err = %v", got, err)
	}

	asked = nil
	if got, err = s.CheckPrices(ctx, []string{"test-price-live", "test-price-month"}); got != nil || !errors.Is(err, ErrAnomaly) || !strings.Contains(Words(err), "live_mode is false") {
		t.Fatalf("other mode: problems = %+v, err = %v (%s)", got, err, Words(err))
	}
	if len(asked) != 1 {
		t.Fatalf("other mode read %d prices, want 1", len(asked))
	}
	for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests, http.StatusBadGateway} {
		status, asked = code, nil
		got, err = s.CheckPrices(ctx, []string{"test-price-month", "test-price-gone"})
		var f *ProviderFailure
		if got != nil || !errors.As(err, &f) || f.Status != code || strings.Contains(Words(err), "TEST ONLY") || len(asked) != 1 {
			t.Fatalf("HTTP %d: problems = %+v, err = %v, %d reads", code, got, err, len(asked))
		}
	}
}
