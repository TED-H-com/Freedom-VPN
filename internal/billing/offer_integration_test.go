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
	f.s.Config.ReturnURLs = nil
	for i := range MaxOfferedReturnURLs + 4 {
		f.s.Config.ReturnURLs = append(f.s.Config.ReturnURLs, fmt.Sprintf("https://portal%d.example.invalid/member/billing", i))
	}
	offer, err := f.s.Offer(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(offer.ReturnUrls) != MaxOfferedReturnURLs || offer.ReturnUrls[0] != f.s.Config.ReturnURLs[0] {
		t.Fatalf("return URLs %d, want the first %d in configured order", len(offer.ReturnUrls), MaxOfferedReturnURLs)
	}
}
