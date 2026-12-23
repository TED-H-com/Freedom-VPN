package billing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestBILL01_WordsSayWhatStripeAnswered checks that each way a Stripe call
// can fail is said in plain words with the status Stripe answered with, that
// the errors still match ErrProvider and ErrAnomaly with their old text, and
// that other text is left as it is.
func TestBILL01_WordsSayWhatStripeAnswered(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
		is   error
	}{
		{"no answer", &ProviderFailure{}, "no answer came from Stripe; check that this host can reach api.stripe.com over HTTPS and trusts its certificate (no answer)", ErrProvider},
		{"key refused", &ProviderFailure{Status: 401}, "Stripe did not accept the API key in api_key_file; it may have been deleted or replaced in the Stripe Dashboard, so write the account's current key to that file (HTTP 401)", ErrProvider},
		{"restricted key", &ProviderFailure{Status: 403}, "Stripe accepted the API key in api_key_file but refused this request; a restricted key needs permission for what the command reads (HTTP 403)", ErrProvider},
		{"not found", &ProviderFailure{Status: 404}, "Stripe has nothing at the address the command asked for; the object may belong to the other mode or to another account (HTTP 404)", ErrProvider},
		{"rate limited without a wait", &ProviderFailure{Status: 429}, "Stripe asked for fewer requests; wait a minute and run the command again (HTTP 429)", ErrProvider},
		{"rate limited for one second", &ProviderFailure{Status: 429, RetryAfter: 300 * time.Millisecond}, "Stripe asked for fewer requests; wait 1 second and run the command again (HTTP 429)", ErrProvider},
		{"rate limited for longer", &ProviderFailure{Status: 429, RetryAfter: 90 * time.Second}, "Stripe asked for fewer requests; wait 90 seconds and run the command again (HTTP 429)", ErrProvider},
		{"Stripe's own error", &ProviderFailure{Status: 503}, "Stripe answered with an error on its side; run the command again later (HTTP 503)", ErrProvider},
		{"refused as not valid", &ProviderFailure{Status: 400}, "Stripe refused the request as not valid; the request log in the Stripe Dashboard says why (HTTP 400)", ErrProvider},
		{"test key in live mode", &ModeMismatch{Live: true}, "Stripe answered with test-mode objects, but live_mode is true in the members configuration; the key in api_key_file is a test-mode key, so write a live-mode key to that file or set live_mode to false", ErrAnomaly},
		{"live key in test mode", &ModeMismatch{Live: false}, "Stripe answered with live-mode objects, but live_mode is false in the members configuration; the key in api_key_file is a live-mode key, so write a test-mode key to that file or set live_mode to true", ErrAnomaly},
		{"wrapped", fmt.Errorf("read Stripe subscriptions: %w", &ProviderFailure{Status: 401}), "read Stripe subscriptions: Stripe did not accept the API key in api_key_file; it may have been deleted or replaced in the Stripe Dashboard, so write the account's current key to that file (HTTP 401)", ErrProvider},
		{"plain error", errors.New("read database records: TEST ONLY"), "read database records: TEST ONLY", nil},
		{"bare sentinel", fmt.Errorf("read Stripe price: %w", ErrProvider), "read Stripe price: payment provider unavailable", ErrProvider},
		{"joined", errors.Join(fmt.Errorf("first: %w", &ProviderFailure{Status: 500}), fmt.Errorf("second: %w", &ModeMismatch{Live: true})),
			"first: Stripe answered with an error on its side; run the command again later (HTTP 500)\nsecond: Stripe answered with test-mode objects, but live_mode is true in the members configuration; the key in api_key_file is a test-mode key, so write a live-mode key to that file or set live_mode to false", ErrProvider},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Words(tc.err); got != tc.want {
				t.Fatalf("Words:\n got %q\nwant %q", got, tc.want)
			}
			if tc.is != nil && !errors.Is(tc.err, tc.is) {
				t.Fatalf("%v does not match %v", tc.err, tc.is)
			}
		})
	}
	if Words(nil) != "" {
		t.Fatal("Words(nil) is not empty")
	}
	for _, err := range []error{&ProviderFailure{Status: 401}, &ProviderFailure{}} {
		if err.Error() != "payment provider unavailable" {
			t.Fatalf("ProviderFailure text changed: %q", err.Error())
		}
	}
	if (&ModeMismatch{}).Error() != "billing reconciliation anomaly" {
		t.Fatal("ModeMismatch text changed")
	}
}

// TestBILL01_StripeCallsSayHowTheyFailed checks that the real client keeps the
// status Stripe answered with, the wait a 429 asked for, a call that got no
// answer and an object from the other mode, and that none of it brings the
// key or the answer's body into the words.
func TestBILL01_StripeCallsSayHowTheyFailed(t *testing.T) {
	body := "TEST ONLY provider-sensitive-value"
	for _, tc := range []struct {
		name   string
		status int
		header map[string]string
		want   string
	}{
		{"key refused", 401, nil, "(HTTP 401)"},
		{"rate limited", 429, map[string]string{"Retry-After": "120"}, "wait 120 seconds"},
		{"Stripe's own error", 502, nil, "(HTTP 502)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := stripeTest(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				for k, v := range tc.header {
					w.Header().Set(k, v)
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, body)
			}))
			_, err := s.ListSubscriptions(context.Background())
			var f *ProviderFailure
			if !errors.As(err, &f) || f.Status != tc.status || !errors.Is(err, ErrProvider) {
				t.Fatalf("err = %#v, want a ProviderFailure with HTTP %d", err, tc.status)
			}
			got := Words(err)
			if !strings.Contains(got, tc.want) || strings.Contains(got, body) || strings.Contains(got, s.key) {
				t.Fatalf("Words = %q, want %q and neither the body nor the key", got, tc.want)
			}
		})
	}
	t.Run("no answer", func(t *testing.T) {
		s, _ := stripeTest(t, http.NotFoundHandler())
		closed := httptest.NewServer(http.NotFoundHandler())
		s.base = closed.URL
		closed.Close()
		_, err := s.ListSubscriptions(context.Background())
		var f *ProviderFailure
		if !errors.As(err, &f) || f.Status != 0 {
			t.Fatalf("err = %#v, want a ProviderFailure with no answer", err)
		}
		if got := Words(err); !strings.HasSuffix(got, "(no answer)") || strings.Contains(got, closed.URL) {
			t.Fatalf("Words = %q", got)
		}
	})
	for name, call := range map[string]func(*Stripe) error{
		"subscriptions": func(s *Stripe) error {
			_, err := s.ListSubscriptions(context.Background())
			return err
		},
		"events": func(s *Stripe) error {
			_, err := s.ListEvents(context.Background(), time.Unix(1799722800, 0))
			return err
		},
		"price": func(s *Stripe) error {
			_, err := s.FetchPrice(context.Background(), "test-price")
			return err
		},
	} {
		t.Run("live objects for a test-mode client: "+name, func(t *testing.T) {
			s, _ := stripeTest(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/subscriptions":
					fmt.Fprintf(w, `{"has_more":false,"data":[%s]}`, subscriptionJSON("test-sub-a", "active", true, oneItem, `{}`))
				case "/v1/events":
					fmt.Fprintf(w, `{"has_more":false,"data":[%s]}`, eventJSON("test-evt-a", "customer.subscription.updated", 1799722900, true, `{"id":"test-sub-a","customer":"test-cus-a"}`))
				default:
					fmt.Fprint(w, priceJSON("test-price", true, ""))
				}
			}))
			err := call(s)
			var m *ModeMismatch
			if !errors.As(err, &m) || m.Live || !errors.Is(err, ErrAnomaly) {
				t.Fatalf("err = %#v, want a ModeMismatch for test mode", err)
			}
			if got := Words(err); !strings.HasPrefix(got, "Stripe answered with live-mode objects, but live_mode is false") {
				t.Fatalf("Words = %q", got)
			}
		})
	}
}
