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
	"github.com/TED-H-com/Freedom-VPN/pkg/api/presence"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

// TestMEM01_Revision17MemberConnection pins revision 17: MemberSelf carries
// the NetBird management address a member enters in the official NetBird app
// and the operator's member contact, so the portal never shows an example
// address to a member (§7.3, §9.4).
func TestMEM01_Revision17MemberConnection(t *testing.T) {
	doc := loadDoc(t)
	if doc.Info.Version != "1.14.0" || len(operations(t)) != 50 {
		t.Fatalf("revision 18 must be API 1.14.0 with 50 operations, got %s and %d", doc.Info.Version, len(operations(t)))
	}
	if !strings.Contains(doc.Info.Description, "Revision 17 (1.13.0)") {
		t.Fatal("info.description must record revision 17 (1.13.0)")
	}

	self := doc.Components.Schemas["MemberSelf"].Value
	if contains(self.Required, "connection") {
		t.Fatal("MemberSelf.connection must be optional so older servers stay valid")
	}
	ref := self.Properties["connection"]
	if ref == nil || ref.Ref != "#/components/schemas/MemberConnection" || ref.Value.Nullable {
		t.Fatal("MemberSelf.connection must be a non-nullable MemberConnection reference")
	}
	f, ok := reflect.TypeOf(api.MemberSelf{}).FieldByName("Connection")
	if !ok || f.Type != reflect.TypeOf(&api.MemberConnection{}) || f.Tag.Get("json") != "connection,omitempty" {
		t.Fatalf("MemberSelf.Connection wrong type or tag: %+v", f)
	}

	c := doc.Components.Schemas["MemberConnection"].Value
	if c == nil {
		t.Fatal("missing MemberConnection component")
	}
	if c.AdditionalProperties.Has == nil || *c.AdditionalProperties.Has {
		t.Error("MemberConnection must set additionalProperties: false")
	}
	if want := []string{"management_url", "support_email"}; !slices.Equal(c.Required, want) || len(c.Properties) != len(want) {
		t.Errorf("MemberConnection required = %v with %d properties, want exactly %v", c.Required, len(c.Properties), want)
	}
	m := c.Properties["management_url"].Value
	if m.Format != "uri" || m.Pattern != "^https://[^/?#@]+$" || m.Nullable || m.MaxLength == nil || *m.MaxLength != 2048 {
		t.Fatal("management_url must be a non-null HTTPS scheme and host of at most 2048 characters")
	}
	// The support address has the same shape as the member's own email.
	e := c.Properties["support_email"].Value
	own := self.Properties["email"].Value
	if e.Format != "email" || !e.Nullable || e.MaxLength == nil || *e.MaxLength != *own.MaxLength {
		t.Fatal("support_email must be a nullable email shaped like MemberSelf.email")
	}
}

func TestMEM01_Revision17ConnectionPresence(t *testing.T) {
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
	// A revision 16 body without connection still decodes and re-encodes without it.
	old := decode("MemberSelf.checkout.json")
	if old.Connection != nil {
		t.Fatal("MemberSelf.checkout.json has no connection block")
	}
	out, err := json.Marshal(old)
	if err != nil || bytes.Contains(out, []byte(`"connection"`)) {
		t.Fatalf("absent connection must stay absent: %s %v", out, err)
	}
	v := decode("MemberSelf.connection.json")
	if v.Connection == nil || v.Connection.ManagementUrl != "https://netbird.example.com" {
		t.Fatalf("MemberSelf.connection.json connection = %+v", v.Connection)
	}
	if got, err := v.Connection.SupportEmail.Get(); err != nil || got != "support@example.com" {
		t.Fatalf("support_email = %q %v", got, err)
	}
	// No contact address encodes as null; an unset one fails to encode rather
	// than dropping the required member.
	none, err := json.Marshal(api.MemberConnection{ManagementUrl: "https://netbird.example.com", SupportEmail: presence.NewNullNullable[openapi_types.Email]()})
	if err != nil || !bytes.Contains(none, []byte(`"support_email":null`)) {
		t.Fatalf("a null support_email must encode as null: %s %v", none, err)
	}
	if unset, err := json.Marshal(api.MemberConnection{ManagementUrl: "https://netbird.example.com"}); err == nil {
		t.Fatalf("an unset support_email must fail to encode, got %s", unset)
	}
}
