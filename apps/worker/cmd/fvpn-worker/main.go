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
	"github.com/TED-H-com/Freedom-VPN/internal/preflight"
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
	check := flag.Bool("check-config", false, "validate local configuration and credentials without connecting or starting jobs")
	flag.Parse()
	c, e := config.Load(*file)
	if e != nil {
		return e
	}
	maxConns, e := worker.PoolSize(c.WorkerConcurrency)
	if e != nil {
		return e
	}
	if *check {
		if err := preflight.Database(c); err != nil {
			return err
		}
		live, err := preflight.Domains(c)
		if err != nil {
			return err
		}
		log.Info("local configuration checks passed", "billing_live", live)
		return nil
	}
	log.Info("effective configuration", "config", c.Effective())
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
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
