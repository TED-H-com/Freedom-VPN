package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/TED-H-com/Freedom-VPN/db/grants"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pressly/goose/v3"
)

// TestMain_ReasonKeepsTheServersWordsAndNamesTheLimit proves a refusal from
// the database server keeps its message and SQLSTATE, adds what fvpn-migrate
// knows about the three codes its own settings and role cause, and never
// prints the server's detail, which can quote row values.
func TestMain_ReasonKeepsTheServersWordsAndNamesTheLimit(t *testing.T) {
	refused := func(code, message string) error {
		return fmt.Errorf("failed to run SQL migration: %w", &pgconn.PgError{Code: code, Message: message, Detail: "Key (email)=(member@example.com) already exists."})
	}
	for _, tc := range []struct {
		err  error
		want string
	}{
		{refused("42P07", `relation "members" already exists`),
			`the database refused it: relation "members" already exists (SQLSTATE 42P07)`},
		{refused("42501", "permission denied for schema public"),
			"the database refused it: permission denied for schema public (SQLSTATE 42501); the role in FVPN_DATABASE_URL lacks that privilege, and fvpn-migrate runs as the role that owns the schema"},
		{refused("57014", "canceling statement due to statement timeout"),
			"the database refused it: canceling statement due to statement timeout (SQLSTATE 57014); fvpn-migrate stops a statement that runs longer than 5 minutes"},
		{refused("55P03", "canceling statement due to lock timeout"),
			"the database refused it: canceling statement due to lock timeout (SQLSTATE 55P03); fvpn-migrate waits a minute for a lock that another session holds"},
	} {
		got := reason(context.Background(), tc.err)
		if got != tc.want {
			t.Fatalf("reason = %q\nwant     %q", got, tc.want)
		}
		if strings.Contains(got, "example.com") {
			t.Fatalf("reason printed the server's detail: %q", got)
		}
	}
}

// TestMain_ReasonNamesTheRunLimitAndAnInterruption proves a command that ran
// out of its 10 minutes, or was stopped by a signal, says so whatever error the
// interrupted statement returned.
func TestMain_ReasonNamesTheRunLimitAndAnInterruption(t *testing.T) {
	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	stopped, stop := context.WithCancel(context.Background())
	stop()
	cause := &pgconn.PgError{Code: "57014", Message: "canceling statement due to user request"}
	if got, want := reason(expired, cause), "it did not finish within 10 minutes"; got != want {
		t.Fatalf("expired: %q, want %q", got, want)
	}
	if got, want := reason(stopped, cause), "it was interrupted before it finished"; got != want {
		t.Fatalf("stopped: %q, want %q", got, want)
	}
}

// TestMain_ReasonNamesTheLockAndALostConnection proves the migration lock
// held elsewhere and a connection lost mid-run are named in words, and that a
// lost connection never prints the driver's text, which can carry the user
// and host from FVPN_DATABASE_URL.
func TestMain_ReasonNamesTheLockAndALostConnection(t *testing.T) {
	lock := "another session held the migration lock for 5 minutes, so it gave up; another fvpn-migrate may still be running"
	if got := reason(context.Background(), fmt.Errorf("failed to initialize: %w", errors.New("failed to acquire lock"))); got != lock {
		t.Fatalf("lock: %q", got)
	}
	lost := "the connection to the database was lost before it finished"
	opError := &net.OpError{Op: "read", Net: "tcp", Addr: &net.TCPAddr{IP: net.IPv4(192, 0, 2, 10), Port: 5432}, Err: errors.New("connection reset by peer")}
	for _, err := range []error{
		fmt.Errorf("failed to run SQL migration: %w", opError),
		fmt.Errorf("read: %w", io.ErrUnexpectedEOF),
		fmt.Errorf("read: %w", io.EOF),
		fmt.Errorf("query: %w", driver.ErrBadConn),
		fmt.Errorf("query: %w", sql.ErrConnDone),
		fmt.Errorf("query: %w", pgconn.ErrConnClosed),
		connectError(t),
	} {
		got := reason(context.Background(), err)
		if got != lost {
			t.Fatalf("%v: %q, want %q", err, got, lost)
		}
	}
	if got := reason(context.Background(), errors.New("detected 1 missing (out-of-order) migration")); got != "detected 1 missing (out-of-order) migration" {
		t.Fatalf("other error: %q", got)
	}
}

// connectError returns the error pgconn gives when nothing listens at the
// address, so the test sees the user and database it would print.
func connectError(t *testing.T) error {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = pgconn.Connect(ctx, "postgres://migrator-user-name@"+addr+"/fvpn?sslmode=disable&connect_timeout=5")
	var connect *pgconn.ConnectError
	if !errors.As(err, &connect) || !strings.Contains(err.Error(), "migrator-user-name") {
		t.Fatalf("want a connect error that names the user, got %v", err)
	}
	if strings.Contains(reason(context.Background(), err), "migrator-user-name") {
		t.Fatal("reason printed the user")
	}
	return err
}

// TestMain_ListAndWordsReadAsSentences proves versions and limits read the
// way the messages print them.
func TestMain_ListAndWordsReadAsSentences(t *testing.T) {
	for _, tc := range []struct {
		in   []int64
		want string
	}{
		{nil, ""},
		{[]int64{7}, "00007"},
		{[]int64{150, 151}, "00150 and 00151"},
		{[]int64{3, 150, 151}, "00003, 00150 and 00151"},
	} {
		if got := list(tc.in); got != tc.want {
			t.Fatalf("list(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
	for d, want := range map[time.Duration]string{time.Minute: "a minute", 5 * time.Minute: "5 minutes", 10 * time.Minute: "10 minutes"} {
		if got := words(d); got != want {
			t.Fatalf("words(%s) = %q, want %q", d, got, want)
		}
	}
}

// state builds what the database records: the versions applied, the versions
// pending, and the newest version it records.
func state(applied, pending []int64, newest int64) db.MigrationState {
	var s db.MigrationState
	add := func(v int64, st goose.State) {
		s.Status = append(s.Status, &goose.MigrationStatus{Source: &goose.Source{Type: goose.TypeSQL, Path: fmt.Sprintf("%05d_m.sql", v), Version: v}, State: st})
	}
	for _, v := range applied {
		add(v, goose.StateApplied)
	}
	for _, v := range pending {
		add(v, goose.StatePending)
	}
	// Status lists migrations oldest first, as goose does.
	for i := 1; i < len(s.Status); i++ {
		for j := i; j > 0 && s.Status[j].Source.Version < s.Status[j-1].Source.Version; j-- {
			s.Status[j], s.Status[j-1] = s.Status[j-1], s.Status[j]
		}
	}
	s.Newest = newest
	return s
}

// TestMain_OutOfOrderNamesWhatIsLeftBehind proves up refuses only when a
// pending migration is older than the newest one recorded, and says which
// migrations and why it applied nothing.
func TestMain_OutOfOrderNamesWhatIsLeftBehind(t *testing.T) {
	if got := outOfOrder(state([]int64{1, 2}, []int64{3, 4}, 2)); len(got) != 0 {
		t.Fatalf("pending migrations after the newest recorded are in order: %v", got)
	}
	if got := outOfOrder(state(nil, []int64{1, 2}, 0)); len(got) != 0 {
		t.Fatalf("a fresh database is in order: %v", got)
	}
	one := state([]int64{1, 3}, []int64{2, 4}, 3)
	if got := outOfOrder(one); fmt.Sprint(got) != "[2]" {
		t.Fatalf("outOfOrder = %v, want [2]", got)
	}
	if got, want := outOfOrderFailure(one, outOfOrder(one)), "migration failed: this release's migration 00002 is not applied, but the database records the later migration 00003; fvpn-migrate applies migrations only in order, so it applied nothing"; got != want {
		t.Fatalf("one:\n%q\nwant\n%q", got, want)
	}
	two := state([]int64{1, 4}, []int64{2, 3}, 4)
	if got, want := outOfOrderFailure(two, outOfOrder(two)), "migration failed: this release's migrations 00002 and 00003 are not applied, but the database records the later migration 00004; fvpn-migrate applies migrations only in order, so it applied nothing"; got != want {
		t.Fatalf("two:\n%q\nwant\n%q", got, want)
	}
}

// TestMain_AheadNoteNamesADatabaseMigratedPastThisRelease proves the note
// appears only when the database records a migration newer than this release
// carries, and names both versions.
func TestMain_AheadNoteNamesADatabaseMigratedPastThisRelease(t *testing.T) {
	for _, s := range []db.MigrationState{state([]int64{1, 2}, nil, 2), state([]int64{1}, []int64{2}, 1), state(nil, []int64{1}, 0), {}} {
		if note := aheadNote(s); note != "" {
			t.Fatalf("note for a database not ahead: %q", note)
		}
	}
	if got, want := aheadNote(state([]int64{1, 2}, nil, 160)), "note: the database records migration 00160, newer than this release's newest, 00002: it was migrated past this release, which was not built for its schema"; got != want {
		t.Fatalf("note:\n%q\nwant\n%q", got, want)
	}
}

// result is the record goose keeps of one migration it ran.
func result(v int64) *goose.MigrationResult {
	return &goose.MigrationResult{Source: &goose.Source{Type: goose.TypeSQL, Path: fmt.Sprintf("%05d_step.sql", v), Version: v}}
}

// TestMain_UpFailureNamesTheMigrationAndWhatStays proves a failed migration
// is named by its file with the server's reason, says whether its own changes
// were rolled back, and says which migrations this run applied before it.
func TestMain_UpFailureNamesTheMigrationAndWhatStays(t *testing.T) {
	sources := fstest.MapFS{
		"00003_step.sql": {Data: []byte("-- +goose Up\nCREATE TABLE t (id int);\n")},
		"00004_step.sql": {Data: []byte("-- +goose NO TRANSACTION\n-- +goose Up\nCREATE INDEX CONCURRENTLY i ON t (id);\n")},
	}
	cause := &pgconn.PgError{Code: "42P07", Message: `relation "t" already exists`}
	partial := func(failed int64, applied ...int64) error {
		p := &goose.PartialError{Failed: result(failed), Err: fmt.Errorf("failed to run SQL migration: %w", cause)}
		for _, v := range applied {
			p.Applied = append(p.Applied, result(v))
		}
		return fmt.Errorf("failed to apply migrations: %w", p)
	}
	stopped := `migration failed: 00003_step.sql stopped: the database refused it: relation "t" already exists (SQLSTATE 42P07)` + "\n" +
		"that migration ran in its own transaction, which was rolled back, so it changed nothing; "
	for _, tc := range []struct {
		err  error
		want string
	}{
		{partial(3), stopped + "no migration was applied before it in this run"},
		{partial(3, 2), stopped + "the migration before it in this run, 00002, was applied and stays applied"},
		{partial(3, 1, 2), stopped + "the 2 migrations before it in this run, 00001 to 00002, were applied and stay applied"},
		{partial(4, 3), `migration failed: 00004_step.sql stopped: the database refused it: relation "t" already exists (SQLSTATE 42P07)` + "\n" +
			"that migration runs outside a transaction, so the statements before the one that failed stay done; the migration before it in this run, 00003, was applied and stays applied"},
		{errors.New("failed to initialize: failed to acquire lock"),
			"migration failed: another session held the migration lock for 5 minutes, so it gave up; another fvpn-migrate may still be running; run fvpn-migrate status to see which migrations are applied"},
	} {
		if got := upFailure(context.Background(), tc.err, sources); got != tc.want {
			t.Fatalf("upFailure:\n%q\nwant\n%q", got, tc.want)
		}
	}
}

// TestMain_InTransactionReadsTheFilesAnnotation proves a migration runs in a
// transaction unless its file says otherwise, and that a file that cannot be
// read counts as outside one.
func TestMain_InTransactionReadsTheFilesAnnotation(t *testing.T) {
	sources := fstest.MapFS{
		"00001_a.sql": {Data: []byte("-- +goose Up\nSELECT 1;\n")},
		"00002_b.sql": {Data: []byte("-- +goose Up\n  -- +goose NO TRANSACTION  \nSELECT 1;\n")},
		"00003_c.sql": {Data: []byte("-- +goose Up\n-- a comment about -- +goose NO TRANSACTION\nSELECT 1;\n")},
	}
	for name, want := range map[string]bool{"00001_a.sql": true, "00002_b.sql": false, "00003_c.sql": true, "00009_missing.sql": false} {
		if got := inTransaction(sources, name); got != want {
			t.Fatalf("inTransaction(%s) = %t, want %t", name, got, want)
		}
	}
	if inTransaction(unreadable{}, "00004_d.sql") {
		t.Fatal("a file that fails partway counts as in a transaction")
	}
}

// unreadable opens every file and fails to read it.
type unreadable struct{}

func (unreadable) Open(name string) (fs.File, error) { return unreadableFile{}, nil }

type unreadableFile struct{}

func (unreadableFile) Stat() (fs.FileInfo, error) { return nil, fs.ErrInvalid }
func (unreadableFile) Read([]byte) (int, error)   { return 0, errors.New("read failed") }
func (unreadableFile) Close() error               { return nil }

// TestMain_GrantsFailureNamesTheRefusalAndWhatToCheck proves a refusal while
// the runtime grants apply keeps the line the database README quotes, adds
// what to check for a missing role, table, column or privilege and for the
// limits, and never prints the server's detail.
func TestMain_GrantsFailureNamesTheRefusalAndWhatToCheck(t *testing.T) {
	refused := func(code, message string) error {
		return &pgconn.PgError{Code: code, Message: message, Detail: "Key (email)=(member@example.com) already exists."}
	}
	role := `runtime grants failed (SQLSTATE 42704): role "fvpn_backup" does not exist; nothing was changed`
	for _, tc := range []struct {
		err  error
		want string
	}{
		{refused("42704", `role "fvpn_backup" does not exist`),
			role + "; the cluster administrator creates the runtime roles before the grants run, as the deployment runbook's section 3.2 shows"},
		{&grants.CommitError{Err: refused("42704", `role "fvpn_backup" does not exist`)},
			role + "; the cluster administrator creates the runtime roles before the grants run, as the deployment runbook's section 3.2 shows"},
		{refused("42P01", `relation "worker_hold" does not exist`),
			`runtime grants failed (SQLSTATE 42P01): relation "worker_hold" does not exist; nothing was changed; this release's grant file names a table or column the database lacks; run fvpn-migrate up first`},
		{refused("42703", `column "return_to" of relation "oidc_login_flows" does not exist`),
			`runtime grants failed (SQLSTATE 42703): column "return_to" of relation "oidc_login_flows" does not exist; nothing was changed; this release's grant file names a table or column the database lacks; run fvpn-migrate up first`},
		{refused("42501", "permission denied for table members"),
			"runtime grants failed (SQLSTATE 42501): permission denied for table members; nothing was changed; the role in FVPN_DATABASE_URL lacks that privilege, and fvpn-migrate runs as the role that owns the schema"},
		{refused("55P03", "canceling statement due to lock timeout"),
			"runtime grants failed (SQLSTATE 55P03): canceling statement due to lock timeout; nothing was changed; fvpn-migrate waits a minute for a lock that another session holds"},
		{refused("22012", "division by zero"),
			"runtime grants failed (SQLSTATE 22012): division by zero; nothing was changed"},
	} {
		got := grantsFailure(context.Background(), tc.err)
		if got != tc.want {
			t.Fatalf("grantsFailure = %q\nwant           %q", got, tc.want)
		}
		if strings.Contains(got, "example.com") {
			t.Fatalf("grantsFailure printed the server's detail: %q", got)
		}
	}
}

// TestMain_GrantsFailureSaysWhenTheCommitIsUnknown proves a connection lost
// before the commit says nothing was changed, and one lost while committing
// says the grants are all in place or none is and that running again is safe.
func TestMain_GrantsFailureSaysWhenTheCommitIsUnknown(t *testing.T) {
	lost := fmt.Errorf("read: %w", io.ErrUnexpectedEOF)
	if got, want := grantsFailure(context.Background(), lost), "runtime grants failed: the connection to the database was lost before it finished; nothing was changed"; got != want {
		t.Fatalf("before the commit:\n%q\nwant\n%q", got, want)
	}
	want := "runtime grants failed: the connection to the database was lost before it finished; the database did not confirm the commit, so either every grant in the file is in place or none is, and running fvpn-migrate grants again is safe"
	if got := grantsFailure(context.Background(), &grants.CommitError{Err: lost}); got != want {
		t.Fatalf("at the commit:\n%q\nwant\n%q", got, want)
	}
	stopped, stop := context.WithCancel(context.Background())
	stop()
	if got, want := grantsFailure(stopped, context.Canceled), "runtime grants failed: it was interrupted before it finished; nothing was changed"; got != want {
		t.Fatalf("interrupted:\n%q\nwant\n%q", got, want)
	}
}

// TestMain_GrantsBlockedWhilePendingOrAhead proves the runtime grants are
// refused while any of this release's migrations is pending, naming them, and
// when the database records a migration newer than this release carries, and
// run otherwise.
func TestMain_GrantsBlockedWhilePendingOrAhead(t *testing.T) {
	for _, s := range []db.MigrationState{state([]int64{1, 2}, nil, 2), state([]int64{1}, nil, 1)} {
		if got := grantsBlocked(s); got != "" {
			t.Fatalf("a database migrated to this release is blocked: %q", got)
		}
	}
	tail := ", and its grant file is written for the schema they make; run fvpn-migrate up first; no grant was changed"
	for _, tc := range []struct {
		s    db.MigrationState
		want string
	}{
		{state([]int64{1, 2}, []int64{3}, 2), "runtime grants failed: this release's migration 00003 is not applied" + tail},
		{state([]int64{1}, []int64{2, 3}, 1), "runtime grants failed: this release's migrations 00002 and 00003 are not applied" + tail},
		{state([]int64{1}, []int64{2, 3, 4}, 1), "runtime grants failed: this release's migrations 00002, 00003 and 00004 are not applied" + tail},
		{state(nil, []int64{1, 2, 3, 200}, 0), "runtime grants failed: 4 of this release's migrations are not applied, 00001 the oldest and 00200 the newest" + tail},
		{state([]int64{1, 3}, []int64{2}, 3), "runtime grants failed: this release's migration 00002 is not applied" + tail},
		{state([]int64{1}, []int64{2}, 9), "runtime grants failed: this release's migration 00002 is not applied" + tail},
		{state([]int64{1, 2}, nil, 160), "runtime grants failed: the database records migration 00160, newer than this release's newest, 00002; this release's grant file would take the runtime roles' privileges on the tables it does not know, so run fvpn-migrate grants from the release that carries 00160; no grant was changed"},
	} {
		if got := grantsBlocked(tc.s); got != tc.want {
			t.Fatalf("grantsBlocked:\n%q\nwant\n%q", got, tc.want)
		}
	}
}

// TestMain_ReadBackFailureSaysTheGrantsWereApplied proves a read-back that
// fails says the grants are in place, what it could not read and why.
func TestMain_ReadBackFailureSaysTheGrantsWereApplied(t *testing.T) {
	err := &pgconn.PgError{Code: "57014", Message: "canceling statement due to statement timeout"}
	want := "runtime grant read-back failed: the runtime grants were applied, but fvpn-migrate could not read how many tables fvpn_worker reaches: the database refused it: canceling statement due to statement timeout (SQLSTATE 57014); fvpn-migrate stops a statement that runs longer than 5 minutes"
	if got := readBackFailure(context.Background(), "how many tables fvpn_worker reaches", err); got != want {
		t.Fatalf("readBackFailure:\n%q\nwant\n%q", got, want)
	}
}
