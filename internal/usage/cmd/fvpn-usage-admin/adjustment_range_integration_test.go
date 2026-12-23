//go:build integration

package main

import (
	"errors"
	"io"
	"math"
	"strconv"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/db/dbtest"
	"github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
	"github.com/google/uuid"
)

func TestMTR03_AdjustAuditIntegerBounds(t *testing.T) {
	ctx := t.Context()
	pool := dbtest.New(t)
	svc, err := usage.NewService(usage.Config{Pool: pool})
	if err != nil {
		t.Fatal(err)
	}
	member := uuid.New()
	if _, err = pool.Exec(ctx, `INSERT INTO members(id) VALUES($1)`, member); err != nil {
		t.Fatal(err)
	}
	const maxSafe = 1<<53 - 1
	adjust := func(up, down int64) error {
		return Run(ctx, svc, []string{"adjust", "--actor", uuid.NewString(), "--member-id", member.String(), "--period", "2026-12", "--reason", "TEST ONLY",
			"--upload-bytes", strconv.FormatInt(up, 10), "--download-bytes", strconv.FormatInt(down, 10)}, io.Discard)
	}
	for _, delta := range []int64{maxSafe + 1, maxSafe + 2, -maxSafe - 1, -maxSafe - 2, math.MinInt64, math.MaxInt64} {
		for _, pair := range [][2]int64{{delta, 0}, {0, delta}} {
			err := adjust(pair[0], pair[1])
			var ae *apierr.Error
			if !errors.As(err, &ae) || ae.Code != apierr.ValidationFailed {
				t.Errorf("adjust %v: want validation error, got %v", pair, err)
			}
		}
	}
	if err := adjust(maxSafe, -maxSafe); err != nil {
		t.Fatal(err)
	}
	var valid bool
	if err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM usage_adjustments)=1 AND
		(SELECT count(*) FROM outbox_events WHERE event_type='fup.evaluate')=1 AND
		count(*)=1 AND bool_and(after_diff->>'upload_bytes'='9007199254740991' AND after_diff->>'download_bytes'='-9007199254740991')
		FROM audit_events WHERE action='usage.adjustment.create'`).Scan(&valid); err != nil || !valid {
		t.Error("expected only the exact boundary correction and audit", err)
	}
}
