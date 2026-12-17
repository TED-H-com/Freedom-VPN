package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/TED-H-com/Freedom-VPN/node/agent"
	"github.com/TED-H-com/Freedom-VPN/node/internal/agentstore"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
)

// statusCommand is `fvpn-agent status -config path`. It reads the agent
// database without writing to it and says in words what it records, so an
// operator on the node can see why it is or is not serving even when control
// cannot be reached or the disk is full (§17.1). It changes nothing.
func statusCommand(args []string, stdout, stderr io.Writer, now func() time.Time) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	config := fs.String("config", "", "path to agent.json")
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *config == "" {
		fmt.Fprintln(stderr, "usage: fvpn-agent status -config path")
		return 2
	}
	cfg, err := agent.LoadConfig(*config)
	if err != nil {
		if agent.ExitStatus(err) == agent.ExitUsage {
			fmt.Fprintln(stderr, "fvpn-agent: configuration error: host_reserve_bps is required and must be greater than zero")
			return agent.ExitUsage
		}
		fmt.Fprintln(stderr, "fvpn-agent:", err.Error())
		return 1
	}
	path := cfg.DBPath()
	st, err := readAgentStatus(context.Background(), path)
	if errors.Is(err, agentstore.ErrNoDatabase) {
		_, werr := fmt.Fprintf(stdout, "database: There is no agent database at %s yet. The agent creates it when it first enrolls, so this node has not enrolled.\n", path)
		if werr != nil {
			return 1
		}
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "fvpn-agent: cannot read the agent database at %s: %v\n", path, err)
		return 1
	}
	if _, err := io.WriteString(stdout, statusWords(st, now().UTC())); err != nil {
		fmt.Fprintln(stderr, "fvpn-agent: write status failed")
		return 1
	}
	return 0
}

// agentStatus is what one read of the agent database found.
type agentStatus struct {
	Path        string
	Enrollment  agentstore.Enrollment
	HasEnroll   bool
	Identity    agentstore.Identity
	HasIdentity bool
	Revoked     bool
	Frozen      bool
	Desired     agentstore.Desired
	HasDesired  bool
	Lease       agentstore.Lease
	HasLease    bool
	Outbox      agentstore.OutboxStatus
	// Report is the newest queued observation. ReportUnreadable is set when
	// a row exists but its body does not decode.
	Report           *api.ObservationReport
	ReportUnreadable bool
}

// readAgentStatus reads every part from one snapshot, so the lines agree
// with each other even while the agent keeps writing.
func readAgentStatus(ctx context.Context, path string) (agentStatus, error) {
	store, err := agentstore.OpenReadOnly(path)
	if err != nil {
		return agentStatus{}, err
	}
	defer store.Close()
	st := agentStatus{Path: path}
	err = store.View(ctx, func(r *agentstore.Store) error {
		var err error
		if st.Enrollment, st.HasEnroll, err = r.Enrollment(ctx); err != nil {
			return fmt.Errorf("enrollment: %w", err)
		}
		if st.Identity, st.HasIdentity, err = r.Identity(ctx); err != nil {
			return fmt.Errorf("identity: %w", err)
		}
		for key, flag := range map[string]*bool{"revoked": &st.Revoked, "identity_frozen": &st.Frozen} {
			v, ok, err := r.Meta(ctx, key)
			if err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
			*flag = ok && v == "1"
		}
		if st.Desired, st.HasDesired, err = r.Desired(ctx); err != nil {
			return fmt.Errorf("desired state: %w", err)
		}
		if st.Lease, st.HasLease, err = r.Lease(ctx); err != nil {
			return fmt.Errorf("lease: %w", err)
		}
		if st.Outbox, err = r.OutboxStatus(ctx); err != nil {
			return fmt.Errorf("reports: %w", err)
		}
		raw, ok, err := r.NewestObservation(ctx)
		if err != nil {
			return fmt.Errorf("reports: %w", err)
		}
		if ok {
			var rep api.ObservationReport
			if json.Unmarshal(raw, &rep) != nil {
				st.ReportUnreadable = true
			} else {
				st.Report = &rep
			}
		}
		return nil
	})
	if err != nil {
		return agentStatus{}, err
	}
	return st, nil
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// passed adds a note when a recorded time is already behind the host clock.
// The agent itself judges deadlines by its time anchor, not by this clock.
func passed(t, now time.Time) string {
	if !t.IsZero() && !now.Before(t) {
		return " That time has passed."
	}
	return ""
}

// statusWords writes one labeled line per subject, in a fixed order.
func statusWords(st agentStatus, now time.Time) string {
	var b strings.Builder
	line := func(label, text string) { b.WriteString(label + ": " + text + "\n") }
	line("database", "Read from "+st.Path+" at "+stamp(now)+".")
	line("enrollment", enrollmentWords(st))
	if st.HasIdentity {
		line("certificate", "Serial "+recorded(st.Identity.Serial)+", valid until "+stamp(st.Identity.NotAfter)+"."+passed(st.Identity.NotAfter, now))
	}
	if st.Revoked {
		line("revoked", "Control revoked this node, so member forwarding stays off. Reinstalling it with a new enrollment code brings it back as a new install.")
	}
	if st.Frozen {
		line("frozen", "Control's clone check froze this install's identity, so member forwarding stays off. Revoke the node and reinstall it with a new enrollment code.")
	}
	line("desired state", desiredWords(st, now))
	line("lease", leaseWords(st, now))
	reportLines(st, line)
	line("reports", outboxWords(st.Outbox))
	return b.String()
}

func enrollmentWords(st agentStatus) string {
	switch {
	case st.HasIdentity:
		s := "This node enrolled as node " + st.Identity.NodeID.String() + " (install " + st.Identity.IncarnationID.String() + ")"
		if st.HasEnroll && !st.Enrollment.EnrolledAt.IsZero() {
			s += " at " + stamp(st.Enrollment.EnrolledAt)
		}
		return s + "."
	case st.HasEnroll && st.Enrollment.Status == agentstore.StatusPending:
		return "Enrollment request " + st.Enrollment.RequestID.String() + " started at " + stamp(st.Enrollment.CreatedAt) + " and has no answer from control recorded yet."
	case st.HasEnroll:
		return "The enrollment record says " + recorded(st.Enrollment.Status) + ", but no node identity is stored."
	default:
		return "This node has not enrolled yet."
	}
}

var publicationWords = map[string]string{
	string(api.PublicationIntentPublished):   "published to members",
	string(api.PublicationIntentUnpublished): "not published to members",
	string(api.PublicationIntentDisabled):    "disabled for members",
}

func desiredWords(st agentStatus, now time.Time) string {
	if !st.HasDesired {
		return "No desired state from control is stored yet."
	}
	d := st.Desired
	pub, ok := publicationWords[d.Publication]
	if !ok {
		pub = "marked " + recorded(d.Publication)
	}
	s := "Control's generation " + strconv.FormatUint(d.Generation, 10) + " is stored, with this node " + pub + ", signed until " + stamp(d.ExpiresAt) + "." + passed(d.ExpiresAt, now)
	switch {
	case !d.HasApplied:
		s += " The agent has not applied any generation yet."
	case d.Applied == d.Generation:
		s += " The agent has applied it."
	default:
		s += " The agent last applied generation " + strconv.FormatUint(d.Applied, 10) + "."
	}
	return s
}

func leaseWords(st agentStatus, now time.Time) string {
	if !st.HasLease {
		return "No serving lease is stored."
	}
	l := st.Lease
	return "Lease " + l.ID.String() + ", issued at " + stamp(l.IssuedAt) + ", runs until " + stamp(l.ExpiresAt) + "." + passed(l.ExpiresAt, now)
}

var safetyWords = map[api.SafetyStatus]string{
	api.SafetyStatusPassed:  "had passed",
	api.SafetyStatusFailed:  "had failed",
	api.SafetyStatusExpired: "had expired",
	api.SafetyStatusUnknown: "were not known yet",
}

var dataHealthWords = map[api.DataHealth]string{
	api.DataHealthHealthy:  "was healthy",
	api.DataHealthDegraded: "was degraded",
	api.DataHealthFailed:   "had failed",
	api.DataHealthUnknown:  "had not been checked yet",
}

var provisioningWords = map[api.ProvisioningState]string{
	api.ProvisioningStateReady:    "were complete",
	api.ProvisioningStateApplying: "were being applied",
	api.ProvisioningStatePending:  "were waiting to be applied",
	api.ProvisioningStateFailed:   "had failed to apply",
}

// blockWords says why member forwarding is off, one clause per reason.
var blockWords = map[api.ForwardingBlockReason]string{
	api.ForwardingBlockReasonIdentityInvalid:        "the node is not enrolled, was revoked, or its identity is frozen",
	api.ForwardingBlockReasonProvisioningIncomplete: "control's one-time NetBird setup key was used or expired before this node saved it",
	api.ForwardingBlockReasonClockUntrusted:         "the node's clock has not been checked against control since it started",
	api.ForwardingBlockReasonMeterStorageFailed:     "the agent could not save its state or usage records",
	api.ForwardingBlockReasonOutboxFull:             "too many reports or usage records wait to be sent",
	api.ForwardingBlockReasonDiskLow:                "the disk is too full to keep usage records safely",
	api.ForwardingBlockReasonRecoveryRequired:       "an update or usage recovery step has to finish first",
	api.ForwardingBlockReasonMeterPathInvalid:       "usage metering cannot count member traffic on this path",
	api.ForwardingBlockReasonSafetyCheckFailed:      "a safety check has not passed (isolation, the last apply, speed limits, the tunnel probe or DNS)",
	api.ForwardingBlockReasonPolicyExpired:          "the signed desired state has expired",
	api.ForwardingBlockReasonPolicyMissing:          "no valid signed desired state or lease is in force for this generation",
	api.ForwardingBlockReasonNotPublished:           "control has not published this node to members",
	api.ForwardingBlockReasonReleaseNotSupported:    "control does not list this release as one that may serve",
	api.ForwardingBlockReasonLeaseExpired:           "the serving lease is not in force or admits no member device",
	api.ForwardingBlockReasonAwaitingMemberGrants:   "the serving lease has no member grants yet",
	api.ForwardingBlockReasonUpdateInProgress:       "an update is in progress",
}

// checkNames are the node check names as the portal says them.
var checkNames = map[api.NodeCheckName]string{
	api.NodeCheckNameInternetOnly:     "Internet-only routing",
	api.NodeCheckNameDnsPolicy:        "DNS policy",
	api.NodeCheckNameTunnelProbe:      "Tunnel probe",
	api.NodeCheckNameSourceBinding:    "Member address binding",
	api.NodeCheckNameMeterPath:        "Usage metering",
	api.NodeCheckNameQos:              "Speed limits",
	api.NodeCheckNameLease:            "Serving lease",
	api.NodeCheckNamePolicySignature:  "Signed policy",
	api.NodeCheckNameReleaseSupported: "Supported release",
	api.NodeCheckNameStorage:          "Storage",
}

func word[K ~string](m map[K]string, k K, verb string) string {
	if w, ok := m[k]; ok {
		return w
	}
	return verb + " " + recorded(string(k))
}

func reportLines(st agentStatus, line func(label, text string)) {
	switch {
	case st.Report == nil && st.ReportUnreadable:
		line("last report", "The newest report could not be read.")
		return
	case st.Report == nil:
		line("last report", "The agent has not queued a report yet.")
		return
	}
	r := st.Report
	fwd := "off"
	if r.MemberForwardingEnabled {
		fwd = "on"
	}
	line("last report", "At "+stamp(r.ObservedAt)+" the agent found member forwarding "+fwd+
		". Its safety checks "+word(safetyWords, r.SafetyStatus, "were")+
		", the member traffic path "+word(dataHealthWords, r.DataHealth, "was")+
		" and its settings "+word(provisioningWords, r.ProvisioningState, "were")+".")
	if len(r.ForwardingBlockReasons) > 0 {
		var why []string
		for _, reason := range r.ForwardingBlockReasons {
			w, ok := blockWords[reason]
			if !ok {
				w = "reason " + recorded(string(reason))
			}
			why = append(why, w)
		}
		line("forwarding off because", strings.Join(why, "; ")+".")
	}
	var failed, notRun []string
	checks := append([]api.NodeCheck(nil), r.Checks...)
	sort.SliceStable(checks, func(i, j int) bool { return checks[i].Name < checks[j].Name })
	for _, c := range checks {
		name, ok := checkNames[c.Name]
		if !ok {
			name = "Check " + recorded(string(c.Name))
		}
		switch c.Status {
		case api.HealthCheckStatusFailed:
			var parts []string
			if code, err := c.ErrorCode.Get(); err == nil && code != "" {
				parts = append(parts, recorded(string(code)))
			}
			if c.Detail != nil && strings.TrimSpace(*c.Detail) != "" {
				parts = append(parts, clean(*c.Detail))
			}
			if len(parts) > 0 {
				name += " (" + strings.Join(parts, ": ") + ")"
			}
			failed = append(failed, name)
		case api.HealthCheckStatusNotRun:
			notRun = append(notRun, name)
		case api.HealthCheckStatusPassed:
		default:
			failed = append(failed, name+" (result "+recorded(string(c.Status))+")")
		}
	}
	if len(failed) > 0 {
		line("failed checks", strings.Join(failed, "; ")+".")
	}
	if len(notRun) > 0 {
		line("checks not run", strings.Join(notRun, ", ")+".")
	}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

func outboxWords(o agentstore.OutboxStatus) string {
	var s string
	switch {
	case o.Pending > 0:
		verb := "wait"
		if o.Pending == 1 {
			verb = "waits"
		}
		s = plural(o.Pending, "report", "reports") + " " + verb + " for control to accept, the oldest queued at " + stamp(o.OldestPendingAt) + "."
		if o.Accepted > 0 {
			s += " Control last accepted a report at " + stamp(o.NewestAcceptedAt) + "."
		} else {
			s += " Control has not accepted any report yet."
		}
	case o.Accepted > 0:
		s = "Control has accepted every report; the last at " + stamp(o.NewestAcceptedAt) + "."
	default:
		s = "No report is queued for control."
	}
	if o.Conflict > 0 {
		kept := "they are"
		if o.Conflict == 1 {
			kept = "it is"
		}
		s += " Control refused " + plural(o.Conflict, "report", "reports") + " as conflicting; " + kept + " kept and not sent again."
	}
	return s
}

var plainToken = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,79}$`)

// recorded prints a value from the database as is when it is one plain
// word, and quoted on one line otherwise, cut to 80 characters.
func recorded(v string) string {
	if plainToken.MatchString(v) {
		return v
	}
	r := []rune(v)
	if len(r) > 80 {
		return strconv.Quote(string(r[:80])) + "…"
	}
	return strconv.Quote(v)
}

// clean keeps a check's operator-facing detail on one line, cut to 200
// characters. Control characters become spaces.
func clean(v string) string {
	r := []rune(strings.Join(strings.FieldsFunc(v, func(c rune) bool { return unicode.IsSpace(c) || unicode.IsControl(c) }), " "))
	if len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return string(r)
}
