package db

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// StatementWordsIn rewrites, inside text, the database failure that err
// carries, so an operator command that read its database URL from
// database_url_file and runs as role says why a statement failed without
// printing what it must not. text is err's own text, perhaps with other parts
// already put into words.
//
// A refusal from the database server becomes "the database refused it:
// MESSAGE (SQLSTATE CODE)", with what the code means for the operator after
// it, and never the server's detail, which can quote row values. A broken
// connection, a call that ran out of time and a new connection that could not
// be opened become words of their own, never the driver's text, which can
// name the database's address, host name, role and database name together.
// When err carries none of these, or the failure's own text is empty, text is
// returned as it is.
func StatementWordsIn(text string, err error, role string) string {
	f, ok := failure(err)
	if !ok || f.Error() == "" {
		return text
	}
	return strings.ReplaceAll(text, f.Error(), failureWords(f, role))
}

// Advise adds to a failed database call's error what an operator command can
// do next. When the connection broke or the call ran out of time after the
// statement may have reached the server, a change it made may or may not be
// kept, and unsure says how to tell; unsure is empty for a call that changes
// nothing. After such a break in a call that changes nothing, after a new
// connection could not be opened, and after the server refused the call over
// its time limit, a lock or a conflict with another session, nothing was
// changed and the command can simply run again. Any other error, nil
// included, is returned as it is.
func Advise(err error, unsure string) error {
	f, ok := failure(err)
	switch {
	case !ok:
		return err
	case unsure != "" && lost(f):
		return fmt.Errorf("%w; %s", err, unsure)
	case lost(f) || passing(f):
		return fmt.Errorf("%w; nothing was changed, so the command can be run again", err)
	}
	return err
}

// Unsure reports whether err carries a database failure after which a change
// the call made may or may not be kept: the connection broke or the call ran
// out of time after the statement may have reached the server, or the server
// ended the session. It is the case Advise gives the caller's own words for,
// for a command that must say something other than that the command can run
// again, such as a change it already made elsewhere.
func Unsure(err error) bool {
	f, ok := failure(err)
	return ok && lost(f)
}

// Failed reports whether err carries a failure that the database server or
// the driver made, such as a refusal, a broken connection or a call that ran
// out of time. A command that may have made changes elsewhere before such a
// failure uses it to say what stays changed.
func Failed(err error) bool {
	_, ok := failure(err)
	return ok
}

// failure is the error inside err that the database server or the driver
// made: the first one met walking err's chain from the outside in. Taking the
// outermost one keeps a connection error, whose text names the address, from
// being left around the server's refusal it wraps.
func failure(err error) (error, bool) {
	for e := range chain(err) {
		switch e.(type) {
		case *pgconn.ConnectError, *pgconn.PgError, net.Error, interface{ SafeToRetry() bool }:
			// net.Error takes in context.DeadlineExceeded too. The last is an
			// error of the driver's own, which says whether the call can be
			// retried because it never reached the server.
			return e, true
		}
		switch e {
		case io.EOF, io.ErrUnexpectedEOF, pgconn.ErrConnClosed, context.Canceled:
			return e, true
		}
	}
	return nil, false
}

// chain yields err and every error it wraps, outermost first.
func chain(err error) func(func(error) bool) {
	return func(yield func(error) bool) {
		var walk func(error) bool
		walk = func(e error) bool {
			if e == nil {
				return true
			}
			if !yield(e) {
				return false
			}
			switch w := e.(type) {
			case interface{ Unwrap() []error }:
				for _, inner := range w.Unwrap() {
					if !walk(inner) {
						return false
					}
				}
			case interface{ Unwrap() error }:
				return walk(w.Unwrap())
			}
			return true
		}
		walk(err)
	}
}

// lost reports a failure after which a change the call made may or may not be
// kept: the server ended the session, or the connection broke or ran out of
// time after the statement may have been sent.
func lost(f error) bool {
	switch f := f.(type) {
	case *pgconn.ConnectError:
		return false
	case *pgconn.PgError:
		return strings.HasPrefix(f.Code, "57P")
	}
	return !pgconn.SafeToRetry(f)
}

// passing reports a failure that changed nothing and that a second run can get
// past: a new connection that could not be opened, a call the driver never
// sent, or a refusal over a time limit, a lock or a conflict.
func passing(f error) bool {
	switch f := f.(type) {
	case *pgconn.ConnectError:
		return true
	case *pgconn.PgError:
		switch f.Code {
		case "57014", "55P03", "40001", "40P01":
			return true
		}
		return false
	}
	return pgconn.SafeToRetry(f)
}

// failureWords says what f was, for StatementWordsIn.
func failureWords(f error, role string) string {
	switch f := f.(type) {
	case *pgconn.ConnectError:
		s := "a new connection to the database could not be opened"
		if reason := connectReason(f, DefaultConnectTimeout).Error(); reason != "database connection failed" {
			s += ": " + reason
		}
		return s
	case *pgconn.PgError:
		s := fmt.Sprintf("the database refused it: %s (SQLSTATE %s)", f.Message, f.Code)
		if hint := statementHint(f.Code, role); hint != "" {
			s += "; " + hint
		}
		return s
	}
	// context.DeadlineExceeded is a net.Error whose Timeout is true.
	var network net.Error
	switch {
	case errors.As(f, &network) && network.Timeout():
		return "the command's time ran out before the database answered"
	case errors.Is(f, context.Canceled):
		return "the command was stopped before the database answered"
	}
	return "the connection to the database was lost before it answered"
}

// statementHint says what a SQLSTATE means for an operator command that runs
// as role, or is empty.
func statementHint(code, role string) string {
	switch {
	case code == "42501": // insufficient_privilege
		return fmt.Sprintf("the database role lacks that privilege; this command runs as %s, so check that the URL in database_url_file names that role, then run fvpn-migrate grants from this release", role)
	case code == "42P01", code == "42703", code == "42883": // undefined_table, undefined_column, undefined_function
		return "the database lacks a table, column or function this release uses; check that the URL in database_url_file names the Freedom VPN database, then run fvpn-migrate status from this release"
	case code == "25006": // read_only_sql_transaction
		return "the URL in database_url_file names a server that takes no changes, such as a standby; point it at the primary"
	case code == "57014": // query_canceled
		return "the session's statement_timeout or an administrator stopped the statement"
	case code == "55P03": // lock_not_available
		return "it waited the session's lock_timeout for a lock that another session holds"
	case code == "40001", code == "40P01": // serialization_failure, deadlock_detected
		return "it collided with other sessions' changes"
	case strings.HasPrefix(code, "57P"): // operator_intervention: shutdown or restart
		return "the database server ended the session, for example while it shut down or restarted"
	}
	return ""
}
