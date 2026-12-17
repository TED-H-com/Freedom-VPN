package main

// Words for what stops fvpn-updater before it does any work: a configuration
// it cannot use, a file a setting names that it cannot read, and an update
// journal that status cannot read (§13.4, §17.1). Each line names the file and
// the setting and says what is wrong with it. None prints a value from the
// configuration (SEC02) or a library's error text. Errors from an update
// itself keep their "updater: CODE: detail" line, which tests, the agent and
// recorded evidence read.

import (
	"context"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"reflect"
	"regexp"
	"strings"
	"syscall"

	"github.com/TED-H-com/Freedom-VPN/node/internal/updatejournal"
	"github.com/TED-H-com/Freedom-VPN/node/updater"
)

// configFailed says why the configuration at path cannot be used.
func configFailed(w io.Writer, path string, err error) {
	fmt.Fprintf(w, "fvpn-updater: cannot use the configuration at %s: %s.\n", path, configWords(err))
}

// engineFailed says why the updater could not be built from a configuration
// that loaded: a file a setting names, or a value that is checked only now.
func engineFailed(w io.Writer, path string, cfg updater.Config, err error) {
	var se *updater.SettingError
	if !errors.As(err, &se) {
		fmt.Fprintf(w, "fvpn-updater: cannot start: %s.\n", trimUpdater(err.Error()))
		return
	}
	if se.Path == "" {
		configFailed(w, path, err)
		return
	}
	what := map[string]string{
		"release_trust": "the release trust bundle",
		"desired_trust": "the desired-state trust bundle",
		"mtls_cert":     "the client certificate",
		"mtls_key":      "the client key",
		"mtls_ca":       "the control server's CA",
	}[se.Setting]
	if what == "" {
		what = "the file"
	}
	if isRead(err) {
		fmt.Fprintf(w, "fvpn-updater: cannot read %s at %s (%s): %s.\n", what, se.Path, se.Setting, readWords(err))
		return
	}
	switch se.Setting {
	case "release_trust", "desired_trust":
		fmt.Fprintf(w, "fvpn-updater: the file at %s (%s) is not a node trust bundle this updater can read.\n", se.Path, se.Setting)
	case "mtls_cert", "mtls_key":
		fmt.Fprintf(w, "fvpn-updater: the files at %s (mtls_cert) and %s (mtls_key) are not a PEM certificate and its matching private key.\n", cfg.MTLSCert, cfg.MTLSKey)
	case "mtls_ca":
		fmt.Fprintf(w, "fvpn-updater: the file at %s (mtls_ca) holds no PEM certificate.\n", se.Path)
	default:
		fmt.Fprintf(w, "fvpn-updater: the file at %s (%s) cannot be used.\n", se.Path, se.Setting)
	}
}

// journalFailed says why status could not read the update journal at path.
func journalFailed(w io.Writer, path string, err error) {
	fmt.Fprintf(w, "fvpn-updater: cannot read the update journal at %s: %s.\n", path, journalWords(path, err))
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

// settingName is the shape of a setting name. A name of any other shape is
// not repeated, since it may be a value typed in the wrong place.
var settingName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// configWords says why the configuration could not be used.
func configWords(err error) string {
	var jsonErr *updater.ConfigJSONError
	var notSet *updater.NotSetError
	var opErr *updater.OpError
	switch {
	case isRead(err):
		return readWords(err)
	case errors.As(err, &jsonErr):
		return jsonWords(jsonErr.Err)
	case errors.As(err, &notSet):
		return trimUpdater(notSet.Error())
	case errors.Is(err, updater.ErrBootIDRequired):
		return "this boot's id cannot be read from the kernel and boot_id is not set"
	case errors.Is(err, updater.ErrProbePeer):
		return probeWords(updater.ProbeRefusalReason(err))
	case errors.Is(err, updater.ErrMeterWait):
		return "meter_checkpoint_wait_ms must be a whole number from 0 to 300000"
	case errors.Is(err, updater.ErrAllowedOrigin):
		return "each allowed_artifact_origins entry must be scheme://host or scheme://host:port, with nothing after it"
	case errors.Is(err, updater.ErrMTLSPair):
		return "mtls_cert and mtls_key must both be set, or both left empty"
	case errors.As(err, &opErr) && strings.HasPrefix(opErr.Detail, "artifact url"):
		return resultURLWords(opErr.Detail)
	}
	return trimUpdater(err.Error())
}

// jsonWords says why the configuration file did not decode. err is nil when
// a second JSON value follows the first.
func jsonWords(err error) string {
	var syntax *json.SyntaxError
	var typ *json.UnmarshalTypeError
	switch {
	case err == nil:
		return "it holds more than one JSON value"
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
		name := strings.Trim(msg[i+len("unknown field "):], `"`)
		if settingName.MatchString(name) {
			return fmt.Sprintf("it names a setting this updater does not know (%q)", name)
		}
		return "it names a setting this updater does not know"
	}
	if strings.HasPrefix(msg, "invalid UUID") || strings.HasPrefix(msg, "invalid urn prefix") {
		return "node_id, incarnation_id, boot_id or revoked_release_ids holds something that is not a UUID"
	}
	return "it is not a configuration this updater can read"
}

// textUnmarshaler is a setting written as text, such as a UUID.
var textUnmarshaler = reflect.TypeFor[encoding.TextUnmarshaler]()

// kindWords names the kind of JSON value a setting takes.
func kindWords(t reflect.Type) string {
	if t == nil {
		return "another kind of value"
	}
	if t.Implements(textUnmarshaler) || reflect.PointerTo(t).Implements(textUnmarshaler) {
		return "text in quotes"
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
	case reflect.Struct, reflect.Map, reflect.Pointer:
		return "an object"
	}
	return "another kind of value"
}

// valueWords names the kind of JSON value the file holds instead. A number's
// own value is not repeated.
func valueWords(v string) string {
	switch {
	case v == "string":
		return "text"
	case v == "number" || strings.HasPrefix(v, "number "):
		return "a number"
	case v == "bool":
		return "true or false"
	case v == "array":
		return "a list"
	case v == "object":
		return "an object"
	}
	return "another kind of value"
}

// probeWords says why probe_peer was refused from its fixed reason class. It
// names no peer, address or port.
func probeWords(reason string) string {
	switch reason {
	case "malformed":
		return "probe_peer is incomplete or malformed: it needs a peer_id, an IPv4 source_v4 and one to four destinations, each with an IPv4 addr_v4, a port and a proto of tcp or udp"
	case "denied_destination":
		return "a probe_peer destination is in a range that members may never reach"
	case "node_source":
		return "probe_peer's source_v4 is one of this node's own addresses"
	case "node_destination":
		return "a probe_peer destination is one of this node's own addresses"
	case "control_destination":
		return "a probe_peer destination is the control server"
	case "resolver_destination":
		return "a probe_peer destination is one of the DNS resolvers the agent uses"
	case "agent_config_unavailable":
		return "probe_peer is checked against the agent configuration (agent_config), and that file cannot be read"
	case "node_addresses_unavailable":
		return "probe_peer is checked against this node's own addresses, and they cannot be listed"
	case "control_addresses_unavailable":
		return "probe_peer is checked against the control server's addresses, and they cannot be looked up"
	case "resolver_addresses_unavailable":
		return "probe_peer is checked against the DNS resolvers' addresses, and they cannot be looked up"
	}
	return "probe_peer is not a probe this updater accepts"
}

// resultURLWords says why result_url was refused.
func resultURLWords(detail string) string {
	switch detail {
	case "artifact url scheme":
		return "result_url must start with https://"
	case "artifact url host":
		return "result_url names a cloud metadata address, which the updater never contacts"
	case "artifact url loopback":
		return "result_url names a loopback address, which only the TEST ONLY allow_loopback setting permits"
	case "artifact url address":
		return "result_url names a private, shared or link-local address that the updater may not send to"
	}
	return "result_url is not an absolute https address"
}

// journalWords says why status could not read the journal at path.
func journalWords(path string, err error) string {
	var schema *updatejournal.SnapshotSchemaError
	switch {
	case isRead(err):
		return readWords(err)
	case errors.Is(err, updatejournal.ErrSnapshotNotFile):
		return "it is not a regular file"
	case errors.As(err, &schema):
		if schema.Found > schema.Supported {
			return "it was written by a newer updater release, so this release will not read it"
		}
		return "it is not an update journal (it has no journal schema)"
	case errors.Is(err, context.DeadlineExceeded):
		return "reading it took longer than a second; try again"
	}
	if f, oerr := os.Open(path); oerr != nil {
		return readWords(oerr)
	} else {
		f.Close()
	}
	return "it is not an update journal this release can read"
}

// trimUpdater drops the package prefix from an error that is already a
// sentence.
func trimUpdater(msg string) string {
	msg = strings.TrimPrefix(msg, "updater: ")
	return strings.TrimPrefix(msg, "updatejournal: ")
}
