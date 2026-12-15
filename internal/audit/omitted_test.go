package audit

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/google/uuid"
)

// TestSEC02_OmittedReasonsNameEveryDecodeFailure checks that each way
// decodeEvent rejects a row returns a reason in OmittedReasons, and that every
// listed reason except occurred_at, which List checks itself, is reachable.
func TestSEC02_OmittedReasonsNameEveryDecodeFailure(t *testing.T) {
	node := "node:" + uuid.NewString()
	valid := func() api.AuditEvent {
		ev := api.AuditEvent{Action: "node.update", Result: api.AuditEventResultSucceeded}
		ev.Actor.Type = api.AuditEventActorTypeAdmin
		return ev
	}
	cases := []struct {
		want            string
		edit            func(*api.AuditEvent)
		actor, resource string
		before, after   string
	}{
		{"", nil, uuid.NewString(), node, `{}`, `{}`},
		{"actor_type", func(ev *api.AuditEvent) { ev.Actor.Type = "TEST-ONLY" }, uuid.NewString(), node, `{}`, `{}`},
		{"actor_id", nil, "TEST-ONLY", node, `{}`, `{}`},
		{"result", func(ev *api.AuditEvent) { ev.Result = "TEST-ONLY" }, uuid.NewString(), node, `{}`, `{}`},
		{"action", func(ev *api.AuditEvent) { ev.Action = "TEST-ONLY" }, uuid.NewString(), node, `{}`, `{}`},
		{"resource_type", nil, uuid.NewString(), "TEST-ONLY", `{}`, `{}`},
		{"resource_id", nil, uuid.NewString(), "node:TEST-ONLY", `{}`, `{}`},
		{"changes", nil, uuid.NewString(), node, `[]`, `{}`},
		{"changes", nil, uuid.NewString(), node, `{}`, `"TEST-ONLY"`},
	}
	reached := map[string]bool{"occurred_at": true}
	for _, c := range cases {
		ev := valid()
		if c.edit != nil {
			c.edit(&ev)
		}
		got := decodeEvent(&ev, c.actor, c.resource, []byte(c.before), []byte(c.after))
		if got != c.want {
			t.Fatalf("decodeEvent reason = %q, want %q", got, c.want)
		}
		if got == "" {
			continue
		}
		if !slices.Contains(OmittedReasons, got) {
			t.Fatalf("reason %q is not in OmittedReasons", got)
		}
		reached[got] = true
	}
	for _, reason := range OmittedReasons {
		if !reached[reason] {
			t.Fatalf("OmittedReasons lists %q, which no decode failure returns", reason)
		}
	}
	if len(reached) != len(OmittedReasons) {
		t.Fatalf("decode failures returned %v, OmittedReasons lists %v", reached, OmittedReasons)
	}
}

// TestSEC02_OmittedRowsReachTheHookAfterTheLog checks that each omitted row
// encounter is counted, logged and passed to OnOmitted with its reason, and
// that a store without the hook still counts and logs.
func TestSEC02_OmittedRowsReachTheHookAfterTheLog(t *testing.T) {
	var logs bytes.Buffer
	var got []string
	s := &Store{Logger: slog.New(slog.NewJSONHandler(&logs, nil))}
	s.OnOmitted = func(reason string) {
		if !strings.Contains(logs.String(), `"reason":"`+reason+`"`) {
			t.Fatalf("OnOmitted(%q) ran before the omission was logged", reason)
		}
		got = append(got, reason)
	}
	ctx := context.Background()
	s.recordAnomaly(ctx, uuid.New(), "action")
	s.recordAnomaly(ctx, uuid.New(), "changes")
	s.recordAnomaly(ctx, uuid.New(), "action")
	if !slices.Equal(got, []string{"action", "changes", "action"}) || s.AnomalyCount() != 3 {
		t.Fatalf("hook got %v and the store counted %d", got, s.AnomalyCount())
	}
	if strings.Count(logs.String(), `"msg":"audit row omitted"`) != 3 || !strings.Contains(logs.String(), `"audit_anomalies_total":3`) {
		t.Fatal(logs.String())
	}

	logs.Reset()
	plain := &Store{Logger: slog.New(slog.NewJSONHandler(&logs, nil))}
	plain.recordAnomaly(ctx, uuid.New(), "result")
	if plain.AnomalyCount() != 1 || !strings.Contains(logs.String(), `"reason":"result"`) {
		t.Fatal(plain.AnomalyCount(), logs.String())
	}
}
