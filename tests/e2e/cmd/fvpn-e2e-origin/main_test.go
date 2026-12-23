package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAT25_OriginObjects(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	mux := http.NewServeMux()
	const token = "TEST ONLY - NOT A SECRET"
	registerObjects(mux, root, token)
	put := func(name, body, auth string) int {
		req := httptest.NewRequest(http.MethodPut, "/e2e/object?name="+url.QueryEscape(name), strings.NewReader(body))
		req.Header.Set("X-E2E-Secret", auth)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w.Code
	}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}

	if got := put("feeds/acceptance.txt", "data", ""); got != http.StatusUnauthorized {
		t.Fatalf("unauthenticated upload returned %d", got)
	}
	for _, name := range []string{"", ".", "..", "../x", "a/../../x", "a/../x", "a/./x",
		"/abs/x", `a\x`, "a//x", "a/", ".hidden", "x%2fy", "a b", "x\x00", "x\n"} {
		if got := put(name, "data", token); got != http.StatusBadRequest {
			t.Errorf("PUT %q returned %d", name, got)
		}
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("unexpected objects after rejected uploads: %v, %v", entries, err)
	}
	for _, name := range []string{"r/11111111-1111-4111-8111-111111111111/amd64.tar.zst",
		"feeds/acceptance.txt", "at-members/feed-12345678.txt"} {
		for _, body := range []string{"original", "replacement"} {
			if got := put(name, body, token); got != http.StatusNoContent {
				t.Fatalf("PUT %q returned %d", name, got)
			}
			if got := get("/" + name); got.Code != http.StatusOK || got.Body.String() != body {
				t.Fatalf("GET %q returned %d %q", name, got.Code, got.Body.String())
			}
		}
	}
	for _, path := range []string{"/", "/feeds", "/%2e%2e/feeds/acceptance.txt"} {
		if got := get(path); got.Code != http.StatusNotFound {
			t.Errorf("GET %q returned %d", path, got.Code)
		}
	}

	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "x"), []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if got := get("/link/x"); got.Code != http.StatusNotFound {
		t.Errorf("GET through outside symlink returned %d", got.Code)
	}
	for _, name := range []string{"link/x", "link/new/x"} {
		if got := put(name, "data", token); got != http.StatusInternalServerError {
			t.Errorf("PUT through outside symlink %q returned %d", name, got)
		}
	}
	if got, err := os.ReadFile(filepath.Join(outside, "x")); err != nil || string(got) != "outside" {
		t.Fatalf("outside file changed: %q, %v", got, err)
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 1 {
		t.Fatalf("unexpected outside files: %v, %v", entries, err)
	}
}
