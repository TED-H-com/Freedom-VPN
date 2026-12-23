package installer

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestPKG01_LinkLookupFailureIsNotAbsence(t *testing.T) {
	env, net := networkStandIn(t)
	net.links["fvmb0"] = "operator"
	j, err := openJournal(env)
	if err != nil {
		t.Fatal(err)
	}
	next := env.Command
	env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		line := strings.Join(args, " ")
		if line == "link show fvmb0" || line == "-o link show" {
			return nil, errors.New("TEST ONLY lookup failed")
		}
		if strings.HasPrefix(line, "link add ") {
			t.Error("tried to create after a failed lookup")
			return nil, errors.New("TEST ONLY occupied")
		}
		return next(ctx, name, args...)
	}
	if err := ensureLink(t.Context(), env, j, "fvmb0"); err == nil {
		t.Fatal("expected lookup error")
	}
	if err := j.Rollback(t.Context()); err != nil || net.links["fvmb0"] != "operator" || len(j.file.Records) != 0 {
		t.Fatalf("rollback touched an existing link: %v", err)
	}
}

func TestPKG01_UnconfirmedCreationCannotAuthorizeRollback(t *testing.T) {
	for _, kind := range []string{"link", "netns"} {
		t.Run(kind, func(t *testing.T) {
			env, net := networkStandIn(t)
			j, err := openJournal(env)
			if err != nil {
				t.Fatal(err)
			}
			next := env.Command
			env.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				if strings.HasPrefix(strings.Join(args, " "), kind+" add ") {
					// Even a matching alias cannot prove this run created the object.
					if kind == "link" {
						net.links["fvmb0"] = ownerComment
					} else {
						net.netns = true
						net.loAlias = ownerComment
					}
					return nil, errors.New("TEST ONLY concurrent creation")
				}
				return next(ctx, name, args...)
			}
			if kind == "link" {
				err = ensureLink(t.Context(), env, j, "fvmb0")
			} else {
				err = ensureNetns(t.Context(), env, j)
			}
			if err == nil {
				t.Fatal("expected creation error")
			}
			if err := prepareJournal(env); err == nil || !fileExists(j.path) || kind == "link" && net.links["fvmb0"] != ownerComment || kind == "netns" && !net.netns {
				t.Fatalf("lost ownership evidence or deleted another workload's %s: %v", kind, err)
			}
			delete(net.links, "fvmb0")
			net.netns = false
			if err := prepareJournal(env); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPKG01_RollbackRetainsNetworkCleanup(t *testing.T) {
	for _, stage := range []string{"link delete", "netns delete", "link replaced", "netns replaced", "link still present"} {
		t.Run(stage, func(t *testing.T) {
			env, net := networkStandIn(t)
			j, err := openJournal(env)
			if err != nil {
				t.Fatal(err)
			}
			if err := ensureNetns(t.Context(), env, j); err != nil {
				t.Fatal(err)
			}
			if err := ensureLink(t.Context(), env, j, "fvmb0"); err != nil {
				t.Fatal(err)
			}
			switch stage {
			case "link delete":
				net.fail = "link delete fvmb0"
			case "netns delete":
				net.fail = "netns delete fvpn"
			case "link replaced":
				net.links["fvmb0"] = "operator"
			case "netns replaced":
				net.loAlias = "operator"
			case "link still present":
				net.ignore = "link delete fvmb0"
			}
			if err := j.Rollback(t.Context()); err == nil {
				t.Error("rollback ignored failed ownership or deletion")
			}
			raw, err := os.ReadFile(j.path)
			var f journalFile
			if err != nil || json.Unmarshal(raw, &f) != nil || f.Phase != "open" || f.Undone || !net.netns || strings.HasPrefix(stage, "link") && len(net.links) != 1 {
				t.Fatal("rollback lost pending cleanup or deleted a replacement")
			}
			net.fail, net.ignore = "", ""
			if stage == "link replaced" {
				delete(net.links, "fvmb0")
			}
			if stage == "netns replaced" {
				net.netns = false
			}
			if err := prepareJournal(env); err != nil || net.netns || len(net.links) != 0 {
				t.Fatalf("cleanup retry failed: %v", err)
			}
		})
	}
}
