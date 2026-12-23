package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TED-H-com/Freedom-VPN/internal/devices"
	"github.com/TED-H-com/Freedom-VPN/internal/netbird"
)

const (
	lostWords     = "the connection to the database was lost before it answered"
	noListener    = "a new connection to the database could not be opened: nothing accepts connections at the database address"
	runAgain      = "nothing was changed, so the command can be run again"
	privilegeHint = "the database role lacks that privilege; this command runs as fvpn_control, so check that the URL in database_url_file names that role, then run fvpn-migrate grants from this release"
	lockWords     = "the database refused it: canceling statement due to lock timeout (SQLSTATE 55P03); it waited the session's lock_timeout for a lock that another session holds"
	readOnlyWords = "the database refused it: cannot execute INSERT in a read-only transaction (SQLSTATE 25006); the URL in database_url_file names a server that takes no changes, such as a standby; point it at the primary"
	// stays follows a stop once access may have made changes.
	stays = "any change made before this stays in NetBird, and the command makes only the changes still missing, so it can be run again with the same arguments"
	// paidRead prefixes a failed read of the paid groups.
	paidRead     = "read the paid groups the adapters recorded: "
	timeRanOut   = "the command's time ran out before NetBird or the database answered"
	stoppedWords = "the command was stopped before NetBird or the database answered"
	testRole     = "fvpn_role_TESTONLY"
	testDatabase = "fvpn_db_TESTONLY"
	deployment   = "TEST-deployment"
	paidID       = "TEST-paid"
	paidName     = "fvpn-paid-0123456789abcdef01234567"
	resolverID   = "TEST-resolver"
	observedHash = "abababababababababababababababababababababababababababababababab"
)

// accessArgs runs access for the one resolver peer the fake NetBird holds.
var accessArgs = []string{"access", "-resolver", resolverID + "=100.64.0.53", "-ops-port", "22"}

// fakeNetBird is a NetBird management API that keeps what it is sent and
// answers with it. It starts with the All group, a paid group, a resolver
// peer and the Default policy.
type fakeNetBird struct {
	mu      sync.Mutex
	objects map[string]map[string]map[string]any
	serial  int
	calls   []string
	// hold names a call, such as "POST policies", whose change is kept and
	// whose answer waits until the request ends; held runs when it is reached.
	hold string
	held func()
	url  string
}

func newFakeNetBird(t *testing.T) *fakeNetBird {
	t.Helper()
	f := &fakeNetBird{objects: map[string]map[string]map[string]any{"groups": {}, "peers": {}, "policies": {}, "dns/nameservers": {}}}
	f.objects["groups"]["TEST-all"] = map[string]any{"id": "TEST-all", "name": "All", "peers": []any{}, "resources": []any{}}
	f.objects["groups"][paidID] = map[string]any{"id": paidID, "name": paidName, "peers": []any{}, "resources": []any{}}
	f.objects["peers"][resolverID] = map[string]any{"id": resolverID, "name": "TEST ONLY resolver", "ip": "100.64.0.53"}
	f.objects["policies"]["TEST-default"] = map[string]any{"id": "TEST-default", "name": "Default", "rules": []any{
		map[string]any{"sources": []any{map[string]any{"id": "TEST-all"}}, "destinations": []any{map[string]any{"id": "TEST-all"}}},
	}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	f.url = srv.URL + "/api"
	return f
}

func (f *fakeNetBird) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	path := strings.TrimPrefix(r.URL.Path, "/api/")
	kind, id, _ := strings.Cut(path, "/")
	if rest, ok := strings.CutPrefix(path, "dns/nameservers"); ok {
		kind, id = "dns/nameservers", strings.TrimPrefix(rest, "/")
	}
	f.mu.Lock()
	f.calls = append(f.calls, r.Method+" "+path)
	status, reply := f.serve(r.Method, kind, id, body)
	hold := f.hold != "" && f.hold == r.Method+" "+kind
	if hold {
		f.hold = ""
	}
	held := f.held
	f.mu.Unlock()
	if hold {
		if held != nil {
			held()
		}
		<-r.Context().Done()
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if reply != nil {
		_ = json.NewEncoder(w).Encode(reply)
	}
}

func (f *fakeNetBird) serve(method, kind, id string, body []byte) (int, any) {
	bucket, ok := f.objects[kind]
	if !ok {
		return http.StatusNotFound, nil
	}
	switch method {
	case http.MethodGet:
		if id != "" {
			if o, ok := bucket[id]; ok {
				return http.StatusOK, o
			}
			return http.StatusNotFound, nil
		}
		keys := make([]string, 0, len(bucket))
		for k := range bucket {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		list := []any{}
		for _, k := range keys {
			list = append(list, bucket[k])
		}
		return http.StatusOK, list
	case http.MethodDelete:
		if bucket[id] == nil {
			return http.StatusNotFound, nil
		}
		delete(bucket, id)
		return http.StatusOK, map[string]any{}
	case http.MethodPost, http.MethodPut:
		var o map[string]any
		if json.Unmarshal(body, &o) != nil {
			return http.StatusBadRequest, nil
		}
		if method == http.MethodPost {
			f.serial++
			id = fmt.Sprintf("TEST-object-%d", f.serial)
		} else if bucket[id] == nil {
			return http.StatusNotFound, nil
		}
		o["id"] = id
		bucket[id] = o
		return http.StatusOK, o
	}
	return http.StatusMethodNotAllowed, nil
}

// takeCalls returns the calls made since the last time and forgets them.
func (f *fakeNetBird) takeCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	calls := f.calls
	f.calls = nil
	return calls
}

// names lists the name of every object of kind, sorted.
func (f *fakeNetBird) names(kind string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var names []string
	for _, o := range f.objects[kind] {
		names = append(names, o["name"].(string))
	}
	slices.Sort(names)
	return names
}

// checkMade fails unless NetBird holds, once each, the three groups, three
// policies and one nameserver group access makes, with Default still there
// or gone as defaultLeft says.
func checkMade(t *testing.T, f *fakeNetBird, defaultLeft bool) {
	t.Helper()
	count := func(kind, prefix string) int {
		n := 0
		for _, name := range f.names(kind) {
			if strings.HasPrefix(name, prefix) {
				n++
			}
		}
		return n
	}
	for kind, names := range map[string][]string{"groups": f.names("groups"), "policies": f.names("policies"), "dns/nameservers": f.names("dns/nameservers")} {
		if len(slices.Compact(slices.Clone(names))) != len(names) {
			t.Fatalf("NetBird holds %s with the same name twice: %v", kind, names)
		}
	}
	if g, p, ns := count("groups", "fvpn-group-"), count("policies", "fvpn-policy-"), count("dns/nameservers", "fvpn-dns-"); g != 3 || p != 3 || ns != 1 {
		t.Fatalf("NetBird holds %d groups, %d policies and %d nameserver groups made by access, want 3, 3 and 1", g, p, ns)
	}
	if got := slices.Contains(f.names("policies"), "Default"); got != defaultLeft {
		t.Fatalf("Default policy left = %v, want %v", got, defaultLeft)
	}
}

type testToken struct{}

func (testToken) Token(context.Context) (string, error) { return "TEST ONLY synthetic token", nil }

// newClient is the adapter the command builds, at the fake NetBird and with
// store as its bindings and lock.
func newClient(t *testing.T, f *fakeNetBird, store netbird.BindingStore) *netbird.Client {
	t.Helper()
	c, err := netbird.New(netbird.Config{BaseURL: f.url, DeploymentID: deployment, Token: testToken{}, Bindings: store, AllowInsecureHTTP: true, Timeout: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// knownPaid is a binding store that already records the fake's paid group,
// as the worker leaves it after it reconciles an active plan.
func knownPaid(t *testing.T) *netbird.MemoryBindingStore {
	t.Helper()
	s := netbird.NewMemoryBindingStore()
	if err := s.Put(context.Background(), paidBinding()); err != nil {
		t.Fatal(err)
	}
	return s
}

func paidBinding() netbird.Binding {
	return netbird.Binding{DeploymentID: deployment, Kind: "groups", InternalID: "paid:TEST-plan", ExternalID: paidID, DesiredHash: observedHash, LastObservedAt: time.Now().UTC()}
}

// paidKnown answers the paid groups read itself, so a test reaches the
// changes access makes.
type paidKnown struct{ *netbird.Client }

func (paidKnown) KnownPaidGroups(context.Context) ([]string, error) { return []string{paidID}, nil }

// failingStore is a binding store whose write number fail fails with err.
type failingStore struct {
	*netbird.MemoryBindingStore
	fail, puts int
	err        error
}

func (s *failingStore) Put(ctx context.Context, b netbird.Binding) error {
	if s.puts++; s.puts == s.fail {
		return s.err
	}
	return s.MemoryBindingStore.Put(ctx, b)
}

// refusing is a bootstrapper whose steps fail with fixed errors.
type refusing struct{ remove, paid, access error }

func (r refusing) RemoveDefaultPolicy(context.Context) error { return r.remove }
func (r refusing) KnownPaidGroups(context.Context) ([]string, error) {
	return []string{paidID}, r.paid
}
func (r refusing) BootstrapAccess(context.Context, netbird.AccessConfig) error { return r.access }

// bootstrapCLI runs the command with b as its adapter, and returns what it
// printed and its exit status.
func bootstrapCLI(ctx context.Context, b bootstrapper, args ...string) (stderr, stdout string, code int) {
	var out, errOut bytes.Buffer
	err := run(ctx, append([]string{"-config", "control.json"}, args...), &out, func(context.Context, string) (bootstrapper, func(), error) {
		return b, func() {}, nil
	})
	code = finish(&errOut, err)
	return errOut.String(), out.String(), code
}

// dropServer is a database server that lets a client sign in, and then breaks
// the connection when the first statement arrives, after the client has sent
// it. It stands for a connection lost while a statement was on its way.
func dropServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	t.Cleanup(func() { ln.Close(); wg.Wait() })
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer conn.Close()
				be := pgproto3.NewBackend(conn, conn)
				if _, err := be.ReceiveStartupMessage(); err != nil {
					return
				}
				be.Send(&pgproto3.AuthenticationOk{})
				for _, p := range [][2]string{{"server_version", "16.0"}, {"client_encoding", "UTF8"}, {"standard_conforming_strings", "on"}, {"DateStyle", "ISO, MDY"}} {
					be.Send(&pgproto3.ParameterStatus{Name: p[0], Value: p[1]})
				}
				be.Send(&pgproto3.BackendKeyData{ProcessID: 1, SecretKey: []byte{0, 0, 0, 1}})
				be.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
				if err := be.Flush(); err != nil {
					return
				}
				_, _ = be.Receive()
			}()
		}
	}()
	return ln.Addr().String()
}

// closedAddress is a local address where nothing accepts connections.
func closedAddress(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	return addr
}

// poolAt is a pool that connects to addr as a TEST ONLY role, without
// pinging a connection before it is used.
func poolAt(t *testing.T, addr string) *pgxpool.Pool {
	t.Helper()
	for _, name := range []string{"PGHOST", "PGPORT", "PGUSER", "PGPASSWORD", "PGDATABASE", "PGSSLMODE", "PGSERVICE", "PGSERVICEFILE", "PGPASSFILE", "PGCONNECT_TIMEOUT", "PGOPTIONS"} {
		t.Setenv(name, "")
	}
	cfg, err := pgxpool.ParseConfig("postgres://" + testRole + ":TEST-ONLY-password@" + addr + "/" + testDatabase + "?sslmode=disable&connect_timeout=5")
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 2
	cfg.ShouldPing = func(context.Context, pgxpool.ShouldPingParams) bool { return false }
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// checkLeaks fails when got names any of leaks.
func checkLeaks(t *testing.T, got string, leaks []string) {
	t.Helper()
	if leaksConnection(got, leaks) {
		t.Fatal("stderr includes database connection details")
	}
}

// Test17_1_NetBirdBootstrapSaysWhyADatabaseStatementFailed runs each step of
// both subcommands against a database whose connection is lost mid-statement
// or cannot be opened, and checks that the command says so in words, says
// what the operator can do next, and never prints the database's address,
// role, database name or password. The adapter lock comes before any change,
// so each stop is before NetBird was called.
func Test17_1_NetBirdBootstrapSaysWhyADatabaseStatementFailed(t *testing.T) {
	steps := []struct {
		name   string
		args   []string
		adapt  func(*netbird.Client) bootstrapper
		prefix string
		advice string
	}{
		{"remove-default-policy", []string{"remove-default-policy"}, func(c *netbird.Client) bootstrapper { return c }, "", runAgain},
		{"paid groups read", accessArgs, func(c *netbird.Client) bootstrapper { return c }, paidRead, runAgain},
		{"access changes", accessArgs, func(c *netbird.Client) bootstrapper { return paidKnown{c} }, "", stays},
	}
	for _, db := range []struct {
		name  string
		addr  func(*testing.T) string
		words string
	}{
		{"connection lost", dropServer, lostWords},
		{"no listener", closedAddress, noListener},
	} {
		for _, step := range steps {
			t.Run(db.name+"/"+step.name, func(t *testing.T) {
				addr := db.addr(t)
				f := newFakeNetBird(t)
				c := newClient(t, f, devices.NetBirdBindings{Pool: poolAt(t, addr)})
				stderr, stdout, code := bootstrapCLI(t.Context(), step.adapt(c), step.args...)
				if want := "fvpn-netbird-bootstrap: " + step.prefix + db.words + "; " + step.advice + "\n"; stderr != want {
					t.Fatalf("stderr\n%q\nwant\n%q", stderr, want)
				}
				if code != 1 || stdout != "" {
					t.Fatalf("exit %d, stdout %q", code, stdout)
				}
				if calls := f.takeCalls(); len(calls) != 0 {
					t.Fatalf("NetBird calls %v before the adapter lock", calls)
				}
				_, port, _ := net.SplitHostPort(addr)
				checkLeaks(t, stderr, []string{testRole, testDatabase, "TEST-ONLY-password", "127.0.0.1", port, "user="})
			})
		}
	}
}

// Test17_1_NetBirdBootstrapSaysWhatStaysAfterAFailedWrite stops access at its
// first binding write, after NetBird has made the resolver group, and checks
// that the command says the database refused it, that the change stays in
// NetBird, and that the same command run again finishes without making
// anything twice.
func Test17_1_NetBirdBootstrapSaysWhatStaysAfterAFailedWrite(t *testing.T) {
	f := newFakeNetBird(t)
	store := &failingStore{MemoryBindingStore: knownPaid(t), fail: 1,
		err: &pgconn.PgError{Severity: "ERROR", Code: "25006", Message: "cannot execute INSERT in a read-only transaction"}}
	c := newClient(t, f, store)
	stderr, stdout, code := bootstrapCLI(t.Context(), c, accessArgs...)
	if want := "fvpn-netbird-bootstrap: " + readOnlyWords + "; " + stays + "\n"; stderr != want || code != 1 || stdout != "" {
		t.Fatalf("stderr\n%q\nwant\n%q\nexit %d, stdout %q", stderr, want, code, stdout)
	}
	if want := []string{"GET groups/" + paidID, "GET peers/" + resolverID, "GET groups", "POST groups"}; !slices.Equal(f.takeCalls(), want) {
		t.Fatalf("NetBird calls, want %v", want)
	}

	store.fail = 0
	stderr, stdout, code = bootstrapCLI(t.Context(), c, accessArgs...)
	if stderr != "" || code != 0 || !strings.Contains(stdout, `"status":"done"`) {
		t.Fatalf("second run: exit %d, stderr %q, stdout %q", code, stderr, stdout)
	}
	checkMade(t, f, true)
}

// Test17_1_NetBirdBootstrapSaysWhatEachRefusalLeaves checks the advice after
// a refusal from the database at each step: a refusal over a privilege or a
// standby is said with what to fix and nothing more before any change, a
// refusal over a lock or a time limit changed nothing and can run again, and
// once access is making changes every stop says what stays. A NetBird failure
// keeps its own words.
func Test17_1_NetBirdBootstrapSaysWhatEachRefusalLeaves(t *testing.T) {
	refused := func(code, message string) error {
		return fmt.Errorf("TEST ONLY wrapper: %w", &pgconn.PgError{Severity: "ERROR", Code: code, Message: message})
	}
	privilege := refused("42501", "permission denied for table external_bindings")
	privilegeWords := "TEST ONLY wrapper: the database refused it: permission denied for table external_bindings (SQLSTATE 42501); " + privilegeHint
	lock := refused("55P03", "canceling statement due to lock timeout")
	timeLimit := refused("57014", "canceling statement due to statement timeout")
	timeLimitWords := "TEST ONLY wrapper: the database refused it: canceling statement due to statement timeout (SQLSTATE 57014); the session's statement_timeout or an administrator stopped the statement"
	upstream := &netbird.Error{Kind: netbird.Upstream, Status: 502}
	for _, tc := range []struct {
		name string
		b    refusing
		args []string
		want string
	}{
		{"remove without the privilege", refusing{remove: privilege}, []string{"remove-default-policy"}, privilegeWords},
		{"remove over a time limit", refusing{remove: timeLimit}, []string{"remove-default-policy"}, timeLimitWords + "; " + runAgain},
		{"paid groups read waits for a lock", refusing{paid: lock}, accessArgs, paidRead + "TEST ONLY wrapper: " + lockWords + "; " + runAgain},
		{"paid groups read without the privilege", refusing{paid: privilege}, accessArgs, paidRead + privilegeWords},
		{"access without the privilege", refusing{access: privilege}, accessArgs, privilegeWords + "; " + stays},
		{"access over a time limit", refusing{access: timeLimit}, accessArgs, timeLimitWords + "; " + stays},
		{"remove when NetBird fails", refusing{remove: upstream}, []string{"remove-default-policy"}, netbird.Words(upstream)},
		{"access when NetBird fails", refusing{access: upstream}, accessArgs, netbird.Words(upstream)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stderr, stdout, code := bootstrapCLI(t.Context(), tc.b, tc.args...)
			if want := "fvpn-netbird-bootstrap: " + tc.want + "\n"; stderr != want || code != 1 || stdout != "" {
				t.Fatalf("stderr\n%q\nwant\n%q\nexit %d, stdout %q", stderr, want, code, stdout)
			}
		})
	}
}

// Test17_1_NetBirdBootstrapSaysWhenItsTimeRanOut stops each subcommand while
// NetBird has made a change but not yet answered, once by the command's time
// running out and once by stopping it, and checks that the command says so
// without taking it for a database statement, and that the same command run
// again makes only the changes still missing.
func Test17_1_NetBirdBootstrapSaysWhenItsTimeRanOut(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		hold    string
		stop    bool // stop the command instead of letting its time run out
		want    string
		removed bool
	}{
		{"remove-default-policy runs out of time", []string{"remove-default-policy"}, "DELETE policies", false, timeRanOut + "; " + again, true},
		{"remove-default-policy is stopped", []string{"remove-default-policy"}, "DELETE policies", true, stoppedWords + "; " + again, true},
		{"access runs out of time", accessArgs, "POST policies", false, timeRanOut + "; " + stays, false},
		{"access is stopped", accessArgs, "POST policies", true, stoppedWords + "; " + stays, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeNetBird(t)
			c := newClient(t, f, knownPaid(t))
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			f.hold = tc.hold
			if tc.stop {
				f.held = cancel
			}
			stderr, stdout, code := bootstrapCLI(ctx, c, tc.args...)
			if want := "fvpn-netbird-bootstrap: " + tc.want + "\n"; stderr != want || code != 1 || stdout != "" {
				t.Fatalf("stderr\n%q\nwant\n%q\nexit %d, stdout %q", stderr, want, code, stdout)
			}
			if calls := f.takeCalls(); len(calls) == 0 || !strings.HasPrefix(calls[len(calls)-1], tc.hold) {
				t.Fatalf("NetBird calls %v, want the last to be %s", calls, tc.hold)
			}

			stderr, stdout, code = bootstrapCLI(t.Context(), c, tc.args...)
			if stderr != "" || code != 0 || !strings.Contains(stdout, `"status":"done"`) {
				t.Fatalf("second run: exit %d, stderr %q, stdout %q", code, stderr, stdout)
			}
			calls := f.takeCalls()
			if tc.removed {
				if slices.ContainsFunc(calls, func(c string) bool { return strings.HasPrefix(c, "DELETE ") }) || slices.Contains(f.names("policies"), "Default") {
					t.Fatalf("second run calls %v, policies %v: want Default gone and no second removal", calls, f.names("policies"))
				}
				return
			}
			checkMade(t, f, true)
		})
	}
}

// Test17_1_NetBirdBootstrapPaidGroupsReadStopped checks that a command stopped
// before it read the paid groups says the database did not answer and that
// nothing was changed.
func Test17_1_NetBirdBootstrapPaidGroupsReadStopped(t *testing.T) {
	f := newFakeNetBird(t)
	c := newClient(t, f, knownPaid(t))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	stderr, stdout, code := bootstrapCLI(ctx, c, accessArgs...)
	if want := "fvpn-netbird-bootstrap: " + paidRead + "the command was stopped before the database answered; " + runAgain + "\n"; stderr != want || code != 1 || stdout != "" {
		t.Fatalf("stderr\n%q\nwant\n%q\nexit %d, stdout %q", stderr, want, code, stdout)
	}
	if calls := f.takeCalls(); len(calls) != 0 {
		t.Fatalf("NetBird calls %v", calls)
	}
}

func leaksConnection(text string, leaks []string) bool {
	text = strings.TrimPrefix(text, "fvpn-netbird-bootstrap: ")
	for _, leak := range leaks {
		if leak != "" && strings.Contains(text, leak) {
			// The exact 42501 advice names a public role and command. Count
			// every occurrence so even one extra copy of the login fails.
			if strings.Contains(text, "(SQLSTATE 42501); "+privilegeHint) &&
				strings.Count(text, leak) == strings.Count("fvpn_control", leak)+strings.Count("fvpn-migrate", leak) {
				continue
			}
			return true
		}
	}
	return false
}

func TestSEC02_NetBirdBootstrapConnectionNameOverlapsCommand(t *testing.T) {
	const prefix = "fvpn-netbird-bootstrap: "
	leaks := []string{strings.Split(prefix, "-")[0]}
	if leaksConnection(prefix+"connection failed", leaks) {
		t.Error("public command was mistaken for connection data")
	}
	const advice = "(SQLSTATE 42501); " + privilegeHint
	if leaksConnection(prefix+advice, leaks) {
		t.Error("fixed privilege advice was mistaken for connection data")
	}
	for _, diagnostic := range []string{"connection failed for " + leaks[0], prefix, advice + leaks[0], leaks[0] + advice, advice + advice} {
		if !leaksConnection(prefix+diagnostic, leaks) {
			t.Error("additional connection data went undetected")
		}
	}
}
