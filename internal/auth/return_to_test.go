package auth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestAUTH01_ReturnPathKeepsOnlyPortalPaths: a sign-in returns the browser
// only to a path on the portal's own origin.
func TestAUTH01_ReturnPathKeepsOnlyPortalPaths(t *testing.T) {
	for _, keep := range []string{
		"/",
		"/a",
		"/a?b=1#c",
		"/member",
		"/member/devices?page=2#top",
		"/admin/nodes/0190c0de-0000-7000-8000-000000000001",
		"/member/devices%2F%2Fexample.com",
		strings.Repeat("/a", maxReturnTo/2),
	} {
		if got := returnPath(keep); got != keep {
			t.Errorf("returnPath(%q) = %q, want it kept", keep, got)
		}
	}
	for _, drop := range []string{
		"",
		"member",
		" /member",
		"https://evil.example/",
		"//host",
		"/\\host",
		"/a\\b",
		"\\/host",
		"//evil.example/",
		"/\\evil.example/",
		"\\\\evil.example",
		"/member\\..\\..\\evil",
		"javascript:alert(1)",
		"/member\r\nLocation: https://evil.example/",
		"/member\x00",
		"/member\x7f",
		"/\xff",
		strings.Repeat("/a", maxReturnTo/2) + "/",
	} {
		if got := returnPath(drop); got != "" {
			t.Errorf("returnPath(%q) = %q, want it dropped", drop, got)
		}
	}
}

// TestAUTH01_AnAdministratorPageAsksForTheAdministratorRole: the page's query
// and fragment do not change which role a sign-in asks for.
func TestAUTH01_AnAdministratorPageAsksForTheAdministratorRole(t *testing.T) {
	for raw, want := range map[string]bool{
		"/admin":              true,
		"/admin/":             true,
		"/admin/nodes":        true,
		"/admin?page=2":       true,
		"/admin#top":          true,
		"/administrator":      false,
		"/member/admin":       false,
		"/member?next=/admin": false,
		"/":                   false,
	} {
		if got := adminPath(raw); got != want {
			t.Errorf("adminPath(%q) = %v, want %v", raw, got, want)
		}
	}
}

// fakeIdP is a TEST ONLY OpenID provider that signs an ID token for the
// subject and roles registered with each authorization code.
type fakeIdP struct {
	server *httptest.Server
	mu     sync.Mutex
	codes  map[string]fakeGrant
}

type fakeGrant struct {
	nonce, challenge, subject string
	roles                     []string
}

func newFakeIdP(t *testing.T) *fakeIdP {
	t.Helper()
	// TEST ONLY - NOT A SECRET: ephemeral RSA key generated at test time.
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	idp := &fakeIdP{codes: map[string]fakeGrant{}}
	idp.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		issuer := idp.server.URL
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":                                issuer,
				"authorization_endpoint":                issuer + "/authorize",
				"token_endpoint":                        issuer + "/token",
				"jwks_uri":                              issuer + "/jwks",
				"id_token_signing_alg_values_supported": []string{"RS256"},
			})
		case "/jwks":
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{
				"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "TEST-ONLY",
				"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": "AQAB",
			}}})
		case "/token":
			_ = r.ParseForm()
			idp.mu.Lock()
			g := idp.codes[r.Form.Get("code")]
			idp.mu.Unlock()
			sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
			if base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			now := time.Now()
			body, _ := json.Marshal(map[string]any{
				"iss": issuer, "aud": "portal-client", "sub": g.subject,
				"exp": now.Add(time.Hour).Unix(), "iat": now.Unix(), "auth_time": now.Unix(),
				"nonce": g.nonce, "name": "TEST ONLY Person", "amr": []string{"mfa"}, "roles": g.roles,
			})
			unsigned := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"TEST-ONLY"}`)) + "." + base64.RawURLEncoding.EncodeToString(body)
			digest := sha256.Sum256([]byte(unsigned))
			sig, _ := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "TEST-ONLY-TOKEN", "token_type": "Bearer",
				"id_token": unsigned + "." + base64.RawURLEncoding.EncodeToString(sig),
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(idp.server.Close)
	return idp
}

func newReturnToBrowser(t *testing.T) (*fakeIdP, *memoryStore, *http.ServeMux) {
	t.Helper()
	idp := newFakeIdP(t)
	store := &memoryStore{flows: map[string]Flow{}, sessions: map[string]Principal{}}
	b, err := NewBrowser(context.Background(), BrowserConfig{
		Issuer: idp.server.URL, ClientID: "portal-client", Origin: "https://portal.example.invalid",
		AdminClaim: "roles", AdminValue: "admin", MFAAMR: []string{"mfa"},
		Idle: time.Minute, Absolute: time.Hour, LoginTTL: time.Minute, RecentAuth: time.Minute,
	}, store, idp.server.Client())
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	b.Register(mux)
	return idp, store, mux
}

// signIn starts a sign-in at loginPath, lets the fake provider approve it for
// subject and roles, and returns the callback's answer.
func signIn(t *testing.T, idp *fakeIdP, mux *http.ServeMux, loginPath, subject string, roles []string) *httptest.ResponseRecorder {
	t.Helper()
	return signInAccepting(t, idp, mux, loginPath, subject, roles, "")
}

// signInAccepting is signIn with the callback request's Accept header set to
// accept, as a browser's page navigation sets it; "" sends none.
func signInAccepting(t *testing.T, idp *fakeIdP, mux *http.ServeMux, loginPath, subject string, roles []string, accept string) *httptest.ResponseRecorder {
	t.Helper()
	login := httptest.NewRecorder()
	mux.ServeHTTP(login, httptest.NewRequest("GET", loginPath, nil))
	if login.Code != http.StatusFound {
		t.Fatalf("login(%s) = %d: %s", loginPath, login.Code, login.Body.String())
	}
	target, err := url.Parse(login.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	code := uuid.NewString()
	idp.mu.Lock()
	idp.codes[code] = fakeGrant{nonce: target.Query().Get("nonce"), challenge: target.Query().Get("code_challenge"), subject: subject, roles: roles}
	idp.mu.Unlock()
	callback := httptest.NewRequest("GET", "/auth/callback?code="+code+"&state="+url.QueryEscape(target.Query().Get("state")), nil)
	if accept != "" {
		callback.Header.Set("Accept", accept)
	}
	for _, c := range login.Result().Cookies() {
		callback.AddCookie(c)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, callback)
	return w
}

func sessionCookieName(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if (c.Name == AdminSessionCookie || c.Name == MemberSessionCookie) && c.Value != "" {
			return c.Name
		}
	}
	t.Fatalf("callback set no session cookie: %v", w.Result().Cookies())
	return ""
}

// TestAUTH01_SignInReturnsToThePageThatAskedForIt: after the provider
// approves a sign-in, control sends the browser back to the portal page that
// started it, and to the start address when that page is missing or is not a
// path on the portal's own origin.
func TestAUTH01_SignInReturnsToThePageThatAskedForIt(t *testing.T) {
	idp, _, mux := newReturnToBrowser(t)
	for _, tc := range []struct {
		name, returnTo string
		roles          []string
		wantLocation   string
		wantCookie     string
	}{
		{"member page", "/member/devices?page=2", []string{"member"}, "/member/devices?page=2", MemberSessionCookie},
		{"member page with fragment", "/member/usage#month", []string{"member"}, "/member/usage#month", MemberSessionCookie},
		{"administrator page", "/admin/nodes", []string{"admin"}, "/admin/nodes", AdminSessionCookie},
		{"administrator page with query", "/admin?page=2", []string{"admin"}, "/admin?page=2", AdminSessionCookie},
		{"no page", "", []string{"member"}, "/", MemberSessionCookie},
		{"another site", "https://evil.example/", []string{"member"}, "/", MemberSessionCookie},
		{"network path", "//evil.example/", []string{"member"}, "/", MemberSessionCookie},
		{"backslash", "/\\evil.example/", []string{"member"}, "/", MemberSessionCookie},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loginPath := "/auth/login"
			if tc.returnTo != "" {
				loginPath += "?return_to=" + url.QueryEscape(tc.returnTo)
			}
			w := signIn(t, idp, mux, loginPath, "subject-"+tc.name, tc.roles)
			if w.Code != http.StatusSeeOther {
				t.Fatalf("callback = %d: %s", w.Code, w.Body.String())
			}
			if got := w.Header().Get("Location"); got != tc.wantLocation {
				t.Fatalf("callback Location = %q, want %q", got, tc.wantLocation)
			}
			if got := sessionCookieName(t, w); got != tc.wantCookie {
				t.Fatalf("callback set %s, want %s", got, tc.wantCookie)
			}
		})
	}
}

// TestAUTH01_TheCallbackChecksTheStoredReturnPathAgain: a flow row that holds
// something other than a portal path (written by an older release or by hand)
// still lands on the start address.
func TestAUTH01_TheCallbackChecksTheStoredReturnPathAgain(t *testing.T) {
	idp, store, mux := newReturnToBrowser(t)
	login := httptest.NewRecorder()
	mux.ServeHTTP(login, httptest.NewRequest("GET", "/auth/login?return_to=%2Fmember", nil))
	target, err := url.Parse(login.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	state := target.Query().Get("state")
	store.mu.Lock()
	f := store.flows[state]
	if f.ReturnTo != "/member" {
		store.mu.Unlock()
		t.Fatalf("login stored return_to %q, want /member", f.ReturnTo)
	}
	f.ReturnTo = "//evil.example/"
	store.flows[state] = f
	store.mu.Unlock()

	code := uuid.NewString()
	idp.mu.Lock()
	idp.codes[code] = fakeGrant{nonce: target.Query().Get("nonce"), challenge: target.Query().Get("code_challenge"), subject: "subject-stored", roles: []string{"member"}}
	idp.mu.Unlock()
	callback := httptest.NewRequest("GET", "/auth/callback?code="+code+"&state="+url.QueryEscape(state), nil)
	for _, c := range login.Result().Cookies() {
		callback.AddCookie(c)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, callback)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" {
		t.Fatalf("callback = %d Location %q, want 303 to /", w.Code, w.Header().Get("Location"))
	}
}

// TestAUTH01_ALoginKeepsOnlyACheckedReturnPath: the flow stores nothing for a
// return_to that is not a portal path, so the database never holds one.
func TestAUTH01_ALoginKeepsOnlyACheckedReturnPath(t *testing.T) {
	_, store, mux := newReturnToBrowser(t)
	for raw, want := range map[string]string{
		"/member/devices": "/member/devices",
		"//evil.example/": "",
		"":                "",
	} {
		login := httptest.NewRecorder()
		mux.ServeHTTP(login, httptest.NewRequest("GET", "/auth/login?return_to="+url.QueryEscape(raw), nil))
		target, err := url.Parse(login.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		store.mu.Lock()
		got := store.flows[target.Query().Get("state")].ReturnTo
		store.mu.Unlock()
		if got != want {
			t.Errorf("login with return_to %q stored %q, want %q", raw, got, want)
		}
	}
}
