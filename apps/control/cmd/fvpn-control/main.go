package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/TED-H-com/Freedom-VPN/apps/control"
	"github.com/TED-H-com/Freedom-VPN/internal/auth"
	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/poolmetrics"
	"github.com/prometheus/client_golang/prometheus"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		var setting interface{ Setting() string }
		if errors.As(err, &setting) {
			log.Error("invalid startup setting", "setting", setting.Setting())
		}
		log.Error("control stopped", "error_code", "STARTUP_OR_RUNTIME_FAILURE")
		os.Exit(1)
	}
}
func run(log *slog.Logger) error {
	file := flag.String("config", "", "optional JSON configuration")
	migrate := flag.Bool("migrate-on-start", false, "apply embedded migrations before serving")
	check := flag.Bool("check-config", false, "validate local configuration and credentials without connecting or migrating")
	flag.Parse()
	c, e := config.Load(*file)
	if e != nil {
		return e
	}
	if *check {
		live, err := control.CheckConfig(c)
		if err != nil {
			return err
		}
		log.Info("local configuration checks passed", "billing_live", live)
		return nil
	}
	if *migrate {
		c.MigrateOnStart = true
	}
	if e = c.ValidateControl(); e != nil {
		return e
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
	poolOptions, e := control.PoolOptions(c)
	if e != nil {
		return e
	}
	pool, e := db.Open(ctx, dsn, poolOptions)
	if e != nil {
		return e
	}
	defer pool.Close()
	if c.MigrateOnStart {
		if e = db.Migrate(ctx, pool); e != nil {
			return e
		}
	}
	secret := ""
	if c.OIDCSecretFile != "" {
		secret, e = config.ReadSecret(c.OIDCSecretFile)
		if e != nil {
			return e
		}
	}
	store := auth.PostgresStore{Pool: pool}
	browser, e := auth.NewBrowser(ctx, auth.BrowserConfig{Issuer: c.OIDCIssuer, ClientID: c.OIDCClientID, ClientSecret: secret, Origin: c.PublicOrigin, AdminClaim: c.AdminClaim, AdminValue: c.AdminValue, MFAAMR: c.MFAAMR, MFAACR: c.MFAACR, Idle: time.Duration(c.SessionIdleSeconds) * time.Second, Absolute: time.Duration(c.SessionAbsoluteSeconds) * time.Second, LoginTTL: time.Duration(c.LoginTTLSeconds) * time.Second, RecentAuth: time.Duration(c.RecentAuthSeconds) * time.Second, SubjectPerMinute: c.LoginSubjectPerMinute, MaxRatePrincipals: c.MaxRatePrincipals}, store, nil)
	if e != nil {
		return e
	}
	metrics := prometheus.NewRegistry()
	if e = poolmetrics.Register(metrics, "fvpn_control", pool); e != nil {
		return e
	}
	app, e := control.Servers(ctx, control.Dependencies{Config: c, Pool: pool, Browser: browser, Metrics: metrics, Logger: log})
	if e != nil {
		return e
	}
	return control.Run(ctx, app)
}
