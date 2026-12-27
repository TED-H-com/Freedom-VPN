// Command fvpn-watchdog is the node watchdog (§16.3).
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/enforce"
	"github.com/TED-H-com/Freedom-VPN/node/watchdog"
	"github.com/TED-H-com/Freedom-VPN/pkg/buildinfo"
)

func main() {
	if len(os.Args) < 2 {
		usage(os.Stderr)
		os.Exit(2)
	}
	switch os.Args[1] {
	case "run", "once", "check", "boot-baseline", "verify-enforcement":
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		code := command(ctx, os.Args[1], os.Args[2:], os.Stdout, os.Stderr, deps{
			enforce:  watchdog.SystemEnforcer{},
			executor: enforce.System{},
			log:      slog.New(slog.NewJSONHandler(os.Stderr, nil)),
		})
		stop()
		os.Exit(code)
	case "boot-protocol":
		// The installer probes a verified copy before publishing the units.
		// This reports CLI compatibility only, never enforcement readiness.
		if len(os.Args) != 2 {
			os.Exit(2)
		}
		fmt.Println("fvpn-boot-v1 boot-baseline verify-enforcement")
	case "version":
		fmt.Println(buildinfo.Line("fvpn-watchdog"))
	default:
		usage(os.Stderr)
		os.Exit(2)
	}
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "usage: fvpn-watchdog run|once|check|boot-baseline|verify-enforcement -config path")
	fmt.Fprintln(w, "       fvpn-watchdog version")
}

// deps are what a command reaches outside the process. mono is nil for the
// real monotonic clock.
type deps struct {
	enforce  watchdog.Enforcer
	executor enforce.Executor
	mono     func() (time.Duration, error)
	log      *slog.Logger
}

// Only the two systemd commands require live enforcement for success.
// once can skip a busy lock and check reports even an unhealthy decision.
// Exit 0 means the command did its job, 1 that it could not, 2 a usage error.
func command(ctx context.Context, cmd string, args []string, stdout, stderr io.Writer, d deps) int {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	config := fs.String("config", "", "path to agent.json")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || *config == "" {
		usage(stderr)
		return 2
	}
	cfg, err := watchdog.LoadConfig(*config)
	if err != nil {
		fmt.Fprintf(stderr, "fvpn-watchdog: cannot use the configuration at %s: %s.\n", *config, configWords(err))
		return 1
	}
	bootPath := cfg.BootIDFile
	if bootPath == "" {
		bootPath = watchdog.KernelBootIDPath
	}
	boot, err := watchdog.ReadBootID(cfg.BootIDFile)
	if err != nil {
		fmt.Fprintf(stderr, "fvpn-watchdog: cannot read this boot's id from %s: %s. Without it the watchdog cannot tell this boot's heartbeat from an earlier one.\n",
			bootPath, bootIDWords(err))
		return 1
	}
	w := &watchdog.Watch{Config: cfg, Enforce: d.enforce, BootID: boot, Log: d.log, NowMono: d.mono}
	switch cmd {
	case "boot-baseline", "verify-enforcement":
		if cmd == "boot-baseline" {
			err = w.BootBaseline(ctx, d.executor)
		} else {
			err = w.VerifyEnforcement(ctx, d.executor)
		}
		if err != nil {
			// Command output and local database errors can contain private data.
			fmt.Fprintln(stderr, "fvpn-watchdog: cannot confirm kernel forwarding protection. NetBird must stay stopped.", stepWords(cfg, err))
			return 1
		}
		return 0
	case "check":
		p, err := w.Check(ctx)
		if err != nil {
			fmt.Fprintln(stderr, "fvpn-watchdog: "+stepWords(cfg, err))
			return 1
		}
		fmt.Fprint(stdout, checkLines(cfg, p))
		return 0
	case "once":
		p, err := w.Pass(ctx)
		if err != nil {
			fmt.Fprintln(stderr, "fvpn-watchdog: "+passFailureWords(cfg, p, err))
			return 1
		}
		fmt.Fprintln(stdout, "fvpn-watchdog: "+passWords(cfg, p))
		return 0
	}
	if err := w.Run(ctx); err != nil && ctx.Err() == nil {
		fmt.Fprintln(stderr, "fvpn-watchdog: stopped")
		return 1
	}
	return 0
}
