package updater

// Typed errors for what stops the updater before it does any work: a
// configuration file that does not decode, a required setting left empty and
// a file or value a setting names that it cannot use (§13.4). Each keeps a
// fixed text with no value from the file, so nothing from the configuration
// reaches a log (SEC02). The fvpn-updater command reads the type to say in
// words what is wrong and where.

import (
	"errors"
	"strings"
)

// ErrBootIDRequired means the kernel boot id cannot be read and the
// configuration has no boot_id to fall back on.
var ErrBootIDRequired = errors.New("updater: boot_id is required when the kernel boot id is unreadable")

// ErrProbePeer is the fixed text of every probe_peer refusal.
// ProbeRefusalReason says which kind of refusal it was.
var ErrProbePeer = errProbePeer

// ErrMeterWait means meter_checkpoint_wait_ms is outside 0 to 300000.
var ErrMeterWait = errors.New("updater: meter_checkpoint_wait_ms must be 0..300000")

// ErrAllowedOrigin means an allowed_artifact_origins entry is not
// scheme://host or scheme://host:port.
var ErrAllowedOrigin = errors.New("updater: allowed_artifact_origins entry must be scheme://host[:port]")

// ErrMTLSPair means only one of mtls_cert and mtls_key is set.
var ErrMTLSPair = errors.New("updater: mtls cert and key must both be set")

// ConfigJSONError is a configuration file that is not one JSON object of
// settings this updater knows. Its text is always "updater: invalid config
// JSON". Err is the decoder's error, or nil when a second JSON value follows
// the first.
type ConfigJSONError struct {
	Err error
}

func (e *ConfigJSONError) Error() string { return "updater: invalid config JSON" }

func (e *ConfigJSONError) Unwrap() error { return e.Err }

// NotSetError names the required settings a configuration leaves empty, in
// the order the configuration lists them.
type NotSetError struct {
	Settings []string
}

func (e *NotSetError) Error() string {
	names := e.Settings
	switch len(names) {
	case 0:
		return "updater: a required setting is not set"
	case 1:
		return "updater: " + names[0] + " is not set"
	}
	return "updater: " + strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1] + " are not set"
}

// notSet returns a NotSetError for the names whose value is empty, or nil.
func notSet(settings ...setting) error {
	var names []string
	for _, s := range settings {
		if s.empty {
			names = append(names, s.name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return &NotSetError{Settings: names}
}

type setting struct {
	name  string
	empty bool
}

// SettingError names the setting whose value, or the file it names, kept
// Engine from being built. Path is that file, empty when the setting names
// none. Its text is Err's text.
type SettingError struct {
	Setting string
	Path    string
	Err     error
}

func (e *SettingError) Error() string { return e.Err.Error() }

func (e *SettingError) Unwrap() error { return e.Err }

// ProbeRefusalReason returns the fixed reason class of a probe_peer refusal,
// such as malformed or node_destination, and "" for any other error. The
// class names no peer, address or value.
func ProbeRefusalReason(err error) string {
	var r probeRefusal
	if errors.As(err, &r) {
		return string(r)
	}
	return ""
}

// causeError keeps a fixed text and carries the error behind it, so a caller
// can tell a file it could not read from one that holds the wrong thing.
type causeError struct {
	msg   string
	cause error
}

func (e *causeError) Error() string { return e.msg }

func (e *causeError) Unwrap() error { return e.cause }
