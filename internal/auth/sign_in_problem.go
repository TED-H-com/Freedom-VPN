package auth

import (
	"errors"
	"html"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
	"github.com/google/uuid"
)

// signInProblem names, for the portal's sign-in problem page, why control
// refused a sign-in. The portal knows each value; it shows a general answer
// for any other.
type signInProblem string

const (
	// problemNotFinished: the sign-in was cancelled at the identity
	// provider, took too long, was opened twice or could not be verified.
	problemNotFinished signInProblem = "not_finished"
	// problemNotAdmin: an administrator page asked for sign-in and the
	// account has no administrator role.
	problemNotAdmin signInProblem = "not_admin"
	// problemAdminMFA: the administrator signed in without a second factor.
	problemAdminMFA signInProblem = "admin_mfa"
	// problemTooMany: too many sign-ins for this account in a short time.
	problemTooMany signInProblem = "too_many"
	// problemClosed: the member account is closed.
	problemClosed signInProblem = "closed"
	// problemUnavailable: the sign-in could not be completed on the server.
	problemUnavailable signInProblem = "unavailable"
)

// signInProblemPath is the portal page that explains a refused sign-in. It is
// on the portal's own origin, like the page a sign-in returns to.
const signInProblemPath = "/sign-in-problem"

// loginProblem names the refusal of a store.Login error: a closed account,
// or a sign-in the server could not complete.
func loginProblem(err error) signInProblem {
	if errors.Is(err, errAccountClosed) {
		return problemClosed
	}
	return problemUnavailable
}

// refuse answers a refused sign-in. A browser that is navigating, which asks
// for text/html, gets a short page that sends it on to the portal's sign-in
// problem page, so the person reads what happened in the portal's language
// rather than an error envelope. Every other client keeps the error envelope.
// Both answers keep the error's status, so control's request counts by status
// still show refused sign-ins, and a rate limit keeps its Retry-After.
func refuse(w http.ResponseWriter, r *http.Request, problem signInProblem, err error) {
	if !acceptsHTML(r) {
		apierr.Write(w, r, err)
		return
	}
	status := http.StatusInternalServerError
	var ae *apierr.Error
	if errors.As(err, &ae) {
		status = ae.HTTPStatus()
	}
	requestID, _ := apierr.RequestIDFromContext(r.Context())
	if !isRequestID(requestID) {
		requestID = w.Header().Get(apierr.HeaderRequestID)
	}
	if !isRequestID(requestID) {
		requestID = uuid.Must(uuid.NewV7()).String()
	}
	q := url.Values{}
	q.Set("reason", string(problem))
	q.Set("request", requestID)
	target := html.EscapeString(signInProblemPath + "?" + q.Encode())

	h := w.Header()
	h.Set(apierr.HeaderRequestID, requestID)
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	if seconds := retryAfter(ae, status); seconds > 0 {
		h.Set("Retry-After", strconv.Itoa(seconds))
	}
	h.Del("Content-Length")
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write([]byte(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<meta http-equiv="refresh" content="0; url=` + target + `">
<title>Freedom VPN</title>
</head>
<body>
<p><a href="` + target + `">Sign-in did not finish. Continue to see why.</a></p>
<p lang="zh-Hant-TW"><a href="` + target + `">登入未完成。請繼續查看原因。</a></p>
</body>
</html>
`))
}

// acceptsHTML reports whether the request accepts text/html, as a browser's
// page navigation does. A wildcard alone does not count, so a script or a
// command-line client keeps the error envelope.
func acceptsHTML(r *http.Request) bool {
	for _, value := range r.Header.Values("Accept") {
		for _, part := range strings.Split(value, ",") {
			mediaType, params, err := mime.ParseMediaType(strings.TrimSpace(part))
			if err != nil || mediaType != "text/html" {
				continue
			}
			if q, ok := params["q"]; ok {
				if weight, err := strconv.ParseFloat(q, 64); err != nil || weight <= 0 {
					continue
				}
			}
			return true
		}
	}
	return false
}

func isRequestID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil && len(s) == 36
}

// retryAfter matches the Retry-After the error envelope would carry.
func retryAfter(e *apierr.Error, status int) int {
	if e != nil && e.RetryAfter > 0 {
		seconds := int(e.RetryAfter / time.Second)
		if e.RetryAfter%time.Second != 0 {
			seconds++
		}
		return seconds
	}
	if status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable {
		return 1
	}
	return 0
}
