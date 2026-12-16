package envelope

import (
	"bytes"
	"crypto/ed25519"
	"testing"
	"time"
)

// FuzzSEC01_VerifyReturnsOnlyWhatWasSigned feeds Verify the bytes a node
// could read from its control connection or update cache. Whatever it is
// given, Verify must return, and when it accepts an envelope the document it
// returns must be one the trusted key signed, attributed to that key.
func FuzzSEC01_VerifyReturnsOnlyWhatWasSigned(f *testing.F) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	priv := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{7}, ed25519.SeedSize))
	other := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{9}, ed25519.SeedSize))
	ts, err := NewTrustStore(TrustedKey{
		KeyID:     "release-fuzz",
		PublicKey: priv.Public().(ed25519.PublicKey),
		Purposes:  []Purpose{PurposeRelease},
		NotBefore: now.Add(-time.Hour),
		NotAfter:  now.Add(time.Hour),
	})
	if err != nil {
		f.Fatal(err)
	}
	signed := map[string]bool{}
	for _, doc := range []string{
		`{"release_id":"6d2797d0-b9a5-4724-96af-9b3039d351b1","release_sequence":"42"}`,
		`{"artifacts":[{"arch":"amd64","sha256":"00"}],"n":1,"name":"agent é"}`,
	} {
		env, err := Sign([]byte(doc), priv, "release-fuzz")
		if err != nil {
			f.Fatal(err)
		}
		signed[string(env.Signed)] = true
		raw, err := env.MarshalCanonical()
		if err != nil {
			f.Fatal(err)
		}
		f.Add(raw)
		// The same document with a second signature by a key the store does
		// not know, which Verify ignores.
		if err := env.AddSignature(other, "unknown-fuzz"); err != nil {
			f.Fatal(err)
		}
		if raw, err = env.MarshalCanonical(); err != nil {
			f.Fatal(err)
		}
		f.Add(raw)
	}
	f.Add([]byte(`{"signed":{},"signatures":[]}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		got, keyID, err := Verify(raw, ts, PurposeRelease, now)
		if err != nil {
			return
		}
		if keyID != "release-fuzz" {
			t.Fatalf("accepted with key %q", keyID)
		}
		if !signed[string(got)] {
			t.Fatalf("accepted a document the trusted key never signed: %q", got)
		}
	})
}
