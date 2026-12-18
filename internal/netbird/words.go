package netbird

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"time"
)

// Problem says in words why Token refuses the file, or returns nil when Token
// would read a token from it. It applies Token's rules in Token's order, so a
// start check can say what to fix where Token only answers unauthorized. Like
// Token, it names neither the path nor anything the file holds.
func (p TokenFile) Problem() error {
	f, err := os.Open(string(p))
	if err != nil {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return errors.New("the file does not exist")
		case errors.Is(err, fs.ErrPermission):
			return errors.New("this account may not read the file")
		}
		return errors.New("the file cannot be opened")
	}
	defer f.Close()
	s, err := f.Stat()
	if err != nil {
		return errors.New("the file cannot be opened")
	}
	if !s.Mode().IsRegular() {
		return errors.New("it is not a regular file")
	}
	if perm := s.Mode().Perm(); perm&0077 != 0 {
		return fmt.Errorf("its group or other users have access (mode %04o); give it mode 0600, so only its owner can read it", perm)
	}
	b, err := io.ReadAll(io.LimitReader(f, 8193))
	if err != nil {
		return errors.New("the file cannot be read")
	}
	if len(b) > 8192 {
		return errors.New("it is larger than 8192 bytes, so it does not hold one token")
	}
	token := strings.TrimSpace(string(b))
	if token == "" {
		return errors.New("it is empty")
	}
	if strings.ContainsAny(token, "\r\n") {
		return errors.New("it holds more than one line; keep only the token")
	}
	return nil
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
