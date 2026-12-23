package operations_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The admin progress panel names each step in words (§18.3). Step names are
// an open pattern, so nothing but this test notices when the server starts
// creating a step the portal has no words for.
const operationBannerSource = "../../apps/portal/src/components/common/OperationBanner.tsx"

var (
	stepWordsLine = regexp.MustCompile(`^\s*([a-z][a-z0-9_]*): 'op\.step\.([a-z][a-z0-9_]*)',$`)
	sqlStepsJSON  = regexp.MustCompile(`'(\{"[a-z][a-z0-9_]*":\{[^']*\})'`)
	// A step object starts with its order, required flag or status; an
	// observed_refs entry (reference, observed_at) is not a step.
	sqlStepObject = regexp.MustCompile(`jsonb_build_object\(\s*'([a-z][a-z0-9_]*)',\s*jsonb_build_object\(\s*'(?:order|required|status)'`)
)

// serverCreatedSteps reads every non-test Go file under the given roots and
// returns, with the first place each is written, the step names the server
// writes into operations: keys of
// operations.Step and nodes.StoredStep maps, steps added to such a map by
// index, and steps written by SQL into the operations table.
func serverCreatedSteps(t *testing.T, roots ...string) map[string]string {
	t.Helper()
	fset := token.NewFileSet()
	var files []*ast.File
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if entry.Name() == "testdata" || entry.Name() == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			files = append(files, file)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	// Step names often live in constants (nodes.StepAgentPolicy,
	// dnsoperation.DocumentStep); resolve them by name.
	constants := map[string]string{}
	ambiguous := map[string]bool{}
	for _, file := range files {
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				value := spec.(*ast.ValueSpec)
				for i, name := range value.Names {
					if !strings.HasPrefix(name.Name, "Step") && !strings.HasSuffix(name.Name, "Step") {
						continue
					}
					if i >= len(value.Values) {
						continue
					}
					lit, ok := value.Values[i].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					text, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatal(err)
					}
					if prior, seen := constants[name.Name]; seen && prior != text {
						ambiguous[name.Name] = true
					}
					constants[name.Name] = text
				}
			}
		}
	}

	steps := map[string]string{}
	add := func(name string, pos token.Pos) {
		if _, seen := steps[name]; !seen {
			steps[name] = fset.Position(pos).String()
		}
	}
	resolve := func(expr ast.Expr) (string, bool) {
		switch key := expr.(type) {
		case *ast.BasicLit:
			if key.Kind != token.STRING {
				return "", false
			}
			text, err := strconv.Unquote(key.Value)
			return text, err == nil
		case *ast.Ident, *ast.SelectorExpr:
			name := ""
			if ident, ok := key.(*ast.Ident); ok {
				name = ident.Name
			} else {
				name = key.(*ast.SelectorExpr).Sel.Name
			}
			if ambiguous[name] {
				t.Errorf("%s: step constant %s has more than one value", fset.Position(expr.Pos()), name)
			}
			text, ok := constants[name]
			return text, ok
		}
		return "", false
	}
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.CompositeLit:
				mapType, ok := node.Type.(*ast.MapType)
				if !ok || !isStepType(mapType.Value) {
					return true
				}
				for _, elt := range node.Elts {
					kv, ok := elt.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					name, ok := resolve(kv.Key)
					if !ok {
						t.Errorf("%s: step map key is not a string or a known step constant", fset.Position(kv.Key.Pos()))
						continue
					}
					add(name, kv.Key.Pos())
				}
			case *ast.AssignStmt:
				for i, lhs := range node.Lhs {
					index, ok := lhs.(*ast.IndexExpr)
					if !ok || i >= len(node.Rhs) {
						continue
					}
					value, ok := node.Rhs[i].(*ast.CompositeLit)
					if !ok || !isStepType(value.Type) {
						continue
					}
					name, ok := resolve(index.Index)
					if !ok {
						// A copy loop (steps[name] = ...) adds names it read
						// from another step map, which this scan already saw.
						if _, isIdent := index.Index.(*ast.Ident); isIdent {
							continue
						}
						t.Errorf("%s: step added under a name this test cannot read", fset.Position(index.Index.Pos()))
						continue
					}
					add(name, index.Index.Pos())
				}
			case *ast.BasicLit:
				if node.Kind != token.STRING {
					return true
				}
				text, err := strconv.Unquote(node.Value)
				if err != nil || !(strings.Contains(text, "INSERT INTO operations") || strings.Contains(text, "UPDATE operations")) {
					return true
				}
				for _, match := range sqlStepsJSON.FindAllStringSubmatch(text, -1) {
					var object map[string]map[string]any
					if err := json.Unmarshal([]byte(match[1]), &object); err != nil {
						t.Errorf("%s: steps JSON in SQL does not parse: %v", fset.Position(node.Pos()), err)
						continue
					}
					for name, step := range object {
						if _, ok := step["required"]; ok {
							add(name, node.Pos())
						}
					}
				}
				for _, match := range sqlStepObject.FindAllStringSubmatch(text, -1) {
					add(match[1], node.Pos())
				}
			}
			return true
		})
	}
	return steps
}

// isStepType reports whether expr names operations.Step, Step or StoredStep.
func isStepType(expr ast.Expr) bool {
	switch typ := expr.(type) {
	case *ast.Ident:
		return typ.Name == "Step" || typ.Name == "StoredStep"
	case *ast.SelectorExpr:
		return typ.Sel.Name == "Step" || typ.Sel.Name == "StoredStep"
	}
	return false
}

// adminStepWords reads the STEP_NAME_KEYS table from the operation banner.
func adminStepWords(t *testing.T, source string) map[string]bool {
	t.Helper()
	const start = "const STEP_NAME_KEYS: Record<string, TranslationKey> = {"
	_, rest, found := strings.Cut(source, start+"\n")
	if !found {
		t.Fatalf("%s: %q not found", operationBannerSource, start)
	}
	table, _, found := strings.Cut(rest, "\n};")
	if !found {
		t.Fatalf("%s: STEP_NAME_KEYS has no end", operationBannerSource)
	}
	words := map[string]bool{}
	for _, line := range strings.Split(table, "\n") {
		match := stepWordsLine.FindStringSubmatch(line)
		if match == nil {
			t.Fatalf("%s: STEP_NAME_KEYS line %q is not name: 'op.step.name',", operationBannerSource, line)
		}
		if match[1] != match[2] {
			t.Errorf("%s: step %s uses the words of op.step.%s", operationBannerSource, match[1], match[2])
		}
		words[match[1]] = true
	}
	return words
}

func TestOperations_EveryCreatedStepHasAdminWords(t *testing.T) {
	created := serverCreatedSteps(t, "../../internal", "../../apps")
	// One step from each way the server writes steps, so a scan that stops
	// finding them fails here instead of passing with nothing to check.
	for _, witness := range []string{
		"agent_policy",             // nodes.StoredStep map keyed by a constant
		"netbird_identity_cleanup", // added by index with a constant
		"dns_document",             // added by index with another package's constant
		"snapshot",                 // operations.Step map keyed by a string
		"provider",                 // JSON steps in an INSERT
		"fresh_observation",        // jsonb_build_object steps
	} {
		if _, ok := created[witness]; !ok {
			t.Errorf("the scan no longer finds step %q; if the server stopped creating it, pick another witness for that kind of write", witness)
		}
	}

	source, err := os.ReadFile(operationBannerSource)
	if err != nil {
		t.Fatal(err)
	}
	words := adminStepWords(t, string(source))
	var missing []string
	for name, where := range created {
		if !words[name] {
			missing = append(missing, name+" (created at "+where+")")
		}
	}
	sort.Strings(missing)
	for _, step := range missing {
		t.Errorf("admin progress panel has no words for step %s; add it to STEP_NAME_KEYS in OperationBanner.tsx and op.step.* in both locales", step)
	}
}
