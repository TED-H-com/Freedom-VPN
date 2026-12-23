package installer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPKG01_FailedUnitAfterStop(t *testing.T) {
	for _, op := range []string{"remove", "purge", "image-prepare", "reenroll", "resume"} {
		t.Run(op, func(t *testing.T) {
			env, req := alreadyInstalled(t)
			token := req.TokenFile
			l := env.Layout
			mem := env.Services.(*MemServices)
			if op == "reenroll" || op == "resume" {
				writeToken(t, token)
			}
			if op == "resume" {
				env.Services = &failingServices{MemServices: mem, start: UnitNetbirdUp}
				if _, err := Reenroll(t.Context(), env, token); err == nil || !fileExists(reenrollmentPath(l)) || fileExists(token) {
					t.Fatalf("expected pending activation: %v", err)
				}
			}
			s := &stuckServices{MemServices: mem, unit: UnitNetbirdUp}
			env.Services = s
			run := func() (*Result, error) {
				switch op {
				case "remove", "purge":
					return Remove(t.Context(), env, op == "purge")
				case "image-prepare":
					return ImagePrepare(t.Context(), env, true)
				default:
					return Reenroll(t.Context(), env, token)
				}
			}
			key := filepath.Join(l.IdentityDir, "key.pem")
			before := hashFile(t, key)
			for _, reply := range []struct {
				state string
				err   error
			}{
				{"unknown", nil}, {"", nil}, {"unrecognized", nil}, {"failed", os.ErrPermission},
			} {
				s.state, s.queryErr = reply.state, reply.err
				if _, err := run(); err == nil || !strings.Contains(err.Error(), s.unit) || hashFile(t, key) != before || !fileExists(filepath.Join(l.SystemdDir, s.unit)) {
					t.Fatalf("unconfirmed state %q (%v) did not protect identity and unit: %v", s.state, s.queryErr, err)
				}
			}
			s.state, s.queryErr = "failed", nil
			if _, err := run(); err != nil {
				t.Fatalf("failed unit blocked %s: %v", op, err)
			}
			switch op {
			case "remove", "purge":
				if fileExists(filepath.Join(l.SystemdDir, s.unit)) || identityPresent(l) != (op == "remove") {
					t.Fatal("wrong unit or identity after removal")
				}
				// The manager retains the failed state after daemon-reload.
				if state, _ := s.Active(t.Context(), s.unit); state != "failed" {
					t.Fatalf("lost retained unit state: %s", state)
				}
				if op == "purge" {
					writeToken(t, token)
				}
				if _, err := Install(t.Context(), env, req); err != nil || !unitActive(t, s, s.unit) {
					t.Fatalf("retained failure blocked reinstall: %v", err)
				}
				if _, err := Check(t.Context(), env); err != nil {
					t.Fatalf("check after reinstall: %v", err)
				}
			case "image-prepare":
				if fileExists(key) {
					t.Fatal("image retained the key")
				}
			default:
				if !unitActive(t, s, s.unit) || fileExists(reenrollmentPath(l)) || fileExists(token) {
					t.Fatal("reenrollment did not finish activation")
				}
			}
		})
	}
}

func TestPKG01_CancelledNetbirdReadback(t *testing.T) {
	inactiveExit := exitStatus(t, 3)
	for _, tc := range []struct {
		name, state string
		err         error
		stopped     bool
	}{
		{"inactive", "inactive", inactiveExit, true},
		{"failed", "failed", inactiveExit, true},
		{"empty", "", nil, false},
		{"unknown", "unknown", nil, false},
		{"query error", "failed", os.ErrPermission, false},
		{"transition", "deactivating", inactiveExit, false},
		{"unrecognized", "unrecognized", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stopRequested := false
			env := &Env{Command: func(_ context.Context, name string, args ...string) ([]byte, error) {
				switch name + " " + strings.Join(args, " ") {
				case "systemctl start " + UnitNetbirdUp:
					return nil, context.DeadlineExceeded
				case "systemctl show --property=Result --value " + UnitNetbirdUp:
					return []byte("success\n"), nil
				case "journalctl -u " + UnitNetbirdUp + " --no-pager -n 40 -o cat":
					return nil, nil
				case "systemctl stop " + UnitNetbirdUp:
					stopRequested = true
					return nil, nil
				case "systemctl is-active " + UnitNetbirdUp:
					if !stopRequested {
						t.Fatal("queried before submitting stop")
					}
					return []byte(tc.state + "\n"), tc.err
				default:
					t.Fatalf("unexpected command %s %v", name, args)
					return nil, nil
				}
			}}
			err := env.services().Start(t.Context(), UnitNetbirdUp)
			msg := refusalText(t, err, ExitFailed)
			if !strings.Contains(msg, "did not finish in time") || strings.Contains(msg, "The start job was stopped.") != tc.stopped {
				t.Fatalf("unexpected cancellation result: %s", msg)
			}
			if !tc.stopped && (!strings.Contains(msg, "systemctl stop "+UnitNetbirdUp) || !strings.Contains(msg, "systemctl is-active "+UnitNetbirdUp) || !strings.Contains(msg, "inactive or failed")) {
				t.Fatalf("missing stop and verification instructions: %s", msg)
			}
		})
	}
}
