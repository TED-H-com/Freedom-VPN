package installer

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestPKG01_ProbeDeletesOnlyItsOwnInterface(t *testing.T) {
	env := baseEnv(t, t.TempDir())
	var names, deleted []string
	env.Command = func(_ context.Context, command string, args ...string) ([]byte, error) {
		if command != "ip" || args[0] != "link" {
			t.Fatalf("unexpected command %s %v", command, args)
		}
		switch args[1] {
		case "add":
			names = append(names, args[2])
			if len(names) == 1 {
				return nil, errors.New("file exists")
			}
		case "delete":
			deleted = append(deleted, args[2])
		}
		return nil, nil
	}
	if err := probeWireGuard(t.Context(), env); err == nil || len(deleted) != 0 {
		t.Errorf("occupied name: %v, deleted %v", err, deleted)
	}
	if err := probeWireGuard(t.Context(), env); err != nil || len(names) != 2 || names[0] == names[1] ||
		len(deleted) != 1 || deleted[0] != names[1] || !strings.HasPrefix(names[1], "fv") || len(names[1]) > 15 {
		t.Fatalf("probe ownership: add %v, delete %v, error %v", names, deleted, err)
	}
}
