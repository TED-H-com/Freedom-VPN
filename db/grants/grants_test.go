package grants

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// sqlStart recognizes a literal that begins a statement the services send. Prose that
// starts with "Select" or "Update" does not match because it lacks SQL structure.
var sqlStart = regexp.MustCompile(`(?i)^\(?\s*(select\s.*(\bfrom\b|\$\d|::|\()|insert\s+into\s|update\s+[\w%."]+(\s+(as\s+)?\w+)?\s+set\s|delete\s+from\s|with\s+(recursive\s+)?\w+(\s*\([^)]*\))?\s+as\s|lock\s+table\s)`)

var space = regexp.MustCompile(`\s+`)

type literalAt struct{ file, sql string }

// sqlLiterals returns each SQL string literal (or + chain of literals) in non-test
// service code under apps, internal and pkg, whitespace-normalized. Test-support
// packages (directory names ending in "test") and testdata are skipped.
func sqlLiterals(t *testing.T, root string) []literalAt {
	t.Helper()
	var out []literalAt
	for _, top := range []string{"apps", "internal", "pkg"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "testdata" || strings.HasSuffix(d.Name(), "test") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			ast.Inspect(f, func(n ast.Node) bool {
				e, ok := n.(ast.Expr)
				if !ok {
					return true
				}
				s, ok := stringLiteral(e)
				if !ok {
					return true
				}
				s = strings.TrimSpace(space.ReplaceAllString(s, " "))
				if sqlStart.MatchString(s) {
					out = append(out, literalAt{file: rel + ":" + strconv.Itoa(fset.Position(e.Pos()).Line), sql: s})
				}
				return false
			})
			return nil
		})
		if err != nil {
			t.Fatalf("scan %s: %v", top, err)
		}
	}
	return out
}

func stringLiteral(e ast.Expr) (string, bool) {
	switch v := e.(type) {
	case *ast.BasicLit:
		if v.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(v.Value)
		return s, err == nil
	case *ast.ParenExpr:
		return stringLiteral(v.X)
	case *ast.BinaryExpr:
		if v.Op != token.ADD {
			return "", false
		}
		a, okA := stringLiteral(v.X)
		b, okB := stringLiteral(v.Y)
		return a + b, okA && okB
	}
	return "", false
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found above the test directory")
		}
		dir = parent
	}
}

// TestStatementsListEveryServiceLiteral keeps statements.json in step with the code:
// a new SQL literal must be listed with the roles whose service runs it, so the
// integration test plans it under those roles, and a removed one must be dropped.
func TestStatementsListEveryServiceLiteral(t *testing.T) {
	stmts, err := Statements()
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, s := range stmts {
		if s.Source == "literal" {
			listed[s.SQL] = true
		}
	}
	inCode := map[string]bool{}
	for _, l := range sqlLiterals(t, repoRoot(t)) {
		inCode[l.sql] = true
		if !listed[l.sql] {
			t.Errorf("%s: SQL literal is not in db/grants/statements.json; add it as a \"literal\" entry with the roles whose service runs this code (an empty list if none does), then run the db/grants integration test and extend runtime.sql if it fails: %.200s", l.file, l.sql)
		}
	}
	for sql := range listed {
		if !inCode[sql] {
			t.Errorf("db/grants/statements.json lists a literal no service code contains any more; remove it: %.200s", sql)
		}
	}
}

func TestStatementsWellFormed(t *testing.T) {
	stmts, err := Statements()
	if err != nil {
		t.Fatal(err)
	}
	if len(stmts) < 500 {
		t.Fatalf("statements.json lists %d statements, want the full inventory", len(stmts))
	}
	seen := map[string]bool{}
	for i, s := range stmts {
		if i > 0 && stmts[i-1].SQL > s.SQL {
			t.Errorf("statements.json is not sorted by sql at %.80s", s.SQL)
		}
		key := s.Source + "\x00" + s.SQL
		if seen[key] {
			t.Errorf("duplicate %s entry: %.80s", s.Source, s.SQL)
		}
		seen[key] = true
		if !slices.Contains([]string{"literal", "folded", "versioned", "observed"}, s.Source) {
			t.Errorf("unknown source %q for %.80s", s.Source, s.SQL)
		}
		if !s.Plan && s.Source != "literal" {
			t.Errorf("only literal fragments may skip planning: %.80s", s.SQL)
		}
		if s.Source != "literal" && len(s.Roles) == 0 {
			t.Errorf("%s entry has no role: %.80s", s.Source, s.SQL)
		}
		if !slices.IsSorted(s.Roles) {
			t.Errorf("roles are not sorted for %.80s", s.SQL)
		}
		for _, r := range s.Roles {
			if !slices.Contains(Roles, r) {
				t.Errorf("unknown role %q for %.80s", r, s.SQL)
			}
		}
	}
}

// TestRuntimeSQLGrantsOnlyTableDML keeps the file to plain table, column and
// function grants for the known roles.
func TestRuntimeSQLGrantsOnlyTableDML(t *testing.T) {
	stmts := splitStatements(RuntimeSQL)
	if len(stmts) < 10 {
		t.Fatalf("runtime.sql has %d statements", len(stmts))
	}
	allowed := regexp.MustCompile(`^(REVOKE CREATE ON SCHEMA public FROM PUBLIC|REVOKE ALL ON ALL (TABLES|SEQUENCES|FUNCTIONS) IN SCHEMA public FROM [a-z_, ]+|GRANT USAGE ON SCHEMA public TO [a-z_, ]+|GRANT (SELECT|INSERT|UPDATE|DELETE)( \([a-z_, ]+\))? ON [a-z_, ]+ TO fvpn_[a-z]+|GRANT EXECUTE ON FUNCTION purge_retained\(text, timestamptz, text\) TO fvpn_retention)$`)
	known := append(slices.Clone(Roles), "fvpn_backup")
	for _, s := range stmts {
		if !allowed.MatchString(s) {
			t.Errorf("runtime.sql statement outside the allowed forms: %.160s", s)
			continue
		}
		if i := strings.LastIndex(s, " TO "); i > 0 && strings.HasPrefix(s, "GRANT") {
			for _, r := range strings.Split(s[i+4:], ", ") {
				if !slices.Contains(known, r) {
					t.Errorf("runtime.sql grants to unknown role %q", r)
				}
			}
		}
	}
	if !strings.HasPrefix(stmts[0], "REVOKE CREATE ON SCHEMA public FROM PUBLIC") || !strings.HasPrefix(stmts[1], "REVOKE ALL ON ALL TABLES") {
		t.Error("runtime.sql must start by revoking schema CREATE and every existing table privilege")
	}
}

// splitStatements drops comments and splits on semicolons; runtime.sql has no
// string literals or dollar quoting.
func splitStatements(script string) []string {
	var b strings.Builder
	for _, line := range strings.Split(script, "\n") {
		if i := strings.Index(line, "--"); i >= 0 {
			line = line[:i]
		}
		b.WriteString(line + " ")
	}
	var out []string
	for _, s := range strings.Split(b.String(), ";") {
		if s = strings.TrimSpace(space.ReplaceAllString(s, " ")); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// TestGrants_CommitErrorKeepsTheCause proves a *CommitError says it was the
// commit and passes its cause on to errors.Is and errors.As.
func TestGrants_CommitErrorKeepsTheCause(t *testing.T) {
	cause := errors.New("connection reset")
	err := error(&CommitError{Err: cause})
	if err.Error() != "commit: connection reset" || !errors.Is(err, cause) {
		t.Fatalf("CommitError = %q, Is(cause) = %v", err.Error(), errors.Is(err, cause))
	}
}
