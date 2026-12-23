package netbird

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestIsPaidGroupName(t *testing.T) {
	for name, want := range map[string]bool{
		"fvpn-paid-" + strings.Repeat("a", 24): true,
		stableName("paid", "TEST-plan"):        true,
		"fvpn-paid-" + strings.Repeat("a", 23): false,
		"fvpn-paid-" + strings.Repeat("a", 25): false,
		"fvpn-exit-" + strings.Repeat("a", 24): false,
		"All":                                  false,
		"":                                     false,
	} {
		if got := IsPaidGroupName(name); got != want {
			t.Errorf("IsPaidGroupName(%q) = %v, want %v", name, got, want)
		}
	}
}

// inventoryServer serves recorded peer and route templates and records every
// request method, so the test can show the inventory only reads.
func inventoryServer(t *testing.T, peers, routes []object) (*Client, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path)
		mu.Unlock()
		if r.Header.Get("Authorization") != "Token TEST ONLY synthetic token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body any
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/peers":
			body = peers
		case r.Method == http.MethodGet && r.URL.Path == "/api/routes":
			body = routes
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)
	c, e := New(Config{BaseURL: srv.URL + "/api", DeploymentID: "TEST ONLY", Token: testToken("TEST ONLY synthetic token"), Bindings: NewMemoryBindingStore(), AllowInsecureHTTP: true, Timeout: time.Second})
	if e != nil {
		t.Fatal(e)
	}
	return c, &seen
}

func template(t *testing.T, file string) object {
	t.Helper()
	b, e := os.ReadFile(filepath.Join("testdata", file))
	if e != nil {
		t.Fatal(e)
	}
	var o object
	if e = json.Unmarshal(b, &o); e != nil {
		t.Fatal(e)
	}
	return o
}

func TestReadRoutes(t *testing.T) {
	for _, tc := range []struct {
		name string
		body []object
		want ErrorKind
	}{
		{"recorded", []object{template(t, "route.json")}, ""},
		{"empty", []object{}, ""},
		{"null", nil, Unconfirmed},
		{"missing ID", []object{{"peer": "TEST-peer"}}, Unconfirmed},
		{"malformed", []object{{"id": "TEST-route", "peer": 42}}, Unconfirmed},
		{"refused", nil, Unauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, seen := inventoryServer(t, nil, tc.body)
			if tc.want == Unauthorized {
				c.token = testToken("TEST ONLY refused token")
			}
			routes, err := c.ReadRoutes(t.Context())
			if len(*seen) != 1 || (*seen)[0] != "GET /api/routes" {
				t.Errorf("requests = %v", *seen)
			}
			if tc.want != "" {
				if !IsKind(err, tc.want) || routes != nil {
					t.Fatalf("routes = %+v, error = %v, want %s", routes, err, tc.want)
				}
				return
			}
			if err != nil || routes == nil || len(routes) != len(tc.body) {
				t.Fatalf("routes = %+v, error = %v", routes, err)
			}
			if len(routes) != 0 && (routes[0].ID != "TEST-ID-3" || routes[0].NetworkID != "TEST-ID-4" || routes[0].Peer != "TEST-ID-5") {
				t.Fatalf("route = %+v", routes[0])
			}
		})
	}
}

func TestReadInventoryParsesRecordedShapes(t *testing.T) {
	recorded := template(t, "peer.json")
	never := object{"id": "TEST-never", "name": "TEST ONLY never", "user_id": "", "ip": "100.64.0.13", "ephemeral": true,
		"created_at": "not a time", "last_login": "0001-01-01T00:00:00Z",
		"groups": []any{map[string]any{"id": "TEST-paid", "name": stableName("paid", "TEST-plan")}}}
	grouped := template(t, "route.json")
	grouped["id"], grouped["peer"], grouped["peer_groups"] = "TEST-grouped", "", []any{"TEST-ID-9"}
	c, seen := inventoryServer(t, []object{recorded, never}, []object{template(t, "route.json"), grouped})
	inv, e := c.ReadInventory(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	if inv.ObservedAt.IsZero() || len(inv.Peers) != 2 || len(inv.Routes) != 2 {
		t.Fatalf("inventory = %+v", inv)
	}
	p := inv.Peers[0]
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if p.ID != "TEST-ID-2" || p.UserID != "TEST-ID-8" || p.IP != "100.64.0.12" || !p.CreatedAt.Equal(day) || !p.LastLogin.Equal(day) || len(p.Groups) != 3 || p.Groups[1].ID != "TEST-ID-1" {
		t.Fatalf("recorded peer = %+v", p)
	}
	n := inv.Peers[1]
	if !n.Ephemeral || !n.CreatedAt.IsZero() || !n.LastLogin.IsZero() || !IsPaidGroupName(n.Groups[0].Name) {
		t.Fatalf("synthetic peer = %+v", n)
	}
	r := inv.Routes[0]
	if r.ID != "TEST-ID-3" || r.Peer != "TEST-ID-5" || !r.Enabled || r.Network != "0.0.0.0/0" || len(r.PeerGroups) != 0 {
		t.Fatalf("recorded route = %+v", r)
	}
	if g := inv.Routes[1]; g.Peer != "" || len(g.PeerGroups) != 1 || g.PeerGroups[0] != "TEST-ID-9" {
		t.Fatalf("grouped route = %+v", g)
	}
	for _, s := range *seen {
		if !strings.HasPrefix(s, "GET ") {
			t.Fatalf("inventory sent %s", s)
		}
	}
	if len(*seen) != 2 {
		t.Fatalf("requests = %v", *seen)
	}
}

func TestReadInventoryRejectsPeerWithoutID(t *testing.T) {
	c, _ := inventoryServer(t, []object{{"name": "TEST ONLY no id"}}, nil)
	_, e := c.ReadInventory(context.Background())
	var nb *Error
	if !errors.As(e, &nb) || nb.Kind != Unconfirmed {
		t.Fatalf("error = %v", e)
	}
}

func TestReadInventoryReportsUnauthorized(t *testing.T) {
	c, _ := inventoryServer(t, nil, nil)
	c.token = testToken("TEST ONLY wrong token")
	if _, e := c.ReadInventory(context.Background()); e == nil {
		t.Fatal("no error")
	} else if strings.Contains(e.Error(), "TEST ONLY wrong token") {
		t.Fatalf("error carries the token: %v", e)
	}
}
