// Command fvpn-agent is the exit-node agent (§5, §16.3).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/agent"
	"github.com/TED-H-com/Freedom-VPN/node/agent/reenrollment"
	"github.com/TED-H-com/Freedom-VPN/pkg/buildinfo"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case reenrollment.ProtocolCommand:
		if len(os.Args) != 2 {
			usage()
			os.Exit(2)
		}
		fmt.Print(reenrollment.ProtocolReply)
	case "enroll":
		os.Exit(enroll(os.Args[2:], os.Stderr))
	case "run":
		os.Exit(run(os.Args[2:], true))
	case "step":
		os.Exit(run(os.Args[2:], false))
	case "version":
		// The release this node runs is agent_release in agent.json, which the
		// node reports to control; this names the build of the binary itself.
		fmt.Println(buildinfo.Line("fvpn-agent"))
	case "usage":
		os.Exit(usageCommand(os.Args[2:]))
	case "status":
		os.Exit(statusCommand(os.Args[2:], os.Stdout, os.Stderr, time.Now))
	default:
		usage()
		os.Exit(2)
	}
}

func usage() { usageTo(os.Stderr) }

func usageTo(w io.Writer) {
	fmt.Fprintln(w, "usage: fvpn-agent enroll -config path -token-file path|-")
	fmt.Fprintln(w, "       fvpn-agent run|step -config path")
	fmt.Fprintln(w, "       fvpn-agent usage snapshot -config path [-json]")
	fmt.Fprintln(w, "       fvpn-agent status -config path")
	fmt.Fprintln(w, "       fvpn-agent version")
}

func enroll(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("enroll", flag.ContinueOnError)
	config := fs.String("config", "", "path to agent.json")
	tokenFile := fs.String("token-file", "", "enrollment token file, or - for stdin")
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *config == "" || *tokenFile == "" {
		usageTo(stderr)
		return 2
	}
	// The token is read from the file or stdin only. The environment is ignored (§6.1).
	token, err := agent.ReadToken(*tokenFile)
	if err != nil {
		fmt.Fprintln(stderr, tokenWords(*tokenFile, err))
		return 1
	}
	eng, err := open(*config)
	if err != nil {
		return openFailed(stderr, err)
	}
	defer eng.Close()
	if err := eng.Enroll(context.Background(), token); err != nil {
		// The reason names control's error code or the kind of network
		// failure, never the token (§6.1).
		fmt.Fprintln(stderr, "fvpn-agent: enrollment failed:", agent.EnrollFailure(err))
		return 1
	}
	if err := agent.NeutralizeToken(*tokenFile); err != nil {
		fmt.Fprintln(stderr, neutralizeWords(*tokenFile, err))
		return 1
	}
	return 0
}

type runEngine interface {
	Run(context.Context) error
	Boot(context.Context) error
	Step(context.Context) error
	Close() error
}

func run(args []string, loop bool) int {
	return runWithOpen(args, loop, func(path string) (runEngine, error) { return open(path) })
}

func runWithOpen(args []string, loop bool, open func(string) (runEngine, error)) int {
	// Cover startup too, and retain signal handling until Close has completed.
	// Supervisors may send another TERM while the local checkpoint is running.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	config := fs.String("config", "", "path to agent.json")
	fs.SetOutput(os.Stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *config == "" {
		usage()
		return 2
	}
	eng, err := open(*config)
	if loop && errors.Is(err, agent.ErrRetiring) {
		// The installer explicitly starts us after reenrollment. Avoid
		// exhausting systemd's restart limit before that activation.
		fmt.Fprintf(os.Stderr, "fvpn-agent: %s.\n", trimAgent(err.Error()))
		return 0
	}
	if err != nil {
		return openFailed(os.Stderr, err)
	}
	defer eng.Close()
	if loop {
		if err := eng.Run(ctx); err != nil && (errors.Is(err, agent.ErrBoot) || ctx.Err() == nil || !errors.Is(err, ctx.Err())) {
			fmt.Fprintln(os.Stderr, "fvpn-agent:", err.Error())
			return 1
		}
		return 0
	}
	if err := eng.Boot(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "fvpn-agent:", err.Error())
		return 1
	}
	if err := eng.Step(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "fvpn-agent:", err.Error())
		return 1
	}
	return 0
}

// open loads agent.json and starts the agent. A configuration it cannot
// use comes back as a configError naming the file; a start failure comes
// back as the agent's StartError.
func open(path string) (*agent.Engine, error) {
	cfg, err := agent.LoadConfig(path)
	if err != nil {
		return nil, &configError{path: path, err: err}
	}
	noticeTestMode(cfg.TestMode)
	log := slog.New(agent.RedactHandler{Next: slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})})
	return agent.Start(agent.Options{Config: cfg, Log: log})
}
