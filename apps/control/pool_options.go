package control

import (
	"fmt"

	"github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/heldconns"
)

// PoolOptions sizes fvpn-control's PostgreSQL pool from
// control_db_max_connections. Config.Validate already keeps the setting inside
// its bounds; PoolOptions checks them again so that a Config that skipped
// Validate cannot open a pool of a size control was never run at. The options
// also carry a new heldconns.Tracer, so that Servers can count the connections
// each request holds from the pool at once.
func PoolOptions(c config.Config) (db.OpenOptions, error) {
	n := c.ControlDBMaxConnections
	if n < config.MinControlDBMaxConnections || n > config.MaxControlDBMaxConnections {
		return db.OpenOptions{}, &config.SettingError{Name: "control_db_max_connections", Err: fmt.Errorf("must be between %d and %d", config.MinControlDBMaxConnections, config.MaxControlDBMaxConnections)}
	}
	return db.OpenOptions{MaxConns: int32(n), Tracer: heldconns.NewTracer()}, nil
}
