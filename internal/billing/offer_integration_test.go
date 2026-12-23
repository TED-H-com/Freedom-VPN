//go:build integration

package billing

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/google/uuid"
)

// The plans a member is offered are exactly the plans checkout accepts: the
// active revision of each plan, priced with the configured provider and
// allowed by the price allowlist. Every offered plan starts a checkout with an
// offered return URL, and every plan left out is refused (§16.2, §18.4).
func TestMEM01_OfferListsExactlyWhatCheckoutAccepts(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.s.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	type seeded struct {
		code     string
		provider *string
		price    string
		limit    int
		amount   int64
		interval string
		active   bool
	}
	fake, stripe := "fake", "stripe"
	ids := map[string]uuid.UUID{}
	for _, p := range []seeded{
		{"yearly", &fake, "price-yearly", 3, 5000, "year", true},
		{"family", &fake, "price-family", 5, 900, "month", true},
		{"basic", &fake, "price-basic", 1, 500, "month", true},
		{"other-provider", &stripe, "price-stripe", 3, 100, "month", true},
		{"manual", nil, "", 3, 100, "month", true},
		{"draft", &fake, "price-draft", 3, 100, "month", false},
	} {
		plan, revision := uuid.New(), uuid.New()
		ids[p.code] = plan
		var priceRef *string
		priceProvider := "fake"
		if p.provider != nil {
			priceRef, priceProvider = &p.price, *p.provider
		}
		payload := fmt.Sprintf(`{"display_name":{"zh-TW":"測試 %s","en":"Test %s"},"device_limit":%d,"price":{"amount_minor":%d,"currency":"TWD","billing_interval":%q,"provider":%q,"provider_price_ref":"x"}}`, p.code, p.code, p.limit, p.amount, p.interval, priceProvider)
		exec(`INSERT INTO plans(id,code) VALUES($1,$2)`, plan, p.code)
		exec(`INSERT INTO plan_revisions(id,plan_id,revision,device_limit,provider,provider_price_ref,schema_version,payload) VALUES($1,$2,1,$3,$4,$5,1,$6)`, revision, plan, p.limit, p.provider, priceRef, payload)
		if p.active {
			exec(`UPDATE plans SET resource_version=resource_version+1,active_revision_id=$2 WHERE id=$1`, plan, revision)
		}
	}

	offer, err := f.s.Offer(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	for _, p := range offer.Plans {
		codes = append(codes, p.Code)
	}
	// The fixture's own plan has an empty stored payload, so the member could
	// not read its name or price; it is left out with the rest.
	if !slices.Equal(codes, []string{"basic", "family", "yearly"}) {
		t.Fatalf("offered %v, want cheapest monthly first then yearly", codes)
	}
	if !slices.Equal(offer.ReturnUrls, f.s.Config.ReturnURLs) {
		t.Fatalf("return URLs %v, want %v", offer.ReturnUrls, f.s.Config.ReturnURLs)
	}
	family := offer.Plans[1]
	if family.PlanId != ids["family"] || family.DeviceLimit != 5 || family.DisplayName.ZhTW != "測試 family" || family.Price != (api.OfferedPrice{AmountMinor: 900, Currency: "TWD", BillingInterval: api.OfferedPriceBillingIntervalMonth}) {
		t.Fatalf("family = %+v", family)
	}

	member := uuid.New()
	exec(`INSERT INTO members(id) VALUES($1)`, member)
	for _, p := range offer.Plans {
		if _, err = f.s.Checkout(ctx, command("member", member), p.PlanId, offer.ReturnUrls[0]); err != nil {
			t.Fatalf("offered plan %s: checkout %v", p.Code, err)
		}
	}
	for _, code := range []string{"other-provider", "manual", "draft"} {
		if _, err = f.s.Checkout(ctx, command("member", member), ids[code], offer.ReturnUrls[0]); err == nil {
			t.Fatalf("plan %s is not offered but checkout accepted it", code)
		}
	}

	// The price allowlist narrows both the offer and checkout the same way.
	f.s.Config.AllowedPriceIDs = []string{"price-basic", "price-yearly"}
	if offer, err = f.s.Offer(ctx); err != nil {
		t.Fatal(err)
	}
	codes = codes[:0]
	for _, p := range offer.Plans {
		codes = append(codes, p.Code)
	}
	if !slices.Equal(codes, []string{"basic", "yearly"}) {
		t.Fatalf("with a price allowlist offered %v", codes)
	}
	if _, err = f.s.Checkout(ctx, command("member", member), ids["family"], offer.ReturnUrls[0]); !errors.Is(err, ErrPayload) {
		t.Fatalf("family outside the price allowlist: checkout %v, want ErrPayload", err)
	}

	// No plan to sell still answers with an empty list, never null.
	f.s.Config.AllowedPriceIDs = []string{}
	if offer, err = f.s.Offer(ctx); err != nil || offer.Plans == nil || len(offer.Plans) != 0 {
		t.Fatalf("empty allowlist: %+v %v", offer.Plans, err)
	}
}

func TestMEM01_OfferBoundsReturnURLs(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	cfg := f.s.Config
	cfg.ReturnURLs = nil
	for i := range MaxOfferedReturnURLs {
		cfg.ReturnURLs = append(cfg.ReturnURLs, fmt.Sprintf("https://portal%d.example.invalid/member/billing", i))
	}
	s, err := NewService(f.s.Pool, f.fake, f.s.Vault, f.s.Entitlements, cfg)
	if err != nil {
		t.Fatal(err)
	}
	offer, err := s.Offer(ctx)
	if err != nil || !slices.Equal(offer.ReturnUrls, cfg.ReturnURLs) {
		t.Fatalf("offer differs from complete allowlist: %v", err)
	}
	buyer := uuid.New()
	if _, err := s.Pool.Exec(ctx, `INSERT INTO members(id) VALUES($1)`, buyer); err != nil {
		t.Fatal(err)
	}
	for _, u := range offer.ReturnUrls {
		if _, err = s.ReserveCheckout(ctx, command("member", buyer), f.plan, u); err != nil {
			t.Fatal(err)
		}
		if _, err = s.Portal(ctx, command("member", f.member), u); err != nil {
			t.Fatal(err)
		}
	}
	const extra = "https://extra.example.invalid/member/billing"
	if _, err = s.ReserveCheckout(ctx, command("member", buyer), f.plan, extra); !errors.Is(err, ErrReturnURL) {
		t.Fatalf("checkout: %v", err)
	}
	if _, err = s.Portal(ctx, command("member", f.member), extra); !errors.Is(err, ErrReturnURL) {
		t.Fatalf("portal: %v", err)
	}
	cfg.ReturnURLs = append(cfg.ReturnURLs, extra)
	if _, err = NewService(f.s.Pool, f.fake, f.s.Vault, f.s.Entitlements, cfg); !errors.Is(err, ErrReturnURL) {
		t.Fatalf("accepted overlong allowlist: %v", err)
	}
}

// TestMEM01_CheckoutCandidatesSayWhyAPlanIsLeftOut checks that every active
// priced plan is listed in code order, that each one Offer leaves out says
// why, and that the member's page stops at MaxOfferedPlans.
func TestMEM01_CheckoutCandidatesSayWhyAPlanIsLeftOut(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	seed := func(code, price string, limit int, payload string) {
		t.Helper()
		plan, revision := uuid.New(), uuid.New()
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO plans(id,code) VALUES($1,$2)`, []any{plan, code}},
			{`INSERT INTO plan_revisions(id,plan_id,revision,device_limit,provider,provider_price_ref,schema_version,payload) VALUES($1,$2,1,$3,'fake',$4,1,$5)`, []any{revision, plan, limit, price, payload}},
			{`UPDATE plans SET resource_version=resource_version+1,active_revision_id=$2 WHERE id=$1`, []any{plan, revision}},
		} {
			if _, err := f.s.Pool.Exec(ctx, q.sql, q.args...); err != nil {
				t.Fatal(err)
			}
		}
	}
	price := func(name string, amount int64, currency, interval string) string {
		return fmt.Sprintf(`{"display_name":{"zh-TW":%q},"price":{"amount_minor":%d,"currency":%q,"billing_interval":%q,"provider":"fake","provider_price_ref":"x"}}`, name, amount, currency, interval)
	}
	seed("a-unreadable", "price-a", 3, `{"price":"TEST ONLY"}`)
	seed("b-no-device", "price-b", 0, price("測試", 100, "TWD", "month"))
	seed("c-negative", "price-c", 3, price("測試", -1, "TWD", "month"))
	seed("d-weekly", "price-d", 3, price("測試", 100, "TWD", "week"))
	seed("e-no-name", "price-e", 3, price("", 100, "TWD", "month"))
	seed("f-krona", "price-f", 3, price("測試", 100, "ISK", "month"))
	seed("g-outside", "price-outside", 3, price("測試", 100, "TWD", "month"))
	for i := range MaxOfferedPlans + 1 {
		seed(fmt.Sprintf("h-%02d", i), fmt.Sprintf("price-h-%02d", i), 3, price("測試", int64(100+i), "TWD", "month"))
	}
	f.s.Config.AllowedPriceIDs = nil
	allowed := []string{"price-a", "price-b", "price-c", "price-d", "price-e", "price-f", "test-price"}
	for i := range MaxOfferedPlans + 1 {
		allowed = append(allowed, fmt.Sprintf("price-h-%02d", i))
	}
	got, err := CheckoutCandidates(ctx, f.s.Pool, "fake", allowed)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"a-unreadable": "its stored plan cannot be read",
		"b-no-device":  "its device limit is outside 1 to 100",
		"c-negative":   "its stored amount is negative",
		"d-weekly":     "its stored billing interval is neither month nor year",
		"e-no-name":    "it has no zh-TW name",
		"f-krona":      "its stored currency is not one billing supports",
		"g-outside":    "its price is not in the members configuration's price_ids",
		"h-50":         "the member's page lists the first 50 offered plans in code order only",
		// The fixture's own plan stores an empty payload.
		"test": "its stored billing interval is neither month nor year",
	}
	var codes []string
	offered := 0
	for _, c := range got {
		codes = append(codes, c.Plan.Code)
		if c.Excluded != want[c.Plan.Code] {
			t.Fatalf("%s: excluded %q, want %q", c.Plan.Code, c.Excluded, want[c.Plan.Code])
		}
		if c.Excluded == "" {
			offered++
		}
	}
	if !slices.IsSorted(codes) || len(codes) != 7+MaxOfferedPlans+1+1 || offered != MaxOfferedPlans {
		t.Fatalf("listed %d plans, %d offered, sorted %t: %v", len(codes), offered, slices.IsSorted(codes), codes)
	}
	if c := got[slices.Index(codes, "h-07")]; c.PriceRef != "price-h-07" || c.Plan.Price != (api.OfferedPrice{AmountMinor: 107, Currency: "TWD", BillingInterval: api.OfferedPriceBillingIntervalMonth}) {
		t.Fatalf("h-07 = %+v", c)
	}

	// Offer lists exactly the candidates without a reason.
	f.s.Config.AllowedPriceIDs = allowed
	offer, err := f.s.Offer(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(offer.Plans) != MaxOfferedPlans || slices.ContainsFunc(offer.Plans, func(p api.OfferedPlan) bool { return p.Code == "h-50" }) {
		t.Fatalf("offered %d plans, want the first %d", len(offer.Plans), MaxOfferedPlans)
	}
}
