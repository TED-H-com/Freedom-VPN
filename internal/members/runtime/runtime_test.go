package runtime

import (
	"encoding/json"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
)

// TestMEM01_ConnectionFromMemberSettings proves that members are told the
// NetBird management address, the scheme and host of netbird_url without its
// /api path, and the operator's contact address only when one is configured.
func TestMEM01_ConnectionFromMemberSettings(t *testing.T) {
	for _, tc := range []struct {
		name string
		c    config.Members
		want string
	}{
		{"with contact", config.Members{NetBirdURL: "https://netbird.example.com/api", SupportEmail: "support@example.com"}, `{"management_url":"https://netbird.example.com","support_email":"support@example.com"}`},
		{"port and no contact", config.Members{NetBirdURL: "https://netbird.example.com:8443/api/"}, `{"management_url":"https://netbird.example.com:8443","support_email":null}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := json.Marshal(Connection(tc.c))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Fatalf("connection = %s, want %s", got, tc.want)
			}
		})
	}
}
