package installer

import (
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Env is the host surface. Tests replace Command and LookPath so the
// installer never calls ip, nft or apt on the development host.
type Env struct {
	Layout   Layout
	Arch     string
	Kernel   string
	Now      func() time.Time
	Stdout   io.Writer
	Stderr   io.Writer
	Stdin    io.Reader
	LookPath func(string) (string, error)
	// Command, when set, replaces every external program. Return the
	// combined output.
	Command  func(ctx context.Context, name string, args ...string) ([]byte, error)
	Services ServiceManager
	// AssumeSystemd skips the PID 1 check. Set when Services is injected.
	AssumeSystemd bool
	// AllowHost permits real ip, nft, apt and service commands. The CLI
	// sets it. Tests leave it false and set Command, so a unit test cannot
	// change the development host (§6.3).
	AllowHost bool
	// DialControl, when set, replaces the network dial of the check that
	// control's enrollment address answers before install or reenroll
	// changes the host. Unset, the check dials only when AllowHost is set,
	// so a unit test reaches no network.
	DialControl func(ctx context.Context, network, addr string) (net.Conn, error)
}

func (e *Env) now() time.Time {
	if e != nil && e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e *Env) stdout() io.Writer {
	if e != nil && e.Stdout != nil {
		return e.Stdout
	}
	return os.Stdout
}

func (e *Env) stderr() io.Writer {
	if e != nil && e.Stderr != nil {
		return e.Stderr
	}
	return os.Stderr
}

func (e *Env) look(name string) (string, error) {
	if e != nil && e.LookPath != nil {
		return e.LookPath(name)
	}
	return exec.LookPath(name)
}

// Give each host operation its own budget. A failed stop or delete must
// still allow an independent read-back with the caller's remaining time.
const queryTimeout = 5 * time.Second

func hostCommandContext(ctx context.Context, name string, args []string) (context.Context, context.CancelFunc) {
	switch name {
	case "ip", "nft", "journalctl", "dpkg-query":
		return context.WithTimeout(ctx, queryTimeout)
	case "systemctl":
		if len(args) > 0 {
			switch args[0] {
			case "start":
				// Also cover older units without a systemd start timeout.
				if len(args) == 2 && args[1] == UnitNetbirdUp {
					return context.WithTimeout(ctx, 120*time.Second)
				}
			case "stop", "disable", "enable", "daemon-reload":
				return context.WithTimeout(ctx, replaceStopTimeout)
			case "is-active", "is-enabled", "show":
				return context.WithTimeout(ctx, queryTimeout)
			}
		}
	}
	return ctx, nil
}

func (e *Env) output(ctx context.Context, name string, args ...string) ([]byte, error) {
	return e.execute(ctx, true, name, args...)
}

func (e *Env) run(ctx context.Context, name string, args ...string) error {
	_, err := e.execute(ctx, false, name, args...)
	return err
}

func (e *Env) execute(ctx context.Context, capture bool, name string, args ...string) (out []byte, err error) {
	ctx, cancel := hostCommandContext(ctx, name, args)
	if cancel != nil {
		defer func() {
			// Never treat a late or partial response as evidence of success.
			if ctx.Err() != nil {
				out, err = nil, ctx.Err()
			}
			cancel()
		}()
	}
	if e != nil && e.Command != nil {
		return e.Command(ctx, name, args...)
	}
	if e == nil || !e.AllowHost {
		return nil, errf(ExitFailed, "failed", "host command refused")
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = cleanEnv(os.Environ())
	if _, bounded := ctx.Deadline(); bounded {
		// Bound waits on pipes inherited by a grandchild.
		cmd.WaitDelay = time.Second
	}
	if capture {
		return cmd.Output()
	}
	cmd.Stdout = e.stdout()
	cmd.Stderr = e.stderr()
	return nil, cmd.Run()
}

func (e *Env) layout() Layout {
	if e == nil || e.Layout.VarDir == "" {
		return DefaultLayout()
	}
	return e.Layout
}

// cleanEnv drops the enrollment token variable. The agent ignores it
// (§6.1); the installer still does not pass it to children (§18.2).
func cleanEnv(in []string) []string {
	out := make([]string, 0, len(in))
	for _, e := range in {
		if strings.HasPrefix(e, "FVPN_ENROLLMENT_TOKEN=") {
			continue
		}
		out = append(out, e)
	}
	return out
}
