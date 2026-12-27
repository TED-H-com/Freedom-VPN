package agent

import "errors"

// Steps of Start that can fail. fvpn-agent names the step and the file it
// read when the agent cannot start.
const (
	StartBootID      = "boot_id"
	StartTrustBundle = "trust_bundle"
	StartDatabase    = "database"
	StartServerCA    = "server_ca"
	StartControlURL  = "control_url"
	StartIdentity    = "identity"
	StartRelease     = "release"
)

// ErrServerCAEmpty is a server_ca_file that holds no PEM certificate.
var ErrServerCAEmpty = errors.New("agent: server CA is empty")

// ErrRetiring means the installer must finish moving the old identity
// before the working agent database can be opened.
var ErrRetiring = errors.New("agent: identity retirement is unfinished. Retry fvpn-node-install reenroll")

// ErrActiveRelease is a running executable that is not the release the
// current-release link and the updater journal name as current.
var ErrActiveRelease = errActiveRelease

// StartError names the step of Start that failed and the file it read, when
// there is one. Its text is the underlying error's, unchanged.
type StartError struct {
	Step string
	Path string
	Err  error
}

func (e *StartError) Error() string { return e.Err.Error() }

func (e *StartError) Unwrap() error { return e.Err }

func startFailed(step, path string, err error) error {
	return &StartError{Step: step, Path: path, Err: err}
}
