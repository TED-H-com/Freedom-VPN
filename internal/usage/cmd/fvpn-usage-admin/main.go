// Command fvpn-usage-admin provides operator CLI commands for usage ledger recovery
// (freeze, begin-recovery, recovery-status, complete-recovery), operational
// adjustments, and member drill-down (§15.4, §17.3). Every mutating command records
// an append-only audit row. recovery-status exits with status 3 when the recovery
// is not ready yet; other failures exit with status 1.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/signing"
	"github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
)

func main() {
	ctx := context.Background()
	if err := runMain(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "fvpn-usage-admin: %v\n", err)
		var notReady *notReadyError
		if errors.As(err, &notReady) {
			os.Exit(3)
		}
		os.Exit(1)
	}
}

func runMain(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("fvpn-usage-admin", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	configFile := fs.String("config", "", "central JSON configuration file")
	usageConfigFile := fs.String("usage-config", "", "optional usage JSON configuration file")
	if err := fs.Parse(args); err != nil {
		return err
	}

	c, err := config.Load(*configFile)
	if err != nil {
		return err
	}
	if err := config.ValidateUsageCentralBounds(c); err != nil {
		return err
	}
	usagePath := c.UsageConfigFile
	if *usageConfigFile != "" {
		usagePath = *usageConfigFile
	}
	uCfg, err := config.LoadUsage(usagePath)
	if err != nil {
		return err
	}

	dsn, err := config.ReadSecret(c.DatabaseURLFile)
	if err != nil {
		return err
	}
	pool, err := db.Open(ctx, dsn, db.OpenOptions{})
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer pool.Close()

	prov, err := signing.OpenFileProvider(uCfg.SigningConfigFile)
	if err != nil {
		return &config.SettingError{Name: "signing_config_file", Err: err}
	}

	ps := usage.NewProviderSigner(prov)
	svc, err := usage.NewService(usage.Config{
		Pool:              pool,
		Signer:            ps,
		LedgerEpochSigner: ps,
	})
	if err != nil {
		return err
	}
	return Run(ctx, svc, fs.Args(), stdout)
}

// Run executes an operator subcommand against the given usage.Service and writes JSON to stdout.
func Run(ctx context.Context, svc *usage.Service, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New("subcommand required: freeze | begin-recovery | recovery-status | complete-recovery | hold-worker | release-worker | adjust | drill-down")
	}
	sub := args[0]
	rest := args[1:]

	switch sub {
	case "freeze":
		fs := flag.NewFlagSet("freeze", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		actor := fs.String("actor", "", "actor UUID or identifier")
		reason := fs.String("reason", "", "non-blank freeze reason")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if err := svc.FreezeIngest(ctx, *actor, *reason); err != nil {
			return err
		}
		return writeJSON(stdout, map[string]any{
			"status": "frozen",
			"actor":  *actor,
			"reason": *reason,
		})

	case "begin-recovery":
		fs := flag.NewFlagSet("begin-recovery", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		actor := fs.String("actor", "", "actor UUID or identifier")
		reason := fs.String("reason", "", "non-blank recovery reason")
		newEpochStr := fs.String("new-epoch", "", "optional UUID for new ledger_epoch")
		restoredToStr := fs.String("restored-to", "", "optional RFC3339 timestamp of restored DB snapshot")
		affectedSinceStr := fs.String("affected-since", "", "optional RFC3339 timestamp of earliest affected window")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		var req usage.RecoveryRequest
		req.Actor = *actor
		req.Reason = *reason
		if *newEpochStr != "" {
			id, err := uuid.Parse(*newEpochStr)
			if err != nil {
				return fmt.Errorf("invalid --new-epoch: %w", err)
			}
			req.NewLedgerEpoch = id
		}
		if *restoredToStr != "" {
			t, err := time.Parse(time.RFC3339, *restoredToStr)
			if err != nil {
				return fmt.Errorf("invalid --restored-to: %w", err)
			}
			req.RestoredTo = t.UTC()
		}
		if *affectedSinceStr != "" {
			t, err := time.Parse(time.RFC3339, *affectedSinceStr)
			if err != nil {
				return fmt.Errorf("invalid --affected-since: %w", err)
			}
			req.AffectedSince = t.UTC()
		}
		state, err := svc.BeginRecovery(ctx, req)
		if err != nil {
			return err
		}
		return writeJSON(stdout, state)

	case "recovery-status":
		fs := flag.NewFlagSet("recovery-status", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return fmt.Errorf("recovery-status: unexpected argument %q", fs.Arg(0))
		}
		report, err := svc.RecoveryReadiness(ctx)
		if err != nil {
			return err
		}
		if err := writeJSON(stdout, report); err != nil {
			return err
		}
		if !report.Ready {
			return &notReadyError{waitingFor: report.WaitingFor, nodes: report.NodesWaiting}
		}
		return nil

	case "complete-recovery":
		fs := flag.NewFlagSet("complete-recovery", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		actor := fs.String("actor", "", "actor UUID or identifier")
		skip := fs.String("skip-catch-up", "", "reason to complete without waiting for the recovery catch-up runs (audited)")
		wait := fs.Duration("wait", 0, "keep retrying for up to this long while replay, catch-up or a node has not finished")
		var acceptNodes []uuid.UUID
		fs.Func("accept-waiting-node", "node ID to complete with while it still waits; repeat for each node (audited)", func(v string) error {
			id, err := uuid.Parse(strings.TrimSpace(v))
			if err != nil {
				return fmt.Errorf("invalid node ID %q: %w", v, err)
			}
			acceptNodes = append(acceptNodes, id)
			return nil
		})
		acceptReason := fs.String("accept-waiting-reason", "", "reason for completing with the --accept-waiting-node nodes still waiting (audited)")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return fmt.Errorf("complete-recovery: unexpected argument %q", fs.Arg(0))
		}
		if *wait < 0 {
			return errors.New("--wait must not be negative")
		}
		if flagSet(fs, "skip-catch-up") && strings.TrimSpace(*skip) == "" {
			return errors.New("--skip-catch-up needs a non-blank reason")
		}
		if len(acceptNodes) > 0 && strings.TrimSpace(*acceptReason) == "" {
			return errors.New("--accept-waiting-node needs --accept-waiting-reason with a non-blank reason")
		}
		if flagSet(fs, "accept-waiting-reason") && len(acceptNodes) == 0 {
			return errors.New("--accept-waiting-reason needs at least one --accept-waiting-node")
		}
		report, err := completeRecoveryWaiting(ctx, svc, usage.CompleteRecoveryRequest{
			Actor: *actor, SkipCatchUpReason: *skip, AcceptWaitingNodes: acceptNodes, AcceptWaitingReason: *acceptReason,
		}, *wait)
		if err != nil {
			return err
		}
		return writeJSON(stdout, completeRecoveryOutput{Status: "normal", Actor: *actor, RecoveryCompletion: report})

	case "hold-worker", "release-worker":
		fs := flag.NewFlagSet(sub, flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		actor := fs.String("actor", "", "actor UUID or identifier")
		reason := fs.String("reason", "", "reason; required to hold")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return fmt.Errorf("%s: unexpected argument %q", sub, fs.Arg(0))
		}
		hold := svc.HoldWorker
		if sub == "release-worker" {
			hold = svc.ReleaseWorker
		}
		state, err := hold(ctx, *actor, *reason)
		if err != nil {
			return err
		}
		return writeJSON(stdout, map[string]any{"worker_hold": state})

	case "adjust":
		fs := flag.NewFlagSet("adjust", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		memberIDStr := fs.String("member-id", "", "member UUID")
		period := fs.String("period", "", "UTC month YYYY-MM")
		upBytes := fs.Int64("upload-bytes", 0, "signed upload byte delta")
		downBytes := fs.Int64("download-bytes", 0, "signed download byte delta")
		actor := fs.String("actor", "", "actor UUID or identifier")
		reason := fs.String("reason", "", "non-blank adjustment reason")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		memberID, err := uuid.Parse(*memberIDStr)
		if err != nil {
			return fmt.Errorf("invalid --member-id: %w", err)
		}
		adj, err := svc.CreateAdjustment(ctx, usage.AdjustmentCreate{
			MemberID:      memberID,
			Period:        *period,
			UploadBytes:   *upBytes,
			DownloadBytes: *downBytes,
			Reason:        *reason,
			Actor:         *actor,
		})
		if err != nil {
			return err
		}
		return writeJSON(stdout, adj)

	case "drill-down":
		fs := flag.NewFlagSet("drill-down", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		memberIDStr := fs.String("member-id", "", "member UUID")
		period := fs.String("period", "", "UTC month YYYY-MM")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		memberID, err := uuid.Parse(*memberIDStr)
		if err != nil {
			return fmt.Errorf("invalid --member-id: %w", err)
		}
		dd, err := svc.GetMemberDrillDown(ctx, memberID, *period)
		if err != nil {
			return err
		}
		return writeJSON(stdout, dd)

	default:
		return fmt.Errorf("unknown subcommand %q (expected freeze | begin-recovery | complete-recovery | hold-worker | release-worker | adjust | drill-down)", sub)
	}
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// completeRecoveryOutput is complete-recovery's JSON result.
type completeRecoveryOutput struct {
	Status string `json:"status"`
	Actor  string `json:"actor"`
	usage.RecoveryCompletion
}

// completeRecoveryPoll is how often --wait retries complete-recovery.
var completeRecoveryPoll = 5 * time.Second

// completeRecoveryProgress receives a line each time --wait sees a new reason
// to keep waiting.
var completeRecoveryProgress io.Writer = os.Stderr

// completeRecoveryWaiting retries complete-recovery for up to wait while it is
// refused only because replay, the recovery catch-up or a serving node it was
// not told to accept has not finished. Any other refusal, and the last refusal
// when wait runs out, is returned as is.
func completeRecoveryWaiting(ctx context.Context, svc *usage.Service, req usage.CompleteRecoveryRequest, wait time.Duration) (usage.RecoveryCompletion, error) {
	deadline := time.Now().Add(wait)
	var last string
	for {
		report, err := svc.CompleteRecoveryWithReport(ctx, req)
		if err == nil || !waitingForRecovery(err) {
			return report, err
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			if wait > 0 {
				return report, fmt.Errorf("still refused after waiting %s: %w", wait, err)
			}
			return report, err
		}
		if msg := err.Error(); msg != last {
			fmt.Fprintf(completeRecoveryProgress, "complete-recovery: waiting: %s\n", msg)
			last = msg
		}
		timer := time.NewTimer(min(completeRecoveryPoll, remaining))
		select {
		case <-ctx.Done():
			timer.Stop()
			return usage.RecoveryCompletion{}, errors.Join(ctx.Err(), err)
		case <-timer.C:
		}
	}
}

// notReadyError is recovery-status's result when something still waits; the
// report has already been written to stdout.
type notReadyError struct {
	waitingFor []string
	nodes      int
}

func (e *notReadyError) Error() string {
	msg := "recovery is not ready: waiting for " + strings.Join(e.waitingFor, ", ")
	if e.nodes == 1 {
		return msg + " (1 node waiting)"
	}
	if e.nodes > 1 {
		return fmt.Sprintf("%s (%d nodes waiting)", msg, e.nodes)
	}
	return msg
}

// waitingForRecovery reports whether complete-recovery was refused because
// replay, the recovery catch-up or a serving node has not finished yet.
func waitingForRecovery(err error) bool {
	var ae *apierr.Error
	if !errors.As(err, &ae) || ae.Code != apierr.StateConflict {
		return false
	}
	switch ae.Details["waiting_for"] {
	case "replay", "catch_up", "nodes":
		return true
	}
	return false
}

func flagSet(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			set = true
		}
	})
	return set
}
