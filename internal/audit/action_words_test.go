package audit_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The admin audit log names each recorded action in words (§16.4). Actions
// are an open dotted pattern, so nothing but this test notices when the
// server starts recording an action the portal has no words for.
const (
	auditRepoRoot    = "../.."
	auditWordsSource = "../../apps/portal/src/lib/auditWords.ts"
	auditWordsStart  = "const ACTION_LABELS: Readonly<Record<string, TranslationKey>> = {\n"
)

var (
	auditActionPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)
	actionWordsEntry   = regexp.MustCompile(`'([a-z0-9_.]+)':\s*'admin\.audit\.action\.([a-z0-9_.]+)',`)
	actionWordsComment = regexp.MustCompile(`(?m)^\s*//.*$`)
	// The database writes its own audit rows from SQL functions.
	sqlAuditInsert = regexp.MustCompile(`(?i)INSERT INTO (?:public\.)?audit_events\b`)
	sqlAuditAction = regexp.MustCompile(`(?i)INSERT INTO (?:public\.)?audit_events\(actor,actor_type,action,[^)]*\)\s*VALUES\((?:'[^']*'|\w+),'[^']*','([^']*)'`)
	sqlCheckValues = regexp.MustCompile(`CHECK\(\w+ IN \(([^)]*)\)\)`)
)

type sourceFile struct {
	dir     string            // repository-relative package directory
	file    *ast.File         // parsed without tests
	imports map[string]string // local name -> repository-relative directory
}

type sourceName struct{ dir, name string }

type funcIn struct {
	src  sourceFile
	decl *ast.FuncDecl
}

type paramRef struct {
	fn    sourceName
	index int
}

// valueAt is one value an action can take and where it is written.
type valueAt struct {
	text string
	pos  token.Pos
}

// storedActionParts are the variables an action is built from that the
// server reads back from its database, with the CHECK constraint that limits
// what the column can hold. The test reads each constraint from its
// migration, so a new value cannot slip in unnoticed.
var storedActionParts = map[sourceName]struct {
	migration, check string
	values           []string
}{
	{"internal/billing", "kind"}: {
		migration: "db/migrations/00120_members_billing.sql",
		check:     "kind TEXT NOT NULL CHECK(kind IN ('checkout','portal'))",
		values:    []string{"checkout", "portal"},
	},
}

// actionScan follows every value that reaches the Action field of an
// audit.Entry or db.AuditEvent back to the string literals and constants it
// comes from: through local variables, the arguments every caller passes for
// a parameter, the results of the functions that compute it, and the joins
// that build it from parts.
type actionScan struct {
	t      *testing.T
	fset   *token.FileSet
	files  []sourceFile
	consts map[sourceName]string
	funcs  map[sourceName][]funcIn
	params map[paramRef][]valueAt
	busy   map[paramRef]bool
}

func scanRecordedAuditActions(t *testing.T, roots ...string) map[string]string {
	t.Helper()
	module := readModulePath(t)
	s := &actionScan{
		t:      t,
		fset:   token.NewFileSet(),
		consts: map[sourceName]string{},
		funcs:  map[sourceName][]funcIn{},
		params: map[paramRef][]valueAt{},
		busy:   map[paramRef]bool{},
	}
	for _, root := range roots {
		err := filepath.WalkDir(filepath.Join(auditRepoRoot, root), func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if entry.Name() == "testdata" || entry.Name() == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(s.fset, name, nil, 0)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(auditRepoRoot, filepath.Dir(name))
			if err != nil {
				return err
			}
			src := sourceFile{dir: filepath.ToSlash(rel), file: file, imports: map[string]string{}}
			for _, spec := range file.Imports {
				importPath, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					return err
				}
				dir, ok := strings.CutPrefix(importPath, module+"/")
				if !ok {
					continue
				}
				local := path.Base(dir)
				if spec.Name != nil {
					local = spec.Name.Name
				}
				src.imports[local] = dir
			}
			s.files = append(s.files, src)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	for _, src := range s.files {
		for _, decl := range src.file.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				key := sourceName{src.dir, decl.Name.Name}
				s.funcs[key] = append(s.funcs[key], funcIn{src, decl})
			case *ast.GenDecl:
				if decl.Tok != token.CONST {
					continue
				}
				for _, spec := range decl.Specs {
					value := spec.(*ast.ValueSpec)
					for i, name := range value.Names {
						if i >= len(value.Values) {
							continue
						}
						if lit, ok := value.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
							text, err := strconv.Unquote(lit.Value)
							if err != nil {
								t.Fatal(err)
							}
							s.consts[sourceName{src.dir, name.Name}] = text
						}
					}
				}
			}
		}
	}

	// Every Action field of an audit entry the server builds.
	actions := map[string]string{}
	for _, src := range s.files {
		for _, decl := range src.file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				lit, ok := node.(*ast.CompositeLit)
				if !ok || !isAuditEntryType(src, lit.Type) {
					return true
				}
				for _, elt := range lit.Elts {
					kv, ok := elt.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					key, ok := kv.Key.(*ast.Ident)
					if !ok || key.Name != "Action" {
						continue
					}
					// The audit package itself copies the action of an
					// entry it was handed.
					if sel, ok := kv.Value.(*ast.SelectorExpr); ok && src.dir == "internal/audit" && sel.Sel.Name == "Action" {
						continue
					}
					for _, value := range s.values(src, fn, kv.Value, 0) {
						if !auditActionPattern.MatchString(value.text) {
							s.fail(value.pos, "audit action %q is not a dotted action name", value.text)
							continue
						}
						if _, seen := actions[value.text]; !seen {
							actions[value.text] = s.fset.Position(value.pos).String()
						}
					}
				}
				return true
			})
		}
	}
	return actions
}

func readModulePath(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(auditRepoRoot, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if module, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			return strings.TrimSpace(module)
		}
	}
	t.Fatal("go.mod names no module")
	return ""
}

// isAuditEntryType reports whether a composite literal builds an audit.Entry
// or a db.AuditEvent, the two types an audit row is written from.
func isAuditEntryType(src sourceFile, expr ast.Expr) bool {
	switch typ := expr.(type) {
	case *ast.Ident:
		return (src.dir == "internal/audit" && typ.Name == "Entry") ||
			(src.dir == "internal/db" && typ.Name == "AuditEvent")
	case *ast.SelectorExpr:
		pkg, ok := typ.X.(*ast.Ident)
		if !ok {
			return false
		}
		dir := src.imports[pkg.Name]
		return (dir == "internal/audit" && typ.Sel.Name == "Entry") ||
			(dir == "internal/db" && typ.Sel.Name == "AuditEvent")
	}
	return false
}

// callsFunc reports whether call calls the named function or method: by its
// bare name inside its own package, through the import of its package, or
// as a method on a value inside its own package.
func callsFunc(src sourceFile, call *ast.CallExpr, fn sourceName) bool {
	switch callee := call.Fun.(type) {
	case *ast.Ident:
		return src.dir == fn.dir && callee.Name == fn.name
	case *ast.SelectorExpr:
		if callee.Sel.Name != fn.name {
			return false
		}
		if pkg, ok := callee.X.(*ast.Ident); ok {
			if dir, imported := src.imports[pkg.Name]; imported {
				return dir == fn.dir
			}
		}
		return src.dir == fn.dir
	}
	return false
}

func (s *actionScan) fail(pos token.Pos, format string, args ...any) {
	s.t.Errorf("%s: "+format, append([]any{s.fset.Position(pos)}, args...)...)
}

// values returns every string expr can hold in the function fn of src. It
// fails the test for an expression it cannot follow, so the scan never
// passes on fewer actions than the server records.
func (s *actionScan) values(src sourceFile, fn *ast.FuncDecl, expr ast.Expr, depth int) []valueAt {
	if depth > 12 {
		s.fail(expr.Pos(), "audit action is passed through too many steps to follow")
		return nil
	}
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			s.fail(e.Pos(), "audit action is not a string")
			return nil
		}
		text, err := strconv.Unquote(e.Value)
		if err != nil {
			s.t.Fatal(err)
		}
		return []valueAt{{text, e.Pos()}}
	case *ast.ParenExpr:
		return s.values(src, fn, e.X, depth+1)
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			break
		}
		left := s.values(src, fn, e.X, depth+1)
		right := s.values(src, fn, e.Y, depth+1)
		var out []valueAt
		for _, l := range left {
			for _, r := range right {
				out = append(out, valueAt{l.text + r.text, e.Pos()})
			}
		}
		return out
	case *ast.Ident:
		if index, ok := paramIndex(fn, e.Name); ok {
			return s.paramValues(paramRef{sourceName{src.dir, fn.Name.Name}, index}, e.Pos(), depth)
		}
		if out, assigned := s.localValues(src, fn, e, depth); assigned {
			return out
		}
		if value, ok := s.consts[sourceName{src.dir, e.Name}]; ok {
			return []valueAt{{value, e.Pos()}}
		}
	case *ast.SelectorExpr:
		if pkg, ok := e.X.(*ast.Ident); ok {
			if dir, imported := src.imports[pkg.Name]; imported {
				if value, ok := s.consts[sourceName{dir, e.Sel.Name}]; ok {
					return []valueAt{{value, e.Pos()}}
				}
			}
		}
	case *ast.CallExpr:
		if conv, ok := e.Fun.(*ast.Ident); ok && conv.Name == "string" && len(e.Args) == 1 {
			return s.values(src, fn, e.Args[0], depth+1)
		}
		return s.callResultValues(src, e, 0, depth)
	}
	s.fail(expr.Pos(), "cannot follow this audit action")
	return nil
}

// paramValues returns every value any caller passes for a parameter.
func (s *actionScan) paramValues(param paramRef, at token.Pos, depth int) []valueAt {
	if out, done := s.params[param]; done {
		return out
	}
	if s.busy[param] {
		return nil // a call cycle adds nothing the first pass did not
	}
	s.busy[param] = true
	defer delete(s.busy, param)
	var out []valueAt
	calls := 0
	for _, src := range s.files {
		for _, decl := range src.file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok || !callsFunc(src, call, param.fn) {
					return true
				}
				calls++
				if param.index >= len(call.Args) {
					s.fail(call.Pos(), "call of %s passes no audit action", param.fn.name)
					return true
				}
				out = append(out, s.values(src, fn, call.Args[param.index], depth+1)...)
				return true
			})
		}
	}
	if calls == 0 {
		s.fail(at, "nothing calls %s, so its audit action cannot be followed", param.fn.name)
	}
	s.params[param] = out
	return out
}

// localValues follows a local variable to every value assigned to it in the
// function, closures included. A variable the server fills from a database
// read takes the values its column allows. It reports false for a name the
// function never declares or assigns.
func (s *actionScan) localValues(src sourceFile, fn *ast.FuncDecl, name *ast.Ident, depth int) ([]valueAt, bool) {
	var out []valueAt
	found, readBack := false, false
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.UnaryExpr:
			if ident, ok := n.X.(*ast.Ident); ok && n.Op == token.AND && ident.Name == name.Name {
				readBack = true
			}
		case *ast.AssignStmt:
			for i, lhs := range n.Lhs {
				if ident, ok := lhs.(*ast.Ident); !ok || ident.Name != name.Name {
					continue
				}
				found = true
				switch {
				case len(n.Rhs) == len(n.Lhs):
					out = append(out, s.values(src, fn, n.Rhs[i], depth+1)...)
				case len(n.Rhs) == 1:
					if call, ok := n.Rhs[0].(*ast.CallExpr); ok {
						out = append(out, s.callResultValues(src, call, i, depth)...)
						continue
					}
					s.fail(n.Pos(), "cannot follow audit action %s", name.Name)
				default:
					s.fail(n.Pos(), "cannot follow audit action %s", name.Name)
				}
			}
		case *ast.ValueSpec:
			for i, ident := range n.Names {
				if ident.Name != name.Name {
					continue
				}
				found = true
				if i < len(n.Values) {
					out = append(out, s.values(src, fn, n.Values[i], depth+1)...)
				}
			}
		}
		return true
	})
	if found && readBack {
		part, ok := storedActionParts[sourceName{src.dir, name.Name}]
		if !ok {
			s.fail(name.Pos(), "audit action %s is read back from the database; list its column in storedActionParts", name.Name)
			return out, true
		}
		for _, value := range part.values {
			out = append(out, valueAt{value, name.Pos()})
		}
	}
	if found && len(out) == 0 {
		s.fail(name.Pos(), "audit action %s is never given a value this test can follow", name.Name)
	}
	return out, found
}

// callResultValues follows result index of a call to a function in the
// scanned packages to every value its return statements give.
func (s *actionScan) callResultValues(src sourceFile, call *ast.CallExpr, index, depth int) []valueAt {
	var target sourceName
	switch callee := call.Fun.(type) {
	case *ast.Ident:
		target = sourceName{src.dir, callee.Name}
	case *ast.SelectorExpr:
		dir, imported := "", false
		if pkg, ok := callee.X.(*ast.Ident); ok {
			dir, imported = src.imports[pkg.Name]
		}
		if !imported {
			dir = src.dir
		}
		target = sourceName{dir, callee.Sel.Name}
	default:
		s.fail(call.Pos(), "cannot follow this audit action")
		return nil
	}
	decls := s.funcs[target]
	if len(decls) != 1 || decls[0].decl.Body == nil {
		s.fail(call.Pos(), "cannot follow audit action from %s", target.name)
		return nil
	}
	in := decls[0]
	var out []valueAt
	ast.Inspect(in.decl.Body, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.FuncLit:
			return false // a closure's returns are not the function's
		case *ast.ReturnStmt:
			if index >= len(n.Results) {
				s.fail(n.Pos(), "cannot follow audit action from %s", target.name)
				return false
			}
			for _, value := range s.values(in.src, in.decl, n.Results[index], depth+1) {
				if value.text != "" { // the zero result beside an error
					out = append(out, value)
				}
			}
		}
		return true
	})
	return out
}

func paramIndex(fn *ast.FuncDecl, name string) (int, bool) {
	index := 0
	for _, field := range fn.Type.Params.List {
		for _, ident := range field.Names {
			if ident.Name == name {
				return index, true
			}
			index++
		}
		if len(field.Names) == 0 {
			index++
		}
	}
	return 0, false
}

// adminActionWords reads the ACTION_LABELS table of auditWords.ts and
// returns the actions it names.
func adminActionWords(t *testing.T) map[string]bool {
	t.Helper()
	data, err := os.ReadFile(auditWordsSource)
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(data), auditWordsStart)
	if !ok {
		t.Fatalf("%s has no ACTION_LABELS table", auditWordsSource)
	}
	table, _, ok := strings.Cut(rest, "\n};")
	if !ok {
		t.Fatalf("%s: ACTION_LABELS table does not end", auditWordsSource)
	}
	words := map[string]bool{}
	for _, match := range actionWordsEntry.FindAllStringSubmatch(table, -1) {
		if match[1] != match[2] {
			t.Errorf("%s: action %s has the words of %s", auditWordsSource, match[1], match[2])
		}
		if words[match[1]] {
			t.Errorf("%s: action %s is listed twice", auditWordsSource, match[1])
		}
		words[match[1]] = true
	}
	left := actionWordsEntry.ReplaceAllString(actionWordsComment.ReplaceAllString(table, ""), "")
	if strings.TrimSpace(left) != "" {
		t.Errorf("%s: ACTION_LABELS holds a line this test cannot read: %q", auditWordsSource, strings.TrimSpace(left))
	}
	return words
}

// sqlRecordedActions returns the actions the database's own functions
// record, from every migration that writes an audit row.
func sqlRecordedActions(t *testing.T) map[string]string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(auditRepoRoot, "db", "migrations", "*.sql"))
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]string{}
	for _, name := range paths {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		inserts := len(sqlAuditInsert.FindAllIndex(data, -1))
		matches := sqlAuditAction.FindAllSubmatch(data, -1)
		if len(matches) != inserts {
			t.Errorf("%s writes %d audit rows; this test reads the action of %d", name, inserts, len(matches))
		}
		for _, match := range matches {
			action := string(match[1])
			if !auditActionPattern.MatchString(action) {
				t.Errorf("%s: audit action %q is not a dotted action name", name, action)
				continue
			}
			if _, seen := actions[action]; !seen {
				actions[action] = name
			}
		}
	}
	return actions
}

// TestAudit_StoredActionPartsMatchTheSchema keeps the values the scan uses
// for an action part read back from the database equal to what the column's
// CHECK constraint allows.
func TestAudit_StoredActionPartsMatchTheSchema(t *testing.T) {
	for at, part := range storedActionParts {
		data, err := os.ReadFile(filepath.Join(auditRepoRoot, part.migration))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), part.check) {
			t.Errorf("%s no longer holds %q, which limits %s in %s", part.migration, part.check, at.name, at.dir)
			continue
		}
		match := sqlCheckValues.FindStringSubmatch(part.check)
		if match == nil {
			t.Errorf("%q lists no values", part.check)
			continue
		}
		var allowed []string
		for _, quoted := range strings.Split(match[1], ",") {
			allowed = append(allowed, strings.Trim(strings.TrimSpace(quoted), "'"))
		}
		if strings.Join(allowed, ",") != strings.Join(part.values, ",") {
			t.Errorf("%s in %s takes %v, but the scan uses %v", at.name, at.dir, allowed, part.values)
		}
	}
}

func TestAudit_EveryRecordedActionHasAdminWords(t *testing.T) {
	recorded := scanRecordedAuditActions(t, "internal", "apps", "pkg")
	for action, at := range sqlRecordedActions(t) {
		if _, seen := recorded[action]; !seen {
			recorded[action] = at
		}
	}
	// One action reached each way the scan follows, so a scan that stops
	// following one of them fails here rather than passing on too few.
	for _, witness := range []string{
		"session.login",              // a literal in db.AuditEvent
		"fup.override.set",           // a literal in audit.Entry
		"enrollment.created",         // a literal passed to the function that records it
		"identity_binding.created",   // a local variable passed to another package
		"node.publish",               // a function's result, from a contract constant
		"dns.feed.refresh_failed",    // a local variable inside a closure
		"worker.release",             // a parameter passed on twice
		"netbird_route.disable",      // a constant passed to a method
		"billing.portal",             // a parameter joined into the action
		"billing.checkout_completed", // a value read back from the database
		"retention.purge",            // written by the database itself
	} {
		if _, ok := recorded[witness]; !ok {
			t.Errorf("the scan did not find the audit action %s", witness)
		}
	}
	words := adminActionWords(t)
	var missing, stale []string
	for action, at := range recorded {
		if !words[action] {
			missing = append(missing, action+" (recorded at "+at+")")
		}
	}
	for action := range words {
		if _, ok := recorded[action]; !ok {
			stale = append(stale, action)
		}
	}
	sort.Strings(missing)
	sort.Strings(stale)
	for _, action := range missing {
		t.Errorf("the admin audit log has no words for %s; add it to ACTION_LABELS in %s and to both locales", action, auditWordsSource)
	}
	for _, action := range stale {
		t.Errorf("ACTION_LABELS in %s names %s, which the server never records", auditWordsSource, action)
	}
}
