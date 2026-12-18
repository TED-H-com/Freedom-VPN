// Package worker dispatches durable, fenced, at-least-once work (§14.5, §17.1).
package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/audit"
	centralconfig "github.com/TED-H-com/Freedom-VPN/internal/config"
	"github.com/TED-H-com/Freedom-VPN/internal/config/startcheck"
	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/httpapi"
	usagepkg "github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Handler must honor cancellation and make retries safe with stable external IDs,
// domain uniqueness and read-back. Receipt references already persisted evidence.
type Handler func(context.Context, db.ClaimedEvent) (receipt string, err error)
type Registry map[string]Handler

func (r Registry) Register(event string, h Handler) {
	if event == "" || h == nil || r[event] != nil {
		panic("invalid or duplicate worker handler")
	}
	r[event] = h
}

type Config struct {
	Concurrency, Attempts                        int
	Lease, JobTimeout, Poll, Backoff, MaxBackoff time.Duration
}
type Dispatcher struct {
	pool     *pgxpool.Pool
	registry Registry
	config   Config
	name     string
	log      *slog.Logger
	results  *prometheus.CounterVec
	active   prometheus.Gauge
	duration prometheus.Histogram
	dead     prometheus.Gauge
	held     prometheus.Gauge
	// due and oldest describe the outbox backlog. They have no labels; a
	// failed read resets them, so a scrape shows no series rather than an old value.
	due    *prometheus.GaugeVec
	oldest *prometheus.GaugeVec
	// backlogNext is when, in nanoseconds on the monotonic clock since started,
	// a claim loop next reads the backlog; backlogFailing is set from a failed
	// read until a read succeeds.
	started        time.Time
	backlogNext    atomic.Int64
	backlogReading atomic.Bool
	backlogFailing atomic.Bool
	// backlogReadAge is the time since this dispatcher last read its backlog,
	// so a worker whose reads stop or keep failing shows it.
	backlogReadAge *growingAge
	// The WAL archiver gauges describe the database server's archiver. They
	// have no labels; a failed read resets them like the backlog gauges.
	walArchiving       *prometheus.GaugeVec
	walArchivedAge     *growingAge
	walArchiveFailing  *prometheus.GaugeVec
	walArchiveFailures *prometheus.GaugeVec
	walFailing         atomic.Bool
	// retentionPurged is when each retention purge target last succeeded,
	// read from the audit history with the backlog; a failed read resets it.
	retentionPurged  *prometheus.GaugeVec
	retentionFailing atomic.Bool
	// The operations gauges describe the operations that still need
	// attention, by status, read with the backlog; a failed read resets them.
	operations        *prometheus.GaugeVec
	operationsOldest  *prometheus.GaugeVec
	operationsLast    *prometheus.GaugeVec
	operationsFailing atomic.Bool
	// The DNS publication gauges describe whether each active DNS profile can
	// be served and when each active threat feed approval ends, read with the
	// backlog; a failed read resets them. feedCodes holds the feed codes the
	// last read exported, so a feed that is no longer active loses its series.
	dnsMu          sync.Mutex
	dnsProfiles    *prometheus.GaugeVec
	feedValidUntil *prometheus.GaugeVec
	feedCodes      map[string]bool
	dnsFailing     atomic.Bool
	// The update target gauges describe the targets of fleet update batches
	// still in progress, by what they need, read with the backlog; a failed
	// read resets them.
	updateTargets        *prometheus.GaugeVec
	updateTargetsOldest  *prometheus.GaugeVec
	updateTargetsFailing atomic.Bool
	// The usage ledger gauges describe the ledger's mode and how long since its
	// state was last set, read with the backlog; a failed read resets them.
	ledgerMode        *prometheus.GaugeVec
	ledgerModeAge     *growingAge
	ledgerModeFailing atomic.Bool
	// The billing inbox gauges describe the provider webhook events not yet
	// applied, by processing status, read with the backlog; a failed read
	// resets them.
	billingInbox        *prometheus.GaugeVec
	billingInboxOldest  *prometheus.GaugeVec
	billingInboxFailing atomic.Bool
	// wasHeld is the last hold state this dispatcher logged, so a hold or a
	// release is logged once and not on every poll.
	holdMu  sync.Mutex
	wasHeld bool
}

func New(pool *pgxpool.Pool, r Registry, c Config, metrics prometheus.Registerer, log *slog.Logger) (*Dispatcher, error) {
	if pool == nil || c.Concurrency < 1 || c.Concurrency > 1000 || c.Attempts < 1 || c.Lease <= c.JobTimeout || c.JobTimeout <= 0 || c.Poll <= 0 || c.Backoff <= 0 || c.MaxBackoff < c.Backoff || c.MaxBackoff > 24*time.Hour || c.Lease > 24*time.Hour {
		return nil, errors.New("invalid worker configuration")
	}
	registry := Registry{}
	for k, v := range r {
		if k == "" || v == nil {
			return nil, errors.New("invalid worker handler")
		}
		registry[k] = v
	}
	d := &Dispatcher{pool: pool, registry: registry, config: c, name: uuid.Must(uuid.NewV7()).String(), log: log, started: time.Now(),
		results:  prometheus.NewCounterVec(prometheus.CounterOpts{Name: "fvpn_worker_events_total", Help: "Outbox dispatch outcomes."}, []string{"result"}),
		active:   prometheus.NewGauge(prometheus.GaugeOpts{Name: "fvpn_worker_active", Help: "Active dispatch jobs."}),
		duration: prometheus.NewHistogram(prometheus.HistogramOpts{Name: "fvpn_worker_job_seconds", Help: "Dispatch time including read-back."}),
		dead:     prometheus.NewGauge(prometheus.GaugeOpts{Name: "fvpn_worker_dead_letters", Help: "Persisted dead-letter count."}),
		held:     prometheus.NewGauge(prometheus.GaugeOpts{Name: "fvpn_worker_held", Help: "1 while the operator worker hold keeps this worker from claiming outbox work."}),
		due: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fvpn_worker_outbox_due",
			Help: "Undelivered outbox events that are due now, claimed or not, read at most every 15 seconds between claims; a fleet-wide count, the same on every worker; no series while the read fails."}, nil),
		oldest: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fvpn_worker_outbox_oldest_due_seconds",
			Help: "Seconds since the oldest undelivered outbox event became due, 0 when none is due, read at most every 15 seconds between claims; the same on every worker; no series while the read fails."}, nil),
		backlogReadAge: &growingAge{desc: prometheus.NewDesc("fvpn_worker_outbox_backlog_read_age_seconds",
			"Seconds since this worker last read its outbox backlog successfully, or since it started when no read has succeeded yet, by the worker's own clock: 0 at each successful read and growing at every scrape after it, so it keeps growing while reads fail or stop coming. A claim loop reads at most every 15 seconds, or every worker_poll_seconds when that is longer, and up to about worker_job_seconds later while every claim loop is busy.", nil, nil)},
		walArchiving: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fvpn_worker_wal_archiving",
			Help: "1 when the database server's archive_mode is on or always, 0 when it is off, read with the outbox backlog; no series while the read fails."}, nil),
		walArchivedAge: &growingAge{desc: prometheus.NewDesc("fvpn_worker_wal_last_archived_age_seconds",
			"Seconds since the database server last archived a WAL segment: the age at the last read, read with the outbox backlog, plus the time since that read, so it keeps growing if reads stop; no series while archiving is off, before the first segment is archived after a statistics reset, or while the read fails.", nil, nil)},
		walArchiveFailing: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fvpn_worker_wal_archive_failing",
			Help: "1 when the database server's last failed WAL archive attempt is newer than its last success, read with the outbox backlog; no series while archiving is off or the read fails."}, nil),
		walArchiveFailures: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fvpn_worker_wal_archive_failures",
			Help: "Failed WAL archive attempts since the database server's archiver statistics were reset, read with the outbox backlog; no series while archiving is off or the read fails."}, nil),
		retentionPurged: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fvpn_worker_retention_purge_last_timestamp_seconds",
			Help: "Unix time, by the database server's clock, at which the newest successful retention purge of each target that purge_retained accepts started, from the retention.purge rows in the audit history; 0 when the history holds none for the target, because it was never purged or its last success is older than the audit retention; read with the outbox backlog; the same on every worker; no series while the read fails."}, []string{"target"}),
		operations: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fvpn_worker_operations",
			Help: "Operations in each status that still needs attention: pending, running, failed or partially_succeeded; a failed or partially succeeded operation stays counted until it is retried; read with the outbox backlog; the same on every worker; no series while the read fails."}, []string{"status"}),
		operationsOldest: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fvpn_worker_operations_oldest_update_seconds",
			Help: "Seconds since the operation in each status that changed least recently last changed, by the database server's clock, 0 when none is in the status; read with the outbox backlog; the same on every worker; no series while the read fails."}, []string{"status"}),
		operationsLast: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fvpn_worker_operations_last_update_timestamp_seconds",
			Help: "Unix time, by the database server's clock, at which the operation in each status that changed most recently last changed, 0 when none is in the status; read with the outbox backlog; the same on every worker; no series while the read fails."}, []string{"status"}),
		dnsProfiles: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fvpn_worker_dns_profiles",
			Help: "Active DNS profiles by whether nodes can be given their resolver document: served when the profile's publication head is active and at its active revision and every threat feed revision it pins is active and inside its validity window, unserved otherwise, as from an activation until the worker publishes it or once a pinned feed approval ends or is replaced; 0 when no profile is in the state; read with the outbox backlog; the same on every worker; no series while the read fails."}, []string{"state"}),
		feedValidUntil: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fvpn_worker_threat_feed_valid_until_seconds",
			Help: "Unix time at which the validity window of each active threat feed revision ends (its payload's valid_until), by feed code, the earliest when active definitions share a code; from then on the feed is not refreshed and a DNS profile that pins the revision is not served; read with the outbox backlog; the same on every worker; no series for a feed with no active revision or while the read fails."}, []string{"feed_code"}),
		updateTargets: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fvpn_worker_update_targets",
			Help: "Active targets of fleet update batches still in progress (stored progress waiting or running), by what each needs: needs_attention when the update batch API marks the target as needing attention, as when its update failed or rolled back, the watchdog found it applying or checking for longer than the stuck window, or it reported already current on another release; otherwise waiting_online while it waits for its node, or in_progress while it is queued, downloading, verifying, applying or checking; a target that finished without needing attention is not counted, and once its batch finishes the batch operation's status carries any failure; 0 when no target is in the state; read with the outbox backlog; the same on every worker; no series while the read fails."}, []string{"state"}),
		updateTargetsOldest: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fvpn_worker_update_targets_oldest_phase_seconds",
			Help: "Seconds, by the database server's clock, since the target in each state that entered its current update phase earliest entered it, counted from the batch's creation for a target with no job yet; 0 when no target is in the state; read with the outbox backlog; the same on every worker; no series while the read fails."}, []string{"state"}),
		ledgerMode: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fvpn_worker_usage_ledger_mode",
			Help: "1 for the usage ledger's current mode and 0 for the other two: frozen from fvpn-usage-admin freeze, reconciling from begin-recovery until complete-recovery, normal otherwise; while it is not normal, workers claim only the outbox work that recovery allows and fair-use sweeps and the scheduled member work that waits for recovery do not run; read with the outbox backlog; the same on every worker; no series while the read fails."}, []string{"mode"}),
		ledgerModeAge: &growingAge{desc: prometheus.NewDesc("fvpn_worker_usage_ledger_mode_seconds",
			"Seconds since the usage ledger state was last set, by freeze, begin-recovery or complete-recovery (a repeated freeze sets it again), or since the migration that created the ledger when none has run, by the database server's clock: the age at the last read, read with the outbox backlog, plus the time since that read, so it keeps growing if reads stop; no series while the read fails.", nil, nil)},
		billingInbox: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fvpn_worker_billing_inbox",
			Help: "Billing provider webhook events in the inbox that have not been applied, by processing status: pending until a worker claims one, processing while a worker holds its claim, failed after an attempt failed, until a retry applies it; an event whose billing.inbox_received dispatch was dead-lettered stays failed; 0 when no event is in the status; read with the outbox backlog; the same on every worker; no series while the read fails."}, []string{"status"}),
		billingInboxOldest: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "fvpn_worker_billing_inbox_oldest_seconds",
			Help: "Seconds, by the database server's clock, since the oldest billing provider webhook event in each status that has not been applied was received; 0 when no event is in the status; read with the outbox backlog; the same on every worker; no series while the read fails."}, []string{"status"}),
		feedCodes: map[string]bool{}}
	// The read age counts from startup, so a worker whose reads fail from the
	// start shows a growing age and not a missing series.
	d.backlogReadAge.set(0)
	if metrics != nil {
		for _, m := range []prometheus.Collector{d.results, d.active, d.duration, d.dead, d.held, d.due, d.oldest, d.backlogReadAge, d.walArchiving, d.walArchivedAge, d.walArchiveFailing, d.walArchiveFailures, d.retentionPurged, d.operations, d.operationsOldest, d.operationsLast, d.dnsProfiles, d.feedValidUntil, d.updateTargets, d.updateTargetsOldest, d.ledgerMode, d.ledgerModeAge, d.billingInbox, d.billingInboxOldest} {
			if e := metrics.Register(m); e != nil {
				return nil, e
			}
		}
	}
	return d, nil
}
func (d *Dispatcher) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	for i := 0; i < d.config.Concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				worked, e := d.Once(ctx)
				if e != nil && ctx.Err() == nil && d.log != nil {
					d.log.Error("outbox dispatch failed", "error_code", "DISPATCH_FAILED")
				}
				if !worked || e != nil {
					t := time.NewTimer(d.config.Poll)
					select {
					case <-ctx.Done():
						t.Stop()
						return
					case <-t.C:
					}
				}
			}
		}()
	}
	wg.Wait()
	return nil
}
func (d *Dispatcher) Once(ctx context.Context) (bool, error) {
	d.observeBacklog(ctx)
	events, e := db.ClaimOutboxByLedgerMode(ctx, d.pool, d.name, 1, d.config.Lease, recoveryAllowedTypes, recoveryFilteredType, recoveryWithdrawalKinds)
	if e != nil {
		return false, e
	}
	if len(events) == 0 {
		var n int
		if e = d.pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE dead_lettered_at IS NOT NULL`).Scan(&n); e == nil {
			d.dead.Set(float64(n))
		}
		if e == nil {
			e = d.observeHold(ctx)
		}
		return false, e
	}
	event := events[0]
	// A claim succeeds only while the hold is clear, so a dispatcher that last
	// saw the hold set reads it again now and reports the release before work.
	d.holdMu.Lock()
	wasHeld := d.wasHeld
	d.holdMu.Unlock()
	if wasHeld {
		if err := d.observeHold(ctx); err != nil && d.log != nil {
			d.log.Warn("worker hold read failed after a claim", "error", err)
		}
	}
	d.active.Inc()
	defer d.active.Dec()
	start := time.Now()
	defer func() { d.duration.Observe(time.Since(start).Seconds()) }()
	if event.Attempt > d.config.Attempts {
		return true, d.deadLetter(ctx, event, "ATTEMPTS_EXHAUSTED")
	}
	handler := d.registry[event.EventType]
	code := "HANDLER_FAILED"
	var receipt string
	if handler == nil {
		e = errors.New("unregistered event")
		code = "HANDLER_MISSING"
	} else {
		jobCtx, cancel := context.WithTimeout(ctx, d.config.JobTimeout)
		receipt, e = invoke(jobCtx, handler, event)
		if e == nil {
			e = jobCtx.Err()
		}
		cancel()
	}
	if e == nil && receipt != "" {
		e = d.complete(ctx, event, receipt)
		if e == nil {
			d.results.WithLabelValues("delivered").Inc()
		}
		return true, e
	}
	// Canceled/uncertain work is retried under its original event ID. Lease expiry
	// recovers interrupted processes; no success is invented during shutdown.
	if ctx.Err() != nil {
		return true, ctx.Err()
	}
	if usagepkg.IsRestoreObservationHold(e) {
		held, err := d.retryRestoreHold(ctx, event)
		if held || err != nil {
			return true, err
		}
	}
	if event.Attempt >= d.config.Attempts {
		return true, d.deadLetter(ctx, event, code)
	}
	delay := d.config.Backoff
	for i := 1; i < event.Attempt && delay < d.config.MaxBackoff; i++ {
		delay = min(delay*2, d.config.MaxBackoff)
	}
	delay = delay/2 + time.Duration(rand.Int64N(int64(delay/2)+1))
	e = db.RetryOutbox(ctx, d.pool, event, delay)
	if e == nil {
		d.results.WithLabelValues("retry").Inc()
	}
	return true, e
}

// observeHold exports the operator worker hold and logs when it changes. The
// claim query itself enforces the hold; this only makes it visible.
func (d *Dispatcher) observeHold(ctx context.Context) error {
	h, err := db.ReadWorkerHold(ctx, d.pool)
	if err != nil {
		return err
	}
	if h.Held {
		d.held.Set(1)
	} else {
		d.held.Set(0)
	}
	d.holdMu.Lock()
	changed := h.Held != d.wasHeld
	d.wasHeld = h.Held
	d.holdMu.Unlock()
	if changed && d.log != nil {
		if h.Held {
			d.log.Warn("worker held: claiming no outbox work until release-worker", "changed_by", h.ChangedBy, "reason", h.Reason)
		} else {
			d.log.Info("worker hold released: claiming outbox work", "changed_by", h.ChangedBy)
		}
	}
	return nil
}

// backlogEvery is how often a dispatcher reads its outbox backlog. One of its
// claim loops reads it before a claim, on the connection the claim would use,
// so the read adds no connection; a slower poll interval reads it as often.
const backlogEvery = 15 * time.Second

// outboxBacklogSQL counts undelivered events that are due now, claimed or not,
// and the seconds since the oldest became due. Dead letters are never due, and
// an event waiting out a retry delay is not due yet. statement_timestamp() is
// stable, so it bounds a range on the partial (available_at,id) index for
// undelivered rows instead of scanning every one.
const outboxBacklogSQL = `SELECT count(*),coalesce(extract(epoch FROM statement_timestamp()-min(available_at)),0)::float8 FROM outbox_events WHERE delivered_at IS NULL AND dead_lettered_at IS NULL AND available_at<=statement_timestamp()`

// walArchiverSQL reads the database server's WAL archiver: whether archiving is
// on, the seconds since the last archived segment (NULL before the first one
// after a statistics reset), whether the last failure is newer than the last
// success, and the failures since the reset. Every role may read
// pg_stat_archiver and archive_mode; the times are the server's own clock.
const walArchiverSQL = `SELECT current_setting('archive_mode') IN ('on','always'),extract(epoch FROM statement_timestamp()-last_archived_time)::float8,coalesce(last_failed_time>coalesce(last_archived_time,'-infinity'),false),failed_count FROM pg_stat_archiver`

// walArchiverTimeout bounds the WAL archiver read, which has its own deadline
// so a slow backlog read cannot make it fail.
const walArchiverTimeout = 5 * time.Second

// retentionPurgeSQL reads, for each target in $1, the newest retention.purge
// audit row that purge_retained wrote for it (migration 00198), as Unix seconds
// by the server's clock, or 0 when the audit history holds none. occurred_at is
// the start of the purge's transaction. The rows share
// the fleet_config resource, so the (resource,occurred_at) index finds them.
const retentionPurgeSQL = `SELECT t.target,coalesce(extract(epoch FROM max(a.occurred_at)),0)::float8 FROM unnest($1::text[]) AS t(target) LEFT JOIN audit_events a ON a.resource='fleet_config:00000000-0000-0000-0000-000000000001' AND a.action='retention.purge' AND a.result='succeeded' AND a.after_diff->>'table'=t.target GROUP BY t.target`

// retentionPurgeTimeout bounds the retention purge read, which has its own
// deadline like the WAL archiver read.
const retentionPurgeTimeout = 5 * time.Second

// OperationAttentionStatuses are the operation statuses the worker exports:
// the ones an operator may need to act on. Succeeded and superseded operations
// are frozen; a failed or partially succeeded one stays until it is retried.
var OperationAttentionStatuses = []string{"pending", "running", "failed", "partially_succeeded"}

// operationsAttentionSQL counts the operations in each attention status, the
// seconds since the least recently changed one last changed and the Unix time
// at which the most recently changed one last changed, by the server's clock.
// The literal status list matches the partial operations_attention_idx
// (migration 00199), so the read uses that index and never scans the frozen
// history; a status with no operation returns no row.
const operationsAttentionSQL = `SELECT status,count(*),extract(epoch FROM statement_timestamp()-min(updated_at))::float8,extract(epoch FROM max(updated_at))::float8 FROM operations WHERE status IN ('pending','running','failed','partially_succeeded') GROUP BY status`

// operationsAttentionTimeout bounds the operations read, which has its own
// deadline like the WAL archiver read.
const operationsAttentionTimeout = 5 * time.Second

// DNSProfileStates are the states fvpn_worker_dns_profiles exports for the
// active DNS profiles: served when nodes can be given the profile's resolver
// document, unserved when they cannot.
var DNSProfileStates = []string{"served", "unserved"}

// dnsProfilesSQL counts the active DNS profiles whose resolver document the
// document lookup can serve and those it cannot, under the same conditions as
// latestPublishedSQL in internal/dnspublish/store: an active publication head
// at the profile's active revision, its document, and every threat feed
// revision the profile pins active and inside its validity window by the
// server's clock.
const dnsProfilesSQL = `SELECT count(*) FILTER (WHERE s.served),count(*) FILTER (WHERE NOT s.served) FROM (SELECT EXISTS(SELECT 1 FROM dns_publication_heads h JOIN dns_resolver_documents d ON d.definition_id=h.definition_id AND d.profile_revision_id=h.profile_revision_id AND d.policy_generation=h.policy_generation AND d.document_sha256=h.document_sha256 WHERE h.definition_id=p.id AND h.profile_revision_id=p.active_revision_id AND h.status='active' AND dns_profile_feeds_eligible(d.profile_revision_id,clock_timestamp())) AS served FROM policy_definitions p WHERE p.type='dns_profile' AND p.active_revision_id IS NOT NULL) s`

// threatFeedValidUntilSQL reads, for each feed code of an active threat feed
// revision, the earliest end of the revision's validity window as Unix
// seconds. Every threat feed payload gives a finite valid_until.
const threatFeedValidUntilSQL = `SELECT r.payload->>'feed_code',extract(epoch FROM min((r.payload->>'valid_until')::timestamptz))::float8 FROM policy_definitions d JOIN policy_revisions r ON r.id=d.active_revision_id WHERE r.type='threat_feed' GROUP BY 1`

// dnsPublicationTimeout bounds the DNS publication read, both of its queries,
// which has its own deadline like the WAL archiver read.
const dnsPublicationTimeout = 5 * time.Second

// UpdateTargetStates are the states fvpn_worker_update_targets exports for the
// active targets of fleet update batches still in progress.
var UpdateTargetStates = []string{"needs_attention", "waiting_online", "in_progress"}

// updateTargetsSQL counts the active targets of update batches whose stored
// progress is waiting or running by what each needs, with the seconds since
// the target that entered its current phase earliest entered it, by the
// server's clock. The target state and the attention rule are
// fleetupdate.TargetStateSQL and fleetupdate.NeedsAttentionSQL, the rules
// GetBatch reports, so the counts agree with the batch API. A target whose
// node is revoked or retired is cancelled and not counted.
const updateTargetsSQL = `SELECT CASE WHEN attention THEN 'needs_attention' WHEN state='waiting_online' THEN 'waiting_online' ELSE 'in_progress' END,count(*),extract(epoch FROM statement_timestamp()-min(since))::float8
 FROM (SELECT CASE WHEN t.target_state<>'active' THEN t.target_state
 WHEN j.id IS NOT NULL THEN j.state
 WHEN t.target_generation<n.update_generation THEN 'superseded'
 ELSE 'waiting_online' END AS state,(coalesce(j.needs_attention,false) OR coalesce(j.state IN ('failed','rolled_back','blocked'),false) OR coalesce(j.state='already_current' AND n.current_release_id IS DISTINCT FROM j.release_id,false)) AS attention,coalesce(j.phase_since,b.created_at) AS since
 FROM update_batch_progress p JOIN update_batches b ON b.id=p.batch_id JOIN update_targets t ON t.batch_id=b.id JOIN nodes n ON n.id=t.node_id
 LEFT JOIN LATERAL (SELECT id,state,needs_attention,release_id,phase_since FROM update_jobs WHERE target_id=t.id ORDER BY attempt DESC LIMIT 1) j ON true
 WHERE p.state IN ('waiting','running') AND t.target_state='active') x
 WHERE attention OR state IN ('queued','waiting_online','downloading','verifying','applying','checking')
 GROUP BY 1`

// updateTargetsTimeout bounds the update target read, which has its own
// deadline like the WAL archiver read.
const updateTargetsTimeout = 5 * time.Second

// UsageLedgerModes are the modes fvpn_worker_usage_ledger_mode exports, the
// modes the usage_ledger_state CHECK constraint allows.
var UsageLedgerModes = []string{string(usagepkg.LedgerModeNormal), string(usagepkg.LedgerModeFrozen), string(usagepkg.LedgerModeReconciling)}

// usageLedgerModeSQL reads the usage ledger singleton's mode and the seconds
// since its state was last set, by the server's clock. Every update of the row
// is a freeze, begin-recovery or complete-recovery, and touch_updated_at sets
// updated_at to the update's own time.
const usageLedgerModeSQL = `SELECT mode,extract(epoch FROM statement_timestamp()-updated_at)::float8 FROM usage_ledger_state`

// usageLedgerModeTimeout bounds the usage ledger read, which has its own
// deadline like the WAL archiver read.
const usageLedgerModeTimeout = 5 * time.Second

// BillingInboxStatuses are the statuses fvpn_worker_billing_inbox exports, the
// processing statuses the inbox_events CHECK constraint allows other than
// succeeded.
var BillingInboxStatuses = []string{"pending", "processing", "failed"}

// billingInboxSQL counts the inbox events not yet applied by processing status,
// with the seconds since the oldest in each was received, by the server's
// clock. Its filter is the predicate of billing_inbox_pending_idx, the index
// the billing worker claims through.
const billingInboxSQL = `SELECT processing_status,count(*),extract(epoch FROM statement_timestamp()-min(received_at))::float8 FROM inbox_events WHERE processing_status<>'succeeded' GROUP BY 1`

// billingInboxTimeout bounds the billing inbox read, which has its own
// deadline like the WAL archiver read.
const billingInboxTimeout = 5 * time.Second

// observeBacklog exports the outbox backlog, then the WAL archiver, the
// retention purges, the operations that need attention, the DNS publication
// state, the fleet update targets still in progress, the usage ledger mode
// and the billing inbox events not yet applied, at most once per backlogEvery
// for the whole dispatcher, with one read in flight at a time. A failed read
// never fails the claim that follows: it removes that read's series and logs
// once until a read succeeds, and the backlog read age keeps growing. A read
// cancelled by shutdown changes nothing, and a read that takes longer than its
// deadline (backlogEvery, then walArchiverTimeout, retentionPurgeTimeout,
// operationsAttentionTimeout, dnsPublicationTimeout, updateTargetsTimeout,
// usageLedgerModeTimeout and billingInboxTimeout) fails, so it cannot hold up
// a claim.
func (d *Dispatcher) observeBacklog(ctx context.Context) {
	now := int64(time.Since(d.started))
	next := d.backlogNext.Load()
	if now < next || !d.backlogNext.CompareAndSwap(next, now+int64(max(backlogEvery, d.config.Poll))) {
		return
	}
	if !d.backlogReading.CompareAndSwap(false, true) {
		return
	}
	defer d.backlogReading.Store(false)
	readCtx, cancel := context.WithTimeout(ctx, backlogEvery)
	d.readBacklog(ctx, readCtx)
	cancel()
	walCtx, cancel := context.WithTimeout(ctx, walArchiverTimeout)
	d.readWALArchiver(ctx, walCtx)
	cancel()
	purgeCtx, cancel := context.WithTimeout(ctx, retentionPurgeTimeout)
	d.readRetentionPurges(ctx, purgeCtx)
	cancel()
	operationsCtx, cancel := context.WithTimeout(ctx, operationsAttentionTimeout)
	d.readOperations(ctx, operationsCtx)
	cancel()
	dnsCtx, cancel := context.WithTimeout(ctx, dnsPublicationTimeout)
	d.readDNSPublication(ctx, dnsCtx)
	cancel()
	targetsCtx, cancel := context.WithTimeout(ctx, updateTargetsTimeout)
	d.readUpdateTargets(ctx, targetsCtx)
	cancel()
	ledgerCtx, cancel := context.WithTimeout(ctx, usageLedgerModeTimeout)
	d.readUsageLedgerMode(ctx, ledgerCtx)
	cancel()
	inboxCtx, cancel := context.WithTimeout(ctx, billingInboxTimeout)
	defer cancel()
	d.readBillingInbox(ctx, inboxCtx)
}

// readBillingInbox exports the billing inbox events not yet applied. Every
// status has its two series after a successful read, at 0 when no event is in
// it. A failed read, or one that returns a status outside the list or a status
// twice, removes every series and logs once until a read succeeds.
func (d *Dispatcher) readBillingInbox(ctx, readCtx context.Context) {
	type read struct {
		count  int64
		oldest float64
	}
	byStatus := make(map[string]read, len(BillingInboxStatuses))
	rows, err := d.pool.Query(readCtx, billingInboxSQL)
	if err == nil {
		var status string
		var r read
		_, err = pgx.ForEachRow(rows, []any{&status, &r.count, &r.oldest}, func() error {
			if _, seen := byStatus[status]; seen || !slices.Contains(BillingInboxStatuses, status) {
				return errors.New("billing inbox read returned an unexpected status")
			}
			byStatus[status] = r
			return nil
		})
	}
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		d.billingInbox.Reset()
		d.billingInboxOldest.Reset()
		if !d.billingInboxFailing.Swap(true) && d.log != nil {
			d.log.Warn("billing inbox read failed; fvpn_worker_billing_inbox is not exported until a read succeeds", "error_code", "BILLING_INBOX_READ_FAILED")
		}
		return
	}
	if d.billingInboxFailing.Swap(false) && d.log != nil {
		d.log.Info("billing inbox read recovered")
	}
	for _, status := range BillingInboxStatuses {
		r := byStatus[status]
		d.billingInbox.WithLabelValues(status).Set(float64(r.count))
		d.billingInboxOldest.WithLabelValues(status).Set(max(r.oldest, 0))
	}
}

// readUsageLedgerMode exports the usage ledger's mode and the age of its state.
// After a successful read every mode has a series, 1 for the current one. A
// failed read, a missing ledger row or a mode outside the list removes both
// gauges and logs once until a read succeeds.
func (d *Dispatcher) readUsageLedgerMode(ctx, readCtx context.Context) {
	var mode string
	var age float64
	err := d.pool.QueryRow(readCtx, usageLedgerModeSQL).Scan(&mode, &age)
	if err == nil && !slices.Contains(UsageLedgerModes, mode) {
		err = errors.New("usage ledger read returned an unexpected mode")
	}
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		d.ledgerMode.Reset()
		d.ledgerModeAge.reset()
		if !d.ledgerModeFailing.Swap(true) && d.log != nil {
			d.log.Warn("usage ledger read failed; fvpn_worker_usage_ledger_mode is not exported until a read succeeds", "error_code", "USAGE_LEDGER_READ_FAILED")
		}
		return
	}
	if d.ledgerModeFailing.Swap(false) && d.log != nil {
		d.log.Info("usage ledger read recovered")
	}
	for _, m := range UsageLedgerModes {
		v := 0.0
		if m == mode {
			v = 1
		}
		d.ledgerMode.WithLabelValues(m).Set(v)
	}
	d.ledgerModeAge.set(age)
}

// readUpdateTargets exports the active targets of fleet update batches still
// in progress. Every state has its two series after a successful read, at 0
// when no target is in it. A failed read, or one that returns a state outside
// the list or a state twice, removes every series and logs once until a read
// succeeds.
func (d *Dispatcher) readUpdateTargets(ctx, readCtx context.Context) {
	type read struct {
		count  int64
		oldest float64
	}
	byState := make(map[string]read, len(UpdateTargetStates))
	rows, err := d.pool.Query(readCtx, updateTargetsSQL)
	if err == nil {
		var state string
		var r read
		_, err = pgx.ForEachRow(rows, []any{&state, &r.count, &r.oldest}, func() error {
			if _, seen := byState[state]; seen || !slices.Contains(UpdateTargetStates, state) {
				return errors.New("update targets read returned an unexpected state")
			}
			byState[state] = r
			return nil
		})
	}
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		d.updateTargets.Reset()
		d.updateTargetsOldest.Reset()
		if !d.updateTargetsFailing.Swap(true) && d.log != nil {
			d.log.Warn("update targets read failed; fvpn_worker_update_targets is not exported until a read succeeds", "error_code", "UPDATE_TARGETS_READ_FAILED")
		}
		return
	}
	if d.updateTargetsFailing.Swap(false) && d.log != nil {
		d.log.Info("update targets read recovered")
	}
	for _, state := range UpdateTargetStates {
		r := byState[state]
		d.updateTargets.WithLabelValues(state).Set(float64(r.count))
		d.updateTargetsOldest.WithLabelValues(state).Set(max(r.oldest, 0))
	}
}

func (d *Dispatcher) readBacklog(ctx, readCtx context.Context) {
	var due int64
	var oldest float64
	if err := d.pool.QueryRow(readCtx, outboxBacklogSQL).Scan(&due, &oldest); err != nil {
		if ctx.Err() != nil {
			return
		}
		d.due.Reset()
		d.oldest.Reset()
		if !d.backlogFailing.Swap(true) && d.log != nil {
			d.log.Warn("outbox backlog read failed; fvpn_worker_outbox_due is not exported until a read succeeds", "error_code", "OUTBOX_BACKLOG_READ_FAILED")
		}
		return
	}
	if d.backlogFailing.Swap(false) && d.log != nil {
		d.log.Info("outbox backlog read recovered")
	}
	d.due.WithLabelValues().Set(float64(due))
	d.oldest.WithLabelValues().Set(max(oldest, 0))
	d.backlogReadAge.set(0)
}

func (d *Dispatcher) readWALArchiver(ctx, readCtx context.Context) {
	var archiving, failing bool
	var age *float64
	var failures int64
	if err := d.pool.QueryRow(readCtx, walArchiverSQL).Scan(&archiving, &age, &failing, &failures); err != nil {
		if ctx.Err() != nil {
			return
		}
		d.resetWALArchiver()
		if !d.walFailing.Swap(true) && d.log != nil {
			d.log.Warn("WAL archiver read failed; fvpn_worker_wal_archiving is not exported until a read succeeds", "error_code", "WAL_ARCHIVER_READ_FAILED")
		}
		return
	}
	if d.walFailing.Swap(false) && d.log != nil {
		d.log.Info("WAL archiver read recovered")
	}
	d.setWALArchiver(archiving, age, failing, failures)
}

// readRetentionPurges exports when the newest successful purge of each retention
// target started.
// A failed read, or one that does not return each target once, removes every
// series and logs once until a read succeeds.
func (d *Dispatcher) readRetentionPurges(ctx, readCtx context.Context) {
	targets := db.RetentionPurgeTargets()
	purged := make(map[string]float64, len(targets))
	rows, err := d.pool.Query(readCtx, retentionPurgeSQL, targets)
	if err == nil {
		var target string
		var at float64
		_, err = pgx.ForEachRow(rows, []any{&target, &at}, func() error {
			if _, seen := purged[target]; seen || !slices.Contains(targets, target) {
				return errors.New("retention purge read returned an unexpected target")
			}
			purged[target] = at
			return nil
		})
	}
	if err == nil && len(purged) != len(targets) {
		err = errors.New("retention purge read did not return each target once")
	}
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		d.retentionPurged.Reset()
		if !d.retentionFailing.Swap(true) && d.log != nil {
			d.log.Warn("retention purge read failed; fvpn_worker_retention_purge_last_timestamp_seconds is not exported until a read succeeds", "error_code", "RETENTION_PURGE_READ_FAILED")
		}
		return
	}
	if d.retentionFailing.Swap(false) && d.log != nil {
		d.log.Info("retention purge read recovered")
	}
	for target, at := range purged {
		d.retentionPurged.WithLabelValues(target).Set(max(at, 0))
	}
}

// operationsRead is one status's row of an operations read.
type operationsRead struct {
	count        int64
	oldest, last float64
}

// readOperations exports the operations that still need attention. Every
// status has its three series after a successful read, at 0 when no operation
// is in it. A failed read, or one that returns a status outside the list or a
// status twice, removes every series and logs once until a read succeeds.
func (d *Dispatcher) readOperations(ctx, readCtx context.Context) {
	read := make(map[string]operationsRead, len(OperationAttentionStatuses))
	rows, err := d.pool.Query(readCtx, operationsAttentionSQL)
	if err == nil {
		var status string
		var r operationsRead
		_, err = pgx.ForEachRow(rows, []any{&status, &r.count, &r.oldest, &r.last}, func() error {
			if _, seen := read[status]; seen || !slices.Contains(OperationAttentionStatuses, status) {
				return errors.New("operations read returned an unexpected status")
			}
			read[status] = r
			return nil
		})
	}
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		d.operations.Reset()
		d.operationsOldest.Reset()
		d.operationsLast.Reset()
		if !d.operationsFailing.Swap(true) && d.log != nil {
			d.log.Warn("operations read failed; fvpn_worker_operations is not exported until a read succeeds", "error_code", "OPERATIONS_READ_FAILED")
		}
		return
	}
	if d.operationsFailing.Swap(false) && d.log != nil {
		d.log.Info("operations read recovered")
	}
	for _, status := range OperationAttentionStatuses {
		r := read[status]
		d.operations.WithLabelValues(status).Set(float64(r.count))
		d.operationsOldest.WithLabelValues(status).Set(max(r.oldest, 0))
		d.operationsLast.WithLabelValues(status).Set(max(r.last, 0))
	}
}

// readDNSPublication exports how many active DNS profiles can be served and
// when each active threat feed approval ends. After a successful read both
// profile states have a series, at 0 when no profile is in the state, and each
// active feed code has one; a code with no active feed revision loses its
// series. A failed read, or one that returns a feed code twice, removes every
// series and logs once until a read succeeds.
func (d *Dispatcher) readDNSPublication(ctx, readCtx context.Context) {
	var served, unserved int64
	validUntil := map[string]float64{}
	err := d.pool.QueryRow(readCtx, dnsProfilesSQL).Scan(&served, &unserved)
	if err == nil {
		var rows pgx.Rows
		if rows, err = d.pool.Query(readCtx, threatFeedValidUntilSQL); err == nil {
			var code string
			var at float64
			_, err = pgx.ForEachRow(rows, []any{&code, &at}, func() error {
				if _, seen := validUntil[code]; seen {
					return errors.New("threat feed read returned a feed code twice")
				}
				validUntil[code] = at
				return nil
			})
		}
	}
	d.dnsMu.Lock()
	defer d.dnsMu.Unlock()
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		d.dnsProfiles.Reset()
		d.feedValidUntil.Reset()
		clear(d.feedCodes)
		if !d.dnsFailing.Swap(true) && d.log != nil {
			d.log.Warn("DNS publication read failed; fvpn_worker_dns_profiles is not exported until a read succeeds", "error_code", "DNS_PUBLICATION_READ_FAILED")
		}
		return
	}
	if d.dnsFailing.Swap(false) && d.log != nil {
		d.log.Info("DNS publication read recovered")
	}
	d.dnsProfiles.WithLabelValues("served").Set(float64(served))
	d.dnsProfiles.WithLabelValues("unserved").Set(float64(unserved))
	for code := range d.feedCodes {
		if _, active := validUntil[code]; !active {
			d.feedValidUntil.DeleteLabelValues(code)
			delete(d.feedCodes, code)
		}
	}
	for code, at := range validUntil {
		d.feedValidUntil.WithLabelValues(code).Set(at)
		d.feedCodes[code] = true
	}
}

// setWALArchiver exports one archiver read. With archiving off only
// fvpn_worker_wal_archiving remains, at 0, so an alert on the age's absence
// fires; an archiver that has archived nothing since its statistics were reset
// has no age either.
func (d *Dispatcher) setWALArchiver(archiving bool, age *float64, failing bool, failures int64) {
	if !archiving {
		d.walArchivedAge.reset()
		d.walArchiveFailing.Reset()
		d.walArchiveFailures.Reset()
		d.walArchiving.WithLabelValues().Set(0)
		return
	}
	d.walArchiving.WithLabelValues().Set(1)
	if age != nil {
		d.walArchivedAge.set(*age)
	} else {
		d.walArchivedAge.reset()
	}
	f := 0.0
	if failing {
		f = 1
	}
	d.walArchiveFailing.WithLabelValues().Set(f)
	d.walArchiveFailures.WithLabelValues().Set(float64(failures))
}

// growingAge exports an age read at one moment: the seconds since the server
// last archived a WAL segment, or since this worker last read its backlog. It
// keeps the age from the last read and adds the worker's own monotonic time
// since that read at every scrape, so the age cannot freeze at a healthy value
// when reads stop coming. The worker's clock is never compared with the
// server's.
type growingAge struct {
	desc  *prometheus.Desc
	mu    sync.Mutex
	known bool
	age   float64
	at    time.Time
}

func (a *growingAge) Describe(ch chan<- *prometheus.Desc) { ch <- a.desc }

func (a *growingAge) Collect(ch chan<- prometheus.Metric) {
	a.mu.Lock()
	known, age := a.known, a.age+time.Since(a.at).Seconds()
	a.mu.Unlock()
	if known {
		ch <- prometheus.MustNewConstMetric(a.desc, prometheus.GaugeValue, age)
	}
}

// set records an age known just now; a clock step on the server cannot make
// it negative.
func (a *growingAge) set(age float64) {
	a.mu.Lock()
	a.known, a.age, a.at = true, max(age, 0), time.Now()
	a.mu.Unlock()
}

func (a *growingAge) reset() {
	a.mu.Lock()
	a.known = false
	a.mu.Unlock()
}

func (d *Dispatcher) resetWALArchiver() {
	d.walArchiving.Reset()
	d.walArchivedAge.reset()
	d.walArchiveFailing.Reset()
	d.walArchiveFailures.Reset()
}

// restoreHoldPoll is how often held work looks again for a node's fresh
// observation. It is clamped to the configured backoff range and jittered.
const restoreHoldPoll = 30 * time.Second

// retryRestoreHold handles a job that a node's D-095 restore hold stopped. The
// hold ends with the node's next observation, not with a repair, so while the
// ledger is frozen or reconciling the retry gives back the attempt its claim
// counted (2b-3). Member and device work allowed during recovery is then not
// dead-lettered because an exit has not reported yet. In normal mode the hold
// uses the ordinary attempt budget, and the caller handles it as before.
func (d *Dispatcher) retryRestoreHold(ctx context.Context, event db.ClaimedEvent) (bool, error) {
	var restricted bool
	// A missing ledger row also restricts claims, so it restricts here too.
	if err := d.pool.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM usage_ledger_state WHERE mode='normal')`).Scan(&restricted); err != nil {
		return false, err
	}
	if !restricted {
		return false, nil
	}
	delay := min(max(restoreHoldPoll, d.config.Backoff), d.config.MaxBackoff)
	delay = delay/2 + time.Duration(rand.Int64N(int64(delay/2)+1))
	if err := db.RetryOutboxHeld(ctx, d.pool, event, delay); err != nil {
		return true, err
	}
	d.results.WithLabelValues("restore_hold").Inc()
	return true, nil
}

func invoke(ctx context.Context, h Handler, e db.ClaimedEvent) (receipt string, err error) {
	defer func() {
		if recover() != nil {
			receipt = ""
			err = errors.New("handler panic")
		}
	}()
	return h(ctx, e)
}
func (d *Dispatcher) deadLetter(ctx context.Context, event db.ClaimedEvent, code string) error {
	resourceType := api.ResourceType(event.AggregateType)
	// D-029: explicit domain aliases, never invent a type for unknown aggregates.
	switch event.AggregateType {
	case "node-incarnation":
		resourceType = api.ResourceTypeNode
	case "device":
		resourceType = api.ResourceTypeMemberDevice
	case "billing_session":
		resourceType = api.ResourceTypeCheckoutSession
	case "fleet":
		resourceType = api.ResourceTypeFleetConfig
	case "fleet_update":
		resourceType = api.ResourceTypeUpdateBatch
	}
	resource := api.ResourceRef{Type: resourceType, Id: event.AggregateID}
	after := map[string]any{"dead_lettered": true}
	fields := []string{"dead_lettered"}
	unmapped := !resourceType.Valid()
	if unmapped {
		// D-040, §15.4: unknown aggregates still terminate with an audit against
		// the fixed, seeded fleet singleton; never invent a domain resource alias.
		resource = api.ResourceRef{Type: api.ResourceTypeFleetConfig, Id: uuid.MustParse("00000000-0000-0000-0000-000000000001")}
		after["aggregate_type"] = event.AggregateType
		after["aggregate_id"] = event.AggregateID.String()
		fields = append(fields, "aggregate_type", "aggregate_id")
	}
	actorID, err := uuid.Parse(d.name)
	if err != nil {
		return errors.New("invalid worker identity")
	}
	auditEvent, err := audit.NewEvent(audit.Entry{Actor: audit.Actor{Type: api.AuditEventActorTypeSystem, ID: actorID}, Action: "outbox.dead_letter", Resource: resource, Result: api.AuditEventResultFailed, After: after, Fields: fields})
	if err != nil {
		return err
	}
	e := db.InTx(ctx, d.pool, db.TxOptions{}, func(tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, `UPDATE outbox_events SET dead_lettered_at=clock_timestamp(),last_error_code=$4,available_at='infinity',lease_owner=NULL,lease_token=NULL,lease_until=NULL WHERE id=$1 AND lease_owner=$2 AND lease_token=$3 AND lease_until>clock_timestamp() AND delivered_at IS NULL AND dead_lettered_at IS NULL`, event.ID, event.Worker, event.LeaseToken, code)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return db.ErrLeaseLost
		}
		return audit.AppendEvent(ctx, tx, auditEvent)
	})
	if e == nil {
		if unmapped {
			d.results.WithLabelValues("dead_letter_mapping_error").Inc()
			logger := d.log
			if logger == nil {
				logger = slog.Default()
			}
			logger.ErrorContext(ctx, "outbox dead letter mapping failed", "event_id", event.ID, "error_code", "AUDIT_RESOURCE_TYPE_UNKNOWN")
		}
		d.results.WithLabelValues("dead_letter").Inc()
		d.dead.Inc()
		if d.log != nil {
			d.log.Warn("outbox dead letter", "event_id", event.ID, "attempt", event.Attempt, "error_code", code)
		}
	}
	return e
}

func (d *Dispatcher) complete(ctx context.Context, event db.ClaimedEvent, receipt string) error {
	if len(receipt) > 512 {
		return errors.New("invalid evidence reference")
	}
	tag, e := d.pool.Exec(ctx, `UPDATE outbox_events SET delivered_at=clock_timestamp(),delivery_receipt=$4,lease_owner=NULL,lease_token=NULL,lease_until=NULL WHERE id=$1 AND lease_owner=$2 AND lease_token=$3 AND lease_until>clock_timestamp() AND delivered_at IS NULL AND dead_lettered_at IS NULL`, event.ID, event.Worker, event.LeaseToken, receipt)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return db.ErrLeaseLost
	}
	return nil
}

// Dependencies belong to the process. Domain builds must not start goroutines,
// read flags/environment, or open pools. Context only adds immutable values.
type Dependencies struct {
	Config  centralconfig.Config
	Pool    *pgxpool.Pool
	Metrics *prometheus.Registry
	Logger  *slog.Logger
}
type Domain struct {
	Name string
	// Describe constructs registrations without configuration, services or a pool.
	Describe func() registration
	Build    func(context.Context, Dependencies) (Built, error)
}
type Built struct {
	Jobs    Registry
	Context func(context.Context) context.Context
	// Runners is the callable compatibility view. Open supervises only the
	// budgeted RunnerRegistrations and rejects an unmatched legacy view.
	Runners             []func(context.Context) error
	RunnerRegistrations []Runner
}

func (b Built) withRunners(runners ...Runner) Built {
	b.RunnerRegistrations = runners
	b.Runners = make([]func(context.Context) error, len(runners))
	for i, runner := range runners {
		b.Runners[i] = runner.Run
	}
	return b
}

type Application struct {
	dispatcher *Dispatcher
	contexts   []func(context.Context) context.Context
	runners    []func(context.Context) error
	server     *http.Server
	shutdown   time.Duration
}

// Open validates and merges all domain registrations before any work is claimed.
// With no explicit domains it uses the production Domains list.
func Open(ctx context.Context, d Dependencies, domains ...Domain) (*Application, error) {
	catalog, err := productionRegistration()
	if err != nil {
		return nil, err
	}
	if _, err = catalog.poolSize(d.Config.WorkerConcurrency); err != nil {
		return nil, err
	}
	if d.Metrics == nil {
		d.Metrics = prometheus.NewRegistry()
	}
	if domains == nil {
		domains = Domains()
	}
	names := map[string]bool{}
	runnerNames := map[string]bool{}
	registry := Registry{}
	app := &Application{shutdown: time.Duration(d.Config.ShutdownSeconds) * time.Second}
	built := make([]Built, 0, len(domains))
	for _, domain := range domains {
		if domain.Name == "" || domain.Build == nil || names[domain.Name] {
			return nil, errors.New("invalid or duplicate worker domain")
		}
		names[domain.Name] = true
		result, e := domain.Build(ctx, d)
		if e != nil {
			return nil, fmt.Errorf("worker domain %s: %w", domain.Name, e)
		}
		if len(result.Runners) > 0 && len(result.Runners) != len(result.RunnerRegistrations) {
			return nil, fmt.Errorf("worker domain %s: runner connection peaks required", domain.Name)
		}
		for name, handler := range result.Jobs {
			if name == "" || handler == nil {
				return nil, fmt.Errorf("worker domain %s: invalid handler", domain.Name)
			}
			if catalog.Jobs[name].Peak < 1 {
				return nil, fmt.Errorf("worker event %s: connection peak required", name)
			}
			if registry[name] != nil {
				return nil, fmt.Errorf("duplicate worker event: %s", name)
			}
			registry[name] = handler
		}
		for _, run := range result.RunnerRegistrations {
			if runnerNames[run.Name] {
				return nil, fmt.Errorf("duplicate worker runner: %s", run.Name)
			}
			runnerNames[run.Name] = true
			if run.Run == nil || run.Name == "" || run.Peak < 1 {
				return nil, fmt.Errorf("worker domain %s: invalid runner or missing connection peak", domain.Name)
			}
			if catalog.runnerPeak(run.Name) != run.Peak {
				return nil, fmt.Errorf("worker runner %s: unregistered connection peak", run.Name)
			}
		}
		if result.Context != nil {
			app.contexts = append(app.contexts, result.Context)
		}
		for _, run := range result.RunnerRegistrations {
			app.runners = append(app.runners, run.Run)
		}
		built = append(built, result)
	}
	c := d.Config
	if app.shutdown <= 0 {
		return nil, errors.New("shutdown_seconds required")
	}
	dispatcher, e := New(d.Pool, registry, Config{Concurrency: c.WorkerConcurrency, Attempts: c.WorkerAttempts, Lease: time.Duration(c.WorkerLeaseSeconds) * time.Second, JobTimeout: time.Duration(c.WorkerJobSeconds) * time.Second, Poll: time.Duration(c.WorkerPollSeconds) * time.Second, Backoff: time.Duration(c.WorkerBackoffSeconds) * time.Second, MaxBackoff: time.Duration(c.WorkerBackoffMaxSeconds) * time.Second}, d.Metrics, d.Logger)
	if e != nil {
		return nil, e
	}
	app.dispatcher = dispatcher
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(d.Metrics, promhttp.HandlerOpts{}))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		probe, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if d.Pool.Ping(probe) != nil {
			apierr.Write(w, r, apierr.New(apierr.DependencyUnavailable, "Database unavailable."))
			return
		}
		w.WriteHeader(200)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		apierr.Write(w, r, apierr.New(apierr.ResourceNotFound, "Route not found."))
	})
	app.server = &http.Server{Addr: c.MetricsAddress, Handler: httpapi.Transport(d.Logger, mux), ReadHeaderTimeout: time.Duration(c.ReadTimeoutSeconds) * time.Second, ReadTimeout: time.Duration(c.ReadTimeoutSeconds) * time.Second, WriteTimeout: time.Duration(c.WriteTimeoutSeconds) * time.Second, IdleTimeout: time.Duration(c.IdleTimeoutSeconds) * time.Second}
	if d.Logger != nil {
		for i, domain := range domains {
			events := make([]string, 0, len(built[i].Jobs))
			for name := range built[i].Jobs {
				events = append(events, name)
			}
			slices.Sort(events)
			d.Logger.Info("worker domain built", "domain", domain.Name, "events", events, "runners", len(built[i].RunnerRegistrations))
		}
	}
	return app, nil
}
func (a *Application) context(ctx context.Context) context.Context {
	for _, values := range a.contexts {
		ctx = values(ctx)
	}
	return ctx
}

// Once dispatches one job through the same context composition as Run.
func (a *Application) Once(ctx context.Context) (bool, error) {
	return a.dispatcher.Once(a.context(ctx))
}

func (a *Application) Run(ctx context.Context) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	ctx = a.context(ctx)
	// Bind metrics_address before the dispatcher or a runner starts, so a
	// failure starts no work. It is a *startcheck.ListenError naming the
	// setting, the address and why, which fvpn-worker logs.
	listener, err := startcheck.Open(ctx, "fvpn-worker", startcheck.Address{Setting: "metrics_address", Address: a.server.Addr}, nil)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	results := make(chan error, len(a.runners)+2)
	go func() { results <- a.dispatcher.Run(ctx) }()
	go func() {
		e := a.server.Serve(listener)
		if errors.Is(e, http.ErrServerClosed) {
			e = nil
		}
		results <- e
	}()
	for _, run := range a.runners {
		go func() { results <- run(ctx) }()
	}
	remaining := cap(results)
	select {
	case <-ctx.Done():
	case err = <-results:
		remaining--
	}
	if ctx.Err() != nil && errors.Is(err, context.Canceled) {
		err = nil
	}
	stop()
	shutdown, cancel := context.WithTimeout(context.Background(), a.shutdown)
	defer cancel()
	if e := a.server.Shutdown(shutdown); e != nil {
		_ = a.server.Close()
		err = errors.Join(err, e)
	}
	for remaining > 0 {
		select {
		case e := <-results:
			remaining--
			if e != nil && !errors.Is(e, context.Canceled) {
				err = errors.Join(err, e)
			}
		case <-shutdown.Done():
			return errors.Join(err, shutdown.Err())
		}
	}
	return err
}
