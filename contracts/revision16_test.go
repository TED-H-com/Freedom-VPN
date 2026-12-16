package contracts

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/pkg/api"
)

// TestMEM01_Revision16MemberCheckoutOptions pins revision 16: MemberSelf
// carries what a member checkout accepts, so the portal never sends a plan or
// return address the server did not offer (§16.2, §18.4).
func TestMEM01_Revision16MemberCheckoutOptions(t *testing.T) {
	doc := loadDoc(t)
	// Revision 17 advances info.version to 1.13.0 with the operation count at 50. This test still pins revision 16's decisions.
	if doc.Info.Version != "1.13.0" || len(operations(t)) != 50 {
		t.Fatalf("revision 17 must be API 1.13.0 with 50 operations, got %s and %d", doc.Info.Version, len(operations(t)))
	}
	if !strings.Contains(doc.Info.Description, "Revision 16 (1.12.0)") {
		t.Fatal("info.description must record revision 16 (1.12.0)")
	}

	self := doc.Components.Schemas["MemberSelf"].Value
	if contains(self.Required, "checkout") {
		t.Fatal("MemberSelf.checkout must be optional so older servers stay valid")
	}
	ref := self.Properties["checkout"]
	if ref == nil || ref.Ref != "#/components/schemas/MemberCheckoutOptions" || ref.Value.Nullable {
		t.Fatal("MemberSelf.checkout must be a non-nullable MemberCheckoutOptions reference")
	}
	f, ok := reflect.TypeOf(api.MemberSelf{}).FieldByName("Checkout")
	if !ok || f.Type != reflect.TypeOf(&api.MemberCheckoutOptions{}) || f.Tag.Get("json") != "checkout,omitempty" {
		t.Fatalf("MemberSelf.Checkout wrong type or tag: %+v", f)
	}

	for name, want := range map[string][]string{
		"MemberCheckoutOptions": {"plans", "return_urls"},
		"OfferedPlan":           {"plan_id", "code", "display_name", "device_limit", "price"},
		"OfferedPrice":          {"amount_minor", "currency", "billing_interval"},
	} {
		s := doc.Components.Schemas[name].Value
		if s == nil {
			t.Fatalf("missing %s component", name)
		}
		if s.AdditionalProperties.Has == nil || *s.AdditionalProperties.Has {
			t.Errorf("%s must set additionalProperties: false", name)
		}
		if !slices.Equal(s.Required, want) || len(s.Properties) != len(want) {
			t.Errorf("%s required = %v with %d properties, want exactly %v", name, s.Required, len(s.Properties), want)
		}
	}
	// The provider and its price reference stay on the operator side.
	for _, name := range []string{"OfferedPlan", "OfferedPrice"} {
		for _, hidden := range []string{"provider", "provider_price_ref"} {
			if doc.Components.Schemas[name].Value.Properties[hidden] != nil {
				t.Errorf("%s must not carry %s", name, hidden)
			}
		}
	}
	urls := doc.Components.Schemas["MemberCheckoutOptions"].Value.Properties["return_urls"].Value
	if urls.MinItems != 1 || urls.MaxItems == nil || *urls.MaxItems != 16 || urls.Items.Value.Pattern != "^https://" {
		t.Fatal("return_urls must hold 1 to 16 HTTPS URLs")
	}
	// The return URL item matches what the session requests accept.
	req := doc.Components.Schemas["CheckoutSessionRequest"].Value.Properties["return_url"].Value
	if item := urls.Items.Value; item.Format != req.Format || item.Pattern != req.Pattern || *item.MaxLength != *req.MaxLength {
		t.Fatal("return_urls items must match CheckoutSessionRequest.return_url")
	}
	plans := doc.Components.Schemas["MemberCheckoutOptions"].Value.Properties["plans"].Value
	if plans.MinItems != 0 || plans.MaxItems == nil || *plans.MaxItems != 50 {
		t.Fatal("plans may be empty and holds at most 50 entries")
	}
	interval := doc.Components.Schemas["OfferedPrice"].Value.Properties["billing_interval"].Value.Enum
	if !reflect.DeepEqual(interval, doc.Components.Schemas["PlanPrice"].Value.Properties["billing_interval"].Value.Enum) {
		t.Fatal("OfferedPrice.billing_interval must match PlanPrice.billing_interval")
	}
}

func TestMEM01_Revision16CheckoutPresence(t *testing.T) {
	decode := func(file string) api.MemberSelf {
		t.Helper()
		raw, err := os.ReadFile("examples/valid/" + file)
		if err != nil {
			t.Fatal(err)
		}
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		var v api.MemberSelf
		if err := d.Decode(&v); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		return v
	}
	// A revision 15 body without checkout still decodes and re-encodes without it.
	old := decode("MemberSelf.json")
	if old.Checkout != nil {
		t.Fatal("MemberSelf.json has no checkout block")
	}
	out, err := json.Marshal(old)
	if err != nil || bytes.Contains(out, []byte(`"checkout"`)) {
		t.Fatalf("absent checkout must stay absent: %s %v", out, err)
	}
	v := decode("MemberSelf.checkout.json")
	if v.Checkout == nil || len(v.Checkout.Plans) != 2 || len(v.Checkout.ReturnUrls) != 1 {
		t.Fatalf("MemberSelf.checkout.json checkout = %+v", v.Checkout)
	}
	if p := v.Checkout.Plans[0]; p.Code != "standard" || p.DeviceLimit != 3 || p.Price.AmountMinor != 15000 || p.Price.Currency != "TWD" || !p.Price.BillingInterval.Valid() {
		t.Fatalf("first offered plan = %+v", p)
	}
	// An empty plans list encodes as [] so the portal can tell "nothing to buy"
	// from an older server.
	empty, err := json.Marshal(api.MemberCheckoutOptions{Plans: []api.OfferedPlan{}, ReturnUrls: []string{"https://portal.example.com/member/billing"}})
	if err != nil || !bytes.Contains(empty, []byte(`"plans":[]`)) {
		t.Fatalf("empty plans must encode as []: %s %v", empty, err)
	}
}
