package policies

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/pkg/api"
)

func TestD058_FeedErrorCodesAreBoundedPublicValues(t *testing.T) {
	for code, reasons := range map[api.ErrorCode][]string{
		api.ErrorCodeDEPENDENCYUNAVAILABLE: {"fetch_failed", "http_status", "read_failed"},
		api.ErrorCodeHASHMISMATCH:          {"content_mismatch"},
		api.ErrorCodePAYLOADTOOLARGE:       {"oversize", "content_too_large"},
		api.ErrorCodeVALIDATIONFAILED:      {"invalid_config", "invalid_size", "outside_validity", "ssrf_refused", "parse_error", "zero_rules", "delta_breach"},
		api.ErrorCodeINTERNALERROR:         {"future_reason", "https://user:TEST-ONLY@example.invalid/feed", "feed.example.com\n", ""},
	} {
		for _, reason := range reasons {
			if got := feedPublicErrorCode(reason); got != code || !got.Valid() {
				t.Fatalf("public code %q, want %q", got, code)
			}
		}
	}
}

// The admin DNS page says in words what a feed's last refresh error means
// (§18.1). Its list of codes lives in the portal, so nothing but this test
// notices when feedPublicErrorCode starts sending a code the page has no
// words for, or stops sending one it still lists.
const feedErrorWordsSource = "../../apps/portal/src/lib/threatFeedWords.ts"

var feedErrorWordsLine = regexp.MustCompile(`^\s*([A-Z][A-Z_]*): 'admin\.dns\.feed\.error\.[a-zA-Z]+',$`)

func TestDNS01_PortalHasWordsForEveryFeedErrorCode(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "feed_status.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Every reason feedPublicErrorCode names, and one it does not, give
	// every code it can return.
	reasons := []string{"reason feedPublicErrorCode does not name"}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "feedPublicErrorCode" {
			continue
		}
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			clause, ok := node.(*ast.CaseClause)
			if !ok {
				return true
			}
			for _, expr := range clause.List {
				lit, ok := expr.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					t.Fatalf("case %s is not a string literal", fset.Position(expr.Pos()))
				}
				reason, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				reasons = append(reasons, reason)
			}
			return true
		})
	}
	if len(reasons) < 2 {
		t.Fatal("found no reasons in feedPublicErrorCode")
	}
	var sent []string
	for _, reason := range reasons {
		code := string(feedPublicErrorCode(reason))
		if !slices.Contains(sent, code) {
			sent = append(sent, code)
		}
	}

	source, err := os.ReadFile(feedErrorWordsSource)
	if err != nil {
		t.Fatal(err)
	}
	var named []string
	for _, line := range strings.Split(string(source), "\n") {
		if match := feedErrorWordsLine.FindStringSubmatch(line); match != nil {
			named = append(named, match[1])
		}
	}
	slices.Sort(sent)
	slices.Sort(named)
	if !slices.Equal(sent, named) {
		t.Fatalf("%s names feed error codes %v, control sends %v", feedErrorWordsSource, named, sent)
	}
}
