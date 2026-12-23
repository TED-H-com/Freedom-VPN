package installer

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

type serviceStartHook struct {
	ServiceManager
	start func()
}

func (s *serviceStartHook) Start(ctx context.Context, unit string) error {
	if s.start != nil {
		fn := s.start
		s.start = nil
		fn()
	}
	return s.ServiceManager.Start(ctx, unit)
}

func TestPKG01_OperationLockCoversServiceStart(t *testing.T) {
	for _, op := range []string{"install", "firstboot", "reenroll", "upgrade"} {
		t.Run(op, func(t *testing.T) {
			dir := t.TempDir()
			env := baseEnv(t, dir)
			l := env.Layout
			req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "1"))
			if op != "install" {
				if _, err := Install(t.Context(), env, req); err != nil {
					t.Fatal(err)
				}
			}
			if op == "firstboot" {
				if _, err := ImagePrepare(t.Context(), env, true); err != nil {
					t.Fatal(err)
				}
				writeToken(t, l.firstbootToken())
			}
			invoked := false
			env.Services = &serviceStartHook{env.Services, func() {
				invoked = true
				lk, err := tryLock(t.Context(), l)
				if err != nil {
					t.Fatalf("updater cannot take shared lock during start: %v", err)
				}
				if err := lk.Release(); err != nil {
					t.Fatal(err)
				}
				if op == "reenroll" {
					// A retired key would independently block image-prepare.
					_, err = Remove(t.Context(), env, true)
				} else {
					_, err = ImagePrepare(t.Context(), env, true)
				}
				if err == nil || AsError(err).Exit != ExitBusy || !identityPresent(l) {
					t.Fatalf("concurrent destructive operation was not busy during %s: %v", op, err)
				}
			}}
			var err error
			switch op {
			case "install":
				_, err = Install(t.Context(), env, req)
			case "firstboot":
				_, err = FirstBoot(t.Context(), env)
			case "reenroll":
				writeToken(t, req.TokenFile)
				_, err = Reenroll(t.Context(), env, req.TokenFile)
			case "upgrade":
				fx := mustRelease(t, dir, uuid.NewString(), "2")
				_, err = Upgrade(t.Context(), env, fx.Manifest, fx.Artifact, fx.Trust)
			}
			if err != nil || !invoked {
				t.Fatalf("service handoff was not completed: %v", err)
			}
			if _, err := Remove(t.Context(), env, true); err != nil {
				t.Fatalf("operation lock leaked: %v", err)
			}
		})
	}
}
