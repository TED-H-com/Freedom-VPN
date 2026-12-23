package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func writeSummaryFixture(t *testing.T, dir string, rows []SummaryRow) string {
	t.Helper()
	if err := WriteSummary(
		dir,
		rows,
		"019a0000-0000-7000-8000-000000000001",
		"0123456789abcdef0123456789abcdef01234567",
	); err != nil {
		t.Fatalf("WriteSummary: %v", err)
	}
	return filepath.Join(dir, SummaryFile)
}

func TestD144_CommittedExpectedBlockedListAndFollowup29FullSummary(t *testing.T) {
	list, err := historicalNightlyExpectedBlockedList()
	if err != nil {
		t.Fatalf("DefaultNightlyExpectedBlockedList: %v", err)
	}
	if len(list.Entries) != 2 {
		t.Fatalf("expected 2 entries in committed list, got %d", len(list.Entries))
	}
	wantIDs := map[string]string{
		"member-ipv6":  "w3-devstack-e2e / platform operators",
		"lease-expiry": "w2-agent-core",
	}
	for _, entry := range list.Entries {
		wantOwner, ok := wantIDs[entry.ID]
		if !ok {
			t.Fatalf("unexpected entry id %q in committed list", entry.ID)
		}
		if entry.Owner != wantOwner {
			t.Fatalf("entry %s owner = %q, want %q", entry.ID, entry.Owner, wantOwner)
		}
		if entry.Reason == "" || entry.EstablishedFrom == "" {
			t.Fatalf("entry %s missing reason or established_from", entry.ID)
		}
	}

	summaryPath := filepath.Join("..", "..", "docs", "e2e", "runs", "2026-11-03", "followup29", "after-full", "acceptance-summary.md")
	rep, err := EvaluateNightlyGate(summaryPath, list, NightlyGateOptions{
		TestExitCode: 1,
		TestLog:      "    scenarios_test.go:164: acceptance summary: pass=31 blocked=2 fail=0 run=91eb0372-e42b-4698-a137-7cce53b263fa source=f52fc9381405d4aafd064dc0ef055977de97f418\n    scenarios_test.go:171: one or more scenarios are blocked or failed; see docs/e2e/runs\n--- FAIL: TestE2E_Acceptance (480.00s)\nFAIL\n",
	})
	if err != nil || !rep.OK {
		t.Fatalf("expected followup29/after-full to pass D-144 gate, got ok=%v err=%v", rep.OK, err)
	}
	if rep.PassCount != 31 || rep.BlockedCount != 2 || rep.FailCount != 0 || rep.ErrorCount != 0 {
		t.Fatalf("unexpected counts: %+v", rep)
	}
	if len(rep.ExpectedBlocked) != 2 || len(rep.UnexpectedBlocked) != 0 || len(rep.Unblocked) != 0 {
		t.Fatalf("unexpected dispositions: %+v", rep)
	}
}

func TestD144_ListedBlockedRowKeepsJobGreenAndPreservesBlockedStatus(t *testing.T) {
	list, err := historicalNightlyExpectedBlockedList()
	if err != nil {
		t.Fatalf("DefaultNightlyExpectedBlockedList: %v", err)
	}
	runDir := t.TempDir()
	summaryPath := writeSummaryFixture(t, runDir, []SummaryRow{
		{ID: "admin-login", Status: StatusPass},
		{ID: "member-ipv6", Status: StatusBlocked},
		{ID: "lease-expiry", Status: StatusBlocked},
	})
	origSummary, err := os.ReadFile(summaryPath)
	if err != nil {
		t.Fatalf("ReadFile summary: %v", err)
	}

	rep, err := EvaluateNightlyGate(summaryPath, list, NightlyGateOptions{
		TestExitCode: 1,
		TestLog:      "    scenarios_test.go:164: acceptance summary: pass=1 blocked=2 fail=0 run=019a0000-0000-7000-8000-000000000001 source=0123456789abcdef0123456789abcdef01234567\n    scenarios_test.go:171: one or more scenarios are blocked or failed; see docs/e2e/runs\n--- FAIL: TestE2E_Acceptance (12.00s)\n",
	})
	if err != nil || !rep.OK || rep.Verdict != "pass" {
		t.Fatalf("expected listed blocked rows to pass gate, got ok=%v verdict=%q err=%v", rep.OK, rep.Verdict, err)
	}
	if len(rep.ExpectedBlocked) != 2 {
		t.Fatalf("expected 2 expected-blocked rows, got %d", len(rep.ExpectedBlocked))
	}

	stepSummaryPath := filepath.Join(t.TempDir(), "step-summary.md")
	if err := WriteNightlyGateArtifacts(runDir, rep, stepSummaryPath); err != nil {
		t.Fatalf("WriteNightlyGateArtifacts: %v", err)
	}

	// Invariant: acceptance-summary.md stays untouched with Status=blocked.
	afterSummary, err := os.ReadFile(summaryPath)
	if err != nil {
		t.Fatalf("ReadFile summary after: %v", err)
	}
	if string(afterSummary) != string(origSummary) {
		t.Fatalf("acceptance-summary.md was modified by nightly gate")
	}
	if !strings.Contains(string(afterSummary), "| member-ipv6 | blocked |") {
		t.Fatalf("acceptance-summary.md lost blocked status: %s", afterSummary)
	}

	// Uploaded records and step summary name the listed blocked rows with reason and owner.
	gateMD, err := os.ReadFile(filepath.Join(runDir, "nightly-gate.md"))
	if err != nil {
		t.Fatalf("ReadFile nightly-gate.md: %v", err)
	}
	stepMD, err := os.ReadFile(stepSummaryPath)
	if err != nil {
		t.Fatalf("ReadFile step-summary.md: %v", err)
	}
	for _, doc := range []string{string(gateMD), string(stepMD)} {
		for _, needle := range []string{
			"`member-ipv6`",
			"w3-devstack-e2e / platform operators",
			"DisableIPv6",
			"`lease-expiry`",
			"w2-agent-core",
			"UPDATE_BUSY",
		} {
			if !strings.Contains(doc, needle) {
				t.Fatalf("output missing %q:\n%s", needle, doc)
			}
		}
	}
}

func TestD144_ListedRowThatPassesIsReportedUnblockedAndSucceeds(t *testing.T) {
	list, err := historicalNightlyExpectedBlockedList()
	if err != nil {
		t.Fatalf("DefaultNightlyExpectedBlockedList: %v", err)
	}
	runDir := t.TempDir()
	summaryPath := writeSummaryFixture(t, runDir, []SummaryRow{
		{ID: "admin-login", Status: StatusPass},
		{ID: "member-ipv6", Status: StatusBlocked},
		{ID: "lease-expiry", Status: StatusPass},
	})

	rep, err := EvaluateNightlyGate(summaryPath, list, NightlyGateOptions{
		TestExitCode: 1,
		TestLog:      "    scenarios_test.go:164: acceptance summary: pass=2 blocked=1 fail=0 run=019a0000-0000-7000-8000-000000000001 source=0123456789abcdef0123456789abcdef01234567\n    scenarios_test.go:171: one or more scenarios are blocked or failed; see docs/e2e/runs\n--- FAIL: TestE2E_Acceptance (12.00s)\n",
	})
	if err != nil || !rep.OK || rep.Verdict != "pass" {
		t.Fatalf("expected listed passing row to succeed, got ok=%v verdict=%q err=%v", rep.OK, rep.Verdict, err)
	}
	if len(rep.Unblocked) != 1 || rep.Unblocked[0].ID != "lease-expiry" {
		t.Fatalf("expected lease-expiry in Unblocked, got %+v", rep.Unblocked)
	}
	if len(rep.ExpectedBlocked) != 1 || rep.ExpectedBlocked[0].ID != "member-ipv6" {
		t.Fatalf("expected member-ipv6 in ExpectedBlocked, got %+v", rep.ExpectedBlocked)
	}
	md := rep.Markdown()
	if !strings.Contains(md, "### Unblocked Rows (passed; remove from expected-blocked list)") || !strings.Contains(md, "`lease-expiry`") {
		t.Fatalf("markdown did not report unblocked row:\n%s", md)
	}
}

func TestD144_UnlistedBlockedRowFails(t *testing.T) {
	list, err := historicalNightlyExpectedBlockedList()
	if err != nil {
		t.Fatalf("DefaultNightlyExpectedBlockedList: %v", err)
	}
	runDir := t.TempDir()
	summaryPath := writeSummaryFixture(t, runDir, []SummaryRow{
		{ID: "admin-login", Status: StatusPass},
		{ID: "member-ipv6", Status: StatusBlocked},
		{ID: "portal-billing-return", Status: StatusBlocked},
	})

	rep, err := EvaluateNightlyGate(summaryPath, list, NightlyGateOptions{})
	if err == nil || rep.OK || rep.Verdict != "fail" {
		t.Fatalf("expected unlisted blocked row to fail gate, got ok=%v verdict=%q err=%v", rep.OK, rep.Verdict, err)
	}
	if len(rep.UnexpectedBlocked) != 1 || rep.UnexpectedBlocked[0].ID != "portal-billing-return" {
		t.Fatalf("expected portal-billing-return in UnexpectedBlocked, got %+v", rep.UnexpectedBlocked)
	}
}

func TestD144_FailRowFails(t *testing.T) {
	list, err := historicalNightlyExpectedBlockedList()
	if err != nil {
		t.Fatalf("DefaultNightlyExpectedBlockedList: %v", err)
	}
	runDir := t.TempDir()
	summaryPath := writeSummaryFixture(t, runDir, []SummaryRow{
		{ID: "admin-login", Status: StatusFail},
		{ID: "member-ipv6", Status: StatusBlocked},
	})

	rep, err := EvaluateNightlyGate(summaryPath, list, NightlyGateOptions{})
	if err == nil || rep.OK || rep.Verdict != "fail" {
		t.Fatalf("expected fail row to fail gate, got ok=%v verdict=%q err=%v", rep.OK, rep.Verdict, err)
	}
	if rep.FailCount != 1 || len(rep.Failed) != 1 || rep.Failed[0].ID != "admin-login" {
		t.Fatalf("expected admin-login in Failed, got %+v", rep.Failed)
	}
}

func TestD144_ErrorRowAndRunnerErrorFail(t *testing.T) {
	list, err := historicalNightlyExpectedBlockedList()
	if err != nil {
		t.Fatalf("DefaultNightlyExpectedBlockedList: %v", err)
	}

	// Subcase A: summary contains an explicit error status row.
	runDirA := t.TempDir()
	summaryPathA := filepath.Join(runDirA, SummaryFile)
	rawErrorSummary := strings.Join([]string{
		"# acceptance-summary",
		"",
		"acceptance summary: pass=1 blocked=0 fail=0 run=run-1 source=abc",
		"",
		"A blocked scenario is still non-green; see each record for its owner.",
		"",
		"| Scenario | Status |",
		"|---|---|",
		"| admin-login | pass |",
		"| node-restart | error |",
		"",
	}, "\n")
	if err := os.WriteFile(summaryPathA, []byte(rawErrorSummary), 0o644); err != nil {
		t.Fatalf("WriteFile summaryA: %v", err)
	}
	repA, errA := EvaluateNightlyGate(summaryPathA, list, NightlyGateOptions{})
	if errA == nil || repA.OK || repA.ErrorCount != 1 {
		t.Fatalf("expected error status row to fail gate, got ok=%v error_count=%d err=%v", repA.OK, repA.ErrorCount, errA)
	}

	// Subcase B: summary rows are all pass/expected-blocked, but another unit test failed in go test.
	runDirB := t.TempDir()
	summaryPathB := writeSummaryFixture(t, runDirB, []SummaryRow{
		{ID: "admin-login", Status: StatusPass},
		{ID: "member-ipv6", Status: StatusBlocked},
	})
	repB, errB := EvaluateNightlyGate(summaryPathB, list, NightlyGateOptions{
		TestExitCode: 1,
		TestLog:      "--- FAIL: TestPrefixE2EDoesNotMatchE2EExports (0.01s)\n    scenarios_test.go:171: one or more scenarios are blocked or failed; see docs/e2e/runs\n--- FAIL: TestE2E_Acceptance (10.00s)\n",
	})
	if errB == nil || repB.OK || repB.ErrorCount == 0 {
		t.Fatalf("expected non-acceptance test failure to fail gate as error, got ok=%v error_count=%d err=%v", repB.OK, repB.ErrorCount, errB)
	}
}

func TestD144_MissingOrUnreadableSummaryFails(t *testing.T) {
	list, err := historicalNightlyExpectedBlockedList()
	if err != nil {
		t.Fatalf("DefaultNightlyExpectedBlockedList: %v", err)
	}

	// Missing summary file.
	missingPath := filepath.Join(t.TempDir(), "does-not-exist", "acceptance-summary.md")
	repMissing, errMissing := EvaluateNightlyGate(missingPath, list, NightlyGateOptions{})
	if errMissing == nil || repMissing.OK || repMissing.ErrorCount == 0 {
		t.Fatalf("expected missing summary to fail gate, got ok=%v err=%v", repMissing.OK, errMissing)
	}

	// Unreadable summary (path is a directory).
	dirAsFile := t.TempDir()
	repDir, errDir := EvaluateNightlyGate(dirAsFile, list, NightlyGateOptions{})
	if errDir == nil || repDir.OK || repDir.ErrorCount == 0 {
		t.Fatalf("expected directory summary path to fail gate, got ok=%v err=%v", repDir.OK, errDir)
	}

	// Malformed summary (no rows / totals mismatch).
	badSummary := filepath.Join(t.TempDir(), "acceptance-summary.md")
	if err := os.WriteFile(badSummary, []byte("# End-to-end Acceptance Summary\n- Totals: pass=2, blocked=0, fail=0\n| Scenario | Spec | Status | Detail |\n|---|---|---|---|\n| [admin-oidc](admin-oidc.md) | §5.2 | **pass** | ok |\n"), 0o644); err != nil {
		t.Fatalf("WriteFile badSummary: %v", err)
	}
	repBad, errBad := EvaluateNightlyGate(badSummary, list, NightlyGateOptions{})
	if errBad == nil || repBad.OK || repBad.ErrorCount == 0 {
		t.Fatalf("expected malformed summary with totals mismatch to fail gate, got ok=%v err=%v", repBad.OK, errBad)
	}
}

func TestD144_MissingUnreadableOrMalformedExpectedBlockedListFails(t *testing.T) {
	runDir := t.TempDir()
	summaryPath := writeSummaryFixture(t, runDir, []SummaryRow{
		{ID: "admin-login", Status: StatusPass},
	})

	// Missing expected-blocked list file.
	missingList := filepath.Join(t.TempDir(), "does-not-exist.json")
	repMissing, errMissing := EvaluateNightlyGateWithListFile(summaryPath, missingList, NightlyGateOptions{})
	if errMissing == nil || repMissing.OK || repMissing.Verdict != "fail" || repMissing.ErrorCount == 0 {
		t.Fatalf("expected missing expected-blocked list to fail gate, got ok=%v verdict=%q err=%v", repMissing.OK, repMissing.Verdict, errMissing)
	}

	// Unreadable expected-blocked list (path is a directory).
	dirAsList := t.TempDir()
	repDir, errDir := EvaluateNightlyGateWithListFile(summaryPath, dirAsList, NightlyGateOptions{})
	if errDir == nil || repDir.OK || repDir.Verdict != "fail" || repDir.ErrorCount == 0 {
		t.Fatalf("expected directory expected-blocked list path to fail gate, got ok=%v verdict=%q err=%v", repDir.OK, repDir.Verdict, errDir)
	}

	// Malformed expected-blocked list (wrong schema / missing required fields / duplicate IDs / invalid JSON).
	for name, body := range map[string]string{
		"invalid_json":    `{not-json`,
		"wrong_schema":    `{"schema":"wrong","entries":[]}`,
		"missing_owner":   `{"schema":"fvpn.e2e.nightly-expected-blocked.v1","entries":[{"id":"member-ipv6","owner":"","reason":"x","established_from":"y"}]}`,
		"missing_reason":  `{"schema":"fvpn.e2e.nightly-expected-blocked.v1","entries":[{"id":"member-ipv6","owner":"o","reason":"","established_from":"y"}]}`,
		"duplicate_entry": `{"schema":"fvpn.e2e.nightly-expected-blocked.v1","entries":[{"id":"member-ipv6","owner":"o","reason":"x","established_from":"y"},{"id":"member-ipv6","owner":"o","reason":"x","established_from":"y"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			badList := filepath.Join(t.TempDir(), "bad-list.json")
			if err := os.WriteFile(badList, []byte(body), 0o644); err != nil {
				t.Fatalf("WriteFile %s: %v", name, err)
			}
			repBad, errBad := EvaluateNightlyGateWithListFile(summaryPath, badList, NightlyGateOptions{})
			if errBad == nil || repBad.OK || repBad.Verdict != "fail" || repBad.ErrorCount == 0 {
				t.Fatalf("expected %s expected-blocked list to fail gate, got ok=%v verdict=%q err=%v", name, repBad.OK, repBad.Verdict, errBad)
			}
		})
	}
}

// Historical gate cases keep their original two-entry contract and assertions.
// This is a frozen TEST ONLY snapshot; runtime always reads the live list.
func historicalNightlyExpectedBlockedList() (NightlyExpectedBlockedList, error) {
	return LoadNightlyExpectedBlockedList(filepath.Join("testdata", "nightly_expected_blocked_followup29.json"))
}

func TestD144_CurrentExpectedBlockedListAfterFollowup34(t *testing.T) {
	live, err := DefaultNightlyExpectedBlockedList()
	if err != nil {
		t.Fatal(err)
	}
	historical, err := historicalNightlyExpectedBlockedList()
	if err != nil {
		t.Fatal(err)
	}
	if len(live.Entries) != 1 || live.Entries[0] != historical.Entries[0] || live.Entries[0].ID != "member-ipv6" {
		t.Fatalf("current list must retain only the unchanged member-ipv6 entry: %+v", live)
	}
}

// The summary lists only each scenario's status, so a failed or unexpectedly
// blocked row takes its detail from the step the scenario's record names.
func TestD144_FailedRowNamesTheStepFromItsRecord(t *testing.T) {
	list, err := historicalNightlyExpectedBlockedList()
	if err != nil {
		t.Fatalf("DefaultNightlyExpectedBlockedList: %v", err)
	}
	runDir := t.TempDir()
	summaryPath := writeSummaryFixture(t, runDir, []SummaryRow{
		{ID: "backup", Status: StatusFail},
		{ID: "metrics", Status: StatusBlocked},
		{ID: "member-ipv6", Status: StatusBlocked},
	})
	records := []Record{
		{ID: "backup", Title: "TEST ONLY backup", Status: StatusFail, Observations: []Observation{
			{Name: "restored_readback_milliseconds", Detail: "41"},
			{Name: "restored_readback_error", Detail: "psql: error: connection to server on socket\n  FATAL:  Peer authentication failed for user \"fvpn\""},
		}},
		{ID: "metrics", Title: "TEST ONLY metrics", Status: StatusBlocked, Observations: []Observation{
			{Name: "owner", Detail: "apps/control"},
			{Name: "probe_error", Detail: "connection refused"},
		}},
		{ID: "member-ipv6", Title: "TEST ONLY member IPv6", Status: StatusBlocked, Observations: []Observation{
			{Name: "blocker", Detail: "no IPv6 underlay"},
		}},
	}
	for _, rec := range records {
		if err := Write(runDir, rec); err != nil {
			t.Fatalf("Write %s: %v", rec.ID, err)
		}
	}

	rep, err := EvaluateNightlyGate(summaryPath, list, NightlyGateOptions{})
	if err == nil || rep.OK {
		t.Fatalf("expected the fail row to fail the gate, got ok=%v err=%v", rep.OK, err)
	}
	want := `restored_readback_error: psql: error: connection to server on socket FATAL: Peer authentication failed for user "fvpn"`
	if len(rep.Failed) != 1 || rep.Failed[0].Detail != want {
		t.Fatalf("failed backup row detail = %+v, want %q", rep.Failed, want)
	}
	if len(rep.UnexpectedBlocked) != 1 || rep.UnexpectedBlocked[0].Detail != "probe_error: connection refused" {
		t.Fatalf("unexpected blocked metrics row = %+v", rep.UnexpectedBlocked)
	}
	// A listed blocker remains expected and carries its measured cause.
	if len(rep.ExpectedBlocked) != 1 || rep.ExpectedBlocked[0].Detail != "blocker: no IPv6 underlay" {
		t.Fatalf("expected blocked member-ipv6 row = %+v", rep.ExpectedBlocked)
	}
	md := rep.Markdown()
	for _, line := range []string{
		"| `backup` | **fail** | " + want + " |",
		"| `metrics` | **blocked** | probe_error: connection refused |",
	} {
		if !strings.Contains(md, line) {
			t.Fatalf("gate report lacks %q:\n%s", line, md)
		}
	}
}

func TestD144_RecordDetailNeedsAReadableMatchingRecord(t *testing.T) {
	list, err := historicalNightlyExpectedBlockedList()
	if err != nil {
		t.Fatalf("DefaultNightlyExpectedBlockedList: %v", err)
	}
	parent := t.TempDir()
	runDir := filepath.Join(parent, "run")
	summaryPath := writeSummaryFixture(t, runDir, []SummaryRow{
		{ID: "admin-login", Status: StatusFail},
		{ID: "update-bad", Status: StatusFail},
		{ID: "forwarding", Status: StatusFail},
		{ID: "publish", Status: StatusFail},
		{ID: "usage", Status: StatusFail},
	})
	// admin-login has no record. update-bad's file holds another scenario's
	// record, forwarding's is not JSON, publish's is a link, and usage names
	// no failed step.
	if err := os.WriteFile(filepath.Join(runDir, "update-bad.json"), []byte(`{"id":"update-good","observations":[{"name":"error","detail":"TEST ONLY"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runDir, "forwarding.json"), []byte(`{"id":"forwarding",`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Write(parent, Record{ID: "publish", Title: "TEST ONLY publish", Status: StatusFail, Observations: []Observation{{Name: "error", Detail: "TEST ONLY outside the run"}}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(parent, "publish.json"), filepath.Join(runDir, "publish.json")); err != nil {
		t.Fatal(err)
	}
	if err := Write(runDir, Record{ID: "usage", Title: "TEST ONLY usage", Status: StatusFail, Observations: []Observation{{Name: "usage_milliseconds", Detail: "12"}}}); err != nil {
		t.Fatal(err)
	}

	rep, err := EvaluateNightlyGate(summaryPath, list, NightlyGateOptions{})
	if err == nil || rep.OK || len(rep.Failed) != 5 {
		t.Fatalf("expected five failed rows, got ok=%v err=%v failed=%+v", rep.OK, err, rep.Failed)
	}
	for _, item := range rep.Failed {
		if item.Detail != "" {
			t.Errorf("row %s detail = %q, want none", item.ID, item.Detail)
		}
	}
	// An ID that is not a plain scenario name never opens a file.
	if got := nightlyRecordDetail(runDir, "../publish"); got != "" {
		t.Fatalf("detail for ../publish = %q", got)
	}
	if got := nightlyRecordDetail(parent, "Publish"); got != "" {
		t.Fatalf("detail for Publish = %q", got)
	}
}

func TestD144_RecordDetailIsRedactedAndClipped(t *testing.T) {
	runDir := t.TempDir()
	// Written by hand, not with Write, so the gate's own redaction is what
	// keeps the home path out.
	homePath := "/" + "home/" + "example/fvpn.log"
	raw := `{"id":"backup","observations":[{"name":"archive_check_error","detail":"open ` + homePath + ` denied"},{"name":"psql_errors","detail":"` + strings.Repeat("錯", 500) + `"}]}`
	if err := os.WriteFile(filepath.Join(runDir, "backup.json"), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	got := nightlyRecordDetail(runDir, "backup")
	if strings.Contains(got, "home/") || !strings.HasPrefix(got, "archive_check_error: open [redacted] denied; psql_errors: 錯") {
		t.Fatalf("detail not redacted as expected: %.80q", got)
	}
	if !utf8.ValidString(got) || utf8.RuneCountInString(got) != nightlyRecordDetailRunes+len("...") || !strings.HasSuffix(got, "錯...") {
		t.Fatalf("detail not clipped on a character: %d runes, valid=%v", utf8.RuneCountInString(got), utf8.ValidString(got))
	}
}

func TestD144_BlockedRowShowsBlockerInsteadOfPlaceholder(t *testing.T) {
	dir := t.TempDir()
	rec := Record{ID: "update-good", Status: StatusBlocked, Observations: []Observation{
		{Name: "before_node_nft", Detail: strings.Repeat("x", 550000)},
		{Name: "after_node_nft", Detail: strings.Repeat("x", 550000)},
		{Name: "result_last_error", Detail: " - "},
		{Name: "owner", Detail: "updater"},
		{Name: "probe_gate", Detail: "probe window unavailable"},
	}}
	recordBlocker(&rec)
	if err := Write(dir, rec); err != nil {
		t.Fatal(err)
	}
	summary := writeSummaryFixture(t, dir, []SummaryRow{{ID: rec.ID, Status: rec.Status}})
	list, err := historicalNightlyExpectedBlockedList()
	if err != nil {
		t.Fatal(err)
	}
	rep, err := EvaluateNightlyGate(summary, list, NightlyGateOptions{})
	if err == nil || rep.OK || len(rep.UnexpectedBlocked) != 1 || rep.UnexpectedBlocked[0].Detail != "blocker: probe window unavailable" ||
		!strings.Contains(rep.Markdown(), "| `update-good` | **blocked** | blocker: probe window unavailable |") {
		t.Fatalf("unexpected gate result %v %s", err, rep.Markdown())
	}
}

func TestD144_ExpectedBlockerAndUpdaterFailures(t *testing.T) {
	list, err := DefaultNightlyExpectedBlockedList()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ id, name, why, want string }{
		{"member-ipv6", "blocker", "Native IPv6 disabled", "blocker: Native IPv6 disabled"},
		{"update-good", "updater_config", "write failed", "blocker: updater_config write failed"},
		{"update-bad", "updater", "timed out", "blocker: updater timed out"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			dir := t.TempDir()
			rec := Record{ID: tc.id, Status: StatusBlocked, Observations: []Observation{{Name: "owner", Detail: "generic owner"}}}
			if tc.name == "blocker" {
				rec.Observations = append(rec.Observations, Observation{Name: tc.name, Detail: tc.why})
			} else {
				updaterBlocker(&rec, tc.name, tc.why)
			}
			recordBlocker(&rec)
			if err := Write(dir, rec); err != nil {
				t.Fatal(err)
			}
			summary := writeSummaryFixture(t, dir, []SummaryRow{{ID: tc.id, Status: StatusBlocked}})
			rep, err := EvaluateNightlyGate(summary, list, NightlyGateOptions{})
			rows := rep.UnexpectedBlocked
			listed := tc.id == "member-ipv6"
			if listed {
				rows = rep.ExpectedBlocked
			}
			if (err == nil) != listed || rep.OK != listed || len(rows) != 1 || rows[0].Detail != tc.want || !strings.Contains(rep.Markdown(), tc.want) {
				t.Fatalf("gate error %v, rows %+v", err, rows)
			}
		})
	}
}
