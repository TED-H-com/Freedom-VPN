// Package db provides transaction primitives for the boundaries in §15.5.
// Callers must not perform network side effects inside retryable transactions.
package db

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/secretfile"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// OpenOptions bounds connection and server work. Zero values select defaults.
type OpenOptions struct {
	MaxConns               int32
	ConnectTimeout         time.Duration
	StatementTimeout       time.Duration
	LockTimeout            time.Duration
	IdleTransactionTimeout time.Duration
	// Tracer, when set, becomes the pool's connection tracer. pgxpool also
	// reports acquires and releases to it when it implements
	// pgxpool.AcquireTracer and pgxpool.ReleaseTracer.
	Tracer pgx.QueryTracer
}

// Open validates configuration and pings before returning. Errors intentionally
// omit driver connection strings, which may contain credentials.
func Open(ctx context.Context, dsn string, opts OpenOptions) (*pgxpool.Pool, error) {
	prepared, err := Prepare(dsn, opts)
	if err != nil {
		return nil, err
	}
	return prepared.Open(ctx)
}

// Prepared owns the parsed connection settings. Checks and dials use the same
// snapshot, even if service files or environment variables change in between.
type Prepared struct {
	cfg *pgxpool.Config
}

// Prepare parses the DSN once without connecting.
func Prepare(dsn string, opts OpenOptions) (*Prepared, error) {
	cfg, err := poolConfig(dsn, opts)
	if err != nil {
		return nil, err
	}
	return &Prepared{cfg: cfg}, nil
}

// Open opens a pool with the checked configuration.
func (p *Prepared) Open(ctx context.Context) (*pgxpool.Pool, error) {
	cfg := p.cfg
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("cannot create database pool")
	}
	pingCtx, cancel := context.WithTimeout(ctx, cfg.ConnConfig.ConnectTimeout)
	defer cancel()
	if err = pool.Ping(pingCtx); err != nil {
		pool.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("database connection failed")
	}
	return pool, nil
}

// poolConfig is the single parser for startup, offline transport validation
// and the single diagnostic connection. Pool options must never reach the
// server as session parameters.
func poolConfig(dsn string, opts OpenOptions) (*pgxpool.Config, error) {
	if opts.MaxConns < 0 || opts.ConnectTimeout < 0 || opts.StatementTimeout < 0 || opts.LockTimeout < 0 || opts.IdleTransactionTimeout < 0 {
		return nil, errors.New("invalid database options")
	}
	if opts.MaxConns == 0 {
		opts.MaxConns = 10
	}
	if opts.ConnectTimeout == 0 {
		opts.ConnectTimeout = DefaultConnectTimeout
	}
	if opts.StatementTimeout == 0 {
		opts.StatementTimeout = 30 * time.Second
	}
	if opts.LockTimeout == 0 {
		opts.LockTimeout = 5 * time.Second
	}
	if opts.IdleTransactionTimeout == 0 {
		opts.IdleTransactionTimeout = 30 * time.Second
	}
	if err := checkPostgresFiles(dsn); err != nil {
		return nil, err
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("invalid database configuration")
	}
	// pgxpool accepts these values but cannot start its maintenance ticker
	// or allocate the connection reserve with them.
	switch {
	case cfg.HealthCheckPeriod <= 0:
		return nil, errors.New("pool_health_check_period must be positive")
	case cfg.MinConns < 0:
		return nil, errors.New("pool_min_conns must be nonnegative")
	case cfg.MinIdleConns < 0:
		return nil, errors.New("pool_min_idle_conns must be nonnegative")
	}
	cfg.MaxConns = opts.MaxConns
	cfg.ConnConfig.ConnectTimeout = opts.ConnectTimeout
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.MaxConnLifetime = time.Hour
	cfg.MaxConnLifetimeJitter = 5 * time.Minute
	for key, value := range map[string]time.Duration{"statement_timeout": opts.StatementTimeout, "lock_timeout": opts.LockTimeout, "idle_in_transaction_session_timeout": opts.IdleTransactionTimeout} {
		cfg.ConnConfig.RuntimeParams[key] = strconv.FormatInt(max(1, value.Milliseconds()), 10)
	}
	cfg.ConnConfig.RuntimeParams["timezone"] = "UTC"
	if opts.Tracer != nil {
		cfg.ConnConfig.Tracer = opts.Tracer
	}
	ConfigureUTC(cfg)
	return cfg, nil
}

// ConfigureUTC makes every new pool connection scan scalar timestamptz values in UTC
// (§14.1). The server's timezone setting alone does not affect binary decoding.
// Call this before creating the pool. Any existing AfterConnect runs first; its
// errors are preserved, and UTC registration follows only if it succeeds.
// Ranges and multiranges of timestamptz resolve their bounds through the
// connection's type map, so they scan in UTC.
// Arrays of timestamptz retain pgx's default element codec: elements scanned into
// pgtype.Timestamptz or another pgtype.TimestamptzScanner can use the local zone,
// while elements scanned into time.Time use the connection's map and scan in UTC.
// No product query scans timestamptz arrays.
func ConfigureUTC(cfg *pgxpool.Config) {
	afterConnect := cfg.AfterConnect
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		if afterConnect != nil {
			if err := afterConnect(ctx, conn); err != nil {
				return err
			}
		}
		conn.TypeMap().RegisterType(&pgtype.Type{
			Name:  "timestamptz",
			OID:   pgtype.TimestamptzOID,
			Codec: &pgtype.TimestamptzCodec{ScanLocation: time.UTC},
		})
		return nil
	}
}

// checkPostgresFiles guards against accidental FIFOs and oversized inputs.
// pgx receives the original DSN. A mistake locating a file can miss a check
// but cannot change the server, credentials or trust settings.
// Replacement between this check and pgx's own read is not detected. The
// operator controls these paths and the DSN in the same configuration directory.
func checkPostgresFiles(dsn string) error {
	explicit := fileOptions(dsn)
	if explicit == nil {
		return nil // Leave syntax errors to pgx.
	}
	opts := map[string]string{}
	if home, err := os.UserHomeDir(); err == nil {
		opts["passfile"] = filepath.Join(home, ".pgpass")
		opts["servicefile"] = filepath.Join(home, ".pg_service.conf")
		dir := filepath.Join(home, ".postgresql")
		for k, name := range map[string]string{"sslcert": "postgresql.crt", "sslkey": "postgresql.key", "sslrootcert": "root.crt"} {
			path := filepath.Join(dir, name)
			if _, err := os.Stat(path); err == nil {
				opts[k] = path
			}
		}
		// pgx uses the default client certificate and key only as a pair.
		if opts["sslcert"] == "" || opts["sslkey"] == "" {
			delete(opts, "sslcert")
			delete(opts, "sslkey")
		}
	}
	for _, k := range []string{"service", "servicefile", "host", "password", "passfile", "sslmode", "sslcert", "sslkey", "sslrootcert"} {
		if v := os.Getenv("PG" + strings.ToUpper(k)); v != "" {
			opts[k] = v
		}
	}
	// The DSN selects the service over the environment, and overrides
	// individual settings from the selected section.
	maps.Copy(opts, explicit)
	if service, ok := opts["service"]; ok {
		b, err := checkPostgresFile("servicefile", opts["servicefile"])
		if err != nil || b == nil {
			return err
		}
		section := serviceFileOptions(b, service)
		clear(b)
		if section == nil {
			return nil
		}
		maps.Copy(opts, section)
		maps.Copy(opts, explicit)
	}
	var defaultHost string
	for host := range strings.SplitSeq(opts["host"], ",") {
		if host == "" {
			if defaultHost == "" {
				defaultHost = postgresDefaultHost()
			}
			host = defaultHost
		}
		if network, _ := pgconn.NetworkAddress(host, 5432); network != "unix" {
			if err := checkPostgresTLSFiles(opts); err != nil {
				return err
			}
			break
		}
	}
	// pgx consults the password file even for a Unix socket.
	if opts["password"] == "" {
		return checkPostgresPasswordFile(opts["passfile"])
	}
	return nil
}

// pgx v5.11 resolves each empty host with pgconn.defaultHost, even in a list.
func postgresDefaultHost() string {
	if runtime.GOOS != "windows" {
		for _, path := range []string{"/var/run/postgresql", "/private/tmp", "/tmp"} {
			if _, err := os.Stat(path); err == nil {
				return path
			}
		}
	}
	return "localhost"
}

func checkPostgresTLSFiles(opts map[string]string) error {
	// pgx v5.11 reads the root CA before switching on sslmode. "system"
	// forces verify-full. Only the client pair is skipped under disable.
	if opts["sslrootcert"] != "system" {
		b, err := checkPostgresFile("sslrootcert", opts["sslrootcert"])
		clear(b)
		if err != nil || opts["sslmode"] == "disable" {
			return err
		}
	}
	for _, k := range []string{"sslcert", "sslkey"} {
		b, err := checkPostgresFile(k, opts[k])
		clear(b)
		if err != nil {
			return err
		}
	}
	return nil
}

const postgresFileLimit = 1 << 20

// pgx ignores password file errors. Inspect the opened descriptor without
// reading credentials or probing devices. Leave other file types to pgx.
func checkPostgresPasswordFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil
	}
	if info.Mode()&os.ModeNamedPipe != 0 {
		return errors.New("passfile must not be a named pipe")
	}
	if info.Mode().IsRegular() && info.Size() > postgresFileLimit {
		return errors.New("passfile exceeds 1 MiB")
	}
	return nil
}

// Leave missing files and other read errors to pgx's usual redacted error.
func checkPostgresFile(setting, path string) ([]byte, error) {
	if path == "" {
		return nil, nil
	}
	b, err := secretfile.Read(path, postgresFileLimit, 0)
	if errors.Is(err, secretfile.ErrTooLarge) || errors.Is(err, secretfile.ErrNotRegular) || errors.Is(err, syscall.EISDIR) {
		return nil, fmt.Errorf("%s must be a regular file of at most 1 MiB", setting)
	}
	return b, nil
}

// pgservicefile uses the last matching section and the last value of each key.
func serviceFileOptions(data []byte, service string) map[string]string {
	var section map[string]string
	selected := false
	for raw := range bytes.Lines(data) {
		line := strings.TrimSpace(string(raw))
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			selected = line[1:len(line)-1] == service
			if selected {
				section = make(map[string]string)
			}
		} else if selected {
			key, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			key = strings.TrimSpace(key)
			switch key {
			case "host", "password", "passfile", "sslmode", "sslrootcert", "sslcert", "sslkey":
				section[key] = strings.TrimSpace(v)
			}
		}
	}
	return section
}

// fileOptions locates file settings without asking pgx to open files.
// In PostgreSQL URIs a plus is literal. In quoted and unquoted keyword
// values a backslash escapes the next byte.
func fileOptions(dsn string) map[string]string {
	options := make(map[string]string)
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		_, rest, _ := strings.Cut(dsn, "://")
		if i := strings.IndexAny(rest, "@/"); i >= 0 && rest[i] == '@' {
			// Empty userinfo passwords leave lower-priority settings in
			// effect. A later password query parameter can clear them.
			if _, password, _ := strings.Cut(rest[:i], ":"); password != "" {
				options["password"] = strings.Trim(password, " ")
			}
			rest = rest[i+1:]
		}
		base, query, _ := strings.Cut(rest, "?")
		authority, _, _ := strings.Cut(base, "/")
		// pgx strips ports before decoding the joined host list. A lone
		// :port leaves the service or environment host in effect.
		hosts := strings.Split(authority, ",")
		for i, entry := range hosts {
			if bracketed, ok := strings.CutPrefix(entry, "["); ok {
				host, _, closed := strings.Cut(bracketed, "]")
				if !closed {
					// A delimiter inside brackets can change where pgx
					// finds the query. Leave the whole URI to the driver.
					return nil
				}
				hosts[i] = host
			} else {
				hosts[i], _, _ = strings.Cut(entry, ":")
			}
		}
		if list := strings.Join(hosts, ","); list != "" {
			host, err := url.PathUnescape(strings.Trim(list, " "))
			if err != nil {
				return nil
			}
			options["host"] = host
		}
		sslLast := false
		for query != "" {
			var pair string
			pair, query, _ = strings.Cut(query, "&")
			k, v, _ := strings.Cut(pair, "=")
			key, err := url.PathUnescape(strings.Trim(k, " "))
			if err != nil {
				return nil
			}
			value, err := url.PathUnescape(strings.Trim(v, " "))
			if err != nil {
				return nil
			}
			options[key] = value
			if key == "ssl" || key == "sslmode" {
				sslLast = key == "ssl"
			}
		}
		if sslLast && options["ssl"] == "true" {
			options["sslmode"] = "require"
		}
		return options
	}
	const space = " \t\n\r\v\f"
	for s := strings.TrimLeft(dsn, space); s != ""; s = strings.TrimLeft(s, space) {
		k, rest, ok := strings.Cut(s, "=")
		if !ok {
			return nil
		}
		s = strings.TrimLeft(rest, space)
		quoted := strings.HasPrefix(s, "'")
		if quoted {
			s = s[1:]
		}
		var v strings.Builder
		for len(s) > 0 {
			if quoted && s[0] == '\'' {
				quoted = false
				s = s[1:]
				break
			}
			if !quoted && strings.IndexByte(space, s[0]) >= 0 {
				break
			}
			if s[0] == '\\' {
				s = s[1:]
				if len(s) == 0 {
					break
				}
			}
			v.WriteByte(s[0])
			s = s[1:]
		}
		if quoted {
			return nil
		}
		options[strings.Trim(k, space)] = v.String()
	}
	return options
}
