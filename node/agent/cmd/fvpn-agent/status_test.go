package main

import (
	"bytes"
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TED-H-com/Freedom-VPN/node/agent"
	"github.com/TED-H-com/Freedom-VPN/node/internal/agentstore"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
)

var statusNow = time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)

func statusAt(clock string) time.Time {
	t, err := time.Parse(time.RFC3339, "2026-12-17T"+clock+"Z")
	if err != nil {
		panic(err)
	}
	return t
}

// runStatus runs the command against cfgPath with the clock at statusNow.
func runStatus(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := statusCommand(args, &stdout, &stderr, func() time.Time { return statusNow })
	return code, stdout.String(), stderr.String()
}

func openAgentDB(t *testing.T, dir string) (*agentstore.Store, string) {
	t.Helper()
	path := filepath.Join(dir, "state", "agent.db")
	s, err := agentstore.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, path
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func lines(s ...string) string { return strings.Join(s, "\n") + "\n" }

// The command takes only -config, and a missing database is an answer, not
// an error: the node has not enrolled.
func Test17_1_AgentStatusUsageAndMissingDatabase(t *testing.T) {
	dir := t.TempDir()
	cfgPath := writeRunConfig(t, dir)
	for _, args := range [][]string{nil, {"-config", cfgPath, "extra"}} {
		code, out, errOut := runStatus(t, args...)
		if code != 2 || out != "" || errOut != "usage: fvpn-agent status -config path\n" {
			t.Fatalf("%q: code %d out %q err %q", args, code, out, errOut)
		}
	}
	if code, out, _ := runStatus(t, "-config"); code != 2 || out != "" {
		t.Fatalf("flag without a value: code %d out %q", code, out)
	}
	if code, _, errOut := runStatus(t, "-config", filepath.Join(dir, "missing.json")); code != 1 || !strings.HasPrefix(errOut, "fvpn-agent: ") {
		t.Fatalf("missing config: %d %q", code, errOut)
	}
	noReserve := filepath.Join(dir, "no-reserve.json")
	body, err := os.ReadFile(cfgPath)
	must(t, err)
	must(t, os.WriteFile(noReserve, bytes.Replace(body, []byte(`"host_reserve_bps": 1000000,`), nil, 1), 0o600))
	if code, _, errOut := runStatus(t, "-config", noReserve); code != agent.ExitUsage || !strings.Contains(errOut, "host_reserve_bps") {
		t.Fatalf("no reserve: %d %q", code, errOut)
	}

	path := filepath.Join(dir, "state", "agent.db")
	code, out, errOut := runStatus(t, "-config", cfgPath)
	want := "database: There is no agent database at " + path + " yet. The agent creates it when it first enrolls, so this node has not enrolled.\n"
	if code != 0 || out != want || errOut != "" {
		t.Fatalf("missing database: %d\n%q\nwant %q\nerr %q", code, out, want, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, "state")); !os.IsNotExist(err) {
		t.Fatalf("status created the state directory: %v", err)
	}

	must(t, os.MkdirAll(filepath.Dir(path), 0o700))
	must(t, os.WriteFile(path, []byte("this is not a database file, it is text"), 0o600))
	code, out, errOut = runStatus(t, "-config", cfgPath)
	if code != 1 || out != "" || errOut != "fvpn-agent: cannot read the agent database at "+path+": it is not an agent database this release can read.\n" {
		t.Fatalf("damaged database: %d %q %q", code, out, errOut)
	}
}

// A node that asked to enroll and has no answer yet says so, and every other
// subject says nothing is stored.
func Test17_1_AgentStatusSaysAnEnrollmentWaits(t *testing.T) {
	dir := t.TempDir()
	cfgPath := writeRunConfig(t, dir)
	s, path := openAgentDB(t, dir)
	req := uuid.MustParse("0193f5a2-6c1e-7b44-9a0c-2f7e5d1c3b10")
	must(t, s.PutPendingEnrollment(context.Background(), req, uuid.Must(uuid.NewV7()), statusAt("08:00:00")))
	code, out, errOut := runStatus(t, "-config", cfgPath)
	want := lines(
		"database: Read from "+path+" at 2026-12-17T09:00:00Z.",
		"enrollment: Enrollment request 0193f5a2-6c1e-7b44-9a0c-2f7e5d1c3b10 started at 2026-12-17T08:00:00Z and has no answer from control recorded yet.",
		"desired state: No desired state from control is stored yet.",
		"lease: No serving lease is stored.",
		"last report: The agent has not queued a report yet.",
		"reports: No report is queued for control.",
	)
	if code != 0 || out != want || errOut != "" {
		t.Fatalf("code %d err %q\n%s\nwant\n%s", code, errOut, out, want)
	}
}

// An enrolled node that is serving names its identity, the desired state it
// holds and has applied, its lease, what its newest report found and what
// waits to be sent, read from the running agent's database.
func Test17_1_AgentStatusSaysWhatTheAgentRecords(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cfgPath := writeRunConfig(t, dir)
	s, path := openAgentDB(t, dir)
	node := uuid.MustParse("93bc18d9-26c2-4ec4-bf5b-0c70df89b0cb")
	inc := uuid.MustParse("d1c5d642-f6ac-4ca4-bcd6-5460d491a2e0")
	lease := uuid.MustParse("5b0e6c1a-3f2d-4e8a-9c71-0a2b3c4d5e6f")
	must(t, s.PutPendingEnrollment(ctx, uuid.Must(uuid.NewV7()), inc, statusAt("08:00:00")))
	must(t, s.CompleteEnrollment(ctx, agentstore.Identity{
		NodeID: node, IncarnationID: inc, Serial: "0a1b2c", NotAfter: time.Date(2027, 3, 17, 8, 0, 0, 0, time.UTC), PublicSHA256: "abc",
	}, statusAt("08:01:00")))
	must(t, s.AcceptDesired(ctx, agentstore.Desired{Generation: 6, Envelope: []byte("{}"), IssuedAt: statusAt("08:02:00"),
		ExpiresAt: statusAt("10:00:00"), Publication: string(api.PublicationIntentPublished)}))
	must(t, s.MarkApplied(ctx, 6))
	must(t, s.AcceptDesired(ctx, agentstore.Desired{Generation: 7, Envelope: []byte("{}"), IssuedAt: statusAt("08:58:00"),
		ExpiresAt: statusAt("10:30:00"), Publication: string(api.PublicationIntentPublished)}))
	must(t, s.SaveLease(ctx, agentstore.Lease{ID: lease, IssuedAt: statusAt("08:55:00"), ExpiresAt: statusAt("09:10:00"),
		HighestIssuedAt: statusAt("08:55:00"), Envelope: []byte("{}"), MonoSent: time.Second, BootID: uuid.Must(uuid.NewV7())}))

	on := []byte(`{"member_forwarding_enabled":true,"forwarding_block_reasons":[],"safety_status":"passed","data_health":"healthy","provisioning_state":"ready","checks":[],"observed_at":"2026-12-17T08:55:00Z"}`)
	conflict, accepted, waiting := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	must(t, s.Enqueue(ctx, conflict, on, statusAt("08:50:00")))
	must(t, s.MarkConflict(ctx, conflict))
	must(t, s.Enqueue(ctx, accepted, on, statusAt("08:55:00")))
	must(t, s.MarkAccepted(ctx, accepted, statusAt("08:55:02")))
	off := []byte(`{"member_forwarding_enabled":false,
		"forwarding_block_reasons":["lease_expired","safety_check_failed","some_new_reason"],
		"safety_status":"failed","data_health":"degraded","provisioning_state":"ready",
		"checks":[
			{"name":"tunnel_probe","status":"failed","error_code":"HEALTH_CHECK_FAILED","detail":"probe\ttimed out\n after 3s","observed_at":"2026-12-17T08:59:30Z"},
			{"name":"storage","status":"passed","error_code":null,"observed_at":"2026-12-17T08:59:30Z"},
			{"name":"qos","status":"not_run","error_code":null,"observed_at":"2026-12-17T08:59:30Z"},
			{"name":"dns_policy","status":"not_run","error_code":null,"observed_at":"2026-12-17T08:59:30Z"},
			{"name":"meter_path","status":"not sure","error_code":null,"observed_at":"2026-12-17T08:59:30Z"},
			{"name":"lease","status":"failed","error_code":null,"observed_at":"2026-12-17T08:59:30Z"}
		],
		"observed_at":"2026-12-17T08:59:30Z"}`)
	must(t, s.Enqueue(ctx, waiting, off, statusAt("08:59:30")))
	must(t, s.BumpAttempt(ctx, waiting, "control did not answer"))

	code, out, errOut := runStatus(t, "-config", cfgPath)
	want := lines(
		"database: Read from "+path+" at 2026-12-17T09:00:00Z.",
		"enrollment: This node enrolled as node 93bc18d9-26c2-4ec4-bf5b-0c70df89b0cb (install d1c5d642-f6ac-4ca4-bcd6-5460d491a2e0) at 2026-12-17T08:01:00Z.",
		"certificate: Serial 0a1b2c, valid until 2027-03-17T08:00:00Z.",
		"desired state: Control's generation 7 is stored, with this node published to members, signed until 2026-12-17T10:30:00Z. The agent last applied generation 6.",
		"lease: Lease 5b0e6c1a-3f2d-4e8a-9c71-0a2b3c4d5e6f, issued at 2026-12-17T08:55:00Z, runs until 2026-12-17T09:10:00Z.",
		"last report: At 2026-12-17T08:59:30Z the agent found member forwarding off. Its safety checks had failed, the member traffic path was degraded and its settings were complete.",
		"forwarding off because: the serving lease is not in force or admits no member device; a safety check has not passed (isolation, the last apply, speed limits, the tunnel probe or DNS); reason some_new_reason.",
		"failed checks: Serving lease; Usage metering (result \"not sure\"); Tunnel probe (HEALTH_CHECK_FAILED: probe timed out after 3s).",
		"checks not run: DNS policy, Speed limits.",
		"reports: 1 report waits for control to accept, the oldest queued at 2026-12-17T08:59:30Z. Control last accepted a report at 2026-12-17T08:55:02Z. Control refused 1 report as conflicting; it is kept and not sent again.",
	)
	if code != 0 || out != want || errOut != "" {
		t.Fatalf("code %d err %q\n%s\nwant\n%s", code, errOut, out, want)
	}
	for _, secret := range []string{"control did not answer", "abc"} {
		if strings.Contains(out, secret) {
			t.Fatalf("status printed %q", secret)
		}
	}
}

// A revoked or frozen node says why forwarding stays off and what brings it
// back, and every recorded time that is already behind the clock says so.
func Test17_1_AgentStatusSaysWhatStopsTheNode(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cfgPath := writeRunConfig(t, dir)
	s, path := openAgentDB(t, dir)
	node := uuid.MustParse("93bc18d9-26c2-4ec4-bf5b-0c70df89b0cb")
	inc := uuid.MustParse("d1c5d642-f6ac-4ca4-bcd6-5460d491a2e0")
	lease := uuid.MustParse("5b0e6c1a-3f2d-4e8a-9c71-0a2b3c4d5e6f")
	must(t, s.PutPendingEnrollment(ctx, uuid.Must(uuid.NewV7()), inc, statusAt("06:00:00")))
	must(t, s.CompleteEnrollment(ctx, agentstore.Identity{
		NodeID: node, IncarnationID: inc, Serial: "0a1b2c", NotAfter: statusAt("08:30:00"), PublicSHA256: "abc",
	}, statusAt("06:01:00")))
	must(t, s.AcceptDesired(ctx, agentstore.Desired{Generation: 3, Envelope: []byte("{}"), IssuedAt: statusAt("06:02:00"),
		ExpiresAt: statusAt("08:45:00"), Publication: string(api.PublicationIntentUnpublished)}))
	must(t, s.SaveLease(ctx, agentstore.Lease{ID: lease, IssuedAt: statusAt("08:35:00"), ExpiresAt: statusAt("08:50:00"),
		HighestIssuedAt: statusAt("08:35:00"), Envelope: []byte("{}"), MonoSent: time.Second, BootID: uuid.Must(uuid.NewV7())}))
	must(t, s.SetMeta(ctx, "revoked", "1"))
	must(t, s.SetMeta(ctx, "identity_frozen", "1"))
	report := uuid.Must(uuid.NewV7())
	must(t, s.Enqueue(ctx, report, []byte(`{"member_forwarding_enabled":false,"forwarding_block_reasons":["identity_invalid"],"safety_status":"unknown","data_health":"unknown","provisioning_state":"pending","checks":[],"observed_at":"2026-12-17T08:40:00Z"}`), statusAt("08:40:00")))
	must(t, s.MarkAccepted(ctx, report, statusAt("08:40:01")))

	code, out, errOut := runStatus(t, "-config", cfgPath)
	want := lines(
		"database: Read from "+path+" at 2026-12-17T09:00:00Z.",
		"enrollment: This node enrolled as node 93bc18d9-26c2-4ec4-bf5b-0c70df89b0cb (install d1c5d642-f6ac-4ca4-bcd6-5460d491a2e0) at 2026-12-17T06:01:00Z.",
		"certificate: Serial 0a1b2c, valid until 2026-12-17T08:30:00Z. That time has passed.",
		"revoked: Control revoked this node, so member forwarding stays off. Reinstalling it with a new enrollment code brings it back as a new install.",
		"frozen: Control's clone check froze this install's identity, so member forwarding stays off. Revoke the node and reinstall it with a new enrollment code.",
		"desired state: Control's generation 3 is stored, with this node not published to members, signed until 2026-12-17T08:45:00Z. That time has passed. The agent has not applied any generation yet.",
		"lease: Lease 5b0e6c1a-3f2d-4e8a-9c71-0a2b3c4d5e6f, issued at 2026-12-17T08:35:00Z, runs until 2026-12-17T08:50:00Z. That time has passed.",
		"last report: At 2026-12-17T08:40:00Z the agent found member forwarding off. Its safety checks were not known yet, the member traffic path had not been checked yet and its settings were waiting to be applied.",
		"forwarding off because: the node is not enrolled, was revoked, or its identity is frozen.",
		"reports: Control has accepted every report; the last at 2026-12-17T08:40:01Z.",
	)
	if code != 0 || out != want || errOut != "" {
		t.Fatalf("code %d err %q\n%s\nwant\n%s", code, errOut, out, want)
	}
}

// A report body that does not decode is named as unreadable; the counts
// still come from the outbox itself.
func Test17_1_AgentStatusNamesAnUnreadableReport(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cfgPath := writeRunConfig(t, dir)
	s, _ := openAgentDB(t, dir)
	must(t, s.Enqueue(ctx, uuid.Must(uuid.NewV7()), []byte("not json"), statusAt("08:59:00")))
	must(t, s.Enqueue(ctx, uuid.Must(uuid.NewV7()), []byte("not json either"), statusAt("08:59:30")))
	code, out, _ := runStatus(t, "-config", cfgPath)
	for _, want := range []string{
		"\nenrollment: This node has not enrolled yet.\n",
		"\nlast report: The newest report could not be read.\n",
		"\nreports: 2 reports wait for control to accept, the oldest queued at 2026-12-17T08:59:00Z. Control has not accepted any report yet.\n",
	} {
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("code %d missing %q in\n%s", code, want, out)
		}
	}
}

// Every value the API names for a report's state, block reasons, checks and
// publication has words, so a value added to the contract fails here first.
func Test17_1_AgentStatusHasWordsForEveryReportedValue(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filepath.Join("..", "..", "..", "..", "pkg", "api", "api.gen.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string][]string{}
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs := spec.(*ast.ValueSpec)
			id, ok := vs.Type.(*ast.Ident)
			if !ok || len(vs.Values) != 1 {
				continue
			}
			lit, ok := vs.Values[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				continue
			}
			v, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatal(err)
			}
			values[id.Name] = append(values[id.Name], v)
		}
	}
	has := map[string]func(string) bool{
		"ForwardingBlockReason": func(v string) bool { _, ok := blockWords[api.ForwardingBlockReason(v)]; return ok },
		"NodeCheckName":         func(v string) bool { _, ok := checkNames[api.NodeCheckName(v)]; return ok },
		"SafetyStatus":          func(v string) bool { _, ok := safetyWords[api.SafetyStatus(v)]; return ok },
		"DataHealth":            func(v string) bool { _, ok := dataHealthWords[api.DataHealth(v)]; return ok },
		"ProvisioningState":     func(v string) bool { _, ok := provisioningWords[api.ProvisioningState(v)]; return ok },
		"PublicationIntent":     func(v string) bool { _, ok := publicationWords[v]; return ok },
	}
	for typ, ok := range has {
		if len(values[typ]) == 0 {
			t.Fatalf("no %s values found in the API", typ)
		}
		for _, v := range values[typ] {
			if !ok(v) {
				t.Errorf("%s %q has no words", typ, v)
			}
		}
	}
	for _, v := range values["HealthCheckStatus"] {
		switch api.HealthCheckStatus(v) {
		case api.HealthCheckStatusPassed, api.HealthCheckStatusFailed, api.HealthCheckStatusNotRun:
		default:
			t.Errorf("check result %q is not handled", v)
		}
	}
}

// The installed binary answers `fvpn-agent status` through main, and its
// usage lists the command.
func Test17_1_AgentStatusProcess(t *testing.T) {
	dir := t.TempDir()
	cfgPath := writeRunConfig(t, dir)
	exe, err := os.Executable()
	must(t, err)
	out, err := exec.Command(exe, "status", "-config", cfgPath).Output()
	if err != nil || !strings.HasPrefix(string(out), "database: There is no agent database at ") {
		t.Fatalf("status: %v %q", err, out)
	}
	var usage bytes.Buffer
	usageTo(&usage)
	if !strings.Contains(usage.String(), "fvpn-agent status -config path\n") {
		t.Fatalf("usage does not list status:\n%s", usage.String())
	}
}
