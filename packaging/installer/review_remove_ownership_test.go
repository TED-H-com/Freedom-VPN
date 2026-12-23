package installer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPKG01_PurgeRequiresCompleteOwnership(t *testing.T) {
	for _, tc := range []struct{ name, record string }{
		{"missing", ""},
		{"empty", "{}"},
		{"partial", `{"created_marker_table":true,"created_netns":true,"installed_netbird":false}`},
		{"null flag", `{"created_marker_table":null,"created_links":null,"created_netns":false,"installed_netbird":false}`},
		{"partial legacy", `{"created_table":true,"created_netns":true}`},
		{"pending without claim", `{"created_marker_table":false,"created_links":null,"created_netns":false,"installed_netbird":false,"forwarding_cleanup_pending":true}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, _ := installed(t)
			l := env.Layout
			original, err := os.ReadFile(l.ownedFile())
			if err != nil {
				t.Fatal(err)
			}
			if tc.record == "" {
				mustRemove(t, l.ownedFile())
			} else {
				mustWrite(t, l.ownedFile(), tc.record)
			}
			if _, err := Remove(t.Context(), env, true); err == nil || !strings.Contains(err.Error(), "ownership") || !identityPresent(l) || !forwardingOn(l) || !fileExists(filepath.Join(l.SystemdDir, UnitAgent)) || !unitActive(t, env.Services, UnitAgent) {
				t.Fatalf("purge accepted missing or incomplete evidence: %v", err)
			}
			if err := os.WriteFile(l.ownedFile(), original, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := Remove(t.Context(), env, true); err != nil {
				t.Fatalf("retry: %v", err)
			}
		})
	}
}

func TestPKG01_OwnershipFormatsAndUninstalledHost(t *testing.T) {
	env := baseEnv(t, t.TempDir())
	if _, err := Remove(t.Context(), env, true); err != nil {
		t.Fatal(err)
	}
	l := env.Layout
	if err := os.MkdirAll(l.InstallDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, record := range []string{
		`{"created_table":true}`,
		`{"created_table":true,"created_links":["fvmb0"],"created_netns":true}`,
		`{"created_marker_table":false,"created_links":null,"created_netns":false,"installed_netbird":false}`,
	} {
		mustWrite(t, l.ownedFile(), record)
		if _, err := loadOwned(l); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPKG01_RepairCannotRecreateLostClaims(t *testing.T) {
	env, req := alreadyInstalled(t)
	l := env.Layout
	mustRemove(t, l.ownedFile())
	if _, err := Install(t.Context(), env, req); err == nil || fileExists(l.ownedFile()) || !forwardingOn(l) {
		t.Fatalf("repair fabricated ownership after losing the record: %v", err)
	}
}
