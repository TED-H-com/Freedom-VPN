package installer

import (
	"context"
	"strings"
	"testing"
)

func TestPKG01_MarkAfterCreation(t *testing.T) {
	for _, kind := range []string{"link", "netns"} {
		t.Run(kind, func(t *testing.T) {
			env, net := networkStandIn(t)
			j, err := openJournal(env)
			if err != nil {
				t.Fatal(err)
			}
			var alias string
			if kind == "link" {
				err = ensureLink(t.Context(), env, j, "fvmb0")
				alias = net.links["fvmb0"]
			} else {
				err = ensureNetns(t.Context(), env, j)
				alias = net.loAlias
			}
			if err != nil || alias != ownerComment {
				t.Fatalf("alias %q after creation, error %v\n%s", alias, err, joinedCalls(env))
			}
			f, err := readInstallJournal(env.Layout)
			if err != nil || len(f.Records) != 1 || f.Records[0].Action != kind || !f.Records[0].Confirmed {
				t.Fatalf("missing confirmed creation of %s: %v", kind, err)
			}
		})
	}
}

func TestPKG01_DummyMarkRequiresStableBinding(t *testing.T) {
	const show = "-j -d link show dev fvmb0"
	const mark = "link set dev fvmb0 alias " + ownerComment
	for _, fault := range []string{"replaced before set", "wrong kind", "set failed", "set ignored", "index changed after set"} {
		t.Run(fault, func(t *testing.T) {
			env, net := networkStandIn(t)
			j, err := openJournal(env)
			if err != nil {
				t.Fatal(err)
			}
			next := env.Command
			reads, sets := 0, 0
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				line := strings.Join(args, " ")
				if line == mark {
					sets++
					switch fault {
					case "set failed":
						net.fail = mark
					case "set ignored":
						net.ignore = mark
					}
				}
				out, err := next(ctx, name, args...)
				if line == show {
					reads++
					if fault == "replaced before set" && reads == 1 {
						// The next lookup finds another unmarked dummy at this name.
						net.index++
					}
					if fault == "wrong kind" {
						out = []byte(strings.Replace(string(out), "dummy", "veth", 1))
					}
				}
				if line == mark && fault == "index changed after set" {
					net.index++
				}
				return out, err
			}
			if err := ensureLink(t.Context(), env, j, "fvmb0"); err == nil || reads == 0 {
				t.Fatalf("failed to refuse %s: %v", fault, err)
			}
			if fault == "replaced before set" || fault == "wrong kind" {
				if sets != 0 || net.links["fvmb0"] != "" {
					t.Fatal("marked a replacement")
				}
			} else if sets != 1 {
				t.Fatalf("expected one mark attempt, got %d", sets)
			}
			if err := prepareJournal(env); err == nil {
				t.Fatal("rollback accepted an unconfirmed creation")
			}
			f, err := readInstallJournal(env.Layout)
			if _, present := net.links["fvmb0"]; !present || err != nil || f.Phase != "open" || len(f.Records) != 1 || f.Records[0].Confirmed {
				t.Fatalf("lost unconfirmed link or retry evidence: %v", err)
			}
		})
	}
}
