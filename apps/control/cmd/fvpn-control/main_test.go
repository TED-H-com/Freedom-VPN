package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/apps/control"
	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/config/startcheck"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
)

// TestMain_ControlServesItsPoolMetrics reads run in main.go: it must register
// the pool's metrics under fvpn_control on a registry and pass that registry,
// with the same pool, to control.Servers. Starting the binary needs a database and an
// identity provider, so the wiring is checked in the source.
func TestMain_ControlServesItsPoolMetrics(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var run *ast.FuncDecl
	for _, d := range file.Decls {
		if f, ok := d.(*ast.FuncDecl); ok && f.Name.Name == "run" {
			run = f
		}
	}
	if run == nil {
		t.Fatal("main.go has no run")
	}
	selector := func(e ast.Expr, pkg, name string) bool {
		s, ok := e.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		x, ok := s.X.(*ast.Ident)
		return ok && x.Name == pkg && s.Sel.Name == name
	}
	ident := func(e ast.Expr) string {
		if i, ok := e.(*ast.Ident); ok {
			return i.Name
		}
		return ""
	}
	registered, registeredAt := "", token.NoPos
	var served bool
	ast.Inspect(run.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if selector(call.Fun, "poolmetrics", "Register") && len(call.Args) == 3 {
			if lit, ok := call.Args[1].(*ast.BasicLit); ok && lit.Value == `"fvpn_control"` && ident(call.Args[2]) == "pool" {
				registered, registeredAt = ident(call.Args[0]), call.Pos()
			}
		}
		if selector(call.Fun, "control", "Servers") && len(call.Args) == 2 && registered != "" && call.Pos() > registeredAt {
			lit, ok := call.Args[1].(*ast.CompositeLit)
			if !ok || !selector(lit.Type, "control", "Dependencies") {
				return true
			}
			fields := map[string]string{}
			for _, e := range lit.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					fields[ident(kv.Key)] = ident(kv.Value)
				}
			}
			served = fields["Metrics"] == registered && fields["Pool"] == "pool"
		}
		return true
	})
	if registered == "" || !served {
		t.Fatalf("run must call poolmetrics.Register(registry, %q, pool) and then pass that registry and pool to %s", "fvpn_control", "control.Servers")
	}
}

// TestMain_ControlSizesItsPoolFromTheSetting reads run in main.go: the one
// prepared.Open call must use the options control.PoolOptions returns for the loaded
// configuration, so control_db_max_connections sizes the pool control serves
// from. PoolOptions itself is tested in package control.
func TestMain_ControlSizesItsPoolFromTheSetting(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var run *ast.FuncDecl
	for _, d := range file.Decls {
		if f, ok := d.(*ast.FuncDecl); ok && f.Name.Name == "run" {
			run = f
		}
	}
	if run == nil {
		t.Fatal("main.go has no run")
	}
	selector := func(e ast.Expr, pkg, name string) bool {
		s, ok := e.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		x, ok := s.X.(*ast.Ident)
		return ok && x.Name == pkg && s.Sel.Name == name
	}
	ident := func(e ast.Expr) string {
		if i, ok := e.(*ast.Ident); ok {
			return i.Name
		}
		return ""
	}
	loaded := ""
	options, optionsAt := "", token.NoPos
	prepared, preparedAt := "", token.NoPos
	opens, sized := 0, false
	ast.Inspect(run.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Rhs) != 1 || len(n.Lhs) != 2 {
				return true
			}
			call, ok := n.Rhs[0].(*ast.CallExpr)
			if !ok {
				return true
			}
			if selector(call.Fun, "config", "Load") {
				loaded = ident(n.Lhs[0])
			}
			if selector(call.Fun, "control", "PoolOptions") && len(call.Args) == 1 && loaded != "" && ident(call.Args[0]) == loaded {
				options, optionsAt = ident(n.Lhs[0]), n.Pos()
			}
			if selector(call.Fun, "startcheck", "StartupDatabaseURL") && len(call.Args) == 3 && options != "" && n.Pos() > optionsAt && ident(call.Args[2]) == options {
				prepared, preparedAt = ident(n.Lhs[0]), n.Pos()
			}
		case *ast.CallExpr:
			if selector(n.Fun, "db", "Open") || (prepared != "" && selector(n.Fun, prepared, "Open")) {
				opens++
				sized = len(n.Args) == 1 && n.Pos() > preparedAt && selector(n.Fun, prepared, "Open")
			}
		}
		return true
	})
	if opens != 1 || !sized {
		t.Fatalf("run must open its one pool using the checked settings and options from control.PoolOptions on the configuration config.Load returned; found %d pool opens", opens)
	}
}

// TestMain_ControlLogsItsBuildAtStartup reads run in main.go: the startup
// "effective configuration" record must carry a "build" field set to
// buildinfo.Line("fvpn-control"), so an operator can tell from the first log line
// which release and commit is running.
func TestMain_ControlLogsItsBuildAtStartup(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		if msg, ok := call.Args[0].(*ast.BasicLit); !ok || msg.Value != `"effective configuration"` {
			return true
		}
		for i := 1; i+1 < len(call.Args); i += 2 {
			key, ok := call.Args[i].(*ast.BasicLit)
			if !ok || key.Value != `"build"` {
				continue
			}
			value, ok := call.Args[i+1].(*ast.CallExpr)
			if !ok || len(value.Args) != 1 {
				continue
			}
			s, ok := value.Fun.(*ast.SelectorExpr)
			if !ok {
				continue
			}
			pkg, ok := s.X.(*ast.Ident)
			arg, argOK := value.Args[0].(*ast.BasicLit)
			if ok && argOK && pkg.Name == "buildinfo" && s.Sel.Name == "Line" && arg.Value == `"fvpn-control"` {
				found++
			}
		}
		return true
	})
	if found != 1 {
		t.Fatalf("main.go logs the build on the effective configuration record %d times, want 1", found)
	}
}

// TestMain_ControlVersionPrintsTheBuildAndStops runs fvpn-control -version: it must
// print one line naming the program and its build, and return before it reads
// configuration or a database secret.
func TestMain_ControlVersionPrintsTheBuildAndStops(t *testing.T) {
	originalFlags, originalArgs := flag.CommandLine, os.Args
	t.Cleanup(func() { flag.CommandLine = originalFlags; os.Args = originalArgs })
	flag.CommandLine = flag.NewFlagSet("TEST ONLY fvpn-control", flag.ContinueOnError)
	os.Args = []string{"fvpn-control", "-version", "-config", filepath.Join(t.TempDir(), "absent-config.json")}
	t.Setenv("FVPN_DATABASE_URL_FILE", filepath.Join(t.TempDir(), "absent-database-secret"))
	var out, logs bytes.Buffer
	if err := run(slog.New(slog.NewTextHandler(&logs, nil)), &out); err != nil {
		t.Fatalf("-version: %v", err)
	}
	line := out.String()
	if !strings.HasPrefix(line, "fvpn-control ") || !strings.HasSuffix(line, "\n") || strings.Count(line, "\n") != 1 {
		t.Fatalf("-version printed %q, want one line starting with %q", line, "fvpn-control ")
	}
	if logs.Len() != 0 {
		t.Fatalf("-version wrote log records: %q", logs.String())
	}
}

// TestMain_ControlCheckConfigPrintsEachSettingAndFailsWithoutLogging runs
// fvpn-control -check-config: it prints one line per setting to standard output,
// writes no log records, and returns the error main turns into exit status 1
// without logging; an unreadable configuration stops it after one line.
func TestMain_ControlCheckConfigPrintsEachSettingAndFailsWithoutLogging(t *testing.T) {
	originalFlags, originalArgs := flag.CommandLine, os.Args
	t.Cleanup(func() { flag.CommandLine = originalFlags; os.Args = originalArgs })
	runCheck := func(t *testing.T, args ...string) string {
		t.Helper()
		flag.CommandLine = flag.NewFlagSet("TEST ONLY fvpn-control", flag.ContinueOnError)
		os.Args = append([]string{"fvpn-control", "-check-config"}, args...)
		var out, logs bytes.Buffer
		if err := run(slog.New(slog.NewTextHandler(&logs, nil)), &out); !errors.Is(err, errCheckFailed) {
			t.Fatalf("-check-config returned %v, want errCheckFailed", err)
		}
		if logs.Len() != 0 {
			t.Fatalf("-check-config wrote log records: %q", logs.String())
		}
		return out.String()
	}
	absent := filepath.Join(t.TempDir(), "absent")
	t.Setenv("FVPN_DATABASE_URL_FILE", absent)
	if out := runCheck(t, "-config", absent+".json"); out != "fvpn-control configuration check\nFAIL  configuration: cannot open configuration\n1 of 1 checks failed; fvpn-control does not start until they pass.\n"+control.CheckNotReached+"\nRead-only check. Nothing was changed. Checking oidc_issuer does not verify a real sign-in.\n" {
		t.Fatalf("unreadable configuration printed:\n%s", out)
	}
	out := runCheck(t)
	if !strings.HasPrefix(out, "fvpn-control configuration check\nok    configuration\n") || !strings.Contains(out, "\nFAIL  database_url_file: cannot read secret file\n") || !strings.Contains(out, "checks failed; fvpn-control does not start until they pass.\n") {
		t.Fatalf("configuration with absent files printed:\n%s", out)
	}
	source, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	exit := strings.Index(string(source), "if errors.Is(err, errCheckFailed) {\n\t\t\tos.Exit(1)\n\t\t}")
	if exit < 0 || exit > strings.Index(string(source), "log.Error(") {
		t.Fatal("main must exit 1 on errCheckFailed before it logs anything")
	}
}

// TestMain_ControlCheckConnectionsAddsTheDatabaseAndFailsWithoutLogging runs
// fvpn-control -check-connections: after the -check-config lines it connects to
// the database, here a loopback port with nothing listening, prints why in
// words without the database URL, writes no log records, and returns the error
// main turns into exit status 1. An unreadable configuration stops it before
// any connection. The identity provider is skipped because the default configuration
// fails control's own settings check, and Stripe because its members file fails
// its own.
func TestMain_ControlCheckConnectionsAddsTheDatabaseAndFailsWithoutLogging(t *testing.T) {
	originalFlags, originalArgs := flag.CommandLine, os.Args
	t.Cleanup(func() { flag.CommandLine = originalFlags; os.Args = originalArgs })
	clearPGEnv(t)
	runCheck := func(t *testing.T, args ...string) string {
		t.Helper()
		flag.CommandLine = flag.NewFlagSet("TEST ONLY fvpn-control", flag.ContinueOnError)
		os.Args = append([]string{"fvpn-control"}, args...)
		var out, logs bytes.Buffer
		if err := run(slog.New(slog.NewTextHandler(&logs, nil)), &out); !errors.Is(err, errCheckFailed) {
			t.Fatalf("%s returned %v, want errCheckFailed", args[0], err)
		}
		if logs.Len() != 0 {
			t.Fatalf("%s wrote log records: %q", args[0], logs.String())
		}
		return out.String()
	}
	dir := t.TempDir()
	if out := runCheck(t, "-check-connections", "-config", filepath.Join(dir, "absent.json")); out != "fvpn-control configuration check\nFAIL  configuration: cannot open configuration\n1 of 1 checks failed; fvpn-control does not start until they pass.\n"+control.CheckNotReached+"\nRead-only check. Nothing was changed. Checking oidc_issuer does not verify a real sign-in.\n" {
		t.Fatalf("unreadable configuration printed:\n%s", out)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	_ = ln.Close()
	url := filepath.Join(dir, "database-url")
	if err := os.WriteFile(url, []byte("postgres://fvpn_control:TEST-ONLY-database-secret@"+closed+"/fvpn?sslmode=disable"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FVPN_DATABASE_URL_FILE", url)
	for _, name := range []string{"FVPN_PUBLIC_ADDRESS", "FVPN_AGENT_ADDRESS", "FVPN_METRICS_ADDRESS"} {
		t.Setenv(name, "127.0.0.1:0")
	}
	out := runCheck(t, "-check-connections")
	if !strings.HasPrefix(out, "fvpn-control configuration check\nok    configuration\n") || !strings.Contains(out, "\nFAIL  database: nothing accepts connections at the database address\n") || !strings.Contains(out, "\nskip  oidc_issuer: control settings did not pass their check\nskip  Stripe (members_config_file): members_config_file did not pass its check\nok    public_address 127.0.0.1:0\nok    agent_address 127.0.0.1:0\nok    metrics_address 127.0.0.1:0\n") || !strings.HasSuffix(out, "checks failed; fvpn-control does not start until they pass.\n"+control.CheckConnectionsNotReached+"\nRead-only check. Nothing was changed. Checking oidc_issuer does not verify a real sign-in.\n") {
		t.Fatalf("-check-connections printed:\n%s", out)
	}
	if strings.Contains(out, "TEST-ONLY-database-secret") || strings.Contains(out, closed) {
		t.Fatalf("-check-connections printed the database URL:\n%s", out)
	}
	accepted := recordUnverifiedDatabase(t)
	if offline := runCheck(t, "-check-config"); !strings.Contains(offline, "FAIL  database_url_file: "+db.UnverifiedTransportWarning) {
		t.Error("missing offline transport refusal")
	}
	out = runCheck(t, "-check-connections")
	select {
	case <-accepted:
		t.Error("attempted a connection despite rejected transport")
	default:
	}
	if !strings.Contains(out, "FAIL  database_url_file: "+db.UnverifiedTransportWarning) || !strings.Contains(out, "skip  database: database_url_file did not pass its check") {
		t.Error("missing transport refusal or skipped check")
	}
}

func TestSEC02_StartupWarnsAndOpensUnverifiedDatabase(t *testing.T) {
	originalFlags, originalArgs := flag.CommandLine, os.Args
	t.Cleanup(func() { flag.CommandLine = originalFlags; os.Args = originalArgs })
	flag.CommandLine = flag.NewFlagSet("TEST ONLY", flag.ContinueOnError)
	os.Args = []string{"fvpn-control"}
	clearPGEnv(t)
	t.Setenv("FVPN_PUBLIC_ORIGIN", "https://example.com")
	t.Setenv("FVPN_OIDC_ISSUER", "https://example.invalid")
	t.Setenv("FVPN_OIDC_CLIENT_ID", "test")
	t.Setenv("FVPN_TLS_CERTIFICATE_FILE", "cert")
	t.Setenv("FVPN_TLS_KEY_FILE", "key")
	t.Setenv("FVPN_AGENT_CA_FILE", "ca")
	accepted := recordUnverifiedDatabase(t)
	var out, logs bytes.Buffer
	err := run(slog.New(slog.NewTextHandler(&logs, nil)), &out)
	// The recorder closes the connection, so startup stops at the pool ping.
	if err == nil || err.Error() != "database connection failed" {
		t.Errorf("expected failure opening the database, got %v", err)
	}
	select {
	case <-accepted:
	default:
		t.Error("direct startup did not attempt the database connection")
	}
	if count := strings.Count(logs.String(), db.UnverifiedTransportWarning); count != 1 || !strings.Contains(logs.String(), fmt.Sprintf("level=WARN msg=%q", db.UnverifiedTransportWarning)) {
		t.Errorf("expected one transport warning at WARN level, got %d messages", count)
	}
	if out.Len() != 0 || strings.Contains(logs.String(), "TEST-ONLY-dsn-marker") {
		t.Error("unexpected output or logged database credentials")
	}
}

func clearPGEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{"PGHOST", "PGPORT", "PGUSER", "PGPASSWORD", "PGDATABASE", "PGSSLMODE", "PGSSLROOTCERT", "PGSERVICE", "PGSERVICEFILE", "PGPASSFILE", "PGCONNECT_TIMEOUT", "PGTARGETSESSIONATTRS"} {
		t.Setenv(name, "")
	}
}

func recordUnverifiedDatabase(t *testing.T) <-chan struct{} {
	t.Helper()
	// Both targets stay on this machine. The non-loopback fallback
	// disqualifies the entire host list, including the first target.
	recorder, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { recorder.Close() })
	accepted := make(chan struct{}, 1)
	go func() {
		for {
			conn, err := recorder.Accept()
			if err != nil {
				return
			}
			select {
			case accepted <- struct{}{}:
			default:
			}
			conn.Close()
		}
	}()
	dsn := fmt.Sprintf("host=127.0.0.1,0.0.0.0 port=%d sslmode=disable user=TEST-ONLY-dsn-marker", recorder.Addr().(*net.TCPAddr).Port)
	url := filepath.Join(t.TempDir(), "database-url")
	if err := os.WriteFile(url, []byte(dsn), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FVPN_DATABASE_URL_FILE", url)
	return accepted
}

// TestMain_ControlLogsWhichListeningAddressStoppedIt shows what fvpn-control logs
// when a listening address stops it: the setting, the address and the reason
// in our own words, never the operating system's error text, then the stop.
func TestMain_ControlLogsWhichListeningAddressStoppedIt(t *testing.T) {
	logs := func(err error) string {
		var out bytes.Buffer
		logStopped(slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		}})), err)
		return out.String()
	}
	err := fmt.Errorf("start: %w", &startcheck.ListenError{Setting: "agent_address", Address: "127.0.0.1:9443", Reason: "another program already listens on that port, such as an fvpn-control that is still running", Err: errors.New("TEST ONLY operating system text")})
	want := `level=ERROR msg="listening address unusable" setting=agent_address address=127.0.0.1:9443 reason="another program already listens on that port, such as an fvpn-control that is still running"` + "\n" +
		`level=ERROR msg="control stopped" error_code=STARTUP_OR_RUNTIME_FAILURE` + "\n"
	if got := logs(err); got != want {
		t.Fatalf("logs:\n%s\nwant:\n%s", got, want)
	}
	if got, want := logs(errors.New("TEST ONLY operating system text")), `level=ERROR msg="control stopped" error_code=STARTUP_OR_RUNTIME_FAILURE`+"\n"; got != want {
		t.Fatalf("logs for another error:\n%s\nwant:\n%s", got, want)
	}
}

func TestAT28_RejectPositionalBeforeDiagnostics(t *testing.T) {
	originalFlags, originalArgs := flag.CommandLine, os.Args
	t.Cleanup(func() { flag.CommandLine = originalFlags; os.Args = originalArgs })
	dir := t.TempDir()
	database := filepath.Join(dir, "database")
	if err := os.WriteFile(database, []byte("postgres://127.0.0.1:1/test?sslmode=disable"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FVPN_DATABASE_URL_FILE", database)
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte(`{"public_origin":"https://example.com","oidc_issuer":"https://example.invalid","oidc_client_id":"test","tls_certificate_file":"cert","tls_key_file":"key","agent_ca_file":"ca","migrate_on_start":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, diagnostic := range []string{"-version", "-check-config", "-check-connections"} {
		flag.CommandLine = flag.NewFlagSet("TEST ONLY", flag.ContinueOnError)
		os.Args = []string{"fvpn-control", "-config", path, "TEST-ONLY-positional", diagnostic}
		var out, logs bytes.Buffer
		err := run(slog.New(slog.NewTextHandler(&logs, nil)), &out)
		if err == nil || err.Error() != "unexpected positional arguments" || out.Len() != 0 || logs.Len() != 0 {
			t.Errorf("%s: expected fixed usage error before startup, got %v, stdout bytes %d, log bytes %d", diagnostic, err, out.Len(), logs.Len())
		}
	}
}

func TestSEC02_ListenerDiagnosticsAndLogsOmitMalformedAddress(t *testing.T) {
	c := config.Defaults()
	c.MetricsAddress = "https://MARK-user:MARK-pass@example.com/\nMARK-line"
	var out, diagnostics, logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	logger.Info("effective configuration", "config", c.Effective())
	results := startcheck.Listen(t.Context(), "fvpn-control", []startcheck.Address{{Setting: "metrics_address", Address: c.MetricsAddress}})
	logStopped(logger, results[0].Err)
	if err := startcheck.Report(&out, &diagnostics, "fvpn-control", results, "", true, errCheckFailed); !errors.Is(err, errCheckFailed) {
		t.Fatal(err)
	}
	for _, b := range []*bytes.Buffer{&out, &logs, &diagnostics} {
		if strings.Contains(b.String(), "MARK-") {
			t.Error("malformed address leaked")
		}
	}
	if !strings.Contains(out.String(), "FAIL  metrics_address:") || !strings.Contains(logs.String(), "metrics_address") {
		t.Error("missing setting")
	}
}
