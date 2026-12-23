//go:build integration

package db_test

import (
	"net/url"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
)

func TestSEC02_PingMatchesPoolSession(t *testing.T) {
	_, dsn := dbtest.NewUnmigratedWithDSN(t)
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal("invalid isolated database URL")
	}
	for key, value := range map[string]string{"pool_max_conns": "3", "timezone": "TEST-ONLY-invalid-zone", "statement_timeout": "TEST-ONLY-not-a-duration"} {
		t.Run(key, func(t *testing.T) {
			target := *u
			q := target.Query()
			q.Set(key, value)
			target.RawQuery = q.Encode()
			pool, err := db.Open(t.Context(), target.String(), db.OpenOptions{})
			if err != nil {
				t.Fatal(err)
			}
			defer pool.Close()
			if err := db.Ping(t.Context(), target.String(), 0); err != nil {
				t.Errorf("pool connected but Ping failed: %v", err)
			}
		})
	}
}
