# Portal Authentication, Session Bootstrap & CSRF Flow

This document describes the browser session lifecycle, role/MFA guards, login redirect sanitization, logout, and CSRF protection implemented in `apps/portal` (§14.1, §16.1, §18, AT28).

---

## 1. Boundary Between `/auth/*` and `/api/v1/*`

- Browser session routes live under `/auth` (configurable via `VITE_AUTH_BASE_URL`, default `/auth`), outside `/api/v1`, and are not part of the 50-operation OpenAPI contract.
- Browser role selection (`?role=admin|member`) is supported on `/auth/session`, `/auth/login`, and `/auth/logout` per `x-fvpn-browser-auth` (D-032, D-042).
- All `/auth/*` client helpers and types are isolated in a single small module: [`apps/portal/src/api/auth.ts`](../../apps/portal/src/api/auth.ts).

| Route | Method | Purpose |
|---|---|---|
| `/auth/session` | `GET` | Bootstraps current browser authentication state (`Cache-Control: no-store`). |
| `/auth/login?return_to=<relative path>` | `GET` (Full-page redirect) | Starts the OIDC authorization code + PKCE flow on `fvpn-control`. |
| `/auth/callback` | `GET` | Handled by `fvpn-control` after OIDC provider callback; sets the selected role’s session cookie and redirects to a checked `return_to` or `/`. A refused sign-in sends a browser to the portal's `/sign-in-problem` page instead ([Refused sign-ins](#refused-sign-ins)). |
| `/auth/logout` | `POST` | Invalidates the server-side session and clears that role’s session cookie. Requires `X-CSRF-Token`. |

---

## 2. Session Bootstrap (`GET /auth/session`)

On startup, `SessionProvider` (`src/context/SessionContext.tsx`) calls `GET /auth/session` with `credentials: 'include'`.

The requested role follows the page. At `/` the check selects `member` when both sessions exist. A single session is returned regardless of the selector. The start address opens `/admin` for an administrator session and `/member` otherwise. A server failure or no answer during the check offers a retry.

Following a menu link between `/admin` and `/member` loads a new document.
The destination checks its own session and obtains its own CSRF token.
If the only session is an administrator’s, a member page shows the member
sign-in prompt. It never renders member data under the administrator session.
The browser test `e2e/session-switch.spec.ts` checks the role change, a
member device revocation and sign-out.

On success the server responds with HTTP `200 OK` and `Cache-Control: no-store`:

### Anonymous (no active session)
```json
{
  "authenticated": false
}
```

### Authenticated Member or Admin
```json
{
  "authenticated": true,
  "role": "admin",
  "display_label": "ops-admin@example.com",
  "mfa_verified": true,
  "admin_id": "6a7d5389-5347-41a4-9cd7-768e07072254"
}
```
Admins get `admin_id` (UUID), the admin identity that audit events name as the actor; the fair-use page records it as each new override's `actor_id`. Members get `member_id` (UUID) instead. A session never carries both.

### UI Guard Behavior (`RoleGuard.tsx`)
1. **`anonymous` (`authenticated: false`):** Renders the sign-in prompt (`data-testid="auth-anonymous-prompt"`) with a full-page link to `/auth/login?return_to=<current relative path>`.
2. **`member` (`role: "member"`):** Allowed on `/member/*`. Blocked on `/admin/*` with the forbidden view (`data-testid="role-guard-forbidden"`). The view says the browser is signed in as a member and offers two links: the administrator sign-in for the same page (`/auth/login?return_to=<current relative path>&role=admin`, `data-testid="role-guard-admin-sign-in"`) and the member pages (`/member`). An account that has both roles signs in again as an administrator and comes back to the page; control refuses an account without the administrator role and sends the browser to `/sign-in-problem?reason=not_admin` ([Refused sign-ins](#refused-sign-ins)), and the member session stays signed in.
3. **`admin` without MFA (`role: "admin"`, `mfa_verified: false`):** Blocked on `/admin/*` (`data-testid="role-guard-mfa-required"`, §16.1) with a prompt, in plain words, to sign in again with a second step via `/auth/login?return_to=<current relative path>`. The screen text says "second sign-in step" and gives an authenticator app or a security key as examples; it does not use the abbreviation MFA.
4. **`admin` with MFA (`role: "admin"`, `mfa_verified: true`):** Allowed on `/admin/*`.

Tests for the forbidden and second-step views: `src/pages/__tests__/admin_access.test.tsx` (both languages).

Note: Client-side route guards are defense-in-depth UX only; `fvpn-control` independently enforces session validity, role, and MFA on every `/api/v1/admin/*` and `/api/v1/member/*` request (AT28).

---

## 3. Login Redirect & Open-Redirect Prevention

- `buildLoginUrl(returnTo)` and `sanitizeReturnTo(returnTo)` in `src/api/auth.ts` enforce that `return_to` is strictly a relative path starting with a single `/`.
- Absolute URLs (`https://...`, `http://...`), protocol-relative URLs (`//evil.example.com`), backslash paths (`/\\...`), and non-path schemes (`javascript:`, `data:`) are rejected and normalized to `'/'`.
- `fvpn-control` checks `return_to` again before it keeps it with the login flow (`oidc_login_flows.return_to`, migration `00202`): only a path on the portal's own origin, at most 2048 UTF-8 bytes, with one leading `/`, no backslash and no control characters. After the provider approves the sign-in, `/auth/callback` checks the stored value once more and sends the browser back to that page, or to `/` when there is none. A sign-in started from `/admin/...` (its query and fragment ignored) asks for the administrator role. Tests: `TestAUTH01_SignInReturnsToThePageThatAskedForIt` and `TestAUTH01_ReturnPathKeepsOnlyPortalPaths` in `internal/auth/return_to_test.go`.

### Refused sign-ins

When `fvpn-control` refuses a sign-in that a browser is navigating through (its `Accept` header explicitly accepts `text/html` with positive quality, beyond a wildcard alone), it answers with a short page, not the error envelope. The page keeps the refusal's status code (and `Retry-After` for a rate limit), carries no script, and sends the browser on to the portal's `/sign-in-problem?reason=<reason>&request=<request ID>` with a meta refresh and a visible link. Any other client (no `Accept`, `application/json`, or only `*/*`) still gets the JSON error envelope.

| Reason | When | The portal page offers |
|---|---|---|
| `not_finished` | The sign-in was cancelled at the provider, expired, was opened twice, or could not be verified (401). | Sign in again. |
| `not_admin` | An administrator page asked for sign-in and the account has no administrator role (403). | The member pages. |
| `admin_mfa` | An administrator signed in without a second factor (403). | Sign in again as an administrator. |
| `too_many` | Too many sign-ins for the account in a short time (429). | Sign in again. |
| `closed` | The member account is closed (403). | Where to ask for help. |
| `unavailable` | The server could not start or finish the sign-in (403, 500 or 503). | Sign in again, and where to ask for help. |

"Sign in again" opens `/auth/login` with no page and no role (`buildFreshLoginUrl`), so control picks the role from the account and lands on the start address. The page needs no sign-in to read, shows the request ID as the reference only when it is a request ID, and gives a reason it does not know the general answer. Tests: `TestAUTH01_ARefusedSignInSendsABrowserToTheProblemPage` and `TestAUTH01_ARefusedSignInKeepsTheErrorEnvelopeForOtherClients` in `internal/auth/sign_in_problem_test.go`; `src/pages/__tests__/sign_in_problem.test.tsx`.

---

## 4. Logout (`POST /auth/logout`)

- Clicking the Sign out button (`data-testid="logout-btn"`) sends `POST /auth/logout` with `credentials: 'include'` and the `X-CSRF-Token` header.
- On success, `SessionContext` invalidates cached queries and transitions the UI to the unauthenticated state. If sign-out fails the page warns that the session is still signed in.

---

## 5. CSRF protection (`X-CSRF-Token`)

An authenticated `GET /auth/session` supplies the session’s token in the `X-CSRF-Token` response header. The client keeps it in memory. `readCsrfToken()` also accepts a readable `__Host-fvpn-csrf` cookie if present, taking it first. Control itself supplies the header.

Unsafe methods (`POST`, `PATCH`, `PUT`, `DELETE`), including logout, attach the available token as `X-CSRF-Token`. Control checks the exact origin and the selected session’s token (§16.1). Missing or invalid proof fails with `403 CSRF_TOKEN_INVALID`. Safe `GET` requests omit the header.
