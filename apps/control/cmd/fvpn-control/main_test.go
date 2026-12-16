package main

import (
	"go/ast"
	"go/parser"
	"go/token"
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
