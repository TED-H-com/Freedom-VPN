//go:build integration

package backup

import (
	"bytes"
	"context"
	cryptorand "crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// BackupFileDigest records the path and SHA-256 digest of a file in the pgBackRest backup repository.
type BackupFileDigest struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

// DrillRecord represents the JSON evidence written to docs/ops/backups/drill-<date>.json (§17.2, §17.5, AT30).
type DrillRecord struct {
	SchemaVersion          int                `json:"schema_version"`
	SpecReferences         []string           `json:"spec_references"`
	Requirements           []string           `json:"requirements"`
	DrillDate              string             `json:"drill_date"`
	ExecutedAtUTC          string             `json:"executed_at_utc"`
	PgBackRestVersion      string             `json:"pgbackrest_version"`
	PostgresVersion        string             `json:"postgres_version"`
	BaseImageDigest        string             `json:"base_image_digest"`
	BuiltImageID           string             `json:"built_image_id"`
	ArchiveMode            string             `json:"archive_mode"`
	ProductionTimeout      string             `json:"production_archive_timeout"`
	LabOverrideTimeout     string             `json:"lab_archive_timeout_test_only"`
	BackupLabel            string             `json:"backup_label"`
	BackupType             string             `json:"backup_type"`
	BackupStartLSN         string             `json:"backup_start_lsn"`
	BackupStopLSN          string             `json:"backup_stop_lsn"`
	TargetTimestampUTC     string             `json:"target_timestamp_utc"`
	TargetLSN              string             `json:"target_lsn"`
	PrimaryMarkers         []string           `json:"primary_markers"`
	RestoredMarkers        []string           `json:"restored_markers"`
	MarkerMPresent         bool               `json:"marker_m_present"`
	MarkerAPresent         bool               `json:"marker_a_present"`
	MarkerBAbsent          bool               `json:"marker_b_absent"`
	LivePrimaryProtected   bool               `json:"live_primary_overwrite_refused"`
	IsolatedNetworkMode    string             `json:"isolated_network_mode"`
	IsolatedPublishedPort  int                `json:"isolated_published_ports"`
	MigrationsApplied      int                `json:"migrations_applied"`
	MigrationsPending      int                `json:"migrations_pending"`
	ChecklistVerified      bool               `json:"post_restore_checklist_verified"`
	VerifyScriptPassed     bool               `json:"verify_script_passed"`
	RPOTargetSeconds       int64              `json:"rpo_target_seconds"`
	RTOTargetSeconds       int64              `json:"service_rto_target_seconds_unverified"`
	WALSwitchToArchiveMs   int64              `json:"wal_switch_to_archive_ms"`
	RepositoryArchiveLagMs int64              `json:"repository_archive_lag_ms"`
	RepositoryNewestWAL    string             `json:"repository_newest_wal"`
	MeasuredArchiveLagMs   int64              `json:"archiver_lag_ms"`
	MeasuredRestoreRTOMs   int64              `json:"local_restore_command_ms"`
	MeasuredVerifyRTOMs    int64              `json:"local_verify_command_ms"`
	MeasuredTotalDrillMs   int64              `json:"measured_total_drill_ms"`
	BackupSetDigests       []BackupFileDigest `json:"backup_set_digests"`
	Status                 string             `json:"status"`
}

func TestAT30_BackupPITRDrill(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()

	if err := exec.CommandContext(ctx, "docker", "info").Run(); err != nil {
		if os.Getenv("GITHUB_ACTIONS") == "true" {
			t.Fatalf("CI requires Docker for the PITR drill: %v", err)
		}
		t.Skipf("skipping backup PITR drill: docker daemon is not reachable: %v", err)
	}

	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}

	// One prefix owns every container, volume, network, and image tag for this
	// process. Cleanup never matches a neighboring run or any other task.
	names, err := drillNamesFromEnv(os.Getenv("FVPN_BACKUP_DRILL_PREFIX"), cryptorand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("PITR drill prefix %s image %s network %s", names.Prefix, names.Image, names.Network)
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cleanCancel()
		if err := removeDrillResources(cleanCtx, names.Prefix); err != nil {
			t.Errorf("cleanup drill prefix %s: %v", names.Prefix, err)
		}
	})
	if err := removeDrillResources(ctx, names.Prefix); err != nil {
		t.Fatal(err)
	}

	drillStart := time.Now().UTC()
	drillDate := os.Getenv("FVPN_BACKUP_DRILL_DATE")
	if drillDate == "" {
		drillDate = time.Now().Format("2006-01-02")
	}

	// 1. Build the drop-in PostgreSQL 17 + pgBackRest image.
	t.Log("building deploy/backup/postgres/Dockerfile as", names.Image)
	runCmd(ctx, t, repoRoot, nil, "docker", "build", "-t", names.Image, filepath.Join(repoRoot, "deploy", "backup", "postgres"))
	builtImageID := strings.TrimSpace(runCmd(ctx, t, repoRoot, nil, "docker", "image", "inspect", "--format", "{{.Id}}", names.Image))

	// 2. Build fvpn-migrate for linux/amd64 and linux/arm64 (§3 cross-compile check).
	workTmp := t.TempDir()
	migrateBinAmd64 := filepath.Join(workTmp, "fvpn-migrate-amd64")
	migrateBinArm64 := filepath.Join(workTmp, "fvpn-migrate-arm64")
	runCmd(ctx, t, repoRoot, []string{"GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0", "GOTOOLCHAIN=local"},
		"go", "build", "-trimpath", "-o", migrateBinAmd64, "./internal/db/cmd/fvpn-migrate")
	runCmd(ctx, t, repoRoot, []string{"GOOS=linux", "GOARCH=arm64", "CGO_ENABLED=0", "GOTOOLCHAIN=local"},
		"go", "build", "-trimpath", "-o", migrateBinArm64, "./internal/db/cmd/fvpn-migrate")

	// 3. Create volumes and start the primary container with archiving enabled.
	runCmd(ctx, t, repoRoot, nil, "docker", "volume", "create", names.PrimaryVolume)
	runCmd(ctx, t, repoRoot, nil, "docker", "volume", "create", names.RepoVolume)

	runCmd(ctx, t, repoRoot, nil, "docker", "run", "-d",
		"--name", names.PrimaryContainer,
		"--network", "none",
		"-e", "POSTGRES_USER=fvpn",
		"-e", "POSTGRES_DB=fvpn",
		"-e", "POSTGRES_HOST_AUTH_METHOD=trust",
		// TEST ONLY lab override for archive_timeout; production default in fvpn-archiving.conf is 300s.
		"-e", "FVPN_PG_ARCHIVE_TIMEOUT=10s",
		"-v", names.PrimaryVolume+":/var/lib/postgresql/data",
		"-v", names.RepoVolume+":/var/lib/pgbackrest",
		names.Image,
	)

	waitForPostgresReady(ctx, t, names.PrimaryContainer, "fvpn", "fvpn")

	pgVersion := strings.TrimSpace(execPsql(ctx, t, names.PrimaryContainer, "SELECT version();"))
	pgBackRestVer := strings.TrimSpace(runCmd(ctx, t, repoRoot, nil, "docker", "exec", "--user", "postgres", names.PrimaryContainer, "pgbackrest", "version"))
	archiveMode := strings.TrimSpace(execPsql(ctx, t, names.PrimaryContainer, "SHOW archive_mode;"))
	if archiveMode != "on" {
		t.Fatalf("expected primary archive_mode=on, got %q", archiveMode)
	}
	walLevel := strings.TrimSpace(execPsql(ctx, t, names.PrimaryContainer, "SHOW wal_level;"))
	if walLevel != "replica" {
		t.Fatalf("expected primary wal_level=replica, got %q", walLevel)
	}

	// 4. Apply all product forward migrations using fvpn-migrate up.
	runCmd(ctx, t, repoRoot, nil, "docker", "cp", migrateBinAmd64, names.PrimaryContainer+":/usr/local/bin/fvpn-migrate")
	migrateUpOut := runCmd(ctx, t, repoRoot, nil, "docker", "exec",
		"-e", "FVPN_DATABASE_URL=postgres://fvpn@127.0.0.1:5432/fvpn?sslmode=disable",
		names.PrimaryContainer, "/usr/local/bin/fvpn-migrate", "up")
	if !strings.Contains(migrateUpOut, "migrations applied") {
		t.Fatalf("unexpected fvpn-migrate up output:\n%s", migrateUpOut)
	}

	// 5. Create the drill-only table _backup_drill (never touching product tables per D-050) and write Marker A.
	execPsql(ctx, t, names.PrimaryContainer, `
		CREATE TABLE _backup_drill (
			marker TEXT PRIMARY KEY,
			recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
			note TEXT NOT NULL
		);
		INSERT INTO _backup_drill (marker, note) VALUES ('A', 'pre-backup marker A');
	`)

	// 6. Initialize stanza, verify check, and take a physical full base backup using deploy/backup/backup.sh.
	backupScript := filepath.Join(repoRoot, "deploy", "backup", "backup.sh")
	runCmd(ctx, t, repoRoot, nil, "bash", backupScript, "--container", names.PrimaryContainer, "stanza-create")
	fullBackupInfoJSON := runCmd(ctx, t, repoRoot, nil, "bash", backupScript, "--container", names.PrimaryContainer, "full")

	backupLabel, backupStartLSN, backupStopLSN, backupStopUnix := parsePgBackRestInfo(t, fullBackupInfoJSON)

	// The metrics action reads the same repository: the file names the full
	// backup pgBackRest just reported, by its stop time.
	metricsFile := filepath.Join(t.TempDir(), "fvpn-backup.prom")
	runCmd(ctx, t, repoRoot, nil, "bash", backupScript, "--container", names.PrimaryContainer, "--metrics-file", metricsFile, "metrics")
	metricsText, metricsErr := os.ReadFile(metricsFile)
	if metricsErr != nil {
		t.Fatalf("backup.sh metrics wrote no file: %v", metricsErr)
	}
	metricsSamples, _ := parseMetricsFile(t, string(metricsText))
	for key, want := range map[string]float64{
		"fvpn_backup_repository_ok":                            1,
		"fvpn_backup_repository_status_code":                   0,
		`fvpn_backup_sets{type="full"}`:                        1,
		`fvpn_backup_last_stop_timestamp_seconds{type="full"}`: float64(backupStopUnix),
	} {
		if got, ok := metricsSamples[key]; !ok || got != want {
			t.Fatalf("backup metrics %s = %v (present %v), want %v:\n%s", key, got, ok, want, metricsText)
		}
	}
	if _, ok := metricsSamples[`fvpn_backup_last_stop_timestamp_seconds{type="diff"}`]; ok {
		t.Fatalf("backup metrics report a differential backup the drill never took:\n%s", metricsText)
	}

	// 7. Wait until wall-clock Unix seconds advance past pgBackRest's integer
	// backup.timestamp.stop, then record targetTimestamp and targetLSN,
	// write Marker B after that timestamp, and force a WAL switch.
	for time.Now().UTC().Unix() <= backupStopUnix {
		time.Sleep(100 * time.Millisecond)
	}
	execPsql(ctx, t, names.PrimaryContainer, `
		INSERT INTO _backup_drill (marker, note) VALUES ('M', 'after backup stop, before target');
	`)
	time.Sleep(100 * time.Millisecond)
	targetTimestamp := strings.TrimSpace(execPsql(ctx, t, names.PrimaryContainer,
		`SELECT to_char(clock_timestamp() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"');`))
	targetLSN := strings.TrimSpace(execPsql(ctx, t, names.PrimaryContainer,
		`SELECT pg_current_wal_insert_lsn()::text;`))

	if _, _, err := ParseTargetTimestamp(targetTimestamp); err != nil {
		t.Fatalf("recorded targetTimestamp %q failed validation: %v", targetTimestamp, err)
	}
	if _, _, err := ParseTargetLSN(targetLSN); err != nil {
		t.Fatalf("recorded targetLSN %q failed validation: %v", targetLSN, err)
	}

	time.Sleep(200 * time.Millisecond)
	execPsql(ctx, t, names.PrimaryContainer, `
		INSERT INTO _backup_drill (marker, note) VALUES ('B', 'post-target marker B');
	`)

	primaryMarkersCSV := strings.TrimSpace(execPsql(ctx, t, names.PrimaryContainer,
		`SELECT string_agg(marker, ',' ORDER BY marker) FROM _backup_drill;`))
	if primaryMarkersCSV != "A,B,M" {
		t.Fatalf("expected primary _backup_drill markers 'A,B,M', got %q", primaryMarkersCSV)
	}

	// Force WAL switch and verify archiving via backup.sh wal-switch.
	walSwitchStart := time.Now()
	runCmd(ctx, t, repoRoot, nil, "bash", backupScript, "--container", names.PrimaryContainer, "wal-switch")
	walSwitchToArchiveMs := time.Since(walSwitchStart).Milliseconds()

	// 8. Failure case: verify restore-pitr.sh refuses to overwrite the live primary container.
	restoreScript := filepath.Join(repoRoot, "deploy", "backup", "restore-pitr.sh")
	refuseCmd := exec.CommandContext(ctx, "bash", restoreScript,
		"--target-time", targetTimestamp,
		"--isolated-container", names.PrimaryContainer,
		"--primary-container", names.PrimaryContainer,
		"--target-volume", names.PrimaryVolume,
		"--repo-volume", names.RepoVolume,
		"--image", names.Image,
	)
	refuseOut, refuseErr := refuseCmd.CombinedOutput()
	if refuseErr == nil {
		t.Fatalf("expected restore-pitr.sh to refuse live primary container, but it succeeded:\n%s", string(refuseOut))
	}
	// Confirm primary still has both A and B untouched.
	afterRefuseCSV := strings.TrimSpace(execPsql(ctx, t, names.PrimaryContainer,
		`SELECT string_agg(marker, ',' ORDER BY marker) FROM _backup_drill;`))
	if afterRefuseCSV != "A,B,M" {
		t.Fatalf("primary markers altered after refused restore: got %q", afterRefuseCSV)
	}

	// 9. Execute PITR restore to targetTimestamp into an isolated container (--network none, no host ports).
	rtoStart := time.Now()
	runCmd(ctx, t, repoRoot, nil, "bash", restoreScript,
		"--stanza", "fvpn",
		"--target-time", targetTimestamp,
		"--isolated-container", names.RestoreContainer,
		"--target-volume", names.RestoreVolume,
		"--repo-volume", names.RepoVolume,
		"--primary-container", names.PrimaryContainer,
		"--image", names.Image,
	)
	rtoRestoreMs := time.Since(rtoStart).Milliseconds()

	// Same final-server wait as the primary. restore-pitr.sh has promoted; this
	// still rejects an init-phase postmaster before any SQL against the copy.
	waitForPostgresReady(ctx, t, names.RestoreContainer, "fvpn", "fvpn")

	// 10. Verify isolation invariants (--network none and zero published host ports).
	netMode := strings.TrimSpace(runCmd(ctx, t, repoRoot, nil, "docker", "inspect", "--format", "{{.HostConfig.NetworkMode}}", names.RestoreContainer))
	if netMode != "none" {
		t.Fatalf("expected restored container NetworkMode=none, got %q", netMode)
	}
	portCountStr := strings.TrimSpace(runCmd(ctx, t, repoRoot, nil, "docker", "inspect", "--format", "{{len .NetworkSettings.Ports}}", names.RestoreContainer))
	portCount, err := strconv.Atoi(portCountStr)
	if err != nil || portCount != 0 {
		t.Fatalf("expected 0 published ports on restored container, got %q (err=%v)", portCountStr, err)
	}

	// 11. Require WAL-only marker M, and separately exclude post-target B.
	restoredMarkersCSV := strings.TrimSpace(execPsql(ctx, t, names.RestoreContainer,
		`SELECT COALESCE(string_agg(marker, ',' ORDER BY marker), '') FROM _backup_drill;`))
	if restoredMarkersCSV != "A,M" {
		t.Fatalf("PITR verification failed: expected restored _backup_drill markers 'A,M' (B absent), got %q (target=%s)", restoredMarkersCSV, targetTimestamp)
	}

	if got := strings.TrimSpace(execPsql(ctx, t, names.RestoreContainer,
		`SELECT count(*) FROM _backup_drill WHERE marker = 'B';`)); got != "0" {
		t.Fatalf("post-target marker B survived: %s", got)
	}

	// Execute every SQL fence in the handover itself, so edited queries cannot drift.
	handover, err := os.ReadFile(filepath.Join(repoRoot, "docs", "handover", "restore-drill.md"))
	if err != nil {
		t.Fatal(err)
	}
	queries := handoverSQL(string(handover))
	if len(queries) < 4 {
		t.Fatal("handover SQL inventory unexpectedly empty")
	}
	for _, query := range queries {
		execPsql(ctx, t, names.RestoreContainer, "SET default_transaction_read_only=on;\n"+query)
	}

	// 12. Assert fvpn-migrate status reports every migration applied on the restored container.
	runCmd(ctx, t, repoRoot, nil, "docker", "cp", migrateBinAmd64, names.RestoreContainer+":/usr/local/bin/fvpn-migrate")
	migrateStatusOut := runCmd(ctx, t, repoRoot, nil, "docker", "exec",
		"-e", "FVPN_DATABASE_URL=postgres://fvpn@127.0.0.1:5432/fvpn?sslmode=disable",
		names.RestoreContainer, "/usr/local/bin/fvpn-migrate", "status")
	appliedMigrations := strings.Count(migrateStatusOut, " applied\n")
	pendingMigrations := strings.Count(migrateStatusOut, " pending\n")
	if appliedMigrations == 0 || pendingMigrations != 0 {
		t.Fatalf("expected all migrations applied and 0 pending on restored DB, got applied=%d pending=%d:\n%s",
			appliedMigrations, pendingMigrations, migrateStatusOut)
	}

	// 13. Run post-restore-checklist.sql against the restored container and verify all sections execute cleanly.
	checklistBytes, err := os.ReadFile(filepath.Join(repoRoot, "deploy", "backup", "post-restore-checklist.sql"))
	if err != nil {
		t.Fatal(err)
	}
	checklistCmd := exec.CommandContext(ctx, "docker", "exec", "-i", "--user", "postgres",
		names.RestoreContainer,
		"psql", "-U", "fvpn", "-d", "fvpn", "-v", "ON_ERROR_STOP=1", "-v", "restore_point="+targetTimestamp,
	)
	checklistCmd.Stdin = bytes.NewReader(checklistBytes)
	checklistOutBytes, err := checklistCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("post-restore-checklist.sql failed: %v\n%s", err, string(checklistOutBytes))
	}
	checklistOut := string(checklistOutBytes)
	for _, sectionHeader := range []string{
		"[1/6] USAGE LEDGER EPOCH",
		"[2/6] ENTITLEMENTS ENDING AFTER RESTORE POINT",
		"[3/6] PUBLICATION INTENTS",
		"[4/6] UPDATE BATCHES",
		"[5/6] REVOCATIONS, RETIREMENTS & SUSPENSIONS",
		"[6/6] REQUIRED USAGE LEDGER FREEZE & EPOCH ROTATION COMMANDS",
		"fvpn-usage-admin",
	} {
		if !strings.Contains(checklistOut, sectionHeader) {
			t.Fatalf("post-restore-checklist.sql output missing %q:\n%s", sectionHeader, checklistOut)
		}
	}

	// 14. Exercise deploy/backup/verify.sh against the backup repository volume.
	verifyScript := filepath.Join(repoRoot, "deploy", "backup", "verify.sh")
	verifyJSONPath := filepath.Join(workTmp, "verify-result.json")
	// The metrics file goes into a directory of its own, as it does in the
	// metrics timer's state directory. A symlink to a directory already at its
	// name must be replaced, never followed or moved into: in production
	// another account owns the directory and verify.sh runs as root.
	verifyMetricsDir := filepath.Join(workTmp, "verify-metrics")
	if err := os.Mkdir(verifyMetricsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	verifyMetricsPath := filepath.Join(verifyMetricsDir, "fvpn-backup-verify.prom")
	verifyMetricsDecoy := filepath.Join(workTmp, "verify-metrics-decoy")
	if err := os.Mkdir(verifyMetricsDecoy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(verifyMetricsDecoy, verifyMetricsPath); err != nil {
		t.Fatal(err)
	}
	verifyStart := time.Now()
	verifyOut := runCmd(ctx, t, repoRoot, nil, "bash", verifyScript,
		"--stanza", "fvpn",
		"--repo-volume", names.RepoVolume,
		"--primary-container", names.PrimaryContainer,
		"--image", names.Image,
		"--verify-prefix", names.VerifyPrefix,
		"--migrate-bin", migrateBinAmd64,
		"--json-out", verifyJSONPath,
		"--metrics-file", verifyMetricsPath,
	)
	verifyEnd := time.Now()
	verifyRTOMs := verifyEnd.Sub(verifyStart).Milliseconds()
	if !strings.Contains(verifyOut, "status=PASS") {
		t.Fatalf("verify.sh did not report status=PASS:\n%s", verifyOut)
	}

	verifyBytes, err := os.ReadFile(verifyJSONPath)
	if err != nil {
		t.Fatal(err)
	}
	var archiveState struct {
		ArchiverLagMs     int64  `json:"archiver_lag_ms"`
		RepositoryLagMs   int64  `json:"repository_archive_lag_ms"`
		RepositoryWAL     string `json:"repository_newest_wal"`
		MigrationsApplied int64  `json:"migrations_applied"`
		LocalRestoreMs    int64  `json:"local_restore_verify_ms"`
	}
	if err := json.Unmarshal(verifyBytes, &archiveState); err != nil {
		t.Fatal(err)
	}
	if archiveState.RepositoryWAL == "" {
		t.Fatal("missing repository WAL evidence")
	}
	checkVerifyMetricsFile(t, verifyMetricsDir, verifyMetricsPath, verifyMetricsDecoy, verifyStart, verifyEnd, map[string]float64{
		"fvpn_backup_verify_local_restore_seconds":          float64(archiveState.LocalRestoreMs) / 1000,
		"fvpn_backup_verify_archiver_lag_seconds":           float64(archiveState.ArchiverLagMs) / 1000,
		"fvpn_backup_verify_repository_archive_lag_seconds": float64(archiveState.RepositoryLagMs) / 1000,
		"fvpn_backup_verify_migrations_applied":             float64(archiveState.MigrationsApplied),
	})

	// 15. Collect SHA-256 digests of the backup set files from the pgBackRest repository.
	digests := collectRepoDigests(ctx, t, names.PrimaryContainer)
	if len(digests) == 0 {
		t.Fatal("expected non-empty backup set digests from pgBackRest repository")
	}

	totalDrillMs := time.Since(drillStart).Milliseconds()

	record := DrillRecord{
		SchemaVersion:          2,
		SpecReferences:         []string{"§15.4", "§16.2", "§17.1", "§17.2", "§17.3", "§17.4", "§17.5", "§19 AT30"},
		Requirements:           []string{"DATA01", "BILL01", "MTR03", "SECOPS-05"},
		DrillDate:              drillDate,
		ExecutedAtUTC:          drillStart.Format(time.RFC3339),
		PgBackRestVersion:      pgBackRestVer,
		PostgresVersion:        pgVersion,
		BaseImageDigest:        "postgres@sha256:31ba9c94a03ada9988f2bb493a22a75eef3a185884533e5cdbcd498ea835b08f",
		BuiltImageID:           builtImageID,
		ArchiveMode:            archiveMode,
		ProductionTimeout:      "300s",
		LabOverrideTimeout:     "10s",
		BackupLabel:            backupLabel,
		BackupType:             "full",
		BackupStartLSN:         backupStartLSN,
		BackupStopLSN:          backupStopLSN,
		TargetTimestampUTC:     targetTimestamp,
		TargetLSN:              targetLSN,
		PrimaryMarkers:         strings.Split(primaryMarkersCSV, ","),
		RestoredMarkers:        strings.Split(restoredMarkersCSV, ","),
		MarkerAPresent:         strings.Contains(restoredMarkersCSV, "A"),
		MarkerMPresent:         strings.Contains(restoredMarkersCSV, "M"),
		MarkerBAbsent:          !strings.Contains(restoredMarkersCSV, "B"),
		LivePrimaryProtected:   true,
		IsolatedNetworkMode:    netMode,
		IsolatedPublishedPort:  portCount,
		MigrationsApplied:      appliedMigrations,
		MigrationsPending:      pendingMigrations,
		ChecklistVerified:      true,
		VerifyScriptPassed:     true,
		RPOTargetSeconds:       900,   // 15 minutes (§17.2)
		RTOTargetSeconds:       14400, // Service RTO (§17.2); not measured by this local drill.
		MeasuredArchiveLagMs:   archiveState.ArchiverLagMs,
		WALSwitchToArchiveMs:   walSwitchToArchiveMs,
		RepositoryArchiveLagMs: archiveState.RepositoryLagMs,
		RepositoryNewestWAL:    archiveState.RepositoryWAL,
		MeasuredRestoreRTOMs:   rtoRestoreMs,
		MeasuredVerifyRTOMs:    verifyRTOMs,
		MeasuredTotalDrillMs:   totalDrillMs,
		BackupSetDigests:       digests,
		Status:                 "PASS",
	}

	if os.Getenv("FVPN_BACKUP_DRILL_RECORD") != "1" {
		t.Logf("PITR verified: restored=%v B_absent=%v archiver_lag=%dms repo_lag=%dms; evidence recording disabled", record.RestoredMarkers, record.MarkerBAbsent, record.MeasuredArchiveLagMs, record.RepositoryArchiveLagMs)
		return
	}

	outputDir := os.Getenv("FVPN_BACKUP_DRILL_OUTPUT_DIR")
	if outputDir == "" {
		outputDir = filepath.Join(repoRoot, "docs", "ops", "backups")
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		t.Fatal(err)
	}

	jsonPath := filepath.Join(outputDir, fmt.Sprintf("drill-%s.json", drillDate))
	mdPath := filepath.Join(outputDir, fmt.Sprintf("drill-%s.md", drillDate))

	jsonBytes, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jsonPath, append(jsonBytes, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	mdContent := renderDrillMarkdown(record)
	if err := os.WriteFile(mdPath, []byte(mdContent), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Logf("PITR Drill Summary: backup=%s target=%s markerA=%v markerB_absent=%v migrations=%d/%d archiver_lag=%dms local_restore=%dms (verify=%dms, total=%dms) record=%s",
		record.BackupLabel,
		record.TargetTimestampUTC,
		record.MarkerAPresent,
		record.MarkerBAbsent,
		record.MigrationsApplied,
		record.MigrationsApplied+record.MigrationsPending,
		record.MeasuredArchiveLagMs,
		record.MeasuredRestoreRTOMs,
		record.MeasuredVerifyRTOMs,
		record.MeasuredTotalDrillMs,
		jsonPath,
	)
}

func runCmd(ctx context.Context, t *testing.T, dir string, extraEnv []string, name string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("command failed: %s %s: %v\n%s", name, strings.Join(args, " "), err, string(out))
	}
	return string(out)
}

func execPsql(ctx context.Context, t *testing.T, container, sql string) string {
	t.Helper()
	cmd := exec.CommandContext(ctx, "docker", "exec", "--user", "postgres", container,
		"psql", "-U", "fvpn", "-d", "fvpn", "-v", "ON_ERROR_STOP=1", "-tAc", sql)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("psql on %s failed: %v\nSQL: %s\nOutput: %s", container, err, sql, string(out))
	}
	return string(out)
}

func waitForPostgresReady(ctx context.Context, t *testing.T, container, user, dbName string) {
	t.Helper()
	deadline := time.Now().Add(postgresReadyTimeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	var lastLogs string
	for {
		if err := ctx.Err(); err != nil {
			t.Fatalf("waiting for PostgreSQL container %s aborted: %v\n%s", container, err, lastLogs)
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("timed out after %s waiting for the final PostgreSQL server in %s:\n%s", postgresReadyTimeout, container, lastLogs)
		}
		lastLogs = postgresContainerLogs(ctx, container)
		running, inspectErr := postgresContainerRunning(ctx, container)
		if inspectErr == nil && !running {
			t.Fatalf("PostgreSQL container %s exited before the final server accepted connections:\n%s", container, lastLogs)
		}
		if !postgresFinalServerReady(lastLogs) || !postgresSelectOne(ctx, container, user, dbName) {
			if err := sleepCtx(ctx, 250*time.Millisecond); err != nil {
				t.Fatalf("waiting for PostgreSQL container %s aborted: %v\n%s", container, err, lastLogs)
			}
			continue
		}
		if time.Until(deadline) < postgresReadyConfirmGap {
			t.Fatalf("PostgreSQL container %s passed one SELECT 1 with less than %s left before the readiness deadline:\n%s", container, postgresReadyConfirmGap, lastLogs)
		}
		if err := sleepCtx(ctx, postgresReadyConfirmGap); err != nil {
			t.Fatalf("waiting for PostgreSQL container %s aborted: %v\n%s", container, err, lastLogs)
		}
		lastLogs = postgresContainerLogs(ctx, container)
		if postgresFinalServerReady(lastLogs) && postgresSelectOne(ctx, container, user, dbName) {
			return
		}
	}
}

func postgresContainerLogs(ctx context.Context, container string) string {
	out, _ := exec.CommandContext(ctx, "docker", "logs", container).CombinedOutput()
	return string(out)
}

func postgresContainerRunning(ctx context.Context, container string) (bool, error) {
	out, err := exec.CommandContext(ctx, "docker", "inspect", "--format", "{{.State.Running}}", container).Output()
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(string(out)) == "true", nil
}

func postgresSelectOne(ctx context.Context, container, user, dbName string) bool {
	cmd := exec.CommandContext(ctx, "docker", "exec", "--user", "postgres", container,
		"psql", "-U", user, "-d", dbName, "-v", "ON_ERROR_STOP=1", "-tAc", "SELECT 1;")
	out, err := cmd.CombinedOutput()
	return err == nil && strings.TrimSpace(string(out)) == "1"
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func parsePgBackRestInfo(t *testing.T, rawOutput string) (label, startLSN, stopLSN string, stopUnix int64) {
	t.Helper()
	// Find JSON array in output (backup.sh full prints backup logs followed by JSON info array).
	idx := strings.Index(rawOutput, "[{")
	if idx < 0 {
		t.Fatalf("pgBackRest info output missing JSON array:\n%s", rawOutput)
	}
	jsonPart := rawOutput[idx:]
	var stanzas []struct {
		Name   string `json:"name"`
		Backup []struct {
			Label string `json:"label"`
			Type  string `json:"type"`
			LSN   struct {
				Start string `json:"start"`
				Stop  string `json:"stop"`
			} `json:"lsn"`
			Timestamp struct {
				Start int64 `json:"start"`
				Stop  int64 `json:"stop"`
			} `json:"timestamp"`
		} `json:"backup"`
	}
	if err := json.Unmarshal([]byte(jsonPart), &stanzas); err != nil {
		t.Fatalf("unmarshal pgBackRest info JSON: %v\n%s", err, jsonPart)
	}
	if len(stanzas) == 0 || len(stanzas[0].Backup) == 0 {
		t.Fatalf("pgBackRest info contains no backups:\n%s", jsonPart)
	}
	last := stanzas[0].Backup[len(stanzas[0].Backup)-1]
	return last.Label, last.LSN.Start, last.LSN.Stop, last.Timestamp.Stop
}

func collectRepoDigests(ctx context.Context, t *testing.T, container string) []BackupFileDigest {
	t.Helper()
	script := `
		cd /var/lib/pgbackrest
		find archive backup -type f \( -name 'archive.info*' -o -name 'backup.info*' -o -name 'backup.manifest*' \) | sort | while read -r f; do
			sha=$(sha256sum "$f" | awk '{print $1}')
			sz=$(stat -c '%s' "$f")
			printf '%s\t%s\t%s\n' "$f" "$sha" "$sz"
		done
	`
	out, err := exec.CommandContext(ctx, "docker", "exec", "--user", "postgres", container, "bash", "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("collectRepoDigests failed: %v\n%s", err, string(out))
	}
	var digests []BackupFileDigest
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) != 3 {
			continue
		}
		sz, _ := strconv.ParseInt(parts[2], 10, 64)
		digests = append(digests, BackupFileDigest{
			Path:   parts[0],
			SHA256: parts[1],
			Bytes:  sz,
		})
	}
	sort.Slice(digests, func(i, j int) bool {
		return digests[i].Path < digests[j].Path
	})
	return digests
}

// removeDrillResources deletes containers, volumes, networks, and images owned
// by prefix. It lists every Docker object and removes a name only after
// ownedByDrillPrefix accepts it, so a neighboring drill and fvpn-pg stay up.
func removeDrillResources(ctx context.Context, prefix string) error {
	if err := validateDrillPrefix(prefix); err != nil {
		return err
	}
	type dockerKind struct {
		list []string
		rm   func(name string) []string
	}
	kinds := []dockerKind{
		{
			list: []string{"docker", "ps", "-a", "--format", "{{.Names}}"},
			rm:   func(name string) []string { return []string{"docker", "rm", "-fv", name} },
		},
		{
			list: []string{"docker", "volume", "ls", "--format", "{{.Name}}"},
			rm:   func(name string) []string { return []string{"docker", "volume", "rm", "-f", name} },
		},
		{
			list: []string{"docker", "network", "ls", "--format", "{{.Name}}"},
			rm:   func(name string) []string { return []string{"docker", "network", "rm", name} },
		},
		{
			list: []string{"docker", "images", "--format", "{{.Repository}}:{{.Tag}}"},
			rm:   func(name string) []string { return []string{"docker", "rmi", "-f", name} },
		},
	}
	var errs []error
	for _, kind := range kinds {
		names, err := dockerNameLines(ctx, kind.list...)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, name := range names {
			if strings.HasPrefix(name, "<none>") || !ownedByDrillPrefix(name, prefix) {
				continue
			}
			rm := kind.rm(name)
			out, err := exec.CommandContext(ctx, rm[0], rm[1:]...).CombinedOutput()
			if err != nil && !dockerObjectAlreadyGone(string(out)) {
				errs = append(errs, fmt.Errorf("backup: remove %s: %w\n%s", name, err, out))
			}
		}
	}
	return errors.Join(errs...)
}

func dockerNameLines(ctx context.Context, args ...string) ([]string, error) {
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("backup: %s: %w", strings.Join(args, " "), err)
	}
	var names []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimPrefix(strings.TrimSpace(line), "/")
		if line != "" {
			names = append(names, line)
		}
	}
	return names, nil
}

func dockerObjectAlreadyGone(output string) bool {
	return strings.Contains(output, "No such container") ||
		strings.Contains(output, "No such volume") ||
		strings.Contains(output, "No such network") ||
		strings.Contains(output, "No such image")
}

func renderDrillMarkdown(r DrillRecord) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Central PostgreSQL 17 PITR Restore Drill Record (`%s`)\n\n", r.DrillDate)
	fmt.Fprintf(&b, "- **Spec References**: `%s`\n", strings.Join(r.SpecReferences, "`, `"))
	fmt.Fprintf(&b, "- **Requirement & AT Coverage**: `%s`, `AT30`\n", strings.Join(r.Requirements, "`, `"))
	fmt.Fprintf(&b, "- **Executed At (UTC)**: `%s`\n", r.ExecutedAtUTC)
	fmt.Fprintf(&b, "- **PostgreSQL Version**: `%s`\n", r.PostgresVersion)
	fmt.Fprintf(&b, "- **pgBackRest Version**: `%s`\n", r.PgBackRestVersion)
	fmt.Fprintf(&b, "- **Base Image Digest**: `%s`\n", r.BaseImageDigest)
	fmt.Fprintf(&b, "- **Status**: **%s**\n\n", r.Status)

	b.WriteString("## 1. Archive observations and local command durations (`§17.2`)\n\n")
	b.WriteString("This local POSIX drill does not measure the 4-hour service RTO: secrets, service configuration, external reconciliation and end-user probes still require a service-level drill. Archive ages describe this lab sample, not a production RPO guarantee.\n\n")
	b.WriteString("| Metric | Measured value |\n|---|---:|\n")
	fmt.Fprintf(&b, "| Primary pg_stat_archiver age | %d ms |\n", r.MeasuredArchiveLagMs)
	fmt.Fprintf(&b, "| Newest WAL in restored repository (object mtime age) | %d ms |\n", r.RepositoryArchiveLagMs)
	fmt.Fprintf(&b, "| WAL switch to archive check duration | %d ms |\n", r.WALSwitchToArchiveMs)
	fmt.Fprintf(&b, "| Local restore command including promotion | %d ms |\n", r.MeasuredRestoreRTOMs)
	fmt.Fprintf(&b, "| Local verify command | %d ms |\n", r.MeasuredVerifyRTOMs)
	fmt.Fprintf(&b, "| Total local drill | %d ms |\n\n", r.MeasuredTotalDrillMs)
	fmt.Fprintf(&b, "Repository WAL: `%s`. Both archive ages must be known and at most 900 seconds.\n\n", r.RepositoryNewestWAL)

	b.WriteString("## 2. Point-in-Time Recovery (PITR) & Safety Verification\n\n")
	b.WriteString("| Verification Check | Expected | Observed | Result |\n")
	b.WriteString("|---|---|---|---|\n")
	fmt.Fprintf(&b, "| Primary `archive_mode` | `on` | `%s` (prod `archive_timeout=%s`, lab `TEST ONLY` `%s`) | **PASS** |\n",
		r.ArchiveMode, r.ProductionTimeout, r.LabOverrideTimeout)
	fmt.Fprintf(&b, "| Full Base Backup Label & LSN Window | Valid pgBackRest backup | `%s` (`%s` -> `%s`) | **PASS** |\n",
		r.BackupLabel, r.BackupStartLSN, r.BackupStopLSN)
	fmt.Fprintf(&b, "| Target Recovery Point (`restore-pitr.sh --target-time`) | After post-backup Marker `M`, before Marker `B` | `%s` (LSN `%s`) | **PASS** |\n",
		r.TargetTimestampUTC, r.TargetLSN)
	fmt.Fprintf(&b, "| Live Primary Markers (`_backup_drill`) | `A, B, M` | `%s` | **PASS** |\n",
		strings.Join(r.PrimaryMarkers, ", "))
	fmt.Fprintf(&b, "| Restored Instance Markers (`_backup_drill`) | Exactly `A, M`; `B` absent | `%s` (`marker_a_present=%v`, `marker_b_absent=%v`) | **PASS** |\n",
		strings.Join(r.RestoredMarkers, ", "), r.MarkerAPresent, r.MarkerBAbsent)
	fmt.Fprintf(&b, "| Live-Primary Overwrite Guard | Refuses live primary container/dir | `live_primary_overwrite_refused=%v` | **PASS** |\n",
		r.LivePrimaryProtected)
	fmt.Fprintf(&b, "| Isolated Restore Container Network & Ports | `--network none`, `0` host ports | `network=%s`, `published_ports=%d` | **PASS** |\n",
		r.IsolatedNetworkMode, r.IsolatedPublishedPort)
	fmt.Fprintf(&b, "| Restored Schema Migration Status (`fvpn-migrate status`) | All migrations `applied`, `0` `pending` | `%d applied`, `%d pending` | **PASS** |\n",
		r.MigrationsApplied, r.MigrationsPending)
	fmt.Fprintf(&b, "| Post-Restore Reconciliation Checklist (`post-restore-checklist.sql`) | All 6 read-only sections succeed | `verified=%v` | **PASS** |\n\n",
		r.ChecklistVerified)

	b.WriteString("## 3. Backup Set Artifact Digests (pgBackRest Repository)\n\n")
	b.WriteString("| Repository Path | Size (Bytes) | SHA-256 Digest |\n")
	b.WriteString("|---|---:|---|\n")
	for _, d := range r.BackupSetDigests {
		fmt.Fprintf(&b, "| `%s` | `%d` | `%s` |\n", d.Path, d.Bytes, d.SHA256)
	}
	return b.String()
}

// handoverSQL extracts SQL fences, preserving the exact operator queries.
func handoverSQL(markdown string) []string {
	var queries []string
	var query strings.Builder
	inside := false
	for _, line := range strings.Split(markdown, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "```sql" {
			inside = true
			query.Reset()
			continue
		}
		if inside && trimmed == "```" {
			queries = append(queries, query.String())
			inside = false
			continue
		}
		if inside {
			query.WriteString(line)
			query.WriteByte('\n')
		}
	}
	return queries
}

// checkVerifyMetricsFile reads the file a passing verify.sh wrote: a regular
// 0644 file that replaced the symlink at its name without moving into the
// directory it pointed to, no temporary file left beside it, the five verify
// gauges in order, measured values that match the run's JSON, and a pass time
// inside the run.
func checkVerifyMetricsFile(t *testing.T, dir, path, decoy string, start, end time.Time, want map[string]float64) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("verify.sh wrote no metrics file: %v", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o644 {
		t.Fatalf("verify metrics file mode = %v, want a regular 0644 file", info.Mode())
	}
	if decoyEntries, err := os.ReadDir(decoy); err != nil || len(decoyEntries) != 0 {
		t.Fatalf("verify.sh wrote through the symlink at the metrics file's name: %v %v", decoyEntries, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if len(names) != 1 || names[0] != filepath.Base(path) {
		t.Fatalf("metrics directory holds %v, want only %s", names, filepath.Base(path))
	}
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	samples, families := parseMetricsFile(t, string(text))
	wantFamilies := []string{
		"fvpn_backup_verify_last_pass_timestamp_seconds",
		"fvpn_backup_verify_local_restore_seconds",
		"fvpn_backup_verify_archiver_lag_seconds",
		"fvpn_backup_verify_repository_archive_lag_seconds",
		"fvpn_backup_verify_migrations_applied",
	}
	if strings.Join(families, ",") != strings.Join(wantFamilies, ",") {
		t.Fatalf("verify metrics families = %v, want %v:\n%s", families, wantFamilies, text)
	}
	if len(samples) != len(wantFamilies) {
		t.Fatalf("verify metrics hold %d samples, want one per family:\n%s", len(samples), text)
	}
	for key, v := range want {
		if got, ok := samples[key]; !ok || got != v {
			t.Errorf("verify metrics %s = %v (present %v), want %v from the run's JSON:\n%s", key, got, ok, v, text)
		}
	}
	if samples["fvpn_backup_verify_migrations_applied"] < 1 {
		t.Errorf("verify metrics report no applied migrations:\n%s", text)
	}
	pass := samples["fvpn_backup_verify_last_pass_timestamp_seconds"]
	if pass < float64(start.Unix()) || pass > float64(end.Unix()) {
		t.Errorf("fvpn_backup_verify_last_pass_timestamp_seconds = %v, want between %d and %d", pass, start.Unix(), end.Unix())
	}
}
