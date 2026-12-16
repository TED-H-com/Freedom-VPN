package billing

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"testing"
	"time"
)

// FuzzAT03_StripeSignatureNeedsTheHMAC feeds the webhook check a body and a
// Stripe-Signature header. It accepts only when the header carries the HMAC
// of its own timestamp and that body under the webhook secret, and the
// timestamp is within five minutes of now.
func FuzzAT03_StripeSignatureNeedsTheHMAC(f *testing.F) {
	secret := bytes.Repeat([]byte{0x5a}, 32) // a fixed test key, not a real secret
	s := &Stripe{secrets: [][]byte{secret}}
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	sign := func(t string, body []byte) string {
		mac := hmac.New(sha256.New, secret)
		mac.Write([]byte(t + "."))
		mac.Write(body)
		return hex.EncodeToString(mac.Sum(nil))
	}
	for _, seed := range cardSeeds {
		ts := strconv.FormatInt(now.Unix(), 10)
		f.Add([]byte(seed), "t="+ts+",v1="+sign(ts, []byte(seed)))
		f.Add([]byte(seed), "t="+ts+",v1="+strings.Repeat("0", 64)+",v0=x,v1="+sign(ts, []byte(seed)))
	}
	f.Fuzz(func(t *testing.T, body []byte, header string) {
		if s.VerifyWebhook(body, header, now) != nil {
			return
		}
		var stamp string
		var macs []string
		for _, part := range strings.Split(header, ",") {
			key, value, _ := strings.Cut(strings.TrimSpace(part), "=")
			switch key {
			case "t":
				stamp = value
			case "v1":
				macs = append(macs, strings.ToLower(value))
			}
		}
		seconds, err := strconv.ParseInt(stamp, 10, 64)
		if err != nil {
			t.Fatalf("accepted header %q with timestamp %q", header, stamp)
		}
		if d := now.Sub(time.Unix(seconds, 0)); d > 5*time.Minute || d < -5*time.Minute {
			t.Fatalf("accepted header %q signed %v from now", header, d)
		}
		want := sign(stamp, body)
		for _, m := range macs {
			if m == want {
				return
			}
		}
		t.Fatalf("accepted header %q without the HMAC of its body", header)
	})
}
