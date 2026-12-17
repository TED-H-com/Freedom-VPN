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
		if errors.Is(err, errCheckFailed) {
			os.Exit(1)
		}
		var setting interface{ Setting() string }
		if errors.As(err, &setting) {
			log.Error("invalid startup setting", "setting", setting.Setting())
		}
		var budget *worker.PoolBudgetError
		if errors.As(err, &budget) {
			log.Error(budget.Error())
		}
		log.Error("worker stopped", "error_code", "STARTUP_OR_RUNTIME_FAILURE")
		os.Exit(1)
	}
}
func run(log *slog.Logger, out io.Writer) error {
	file := flag.String("config", "", "optional JSON configuration")
	version := flag.Bool("version", false, "print the build and commit, then exit")
	check := flag.Bool("check-config", false, "check the settings and the files they name without the database or the network, print one line per setting, then exit; exit 1 if any check fails")
	flag.Parse()
	if *version {
		_, e := fmt.Fprintln(out, buildinfo.Line("fvpn-worker"))
		return e
	}
	c, e := config.Load(*file)
	if *check {
		return checkConfig(c, e, out)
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
	dsn, e := config.ReadSecret(c.DatabaseURLFile)
	if e != nil {
		return e
	}
	if unverified, e := db.UnverifiedNetworkTransport(dsn); e == nil && unverified {
		log.Warn("database connection can leave this host without verified TLS; for a database on another host use sslmode=verify-full with sslrootcert")
	}
	pool, e := db.Open(ctx, dsn, db.OpenOptions{MaxConns: maxConns})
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

// errCheckFailed ends a -check-config run that printed a failed check. main
// exits 1 for it without the startup failure log line.
var errCheckFailed = errors.New("configuration check failed")

// checkConfig prints worker.CheckConfig's results for the loaded configuration,
// or the one failure when the configuration itself did not load.
func checkConfig(c config.Config, loadErr error, out io.Writer) error {
	results := []startcheck.Result{startcheck.Run("configuration", func() error { return loadErr })}
	if loadErr == nil {
		results = append(results, worker.CheckConfig(context.Background(), c)...)
	}
	failed, e := startcheck.Write(out, "fvpn-worker", results, worker.CheckNotReached)
	if e != nil {
		return e
	}
	if failed > 0 {
		return errCheckFailed
	}
	return nil
}
