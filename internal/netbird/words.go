package netbird

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/secretfile"
)

// Problem says in words why Token refuses the file, or returns nil when Token
// would read a token from it. It applies Token's rules in Token's order, so a
// start check can say what to fix where Token only answers unauthorized. Like
// Token, it names neither the path nor anything the file holds.
func (p TokenFile) Problem() error {
	_, err := p.read()
	return err
}

func (p TokenFile) read() (string, error) {
	b, err := secretfile.Read(string(p), 8192, 0077)
	if err != nil {
		var mode *secretfile.ModeError
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return "", errors.New("the file does not exist")
		case errors.Is(err, fs.ErrPermission):
			return "", errors.New("this account may not read the file")
		case errors.Is(err, secretfile.ErrNotRegular), errors.Is(err, syscall.EISDIR):
			return "", errors.New("it is not a regular file")
		case errors.As(err, &mode):
			return "", fmt.Errorf("its group or other users have access (mode %04o); give it mode 0600, so only its owner can read it", mode.Mode)
		case errors.Is(err, secretfile.ErrTooLarge):
			return "", errors.New("it is larger than 8192 bytes, so it does not hold one token")
		case errors.Is(err, secretfile.ErrRead):
			return "", errors.New("the file cannot be read")
		}
		return "", errors.New("the file cannot be opened")
	}
	defer clear(b)
	token := strings.TrimSpace(string(b))
	if token == "" {
		return "", errors.New("it is empty")
	}
	if strings.ContainsAny(token, "\r\n") {
		return "", errors.New("it holds more than one line; keep only the token")
	}
	return token, nil
}

// Words returns err's text for the last line an operator command prints, with
// each NetBird failure in it said in words: what NetBird answered and which
// setting to look at. Each failure keeps its category and HTTP status in
// brackets. Like Error, the words name settings, never their values, and
// carry nothing NetBird sent.
func Words(err error) string {
	text := err.Error()
	for _, e := range failures(err) {
		text = strings.ReplaceAll(text, e.Error(), e.words())
	}
	return text
}

// failures lists every *Error in err's tree, so a joined error has each of its
// failures said in words.
func failures(err error) []*Error {
	var out []*Error
	var walk func(error)
	walk = func(err error) {
		switch x := err.(type) {
		case *Error:
			out = append(out, x)
		case interface{ Unwrap() []error }:
			for _, e := range x.Unwrap() {
				walk(e)
			}
		case interface{ Unwrap() error }:
			walk(x.Unwrap())
		}
	}
	walk(err)
	return out
}

func (e *Error) words() string {
	var s string
	switch e.Kind {
	case Unauthorized:
		switch e.Status {
		case 0:
			s = "the NetBird token in netbird_token_file could not be read"
		case 403:
			s = "NetBird accepted the token in netbird_token_file but refused the request; the service user the token belongs to needs the admin role"
		default:
			s = "NetBird did not accept the token in netbird_token_file; it may have expired or been deleted, so create a new access token for the service user and write it to that file"
		}
	case Unavailable:
		s = "no answer came from the NetBird management server at netbird_url; check that the address is right, that this host can reach it over HTTPS and that it trusts the server's certificate"
	case Upstream:
		s = "the NetBird management server answered with an error of its own; its log says why"
	case RateLimited:
		wait := "a minute"
		if n := int64((e.RetryAfter + time.Second - 1) / time.Second); n == 1 {
			wait = "1 second"
		} else if n > 1 {
			wait = strconv.FormatInt(n, 10) + " seconds"
		}
		s = "NetBird asked for fewer requests; wait " + wait + " and run the command again"
	case NotFound:
		s = "NetBird does not have something the command asked for; it may have been removed in NetBird"
	case Conflict:
		s = "NetBird refused the change because what it holds now conflicts with it"
	case Invalid:
		if e.Status == 0 {
			s = "netbird_url and netbird_deployment cannot be used to make a request"
		} else {
			s = "NetBird refused the request as not valid, which can happen when its version differs from the one in docs/netbird/VERSIONS.md"
		}
	case Unconfirmed:
		s = "NetBird answered, but its answer could not be read, so the result is not known"
	default:
		return e.Error()
	}
	tag := string(e.Kind)
	if e.Status != 0 {
		tag += ", HTTP " + strconv.Itoa(e.Status)
	}
	return s + " (" + tag + ")"
}

// OutOfTime returns err, or an error that says in words that the command's
// time ran out, or that the command was stopped, before what answered, when
// err is the context's own error as it is. The client returns the command's
// context error as it is, which an operator command could otherwise take for
// a database call that ran out of time; errors.Is still finds it. what names
// everything the call waited on, such as "NetBird or the database" for a
// change made under the adapter lock.
func OutOfTime(err error, what string) error {
	if err == context.DeadlineExceeded || err == context.Canceled {
		return timeError{err: err, what: what}
	}
	return err
}

// timeError is the context's own error, said in words by OutOfTime. It does
// not unwrap, so a search for a database failure in the error chain does not
// find the context's error; Is matches it instead.
type timeError struct {
	err  error
	what string
}

func (e timeError) Error() string {
	if e.err == context.Canceled {
		return "the command was stopped before " + e.what + " answered"
	}
	return "the command's time ran out before " + e.what + " answered"
}

func (e timeError) Is(target error) bool { return target == e.err }
