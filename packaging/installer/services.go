package installer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// ServiceManager is the unit control the installer uses. Production is
// systemctl. Tests inject MemServices. FVPN_INSTALL_SERVICE_MANAGER=file
// is the documented fallback when systemd cannot be PID 1.
type ServiceManager interface {
	DaemonReload(ctx context.Context) error
	Enable(ctx context.Context, unit string) error
	Enabled(ctx context.Context, unit string) (bool, error)
	Disable(ctx context.Context, unit string) error
	Start(ctx context.Context, unit string) error
	Stop(ctx context.Context, unit string) error
	Active(ctx context.Context, unit string) (string, error)
}

func (e *Env) services() ServiceManager {
	if e != nil && e.Services != nil {
		return e.Services
	}
	if os.Getenv("FVPN_INSTALL_SERVICE_MANAGER") == "file" {
		return &fileServices{path: e.layout().servicesFile()}
	}
	return systemdManager{env: e}
}

type systemdManager struct{ env *Env }

// Allow the agent's 15 s forced-stop backstop plus 5 s for systemctl to return.
const replaceStopTimeout = 20 * time.Second

// unitError is a systemctl step that did not succeed. After a failed
// start it also holds the result systemd recorded for the unit and the
// last line the unit logged, so a refusal can say why (§6.3).
type unitError struct {
	Command string
	Unit    string
	Result  string
	LastLog string
	Err     error
}

func (e *unitError) Error() string {
	s := e.Command + ": " + e.Err.Error()
	if e.LastLog != "" {
		s += ": " + e.LastLog
	}
	return s
}

func (e *unitError) Unwrap() error { return e.Err }

func (s systemdManager) step(ctx context.Context, unit string, args ...string) error {
	if err := s.env.run(ctx, "systemctl", args...); err != nil {
		return &unitError{Command: "systemctl " + strings.Join(args, " "), Unit: unit, Err: err}
	}
	return nil
}

func (s systemdManager) DaemonReload(ctx context.Context) error {
	return s.step(ctx, "", "daemon-reload")
}

func (s systemdManager) Enable(ctx context.Context, unit string) error {
	return s.step(ctx, unit, "enable", unit)
}

func (s systemdManager) Disable(ctx context.Context, unit string) error {
	return s.step(ctx, unit, "disable", unit)
}

func (s systemdManager) Start(ctx context.Context, unit string) error {
	err := s.step(ctx, unit, "start", unit)
	var u *unitError
	if !errors.As(err, &u) {
		return err
	}
	if unit == UnitNetbirdUp {
		// Finish the bounded reads and stop even if the caller cancelled.
		ctx = context.WithoutCancel(ctx)
	}
	// systemctl does not forward the unit's own logs. Read the result
	// systemd recorded and the unit's last log line so a failed start
	// says which unit stopped and why (§6.3).
	if out, rerr := s.env.output(ctx, "systemctl", "show", "--property=Result", "--value", unit); rerr == nil {
		u.Result = strings.TrimSpace(string(out))
	}
	if out, jerr := s.env.output(ctx, "journalctl", "-u", unit, "--no-pager", "-n", "40", "-o", "cat"); jerr == nil {
		u.LastLog = lastLine(string(out))
	}
	if unit == UnitNetbirdUp {
		// Killing systemctl leaves the start job queued. Stop it only after
		// reading the evidence above, since stopping can replace both lines.
		state, stopErr, queryErr := stopAndCheck(ctx, s, unit)
		if stopErr != nil || queryErr != nil || unitRunning(state) {
			return errf(ExitFailed, "failed", "%s. Could not confirm cancellation of %s. Run systemctl stop %s and confirm the unit is no longer running before retrying. Check that systemctl is-active %s prints inactive or failed", unitWords(u), unit, unit, unit)
		}
		return errf(ExitFailed, "failed", "%s. The start job was stopped. Check the setup key and NetBird connection, then retry the same command", unitWords(u))
	}
	return u
}

func oneLine(s string) string {
	s = string(bytes.Join(bytes.Fields([]byte(s)), []byte(" ")))
	const max = 600
	if len(s) > max {
		s = s[len(s)-max:]
	}
	return s
}

func (s systemdManager) Stop(ctx context.Context, unit string) error {
	return s.step(ctx, unit, "stop", unit)
}

// stopForBinaryReplace bounds the critical stop before any binary or unit is
// replaced. Its caller journals and aborts on every error, including timeout.
func stopForBinaryReplace(ctx context.Context, services ServiceManager, unit string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// Once submitted, wait for the stop even if the caller cancels. Killing
	// systemctl does not cancel systemd's job; replacement must not race it.
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), replaceStopTimeout)
	defer cancel()
	err := services.Stop(stopCtx, unit)
	return errors.Join(err, stopCtx.Err(), ctx.Err())
}

func (s systemdManager) Active(ctx context.Context, unit string) (string, error) {
	out, err := s.env.output(ctx, "systemctl", "is-active", unit)
	state := strings.TrimSpace(string(out))
	// is-active uses LSB exit status 3 for a non-active unit and 4 for
	// a missing one. Neither status alone is evidence of inactivity.
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			switch exit.ExitCode() {
			case 3:
				switch state {
				case "inactive", "failed", "activating", "deactivating", "maintenance":
					return state, nil
				}
			case 4:
				if state == "inactive" {
					return state, nil
				}
			}
		}
		return "unknown", &unitError{Command: "systemctl is-active " + unit, Unit: unit, Err: err}
	}
	if state == "" || state == "unknown" {
		return "unknown", errors.New("systemctl did not report a service state")
	}
	return state, nil
}

// stopAndCheck always asks for the resulting state, even if stop failed.
// A query error must never turn into permission to clean up.
func stopAndCheck(ctx context.Context, services ServiceManager, unit string) (state string, stopErr, queryErr error) {
	stopCtx, stopCancel := context.WithTimeout(ctx, replaceStopTimeout)
	stopErr = services.Stop(stopCtx, unit)
	if stopCtx.Err() != nil {
		stopErr = stopCtx.Err()
	}
	stopCancel()
	queryCtx, queryCancel := context.WithTimeout(ctx, queryTimeout)
	state, queryErr = services.Active(queryCtx, unit)
	if queryCtx.Err() != nil {
		queryErr = queryCtx.Err()
	}
	queryCancel()
	if queryErr == nil && (state == "" || state == "unknown") {
		queryErr = errors.New("the service manager did not report a service state")
	}
	return state, stopErr, queryErr
}

// MemServices is an in-memory service manager for tests.
type MemServices struct {
	mu      sync.Mutex
	active  map[string]string
	enabled map[string]bool
	Reloads int
}

func NewMemServices() *MemServices {
	return &MemServices{active: map[string]string{}, enabled: map[string]bool{}}
}

func (m *MemServices) DaemonReload(context.Context) error {
	m.mu.Lock()
	m.Reloads++
	m.mu.Unlock()
	return nil
}

func (m *MemServices) Enable(_ context.Context, unit string) error {
	m.mu.Lock()
	m.enabled[unit] = true
	m.mu.Unlock()
	return nil
}

func (m *MemServices) Disable(_ context.Context, unit string) error {
	m.mu.Lock()
	m.enabled[unit] = false
	m.mu.Unlock()
	return nil
}

func (m *MemServices) Start(_ context.Context, unit string) error {
	m.mu.Lock()
	m.active[unit] = "active"
	m.mu.Unlock()
	return nil
}

func (m *MemServices) Stop(_ context.Context, unit string) error {
	m.mu.Lock()
	m.active[unit] = "inactive"
	m.mu.Unlock()
	return nil
}

func (m *MemServices) Active(_ context.Context, unit string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.active[unit]; ok {
		return s, nil
	}
	return "inactive", nil
}

// SetActive lets a test inject drift.
func (m *MemServices) SetActive(unit, state string) {
	m.mu.Lock()
	m.active[unit] = state
	m.mu.Unlock()
}

type fileServices struct {
	path string
	mu   sync.Mutex
}

type fileState struct {
	Active  map[string]string `json:"active"`
	Enabled map[string]bool   `json:"enabled"`
}

func (f *fileServices) load() (fileState, error) {
	var st fileState
	raw, err := os.ReadFile(f.path)
	if errors.Is(err, os.ErrNotExist) {
		return fileState{Active: map[string]string{}, Enabled: map[string]bool{}}, nil
	}
	if err != nil {
		return st, readRefusal(err, "cannot read the service state %s", f.path)
	}
	if json.Unmarshal(raw, &st) != nil || st.Active == nil || st.Enabled == nil {
		return st, errf(ExitFailed, "failed", "the service state %s is damaged", f.path)
	}
	return st, nil
}

func (f *fileServices) store(st fileState) error {
	if err := os.MkdirAll(filepathDir(f.path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(f.path, append(raw, '\n'), 0o600)
}

func (f *fileServices) DaemonReload(context.Context) error { return nil }

func (f *fileServices) Enable(_ context.Context, unit string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	st, err := f.load()
	if err != nil {
		return err
	}
	st.Enabled[unit] = true
	return f.store(st)
}

func (f *fileServices) Disable(_ context.Context, unit string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	st, err := f.load()
	if err != nil {
		return err
	}
	st.Enabled[unit] = false
	return f.store(st)
}

func (f *fileServices) Start(_ context.Context, unit string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	st, err := f.load()
	if err != nil {
		return err
	}
	st.Active[unit] = "active"
	return f.store(st)
}

func (f *fileServices) Stop(_ context.Context, unit string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	st, err := f.load()
	if err != nil {
		return err
	}
	st.Active[unit] = "inactive"
	return f.store(st)
}

func (f *fileServices) Active(_ context.Context, unit string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st, err := f.load()
	if err != nil {
		return "unknown", err
	}
	if s, ok := st.Active[unit]; ok {
		return s, nil
	}
	return "inactive", nil
}

func filepathDir(path string) string {
	i := strings.LastIndex(path, "/")
	if i < 0 {
		return "."
	}
	if i == 0 {
		return "/"
	}
	return path[:i]
}

// Only a definite enabled or disabled state can be restored. In particular,
// a failed manager query is not evidence of a previously disabled unit.
func (s systemdManager) Enabled(ctx context.Context, unit string) (bool, error) {
	out, err := s.env.output(ctx, "systemctl", "is-enabled", unit)
	switch strings.TrimSpace(string(out)) {
	case "enabled":
		if err == nil {
			return true, nil
		}
	case "disabled":
		var status *exec.ExitError
		if err == nil || errors.As(err, &status) && status.ExitCode() == 1 {
			return false, nil
		}
	}
	return false, errf(ExitFailed, "failed", "cannot determine enablement of %s. Check systemctl is-enabled and restore a persistent enabled or disabled state before retrying", unit)
}

func (m *MemServices) Enabled(_ context.Context, unit string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.enabled[unit], nil
}

func (f *fileServices) Enabled(_ context.Context, unit string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st, err := f.load()
	return st.Enabled[unit], err
}

func (j *Journal) recordStop(ctx context.Context, unit, note string) error {
	state, err := j.env.services().Active(ctx, unit)
	if err != nil || state != "active" && state != "inactive" && state != "failed" {
		return errf(ExitFailed, "failed", "cannot determine whether %s was active. Check its service state and retry install when it is stable", unit)
	}
	return j.record(Record{Action: "stop", Path: unit, Data: unit, Prev: state, Note: note})
}
