package main

import (
	"bytes"
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
// db.Open call must take the options control.PoolOptions returns for the loaded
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
		case *ast.CallExpr:
			if selector(n.Fun, "db", "Open") {
				opens++
				sized = len(n.Args) == 3 && options != "" && n.Pos() > optionsAt && ident(n.Args[2]) == options
			}
		}
		return true
	})
	if opens != 1 || !sized {
		t.Fatalf("run must open its one pool with db.Open(ctx, dsn, opts), where opts comes from control.PoolOptions on the configuration config.Load returned; found %d db.Open calls", opens)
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
