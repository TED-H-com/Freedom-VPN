package db

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DefaultConnectTimeout is how long Ping waits for the database server when
// the caller sets no timeout, the same wait Open uses by default.
const DefaultConnectTimeout = 5 * time.Second

// Ping connects once to the database dsn names and closes the connection, as a
// service start does before it serves: it reads, writes and locks nothing. Its
// error says why the connection failed in words an operator can act on and,
// like Open's, never contains the DSN or its password: the server's own
// refusal with its SQLSTATE (a wrong password, no pg_hba.conf entry, a missing
// database or role), a server that did not answer in time, an address where
// nothing listens, a host name that did not resolve, a server that does not
// offer the TLS the DSN asks for, or a server certificate that did not verify.
func Ping(ctx context.Context, dsn string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = DefaultConnectTimeout
	}
	p, err := Prepare(dsn, OpenOptions{ConnectTimeout: timeout})
	if err != nil {
		return err
	}
	return p.Ping(ctx)
}

// Ping uses the already parsed settings for the single diagnostic connection.
func (p *Prepared) Ping(ctx context.Context) error {
	cfg := p.cfg
	timeout := cfg.ConnConfig.ConnectTimeout
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, err := pgx.ConnectConfig(ctx, cfg.ConnConfig)
	if err != nil {
		return connectReason(err, timeout)
	}
	closing, done := context.WithTimeout(context.Background(), timeout)
	defer done()
	_ = conn.Close(closing)
	return nil
}

// connectReason names why a connection attempt failed without repeating the
// driver's error, which can name the DSN's user, host and database together.
func connectReason(err error, timeout time.Duration) error {
	var server *pgconn.PgError
	if errors.As(err, &server) {
		return fmt.Errorf("the database server refused the connection: %s (SQLSTATE %s)", server.Message, server.Code)
	}
	var unknownCA x509.UnknownAuthorityError
	var wrongName x509.HostnameError
	var invalid x509.CertificateInvalidError
	switch {
	case errors.As(err, &unknownCA):
		return errors.New("the database server's TLS certificate is signed by an authority sslrootcert does not name")
	case errors.As(err, &wrongName):
		return errors.New("the database server's TLS certificate does not name the host in the database URL")
	case errors.As(err, &invalid):
		return errors.New("the database server's TLS certificate is expired or not valid for a server")
	}
	var lookup *net.DNSError
	if errors.As(err, &lookup) {
		return errors.New("the database host name did not resolve")
	}
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netErr) && netErr.Timeout() {
		return fmt.Errorf("the database server did not answer within %s", timeout)
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return errors.New("nothing accepts connections at the database address")
	}
	if errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ENETUNREACH) {
		return errors.New("the database address cannot be reached from this host")
	}
	if strings.Contains(err.Error(), "server refused TLS connection") {
		return errors.New("the database server does not offer TLS, which the database URL's sslmode requires")
	}
	return errors.New("database connection failed")
}

// OpenWithReason opens a pool as Open does. Open keeps one fixed error for a
// connection that fails, so a service's start never carries more than that;
// an operator command, whose output the operator reads at the terminal, opens
// with this instead. When Open cannot connect, it connects once more with
// Ping and adds Ping's reason in words, for example "database connection
// failed: nothing accepts connections at the database address". It returns
// Open's error alone when ctx is done, when Ping gives the same words, or when
// the second connection succeeds. A server that does not answer is waited for
// twice, once by each connection.
func OpenWithReason(ctx context.Context, dsn string, opts OpenOptions) (*pgxpool.Pool, error) {
	p, err := Prepare(dsn, opts)
	if err != nil {
		return nil, err
	}
	return p.OpenWithReason(ctx)
}

// OpenWithReason reuses the same checked hosts and TLS settings on the retry.
func (p *Prepared) OpenWithReason(ctx context.Context) (*pgxpool.Pool, error) {
	pool, err := p.Open(ctx)
	if err == nil || ctx.Err() != nil {
		return pool, err
	}
	reason := p.Ping(ctx)
	if reason == nil || ctx.Err() != nil || reason.Error() == err.Error() {
		return nil, err
	}
	return nil, fmt.Errorf("%w: %w", err, reason)
}
