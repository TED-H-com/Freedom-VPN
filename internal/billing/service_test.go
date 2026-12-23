package billing

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/google/uuid"
)

func TestMEM01_ReturnURLsMatchBothSessionSchemas(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile("../../contracts/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"CheckoutSessionRequest", "BillingPortalSessionRequest"} {
		for _, scheme := range []string{"https", "HTTPS", "hTTps"} {
			raw := scheme + "://portal.example.invalid/member/billing"
			request := map[string]any{"return_url": raw}
			if name == "CheckoutSessionRequest" {
				request["plan_id"] = uuid.NewString()
			}
			accepted := doc.Components.Schemas[name].Value.VisitJSON(request) == nil
			if accepted != (scheme == "https") || (ValidateReturnURLs([]string{raw}) == nil) != accepted {
				t.Errorf("%s: %s prefix disagrees with request contract", name, scheme)
			}
		}
	}
}
