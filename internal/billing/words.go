package billing

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ProviderFailure is how a call to Stripe failed: Status is the HTTP status
// Stripe answered with, or 0 when no answer arrived, and RetryAfter is the
// wait a 429 answer asked for, when it named one. Its text is ErrProvider's
// and errors.Is(err, ErrProvider) holds, so callers, stored error codes and
// logs see what they saw before; Words says it in plain words. It keeps
// nothing from the answer's body.
type ProviderFailure struct {
	Status     int
	RetryAfter time.Duration
}

func (e *ProviderFailure) Error() string { return ErrProvider.Error() }
func (e *ProviderFailure) Unwrap() error { return ErrProvider }

// answered is the failure for an answer outside 2xx.
func answered(r *http.Response) *ProviderFailure {
	f := &ProviderFailure{Status: r.StatusCode}
	if r.StatusCode == http.StatusTooManyRequests {
		f.RetryAfter = retryAfter(r.Header.Get("Retry-After"))
	}
	return f
}

func retryAfter(s string) time.Duration {
	if n, e := strconv.ParseInt(s, 10, 32); e == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	if t, e := http.ParseTime(s); e == nil {
		return max(0, time.Until(t))
	}
	return 0
}

// ModeMismatch is an object Stripe returned from the other mode than the
// configured one, which happens when the key in api_key_file belongs to the
// other mode: Stripe keys are made for test mode or live mode, and answer
// with that mode's objects only. Live is the configured live_mode. Its text is
// ErrAnomaly's and errors.Is(err, ErrAnomaly) holds.
type ModeMismatch struct{ Live bool }

func (e *ModeMismatch) Error() string { return ErrAnomaly.Error() }
func (e *ModeMismatch) Unwrap() error { return ErrAnomaly }

// Words is err's text with each ProviderFailure and ModeMismatch in it said
// in plain words, followed by the HTTP status Stripe answered with, so an
// operator can tell a refused key from a host that cannot reach Stripe. Other
// text is left as it is. It never adds a key, a response body or an address
// other than Stripe's own API host.
func Words(err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	for _, f := range failures(err) {
		text = strings.Replace(text, f.Error(), failureWords(f), 1)
	}
	return text
}

// failures lists the ProviderFailure and ModeMismatch errors in err's tree,
// in the order their text appears.
func failures(err error) []error {
	switch u := err.(type) {
	case *ProviderFailure, *ModeMismatch:
		return []error{err}
	case interface{ Unwrap() []error }:
		var out []error
		for _, e := range u.Unwrap() {
			out = append(out, failures(e)...)
		}
		return out
	case interface{ Unwrap() error }:
		if e := u.Unwrap(); e != nil {
			return failures(e)
		}
	}
	return nil
}

func failureWords(err error) string {
	if m, ok := err.(*ModeMismatch); ok {
		configured, other := "live", "test"
		if !m.Live {
			configured, other = "test", "live"
		}
		return fmt.Sprintf("Stripe answered with %s-mode objects, but live_mode is %t in the members configuration; the key in api_key_file is a %s-mode key, so write a %s-mode key to that file or set live_mode to %t",
			other, m.Live, other, configured, !m.Live)
	}
	f := err.(*ProviderFailure)
	var why string
	switch {
	case f.Status == 0:
		return "no answer came from Stripe; check that this host can reach api.stripe.com over HTTPS and trusts its certificate (no answer)"
	case f.Status == http.StatusUnauthorized:
		why = "Stripe did not accept the API key in api_key_file; it may have been deleted or replaced in the Stripe Dashboard, so write the account's current key to that file"
	case f.Status == http.StatusForbidden:
		why = "Stripe accepted the API key in api_key_file but refused this request; a restricted key needs permission for what the command reads"
	case f.Status == http.StatusNotFound:
		why = "Stripe has nothing at the address the command asked for; the object may belong to the other mode or to another account"
	case f.Status == http.StatusTooManyRequests:
		why = "Stripe asked for fewer requests; wait " + waitWords(f.RetryAfter) + " and run the command again"
	case f.Status >= 500:
		why = "Stripe answered with an error on its side; run the command again later"
	default:
		why = "Stripe refused the request as not valid; the request log in the Stripe Dashboard says why"
	}
	return fmt.Sprintf("%s (HTTP %d)", why, f.Status)
}

func waitWords(d time.Duration) string {
	if d <= 0 {
		return "a minute"
	}
	s := (d + time.Second - 1) / time.Second
	if s == 1 {
		return "1 second"
	}
	return strconv.FormatInt(int64(s), 10) + " seconds"
}
