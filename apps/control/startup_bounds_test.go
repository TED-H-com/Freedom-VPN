package control

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/apps/worker"
	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/config/startcheck"
	"github.com/TED-H-com/Freedom-VPN/internal/entitlement"
	membersruntime "github.com/TED-H-com/Freedom-VPN/internal/members/runtime"
	"github.com/TED-H-com/Freedom-VPN/internal/nodes/httpwire"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Compare both offline commands with the real constructors. Neither constructor
// queries its pool, so these boundary tests need no database.
func checkStartupBound(t *testing.T, c config.Config, path, file, setting string, value any, valid bool, construction error) {
	t.Helper()
	if (construction == nil) != valid {
		t.Errorf("constructor: %v, want valid=%v", construction, valid)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	for name, check := range map[string][]startcheck.Result{"control": CheckConfig(t.Context(), c), "worker": worker.CheckConfig(t.Context(), c)} {
		out, failures := checkLines(t, check)
		if valid && failures != 0 || !valid && (failures != 1 || !strings.Contains(out, "FAIL  "+file+": ") || !strings.Contains(out, setting)) {
			t.Errorf("%s disagrees with constructor (%v):\n%s", name, construction, out)
		}
	}
}

func TestENR02_EnrollmentValidityStartupBounds(t *testing.T) {
	c := checkConfigFixture(t)
	n, err := config.LoadNodes(c.NodesConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"installer_seconds", "preinstalled_seconds"} {
		for _, seconds := range []int{59, 60, 2592000, 2592001} {
			t.Run(fmt.Sprintf("%s-%d", field, seconds), func(t *testing.T) {
				v := n
				if field == "installer_seconds" {
					v.InstallerSeconds = seconds
				} else {
					v.PreinstalledSeconds = seconds
				}
				_, err := httpwire.Open(t.Context(), new(pgxpool.Pool), v, nil)
				checkStartupBound(t, c, c.NodesConfigFile, "nodes_config_file", field, v, seconds >= 60 && seconds <= 2592000, err)
			})
		}
	}
}

func TestMEM01_ReturnURLStartupBounds(t *testing.T) {
	c := checkConfigFixture(t)
	m, err := config.LoadMembers(c.MembersConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{2048, 2049} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			const prefix = "https://example.com/"
			m.ReturnURLs = []string{prefix + strings.Repeat("a", size-len(prefix))}
			_, err := membersruntime.NewBilling(new(pgxpool.Pool), m, new(entitlement.Store))
			checkStartupBound(t, c, c.MembersConfigFile, "members_config_file", "return_urls", m, size <= 2048, err)
		})
	}
}

func TestMEM01_ReturnURLCountStartupBounds(t *testing.T) {
	c := checkConfigFixture(t)
	m, err := config.LoadMembers(c.MembersConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	m.ReturnURLs = nil
	for i := range 17 {
		m.ReturnURLs = append(m.ReturnURLs, fmt.Sprintf("https://example.com/return/%d", i))
		if i >= 15 {
			_, err := membersruntime.NewBilling(new(pgxpool.Pool), m, new(entitlement.Store))
			checkStartupBound(t, c, c.MembersConfigFile, "members_config_file", "return_urls", m, i == 15, err)
		}
	}
}
