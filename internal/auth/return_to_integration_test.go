//go:build integration

package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/google/uuid"
)

// TestAUTH01_TheLoginFlowKeepsItsReturnPath: the page that asked for sign-in
// survives the round trip through oidc_login_flows, an empty one is stored as
// NULL, and the column refuses anything that is not a portal path.
func TestAUTH01_TheLoginFlowKeepsItsReturnPath(t *testing.T) {
	pool := dbtest.New(t)
	store := PostgresStore{Pool: pool}
	exp := time.Now().UTC().Add(time.Minute)
	for _, tc := range []struct{ state, returnTo string }{
		{"with-page", "/member/devices?page=2#top"},
		{"without-page", ""},
	} {
		if err := store.SaveFlow(t.Context(), Flow{State: tc.state, Browser: "browser-" + tc.state, Nonce: "n", Verifier: "v", Role: Member, ReturnTo: tc.returnTo, Expires: exp}); err != nil {
			t.Fatal(err)
		}
		var stored *string
		if err := pool.QueryRow(t.Context(), `SELECT return_to FROM oidc_login_flows WHERE state_hash=$1`, digest(tc.state)).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if (tc.returnTo == "") != (stored == nil) || (stored != nil && *stored != tc.returnTo) {
			t.Fatalf("%s: stored return_to %v, want %q (empty as NULL)", tc.state, stored, tc.returnTo)
		}
		got, err := store.ConsumeFlow(t.Context(), tc.state, "browser-"+tc.state)
		if err != nil {
			t.Fatal(err)
		}
		if got.ReturnTo != tc.returnTo || got.Role != Member {
			t.Fatalf("%s: ConsumeFlow = (return_to %q, role %q), want (%q, member)", tc.state, got.ReturnTo, got.Role, tc.returnTo)
		}
	}
	for _, bad := range []string{"", "member", "//evil.example/", "/\\evil.example/", "/" + strings.Repeat("a", 2048)} {
		if _, err := pool.Exec(t.Context(), `INSERT INTO oidc_login_flows(state_hash,browser_hash,nonce,verifier,return_to,expires_at,id) VALUES($1,$2,'n','v',$3,$4,$5)`,
			digest("bad-"+bad), digest("b"), bad, exp, uuid.Must(uuid.NewV7())); err == nil {
			t.Errorf("oidc_login_flows accepted return_to %q", bad)
		}
	}
}
