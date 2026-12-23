package agent

import (
	"context"
	"database/sql"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/enforce"
	"github.com/TED-H-com/Freedom-VPN/node/internal/fakecontrol"
	"github.com/TED-H-com/Freedom-VPN/node/internal/healthattest"
	"github.com/TED-H-com/Freedom-VPN/node/internal/nodelock"
	"github.com/TED-H-com/Freedom-VPN/node/internal/timeanchor"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
	"github.com/google/uuid"
)

func labProbe() *healthattest.ChallengeProbe {
	return &healthattest.ChallengeProbe{
		PeerID:   "peer-probe",
		SourceV4: "100.64.8.1/32",
		Destinations: []healthattest.ChallengeProbeDest{{
			AddrV4: "1.2.3.4/32", Proto: "tcp", Port: 80,
		}},
	}
}

func probeChallenge(t *testing.T, r *rig, p *healthattest.ChallengeProbe, ttl time.Duration) healthattest.Challenge {
	t.Helper()
	ch := issueChallenge(t, r, func(in *healthattest.Input) {
		if ttl > 0 {
			in.TTL = ttl
		}
	})
	ch.Probe = p
	if err := healthattest.WriteChallenge(r.eng.cfg.JournalDir, ch); err != nil {
		t.Fatal(err)
	}
	return ch
}

type snapProbe struct {
	verProbe
	during func()
}

func (p *snapProbe) Probe(ctx context.Context, req ProbeRequest) ProbeResult {
	if p.during != nil {
		p.during()
	}
	return p.verProbe.Probe(ctx, req)
}

func countKind(calls []planeCall, kind string) int {
	n := 0
	for _, c := range calls {
		if c.kind == kind {
			n++
		}
	}
	return n
}

func TestProbeException_BaselineThenClear(t *testing.T) {
	r := newRig(t)
	r.eng.plane = &scriptedProbePlane{memPlane: r.plane}
	alignControlClock(r)
	r.eng.prober = &verProbe{version: "0.76.2"}
	r.srv.SetPublication(api.PublicationIntentUnpublished)
	enrollBoot(t, r)
	stepOK(t, r)
	holdUpdateLock(t, r)
	if r.eng.serving {
		t.Fatal("unpublished node served")
	}
	if countKind(r.plane.calls, "baseline_model") != 0 {
		t.Fatal("baseline model ran before a probe challenge")
	}
	before := len(r.plane.calls)
	ch := probeChallenge(t, r, labProbe(), 0)
	stepOK(t, r)
	att := requireAttest(t, r, ch)
	if att.Checks.TunnelProbe.Status != api.HealthCheckStatusPassed || att.Traversal == nil {
		t.Fatalf("tunnel %+v", att.Checks.TunnelProbe)
	}
	var probed, cleared *enforce.Model
	for _, c := range r.plane.calls[before:] {
		if c.kind != "baseline_model" {
			continue
		}
		m := c.model
		if m.Probe != nil && probed == nil {
			probed = &m
			continue
		}
		if m.Probe == nil && probed != nil && cleared == nil {
			cleared = &m
		}
	}
	if probed == nil || cleared == nil {
		t.Fatalf("baseline calls missing probe then clear: %+v", r.plane.calls[before:])
	}
	if probed.Probe.PeerID != "peer-probe" || probed.Probe.SourceV4.String() != "100.64.8.1/32" {
		t.Fatalf("probe %+v", probed.Probe)
	}
	if probed.Probe.ExpiresAt.IsZero() || len(probed.Probe.Destinations) != 1 || probed.Probe.Destinations[0].AddrV4.Bits() != 32 || probed.Probe.Destinations[0].Port != 80 {
		t.Fatalf("probe %+v", probed.Probe)
	}
	now := probed.Now
	if probed.Probe.ExpiresAt.After(ch.ExpiresAt) || probed.Probe.ExpiresAt.After(now.Add(time.Duration(enforce.ProbeMaxSeconds)*time.Second)) || probed.Probe.ExpiresAt.Sub(now) < time.Second {
		t.Fatalf("expiry %s now %s deadline %s", probed.Probe.ExpiresAt, now, ch.ExpiresAt)
	}
	if cleared.Datapath != probed.Datapath || !cleared.Now.Equal(probed.Now) {
		t.Fatal("clear used a different baseline model")
	}
	script, err := enforce.RenderBaseline(*probed, enforce.State{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(script, "100.64.8.1 timeout") || !strings.Contains(script, "1.2.3.4 . tcp . 80") || !strings.Contains(script, `counter name "probe_up"`) {
		t.Fatalf("rendered exception missing:\n%s", script)
	}
	clearScript, err := enforce.RenderBaseline(*cleared, enforce.State{})
	if err != nil {
		t.Fatal(err)
	}
	rules := clearScript[strings.Index(clearScript, "add rule"):]
	if strings.Contains(rules, "probe_up") || strings.Contains(rules, " accept") {
		t.Fatalf("cleared baseline still accepts:\n%s", rules)
	}
	if countKind(r.plane.calls[before:], "baseline") < 1 {
		t.Fatal("steady path did not keep ApplyBaseline")
	}
	raw, err := r.eng.store.Counters(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for name := range raw {
		if name == "probe_up" || name == "probe_down" || name == "ctdenyd" {
			t.Fatalf("stored diagnostic counter %s", name)
		}
	}
}

func TestProbeException_ServingApplyThenClear(t *testing.T) {
	r := newRig(t)
	alignControlClock(r)
	snap := &snapProbe{verProbe: verProbe{version: "0.76.2"}}
	r.eng.prober = snap
	enrollBoot(t, r)
	stepOK(t, r)
	holdUpdateLock(t, r)
	if !r.eng.serving {
		t.Fatalf("not serving: %v", r.eng.decision.Reasons)
	}
	snap.during = func() {
		if r.plane.last.Probe == nil || r.plane.last.Probe.PeerID != "peer-probe" {
			t.Fatal("probe ran without the baseline exception")
		}
		for name := range r.eng.counters {
			if name == "probe_up" || name == "probe_down" || name == "ctdenyd" {
				t.Fatalf("counter %s was copied during the probe", name)
			}
		}
	}
	before := len(r.plane.calls)
	ch := probeChallenge(t, r, labProbe(), 0)
	stepOK(t, r)
	requireAttest(t, r, ch)
	sawProbe, sawClear := false, false
	for _, c := range r.plane.calls[before:] {
		if c.kind == "apply" {
			t.Fatal("probe applied serving policy under the update lock")
		}
		if c.kind != "baseline_model" {
			continue
		}
		if c.model.Probe != nil {
			sawProbe = true
			if c.model.Probe.SourceV4.Bits() != 32 || c.model.Probe.ExpiresAt.IsZero() || c.model.Probe.ExpiresAt.After(ch.ExpiresAt) {
				t.Fatalf("serving probe %+v", c.model.Probe)
			}
		} else if sawProbe {
			sawClear = true
		}
	}
	if !sawProbe || !sawClear || r.plane.last.Probe != nil {
		t.Fatalf("steady model kept a probe (saw %v %v last %v)", sawProbe, sawClear, r.plane.last.Probe != nil)
	}
	samples, err := enforce.Samples(r.plane.last, map[string]enforce.CounterValue{
		"probe_up":   {Packets: 3, Bytes: 30},
		"probe_down": {Packets: 2, Bytes: 20},
		"ctdenyd":    {Packets: 7, Bytes: 700},
	})
	if err != nil || len(samples) != 0 {
		t.Fatalf("probe counters entered usage samples: %+v %v", samples, err)
	}
}

func TestProbeException_AbsentChallengeDoesNotInstall(t *testing.T) {
	r := newRig(t)
	// Keep signed lease time aligned with the challenge's frozen clock even
	// when race instrumentation or host load slows setup.
	r.srv.SetClock(r.clock.Wall)
	r.eng.prober = &verProbe{version: "0.76.2"}
	r.srv.SetPublication(api.PublicationIntentUnpublished)
	enrollBoot(t, r)
	stepOK(t, r)
	ch := issueChallenge(t, r, nil)
	n := countKind(r.plane.calls, "baseline_model")
	applies := r.plane.applies
	stepOK(t, r)
	att := requireAttest(t, r, ch)
	if !att.GeneratedAt.Equal(r.clock.Wall()) {
		t.Fatalf("producer and challenge clocks differ: generated=%s validator=%s", att.GeneratedAt, r.clock.Wall())
	}
	if countKind(r.plane.calls, "baseline_model") != n || r.plane.applies != applies {
		t.Fatalf("challenge without a probe installed one: models %d applies %d -> %d", countKind(r.plane.calls, "baseline_model"), applies, r.plane.applies)
	}
}

func TestProbeException_RefusedRequestIsNotInstalled(t *testing.T) {
	r := newRig(t)
	r.eng.prober = &verProbe{version: "0.76.2"}
	r.srv.SetPublication(api.PublicationIntentUnpublished)
	enrollBoot(t, r)
	stepOK(t, r)
	holdUpdateLock(t, r)
	bad := labProbe()
	bad.SourceV4 = "100.64.8.0/24"
	probeChallenge(t, r, bad, 0)
	stepOK(t, r)
	for _, c := range r.plane.calls {
		if c.model.Probe != nil {
			t.Fatalf("wide source was installed: %+v", c.model.Probe)
		}
	}
}

func TestProbeException_CapsExpiryAndRefusesUnsafe(t *testing.T) {
	r := newRig(t)
	r.eng.prober = &verProbe{version: "0.76.2"}
	enrollBoot(t, r)
	stepOK(t, r)
	now := r.eng.trustedNow()
	long := healthattest.Challenge{IssuedAt: now.Add(-time.Second), ExpiresAt: now.Add(10 * time.Minute), Probe: labProbe()}
	if _, ok := r.eng.challengeProbe(long, now); ok {
		t.Fatal("challenge exceeding the issuance window was installed")
	}
	r.eng.desired.DeviceBindings = []api.DeviceBinding{{
		PeerId:      "member-peer",
		AllowedIpv4: []string{"100.64.1.9/32"},
	}}
	refused := []healthattest.ChallengeProbe{
		{PeerID: "", SourceV4: "100.64.8.1/32", Destinations: labProbe().Destinations},
		{PeerID: "peer\nprobe", SourceV4: "100.64.8.1/32", Destinations: labProbe().Destinations},
		{PeerID: "peer-probe", SourceV4: "100.64.8.0/24", Destinations: labProbe().Destinations},
		{PeerID: "peer-probe", SourceV4: "100.64.8.1/32"},
		{PeerID: "member-peer", SourceV4: "100.64.8.1/32", Destinations: labProbe().Destinations},
		{PeerID: "peer-probe", SourceV4: "100.64.1.9/32", Destinations: labProbe().Destinations},
		{PeerID: "peer-probe", SourceV4: "100.64.8.1/32", Destinations: []healthattest.ChallengeProbeDest{{AddrV4: "192.0.2.37/32", Proto: "tcp", Port: 22}}},
		{PeerID: "peer-probe", SourceV4: "100.64.8.1/32", Destinations: []healthattest.ChallengeProbeDest{{AddrV4: "1.2.3.0/24", Proto: "tcp", Port: 80}}},
		{PeerID: "peer-probe", SourceV4: "100.64.8.1/32", Destinations: []healthattest.ChallengeProbeDest{{AddrV4: "1.2.3.4/32", Proto: "icmp", Port: 80}}},
		{PeerID: "peer-probe", SourceV4: "100.64.8.1/32", Destinations: []healthattest.ChallengeProbeDest{{AddrV4: "1.2.3.4/32", Proto: "tcp", Port: 0}}},
	}
	for _, bad := range refused {
		ch := healthattest.Challenge{IssuedAt: now.Add(-time.Second), ExpiresAt: now.Add(30 * time.Second), Probe: &bad}
		if _, ok := r.eng.challengeProbe(ch, now); ok {
			t.Fatalf("installed %+v", bad)
		}
	}
	short := healthattest.Challenge{IssuedAt: now.Add(-time.Second), ExpiresAt: now.Add(200 * time.Millisecond), Probe: labProbe()}
	if _, ok := r.eng.challengeProbe(short, now); ok {
		t.Fatal("subsecond expiry was installed")
	}
	past := healthattest.Challenge{IssuedAt: now.Add(-time.Second), ExpiresAt: now.Add(-time.Second), Probe: labProbe()}
	if _, ok := r.eng.challengeProbe(past, now); ok {
		t.Fatal("past expiry was installed")
	}
	dnsOnly := labProbe()
	dnsOnly.Destinations = nil
	dnsOnly.ResolverDNS = true
	req := healthattest.Challenge{IssuedAt: now.Add(-time.Second), ExpiresAt: now.Add(30 * time.Second), Probe: dnsOnly}
	exc, ok := r.eng.challengeProbe(req, now)
	if !ok {
		t.Fatal("resolver DNS request was refused")
	}
	if _, ok := r.eng.baselineProbeModel(now, exc); ok {
		t.Fatal("resolver DNS rendered with no resolvers")
	}
	r.eng.desired.Dns.ResolverIpv4 = []string{"1.1.1.1"}
	model, ok := r.eng.baselineProbeModel(now, exc)
	if !ok || len(model.Resolvers) != 1 || model.Resolvers[0].String() != "1.1.1.1" || model.Probe == nil || !model.Probe.ResolverDNS || model.Probe.ExpiresAt.IsZero() {
		t.Fatalf("resolver model %+v ok %v", model.Probe, ok)
	}
	script, err := enforce.RenderBaseline(model, enforce.State{})
	if err != nil || !strings.Contains(script, "tcp dport 53") || !strings.Contains(script, "100.64.8.1 timeout") {
		t.Fatalf("resolver rules: %v\n%s", err, script)
	}
}

func TestProbeException_MemberPeerFromDesiredIsNotInstalled(t *testing.T) {
	r := newRig(t)
	r.eng.prober = &verProbe{version: "0.76.2"}
	r.srv.SetFixture(fakecontrol.Fixture{
		ReleaseID:   uuid.MustParse("019a0000-0000-7000-8000-0000000000c1"),
		Publication: api.PublicationIntentUnpublished,
		Generation:  1,
		TTL:         time.Hour,
		Capacity:    &api.NodeCapacity{UpBps: 200_000_000, DownBps: 200_000_000},
		Bindings: []api.DeviceBinding{{
			AllowedIpv4:     []string{"100.64.1.9/32"},
			AllowedIpv6:     []string{},
			BindingRevision: decstr.U64(1),
			DeviceId:        uuid.Must(uuid.NewV7()),
			MemberId:        uuid.Must(uuid.NewV7()),
			PeerId:          "member-peer",
			ValidFrom:       time.Now().Add(-time.Hour).UTC(),
			ValidUntil:      time.Now().Add(time.Hour).UTC(),
		}},
	})
	r.srv.BumpGeneration()
	enrollBoot(t, r)
	stepOK(t, r)
	holdUpdateLock(t, r)
	if r.eng.desired == nil || len(r.eng.desired.DeviceBindings) != 1 {
		t.Fatal("member binding was not loaded")
	}
	member := labProbe()
	member.PeerID = "member-peer"
	probeChallenge(t, r, member, 0)
	stepOK(t, r)
	for _, c := range r.plane.calls {
		if c.model.Probe != nil {
			t.Fatalf("member peer was installed: %+v", c.model.Probe)
		}
	}
	addr := labProbe()
	addr.SourceV4 = "100.64.1.9/32"
	probeChallenge(t, r, addr, 0)
	stepOK(t, r)
	for _, c := range r.plane.calls {
		if c.model.Probe != nil {
			t.Fatalf("member address was installed: %+v", c.model.Probe)
		}
	}
}

func TestMemberCollisionBareIPv4(t *testing.T) {
	e := &Engine{desired: &api.DesiredState{DeviceBindings: []api.DeviceBinding{{
		PeerId: "member-peer", AllowedIpv4: []string{"100.64.1.9"},
	}}}}
	if !e.memberCollision("other", netip.MustParseAddr("100.64.1.9")) {
		t.Fatal("bare allowed_ipv4 did not match the member host")
	}
	if e.memberCollision("other", netip.MustParseAddr("100.64.1.10")) {
		t.Fatal("a different host collided")
	}
}

func holdUpdateLock(t *testing.T, r *rig) {
	t.Helper()
	lock, err := nodelock.TryAcquire(r.eng.cfg.LockPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Release() })
}

// scriptedProbePlane supplies readings only while the exact baseline model is live.
type scriptedProbePlane struct {
	*memPlane
	reads, installs, removals           int
	installUntil, readUntil, clearUntil time.Time
	refuse, failClear                   bool
	sample                              func(int) (probeSample, string)
	afterInstall                        func() error
	beforeClear                         func(context.Context)
}

func (p *scriptedProbePlane) BaselineModel(ctx context.Context, model enforce.Model) error {
	if model.Probe != nil {
		p.installUntil, _ = ctx.Deadline()
		p.installs++
		if p.refuse {
			return context.Canceled
		}
	} else {
		p.clearUntil, _ = ctx.Deadline()
		p.removals++
		if p.beforeClear != nil {
			p.beforeClear(ctx)
		}
		if p.failClear {
			return context.Canceled
		}
	}
	if err := p.memPlane.BaselineModel(ctx, model); err != nil {
		return err
	}
	if model.Probe != nil && p.afterInstall != nil {
		return p.afterInstall()
	}
	return nil
}

func (p *scriptedProbePlane) readProbe(ctx context.Context, m enforce.Model) (probeSample, string) {
	p.readUntil, _ = ctx.Deadline()
	if m.Probe == nil || p.last.Probe != m.Probe || len(p.last.Bindings) != 0 {
		return probeSample{}, "probe_unreadable"
	}
	p.reads++
	if p.sample != nil {
		return p.sample(p.reads)
	}
	return traversalSample(p.reads), ""
}

func traversalSample(read int) probeSample {
	counter := enforce.CounterValue{Bytes: uint64(read) * 77, Packets: uint64(read)}
	return probeSample{up: counter, down: counter, members: map[string]enforce.CounterValue{"u_test": {Bytes: 123, Packets: 1}}}
}

func TestAT25_OverlayUpWithoutTraversalFailsClosed(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"zero", "probe_no_traffic"}, {"retained", "probe_no_traffic"}, {"upload only", "probe_one_way"},
		{"down", "probe_link_down"}, {"refused", "probe_install_refused"}, {"quarantine", "probe_quarantined"},
		{"member change", "probe_member_changed"}, {"reset", "probe_counter_reset"}, {"unreadable", "probe_unreadable"},
		{"timeout", "probe_timeout"}, {"cleanup", "probe_clear_failed"}, {"valid", healthattest.ProbeBidirectional},
		{"resolver only", "probe_no_traffic"}, {"stale", ""}, {"wrong challenge", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			alignControlClock(r)
			r.eng.prober = netbirdProber{
				run: func(context.Context) ([]byte, error) {
					return []byte(`{"daemonVersion":"0.76.2","management":{"connected":true},"relays":{"total":1,"available":1}}`), nil
				},
				iface: func(string) error { return nil },
			}
			enrollBoot(t, r)
			stepOK(t, r)
			holdUpdateLock(t, r)
			req := labProbe()
			if tc.name == "resolver only" {
				req.Destinations = nil
				req.ResolverDNS = true
				r.eng.desired.Dns.ResolverIpv4 = []string{"198.51.100.53"}
			}
			ch := probeChallenge(t, r, req, 0)
			p := &scriptedProbePlane{memPlane: r.plane, refuse: tc.name == "refused", failClear: tc.name == "cleanup"}
			r.eng.plane = p
			p.sample = func(read int) (probeSample, string) {
				s := traversalSample(read)
				if tc.name == "zero" {
					return probeSample{}, ""
				}
				if read == 1 {
					return s, ""
				}
				switch tc.name {
				case "retained":
					return traversalSample(1), ""
				case "upload only":
					s.down = traversalSample(1).down
				case "down":
					return probeSample{}, "probe_link_down"
				case "quarantine":
					r.eng.quarantinePending = true
				case "member change":
					s.members["u_test"] = enforce.CounterValue{Bytes: 456, Packets: 2}
				case "reset":
					s.up = enforce.CounterValue{}
				case "unreadable":
					return probeSample{}, "probe_unreadable"
				case "timeout":
					time.Sleep(probeTimeout)
				case "stale":
					r.clock.Advance(45 * time.Second)
				case "wrong challenge":
					replacement := ch
					replacement.Nonce = strings.Repeat("a", 64)
					if err := healthattest.WriteChallenge(r.eng.cfg.JournalDir, replacement); err != nil {
						t.Fatal(err)
					}
				}
				return s, ""
			}
			r.eng.answerHealthOnBoot(t.Context())
			if p.installs != 1 || p.removals != 1 || (!p.failClear && p.last.Probe != nil) {
				t.Fatalf("install/clear %d/%d", p.installs, p.removals)
			}
			if tc.want == "" {
				if _, _, err := healthattest.ReadAttestation(r.eng.cfg.JournalDir); err == nil {
					t.Fatal("answered stale or replaced challenge")
				}
				return
			}
			at := requireAttest(t, r, ch)
			wantPass := tc.name == "valid"
			if got := at.Checks.TunnelProbe; got.Reason != tc.want || (got.Status == api.HealthCheckStatusPassed) != wantPass || (at.Traversal != nil) != wantPass {
				t.Fatalf("tunnel %+v traversal %+v", got, at.Traversal)
			}
			if wantPass && (at.Traversal.UploadBytes != 77 || at.Traversal.DownloadBytes != 77 || !at.Traversal.MemberCountersUnchanged) {
				t.Fatalf("absolute counters used: %+v", at.Traversal)
			}
			p.failClear = false
			r.eng.answerHealthOnBoot(t.Context())
			if next := requireAttest(t, r, ch); next.Checks.TunnelProbe != at.Checks.TunnelProbe || p.installs != 1 || p.last.Probe != nil {
				t.Fatalf("repeated poll changed one-shot result: %+v", next.Checks)
			}
		})
	}
}

func TestAT25_ProbeExpiryCannotFallBackToOriginalTimeout(t *testing.T) {
	for _, name := range []string{"probe_v4", "probe_dst_v4"} {
		raw := `{"nftables":[{"set":{"table":"fvpn","name":"` + name + `","elem":[{"elem":{"timeout":40,"expires":0}}]}}]}`
		if probeTimersLive([]byte(raw)) || !probeTimersLive([]byte(strings.Replace(raw, `"expires":0`, `"expires":39`, 1))) {
			t.Fatal("incorrect live timer for", name)
		}
	}
}

func TestAT25_ProbeLinksMustBeUp(t *testing.T) {
	dp := enforce.Datapath{MemberIngress: "fvmb0", Uplink: "fvup0"}
	raw := `[{"ifname":"fvmb0","flags":["UP"],"operstate":"UNKNOWN"},{"ifname":"fvup0","flags":["UP"],"operstate":"UP"}]`
	if !probeLinksUp([]byte(raw), dp) || probeLinksUp([]byte(strings.Replace(raw, "UNKNOWN", "DOWN", 1)), dp) || probeLinksUp([]byte(strings.Replace(raw, `["UP"]`, `[]`, 1)), dp) {
		t.Fatal("probe links must exist and be up")
	}
}

func TestAT25_ReadbackFailureRemovesProbeBeforeStorage(t *testing.T) {
	r := newRig(t)
	alignControlClock(r)
	r.eng.prober = &verProbe{version: "0.76.2"}
	r.srv.SetPublication(api.PublicationIntentUnpublished)
	enrollBoot(t, r)
	stepOK(t, r)
	holdUpdateLock(t, r)
	ch := probeChallenge(t, r, labProbe(), 0)
	db, err := sql.Open("sqlite", "file:"+r.eng.cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	p := &scriptedProbePlane{memPlane: r.plane}
	r.eng.plane = p
	// Hold the SQLite writer from the committed installation until removal
	// starts. Any intervening write would consume the cleanup timeout.
	var writer *sql.Tx
	p.afterInstall = func() error {
		writer, err = db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = writer.Rollback() })
		if _, err := writer.Exec("UPDATE meta SET value = value WHERE key = ?", probeIssuanceKey); err != nil {
			t.Fatal(err)
		}
		return errors.New("probe installed but read-back failed")
	}
	p.beforeClear = func(ctx context.Context) {
		if err := writer.Rollback(); err != nil {
			t.Fatal(err)
		}
		if !r.eng.storageOK || ctx.Err() != nil || time.Until(p.clearUntil) < probeClearLimit/2 {
			t.Error("storage write consumed the removal budget")
		}
	}
	if _, installed := r.eng.installProbeException(t.Context(), ch); installed || p.installs != 1 || p.removals != 1 || p.last.Probe != nil || r.eng.probeCleanup != nil {
		t.Fatal("partial installation did not restore and record the bare baseline")
	}
}

func TestAT25_FailedProbeWritesCannotReopenAfterRestart(t *testing.T) {
	r := newRig(t)
	alignControlClock(r)
	r.eng.prober = &verProbe{version: "0.76.2"}
	r.srv.SetPublication(api.PublicationIntentUnpublished)
	enrollBoot(t, r)
	stepOK(t, r)
	holdUpdateLock(t, r)
	ch := probeChallenge(t, r, labProbe(), 0)
	p := &scriptedProbePlane{memPlane: r.plane}
	r.eng.plane = p
	// Allow the initial durable insert, then reject all updates to this
	// issuance, including any later spend write and the removal receipt.
	db, err := sql.Open("sqlite", "file:"+r.eng.cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER fail_probe_updates BEFORE UPDATE ON meta
		WHEN OLD.key = 'probe_issuance' BEGIN SELECT RAISE(ABORT, 'test write failure'); END`); err != nil {
		t.Fatal(err)
	}
	r.eng.answerHealthOnBoot(t.Context())
	if p.installs != 1 || p.removals == 0 || p.last.Probe != nil || r.eng.probeCleanup == nil || r.eng.storageOK {
		t.Fatal("expected removal with a failed durable receipt")
	}
	if _, err := db.Exec("DROP TRIGGER fail_probe_updates"); err != nil {
		t.Fatal(err)
	}
	restartEngine(t, r, p)
	r.eng.answerHealthOnBoot(t.Context())
	at := requireAttest(t, r, ch)
	if p.installs != 1 || at.Checks.TunnelProbe.Status != api.HealthCheckStatusFailed || at.Traversal != nil {
		t.Fatalf("restart reopened issuance after failed writes: installs=%d tunnel=%+v", p.installs, at.Checks.TunnelProbe)
	}
	r.clock.Advance(time.Second)
	fresh := probeChallenge(t, r, labProbe(), 0)
	r.eng.answerHealthOnBoot(t.Context())
	if at := requireAttest(t, r, fresh); p.installs != 2 || at.Traversal == nil || at.Checks.TunnelProbe.Status != api.HealthCheckStatusPassed {
		t.Fatal("fresh challenge did not get its own measurement")
	}
}

func TestAT25_FailedCleanupSurvivesRestart(t *testing.T) {
	r := newRig(t)
	alignControlClock(r)
	r.eng.prober = &verProbe{version: "0.76.2"}
	r.srv.SetPublication(api.PublicationIntentUnpublished)
	enrollBoot(t, r)
	stepOK(t, r)
	holdUpdateLock(t, r)
	ch := probeChallenge(t, r, labProbe(), 0)
	p := &scriptedProbePlane{memPlane: r.plane, failClear: true}
	r.eng.plane = p
	r.eng.answerHealthOnBoot(t.Context())
	if at := requireAttest(t, r, ch); at.Checks.TunnelProbe.Reason != "probe_clear_failed" || at.Traversal != nil || p.last.Probe == nil {
		t.Fatal("expected pending removal and a failed attestation")
	}
	p.failClear = false
	restartEngine(t, r, p)
	r.eng.answerHealthOnBoot(t.Context())
	if at := requireAttest(t, r, ch); at.Checks.TunnelProbe.Status != api.HealthCheckStatusFailed || at.Traversal != nil || p.installs != 1 || p.last.Probe != nil {
		t.Fatalf("restart reopened spent attempt: installs=%d tunnel=%+v", p.installs, at.Checks.TunnelProbe)
	}
	r.clock.Advance(time.Second)
	fresh := probeChallenge(t, r, labProbe(), 0)
	r.eng.answerHealthOnBoot(t.Context())
	if at := requireAttest(t, r, fresh); at.Checks.TunnelProbe.Status != api.HealthCheckStatusPassed || at.Traversal == nil || p.installs != 2 || p.last.Probe != nil {
		t.Fatalf("fresh issuance: installs=%d tunnel=%+v", p.installs, at.Checks.TunnelProbe)
	}
}

type probeListingExecutor struct {
	enforce.Executor
	listing []byte
}

func (ex *probeListingExecutor) Output(_ context.Context, name string, _ ...string) ([]byte, error) {
	if name == "nft" {
		return ex.listing, nil
	}
	return []byte(`[{"ifname":"fv-fh","flags":["UP"]},{"ifname":"fv-ih","flags":["UP"]}]`), nil
}

// Exercise SystemPlane's real listing checks alongside scripted measurements.
// TEST ONLY, the fixture uses a documentation subnet for the permitted socket.
func TestAT25_ProbeListingSeparatesResolverTraffic(t *testing.T) {
	now := time.Now()
	m := enforce.Model{
		Now: now, Datapath: enforce.Datapath{MemberIngress: "fv-fh", Uplink: "fv-ih", SNAT: netip.MustParseAddr("192.0.2.37")},
		DeniedV4:  []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")},
		Resolvers: []netip.Addr{netip.MustParseAddr("198.51.100.53")},
		Probe: &enforce.ProbeException{PeerID: "peer-probe", SourceV4: netip.MustParsePrefix("100.64.8.1/32"),
			Destinations: []enforce.ProbeDestination{{AddrV4: netip.MustParsePrefix("203.0.113.10/32"), Proto: "tcp", Port: 80}},
			ResolverDNS:  true, ExpiresAt: now.Add(30 * time.Second)},
	}
	ex := &probeListingExecutor{listing: readFile(t, "testdata/probe-endpoint.json")}
	p := SystemPlane{Executor: ex}
	before, why := p.readProbe(t.Context(), m)
	if why != "" || before.up.Bytes != 0 || before.down.Bytes != 0 || len(before.members) != 0 {
		t.Fatalf("resolver exchange: %+v %s", before, why)
	}
	ex.listing = []byte(strings.ReplaceAll(string(ex.listing), `"bytes":0`, `"bytes":51`))
	after, why := p.readProbe(t.Context(), m)
	if why != "" || after.up.Bytes != 51 || after.down.Bytes != 51 || len(after.members) != 0 {
		t.Fatalf("endpoint exchange: %+v %s", after, why)
	}
	ex.listing = []byte(strings.ReplaceAll(string(ex.listing), `"probe_dns_down"`, `"probe_down"`))
	if _, why := p.readProbe(t.Context(), m); why != "probe_unreadable" {
		t.Fatal("accepted shared reply counter")
	}
}

func TestAT25_ProbeWorkReservesRemovalTime(t *testing.T) {
	r := newRig(t)
	alignControlClock(r)
	r.eng.prober = &verProbe{version: "0.76.2"}
	r.srv.SetPublication(api.PublicationIntentUnpublished)
	enrollBoot(t, r)
	stepOK(t, r)
	holdUpdateLock(t, r)
	r.eng.cfg.EgressProbeTarget = "192.0.2.80:443"
	for _, tc := range []struct {
		name       string
		ttl, local time.Duration
	}{
		{"local budget", 45 * time.Second, 3 * time.Second},
		{"issuance", 5 * time.Second, 10 * time.Second},
		{"measurement", 45 * time.Second, 10 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r.clock.Advance(time.Second)
			ch := probeChallenge(t, r, labProbe(), tc.ttl)
			p := &scriptedProbePlane{memPlane: r.plane}
			r.eng.plane = p
			var dialUntil time.Time
			r.eng.prober = netbirdProber{
				run: func(context.Context) ([]byte, error) {
					return []byte(`{"daemonVersion":"0.76.2","management":{"connected":true}}`), nil
				},
				dial: func(ctx context.Context, _ string) error { dialUntil, _ = ctx.Deadline(); return nil },
			}
			ctx, cancel := newLocalBudget(t.Context(), tc.local)
			defer cancel()
			r.eng.answerHealthOnBoot(ctx)
			outer, _ := ctx.Deadline()
			if dialUntil.IsZero() || p.readUntil.IsZero() || dialUntil.After(p.readUntil) || p.readUntil.After(p.installUntil) || !p.installUntil.Before(outer) || !p.readUntil.Before(p.clearUntil) || p.clearUntil.After(outer) || p.clearUntil.After(time.Now().Add(ch.ExpiresAt.Sub(r.clock.Wall()))) {
				t.Fatalf("deadlines for dial=%v read=%v install=%v removal=%v outer=%v", dialUntil, p.readUntil, p.installUntil, p.clearUntil, outer)
			}
			if at := requireAttest(t, r, ch); at.Traversal == nil || p.last.Probe != nil {
				t.Fatal("valid probe not measured and cleared")
			}
		})
	}
}

// Delay the first authority check after the polling timer wakes. Virtual
// time stands still during the preceding sample and its post-read checks.
type delayedPollClock struct {
	*timeanchor.Manual
	start time.Time
	wake  func()
}

func (c *delayedPollClock) Wall() time.Time {
	if c.wake != nil && time.Now().After(c.start) {
		wake := c.wake
		c.wake = nil
		wake()
	}
	return c.Manual.Wall()
}

func TestAT25_ProbeBudgetBetweenSamples(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		reads      int
	}{
		{"zero", "probe_no_traffic", 2},
		{"one way", "probe_one_way", 2},
		{"read overrun", "probe_timeout", 3},
		{"no comparison", "probe_timeout", 1},
		{"caller canceled", "probe_timeout", 2},
		{"issuance deadline", "probe_timeout", 2},
		{"challenge expiry", "probe_timeout", 2},
		{"quarantine", "probe_quarantined", 2},
		{"authority lost", "probe_authority_lost", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				clock := &delayedPollClock{Manual: timeanchor.NewManual(time.Now(), time.Hour)}
				p := &scriptedProbePlane{memPlane: &memPlane{}}
				e := &Engine{
					cfg:   rigConfig(t, t.TempDir(), "https://control.example.invalid"),
					clock: clock, plane: p, enrolled: true, nodeID: uuid.New(), incID: uuid.New(), bootID: uuid.New(),
				}
				var err error
				e.anchor, err = timeanchor.Observe(e.bootID, clock.Wall(), clock)
				if err != nil {
					t.Fatal(err)
				}
				r := &rig{eng: e, clock: clock.Manual}
				holdUpdateLock(t, r)
				ch := probeChallenge(t, r, labProbe(), 0)
				result := &candidateProbe{challenge: ch, deadline: clock.Mono() + time.Minute}
				if tc.name == "issuance deadline" {
					result.deadline = clock.Mono() + probeTimeout
				}
				probe, ok := e.challengeProbe(ch, e.trustedNow())
				if !ok {
					t.Fatal("invalid probe fixture")
				}
				p.last.Probe = probe
				p.sample = func(read int) (probeSample, string) {
					if read == 3 {
						// A late bidirectional result must never pass.
						time.Sleep(time.Until(p.readUntil))
						return traversalSample(read), ""
					}
					s := traversalSample(0)
					if read == 2 && tc.name == "one way" {
						s.up = traversalSample(read).up
					}
					return s, ""
				}
				clock.start = time.Now()
				clock.wake = func() {
					if tc.name == "read overrun" {
						return
					}
					time.Sleep(time.Until(p.readUntil))
					switch tc.name {
					case "caller canceled":
						cancel()
					case "issuance deadline":
						clock.Advance(probeTimeout)
					case "challenge expiry":
						clock.Advance(ch.ExpiresAt.Sub(clock.Manual.Wall()))
					case "quarantine":
						e.quarantinePending = true
					case "authority lost":
						e.planeLocked = true
					}
				}
				e.measureProbe(ctx, result, p.last, func(context.Context) {
					e.lastProbe = ProbeResult{Ran: true, Check: api.HealthCheckStatusPassed}
					if tc.name == "no comparison" {
						time.Sleep(probeTimeout)
					}
				})
				if time.Now().Before(p.readUntil) {
					t.Fatal("measurement ended before the simulated budget expiry")
				}
				if result.failure != tc.want || result.traversal != nil || p.reads != tc.reads {
					t.Fatalf("reason %q, traversal %+v, reads %d, want %q and %d reads", result.failure, result.traversal, p.reads, tc.want, tc.reads)
				}
			})
		})
	}
}
