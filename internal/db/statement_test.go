package db

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgproto3"
)

// statementError runs one statement against a fake server that completes the
// startup and then plays answer, and returns the driver's error, wrapped the
// way the operator commands wrap a read.
func statementError(t *testing.T, timeout time.Duration, answer func(*pgproto3.Backend)) (string, error) {
	t.Helper()
	clearPGEnv(t)
	addr, done := fakePostgres(t, func(_ net.Conn, backend *pgproto3.Backend) {
		if _, err := backend.ReceiveStartupMessage(); err != nil {
			return
		}
		backend.Send(&pgproto3.AuthenticationOk{})
		backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
		if backend.Flush() != nil {
			return
		}
		if _, err := backend.Receive(); err != nil {
			return
		}
		answer(backend)
	})
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	conn, err := pgconn.Connect(ctx, "postgres://fvpn_role_TESTONLY:TEST-ONLY-password@"+addr+"/fvpn_db_TESTONLY?sslmode=disable")
	if err != nil {
		t.Fatalf("connect to the fake server: %v", err)
	}
	_, err = conn.Exec(ctx, "SELECT 1").ReadAll()
	_ = conn.Close(context.Background())
	<-done
	if err == nil {
		t.Fatal("the statement succeeded")
	}
	return addr, fmt.Errorf("read member: %w", err)
}

// connectError opens a connection the way the pool opens a new one and
// returns the driver's error, wrapped the way the operator commands wrap a
// read.
func connectError(t *testing.T, addr string) error {
	t.Helper()
	clearPGEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := pgconn.Connect(ctx, "postgres://fvpn_role_TESTONLY:TEST-ONLY-password@"+addr+"/fvpn_db_TESTONLY?sslmode=disable")
	if err == nil {
		_ = conn.Close(context.Background())
		t.Fatal("the connection opened")
	}
	return fmt.Errorf("read member: %w", err)
}

const unsure = "the change may or may not be kept"

// TestSEC02_StatementWordsNeverRepeatTheDriversText proves a statement that
// failed in the driver is said in words that leave out the driver's text,
// which names the database's address, role and database together, and that
// Advise tells a failure that may have reached the server from one that
// changed nothing.
func TestSEC02_StatementWordsNeverRepeatTheDriversText(t *testing.T) {
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	nobody := closed.Addr().String()
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	refusing, refused := fakePostgres(t, func(_ net.Conn, backend *pgproto3.Backend) {
		if _, err := backend.ReceiveStartupMessage(); err != nil {
			return
		}
		backend.Send(&pgproto3.ErrorResponse{Severity: "FATAL", SeverityUnlocalized: "FATAL", Code: "28P01", Message: "password authentication failed"})
		_ = backend.Flush()
	})
	// This server starts its answer, then closes the connection.
	lostAddr, lostErr := statementError(t, 5*time.Second, func(backend *pgproto3.Backend) {
		backend.Send(&pgproto3.RowDescription{Fields: []pgproto3.FieldDescription{{Name: []byte("one"), DataTypeOID: 23, DataTypeSize: 4, TypeModifier: -1}}})
		_ = backend.Flush()
	})
	// This one answers after the client has given up.
	slowAddr, slowErr := statementError(t, 300*time.Millisecond, func(*pgproto3.Backend) { time.Sleep(time.Second) })
	serverAddr, serverErr := statementError(t, 5*time.Second, func(backend *pgproto3.Backend) {
		backend.Send(&pgproto3.ErrorResponse{Severity: "ERROR", SeverityUnlocalized: "ERROR", Code: "42501",
			Message: "permission denied for table members", Detail: "Failing row contains (member@example.com)"})
		backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
		_ = backend.Flush()
	})
	refusedErr := connectError(t, refusing)
	<-refused
	for _, tc := range []struct {
		name, addr string
		err        error
		want       string
		// advised is Advise's text with unsure given; "" when Advise keeps
		// the error as it is.
		advised string
	}{
		{"connection lost", lostAddr, lostErr,
			"read member: the connection to the database was lost before it answered",
			"read member: the connection to the database was lost before it answered; " + unsure},
		{"no answer in time", slowAddr, slowErr,
			"read member: the command's time ran out before the database answered",
			"read member: the command's time ran out before the database answered; " + unsure},
		{"nothing listens", nobody, connectError(t, nobody),
			"read member: a new connection to the database could not be opened: nothing accepts connections at the database address",
			"read member: a new connection to the database could not be opened: nothing accepts connections at the database address; nothing was changed, so the command can be run again"},
		{"refused at startup", refusing, refusedErr,
			"read member: a new connection to the database could not be opened: the database server refused the connection: password authentication failed (SQLSTATE 28P01)",
			"read member: a new connection to the database could not be opened: the database server refused the connection: password authentication failed (SQLSTATE 28P01); nothing was changed, so the command can be run again"},
		{"refused statement", serverAddr, serverErr,
			"read member: the database refused it: permission denied for table members (SQLSTATE 42501); the database role lacks that privilege; this command runs as fvpn_control, so check that the URL in database_url_file names that role, then run fvpn-migrate grants from this release",
			""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := StatementWordsIn(tc.err.Error(), tc.err, "fvpn_control")
			if got != tc.want {
				t.Fatalf("words = %q\nwant    %q\n(driver text %q)", got, tc.want, tc.err)
			}
			_, port, _ := net.SplitHostPort(tc.addr)
			for _, secret := range []string{tc.addr, ":" + port, "127.0.0.1", "fvpn_role_TESTONLY", "fvpn_db_TESTONLY", "TEST-ONLY-password", "member@example.com", "user="} {
				if strings.Contains(got, secret) {
					t.Fatalf("words %q repeat %q", got, secret)
				}
			}
			advised := Advise(tc.err, unsure)
			if tc.advised == "" {
				if advised != tc.err {
					t.Fatalf("Advise changed %q to %q", tc.err, advised)
				}
				return
			}
			if !errors.Is(advised, tc.err) {
				t.Fatalf("Advise lost the error it wraps: %v", advised)
			}
			if got := StatementWordsIn(advised.Error(), advised, "fvpn_control"); got != tc.advised {
				t.Fatalf("advised words = %q\nwant            %q", got, tc.advised)
			}
		})
	}
}

// TestSEC02_StatementWordsLeaveOutTheServersDetail proves only the message
// and SQLSTATE of a refusal are said: the detail and hint fields can quote
// row values.
func TestSEC02_StatementWordsLeaveOutTheServersDetail(t *testing.T) {
	server := &pgconn.PgError{Severity: "ERROR", Code: "23514", Message: "new row violates check constraint \"members_email_check\"",
		Detail: "Failing row contains (member@example.com)", Hint: "TEST-ONLY hint", Where: "TEST-ONLY where"}
	err := fmt.Errorf("close member: %w", server)
	want := `close member: the database refused it: new row violates check constraint "members_email_check" (SQLSTATE 23514)`
	if got := StatementWordsIn(err.Error(), err, "fvpn_control"); got != want {
		t.Fatalf("words = %q, want %q", got, want)
	}
}

// Test17_1_StatementWordsSayWhatEachRefusalMeans proves each SQLSTATE an
// operator command can meet is followed by what it means for the operator,
// and that the text around the refusal is kept.
func Test17_1_StatementWordsSayWhatEachRefusalMeans(t *testing.T) {
	const schema = "the database lacks a table, column or function this release uses; check that the URL in database_url_file names the Freedom VPN database, then run fvpn-migrate status from this release"
	for _, tc := range []struct {
		code, role, want string
	}{
		{"42501", "fvpn_control", "the database role lacks that privilege; this command runs as fvpn_control, so check that the URL in database_url_file names that role, then run fvpn-migrate grants from this release"},
		{"42501", "fvpn_worker", "the database role lacks that privilege; this command runs as fvpn_worker, so check that the URL in database_url_file names that role, then run fvpn-migrate grants from this release"},
		{"42P01", "fvpn_control", schema},
		{"42703", "fvpn_control", schema},
		{"42883", "fvpn_control", schema},
		{"25006", "fvpn_control", "the URL in database_url_file names a server that takes no changes, such as a standby; point it at the primary"},
		{"57014", "fvpn_control", "the session's statement_timeout or an administrator stopped the statement"},
		{"55P03", "fvpn_control", "it waited the session's lock_timeout for a lock that another session holds"},
		{"40001", "fvpn_control", "it collided with other sessions' changes"},
		{"40P01", "fvpn_control", "it collided with other sessions' changes"},
		{"57P01", "fvpn_control", "the database server ended the session, for example while it shut down or restarted"},
		{"57P03", "fvpn_control", "the database server ended the session, for example while it shut down or restarted"},
		{"23505", "fvpn_control", ""},
		{"57000", "fvpn_control", ""},
	} {
		server := &pgconn.PgError{Severity: "ERROR", Code: tc.code, Message: "TEST-ONLY message"}
		err := fmt.Errorf("fup: insert override: %w", server)
		text := err.Error() + "; run list for the member"
		want := "fup: insert override: the database refused it: TEST-ONLY message (SQLSTATE " + tc.code + ")"
		if tc.want != "" {
			want += "; " + tc.want
		}
		want += "; run list for the member"
		if got := StatementWordsIn(text, err, tc.role); got != want {
			t.Errorf("%s as %s:\n got %q\nwant %q", tc.code, tc.role, got, want)
		}
	}
}

// Test17_1_StatementWordsLeaveOtherErrorsAlone proves an error that holds no
// database failure, or whose text does not hold the failure's own text, is
// printed as it is.
func Test17_1_StatementWordsLeaveOtherErrorsAlone(t *testing.T) {
	unique := MapError(&pgconn.PgError{Severity: "ERROR", Code: "23505", Message: "duplicate key value violates unique constraint", ConstraintName: "members_email_key"})
	for _, err := range []error{
		errors.New("member 5 not found"),
		fmt.Errorf("fup: read policy: %w", errors.New("no rows in result set")),
		unique,
	} {
		if got := StatementWordsIn(err.Error(), err, "fvpn_control"); got != err.Error() {
			t.Errorf("words for %q = %q, want the text as it is", err, got)
		}
		if got := Advise(err, unsure); got != err {
			t.Errorf("Advise(%q) = %q, want the error as it is", err, got)
		}
		if Unsure(err) {
			t.Errorf("Unsure(%q) is true", err)
		}
		// The unique violation is the server's own refusal, kept inside the
		// error MapError made of it; the others carry no database failure.
		if Failed(err) != (err == unique) {
			t.Errorf("Failed(%q) = %v", err, !(err == unique))
		}
	}
	if got := StatementWordsIn("kept", nil, "fvpn_control"); got != "kept" {
		t.Errorf("words for nil = %q", got)
	}
	if got := StatementWordsIn("read member: ", fmt.Errorf("read member: %w", untold{}), "fvpn_control"); got != "read member: " {
		t.Errorf("words for a failure with no text = %q, want the text as it is", got)
	}
	if Advise(nil, unsure) != nil {
		t.Error("Advise(nil) is not nil")
	}
	if Unsure(nil) {
		t.Error("Unsure(nil) is true")
	}
	if Failed(nil) {
		t.Error("Failed(nil) is true")
	}
}

// untold is a driver failure whose text is empty.
type untold struct{}

func (untold) Error() string     { return "" }
func (untold) SafeToRetry() bool { return false }

// safe is an error of the driver's own kind, which says whether the call
// never reached the server.
type safe struct{ never bool }

func (e safe) Error() string     { return "TEST-ONLY driver failure at 192.0.2.10:5432" }
func (e safe) SafeToRetry() bool { return e.never }

// Test17_1_AdviseSaysWhatTheOperatorCanDoNext proves a failure that may have
// reached the server gets the caller's words on how to tell whether the
// change was kept, and a failure that changed nothing says the command can
// run again.
func Test17_1_AdviseSaysWhatTheOperatorCanDoNext(t *testing.T) {
	const again = "; nothing was changed, so the command can be run again"
	refused := func(code string) error {
		return &pgconn.PgError{Severity: "ERROR", Code: code, Message: "TEST-ONLY message"}
	}
	reset := &net.OpError{Op: "read", Net: "tcp", Source: &net.TCPAddr{IP: net.IPv4(192, 0, 2, 11), Port: 40000},
		Addr: &net.TCPAddr{IP: net.IPv4(192, 0, 2, 10), Port: 5432}, Err: syscall.ECONNRESET}
	for _, tc := range []struct {
		name string
		err  error
		// lost is a failure after which the change may or may not be kept;
		// passing one changed nothing and can run again; neither is kept as
		// it is.
		lost, passing bool
	}{
		{"connection reset", reset, true, false},
		{"unexpected end", io.ErrUnexpectedEOF, true, false},
		{"end of stream", io.EOF, true, false},
		{"closed connection", pgconn.ErrConnClosed, true, false},
		{"time ran out", context.DeadlineExceeded, true, false},
		{"stopped", context.Canceled, true, false},
		{"driver call that was sent", safe{never: false}, true, false},
		{"driver call never sent", safe{never: true}, false, true},
		{"session ended", refused("57P01"), true, false},
		{"server shutting down", refused("57P02"), true, false},
		{"statement timeout", refused("57014"), false, true},
		{"lock timeout", refused("55P03"), false, true},
		{"serialization failure", refused("40001"), false, true},
		{"deadlock", refused("40P01"), false, true},
		{"privilege", refused("42501"), false, false},
		{"read only", refused("25006"), false, false},
	} {
		err := fmt.Errorf("read member: %w", tc.err)
		withUnsure, without := Advise(err, unsure), Advise(err, "")
		switch {
		case tc.lost:
			if withUnsure.Error() != err.Error()+"; "+unsure || without.Error() != err.Error()+again {
				t.Errorf("%s: Advise = %q and %q, want the unsure words, then that nothing was changed", tc.name, withUnsure, without)
			}
		case tc.passing:
			if withUnsure.Error() != err.Error()+again || without.Error() != err.Error()+again {
				t.Errorf("%s: Advise = %q and %q, want that nothing was changed", tc.name, withUnsure, without)
			}
		default:
			if withUnsure != err || without != err {
				t.Errorf("%s: Advise = %q and %q, want the error as it is", tc.name, withUnsure, without)
			}
		}
		if !errors.Is(withUnsure, tc.err) || !errors.Is(without, tc.err) {
			t.Errorf("%s: Advise lost the error it wraps", tc.name)
		}
		if Unsure(err) != tc.lost {
			t.Errorf("%s: Unsure = %v, want %v", tc.name, !tc.lost, tc.lost)
		}
		if !Failed(err) || !Failed(withUnsure) || !Failed(without) {
			t.Errorf("%s: Failed is false for a failure the database or the driver made", tc.name)
		}
	}
}

// Test17_1_StatementWordsFindTheFailureAnywhereInTheChain proves a failure
// inside joined errors is put into words, and that a network time-out, a
// context deadline and a stopped command each say so.
func Test17_1_StatementWordsFindTheFailureAnywhereInTheChain(t *testing.T) {
	err := errors.Join(errors.New("override 5 is recorded"), fmt.Errorf("recompute: %w", safe{never: false}))
	want := "override 5 is recorded\nrecompute: the connection to the database was lost before it answered"
	if got := StatementWordsIn(err.Error(), err, "fvpn_control"); got != want {
		t.Fatalf("words = %q, want %q", got, want)
	}
	timeout := fmt.Errorf("read member: %w", &net.OpError{Op: "read", Net: "tcp", Err: timeoutErr{}})
	if got := StatementWordsIn(timeout.Error(), timeout, "fvpn_control"); got != "read member: the command's time ran out before the database answered" {
		t.Fatalf("network time-out words = %q", got)
	}
	deadline := fmt.Errorf("read member: %w", context.DeadlineExceeded)
	if got := StatementWordsIn(deadline.Error(), deadline, "fvpn_control"); got != "read member: the command's time ran out before the database answered" {
		t.Fatalf("deadline words = %q", got)
	}
	stopped := fmt.Errorf("read member: %w", context.Canceled)
	if got := StatementWordsIn(stopped.Error(), stopped, "fvpn_control"); got != "read member: the command was stopped before the database answered" {
		t.Fatalf("stopped words = %q", got)
	}
}

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }
