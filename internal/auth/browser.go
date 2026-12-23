package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"
	"golang.org/x/oauth2"
)

const AdminSessionCookie = "__Host-fvpn-admin"
const MemberSessionCookie = "__Host-fvpn-member"
const flowCookie = "__Host-fvpn-login"

type BrowserConfig struct {
	Issuer, ClientID, ClientSecret, Origin, AdminClaim, AdminValue string
	MFAAMR, MFAACR                                                 []string
	Idle, Absolute, LoginTTL, RecentAuth                           time.Duration
	SubjectPerMinute                                               int
	MaxRatePrincipals                                              int
	RateLimited                                                    *prometheus.CounterVec
}

type subjectState struct {
	tokens float64
	last   time.Time
}

type Browser struct {
	config        BrowserConfig
	store         Store
	oauth         oauth2.Config
	verifier      *oidc.IDTokenVerifier
	client        *http.Client
	mu            sync.Mutex
	subjectPerMin int
	maxSubjects   int
	subjects      map[string]*subjectState
	rateLimited   *prometheus.CounterVec
}

func NewBrowser(ctx context.Context, c BrowserConfig, s Store, client *http.Client) (*Browser, error) {
	if c.Issuer == "" || c.ClientID == "" || c.Origin == "" || s == nil || c.Idle <= 0 || c.Absolute < c.Idle || c.LoginTTL <= 0 || c.RecentAuth <= 0 || c.AdminClaim == "" || c.AdminValue == "" || len(c.MFAAMR)+len(c.MFAACR) == 0 {
		return nil, errors.New("invalid browser authentication configuration")
	}
	if client == nil {
		client = &http.Client{Timeout: DiscoveryTimeout}
	}
	provider, e := oidc.NewProvider(oidc.ClientContext(ctx, client), c.Issuer)
	if e != nil {
		return nil, errors.New("OIDC discovery failed")
	}
	subjectPerMin := c.SubjectPerMinute
	if subjectPerMin <= 0 {
		subjectPerMin = 10
	}
	maxSubjects := c.MaxRatePrincipals
	if maxSubjects <= 0 {
		maxSubjects = 10000
	}
	return &Browser{
		config:        c,
		store:         s,
		client:        client,
		oauth:         oauth2.Config{ClientID: c.ClientID, ClientSecret: c.ClientSecret, Endpoint: provider.Endpoint(), RedirectURL: c.Origin + "/auth/callback", Scopes: []string{oidc.ScopeOpenID, "profile"}},
		verifier:      provider.Verifier(&oidc.Config{ClientID: c.ClientID}),
		subjectPerMin: subjectPerMin,
		maxSubjects:   maxSubjects,
		subjects:      map[string]*subjectState{},
		rateLimited:   c.RateLimited,
	}, nil
}

// SetRateLimit updates the per-subject login completion limit (D-060) and optional
// 429 counter metric. Non-positive limits keep the current setting.
func (b *Browser) SetRateLimit(subjectPerMinute, maxPrincipals int, counter *prometheus.CounterVec) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if subjectPerMinute > 0 {
		b.subjectPerMin = subjectPerMinute
	}
	if maxPrincipals > 0 {
		b.maxSubjects = maxPrincipals
	}
	if counter != nil {
		b.rateLimited = counter
	}
}

func (b *Browser) allowSubject(key string) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.subjectPerMin <= 0 {
		b.subjectPerMin = 10
	}
	if b.maxSubjects <= 0 {
		b.maxSubjects = 10000
	}
	if b.subjects == nil {
		b.subjects = map[string]*subjectState{}
	}
	now := time.Now()
	perSecond := float64(b.subjectPerMin) / 60.0
	burst := float64(b.subjectPerMin)
	st, ok := b.subjects[key]
	if !ok {
		if len(b.subjects) >= b.maxSubjects {
			var oldestKey string
			var oldest time.Time
			for k, v := range b.subjects {
				if now.Sub(v.last) > 10*time.Minute {
					delete(b.subjects, k)
					continue
				}
				if oldestKey == "" || v.last.Before(oldest) {
					oldestKey, oldest = k, v.last
				}
			}
			if len(b.subjects) >= b.maxSubjects && oldestKey != "" {
				delete(b.subjects, oldestKey)
			}
		}
		b.subjects[key] = &subjectState{tokens: burst - 1, last: now}
		return 0
	}
	st.tokens = min(burst, st.tokens+now.Sub(st.last).Seconds()*perSecond)
	st.last = now
	if st.tokens >= 1 {
		st.tokens--
		return 0
	}
	return max(time.Second, time.Duration((1-st.tokens)/perSecond*float64(time.Second)))
}

func (b *Browser) auditRejection(ctx context.Context, reason string) {
	slog.WarnContext(ctx, "oidc callback rejected", "reason", reason)
	auditor, ok := b.store.(loginRejectionAuditor)
	if !ok {
		return
	}
	rid, _ := apierr.RequestIDFromContext(ctx)
	requestID, _ := uuid.Parse(rid)
	if requestID == uuid.Nil {
		requestID = uuid.Must(uuid.NewV7())
	}
	_ = auditor.AuditLoginRejection(ctx, reason, requestID)
}
func randomToken() string {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
func cookie(w http.ResponseWriter, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: age})
}
func cookieValue(r *http.Request, name string) string {
	c, e := r.Cookie(name)
	if e != nil {
		return ""
	}
	return c.Value
}
func csrf(token string) string {
	h := hmac.New(sha256.New, []byte(token))
	_, _ = h.Write([]byte("fvpn csrf v1"))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}
func CheckCSRF(r *http.Request, p Principal, origin string) error {
	v := r.Header.Get("X-CSRF-Token")
	if r.Header.Get("Origin") != origin || p.CSRFToken == "" || subtle.ConstantTimeCompare([]byte(v), []byte(p.CSRFToken)) != 1 {
		return apierr.New(apierr.CSRFTokenInvalid, "Invalid CSRF token or origin.")
	}
	return nil
}
func (b *Browser) AuthenticateSession(r *http.Request) (Principal, error) {
	role, e := sessionRole(r)
	if e != nil {
		return Principal{}, e
	}
	token := cookieValue(r, cookieNameForRole(role))
	if token == "" {
		return Principal{}, apierr.New(apierr.Unauthenticated, "Sign in required.")
	}
	p, e := b.store.Session(r.Context(), token, b.config.Idle)
	if e != nil {
		if errors.Is(e, pgx.ErrNoRows) {
			return p, apierr.New(apierr.Unauthenticated, "Session expired.")
		}
		return p, apierr.New(apierr.DependencyUnavailable, "Session service unavailable.")
	}
	if p.Role != role {
		return Principal{}, apierr.New(apierr.Unauthenticated, "Session role mismatch.")
	}
	p.CSRFToken = csrf(token)
	return p, nil
}
func (b *Browser) Register(m *http.ServeMux) {
	m.HandleFunc("GET /auth/login", b.login)
	m.HandleFunc("GET /auth/callback", b.callback)
	m.HandleFunc("POST /auth/logout", b.logout)
	m.HandleFunc("GET /auth/session", b.session)
}
func (b *Browser) login(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var requestedRole Role
	if values, explicit := r.URL.Query()["role"]; explicit {
		if len(values) != 1 || (values[0] != string(Admin) && values[0] != string(Member)) {
			apierr.Write(w, r, apierr.New(apierr.MalformedRequest, "Role must be admin or member."))
			return
		}
		requestedRole = Role(values[0])
	} else if rt := r.URL.Query().Get("return_to"); rt != "" {
		if adminPath(rt) {
			requestedRole = Admin
		} else {
			requestedRole = Member
		}
	}
	f := Flow{State: randomToken(), Browser: randomToken(), Nonce: randomToken(), Verifier: oauth2.GenerateVerifier(), Role: requestedRole, ReturnTo: returnPath(r.URL.Query().Get("return_to")), Expires: time.Now().UTC().Add(b.config.LoginTTL)}
	if e := b.store.SaveFlow(r.Context(), f); e != nil {
		refuse(w, r, problemUnavailable, apierr.New(apierr.DependencyUnavailable, "Login unavailable."))
		return
	}
	cookie(w, flowCookie, f.Browser, int(b.config.LoginTTL.Seconds()))
	http.Redirect(w, r, b.oauth.AuthCodeURL(f.State, oauth2.S256ChallengeOption(f.Verifier), oidc.Nonce(f.Nonce), oauth2.SetAuthURLParam("max_age", "0")), http.StatusFound)
}
func (b *Browser) callback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	fail := func() {
		refuse(w, r, problemNotFinished, apierr.New(apierr.Unauthenticated, "Login verification failed."))
	}
	state := r.URL.Query().Get("state")
	browser := cookieValue(r, flowCookie)
	cookie(w, flowCookie, "", -1)
	if state == "" || browser == "" || r.URL.Query().Get("code") == "" {
		fail()
		return
	}
	f, e := b.store.ConsumeFlow(r.Context(), state, browser)
	if e != nil {
		fail()
		return
	}
	ctx := oidc.ClientContext(r.Context(), b.client)
	token, e := b.oauth.Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(f.Verifier))
	if e != nil {
		fail()
		return
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok {
		fail()
		return
	}
	id, e := b.verifier.Verify(ctx, raw)
	if e != nil || id.Subject == "" || subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(f.Nonce)) != 1 {
		fail()
		return
	}
	var claims map[string]json.RawMessage
	if id.Claims(&claims) != nil {
		fail()
		return
	}
	if _, hasAzp := claims["azp"]; hasAzp || len(id.Audience) > 1 {
		var azp string
		if json.Unmarshal(claims["azp"], &azp) != nil || azp != b.config.ClientID {
			b.auditRejection(r.Context(), "azp_mismatch")
			fail()
			return
		}
	}
	var amr []string
	var acr, label string
	var authTime int64
	_ = json.Unmarshal(claims["amr"], &amr)
	_ = json.Unmarshal(claims["acr"], &acr)
	_ = json.Unmarshal(claims["name"], &label)
	_ = json.Unmarshal(claims["auth_time"], &authTime)
	var roles []string
	var roleString string
	_ = json.Unmarshal(claims[b.config.AdminClaim], &roles)
	_ = json.Unmarshal(claims[b.config.AdminClaim], &roleString)
	hasAdminClaim := roleString == b.config.AdminValue || slices.Contains(roles, b.config.AdminValue)
	hasMemberClaim := roleString == string(Member) || slices.Contains(roles, string(Member))
	role := f.Role
	if role == "" {
		if hasAdminClaim && !hasMemberClaim {
			role = Admin
		} else {
			role = Member
		}
	}
	if role == Admin && !hasAdminClaim {
		refuse(w, r, problemNotAdmin, apierr.New(apierr.Forbidden, "Administrator role required."))
		return
	}
	mfa := acr != "" && slices.Contains(b.config.MFAACR, acr)
	for _, a := range amr {
		if slices.Contains(b.config.MFAAMR, a) {
			mfa = true
		}
	}
	at := time.Unix(authTime, 0).UTC()
	if authTime == 0 {
		if role == Admin {
			fail()
			return
		}
		at = id.IssuedAt
	}
	if at.After(time.Now().Add(time.Minute)) {
		fail()
		return
	}
	if role == Admin && !mfa {
		refuse(w, r, problemAdminMFA, apierr.New(apierr.Forbidden, "Administrator MFA required."))
		return
	}
	if delay := b.allowSubject(id.Issuer + "\x00" + b.config.ClientID + "\x00" + id.Subject); delay > 0 {
		b.mu.Lock()
		counter := b.rateLimited
		b.mu.Unlock()
		if counter != nil {
			counter.WithLabelValues("login", "subject").Inc()
		}
		refuse(w, r, problemTooMany, apierr.New(apierr.RateLimited, "Rate limit exceeded.").WithRetryAfter(delay))
		return
	}
	if len(label) > 200 {
		label = ""
	}
	if label == "" {
		label = string(role)
	}
	newToken := randomToken()
	rid, _ := apierr.RequestIDFromContext(r.Context())
	requestID, _ := uuid.Parse(rid)
	if requestID == uuid.Nil {
		requestID = uuid.Must(uuid.NewV7())
	}
	_, e = b.store.Login(r.Context(), Identity{Issuer: id.Issuer, ClientScope: b.config.ClientID, Subject: id.Subject, Label: label, Role: role, MFA: mfa, AuthTime: at, Expires: id.Expiry}, newToken, cookieValue(r, cookieNameForRole(role)), b.config.Absolute, requestID)
	if e != nil {
		refuse(w, r, loginProblem(e), e)
		return
	}
	cookie(w, cookieNameForRole(role), newToken, int(b.config.Absolute.Seconds()))
	landing := returnPath(f.ReturnTo)
	if landing == "" {
		landing = "/"
	}
	http.Redirect(w, r, landing, http.StatusSeeOther)
}

// maxReturnTo bounds the page address a login flow keeps; the column's
// constraint uses the same limit.
const maxReturnTo = 2048

// returnPath keeps a sign-in's return_to only when it is a path on the
// portal's own origin: one leading slash, no scheme, host or user, no
// backslash (some browsers read it as a slash) and no control characters.
// Anything else returns "", and the callback lands on the start address.
// The callback rechecks stored paths in case of old or hand-edited rows.
// The scanner recognizes the explicit prefix check for a backslash after /.
func returnPath(raw string) string {
	if raw == "" || len(raw) > maxReturnTo || raw[0] != '/' || strings.HasPrefix(raw, "//") || strings.HasPrefix(raw, "/\\") || strings.ContainsRune(raw, '\\') || !utf8.ValidString(raw) {
		return ""
	}
	for _, c := range raw {
		if c < 0x20 || c == 0x7f {
			return ""
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" || u.User != nil || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") {
		return ""
	}
	return raw
}

// adminPath reports whether a return_to names an administrator page; its
// query and fragment do not change which page it is.
func adminPath(raw string) bool {
	path := raw
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	return path == "/admin" || strings.HasPrefix(path, "/admin/")
}
func (b *Browser) logout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p, e := b.AuthenticateSession(r)
	if e == nil {
		e = CheckCSRF(r, p, b.config.Origin)
	}
	if e != nil {
		apierr.Write(w, r, e)
		return
	}
	if e = b.store.Logout(r.Context(), cookieValue(r, cookieNameForRole(p.Role))); e != nil {
		apierr.Write(w, r, e)
		return
	}
	cookie(w, cookieNameForRole(p.Role), "", -1)
	w.WriteHeader(http.StatusNoContent)
}
func (b *Browser) session(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	p, e := b.AuthenticateSession(r)
	if errors.Is(e, apierr.New(apierr.Unauthenticated, "")) {
		_ = json.NewEncoder(w).Encode(map[string]any{"authenticated": false})
		return
	}
	if e != nil {
		apierr.Write(w, r, e)
		return
	}
	w.Header().Set("X-CSRF-Token", p.CSRFToken)
	data := map[string]any{"authenticated": true, "role": p.Role, "display_label": p.DisplayLabel, "mfa_verified": p.MFAVerified}
	// Each role names its own principal, so a page can record who acted
	// (for example a fair-use override's actor_id) without inventing one.
	if p.Role == Member {
		data["member_id"] = p.ID
	} else {
		data["admin_id"] = p.ID
	}
	_ = json.NewEncoder(w).Encode(data)
}

// API paths select their own role cookie. Browser bootstrap/logout require a role
// when both cookies are present, so an admin session can never shadow a member.
func sessionRole(r *http.Request) (Role, error) {
	if strings.HasPrefix(r.URL.Path, "/api/v1/admin/") {
		return Admin, nil
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/member/") {
		return Member, nil
	}
	admin := cookieValue(r, AdminSessionCookie) != ""
	member := cookieValue(r, MemberSessionCookie) != ""
	// Revision 3's x-fvpn-browser-auth contract ignores the selector unless
	// both role cookies are present; query parameters never create identities.
	if !admin {
		return Member, nil
	}
	if !member {
		return Admin, nil
	}
	values, explicit := r.URL.Query()["role"]
	if explicit {
		if len(values) != 1 || (values[0] != string(Admin) && values[0] != string(Member)) {
			return "", apierr.New(apierr.MalformedRequest, "Role must be admin or member.")
		}
		return Role(values[0]), nil
	}
	return "", apierr.New(apierr.MalformedRequest, "Select a session role.")
}
func cookieNameForRole(role Role) string {
	if role == Admin {
		return AdminSessionCookie
	}
	return MemberSessionCookie
}
