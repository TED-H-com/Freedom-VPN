package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/billing"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/google/uuid"
)

func candidate(code, price string, amount int64, excluded string) billing.CheckoutCandidate {
	return billing.CheckoutCandidate{PriceRef: price, Excluded: excluded, Plan: api.OfferedPlan{
		PlanId: uuid.NewSHA1(uuid.NameSpaceOID, []byte(code)), Code: code, DeviceLimit: 3,
		Price: api.OfferedPrice{AmountMinor: amount, Currency: "TWD", BillingInterval: api.OfferedPriceBillingIntervalMonth},
	}}
}

func stripeMonthly(id string, amount int64) billing.ProviderPrice {
	return billing.ProviderPrice{ID: id, Active: true, Currency: "TWD", UnitAmount: &amount, Recurring: true, Interval: "month", IntervalCount: 1, PerUnit: true}
}

func priceLines(t *testing.T, out *bytes.Buffer) ([]priceResult, priceSummary) {
	t.Helper()
	var plans []priceResult
	var sum priceSummary
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("line %q: %v", sc.Text(), err)
		}
		switch {
		case m["plan"] != nil:
			var r priceResult
			if err := json.Unmarshal(m["plan"], &r); err != nil {
				t.Fatal(err)
			}
			plans = append(plans, r)
		case m["summary"] != nil:
			if err := json.Unmarshal(m["summary"], &sum); err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatalf("unexpected line %q", sc.Text())
		}
	}
	return plans, sum
}

// TestBILL01_PricesMarksEachOfferedPlan checks that -prices reads each
// offered plan's price once, marks match, mismatch and missing prices, does
// not read the price of a plan the member's page leaves out, lists unused
// price_ids and exits with findings.
func TestBILL01_PricesMarksEachOfferedPlan(t *testing.T) {
	var cfg string
	var read []string
	f := fakeSource{priceRead: &read,
		plans: planSet{PriceIDs: []string{"TEST-price-unused", "TEST-price-basic", "TEST-price-family", "TEST-price-gone", "TEST-price-basic"}, Candidates: []billing.CheckoutCandidate{
			candidate("basic", "TEST-price-basic", 15000, ""),
			candidate("basic-again", "TEST-price-basic", 15000, ""),
			candidate("family", "TEST-price-family", 30000, ""),
			candidate("gone", "TEST-price-gone", 100, ""),
			candidate("legacy", "TEST-price-legacy", 100, "its price is not in the members configuration's price_ids"),
		}},
		prices: map[string]billing.ProviderPrice{
			"TEST-price-basic":  stripeMonthly("TEST-price-basic", 15000),
			"TEST-price-family": stripeMonthly("TEST-price-family", 33000),
		},
	}
	var out bytes.Buffer
	err := run(context.Background(), []string{"-config", "/etc/fvpn/control.json", "-prices"}, &out, openFake(f, &cfg))
	if !errors.Is(err, errPriceFindings) {
		t.Fatalf("err = %v, want price findings", err)
	}
	if cfg != "/etc/fvpn/control.json" {
		t.Fatalf("opened %q, want the config without replay", cfg)
	}
	if !slices.Equal(read, []string{"TEST-price-basic", "TEST-price-family", "TEST-price-gone"}) {
		t.Fatalf("prices read = %v, want each offered price once", read)
	}
	plans, sum := priceLines(t, &out)
	got := map[string]priceResult{}
	for _, p := range plans {
		got[p.Code] = p
	}
	if len(plans) != 5 || got["basic"].Action != actionMatch || got["basic-again"].Action != actionMatch || len(got["basic"].Reasons) != 0 || got["basic"].Stripe == nil || *got["basic"].Stripe.UnitAmount != 15000 {
		t.Fatalf("plans = %+v", plans)
	}
	if fam := got["family"]; fam.Action != actionMismatch || !slices.Equal(fam.Reasons, []string{"Stripe charges TWD 330.00 but the member's page shows TWD 300.00"}) || fam.Shown == nil || fam.Shown.AmountMinor != 30000 {
		t.Fatalf("family = %+v", fam)
	}
	if gone := got["gone"]; gone.Action != actionMismatch || gone.Stripe != nil || !slices.Equal(gone.Reasons, []string{"Stripe has no price with this ID for the configured API key and mode"}) {
		t.Fatalf("gone = %+v", gone)
	}
	if legacy := got["legacy"]; legacy.Action != actionNotOffered || legacy.Offered || legacy.Shown != nil || !strings.Contains(legacy.Reasons[0], "price_ids") {
		t.Fatalf("legacy = %+v", legacy)
	}
	if sum.Plans != 5 || sum.Offered != 4 || sum.Match != 2 || sum.Mismatch != 2 || sum.NotOffered != 1 || !slices.Equal(sum.UnusedPriceIDs, []string{"TEST-price-unused"}) {
		t.Fatalf("summary = %+v", sum)
	}
}

// TestBILL01_PricesCleanAndEmptyOffer checks that matching prices exit
// cleanly, and that a page offering no plan is a finding of its own.
func TestBILL01_PricesCleanAndEmptyOffer(t *testing.T) {
	var cfg string
	f := fakeSource{
		plans:  planSet{PriceIDs: []string{"TEST-price-basic"}, Candidates: []billing.CheckoutCandidate{candidate("basic", "TEST-price-basic", 15000, "")}},
		prices: map[string]billing.ProviderPrice{"TEST-price-basic": stripeMonthly("TEST-price-basic", 15000)},
	}
	var out bytes.Buffer
	if err := run(context.Background(), []string{"-config", "c.json", "-prices"}, &out, openFake(f, &cfg)); err != nil {
		t.Fatalf("err = %v\n%s", err, out.String())
	}
	if _, sum := priceLines(t, &out); sum.Match != 1 || sum.UnusedPriceIDs == nil || len(sum.UnusedPriceIDs) != 0 {
		t.Fatalf("summary = %+v", sum)
	}
	f.plans = planSet{PriceIDs: []string{}, Candidates: []billing.CheckoutCandidate{candidate("basic", "TEST-price-basic", 15000, "its price is not in the members configuration's price_ids")}}
	out.Reset()
	if err := run(context.Background(), []string{"-config", "c.json", "-prices"}, &out, openFake(f, &cfg)); !errors.Is(err, errNoOffer) {
		t.Fatalf("err = %v, want no offer", err)
	}
	if _, sum := priceLines(t, &out); sum.Offered != 0 || sum.NotOffered != 1 {
		t.Fatalf("summary = %+v", sum)
	}
}

// TestBILL01_PricesFailuresPrintNothing checks that a database or provider
// failure prints nothing, and that -prices refuses the other modes' flags.
func TestBILL01_PricesFailuresPrintNothing(t *testing.T) {
	var cfg string
	boom := errors.New("TEST ONLY failure")
	plans := planSet{Candidates: []billing.CheckoutCandidate{candidate("basic", "TEST-price-basic", 15000, "")}}
	for name, f := range map[string]fakeSource{
		"plans":    {plansErr: boom},
		"provider": {plans: plans, priceErr: boom},
		"anomaly":  {plans: plans, priceErr: billing.ErrAnomaly},
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			err := run(context.Background(), []string{"-config", "c.json", "-prices"}, &out, openFake(f, &cfg))
			if err == nil || errors.Is(err, errPriceFindings) || errors.Is(err, errNoOffer) {
				t.Fatalf("err = %v, want the failure", err)
			}
			if out.Len() != 0 {
				t.Fatalf("output written after a failure: %s", out.String())
			}
		})
	}
	for _, args := range [][]string{{"-prices", "-events"}, {"-prices", "-replay"}, {"-prices", "-restore-point", "2027-01-15T03:00:00Z"}} {
		var u usageError
		if err := run(context.Background(), append([]string{"-config", "c.json"}, args...), &bytes.Buffer{}, openFake(fakeSource{}, &cfg)); !errors.As(err, &u) {
			t.Fatalf("args %v: err = %v, want usage error", args, err)
		}
	}
}
