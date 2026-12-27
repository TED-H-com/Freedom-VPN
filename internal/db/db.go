// Package db provides transaction primitives for the boundaries in §15.5.
// Callers must not perform network side effects inside retryable transactions.
package db

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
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
	cfg, err := parsePostgresConfig(dsn, pgxpool.ParseConfig)
	if err != nil {
		return nil, err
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

// pgx opens paths itself. Check the selected files immediately before and
// after parsing, without rewriting the DSN or replacing Go's system trust pool.
// These checks detect persistent replacements, not a swap and restore. A FIFO
// substituted during pgx's own open can still block it. Keep the configuration
// directory stable and under the operator's control throughout startup.
func parsePostgresConfig(dsn string, parse func(string) (*pgxpool.Config, error)) (*pgxpool.Config, error) {
	files := postgresFiles{}
	if err := files.checkPostgresFiles(dsn); err != nil {
		return nil, err
	}
	if err := files.verify(); err != nil {
		return nil, err
	}
	cfg, parseErr := parse(dsn)
	if err := files.verify(); err != nil {
		return nil, err
	}
	if parseErr != nil {
		return nil, errors.New("invalid database configuration")
	}
	return cfg, nil
}

// A nil entry records an absent optional file, including home defaults
// which pgx could otherwise discover between preflight and ParseConfig.
type postgresFiles map[string]os.FileInfo

func (files postgresFiles) stat(path string) os.FileInfo {
	info, ok := files[path]
	if !ok {
		info, _ = os.Stat(path)
		files[path] = info
	}
	return info
}

func (files postgresFiles) verify() error {
	for path, before := range files {
		after, err := os.Stat(path)
		if before == nil && (errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.ENOTDIR)) {
			continue
		}
		if before == nil || after == nil || !os.SameFile(before, after) ||
			before.Size() != after.Size() || before.Mode() != after.Mode() || !before.ModTime().Equal(after.ModTime()) {
			return errors.New("database configuration files changed during parsing")
		}
	}
	return nil
}

func (files postgresFiles) checkPostgresFiles(dsn string) error {
	explicit := fileOptions(dsn)
	if explicit == nil {
		return errors.New("invalid database configuration")
	}
	opts := map[string]string{}
	if home, err := os.UserHomeDir(); err == nil {
		opts["passfile"] = filepath.Join(home, ".pgpass")
		opts["servicefile"] = filepath.Join(home, ".pg_service.conf")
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
		b, err := files.read("servicefile", opts["servicefile"])
		if err != nil {
			return err
		}
		section := serviceFileOptions(b, service)
		clear(b)
		if section == nil {
			return errors.New("invalid database configuration")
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
			if err := files.checkPostgresTLSFiles(opts); err != nil {
				return err
			}
			break
		}
	}
	// pgx consults the password file even for a Unix socket.
	if opts["password"] == "" {
		return files.check("passfile", opts["passfile"])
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

func (files postgresFiles) checkPostgresTLSFiles(opts map[string]string) error {
	// Apply home defaults only for settings left unset by the higher
	// priority sources. An explicit empty string suppresses a default.
	home, homeErr := os.UserHomeDir()
	dir := filepath.Join(home, ".postgresql")
	root, explicit := opts["sslrootcert"]
	if !explicit && homeErr == nil {
		path := filepath.Join(dir, "root.crt")
		if files.stat(path) != nil {
			root = path
		}
	}
	// pgx v5.11 reads the root CA before switching on sslmode. "system"
	// forces verify-full. With no root, verify-ca and verify-full defer
	// the system pool lookup until the TLS handshake.
	mode := opts["sslmode"]
	if root == "system" || (root == "" && (mode == "verify-ca" || mode == "verify-full")) {
		if err := files.checkSystemCAs(); err != nil {
			return err
		}
	} else if err := files.check("sslrootcert", root); err != nil || mode == "disable" {
		return err
	}

	// pgx uses the default client certificate and key only as a pair.
	_, certSet := opts["sslcert"]
	_, keySet := opts["sslkey"]
	if homeErr == nil && (!certSet || !keySet) {
		cert, key := filepath.Join(dir, "postgresql.crt"), filepath.Join(dir, "postgresql.key")
		if files.stat(cert) != nil && files.stat(key) != nil {
			if !certSet {
				opts["sslcert"] = cert
			}
			if !keySet {
				opts["sslkey"] = key
			}
		}
	}
	if err := files.check("sslcert", opts["sslcert"]); err != nil {
		return err
	}
	return files.check("sslkey", opts["sslkey"])
}

// Go 1.27 crypto/x509.loadOnDiskRoots uses both overrides. Leave OS
// defaults, certificate parsing and the system roots cache to crypto/x509.
func (files postgresFiles) checkSystemCAs() error {
	if err := files.check("SSL_CERT_FILE", os.Getenv("SSL_CERT_FILE")); err != nil {
		return err
	}
	for _, dir := range filepath.SplitList(os.Getenv("SSL_CERT_DIR")) {
		info := files.stat(dir)
		if info == nil {
			continue
		}
		if !info.IsDir() {
			return errors.New("SSL_CERT_DIR must contain directory paths")
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return errors.New("cannot inspect SSL_CERT_DIR")
		}
		for _, entry := range entries {
			path := filepath.Join(dir, entry.Name())
			// x509 skips symlinks pointing within the same directory.
			if entry.Type()&os.ModeSymlink != 0 {
				if dest, err := os.Readlink(path); err == nil && !strings.ContainsRune(dest, filepath.Separator) {
					continue
				}
			}
			if st := files.stat(path); st != nil && st.IsDir() {
				continue // x509 does not descend into subdirectories.
			}
			if err := files.check("SSL_CERT_DIR", path); err != nil {
				return err
			}
		}
	}
	return nil
}

const postgresFileLimit = 1 << 20

func (files postgresFiles) check(setting, path string) error {
	b, err := files.read(setting, path)
	clear(b)
	return err
}

// Stat also catches sockets and devices which cannot be opened. Read checks
// the opened descriptor nonblocking and bounds the actual bytes read. Leave
// missing and unreadable files to the driver's normal redacted handling.
func (files postgresFiles) read(setting, path string) ([]byte, error) {
	if path == "" {
		return nil, nil
	}
	info := files.stat(path)
	if info == nil {
		return nil, nil
	}
	if info.Mode().IsRegular() && info.Size() <= postgresFileLimit {
		b, err := secretfile.Read(path, postgresFileLimit, 0)
		if err == nil || errors.Is(err, os.ErrPermission) {
			return b, nil
		}
	}
	return nil, fmt.Errorf("%s must be a regular file of at most 1 MiB", setting)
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
// A nil result is a syntax failure and must never fall through to pgx.
func fileOptions(dsn string) map[string]string {
	if strings.IndexByte(dsn, 0) >= 0 {
		return nil
	}
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		_, rest, _ := strings.Cut(dsn, "://")
		return postgresURIOptions(rest)
	}
	// In quoted and unquoted keyword values a backslash escapes the next byte.
	options := make(map[string]string)
	const space = " \t\n\r\v\f"
	for s := strings.TrimLeft(dsn, space); s != ""; s = strings.TrimLeft(s, space) {
		k, rest, ok := strings.Cut(s, "=")
		k = strings.Trim(k, space)
		if !ok || k == "" || strings.ContainsAny(k, space) {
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
		options[k] = v.String()
	}
	return options
}

// pgx trims literal ASCII spaces at the ends of URI components. An
// interior space must be encoded, and a plus sign is always literal.
func postgresURIValue(raw string) (string, bool) {
	raw = strings.Trim(raw, " ")
	value, err := url.PathUnescape(raw)
	return value, err == nil && !strings.Contains(raw, " ") && !strings.Contains(value, "\x00")
}

func postgresURIOptions(rest string) map[string]string {
	options := make(map[string]string)
	// As in pgconn, only a slash stops the userinfo lookahead.
	if i := strings.IndexAny(rest, "@/"); i >= 0 && rest[i] == '@' {
		user, password, _ := strings.Cut(rest[:i], ":")
		if _, ok := postgresURIValue(user); !ok {
			return nil
		}
		// An empty userinfo password leaves lower-priority settings in effect.
		if password != "" {
			value, ok := postgresURIValue(password)
			if !ok {
				return nil
			}
			options["password"] = value
		}
		rest = rest[i+1:]
	}
	base, query, _ := strings.Cut(rest, "?")
	authority, database, _ := strings.Cut(base, "/")
	if _, ok := postgresURIValue(database); !ok {
		return nil
	}
	// pgx strips ports before decoding each joined list. A lone :port
	// leaves the service or environment host in effect.
	hosts := strings.Split(authority, ",")
	ports := make([]string, len(hosts))
	for i, entry := range hosts {
		if bracketed, ok := strings.CutPrefix(entry, "["); ok {
			// pgx permits arbitrary text inside brackets, even literal
			// delimiters that would move the query or split a host here.
			// Accept only bracketed IPv6, including escaped zone IDs.
			host, suffix, closed := strings.Cut(bracketed, "]")
			decoded, valid := postgresURIValue(host)
			addr, err := netip.ParseAddr(decoded)
			if !closed || !valid || err != nil || !addr.Is6() || (suffix != "" && suffix[0] != ':') {
				return nil
			}
			hosts[i], ports[i] = host, strings.TrimPrefix(suffix, ":")
		} else {
			hosts[i], ports[i], _ = strings.Cut(entry, ":")
			if strings.ContainsAny(hosts[i], "[]") {
				return nil
			}
		}
	}
	for key, list := range map[string][]string{"host": hosts, "port": ports} {
		if raw := strings.Join(list, ","); raw != "" {
			value, ok := postgresURIValue(raw)
			if !ok {
				return nil
			}
			options[key] = value
		}
	}
	sslLast := false
	for query != "" {
		var pair string
		pair, query, _ = strings.Cut(query, "&")
		k, v, found := strings.Cut(pair, "=")
		key, keyOK := postgresURIValue(k)
		value, valueOK := postgresURIValue(v)
		if !found || strings.Contains(v, "=") || !keyOK || !valueOK {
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
	// A single port covers every host. Otherwise each explicit host needs
	// one slot, including empty slots for defaults.
	if host, ok := options["host"]; ok && strings.Contains(options["port"], ",") &&
		strings.Count(host, ",") != strings.Count(options["port"], ",") {
		return nil
	}
	for port := range strings.SplitSeq(options["port"], ",") {
		if port != "" {
			if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
				return nil
			}
		}
	}
	return options
}
