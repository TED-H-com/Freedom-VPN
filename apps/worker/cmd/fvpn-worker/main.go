package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/TED-H-com/Freedom-VPN/apps/worker"
	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/poolmetrics"
	"github.com/TED-H-com/Freedom-VPN/pkg/buildinfo"
	"github.com/prometheus/client_golang/prometheus"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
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
func run(log *slog.Logger) error {
	file := flag.String("config", "", "optional JSON configuration")
	flag.Parse()
	c, e := config.Load(*file)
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
