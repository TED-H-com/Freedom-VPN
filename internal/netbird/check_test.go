package netbird

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// TestAT28_CheckAccessOnlyReadsTheGroupList makes CheckAccess's one request
// against a local fake: a GET of the group list with the token, nothing
// written and no binding touched. A token NetBird refuses and an answer that
// is not a JSON list fail with the adapter's own errors. All values are TEST
// ONLY.
func TestAT28_CheckAccessOnlyReadsTheGroupList(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	body := "[]"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path)
		answer := body
		mu.Unlock()
		if r.Header.Get("Authorization") != "Token TEST ONLY synthetic token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(srv.Close)
	check := func(token string) error {
		t.Helper()
		bindings := NewMemoryBindingStore()
		c, err := New(Config{BaseURL: srv.URL + "/api", DeploymentID: "TEST ONLY", Token: testToken(token), Bindings: bindings, AllowInsecureHTTP: true, Timeout: time.Second})
		if err != nil {
			t.Fatal(err)
		}
		err = c.CheckAccess(context.Background())
		if len(bindings.bindings) != 0 || len(bindings.locks) != 0 {
			t.Fatalf("CheckAccess wrote bindings %v or took a lock %v", bindings.bindings, bindings.locks)
		}
		return err
	}
	if err := check("TEST ONLY synthetic token"); err != nil {
		t.Fatalf("CheckAccess = %v", err)
	}
	if err := check("TEST ONLY revoked token"); !IsKind(err, Unauthorized) {
		t.Fatalf("refused token = %v, want unauthorized", err)
	}
	mu.Lock()
	body = `{"groups":[]}`
	mu.Unlock()
	if err := check("TEST ONLY synthetic token"); !IsKind(err, Unconfirmed) {
		t.Fatalf("an answer that is not a list = %v, want unconfirmed", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 3 {
		t.Fatalf("requests = %v, want three", seen)
	}
	for _, r := range seen {
		if r != "GET /api/groups" {
			t.Fatalf("requests = %v, want only GET /api/groups", seen)
		}
	}
}
