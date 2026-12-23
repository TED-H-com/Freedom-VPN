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

	"github.com/TED-H-com/Freedom-VPN/apps/control"
	"github.com/TED-H-com/Freedom-VPN/internal/auth"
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

// logStopped logs why control stopped without logging err itself: the
// setting that failed its check, or the listening address it could not use
// with the setting, the address and the reason in words, then the stop.
func logStopped(log *slog.Logger, err error) {
	var setting interface{ Setting() string }
	if errors.As(err, &setting) {
		log.Error("invalid startup setting", "setting", setting.Setting())
	}
	var listen *startcheck.ListenError
	if errors.As(err, &listen) {
		log.Error("listening address unusable", "setting", listen.Setting, "address", config.DisplayAddress(listen.Address), "reason", listen.Reason)
	}
	log.Error("control stopped", "error_code", "STARTUP_OR_RUNTIME_FAILURE")
}

var errUsage = errors.New("unexpected positional arguments")

func run(log *slog.Logger, out io.Writer) error {
	file := flag.String("config", "", "optional JSON configuration")
	version := flag.Bool("version", false, "print the build and commit, then exit")
	check := flag.Bool("check-config", false, "check the settings and the files they name without the database or the network, print one line per setting, then exit; exit 1 if any check fails")
	connections := flag.Bool("check-connections", false, "run the -check-config checks, then connect to the database and read the identity provider's discovery document and each plan price from Stripe, and open each listening address and close it, without changing anything; print one line per check, then exit; exit 1 if any check fails")
	migrate := flag.Bool("migrate-on-start", false, "apply embedded migrations before serving")
	flag.Parse()
	if flag.NArg() != 0 {
		return errUsage
	}
	if *version {
		_, e := fmt.Fprintln(out, buildinfo.Line("fvpn-control"))
		return e
	}
	c, e := config.Load(*file)
	if *check || *connections {
		return checkConfig(c, e, *connections, out, os.Stderr)
	}
	if e != nil {
		return e
	}
	if *migrate {
		c.MigrateOnStart = true
	}
	if e = c.ValidateControl(); e != nil {
		return e
	}
	log.Info("effective configuration", "build", buildinfo.Line("fvpn-control"), "config", c.Effective())
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	poolOptions, e := control.PoolOptions(c)
	if e != nil {
		return e
	}
	prepared, e := startcheck.StartupDatabaseURL(c.DatabaseURLFile, log, poolOptions)
	if e != nil {
		return e
	}
	pool, e := prepared.Open(ctx)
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
		secret, e = config.ReadSecretSetting("oidc_secret_file", c.OIDCSecretFile)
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

// errCheckFailed ends a -check-config or -check-connections run that printed a
// failed check. main exits 1 for it without the startup failure log line.
var errCheckFailed = errors.New("configuration check failed")

// checkConfig prints control.CheckConfig's results for the loaded configuration,
// or the one failure when the configuration itself did not load. With
// connections it adds control.CheckConnections's results.
func checkConfig(c config.Config, loadErr error, connections bool, out, diagnostics io.Writer) error {
	results := []startcheck.Result{startcheck.Run("configuration", func() error { return loadErr })}
	notChecked := control.CheckNotReached
	if loadErr == nil {
		results = append(results, control.CheckConfig(context.Background(), c)...)
		if connections {
			results = append(results, control.CheckConnections(context.Background(), c, nil, nil, results...)...)
			notChecked = control.CheckConnectionsNotReached
		}
	}
	return startcheck.Report(out, diagnostics, "fvpn-control", results, notChecked, connections, errCheckFailed)
}
