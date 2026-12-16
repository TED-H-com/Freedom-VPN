package control

import (
	"errors"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db/heldconns"
)

// Control's pool is the size control_db_max_connections names, 10 unless the
// operator sets it, and PoolOptions refuses a size outside the bounds that
// Validate enforces.
func TestPoolOptions_SizesControlsPoolFromTheSetting(t *testing.T) {
	opts, err := PoolOptions(config.Defaults())
	if err != nil || opts.MaxConns != 10 {
		t.Fatalf("default pool: %+v %v, want MaxConns 10", opts, err)
	}
	// The pool reports its acquires and releases to the tracer that counts
	// the connections each request holds (fvpn_control_db_request_connections).
	if _, ok := opts.Tracer.(*heldconns.Tracer); !ok {
		t.Fatalf("PoolOptions tracer %T, want *heldconns.Tracer", opts.Tracer)
	}
	for value, ok := range map[int]bool{-1: false, 0: false, 9: false, 10: true, 11: true, 24: true, 59: true, 60: true, 61: false, 1 << 20: false} {
		c := config.Defaults()
		c.ControlDBMaxConnections = value
		opts, err := PoolOptions(c)
		if (err == nil) != ok {
			t.Fatalf("control_db_max_connections=%d: %+v %v, want accepted=%v", value, opts, err, ok)
		}
		if ok && int(opts.MaxConns) != value {
			t.Fatalf("control_db_max_connections=%d opened a pool of %d", value, opts.MaxConns)
		}
		var setting interface{ Setting() string }
		if !ok && (opts.MaxConns != 0 || !strings.Contains(err.Error(), "control_db_max_connections") || !errors.As(err, &setting) || setting.Setting() != "control_db_max_connections") {
			t.Fatalf("control_db_max_connections=%d: %+v %v, want no options and an error naming the setting", value, opts, err)
		}
		// PoolOptions accepts exactly what Validate accepts.
		c.DatabaseURLFile = "database"
		if valid := c.Validate() == nil; valid != ok {
			t.Fatalf("control_db_max_connections=%d: Validate accepted=%v, PoolOptions accepted=%v", value, valid, ok)
		}
	}
	// No other setting moves the pool's size.
	c := config.Defaults()
	c.WorkerConcurrency, c.MaxConcurrent = 11, 1000
	if opts, err := PoolOptions(c); err != nil || opts.MaxConns != 10 {
		t.Fatalf("worker_concurrency and max_concurrent changed control's pool: %+v %v", opts, err)
	}
}
