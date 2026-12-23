// Command fvpn-usage-admin provides operator CLI commands for usage ledger recovery
// (freeze, begin-recovery, recovery-status, complete-recovery), operational
// adjustments, projection rebuilds and member drill-down (§15.4, §17.3). Every
// mutating command records an append-only audit row. freeze also sets the worker
// hold (unless it is already set), so a worker started with the restored
// database claims nothing until release-worker. recovery-status exits with
// status 3 when the recovery is not ready yet, and rebuild-projection with --wait
// and projection-rebuild-status exit with status 3 while the rebuild is pending;
// other failures exit with status 1.
//
// The command reads its whole command line before it loads the configuration
// or opens the database. -h, or the help subcommand, prints the usage on
// stderr and exits 0. A command-line mistake (no subcommand or an unknown one,
// a flag the subcommand does not take, a stray argument, or a flag value or
// combination the command refuses) prints the mistake and the usage on stderr
// and exits with status 2, touching nothing.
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
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/signing"
	"github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
)

// usageText lists every subcommand and its flags. TestCLI_UsageListsEverySubcommandAndFlag
// keeps it in step with subcommands.
const usageText = `usage: fvpn-usage-admin -config FILE [-usage-config FILE] SUBCOMMAND [flags]

Restore recovery:
  freeze --actor ID --reason TEXT
      stop central usage ingestion; also sets the worker hold
  begin-recovery --actor ID --reason TEXT [--new-epoch UUID]
                 [--restored-to RFC3339] [--affected-since RFC3339]
      start recovery on the restored database under a new ledger epoch
  recovery-status
      print what complete-recovery still waits for
  complete-recovery --actor ID [--wait DURATION] [--skip-catch-up REASON]
                    [--accept-waiting-node UUID ... --accept-waiting-reason TEXT]
      return the ledger to normal; --wait retries while replay, the
      catch-up or a node has not finished

Worker hold:
  hold-worker --actor ID --reason TEXT
      keep every worker from claiming outbox work
  release-worker --actor ID [--reason TEXT]
      let workers claim outbox work again

Usage records:
  adjust --member-id UUID --period YYYY-MM --upload-bytes N --download-bytes N
         --actor ID --reason TEXT
      add or remove bytes in a member's month with an audited correction
      each delta must be between -9007199254740991 and 9007199254740991
  drill-down --member-id UUID --period YYYY-MM
      print a member's month by node, device and correction
  rebuild-projection --actor ID --reason TEXT [--wait DURATION]
      queue a rebuild of the usage totals for the worker
  projection-rebuild-status --event-id UUID
      print the state of the rebuild that rebuild-projection queued

Exit status: 0 done; 1 refused or failed; 2 command-line mistake, nothing
touched; 3 recovery-status not ready, or a projection rebuild still pending.`

// usageError is a command-line mistake. main prints it with the usage and
// exits 2.
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

// command runs one subcommand whose command line has been read and checked.
type command func(ctx context.Context, svc *usage.Service, stdout io.Writer) error

// subcommand declares one subcommand's flags on fs and returns the function
// that, once fs has parsed the arguments, checks them and builds the command.
type subcommand struct {
	name  string
	flags func(fs *flag.FlagSet) func() (command, error)
}

// subcommands lists every subcommand in the order the usage shows them.
func subcommands() []subcommand {
	return []subcommand{
		{"freeze", freezeFlags},
		{"begin-recovery", beginRecoveryFlags},
		{"recovery-status", recoveryStatusFlags},
		{"complete-recovery", completeRecoveryFlags},
		{"hold-worker", workerHoldFlags(false)},
		{"release-worker", workerHoldFlags(true)},
		{"adjust", adjustFlags},
		{"drill-down", drillDownFlags},
		{"rebuild-projection", rebuildProjectionFlags},
		{"projection-rebuild-status", projectionRebuildStatusFlags},
	}
}

func subcommandNames() string {
	var names []string
	for _, sc := range subcommands() {
		names = append(names, sc.name)
	}
	return strings.Join(names, " | ")
}

func main() {
	ctx := context.Background()
	err := runMain(ctx, os.Args[1:], os.Stdout)
	if code := finish(os.Stderr, err); code != 0 {
		os.Exit(code)
	}
}

// finish prints what stopped the command, with a configuration or secret
// file it could not use and a database statement that failed said in words,
// and returns the exit status: 0 for none or -h, 2 for a usage mistake, 3 for
// recovery-status not ready or a rebuild still pending, 1 otherwise.
func finish(stderr io.Writer, err error) int {
	if err == nil {
		return 0
	}
	if errors.Is(err, flag.ErrHelp) {
		// stdout carries only JSON results, as with the other operator
		// commands' help.
		fmt.Fprintln(stderr, usageText)
		return 0
	}
	fmt.Fprintf(stderr, "fvpn-usage-admin: %s\n", db.StatementWordsIn(config.Words(err), err, "fvpn_recovery"))
	var mistake usageError
	if errors.As(err, &mistake) {
		fmt.Fprintln(stderr, usageText)
		return 2
	}
	var notReady *notReadyError
	var pending *rebuildPendingError
	if errors.As(err, &notReady) || errors.As(err, &pending) {
		return 3
	}
	return 1
}

func runMain(ctx context.Context, args []string, stdout io.Writer) error {
	fs := newFlags("fvpn-usage-admin")
	configFile := fs.String("config", "", "central JSON configuration file")
	usageConfigFile := fs.String("usage-config", "", "optional usage JSON configuration file")
	if err := fs.Parse(args); err != nil {
		return flagError("", err)
	}
	cmd, err := parseCommand(fs.Args())
	if err != nil {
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
		if *usageConfigFile != "" {
			return config.NamedBy(err, "-usage-config")
		}
		return err
	}

	dsn, err := config.ReadSecretSetting("database_url_file", c.DatabaseURLFile)
	if err != nil {
		return err
	}
	pool, err := db.OpenWithReason(ctx, dsn, db.OpenOptions{})
	if err != nil {
		return err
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
	return cmd(ctx, svc, stdout)
}

// Run executes an operator subcommand against the given usage.Service and writes JSON to stdout.
func Run(ctx context.Context, svc *usage.Service, args []string, stdout io.Writer) error {
	cmd, err := parseCommand(args)
	if err != nil {
		return err
	}
	return cmd(ctx, svc, stdout)
}

// parseCommand reads and checks a subcommand's command line without touching
// the database. It returns flag.ErrHelp for -h and the help subcommand, and a
// usageError for a mistake.
func parseCommand(args []string) (command, error) {
	if len(args) == 0 {
		return nil, usageError{"a subcommand is required: " + subcommandNames()}
	}
	sub, rest := args[0], args[1:]
	if sub == "help" {
		return nil, flag.ErrHelp
	}
	for _, sc := range subcommands() {
		if sc.name != sub {
			continue
		}
		fs := newFlags(sub)
		build := sc.flags(fs)
		if err := fs.Parse(rest); err != nil {
			return nil, flagError(sub, err)
		}
		if fs.NArg() != 0 {
			return nil, usageError{fmt.Sprintf("%s: unexpected argument %q", sub, fs.Arg(0))}
		}
		return build()
	}
	return nil, usageError{fmt.Sprintf("unknown subcommand %q (expected %s)", sub, subcommandNames())}
}

func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// flagError turns a flag parse error into flag.ErrHelp for -h and a
// usageError for anything else.
func flagError(sub string, err error) error {
	if errors.Is(err, flag.ErrHelp) {
		return flag.ErrHelp
	}
	if sub == "" {
		return usageError{err.Error()}
	}
	return usageError{sub + ": " + err.Error()}
}

// What each command that changes the ledger says after its connection to the
// database broke or ran out of time once its change may have been sent: the
// change may or may not be kept, and how to tell or what is safe to run.
const (
	freezeUnsure   = "the freeze may have committed. Check recovery-status and the worker hold before taking further action"
	beginUnsure    = "the recovery may or may not have begun, so run recovery-status, which reports the open recovery or says the ledger is not reconciling, before you run begin-recovery again"
	completeUnsure = "the recovery may or may not be complete, so run recovery-status, which says the ledger is normal once the recovery is complete"
	holdReadBack   = "do not retry. Read held, reason, changed_by and updated_at from worker_hold. Compare the operator and change time with the worker.hold and worker.release audit events. Leave any newer hold in place and contact its owner"
	holdUnsure     = "the worker hold may have been set, " + holdReadBack
	releaseUnsure  = "the worker hold may have been cleared, " + holdReadBack
	adjustUnsure   = "the adjustment may or may not be recorded, so run drill-down for the member and month and look for it among the adjustments before you adjust again"
	rebuildUnsure  = "the rebuild may have been queued, do not retry. A completed rebuild can be queued again. Find the usage_ledger.queue_projection_rebuild audit event by actor, reason and time. Run projection-rebuild-status --event-id with its outbox_event_id. If the match is unclear, confirm with the operator before requesting another rebuild"
)

// A lost COMMIT reply can surface as pgx reporting a closed connection.
// Its retry flag covers the last driver operation, not the whole command.
func adviseChange(err error, unsure string) error {
	var connect *pgconn.ConnectError
	if errors.Is(err, pgconn.ErrConnClosed) && !errors.As(err, &connect) {
		return fmt.Errorf("%w; %s", err, unsure)
	}
	return db.Advise(err, unsure)
}

func freezeFlags(fs *flag.FlagSet) func() (command, error) {
	actor := fs.String("actor", "", "actor UUID or identifier")
	reason := fs.String("reason", "", "non-blank freeze reason")
	return func() (command, error) {
		return func(ctx context.Context, svc *usage.Service, stdout io.Writer) error {
			if err := svc.FreezeIngest(ctx, *actor, *reason); err != nil {
				return adviseChange(err, freezeUnsure)
			}
			hold, err := svc.WorkerHold(ctx)
			if err != nil {
				// The freeze is recorded, so this read gets no advice that
				// nothing was changed.
				return fmt.Errorf("freeze: ledger frozen, but reading the worker hold failed: %w", err)
			}
			return writeJSON(stdout, map[string]any{
				"status":      "frozen",
				"actor":       *actor,
				"reason":      *reason,
				"worker_hold": hold,
			})
		}, nil
	}
}

func beginRecoveryFlags(fs *flag.FlagSet) func() (command, error) {
	actor := fs.String("actor", "", "actor UUID or identifier")
	reason := fs.String("reason", "", "non-blank recovery reason")
	newEpochStr := fs.String("new-epoch", "", "optional UUID for new ledger_epoch")
	restoredToStr := fs.String("restored-to", "", "optional RFC3339 timestamp of restored DB snapshot")
	affectedSinceStr := fs.String("affected-since", "", "optional RFC3339 timestamp of earliest affected window")
	return func() (command, error) {
		req := usage.RecoveryRequest{Actor: *actor, Reason: *reason}
		if *newEpochStr != "" {
			id, err := uuid.Parse(*newEpochStr)
			if err != nil {
				return nil, usageError{fmt.Sprintf("begin-recovery: invalid --new-epoch: %v", err)}
			}
			req.NewLedgerEpoch = id
		}
		if *restoredToStr != "" {
			t, err := time.Parse(time.RFC3339, *restoredToStr)
			if err != nil {
				return nil, usageError{fmt.Sprintf("begin-recovery: invalid --restored-to: %v", err)}
			}
			req.RestoredTo = t.UTC()
		}
		if *affectedSinceStr != "" {
			t, err := time.Parse(time.RFC3339, *affectedSinceStr)
			if err != nil {
				return nil, usageError{fmt.Sprintf("begin-recovery: invalid --affected-since: %v", err)}
			}
			req.AffectedSince = t.UTC()
		}
		return func(ctx context.Context, svc *usage.Service, stdout io.Writer) error {
			state, err := svc.BeginRecovery(ctx, req)
			if err != nil {
				return adviseChange(err, beginUnsure)
			}
			return writeJSON(stdout, state)
		}, nil
	}
}

func recoveryStatusFlags(*flag.FlagSet) func() (command, error) {
	return func() (command, error) {
		return func(ctx context.Context, svc *usage.Service, stdout io.Writer) error {
			report, err := svc.RecoveryReadiness(ctx)
			if err != nil {
				return db.Advise(err, "")
			}
			if err := writeJSON(stdout, report); err != nil {
				return err
			}
			if !report.Ready {
				return &notReadyError{waitingFor: report.WaitingFor, nodes: report.NodesWaiting}
			}
			return nil
		}, nil
	}
}

func completeRecoveryFlags(fs *flag.FlagSet) func() (command, error) {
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
	return func() (command, error) {
		if *wait < 0 {
			return nil, usageError{"complete-recovery: --wait must not be negative"}
		}
		if flagSet(fs, "skip-catch-up") && strings.TrimSpace(*skip) == "" {
			return nil, usageError{"complete-recovery: --skip-catch-up needs a non-blank reason"}
		}
		if len(acceptNodes) > 0 && strings.TrimSpace(*acceptReason) == "" {
			return nil, usageError{"complete-recovery: --accept-waiting-node needs --accept-waiting-reason with a non-blank reason"}
		}
		if flagSet(fs, "accept-waiting-reason") && len(acceptNodes) == 0 {
			return nil, usageError{"complete-recovery: --accept-waiting-reason needs at least one --accept-waiting-node"}
		}
		req := usage.CompleteRecoveryRequest{
			Actor: *actor, SkipCatchUpReason: *skip, AcceptWaitingNodes: acceptNodes, AcceptWaitingReason: *acceptReason,
		}
		return func(ctx context.Context, svc *usage.Service, stdout io.Writer) error {
			report, err := completeRecoveryWaiting(ctx, svc, req, *wait)
			if err != nil {
				return adviseChange(err, completeUnsure)
			}
			return writeJSON(stdout, completeRecoveryOutput{Status: "normal", Actor: *actor, RecoveryCompletion: report})
		}, nil
	}
}

// workerHoldFlags builds hold-worker, or release-worker when release is set.
func workerHoldFlags(release bool) func(fs *flag.FlagSet) func() (command, error) {
	return func(fs *flag.FlagSet) func() (command, error) {
		actor := fs.String("actor", "", "actor UUID or identifier")
		reason := fs.String("reason", "", "reason; required to hold")
		return func() (command, error) {
			return func(ctx context.Context, svc *usage.Service, stdout io.Writer) error {
				hold, unsure := svc.HoldWorker, holdUnsure
				if release {
					hold, unsure = svc.ReleaseWorker, releaseUnsure
				}
				state, err := hold(ctx, *actor, *reason)
				if err != nil {
					// A concurrent operator can replace the hold even when
					// our own transaction certainly rolled back.
					var refusal *pgconn.PgError
					if errors.As(err, &refusal) {
						switch refusal.Code {
						case "55P03", "57014", "40001", "40P01":
							return fmt.Errorf("%w; %s", err, holdReadBack)
						}
					}
					return adviseChange(err, unsure)
				}
				return writeJSON(stdout, map[string]any{"worker_hold": state})
			}, nil
		}
	}
}

func adjustFlags(fs *flag.FlagSet) func() (command, error) {
	memberIDStr := fs.String("member-id", "", "member UUID")
	period := fs.String("period", "", "UTC month YYYY-MM")
	upBytes := fs.Int64("upload-bytes", 0, "signed upload byte delta")
	downBytes := fs.Int64("download-bytes", 0, "signed download byte delta")
	actor := fs.String("actor", "", "actor UUID or identifier")
	reason := fs.String("reason", "", "non-blank adjustment reason")
	return func() (command, error) {
		memberID, err := uuid.Parse(*memberIDStr)
		if err != nil {
			return nil, usageError{fmt.Sprintf("adjust: invalid --member-id: %v", err)}
		}
		req := usage.AdjustmentCreate{
			MemberID:      memberID,
			Period:        *period,
			UploadBytes:   *upBytes,
			DownloadBytes: *downBytes,
			Reason:        *reason,
			Actor:         *actor,
		}
		return func(ctx context.Context, svc *usage.Service, stdout io.Writer) error {
			adj, err := svc.CreateAdjustment(ctx, req)
			if err != nil {
				return adviseChange(err, adjustUnsure)
			}
			return writeJSON(stdout, adj)
		}, nil
	}
}

func drillDownFlags(fs *flag.FlagSet) func() (command, error) {
	memberIDStr := fs.String("member-id", "", "member UUID")
	period := fs.String("period", "", "UTC month YYYY-MM")
	return func() (command, error) {
		memberID, err := uuid.Parse(*memberIDStr)
		if err != nil {
			return nil, usageError{fmt.Sprintf("drill-down: invalid --member-id: %v", err)}
		}
		return func(ctx context.Context, svc *usage.Service, stdout io.Writer) error {
			dd, err := svc.GetMemberDrillDown(ctx, memberID, *period)
			if err != nil {
				return db.Advise(err, "")
			}
			return writeJSON(stdout, dd)
		}, nil
	}
}

func rebuildProjectionFlags(fs *flag.FlagSet) func() (command, error) {
	actor := fs.String("actor", "", "actor UUID or identifier")
	reason := fs.String("reason", "", "non-blank reason (audited)")
	wait := fs.Duration("wait", 0, "wait up to this long for the worker to finish the rebuild")
	return func() (command, error) {
		if *wait < 0 {
			return nil, usageError{"rebuild-projection: --wait must not be negative"}
		}
		return func(ctx context.Context, svc *usage.Service, stdout io.Writer) error {
			rb, err := svc.QueueProjectionRebuild(ctx, *actor, *reason)
			if err != nil {
				return adviseChange(err, rebuildUnsure)
			}
			if *wait > 0 {
				if rb, err = waitProjectionRebuild(ctx, svc, rb, *wait); err != nil {
					return fmt.Errorf("rebuild-projection: projection rebuild %s is queued, but reading its state failed: %w; "+
						"run projection-rebuild-status --event-id %s to follow it", rb.EventID, err, rb.EventID)
				}
			}
			if err := writeJSON(stdout, rb); err != nil {
				return err
			}
			return projectionRebuildOutcome(rb, *wait > 0)
		}, nil
	}
}

func projectionRebuildStatusFlags(fs *flag.FlagSet) func() (command, error) {
	eventID := fs.String("event-id", "", "event_id that rebuild-projection printed")
	return func() (command, error) {
		id, err := uuid.Parse(*eventID)
		if err != nil {
			return nil, usageError{fmt.Sprintf("projection-rebuild-status: invalid --event-id: %v", err)}
		}
		return func(ctx context.Context, svc *usage.Service, stdout io.Writer) error {
			rb, err := svc.ProjectionRebuildStatus(ctx, id)
			if err != nil {
				return db.Advise(err, "")
			}
			if err := writeJSON(stdout, rb); err != nil {
				return err
			}
			return projectionRebuildOutcome(rb, true)
		}, nil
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

// projectionRebuildPoll is how often --wait reads the rebuild; tests shorten it.
var projectionRebuildPoll = 2 * time.Second

// projectionRebuildProgress receives rebuild-projection --wait progress lines.
var projectionRebuildProgress io.Writer = os.Stderr

// waitProjectionRebuild reads the queued rebuild until the worker delivers or
// dead-letters it, or wait runs out, and returns the last read.
func waitProjectionRebuild(ctx context.Context, svc *usage.Service, rb usage.ProjectionRebuild, wait time.Duration) (usage.ProjectionRebuild, error) {
	deadline := time.Now().Add(wait)
	var last string
	for rb.State == usage.ProjectionRebuildPending {
		if msg := rebuildWaitingFor(rb); msg != last {
			fmt.Fprintf(projectionRebuildProgress, "rebuild-projection: waiting: %s\n", msg)
			last = msg
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return rb, nil
		}
		timer := time.NewTimer(min(projectionRebuildPoll, remaining))
		select {
		case <-ctx.Done():
			timer.Stop()
			return rb, ctx.Err()
		case <-timer.C:
		}
		next, err := svc.ProjectionRebuildStatus(ctx, rb.EventID)
		if err != nil {
			return rb, err
		}
		next.AlreadyQueued = rb.AlreadyQueued
		rb = next
	}
	return rb, nil
}

// rebuildWaitingFor says why a pending rebuild has not run.
func rebuildWaitingFor(rb usage.ProjectionRebuild) string {
	const held = "the worker hold is set. Before any release, verify changed_by and updated_at in worker_hold with the hold owner"
	if rb.LedgerMode != string(usage.LedgerModeNormal) {
		msg := "the ledger is " + rb.LedgerMode + ". Rebuilds require normal ledger mode"
		if rb.WorkerHeld {
			msg += ". " + held
		}
		return msg
	}
	if rb.WorkerHeld {
		return held
	}
	if rb.Attempt > 0 {
		return fmt.Sprintf("the worker has claimed it %d time(s)", rb.Attempt)
	}
	return "no worker has claimed it yet"
}

// projectionRebuildOutcome turns the rebuild's state into the exit status: a
// dead letter is an error, and a pending rebuild is status 3 when the caller
// waited or asked for the status.
func projectionRebuildOutcome(rb usage.ProjectionRebuild, waited bool) error {
	switch rb.State {
	case usage.ProjectionRebuildDeadLettered:
		return fmt.Errorf("the worker dead-lettered projection rebuild %s (last error %q); the active generation is still %d", rb.EventID, rb.LastError, rb.ActiveGeneration)
	case usage.ProjectionRebuildPending:
		if waited {
			return &rebuildPendingError{msg: rebuildWaitingFor(rb)}
		}
	}
	return nil
}

// rebuildPendingError is the result when a rebuild is still pending; the
// state has already been written to stdout.
type rebuildPendingError struct{ msg string }

func (e *rebuildPendingError) Error() string {
	return "projection rebuild is still pending: " + e.msg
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
