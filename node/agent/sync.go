package agent

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"os"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/internal/agentstore"
	"github.com/TED-H-com/Freedom-VPN/node/internal/controlclient"
	"github.com/TED-H-com/Freedom-VPN/node/internal/timeanchor"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/api/presence"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
	"github.com/TED-H-com/Freedom-VPN/pkg/envelope"
	"github.com/google/uuid"
)

func (e *Engine) syncDesired(ctx context.Context) error {
	// No verified document means no validator. If-None-Match is omitted,
	// so an expired envelope stored from the previous process cannot 304.
	match := ""
	if e.desired != nil {
		match = e.desiredETag
	}
	body, etag, err := e.client.DesiredState(controlContext(ctx), match)
	if errors.Is(err, controlclient.ErrNotModified) {
		// A 304 is not a new document and does not move the lease (§14.7).
		e.noteDesiredSync()
		return nil
	}
	if isRevoked(err) {
		e.markRevoked(ctx)
		e.noteDesiredSync()
		return nil
	}
	if err != nil {
		// A transport error is not a completed sync. With no document in
		// hand the updater keeps polling until its deadline.
		if e.desired != nil {
			e.noteDesiredSync()
		}
		e.log.Warn("desired state", "err", safeErr(err))
		return nil
	}
	e.noteDesiredSync()
	now, accept := e.verifyTime()
	if !accept {
		return nil
	}
	ds, err := verifyDesired(body, e.trust, now)
	if err != nil || !desiredInForce(ds, e.nodeID, e.incID, now) {
		e.log.Warn("desired state rejected")
		return nil
	}
	gen := uint64(ds.ConfigGeneration)
	err = e.store.AcceptDesired(ctx, agentstore.Desired{
		Generation: gen, ETag: etag, Envelope: body,
		IssuedAt: ds.IssuedAt.UTC(), ExpiresAt: ds.ExpiresAt.UTC(),
		Publication: string(ds.PublicationIntent),
	})
	if errors.Is(err, agentstore.ErrStaleGeneration) {
		return nil
	}
	if err != nil {
		e.storageOK = false
		return err
	}
	if err := writeAtomic(e.cfg.DesiredStatePath, body, 0o644); err != nil {
		e.log.Warn("desired state file", "err", err.Error())
	}
	e.desired = &ds
	e.desiredETag = etag
	e.desiredOK = true
	e.desiredExpired = false
	return nil
}

func (e *Engine) syncLease(ctx context.Context) error {
	if e.leaseAttempted || e.clock.Mono() < e.leaseRetryAt {
		return nil
	}
	if !e.leaseGrantless() {
		e.provisionalStreak = 0
		e.provisionalRetryAt = 0
	}
	if !e.needRenew() {
		return nil
	}
	mono := e.clock.Mono()
	wall := e.clock.Wall()
	if mono <= 0 {
		return nil
	}
	reqID, err := uuid.NewV7()
	if err != nil {
		return err
	}
	req := api.LeaseRenewalRequest{
		AppliedConfigGeneration: presence.NewNullNullable[decstr.U64](),
		CurrentLeaseId:          presence.NewNullNullable[uuid.UUID](),
		NodeId:                  e.nodeID,
		NodeIncarnationId:       e.incID,
		RenewalRequestId:        reqID,
	}
	if !e.identityFrozen && !e.freezeUncertain && e.applyError == nil && e.appliedGen > 0 {
		req.AppliedConfigGeneration = presence.NewNullableWithValue(decstr.U64(e.appliedGen))
	}
	if e.lease != nil && e.lease.LeaseId != uuid.Nil {
		req.CurrentLeaseId = presence.NewNullableWithValue(e.lease.LeaseId)
	}
	// Consume the one-shot on dispatch, including failed or grant-less replies.
	if e.earlyRecoveryRenewal() {
		e.closedRecoveryRenewal = recoveryRenewal{}
	}
	e.leaseRefreshPending = false
	e.leaseAttempted = true
	e.leaseAttemptGen = 0
	if gen, err := req.AppliedConfigGeneration.Get(); err == nil {
		e.leaseAttemptGen = uint64(gen)
	}
	e.leaseAttemptAt = mono
	// The local measurement records the actual request and resulting accepted
	// lease together, after this synchronous transaction completes.
	if e.measurementEnabled() {
		defer func() { e.measureLease(reqID, mono, wall) }()
	}
	raw, err := e.client.RenewLeaseOnce(controlContext(ctx), reqID, req)
	if isRevoked(err) {
		e.markRevoked(ctx)
		return nil
	}
	if err != nil {
		var status *controlclient.StatusError
		if errors.As(err, &status) && status.RetryAfter > 0 {
			remaining := status.RetryAfter
			if !status.RetryAt.IsZero() {
				remaining = max(0, time.Until(status.RetryAt))
			}
			e.leaseRetryAt = e.clock.Mono() + remaining
			e.decision = Decide(e.input())
			if !e.decision.Serve {
				e.withdraw(localContext(ctx))
			}
		}
		e.log.Warn("lease", "err", safeErr(err))
		return ctx.Err()
	}
	e.leaseRetryAt = 0
	return e.acceptLease(ctx, raw, mono, wall)
}

func (e *Engine) needRenew() bool {
	if e.earlyRecoveryRenewal() {
		return true
	}
	if e.leaseRefreshPending || e.leaseRetryAt > 0 || !e.leaseFresh || e.lease == nil || e.leaseMono <= 0 || !e.anchorOK || (!e.identityFrozen && ((e.applyError == nil && e.leaseBehindApplied()) || (e.applyError != nil && e.leaseBehindDesired()))) {
		return true
	}
	// D-067 bounds every grant-less renewal, including an empty lease
	// received before desired bindings arrive. Reporting remains separate:
	// only in-force matching bindings report AWAITING_MEMBER_GRANTS.
	if e.leaseGrantless() {
		return e.provisionalRetryAt == 0 || e.clock.Mono() >= e.provisionalRetryAt
	}
	window := e.lease.ExpiresAt.Sub(e.lease.IssuedAt)
	deadline, ok := timeanchor.MemberDeadline(e.leaseMono, window)
	if !ok {
		return true
	}
	return timeanchor.Remaining(deadline, e.clock.Mono()) <= e.renewLead(window)+e.renewalJitter(window)
}

// A retained failure must not suppress acquisition of the desired generation's
// authorization. syncLease still omits the applied-generation ACK on that
// request; only a fresh, clean Apply can clear the failure and acknowledge it.
func (e *Engine) leaseBehindDesired() bool {
	return e.lease != nil && e.desired != nil && e.desiredOK && !e.desiredExpired &&
		e.desired.ConfigGeneration != 0 && e.lease.ConfigGeneration != e.desired.ConfigGeneration
}

func (e *Engine) leaseGrantless() bool {
	return e.leaseFresh && e.lease != nil && (e.identityFrozen || len(e.lease.Members) == 0)
}

// provisionalRenewCap is the longest gap between grant-less renewals.
// The first wait is at most one heartbeat. Every wait respects this cap.
const provisionalRenewCap = 60 * time.Second

func (e *Engine) heartbeatInterval() time.Duration {
	sec := e.cfg.HeartbeatSeconds
	if sec <= 0 {
		sec = 10
	}
	return time.Duration(sec) * time.Second
}

// provisionalWait is the delay after the streak-th provisional lease.
// Streak 1 waits one heartbeat, capped even when the heartbeat is longer.
// Each later wait doubles and then stops at provisionalRenewCap.
func (e *Engine) provisionalWait(streak int) time.Duration {
	hb := e.heartbeatInterval()
	if streak < 1 {
		streak = 1
	}
	wait := min(hb, provisionalRenewCap)
	for i := 1; i < streak; i++ {
		if wait >= provisionalRenewCap/2 {
			return provisionalRenewCap
		}
		wait *= 2
	}
	return wait
}

// noteProvisionalSchedule arms the next grant-less renewal, or clears the
// schedule when this lease carries grants. Anchor the wait to the request,
// not its response, and never let backoff postpone the lease's renewal lead.
func (e *Engine) noteProvisionalSchedule(monoSent time.Duration) {
	if !e.leaseGrantless() {
		e.provisionalStreak = 0
		e.provisionalRetryAt = 0
		return
	}
	if monoSent <= 0 {
		return
	}
	e.provisionalStreak++
	window := e.lease.ExpiresAt.Sub(e.lease.IssuedAt)
	leadAt := e.leaseMono + max(0, window-e.renewLead(window))
	e.provisionalRetryAt = min(monoSent+e.provisionalWait(e.provisionalStreak), leadAt)
}

// leaseBehindApplied is a stored lease whose config generation is not the
// generation this process has applied. The deadline path is unchanged.
// appliedGen 0 means nothing has been applied yet, so the generation
// comparison waits.
func (e *Engine) leaseBehindApplied() bool {
	if e.appliedGen == 0 || e.lease == nil {
		return false
	}
	return uint64(e.lease.ConfigGeneration) != e.appliedGen
}

// renewAppliedLease runs after this step applies a generation. One renewal
// is attempted in that same step. A lease that comes back for the applied
// generation is what the rest of the step serves. A failure leaves the
// decision already computed: forwarding stays off, and the reason is not
// lease_expired.
func (e *Engine) renewAppliedLease(ctx context.Context) error {
	if e.identityFrozen || e.applyError != nil || e.dependencyMissing || !e.leaseBehindApplied() {
		return nil
	}
	// A verified closed recovery can make a new ACK available after this
	// Step already requested the old (or null) ACK. Permit that generation
	// catch-up once; syncLease records the new ACK and still honors Retry-After.
	// This does not consume D-157's later report-bound early opportunity.
	if e.closedRecoveryHeld && e.closedRecoveryRenewal.armed && e.leaseAttemptGen != e.appliedGen {
		e.leaseAttempted = false
	}
	if err := e.syncLease(ctx); err != nil && ctx.Err() != nil {
		return err
	}
	if e.lease == nil || !e.leaseFresh || uint64(e.lease.ConfigGeneration) != e.appliedGen {
		return nil
	}
	e.evaluate(ctx)
	if err := e.enforce(ctx, e.decision); err != nil && ctx.Err() != nil {
		return err
	}
	return nil
}

// Millisecond resolution over the entire inclusive +/-10% span. rand.Int
// uses rejection sampling, so non-power-of-two ranges have no modulo bias.
func leadJitter(lead time.Duration, source io.Reader) time.Duration {
	span := lead / 10 / time.Millisecond
	if span <= 0 {
		return 0
	}
	if source == nil {
		source = rand.Reader
	}
	n, err := rand.Int(source, big.NewInt(int64(2*span+1)))
	if err != nil {
		return 0
	}
	return (time.Duration(n.Int64()) - span) * time.Millisecond
}

type renewalJitter struct {
	valid  bool
	id     uuid.UUID
	issued time.Time
	value  time.Duration
}

func (e *Engine) renewalJitter(window time.Duration) time.Duration {
	if !e.leaseJitter.valid || e.leaseJitter.id != e.lease.LeaseId || !e.leaseJitter.issued.Equal(e.lease.IssuedAt) {
		e.leaseJitter = renewalJitter{valid: true, id: e.lease.LeaseId, issued: e.lease.IssuedAt,
			value: leadJitter(e.renewLead(window), e.renewRandom)}
	}
	// A configuration change on restart may shrink the base lead. Keep the
	// saved draw, but never use an offset outside the new base's +/-10% bound.
	span := e.renewLead(window) / 10
	return max(-span, min(span, e.leaseJitter.value))
}

func (e *Engine) acceptLease(ctx context.Context, raw []byte, monoSent time.Duration, wall time.Time) error {
	sigNow := wall
	if e.anchorOK {
		if t, err := e.anchor.TrustedNow(e.bootID, e.clock, timeanchor.DefaultBackwardSkew, timeanchor.DefaultForwardSkew); err == nil {
			sigNow = t
		}
	}
	lease, err := verifyLease(raw, e.trust, sigNow)
	if err != nil {
		e.log.Warn("lease rejected")
		return nil
	}
	if lease.NodeId != e.nodeID || lease.NodeIncarnationId != e.incID || lease.SchemaVersion != api.ServingLeaseSchemaVersionN1 || !lease.ExpiresAt.After(lease.IssuedAt) || lease.MaxOfflineSeconds < 60 || lease.MaxOfflineSeconds > 86400 {
		e.log.Warn("lease rejected")
		return nil
	}
	sameBoot := e.leaseBoot == uuid.Nil || e.leaseBoot == e.bootID
	replay := e.lease != nil && lease.LeaseId == e.lease.LeaseId && !e.highestIssued.IsZero() && !lease.IssuedAt.After(e.highestIssued)
	if replay {
		if sameBoot {
			// Same lease id keeps the original monotonic send time (§16.3).
			e.leaseFresh = true
			e.noteProvisionalSchedule(monoSent)
		}
		return nil
	}
	if !e.highestIssued.IsZero() && !lease.IssuedAt.After(e.highestIssued) {
		return nil
	}
	if monoSent <= 0 {
		return nil
	}
	e.lease = &lease
	e.leaseMono = monoSent
	e.leaseBoot = e.bootID
	e.highestIssued = lease.IssuedAt.UTC()
	e.leaseFresh = true
	e.anchor = timeanchor.Anchor{
		BootID: e.bootID, Server: lease.IssuedAt.UTC(), Mono: monoSent, Wall: wall.UTC(), Trusted: true,
	}
	e.anchorOK = true
	if err := e.store.SaveLease(ctx, agentstore.Lease{
		ID: lease.LeaseId, IssuedAt: lease.IssuedAt.UTC(), ExpiresAt: lease.ExpiresAt.UTC(),
		HighestIssuedAt: e.highestIssued, Envelope: raw, MonoSent: monoSent, BootID: e.bootID,
		RenewalJitter: e.renewalJitter(lease.ExpiresAt.Sub(lease.IssuedAt)),
	}); err != nil {
		e.storageOK = false
		return err
	}
	if err := e.store.SaveAnchor(ctx, agentstore.Anchor{
		BootID: e.bootID, Server: e.anchor.Server, Mono: e.anchor.Mono, Wall: e.anchor.Wall, Trusted: true,
	}); err != nil {
		e.storageOK = false
		return err
	}
	e.noteProvisionalSchedule(monoSent)
	return nil
}

// certSerialMatches reports whether serial, the hexadecimal serial control
// sent with a certificate, names cert. Control and the test control write
// serials in different hexadecimal forms, so they are compared as numbers.
func certSerialMatches(cert *x509.Certificate, serial string) bool {
	want, ok := new(big.Int).SetString(serial, 16)
	return ok && cert != nil && cert.SerialNumber != nil && cert.SerialNumber.Cmp(want) == 0
}

// certRenewLead reads the stored certificate's lifetime once per serial. Until
// the certificate file can be read and holds the certificate the store names
// (a renewal writes the file before the store), every check uses
// certRenewFloor and reads again.
func (e *Engine) certRenewLead(serial string) time.Duration {
	if serial != "" && serial == e.certLeadSerial {
		return e.certLead
	}
	raw, err := os.ReadFile(e.cfg.certPath())
	if err != nil {
		return certRenewFloor
	}
	cert, err := certFromPEM(raw)
	if err != nil || !certSerialMatches(cert, serial) {
		return certRenewFloor
	}
	e.certLeadSerial, e.certLead = serial, certRenewLead(cert)
	return e.certLead
}

// bootClock is a clock that also counts time the host spent suspended, as
// CLOCK_BOOTTIME does. The monotonic clock stops during a suspend or a paused
// virtual machine, so a hold timed by it could outlast the certificate.
type bootClock interface{ Boot() time.Duration }

// bootNow reads the boot clock, or 0 when the engine's clock has none.
func (e *Engine) bootNow() time.Duration {
	if c, ok := e.clock.(bootClock); ok {
		return c.Boot()
	}
	return 0
}

// noteCertRenewed starts the hold after a renewal. A renewed certificate is
// due again only once its lifetime less its lead has passed, so the hold lasts
// half of that by the boot clock. Without a boot clock reading there is no
// hold.
func (e *Engine) noteCertRenewed(cert *x509.Certificate) {
	e.certRenewedAt, e.certRenewGap, e.certRenewHoldLogged = e.bootNow(), 0, false
	if e.certRenewedAt > 0 {
		e.certRenewGap = (cert.NotAfter.Sub(cert.NotBefore) - certRenewLead(cert)) / 2
	}
}

// certRenewHeld reports whether a renewal that looks due is held because the
// node renewed less than the hold ago. Expiry is judged by the wall clock when
// the time anchor cannot be verified, so a clock that runs fast makes every
// new certificate look due at once; renewing again would only mint another
// certificate that looks just as due.
func (e *Engine) certRenewHeld() bool {
	if e.certRenewGap <= 0 {
		return false
	}
	// A gap is set only with a reading above 0, so a reading lost since the
	// renewal falls below certRenewedAt and ends the hold.
	boot := e.bootNow()
	if boot < e.certRenewedAt || boot-e.certRenewedAt >= e.certRenewGap {
		return false
	}
	if !e.certRenewHoldLogged {
		e.certRenewHoldLogged = true
		e.log.Warn("certificate renewal held: the node renewed recently, so check the system clock", "held_for", (e.certRenewGap - (boot - e.certRenewedAt)).Round(time.Second).String())
	}
	return true
}

func (e *Engine) syncCert(ctx context.Context) error {
	id, ok, err := e.store.Identity(ctx)
	if err != nil || !ok {
		return err
	}
	now, good := e.verifyTime()
	if !good {
		now = e.clock.Wall()
	}
	if id.NotAfter.Sub(now) > e.certRenewLead(id.Serial) || e.certRenewHeld() {
		return nil
	}
	key, err := loadOrCreateKey(e.cfg.keyPath())
	if err != nil {
		return err
	}
	csr, reqID, err := e.persistedRenewal(ctx, key)
	if err != nil {
		return err
	}
	resp, err := e.client.RenewCertificate(controlContext(ctx), reqID, api.CertificateRenewRequest{
		CsrPem: csr, NodeId: e.nodeID, NodeIncarnationId: e.incID, RenewalRequestId: reqID,
	})
	if isRevoked(err) {
		e.markRevoked(ctx)
		return nil
	}
	if err != nil {
		e.log.Warn("certificate renewal", "err", safeErr(err))
		return nil
	}
	cert, err := certFromPEM([]byte(resp.CertificatePem))
	if err != nil || !keyMatches(cert, key) || !certSerialMatches(cert, resp.CertificateSerial) {
		e.log.Warn("certificate renewal rejected")
		return nil
	}
	if err := writeAtomic(e.cfg.certPath(), []byte(resp.CertificatePem), 0o644); err != nil {
		return err
	}
	if resp.CaChainPem != "" {
		if err := writeAtomic(e.cfg.caPath(), []byte(resp.CaChainPem), 0o644); err != nil {
			return err
		}
	}
	notAfter := resp.NotAfter.UTC()
	if notAfter.IsZero() {
		notAfter = cert.NotAfter.UTC()
	}
	if err := e.store.UpdateCertificate(ctx, resp.CertificateSerial, notAfter); err != nil {
		e.storageOK = false
		return err
	}
	if err := writeNodeFile(e.cfg.nodePath(), nodeFile{
		NodeID: e.nodeID.String(), NodeIncarnationID: e.incID.String(),
		Serial: resp.CertificateSerial, NotAfter: notAfter,
	}); err != nil {
		return err
	}
	_ = os.Remove(e.cfg.renewCSRPath())
	_ = e.store.SetMeta(ctx, "renewal_request_id", "")
	e.noteCertRenewed(cert)
	return e.loadCert()
}

// persistedRenewal reuses the CSR and renewal id that were stored before the
// request, so a crash does not mint a second renewal (§6.4).
func (e *Engine) persistedRenewal(ctx context.Context, key *ecdsa.PrivateKey) (string, uuid.UUID, error) {
	if b, err := os.ReadFile(e.cfg.renewCSRPath()); err == nil && len(bytes.TrimSpace(b)) > 0 {
		if v, ok, err := e.store.Meta(ctx, "renewal_request_id"); err != nil {
			return "", uuid.Nil, err
		} else if ok && v != "" {
			id, err := uuid.Parse(v)
			if err == nil {
				return string(b), id, nil
			}
		}
	}
	csr, err := newCSR(key)
	if err != nil {
		return "", uuid.Nil, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return "", uuid.Nil, err
	}
	if err := writeAtomic(e.cfg.renewCSRPath(), []byte(csr), 0o600); err != nil {
		return "", uuid.Nil, err
	}
	if err := e.store.SetMeta(ctx, "renewal_request_id", id.String()); err != nil {
		return "", uuid.Nil, err
	}
	return csr, id, nil
}

func (e *Engine) syncBootstrap(ctx context.Context) error {
	if fileExists(e.cfg.setupKeyPath()) {
		e.bootstrapLost = false
		return nil
	}
	if e.bootstrapLost {
		return nil
	}
	reqID, err := uuid.NewV7()
	if err != nil {
		return err
	}
	resp, err := e.client.Bootstrap(controlContext(ctx), reqID)
	if err != nil {
		var se *controlclient.StatusError
		if errors.As(err, &se) {
			switch se.Code {
			case string(api.ErrorCodeBOOTSTRAPNOTREADY):
				return nil
			case string(api.ErrorCodeBOOTSTRAPCONSUMED), string(api.ErrorCodeBOOTSTRAPEXPIRED):
				e.bootstrapLost = true
				if serr := e.store.SetMeta(ctx, "bootstrap_lost", "1"); serr != nil {
					e.storageOK = false
				}
				return nil
			}
		}
		e.log.Warn("bootstrap", "err", safeErr(err))
		return nil
	}
	if resp.SetupKey == "" {
		e.log.Warn("bootstrap empty")
		return nil
	}
	if err := writeAtomic(e.cfg.setupKeyPath(), []byte(resp.SetupKey), 0o600); err != nil {
		return err
	}
	meta, err := json.Marshal(map[string]string{
		"external_key_id": resp.ExternalKeyId,
		"expires_at":      resp.ExpiresAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return err
	}
	if err := writeAtomic(e.cfg.setupMetaPath(), append(meta, '\n'), 0o600); err != nil {
		return err
	}
	if e.hooks.AfterBootstrapPersist != nil {
		if err := e.hooks.AfterBootstrapPersist(); err != nil {
			return err
		}
	}
	e.bootstrapLost = false
	e.log.Info("bootstrap stored")
	return nil
}

// noteDesiredSync records a desired-state response, or that a verified
// document is already held. A transport error with desired == nil does
// not call it.
func (e *Engine) noteDesiredSync() {
	e.desiredSynced = true
}

// desiredInForce is this node's document inside [IssuedAt, ExpiresAt).
// The signature check is verifyDesired. The caller still has to do it.
func desiredInForce(ds api.DesiredState, node, inc uuid.UUID, now time.Time) bool {
	if ds.NodeId != node || ds.NodeIncarnationId != inc {
		return false
	}
	if ds.SchemaVersion != api.DesiredStateSchemaVersionN1 || !ds.ExpiresAt.After(ds.IssuedAt) || uint64(ds.ConfigGeneration) == 0 {
		return false
	}
	return !now.Before(ds.IssuedAt) && now.Before(ds.ExpiresAt)
}

func verifyDesired(raw []byte, ts *envelope.TrustStore, now time.Time) (api.DesiredState, error) {
	signed, _, err := envelope.Verify(raw, ts, envelope.PurposeDesiredState, now)
	if err != nil {
		return api.DesiredState{}, err
	}
	var ds api.DesiredState
	dec := json.NewDecoder(bytes.NewReader(signed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ds); err != nil {
		return api.DesiredState{}, err
	}
	return ds, nil
}

func verifyLease(raw []byte, ts *envelope.TrustStore, now time.Time) (api.ServingLease, error) {
	signed, _, err := envelope.Verify(raw, ts, envelope.PurposeLease, now)
	if err != nil {
		return api.ServingLease{}, err
	}
	var lease api.ServingLease
	dec := json.NewDecoder(bytes.NewReader(signed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&lease); err != nil {
		return api.ServingLease{}, err
	}
	return lease, nil
}

func isRevoked(err error) bool {
	var se *controlclient.StatusError
	return errors.As(err, &se) && se.Code == string(api.ErrorCodeIDENTITYREVOKED)
}

func safeErr(err error) string {
	if err == nil {
		return ""
	}
	var se *controlclient.StatusError
	if errors.As(err, &se) {
		return se.Error()
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "control request ended"
	}
	return "control request failed"
}
