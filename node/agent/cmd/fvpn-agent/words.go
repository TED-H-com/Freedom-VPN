package main

// Words for what stops fvpn-agent before it does any work: an enrollment
// token it cannot read, a configuration it cannot use and a file or setting
// the agent could not start with (§6.1, §17.1). Each line names the file and
// the setting and says what is wrong with it. None repeats the token, and
// none prints a library's error text.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"reflect"
	"strings"
	"syscall"

	"github.com/TED-H-com/Freedom-VPN/node/agent"
	"github.com/TED-H-com/Freedom-VPN/node/internal/agentstore"
)

// hostReserveLine is the fixed configuration error for a missing
// host_reserve_bps. It exits 64 and installers match it.
const hostReserveLine = "fvpn-agent: configuration error: host_reserve_bps is required and must be greater than zero"

// configError is an agent.json that LoadConfig refused.
type configError struct {
	path string
	err  error
}

func (e *configError) Error() string { return e.err.Error() }

func (e *configError) Unwrap() error { return e.err }

// openFailed says why the agent did not open and returns the exit code: 64
// for a missing host_reserve_bps, 1 for everything else.
func openFailed(w io.Writer, err error) int {
	if agent.ExitStatus(err) == agent.ExitUsage {
		fmt.Fprintln(w, hostReserveLine)
		return agent.ExitUsage
	}
	var ce *configError
	if errors.As(err, &ce) {
		fmt.Fprintf(w, "fvpn-agent: cannot use the configuration at %s: %s.\n", ce.path, configWords(ce.err))
		return 1
	}
	fmt.Fprintf(w, "fvpn-agent: %s.\n", startWords(err))
	return 1
}

// configFailed is openFailed for a command that only loads the configuration.
func configFailed(w io.Writer, path string, err error) int {
	return openFailed(w, &configError{path: path, err: err})
}

// readWords says why a file could not be read.
func readWords(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "there is no file there"
	case errors.Is(err, fs.ErrPermission):
		return "this user may not read it"
	case errors.Is(err, syscall.EISDIR):
		return "it is a directory, not a file"
	case errors.Is(err, syscall.ENOTDIR):
		return "part of its path is a file, not a directory"
	}
	return "it cannot be read"
}

// isRead is an error from opening or reading a file, as opposed to one about
// what the file holds.
func isRead(err error) bool {
	var pe *fs.PathError
	return errors.As(err, &pe)
}

// configWords says why LoadConfig refused agent.json.
func configWords(err error) string {
	var syntax *json.SyntaxError
	var typ *json.UnmarshalTypeError
	switch {
	case isRead(err):
		return readWords(err)
	case errors.Is(err, io.EOF):
		return "it is empty"
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "it ends before its JSON object does"
	case errors.As(err, &syntax):
		return fmt.Sprintf("it is not valid JSON (at byte %d)", syntax.Offset)
	case errors.As(err, &typ):
		if typ.Field == "" {
			return "it must hold one JSON object"
		}
		return fmt.Sprintf("%s must be %s, not %s", typ.Field, kindWords(typ.Type), valueWords(typ.Value))
	}
	msg := err.Error()
	if i := strings.Index(msg, "unknown field "); i >= 0 {
		return fmt.Sprintf("it names a setting this agent does not know (%s)", msg[i+len("unknown field "):])
	}
	return trimAgent(msg)
}

// kindWords names the kind of JSON value a setting takes.
func kindWords(t reflect.Type) string {
	if t == nil {
		return "another kind of value"
	}
	switch t.Kind() {
	case reflect.String:
		return "text in quotes"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return "a whole number"
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "a whole number of 0 or more"
	case reflect.Float32, reflect.Float64:
		return "a number"
	case reflect.Bool:
		return "true or false"
	case reflect.Slice, reflect.Array:
		return "a list"
	case reflect.Struct, reflect.Map:
		return "an object"
	}
	return "another kind of value"
}

// valueWords names the JSON value agent.json holds instead.
func valueWords(v string) string {
	switch {
	case v == "string":
		return "text"
	case v == "number":
		return "a number"
	case strings.HasPrefix(v, "number "):
		return strings.TrimPrefix(v, "number ")
	case v == "bool":
		return "true or false"
	case v == "array":
		return "a list"
	case v == "object":
		return "an object"
	}
	return "another kind of value"
}

// trimAgent drops the package prefixes from an agent error that is already a
// sentence.
func trimAgent(msg string) string {
	msg = strings.TrimPrefix(msg, "agent: config: ")
	return strings.TrimPrefix(msg, "agent: ")
}

// tokenWords says why the enrollment token could not be read. The token is
// never printed.
func tokenWords(path string, err error) string {
	from := "from " + path
	if path == "-" {
		from = "from standard input"
	}
	var why string
	switch {
	case errors.Is(err, agent.ErrTokenEmpty):
		why = "it is empty"
	case errors.Is(err, agent.ErrTokenLines):
		why = "it holds more than one line; the enrollment code is one line"
	case path != "-" && isRead(err):
		why = readWords(err)
	default:
		why = "it cannot be read"
	}
	return fmt.Sprintf("fvpn-agent: cannot read the enrollment code %s: %s. Nothing was sent to control.", from, why)
}

// neutralizeWords says that enrollment worked but the token file is still
// on the node.
func neutralizeWords(path string, err error) string {
	why := "it could not be overwritten and removed"
	if errors.Is(err, fs.ErrPermission) {
		why = "this user may not overwrite or remove it"
	}
	return fmt.Sprintf("fvpn-agent: enrolled, but the enrollment code file at %s is still there: %s. Delete it so the code does not stay on the node.", path, why)
}

// startWords says which file or setting the agent could not start with.
func startWords(err error) string {
	var se *agent.StartError
	if !errors.As(err, &se) {
		return "cannot start: " + trimAgent(err.Error())
	}
	switch se.Step {
	case agent.StartBootID:
		if isRead(se.Err) {
			return fmt.Sprintf("cannot read this boot's id from %s: %s", se.Path, readWords(se.Err))
		}
		return fmt.Sprintf("the boot id at %s is not a UUID", se.Path)
	case agent.StartTrustBundle:
		if isRead(se.Err) {
			return fmt.Sprintf("cannot read the node trust bundle at %s (trust_bundle): %s", se.Path, readWords(se.Err))
		}
		return fmt.Sprintf("the file at %s (trust_bundle) is not a node trust bundle this agent can read", se.Path)
	case agent.StartDatabase:
		var newer *agentstore.SchemaNewerError
		switch {
		case errors.As(se.Err, &newer):
			return fmt.Sprintf("the agent database at %s was written by a newer agent release, so this release will not open it", se.Path)
		case errors.Is(se.Err, fs.ErrPermission):
			return fmt.Sprintf("cannot open the agent database at %s: this user may not open it or create files in its directory", se.Path)
		}
		return fmt.Sprintf("cannot open or prepare the agent database at %s", se.Path)
	case agent.StartServerCA:
		if errors.Is(se.Err, agent.ErrServerCAEmpty) {
			return fmt.Sprintf("the file at %s (server_ca_file) holds no PEM certificate", se.Path)
		}
		return fmt.Sprintf("cannot read the control server's CA at %s (server_ca_file): %s", se.Path, readWords(se.Err))
	case agent.StartControlURL:
		return "control_url is not an absolute https or http address"
	case agent.StartIdentity:
		return fmt.Sprintf("cannot read this node's identity from the agent database at %s", se.Path)
	case agent.StartRelease:
		return fmt.Sprintf("will not start: this program is not the release that %s and the updater's journal name as current. `fvpn-updater status -text` says which release the journal records", se.Path)
	}
	return "cannot start: " + trimAgent(se.Error())
}

// databaseWords says why fvpn-agent status could not read the agent database.
func databaseWords(err error) string {
	var newer *agentstore.SchemaNewerError
	switch {
	case errors.As(err, &newer):
		return "it was written by a newer agent release, so this release will not read it"
	case errors.Is(err, fs.ErrPermission):
		return "this user may not read it"
	}
	return "it is not an agent database this release can read"
}
