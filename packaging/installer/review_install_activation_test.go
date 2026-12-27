package installer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/node/updater"
	"github.com/google/uuid"
)

func checkActivated(t *testing.T, env *Env, s *failingServices, inc string) {
	t.Helper()
	for _, unit := range startOrder {
		if !s.enabled[unit] || !unitActive(t, s, unit) {
			t.Errorf("%s was not enabled and started on retry", unit)
		}
	}
	cfg, err := updater.LoadConfig(env.Layout.updaterConfig())
	if err != nil || cfg.IncarnationID.String() != inc {
		t.Errorf("updater identity was not refreshed: %v", err)
	}
	if n := strings.Count(joinedCalls(env), "fvpn-agent enroll"); n != 1 {
		t.Errorf("enrolled %d times", n)
	}
}

func TestAT07_InstallResumesActivation(t *testing.T) {
	dir := t.TempDir()
	env := baseEnv(t, dir)
	req := mustReq(t, dir, mustRelease(t, dir, uuid.NewString(), "1"))
	s := &failingServices{MemServices: NewMemServices(), start: UnitNetbird}
	env.Services = s
	if _, err := Install(t.Context(), env, req); err == nil {
		t.Fatal("service failure was ignored")
	}
	inc := readInc(t, env.Layout)
	s.start = ""
	r, err := Install(t.Context(), env, req)
	if err != nil || r.IncarnationID != inc {
		t.Fatalf("activation retry: %+v %v", r, err)
	}
	checkActivated(t, env, s, inc)
	if r.Status != statusRepaired {
		t.Errorf("retry returned %s", r.Status)
	}
	if r, err = Install(t.Context(), env, req); err != nil || r.Status != statusAlreadyCurrent {
		t.Fatalf("completed activation was not recognized: %+v %v", r, err)
	}
}

func TestENR03_FirstBootResumesActivation(t *testing.T) {
	for _, failure := range []string{"identity", "enable", "baseline", "start"} {
		t.Run(failure, func(t *testing.T) {
			env, _ := alreadyInstalled(t)
			l := env.Layout
			if _, err := ImagePrepare(t.Context(), env, true); err != nil {
				t.Fatal(err)
			}
			*env.Stderr.(callSink).calls = nil
			writeToken(t, l.firstbootToken())
			s := &failingServices{MemServices: env.Services.(*MemServices)}
			env.Services = s
			if enabled, err := s.Enabled(t.Context(), UnitBaseline); err != nil || enabled || unitActive(t, s, UnitBaseline) {
				t.Fatal("image preparation left the baseline active or enabled")
			}
			original := readTrim(t, l.updaterConfig())
			switch failure {
			case "identity":
				mustWrite(t, l.updaterConfig(), "{")
			case "enable":
				s.enable = UnitAgent
			case "baseline":
				s.start = UnitBaseline
			case "start":
				s.start = UnitNetbird
			}
			if _, err := FirstBoot(t.Context(), env); err == nil || fileExists(l.firstbootToken()) {
				t.Fatal("expected activation failure after token consumption")
			}
			if failure == "baseline" && unitActive(t, s, UnitNetbird) {
				t.Fatal("first boot started NetBird after a baseline failure")
			}
			inc := readInc(t, l)
			if failure == "identity" {
				mustWrite(t, l.updaterConfig(), original)
			}
			s.enable, s.start = "", ""
			r, err := FirstBoot(t.Context(), env)
			if err != nil || r.IncarnationID != inc {
				t.Fatalf("first boot retry: %+v %v", r, err)
			}
			checkActivated(t, env, s, inc)
			if r, err = FirstBoot(t.Context(), env); err != nil || r.Status != statusAlreadyEnrolled {
				t.Fatalf("completed first boot was not recognized: %+v %v", r, err)
			}
		})
	}
}

func TestENR03_FirstBootUnitRetriesWithoutToken(t *testing.T) {
	unit, err := os.ReadFile(filepath.Join(unitDir(t), UnitFirstboot))
	if err != nil {
		t.Fatal(err)
	}
	l := DefaultLayout()
	for _, path := range []string{l.firstbootToken(), filepath.Join(l.VarDir, "firstboot.pending")} {
		if !strings.Contains(string(unit), "ConditionPathExists=|"+path+"\n") {
			t.Errorf("missing alternative first boot trigger for %s", path)
		}
	}
	if strings.Contains(string(unit), "ConditionPathExists=!"+l.nodeFile()) {
		t.Error("node identity blocks first boot activation retry")
	}
}
