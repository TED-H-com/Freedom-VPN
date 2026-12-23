package installer

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestENR03_FirstBootAndImageRequireAbsoluteTokenFile(t *testing.T) {
	env, _ := installed(t)
	l := env.Layout
	if _, err := ImagePrepare(t.Context(), env, true); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Chdir(dir)
	token := filepath.Join(dir, "staged.token")
	writeToken(t, token)
	mustWrite(t, l.firstbootFile(), `{"token_file":"staged.token"}`)
	config, staged := hashFile(t, l.firstbootFile()), hashFile(t, token)
	attempts := 0
	next := env.Command
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if name == l.agentBin() && args[0] == "enroll" {
			attempts++
			return nil, errors.New("TEST ONLY enrollment failure")
		}
		return next(ctx, name, args...)
	}
	if _, err := FirstBoot(t.Context(), env); err == nil || !strings.Contains(err.Error(), "absolute") || attempts != 0 {
		t.Errorf("first boot accepted a relative token path, enrollment attempts %d", attempts)
	}
	t.Chdir(t.TempDir())
	if _, err := ImagePrepare(t.Context(), env, true); err == nil || !strings.Contains(err.Error(), "absolute") || hashFile(t, l.firstbootFile()) != config || hashFile(t, token) != staged {
		t.Fatal("preparation overlooked the staged token or changed the configuration")
	}
}

type writeDuringStop struct {
	ServiceManager
	write func()
}

func (s writeDuringStop) Stop(ctx context.Context, unit string) error {
	if unit == stopOrder[len(stopOrder)-1] {
		s.write()
	}
	return s.ServiceManager.Stop(ctx, unit)
}

func TestENR03_ImageRefusesInterruptedSecretWrites(t *testing.T) {
	for _, tc := range []struct {
		name       string
		duringStop bool
	}{
		{".key.pem.tmp-123", false}, {".setup.key.tmp-456", false}, {".key.pem.tmp-789", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, _ := installed(t)
			l := env.Layout
			path := filepath.Join(l.IdentityDir, tc.name)
			key := filepath.Join(l.IdentityDir, "key.pem")
			before := hashFile(t, key)
			services := env.Services
			write := func() { mustWrite(t, path, "TEST ONLY unfinished write") }
			if tc.duringStop {
				env.Services = writeDuringStop{env.Services, write}
			} else {
				write()
			}
			_, err := ImagePrepare(t.Context(), env, true)
			checkImageBlocker(t, err, l.IdentityDir)
			if !fileExists(path) || hashFile(t, key) != before || !identityPresent(l) || !tc.duringStop && !unitActive(t, env.Services, UnitAgent) {
				t.Fatal("preparation changed the disk or stopped services before refusing")
			}
			mustRemove(t, path)
			env.Services = services
			if _, err := ImagePrepare(t.Context(), env, true); err != nil {
				t.Fatal(err)
			}
		})
	}
}
