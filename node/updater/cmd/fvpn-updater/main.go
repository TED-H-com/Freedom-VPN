// Command fvpn-updater applies a verified desired state on one node
// (§13.4 to §13.9). It holds no release private key.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/internal/updatejournal"
	"github.com/TED-H-com/Freedom-VPN/node/updater"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: fvpn-updater <run|recover|flush|status|apply|seed|version>")
		return 64
	}
	switch args[0] {
	case "version", "-h", "--help", "help":
		if args[0] == "version" {
			fmt.Fprintln(stdout, updater.Version)
			return 0
		}
		fmt.Fprintln(stderr, "usage: fvpn-updater <run|recover|flush|status|apply|seed|version>")
		return 0
	case "run", "recover", "flush", "apply", "seed":
		return command(args[0], args[1:], stderr)
	case "status":
		return status(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "fvpn-updater: unknown command %q\n", args[0])
		return 64
	}
}

func status(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	journal := fs.String("journal", "", "existing journal database file")
	config := fs.String("config", "", "updater config JSON")
	text := fs.Bool("text", false, "say the snapshot in words instead of JSON")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || (*journal != "" && *config != "") {
		return 64
	}
	path := *journal
	if *config != "" {
		cfg, err := updater.LoadConfig(*config)
		if err != nil {
			configFailed(stderr, *config, err)
			return 1
		}
		path = filepath.Join(cfg.Layout.Journal, updatejournal.FileName)
	}
	if path == "" {
		path = filepath.Join(updater.DefaultLayout().Journal, updatejournal.FileName)
	}
	snapshot, err := updatejournal.Snapshot(context.Background(), path)
	if err != nil {
		journalFailed(stderr, path, err)
		return 1
	}
	if *text {
		if _, err := io.WriteString(stdout, statusText(snapshot)); err != nil {
			fmt.Fprintln(stderr, "fvpn-updater: write status failed")
			return 1
		}
		return 0
	}
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	output := struct {
		updatejournal.SnapshotState
		WireCandidateHealth json.RawMessage `json:"candidate_health,omitempty"`
	}{SnapshotState: snapshot}
	if snapshot.State == "rolled_back" {
		output.WireCandidateHealth = snapshot.CandidateHealth
		if len(output.WireCandidateHealth) == 0 {
			output.WireCandidateHealth = json.RawMessage("null")
		}
	}
	if err := enc.Encode(output); err != nil {
		fmt.Fprintln(stderr, "fvpn-updater: write status failed")
		return 1
	}
	return 0
}

// Covers the meter handshake, service commands, health checks, rollback
// and reporting, including work after READY. The regular unit waits for
// this process to exit before starting run's ordinary contention budget.
const bootRecoveryTimeout = 20 * time.Minute

func command(name string, args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := fs.String("config", "", "updater config JSON (paths only, no keys)")
	pending := fs.String("pending", "", "installer pending-release.json to apply")
	var manifest, tree string
	var boot, agent bool
	if name == "recover" {
		fs.BoolVar(&boot, "boot", false, "notify systemd when the agent may start")
		fs.BoolVar(&agent, "agent", false, "defer active transactions to the independent updater")
	}
	if name == "seed" {
		fs.StringVar(&manifest, "manifest", "", "retained signed release envelope")
		fs.StringVar(&tree, "tree", "", "resolved current release directory to verify")
	}
	if err := fs.Parse(args); err != nil {
		return 64
	}
	if *cfgPath == "" {
		fmt.Fprintln(stderr, "fvpn-updater: -config is required")
		return 64
	}
	if name == "apply" && (strings.TrimSpace(*pending) == "" || fs.NArg() != 0) {
		fmt.Fprintln(stderr, "fvpn-updater: apply requires -config and -pending")
		return 64
	}
	if fs.NArg() != 0 || (name != "apply" && *pending != "") || (agent && boot) {
		fmt.Fprintln(stderr, "fvpn-updater: unexpected arguments")
		return 64
	}
	if name == "seed" && (strings.TrimSpace(manifest) == "" || strings.TrimSpace(tree) == "") {
		fmt.Fprintln(stderr, "fvpn-updater: seed requires -config, -manifest and -tree")
		return 64
	}
	cfg, err := updater.LoadConfig(*cfgPath)
	if err != nil {
		configFailed(stderr, *cfgPath, err)
		return 1
	}
	noticeLoopback(stderr, cfg.AllowLoopback)
	if name == "flush" && cfg.ResultURL == "" {
		fmt.Fprintf(stderr, "fvpn-updater: flush sends results to control, and the configuration at %s has no result_url.\n", *cfgPath)
		return 1
	}
	eng, err := cfg.Engine()
	if err != nil {
		engineFailed(stderr, *cfgPath, cfg, err)
		return 1
	}
	defer eng.Close()
	eng.UseLog(slog.New(slog.NewJSONHandler(stderr, nil)))
	ctx := context.Background()
	var runErr error
	switch name {
	case "run":
		runErr = eng.Run(ctx)
	case "recover":
		switch {
		case agent:
			runErr = eng.RecoverAgent(ctx)
		case boot:
			bootCtx, cancel := context.WithTimeout(ctx, bootRecoveryTimeout)
			defer cancel()
			runErr = eng.RecoverBoot(bootCtx, notifyReady)
		default:
			runErr = eng.Recover(ctx)
		}
	case "apply":
		runErr = eng.ApplyPending(ctx, *pending)
	case "seed":
		runErr = eng.Seed(ctx, manifest, tree)
	default:
		runErr = eng.Flush(ctx)
	}
	if runErr != nil && (name == "apply" || !errors.Is(runErr, updater.ErrMembersBlocked)) {
		fmt.Fprintf(stderr, "fvpn-updater: %v\n", runErr)
	}
	return updater.ExitCode(runErr)
}

// Send READY from the main PID of the Type=notify boot service. An absent
// or unreachable manager must fail before any ordered start is attempted.
func notifyReady() error {
	const timeout = 5 * time.Second
	socket := os.Getenv("NOTIFY_SOCKET")
	if socket == "" {
		return errors.New("updater: boot recovery requires NOTIFY_SOCKET")
	}
	conn, err := net.DialTimeout("unixgram", socket, timeout)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetWriteDeadline(time.Now().Add(timeout)); err != nil {
		return err
	}
	_, err = io.WriteString(conn, "READY=1")
	return err
}
