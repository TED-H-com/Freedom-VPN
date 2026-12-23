package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/internal/updatejournal"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
)

var wordsAt = time.Date(2026, 12, 17, 9, 30, 0, 0, time.UTC)

func wordsJournal(t *testing.T) *updatejournal.Journal {
	t.Helper()
	j, err := updatejournal.Open(t.TempDir(), updatejournal.Options{Now: func() time.Time { return wordsAt }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = j.Close() })
	return j
}

func statusWords(t *testing.T, j *updatejournal.Journal) string {
	t.Helper()
	var out, errb bytes.Buffer
	if code := run([]string{"status", "-text", "-journal", filepath.Join(j.Dir(), updatejournal.FileName)}, &out, &errb); code != 0 || errb.Len() != 0 {
		t.Fatalf("status -text code=%d stderr=%q", code, errb.String())
	}
	return out.String()
}

func wantWords(t *testing.T, got string, want ...string) {
	t.Helper()
	if exp := strings.Join(want, "\n") + "\n"; got != exp {
		t.Fatalf("status -text:\n%s\nwant:\n%s", got, exp)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func claimAndBegin(t *testing.T, j *updatejournal.Journal, intent string) {
	t.Helper()
	ctx := context.Background()
	_, _, err := j.ClaimJob(ctx, updatejournal.Job{JobID: "job-7", Attempt: 1, Generation: 7,
		ReleaseID: "candidate", ManifestSHA256: "aa", IntentJSON: []byte(intent)})
	must(t, err)
	_, err = j.BeginTxn(ctx, updatejournal.Txn{TxnID: "txn", JobID: "job-7", Attempt: 1,
		Generation: 7, ReleaseID: "candidate", ManifestSHA256: "aa"})
	must(t, err)
}

func TestUPD_StatusTextSaysTheJournalInWords(t *testing.T) {
	ctx := context.Background()
	j := wordsJournal(t)
	wantWords(t, statusWords(t, j),
		"release: The updater's journal names no current release yet.",
		"update: The updater has no update job on record.")

	must(t, j.SeedBaseline(ctx, updatejournal.Release{ReleaseID: "rel-1", ManifestSHA256: "aa", TreeHash: "tt",
		ArtifactSHA256: "bb", StateSchemaTo: 1, ManifestEnvelope: []byte(`{}`), InstalledAt: wordsAt}, "boot"))
	wantWords(t, statusWords(t, j),
		"release: The updater's journal says this node runs release rel-1. No update has passed all of the updater's local checks on this node yet; the first update that does sets the last good release.",
		"baseline: Install handed release rel-1 to the updater as its starting point at 2026-12-17T09:30:00Z.",
		"update: The updater has no update job on record.")

	j = wordsJournal(t)
	must(t, j.SetPointers(ctx, updatejournal.Pointers{CurrentRelease: "old", LastGood: "old"}))
	claimAndBegin(t, j, `{}`)
	for _, stage := range []updatejournal.Stage{updatejournal.StageBlocked, updatejournal.StageFinalSampled, updatejournal.StageStopped} {
		_, err := j.Advance(ctx, "txn", stage, updatejournal.StageUpdate{})
		must(t, err)
	}
	wantWords(t, statusWords(t, j),
		"release: The updater's journal says this node runs release old. It is also the last release that passed all of the updater's local checks.",
		"update: The newest update job is job-7 (generation 7, from control) for release candidate. It is stopping services.")

	for _, stage := range []updatejournal.Stage{updatejournal.StageMigrated, updatejournal.StageSwitched, updatejournal.StageChecking} {
		_, err := j.Advance(ctx, "txn", stage, updatejournal.StageUpdate{})
		must(t, err)
	}
	must(t, j.SetPointers(ctx, updatejournal.Pointers{CurrentRelease: "candidate"}))
	must(t, j.RecordHealth(ctx, "txn", api.UpdateHealth{Processes: "passed", IdentityAndState: "passed",
		InternetOnly: "passed", DnsPolicy: "not_run", TunnelProbe: "failed"}))
	checks := "checks: Services running passed; identity and state passed; internet-only routing passed; DNS policy not run; tunnel probe failed."
	release := "release: The updater's journal says this node runs release candidate. The last release that passed all of the updater's local checks is old."
	wantWords(t, statusWords(t, j), release,
		"update: The newest update job is job-7 (generation 7, from control) for release candidate. It is running the health checks.",
		checks)

	_, err := j.Advance(ctx, "txn", updatejournal.StageRecoveryRequired, updatejournal.StageUpdate{})
	must(t, err)
	wantWords(t, statusWords(t, j), release,
		"update: The newest update job is job-7 (generation 7, from control) for release candidate. It failed while going back to an earlier release.",
		checks,
		"recovery: Required. No release the updater may use can serve, so member forwarding stays off. A new update to a release that has not been revoked can bring the node back.")

	// A result control refused stays in the journal next to the job it reports.
	j = wordsJournal(t)
	_, _, err = j.ClaimJob(ctx, updatejournal.Job{JobID: "job-9", Attempt: 1, Generation: 9,
		ReleaseID: "candidate", ManifestSHA256: "aa", IntentJSON: []byte(`{"source":"installer"}`)})
	must(t, err)
	must(t, j.Enqueue(ctx, updatejournal.OutboxEntry{ResultID: "result-1", JobID: "job-9", Attempt: 1, Generation: 9,
		State: "failed", PayloadHash: "hash", Payload: []byte(`{"stage":"verify","health":null}`)}))
	must(t, j.RecordDeliveryFailure(ctx, "result-1", updatejournal.DeliveryFailure{Status: updatejournal.OutboxRejected,
		HTTPStatus: 422, APICode: "VALIDATION_FAILED", ErrorCode: "VALIDATION_FAILED"}))
	wantWords(t, statusWords(t, j),
		"release: The updater's journal names no current release yet.",
		"update: The newest update job is job-9 (generation 9, staged by the installer on this node) for release candidate. It failed while verifying the release.",
		"refused result: Control refused result result-1 at 2026-12-17T09:30:00Z (HTTP 422, error code VALIDATION_FAILED, updater error VALIDATION_FAILED).")
}

func TestUPD_StatusTextRollbackNamesBothReleasesChecks(t *testing.T) {
	for _, checked := range []bool{false, true} {
		t.Run(map[bool]string{false: "not_checked", true: "checked"}[checked], func(t *testing.T) {
			ctx := context.Background()
			j := wordsJournal(t)
			must(t, j.SetPointers(ctx, updatejournal.Pointers{CurrentRelease: "old", LastGood: "old"}))
			claimAndBegin(t, j, `{}`)
			candidate := "failed release checks: No health checks of release candidate ran before the updater went back."
			if checked {
				for _, stage := range []updatejournal.Stage{updatejournal.StageBlocked, updatejournal.StageFinalSampled,
					updatejournal.StageStopped, updatejournal.StageMigrated, updatejournal.StageSwitched, updatejournal.StageChecking} {
					_, err := j.Advance(ctx, "txn", stage, updatejournal.StageUpdate{})
					must(t, err)
				}
				must(t, j.RecordHealth(ctx, "txn", map[string]string{"tunnel_probe": "failed", "processes": "passed"}))
				candidate = "failed release checks: Release candidate: services running passed; tunnel probe failed."
			}
			_, err := j.Advance(ctx, "txn", updatejournal.StageRollingBack, updatejournal.StageUpdate{Destructive: true})
			must(t, err)
			_, err = j.Advance(ctx, "txn", updatejournal.StageRolledBack, updatejournal.StageUpdate{Health: map[string]string{"tunnel_probe": "passed"}})
			must(t, err)
			wantWords(t, statusWords(t, j),
				"release: The updater's journal says this node runs release old. It is also the last release that passed all of the updater's local checks.",
				"update: The newest update job is job-7 (generation 7, from control) for release candidate. It did not succeed, so the updater went back to an earlier release.",
				"checks: After going back: tunnel probe passed.",
				candidate)
		})
	}
}

func TestUPD_StatusTextKeepsJSONAndNamesEveryState(t *testing.T) {
	j := wordsJournal(t)
	claimAndBegin(t, j, `{}`)
	var out, errb bytes.Buffer
	if code := run([]string{"status", "-journal", filepath.Join(j.Dir(), updatejournal.FileName)}, &out, &errb); code != 0 {
		t.Fatalf("status code=%d stderr=%s", code, &errb)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(out.Bytes(), &fields); err != nil || string(fields["state"]) != `"applying"` || strings.Contains(out.String(), "update:") {
		t.Fatalf("JSON status changed: %s %v", &out, err)
	}
	if code := run([]string{"status", "-text", "-config", "x", "-journal", "y"}, &out, &errb); code != 64 {
		t.Fatalf("-config with -journal still refused: %d", code)
	}

	// Every contract state and stage has its own words, not the fallback.
	gen := decstr.U64(3)
	for _, state := range []api.UpdateResultState{api.UpdateResultStateDownloading, api.UpdateResultStateVerifying,
		api.UpdateResultStateApplying, api.UpdateResultStateChecking, api.UpdateResultStateSucceeded,
		api.UpdateResultStateAlreadyCurrent, api.UpdateResultStateFailed, api.UpdateResultStateRolledBack,
		api.UpdateResultStateSuperseded, "queued"} {
		got := stateWords(string(state), "")
		if strings.Contains(got, "state is") || got == "" {
			t.Fatalf("state %s has no words: %q", state, got)
		}
	}
	for _, stage := range []api.UpdateStage{api.UpdateStageClaim, api.UpdateStageDownload, api.UpdateStageVerify,
		api.UpdateStagePreflight, api.UpdateStagePrepare, api.UpdateStageBlockForwarding, api.UpdateStageFinalSample,
		api.UpdateStageStopServices, api.UpdateStageMigrate, api.UpdateStageSwitch, api.UpdateStageStart,
		api.UpdateStageCheck, api.UpdateStageCommit, api.UpdateStageRollback} {
		if d, known := doing(string(stage)); !known || d == "" {
			t.Fatalf("stage %s has no words: %q", stage, d)
		}
	}
	if d, known := doing(string(api.UpdateStageReport)); !known || d != "" {
		t.Fatalf("report stage named: %q", d)
	}
	if len(stageDoing) != 14 {
		t.Fatalf("stage words cover %d stages, the contract has 14 besides report", len(stageDoing))
	}

	// Values the journal holds print on one line; anything but an identifier is quoted.
	odd := "rel\n2 \"x\""
	got := statusText(updatejournal.SnapshotState{CurrentRelease: odd, LastGoodRelease: odd, JobID: "job",
		Generation: &gen, Source: "elsewhere", RequestedRelease: odd, State: "paused", Stage: "warp",
		Health: json.RawMessage(`{"tunnel_probe":"not sure","zeta":"passed","alpha":1}`)})
	wantWords(t, got,
		`release: The updater's journal says this node runs release "rel\n2 \"x\"". It is also the last release that passed all of the updater's local checks.`,
		`update: The newest update job is job (generation 3, from elsewhere) for release "rel\n2 \"x\"". Its state is paused.`,
		`checks: Tunnel probe "not sure"; alpha not readable; zeta passed.`)
	if strings.Count(got, "\n") != 3 {
		t.Fatalf("a value broke a line: %q", got)
	}
	if got := stateWords("failed", "warp"); got != "It failed at stage warp." {
		t.Fatalf("unknown stage: %q", got)
	}
	if got := stateWords("applying", "warp"); got != "It is at stage warp." {
		t.Fatalf("unknown stage in progress: %q", got)
	}
	if got := token(strings.Repeat("é", 100)); !strings.HasSuffix(got, "…\"") || len([]rune(got)) != 83 {
		t.Fatalf("long value not cut: %q", got)
	}
}
