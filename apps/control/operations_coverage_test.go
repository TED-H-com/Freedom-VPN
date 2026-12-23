package control

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/audit"
	"github.com/TED-H-com/Freedom-VPN/internal/httpapi/gen"
	"github.com/TED-H-com/Freedom-VPN/internal/members/httpadapter"
	"github.com/TED-H-com/Freedom-VPN/internal/nodes/httpwire"
	"github.com/TED-H-com/Freedom-VPN/internal/operations"
)

// productionHandlerTypes lists the strict handler sets each production domain
// returns from its Build (handlers.go, server.go and wire_*.go). A domain that
// adds or drops a handler set changes this list too;
// builtHandlerCounts below notices when it does not.
func productionHandlerTypes() map[string][]reflect.Type {
	return map[string][]reflect.Type{
		"control-core": {reflect.TypeFor[operations.Store](), reflect.TypeFor[*audit.Store]()},
		"members":      {reflect.TypeFor[httpadapter.Handlers]()},
		"nodes":        {reflect.TypeFor[*httpwire.Handlers]()},
		"policies":     {reflect.TypeFor[*PoliciesHandler]()},
		"usage":        {reflect.TypeFor[*UsageHandler]()},
	}
}

// A documented operation must never answer NOT_IMPLEMENTED in a release
// (pkg/apierr/codes.go). The composite answers that only when no handler set
// has the operation's method, so every contract operation needs exactly one
// production owner with the generated signature.
func TestAPI01_EveryContractOperationHasOneProductionHandler(t *testing.T) {
	sets := productionHandlerTypes()
	names := make([]string, 0, len(Domains()))
	for _, domain := range Domains() {
		names = append(names, domain.Name)
		if _, ok := sets[domain.Name]; !ok {
			t.Errorf("domain %q has no entry in productionHandlerTypes", domain.Name)
		}
	}
	if len(sets) != len(names) {
		t.Errorf("productionHandlerTypes has %d domains, Domains() has %v", len(sets), names)
	}

	counts := builtHandlerCounts(t)
	for domain, types := range sets {
		if counts[domain] != len(types) {
			t.Errorf("domain %q returns %d handler sets in its Build, productionHandlerTypes lists %d", domain, counts[domain], len(types))
		}
	}

	contract := reflect.TypeFor[gen.StrictServerInterface]()
	if contract.NumMethod() == 0 {
		t.Fatal("the generated contract has no operations")
	}
	var missing, doubled []string
	for i := 0; i < contract.NumMethod(); i++ {
		operation := contract.Method(i)
		var owners []string
		for domain, types := range sets {
			for _, typ := range types {
				// A method value's type drops the receiver, as in Composite.owner.
				method := reflect.Zero(typ).MethodByName(operation.Name)
				if method.IsValid() && method.Type() == operation.Type {
					owners = append(owners, domain+"/"+typ.String())
				}
			}
		}
		switch len(owners) {
		case 0:
			missing = append(missing, operation.Name)
		case 1:
		default:
			sort.Strings(owners)
			doubled = append(doubled, operation.Name+" "+owners[0]+" "+owners[1])
		}
	}
	if len(missing) > 0 {
		t.Errorf("%d contract operations have no production handler and would answer NOT_IMPLEMENTED: %v", len(missing), missing)
	}
	if len(doubled) > 0 {
		t.Errorf("operations with more than one production handler (Compose refuses these at startup): %v", doubled)
	}
}

// builtHandlerCounts reads this package's non-test sources and counts, per
// Domain{Name: ...} literal, the entries of the Handlers lists its Build
// returns. The handlers are built from live dependencies, so the test reads
// the source instead of calling Build.
func builtHandlerCounts(t *testing.T) map[string]int {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			domain, ok := n.(*ast.CompositeLit)
			if !ok || !isIdent(domain.Type, "Domain") {
				return true
			}
			var domainName string
			var build ast.Expr
			for _, element := range domain.Elts {
				kv, ok := element.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				switch {
				case isIdent(kv.Key, "Name"):
					if lit, ok := kv.Value.(*ast.BasicLit); ok && lit.Kind == token.STRING {
						domainName, _ = strconv.Unquote(lit.Value)
					}
				case isIdent(kv.Key, "Build"):
					build = kv.Value
				}
			}
			if domainName == "" || build == nil {
				t.Errorf("%s: a Domain literal without a plain Name and Build", fset.Position(domain.Pos()))
				return false
			}
			ast.Inspect(build, func(n ast.Node) bool {
				built, ok := n.(*ast.CompositeLit)
				if !ok || !isIdent(built.Type, "Built") {
					return true
				}
				for _, element := range built.Elts {
					kv, ok := element.(*ast.KeyValueExpr)
					if !ok || !isIdent(kv.Key, "Handlers") {
						continue
					}
					list, ok := kv.Value.(*ast.CompositeLit)
					if !ok {
						t.Errorf("%s: domain %q builds its Handlers list in a way this test cannot read", fset.Position(kv.Pos()), domainName)
						continue
					}
					if entries := len(list.Elts); entries > counts[domainName] {
						counts[domainName] = entries
					}
				}
				return true
			})
			return false
		})
	}
	return counts
}

func isIdent(expr ast.Expr, name string) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == name
}
