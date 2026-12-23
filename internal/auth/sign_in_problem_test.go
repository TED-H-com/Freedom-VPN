package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
	"github.com/google/uuid"
)

// browserAccept is the Accept header a browser sends when it navigates to a
// page.
const browserAccept = "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"

// refusingStore is a memoryStore whose Login or SaveFlow answers with an
// error, as the database does for a closed account or when it is down.
type refusingStore struct {
	*memoryStore
	loginErr, saveErr error
}

func (s *refusingStore) Login(ctx context.Context, i Identity, token, old string, absolute time.Duration, request uuid.UUID) (Principal, error) {
	if s.loginErr != nil {
		return Principal{}, s.loginErr
	}
	return s.memoryStore.Login(ctx, i, token, old, absolute, request)
}

func (s *refusingStore) SaveFlow(ctx context.Context, f Flow) error {
	if s.saveErr != nil {
		return s.saveErr
	}
	return s.memoryStore.SaveFlow(ctx, f)
}

func newRefusalBrowser(t *testing.T, edit func(*BrowserConfig), loginErr, saveErr error) (*fakeIdP, *http.ServeMux) {
	t.Helper()
	idp := newFakeIdP(t)
	store := &refusingStore{memoryStore: &memoryStore{flows: map[string]Flow{}, sessions: map[string]Principal{}}, loginErr: loginErr, saveErr: saveErr}
	config := BrowserConfig{
		Issuer: idp.server.URL, ClientID: "portal-client", Origin: "https://portal.example.invalid",
		AdminClaim: "roles", AdminValue: "admin", MFAAMR: []string{"mfa"},
		Idle: time.Minute, Absolute: time.Hour, LoginTTL: time.Minute, RecentAuth: time.Minute,
	}
	if edit != nil {
		edit(&config)
	}
	b, err := NewBrowser(context.Background(), config, store, idp.server.Client())
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	b.Register(mux)
	return idp, mux
}

type refusal struct {
	name       string
	status     int
	code       apierr.Code
	reason     signInProblem
	retryAfter string
	// answer makes the refused request with the given Accept header ("" sends
	// none) and returns control's answer.
	answer func(t *testing.T, accept string) *httptest.ResponseRecorder
}

// refusals covers every way control refuses a sign-in a person started.
func refusals() []refusal {
	return []refusal{
		{"cancelled at the provider", http.StatusUnauthorized, apierr.Unauthenticated, problemNotFinished, "", func(t *testing.T, accept string) *httptest.ResponseRecorder {
			_, mux := newRefusalBrowser(t, nil, nil, nil)
			r := httptest.NewRequest("GET", "/auth/callback?error=access_denied&state=TEST-ONLY-STATE", nil)
			if accept != "" {
				r.Header.Set("Accept", accept)
			}
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			return w
		}},
		{"opened twice", http.StatusUnauthorized, apierr.Unauthenticated, problemNotFinished, "", func(t *testing.T, accept string) *httptest.ResponseRecorder {
			_, mux := newRefusalBrowser(t, nil, nil, nil)
			r := httptest.NewRequest("GET", "/auth/callback?code=TEST-ONLY-CODE&state=TEST-ONLY-STATE", nil)
			r.AddCookie(&http.Cookie{Name: flowCookie, Value: "TEST-ONLY-BROWSER"})
			if accept != "" {
				r.Header.Set("Accept", accept)
			}
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			return w
		}},
		{"not an administrator", http.StatusForbidden, apierr.Forbidden, problemNotAdmin, "", func(t *testing.T, accept string) *httptest.ResponseRecorder {
			idp, mux := newRefusalBrowser(t, nil, nil, nil)
			return signInAccepting(t, idp, mux, "/auth/login?return_to=%2Fadmin", "subject-member", []string{"member"}, accept)
		}},
		{"administrator without a second factor", http.StatusForbidden, apierr.Forbidden, problemAdminMFA, "", func(t *testing.T, accept string) *httptest.ResponseRecorder {
			idp, mux := newRefusalBrowser(t, func(c *BrowserConfig) { c.MFAAMR = []string{"hwk"} }, nil, nil)
			return signInAccepting(t, idp, mux, "/auth/login?return_to=%2Fadmin", "subject-admin", []string{"admin"}, accept)
		}},
		{"too many sign-ins", http.StatusTooManyRequests, apierr.RateLimited, problemTooMany, "", func(t *testing.T, accept string) *httptest.ResponseRecorder {
			idp, mux := newRefusalBrowser(t, func(c *BrowserConfig) { c.SubjectPerMinute = 1 }, nil, nil)
			if w := signIn(t, idp, mux, "/auth/login?return_to=%2Fmember", "subject-busy", []string{"member"}); w.Code != http.StatusSeeOther {
				t.Fatalf("first sign-in = %d: %s", w.Code, w.Body.String())
			}
			return signInAccepting(t, idp, mux, "/auth/login?return_to=%2Fmember", "subject-busy", []string{"member"}, accept)
		}},
		{"closed account", http.StatusForbidden, apierr.Forbidden, problemClosed, "", func(t *testing.T, accept string) *httptest.ResponseRecorder {
			idp, mux := newRefusalBrowser(t, nil, accountClosed(), nil)
			return signInAccepting(t, idp, mux, "/auth/login?return_to=%2Fmember", "subject-closed", []string{"member"}, accept)
		}},
		{"ambiguous binding", http.StatusForbidden, apierr.Forbidden, problemUnavailable, "", func(t *testing.T, accept string) *httptest.ResponseRecorder {
			idp, mux := newRefusalBrowser(t, nil, apierr.New(apierr.Forbidden, "Identity binding is ambiguous."), nil)
			return signInAccepting(t, idp, mux, "/auth/login?return_to=%2Fmember", "subject-ambiguous", []string{"member"}, accept)
		}},
		{"database error", http.StatusInternalServerError, apierr.InternalError, problemUnavailable, "", func(t *testing.T, accept string) *httptest.ResponseRecorder {
			idp, mux := newRefusalBrowser(t, nil, errors.New("TEST ONLY database down"), nil)
			return signInAccepting(t, idp, mux, "/auth/login?return_to=%2Fmember", "subject-down", []string{"member"}, accept)
		}},
		{"sign-in cannot start", http.StatusServiceUnavailable, apierr.DependencyUnavailable, problemUnavailable, "1", func(t *testing.T, accept string) *httptest.ResponseRecorder {
			_, mux := newRefusalBrowser(t, nil, nil, errors.New("TEST ONLY database down"))
			r := httptest.NewRequest("GET", "/auth/login?return_to=%2Fmember", nil)
			if accept != "" {
				r.Header.Set("Accept", accept)
			}
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			return w
		}},
	}
}

// TestAUTH01_ARefusedSignInSendsABrowserToTheProblemPage: when control
// refuses a sign-in a browser is navigating through, the browser gets a page
// that sends it on to the portal's sign-in problem page with the reason and
// the request ID, and the answer keeps the refusal's status.
func TestAUTH01_ARefusedSignInSendsABrowserToTheProblemPage(t *testing.T) {
	for _, tc := range refusals() {
		t.Run(tc.name, func(t *testing.T) {
			w := tc.answer(t, browserAccept)
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", w.Code, tc.status, w.Body.String())
			}
			if got := w.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
				t.Fatalf("Content-Type = %q, want text/html", got)
			}
			if got := w.Header().Get("Cache-Control"); got != "no-store" {
				t.Fatalf("Cache-Control = %q, want no-store", got)
			}
			if got := w.Header().Get("Location"); got != "" {
				t.Fatalf("Location = %q, want none", got)
			}
			for _, c := range w.Result().Cookies() {
				if (c.Name == AdminSessionCookie || c.Name == MemberSessionCookie) && c.Value != "" {
					t.Fatalf("a refused sign-in set %s", c.Name)
				}
			}
			requestID := w.Header().Get(apierr.HeaderRequestID)
			if !isRequestID(requestID) {
				t.Fatalf("X-Request-ID = %q, want a request ID", requestID)
			}
			want := "/sign-in-problem?reason=" + string(tc.reason) + "&amp;request=" + requestID
			body := w.Body.String()
			if !strings.Contains(body, `<meta http-equiv="refresh" content="0; url=`+want+`">`) {
				t.Fatalf("page does not send the browser on to %s:\n%s", want, body)
			}
			if !strings.Contains(body, `<a href="`+want+`">`) {
				t.Fatalf("page has no link to %s:\n%s", want, body)
			}
			if strings.Contains(body, "<script") || strings.Contains(body, `"error"`) {
				t.Fatalf("page carries a script or the error envelope:\n%s", body)
			}
			if tc.status == http.StatusTooManyRequests {
				seconds := w.Header().Get("Retry-After")
				if seconds == "" || seconds == "0" {
					t.Fatalf("Retry-After = %q, want the wait", seconds)
				}
			} else if got := w.Header().Get("Retry-After"); got != tc.retryAfter {
				t.Fatalf("Retry-After = %q, want %q", got, tc.retryAfter)
			}
		})
	}
}

// TestAUTH01_ARefusedSignInKeepsTheErrorEnvelopeForOtherClients: a client
// that does not ask for a page, such as a script or a test walker, still gets
// the error envelope with the refusal's code.
func TestAUTH01_ARefusedSignInKeepsTheErrorEnvelopeForOtherClients(t *testing.T) {
	for _, tc := range refusals() {
		for _, accept := range []string{"", "application/json", "*/*", "text/html;q=0"} {
			t.Run(tc.name+"/"+accept, func(t *testing.T) {
				w := tc.answer(t, accept)
				if w.Code != tc.status {
					t.Fatalf("status = %d, want %d: %s", w.Code, tc.status, w.Body.String())
				}
				if got := w.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
					t.Fatalf("Content-Type = %q, want JSON", got)
				}
				var envelope apierr.Envelope
				if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
					t.Fatalf("body is not the error envelope: %v: %s", err, w.Body.String())
				}
				if envelope.Error.Code != tc.code {
					t.Fatalf("code = %s, want %s", envelope.Error.Code, tc.code)
				}
			})
		}
	}
}

// TestAUTH01_OnlyAPageNavigationAsksForTheProblemPage: control sends the
// problem page only to a request that names text/html.
func TestAUTH01_OnlyAPageNavigationAsksForTheProblemPage(t *testing.T) {
	for _, tc := range []struct {
		accept []string
		want   bool
	}{
		{[]string{browserAccept}, true},
		{[]string{"TEXT/HTML"}, true},
		{[]string{"application/json", "text/html"}, true},
		{[]string{"text/html;q=0.5"}, true},
		{nil, false},
		{[]string{""}, false},
		{[]string{"*/*"}, false},
		{[]string{"text/*"}, false},
		{[]string{"application/json"}, false},
		{[]string{"text/html;q=0"}, false},
		{[]string{"text/html;q=zero"}, false},
		{[]string{"text/htmlx"}, false},
	} {
		r := httptest.NewRequest("GET", "/auth/callback", nil)
		for _, v := range tc.accept {
			r.Header.Add("Accept", v)
		}
		if got := acceptsHTML(r); got != tc.want {
			t.Errorf("acceptsHTML(%q) = %v, want %v", tc.accept, got, tc.want)
		}
	}
}

// TestAUTH01_TheProblemPageNamesTheRequest: the page passes on the request
// ID control logged, and a new one when the request has none.
func TestAUTH01_TheProblemPageNamesTheRequest(t *testing.T) {
	known := "0190c0de-0000-7000-8000-0000000000aa"
	for _, tc := range []struct {
		name, contextID string
		wantKnown       bool
	}{
		{"logged request", known, true},
		{"no request ID", "", false},
		{"not a request ID", "TEST-ONLY-not-an-id", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/auth/callback", nil)
			r.Header.Set("Accept", "text/html")
			r.Header.Set(apierr.HeaderRequestID, "0190c0de-0000-7000-8000-0000000000bb")
			if tc.contextID != "" {
				r = r.WithContext(apierr.ContextWithRequestID(r.Context(), tc.contextID))
			}
			w := httptest.NewRecorder()
			refuse(w, r, problemNotFinished, apierr.New(apierr.Unauthenticated, "Login verification failed."))
			got := w.Header().Get(apierr.HeaderRequestID)
			if tc.wantKnown && got != known {
				t.Fatalf("X-Request-ID = %q, want %q", got, known)
			}
			if !isRequestID(got) || got == "0190c0de-0000-7000-8000-0000000000bb" {
				t.Fatalf("X-Request-ID = %q, want control's own request ID", got)
			}
			target := "/sign-in-problem?" + url.Values{"reason": {"not_finished"}, "request": {got}}.Encode()
			if !strings.Contains(w.Body.String(), strings.ReplaceAll(target, "&", "&amp;")) {
				t.Fatalf("page does not link %s:\n%s", target, w.Body.String())
			}
		})
	}
}

// TestAUTH01_AClosedAccountIsToldApartFromOtherRefusals: only the closed
// account answer names the closed reason, though every store refusal shares
// its code.
func TestAUTH01_AClosedAccountIsToldApartFromOtherRefusals(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want signInProblem
	}{
		{accountClosed(), problemClosed},
		{apierr.New(apierr.Forbidden, "Account is closed."), problemUnavailable},
		{apierr.New(apierr.Forbidden, "Identity binding is ambiguous."), problemUnavailable},
		{errors.New("TEST ONLY"), problemUnavailable},
	} {
		if got := loginProblem(tc.err); got != tc.want {
			t.Errorf("loginProblem(%v) = %s, want %s", tc.err, got, tc.want)
		}
	}
	var ae *apierr.Error
	if !errors.As(accountClosed(), &ae) || ae.Code != apierr.Forbidden || ae.Message != "Account is closed." {
		t.Fatalf("accountClosed() = %v, want the forbidden answer members see", accountClosed())
	}
}
