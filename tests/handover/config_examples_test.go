package handover_test

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/apps/control"
	"github.com/TED-H-com/Freedom-VPN/apps/worker"
	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/node/agent"
)

// markdownSection returns the lines under the first heading that starts with
// heading, up to the next heading of the same or a higher level. The heading
// line itself is the first element.
func markdownSection(t *testing.T, doc, heading string) []string {
	t.Helper()
	lines := strings.Split(doc, "\n")
	start := -1
	for i, line := range lines {
		if strings.HasPrefix(line, heading) {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("heading %q not found", heading)
	}
	level := len(heading) - len(strings.TrimLeft(heading, "#"))
	end := len(lines)
	fenced := false
	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "```") {
			fenced = !fenced
			continue
		}
		if fenced || !strings.HasPrefix(lines[i], "#") {
			continue
		}
		n := len(lines[i]) - len(strings.TrimLeft(lines[i], "#"))
		if n <= level && strings.HasPrefix(lines[i][n:], " ") {
			end = i
			break
		}
	}
	return lines[start:end]
}

// sectionJSONExample returns the only json fence in the section. A section
// with two examples would leave it unclear which one an operator copies.
func sectionJSONExample(t *testing.T, doc, heading string) string {
	t.Helper()
	var blocks []string
	var block []string
	inside := false
	for _, line := range markdownSection(t, doc, heading)[1:] {
		trimmed := strings.TrimSpace(line)
		switch {
		case !inside && trimmed == "```json":
			inside, block = true, nil
		case inside && trimmed == "```":
			inside = false
			blocks = append(blocks, strings.Join(block, "\n")+"\n")
		case inside:
			block = append(block, line)
		}
	}
	if len(blocks) != 1 {
		t.Fatalf("%q has %d json examples, want 1", heading, len(blocks))
	}
	return blocks[0]
}

// writeExample copies one documented example to a file, the way an operator
// would install it.
func writeExample(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// clearFVPNEnvironment removes FVPN_* overrides, so config.Load reads only
// the copied file. t.Setenv restores each variable when the test ends.
func clearFVPNEnvironment(t *testing.T) {
	t.Helper()
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, "FVPN_") {
			t.Setenv(name, "")
			if err := os.Unsetenv(name); err != nil {
				t.Fatal(err)
			}
		}
	}
}

var headingPathPattern = regexp.MustCompile("^### 6\\.[2-6] `([^`]+)`")

// TestHandover_DocumentedConfigExamplesLoad installs every configuration
// example in deploy.md §6 and §9.1, and the agent example in the node README,
// and reads each one back with the loader and the startup checks of the
// service that reads it. A loader change that would refuse a copied example
// fails here, not at an operator's first start.
func TestHandover_DocumentedConfigExamplesLoad(t *testing.T) {
	clearFVPNEnvironment(t)
	root := repoRoot(t)
	deploy := readOwnedDoc(t, root, "docs/handover/deploy.md")

	// Control and the worker both read control.json. Control checks it with
	// ValidateControl; the worker sizes its pool from worker_concurrency and
	// refuses to start when the pool would pass its limit.
	controlPath := writeExample(t, "control.json", sectionJSONExample(t, deploy, "### 6.1 "))
	control, err := config.Load(controlPath)
	if err != nil {
		t.Fatalf("deploy.md §6.1 control.json: %v", err)
	}
	if err := control.ValidateControl(); err != nil {
		t.Fatalf("deploy.md §6.1 control.json is refused by control: %v", err)
	}
	if _, err := worker.PoolSize(control.WorkerConcurrency); err != nil {
		t.Fatalf("deploy.md §6.1 control.json is refused by the worker: %v", err)
	}

	files := []struct {
		heading string
		setting string
		path    string
		load    func(string) error
	}{
		{"### 6.2 ", "members_config_file", control.MembersConfigFile, func(p string) error {
			// Both central binaries load members.json with control's issuer.
			_, err := config.LoadMembersForIssuer(p, control.OIDCIssuer)
			return err
		}},
		{"### 6.3 ", "nodes_config_file", control.NodesConfigFile, func(p string) error { _, err := config.LoadNodes(p); return err }},
		{"### 6.4 ", "dns_config_file", control.DNSConfigFile, func(p string) error { _, err := config.LoadDNS(p); return err }},
		{"### 6.5 ", "policies_config_file", control.PoliciesConfigFile, func(p string) error { _, err := config.LoadPolicies(p); return err }},
		{"### 6.6 ", "usage_config_file", control.UsageConfigFile, func(p string) error { _, err := config.LoadUsage(p); return err }},
	}
	for _, f := range files {
		number := "§" + strings.Trim(f.heading, "# ")
		section := markdownSection(t, deploy, f.heading)
		m := headingPathPattern.FindStringSubmatch(section[0])
		if m == nil {
			t.Errorf("deploy.md %q names no file path", section[0])
			continue
		}
		// The heading tells the operator where to install the file; control
		// reads it from the path in the §6.1 example.
		if m[1] != f.path {
			t.Errorf("deploy.md §6.1 sets %s to %q, but %s installs it at %q", f.setting, f.path, number, m[1])
		}
		if err := f.load(writeExample(t, filepath.Base(m[1]), sectionJSONExample(t, deploy, f.heading))); err != nil {
			t.Errorf("deploy.md %s %s: %v", number, m[1], err)
		}
	}

	agents := []struct{ doc, heading string }{
		{"docs/handover/deploy.md", "### 9.1 "},
		{"docs/node/README.md", "## Config example"},
	}
	for _, a := range agents {
		doc := readOwnedDoc(t, root, a.doc)
		if _, err := agent.LoadConfig(writeExample(t, "agent.json", sectionJSONExample(t, doc, a.heading))); err != nil {
			t.Errorf("%s %q agent.json: %v", a.doc, a.heading, err)
		}
	}
}

var poolBudgetSentence = regexp.MustCompile("the maximum is ([0-9]+) × `worker_concurrency` \\+ ([0-9]+): ([0-9]+) at the default of ([0-9]+)\\. The pool limit is ([0-9]+), so the largest accepted concurrency is ([0-9]+) \\(a pool of ([0-9]+)\\)\\.")

// TestHandover_DocumentedWorkerPoolBudget checks the pool arithmetic that
// deploy.md §6.1 gives under the control.json example against the worker's
// own budget, so a new job with a larger connection peak cannot leave the
// guide promising a concurrency the worker refuses.
func TestHandover_DocumentedWorkerPoolBudget(t *testing.T) {
	deploy := readOwnedDoc(t, repoRoot(t), "docs/handover/deploy.md")
	m := poolBudgetSentence.FindStringSubmatch(strings.Join(markdownSection(t, deploy, "### 6.1 "), "\n"))
	if m == nil {
		t.Fatal("deploy.md §6.1 no longer states the worker pool budget in the expected sentence")
	}
	n := make([]int, len(m))
	for i := 1; i < len(m); i++ {
		v, err := strconv.Atoi(m[i])
		if err != nil {
			t.Fatal(err)
		}
		n[i] = v
	}
	perJob, fixed, atDefault, def, limit, largest, largestPool := n[1], n[2], n[3], n[4], n[5], n[6], n[7]

	if got := config.Defaults().WorkerConcurrency; def != got {
		t.Errorf("guide's default worker_concurrency is %d, compiled default is %d", def, got)
	}
	for _, c := range []int{1, def, largest} {
		got, err := worker.PoolSize(c)
		if err != nil {
			t.Fatalf("worker refuses worker_concurrency %d: %v", c, err)
		}
		if want := perJob*c + fixed; int(got) != want {
			t.Errorf("worker_concurrency %d: worker pool is %d, guide's formula gives %d", c, got, want)
		}
	}
	if got, _ := worker.PoolSize(def); int(got) != atDefault {
		t.Errorf("guide says %d connections at the default, worker uses %d", atDefault, got)
	}
	if got, _ := worker.PoolSize(largest); int(got) != largestPool || largestPool > limit {
		t.Errorf("guide says a pool of %d (limit %d) at %d, worker uses %d", largestPool, limit, largest, got)
	}
	_, err := worker.PoolSize(largest + 1)
	var budget *worker.PoolBudgetError
	if !errors.As(err, &budget) {
		t.Fatalf("worker accepts worker_concurrency %d, one past the guide's largest: %v", largest+1, err)
	}
	if budget.Maximum != largest {
		t.Errorf("worker's largest accepted worker_concurrency is %d, guide says %d", budget.Maximum, largest)
	}
}

var controlPoolSentence = regexp.MustCompile("Control opens a PostgreSQL pool of `control_db_max_connections` connections, ([0-9]+) unless the file sets it \\(#666\\)\\. It accepts ([0-9]+) to ([0-9]+): ([0-9]+) is the pool control opened before the setting existed, and ([0-9]+) is the worker's pool limit below\\. Control and the worker both read this file and both refuse a value outside ([0-9]+) to ([0-9]+) at startup")

// TestHandover_DocumentedControlPoolSize checks the default and the bounds
// that deploy.md §6.1 gives for control_db_max_connections against the ones
// control and the worker enforce, and that control's pool follows the value
// the control.json example sets.
func TestHandover_DocumentedControlPoolSize(t *testing.T) {
	clearFVPNEnvironment(t)
	deploy := readOwnedDoc(t, repoRoot(t), "docs/handover/deploy.md")
	m := controlPoolSentence.FindStringSubmatch(strings.Join(markdownSection(t, deploy, "### 6.1 "), "\n"))
	if m == nil {
		t.Fatal("deploy.md §6.1 no longer states control's pool size in the expected sentence")
	}
	n := make([]int, len(m))
	for i := 1; i < len(m); i++ {
		v, err := strconv.Atoi(m[i])
		if err != nil {
			t.Fatal(err)
		}
		n[i] = v
	}
	def, low, high := n[1], n[2], n[3]
	if n[4] != low || n[6] != low || n[5] != high || n[7] != high {
		t.Errorf("deploy.md §6.1 gives the bounds as %d to %d but also names %d, %d, %d and %d", low, high, n[4], n[5], n[6], n[7])
	}
	if got := config.Defaults().ControlDBMaxConnections; def != got {
		t.Errorf("guide's default control_db_max_connections is %d, compiled default is %d", def, got)
	}
	if low != config.MinControlDBMaxConnections || high != config.MaxControlDBMaxConnections {
		t.Errorf("guide's bounds are %d to %d, compiled bounds are %d to %d", low, high, config.MinControlDBMaxConnections, config.MaxControlDBMaxConnections)
	}
	// The upper bound is the worker's own pool limit, the pool the guide's
	// largest accepted worker_concurrency gives.
	largest := 0
	if _, err := worker.PoolSize(1000); err != nil {
		var budget *worker.PoolBudgetError
		if !errors.As(err, &budget) {
			t.Fatalf("worker_concurrency 1000: %v", err)
		}
		largest = budget.Maximum
	}
	if limit, err := worker.PoolSize(largest); err != nil || int(limit) != high {
		t.Errorf("guide calls %d the worker's pool limit; the worker's largest pool is %d (%v)", high, limit, err)
	}

	// The example sets the setting, and control opens the pool it names.
	path := writeExample(t, "control.json", sectionJSONExample(t, deploy, "### 6.1 "))
	c, err := config.Load(path)
	if err != nil {
		t.Fatalf("deploy.md §6.1 control.json: %v", err)
	}
	if !strings.Contains(sectionJSONExample(t, deploy, "### 6.1 "), `"control_db_max_connections": `) {
		t.Error("deploy.md §6.1 control.json example does not set control_db_max_connections")
	}
	options, err := control.PoolOptions(c)
	if err != nil {
		t.Fatalf("control refuses the example's control_db_max_connections: %v", err)
	}
	if int(options.MaxConns) != c.ControlDBMaxConnections {
		t.Errorf("control opens a pool of %d for the example's %d", options.MaxConns, c.ControlDBMaxConnections)
	}

	// Both services load control.json with config.Load, so a value outside the
	// bounds stops either one before it reads its database secret.
	for _, v := range []int{low - 1, low, high, high + 1} {
		c.ControlDBMaxConnections = v
		want := v >= low && v <= high
		var setting *config.SettingError
		if err := c.Validate(); (err == nil) != want || (!want && (!errors.As(err, &setting) || setting.Setting() != "control_db_max_connections")) {
			t.Errorf("control_db_max_connections %d: Validate returned %v", v, err)
		}
		if _, err := control.PoolOptions(c); (err == nil) != want {
			t.Errorf("control_db_max_connections %d: PoolOptions returned %v", v, err)
		}
	}
}
