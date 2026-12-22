package main

import (
	"errors"
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/apps/worker"
)

func TestAPI01_StartupPoolBoundBeforeDatabase(t *testing.T) {
	originalFlags, originalArgs := flag.CommandLine, os.Args
	t.Cleanup(func() { flag.CommandLine = originalFlags; os.Args = originalArgs })
	flag.CommandLine = flag.NewFlagSet("TEST ONLY worker", flag.ContinueOnError)
	os.Args = []string{"fvpn-worker"}
	t.Setenv("FVPN_WORKER_CONCURRENCY", "12")
	// No secret exists: the budget must reject startup before a database read.
	t.Setenv("FVPN_DATABASE_URL_FILE", filepath.Join(t.TempDir(), "absent-database-secret"))
	err := run(slog.New(slog.NewTextHandler(io.Discard, nil)))
	var bound *worker.PoolBudgetError
	if !errors.As(err, &bound) || bound.Maximum != 11 || !strings.Contains(err.Error(), "largest accepted worker_concurrency is 11") {
		t.Fatalf("startup: %v", err)
	}
	t.Log(err)
}

// TestMain_WorkerServesItsPoolMetrics reads run in main.go: it must register
// the pool's metrics under fvpn_worker on a registry and pass that registry,
// with the same pool, to worker.Open. Starting the binary needs a database and an
// identity provider, so the wiring is checked in the source.
func TestMain_WorkerServesItsPoolMetrics(t *testing.T) {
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
			if lit, ok := call.Args[1].(*ast.BasicLit); ok && lit.Value == `"fvpn_worker"` && ident(call.Args[2]) == "pool" {
				registered, registeredAt = ident(call.Args[0]), call.Pos()
			}
		}
		if selector(call.Fun, "worker", "Open") && len(call.Args) == 2 && registered != "" && call.Pos() > registeredAt {
			lit, ok := call.Args[1].(*ast.CompositeLit)
			if !ok || !selector(lit.Type, "worker", "Dependencies") {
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
		t.Fatalf("run must call poolmetrics.Register(registry, %q, pool) and then pass that registry and pool to %s", "fvpn_worker", "worker.Open")
	}
}

func TestAT28_WorkerCheckConfigReturnsSettingWithoutStartup(t *testing.T) {
	saved, args := flag.CommandLine, os.Args
	t.Cleanup(func() { flag.CommandLine = saved; os.Args = args })
	flag.CommandLine = flag.NewFlagSet("TEST ONLY worker", flag.ContinueOnError)
	flag.CommandLine.SetOutput(io.Discard)
	os.Args = []string{"fvpn-worker", "-check-config"}
	d := t.TempDir()
	t.Setenv("FVPN_DATABASE_URL_FILE", filepath.Join(d, "missing"))
	var output strings.Builder
	err := run(slog.New(slog.NewJSONHandler(&output, nil)))
	var setting interface{ Setting() string }
	if !errors.As(err, &setting) || setting.Setting() != "database_url_file" || strings.Contains(err.Error(), d) || output.Len() != 0 {
		t.Fatalf("unexpected preflight error or startup logging: %v", err)
	}
}
