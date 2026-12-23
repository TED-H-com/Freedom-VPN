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

	"github.com/TED-H-com/Freedom-VPN/apps/worker"
	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/config/startcheck"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/poolmetrics"
	"github.com/TED-H-com/Freedom-VPN/pkg/buildinfo"
	"github.com/prometheus/client_golang/prometheus"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log, os.Stdout); err != nil {
		if errors.Is(err, errUsage) {
			fmt.Fprintln(os.Stderr, errUsage)
			os.Exit(2)
		}
		if errors.Is(err, errCheckFailed) {
			os.Exit(1)
		}
		logStopped(log, err)
		os.Exit(1)
	}
}

// logStopped logs why the worker stopped without logging err itself: the
// setting that failed its check, the pool budget it exceeded, or the
// listening address it could not use with the setting, the address and the
// reason in words, then the stop.
func logStopped(log *slog.Logger, err error) {
	var setting interface{ Setting() string }
	if errors.As(err, &setting) {
		log.Error("invalid startup setting", "setting", setting.Setting())
	}
	var budget *worker.PoolBudgetError
	if errors.As(err, &budget) {
		log.Error(budget.Error())
	}
	var listen *startcheck.ListenError
	if errors.As(err, &listen) {
		log.Error("listening address unusable", "setting", listen.Setting, "address", config.DisplayAddress(listen.Address), "reason", listen.Reason)
	}
	log.Error("worker stopped", "error_code", "STARTUP_OR_RUNTIME_FAILURE")
}

var errUsage = errors.New("unexpected positional arguments")

func run(log *slog.Logger, out io.Writer) error {
	file := flag.String("config", "", "optional JSON configuration")
	version := flag.Bool("version", false, "print the build and commit, then exit")
	check := flag.Bool("check-config", false, "check the settings and the files they name without the database or the network, print one line per setting, then exit; exit 1 if any check fails")
	connections := flag.Bool("check-connections", false, "run the -check-config checks, then connect to the database, read NetBird's group list and each plan price from Stripe, fetch each active threat feed's source, reach each release storage origin, and open metrics_address and close it, without changing, storing or downloading anything; print one line per check, then exit; exit 1 if any check fails")
	flag.Parse()
	if flag.NArg() != 0 {
		return errUsage
	}
	if *version {
		_, e := fmt.Fprintln(out, buildinfo.Line("fvpn-worker"))
		return e
	}
	c, e := config.Load(*file)
	if *check || *connections {
		return checkConfig(c, e, *connections, out, os.Stderr)
	}
	if e != nil {
		return e
	}
	log.Info("effective configuration", "build", buildinfo.Line("fvpn-worker"), "config", c.Effective())
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	maxConns, e := worker.PoolSize(c.WorkerConcurrency)
	if e != nil {
		return e
	}
	prepared, e := startcheck.StartupDatabaseURL(c.DatabaseURLFile, log, db.OpenOptions{MaxConns: maxConns})
	if e != nil {
		return e
	}
	pool, e := prepared.Open(ctx)
	if e != nil {
		return e
	}
	defer pool.Close()
	metrics := prometheus.NewRegistry()
	if e = poolmetrics.Register(metrics, "fvpn_worker", pool); e != nil {
		return e
	}
	app, e := worker.Open(ctx, worker.Dependencies{Config: c, Pool: pool, Metrics: metrics, Logger: log})
	if e != nil {
		return e
	}
	return app.Run(ctx)
}

// errCheckFailed ends a -check-config or -check-connections run that printed a
// failed check. main exits 1 for it without the startup failure log line.
var errCheckFailed = errors.New("configuration check failed")

// checkConfig prints worker.CheckConfig's results for the loaded configuration,
// or the one failure when the configuration itself did not load. With
// connections it adds worker.CheckConnections's results.
func checkConfig(c config.Config, loadErr error, connections bool, out, diagnostics io.Writer) error {
	results := []startcheck.Result{startcheck.Run("configuration", func() error { return loadErr })}
	notChecked := worker.CheckNotReached
	if loadErr == nil {
		results = append(results, worker.CheckConfig(context.Background(), c)...)
		if connections {
			results = append(results, worker.CheckConnections(context.Background(), c, worker.Clients{}, results...)...)
			notChecked = worker.CheckConnectionsNotReached
		}
	}
	return startcheck.Report(out, diagnostics, "fvpn-worker", results, notChecked, connections, errCheckFailed)
}
