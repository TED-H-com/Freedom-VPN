package updater

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/internal/healthattest"
	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
	"github.com/TED-H-com/Freedom-VPN/pkg/envelope"
	"github.com/google/uuid"
)

// Config is the updater's on-node configuration. It holds paths, never key
// bytes. The release private key is not a field: it lives only on the build
// machine (§16.2). allow_loopback is TEST ONLY.
type Config struct {
	Layout        Layout    `json:"layout"`
	NodeID        uuid.UUID `json:"node_id"`
	IncarnationID uuid.UUID `json:"incarnation_id"`
	// BootID is optional. The kernel boot id is used when
	// /proc/sys/kernel/random/boot_id is readable. This field is the fallback.
	BootID            uuid.UUID `json:"boot_id,omitempty"`
	bootIDFromConfig  bool
	Revoked           bool        `json:"revoked"`
	Platform          Platform    `json:"platform"`
	ReleaseTrust      string      `json:"release_trust"`
	DesiredTrust      string      `json:"desired_trust"`
	DesiredState      string      `json:"desired_state"`
	RevokedReleaseIDs []uuid.UUID `json:"revoked_release_ids"`
	MeterCheckpoint   string      `json:"meter_checkpoint"`
	// MeterCheckpointWaitMS bounds the final-sample handshake. Zero uses 30s.
	MeterCheckpointWaitMS int      `json:"meter_checkpoint_wait_ms,omitempty"`
	StopCommand           []string `json:"stop_command"`
	StartCommand          []string `json:"start_command"`
	// ResultURL is the central /api/v1/agent/update-results endpoint. Empty
	// permits local work but leaves receipts pending; explicit Flush fails.
	ResultURL     string `json:"result_url"`
	MTLSCert      string `json:"mtls_cert"`
	MTLSKey       string `json:"mtls_key"`
	MTLSCA        string `json:"mtls_ca"`
	AllowLoopback bool   `json:"allow_loopback"`
	// AllowedArtifactOrigins exempts listed artifact, manifest and result
	// origins from the private and CGNAT guard (D-046). An entry matches a URL
	// when the scheme, host and effective port are equal. The effective port without
	// an explicit port is the scheme default: 443 for https and 80 for http.
	// Empty keeps the guard. The dev stack sets this explicitly. It does not
	// allow every private address.
	AllowedArtifactOrigins []string `json:"allowed_artifact_origins,omitempty"`
	// ProbePeer names the dedicated synthetic peer and exact sockets for the
	// D-063 health challenge. The agent checks live member/host exclusions.
	ProbePeer *healthattest.ChallengeProbe `json:"probe_peer,omitempty"`
	// AgentConfig supplies control and resolver addresses for probe exclusions.
	// Empty selects /etc/vpn-node/agent.json; only a configured probe reads it.
	AgentConfig  string `json:"agent_config,omitempty"`
	probeSources probeAddressSources
}

// LoadConfig reads a config file. Unknown fields are rejected. Empty layout
// fields fall back to DefaultLayout.
func LoadConfig(path string) (Config, error) {
	return loadConfig(path, probeAddressSources{})
}

func loadConfig(path string, sources probeAddressSources) (Config, error) {
	return loadConfigWithBootFile(path, sources, "/proc/sys/kernel/random/boot_id")
}

func loadConfigWithBootFile(path string, sources probeAddressSources, bootFile string) (Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var c Config
	if err := dec.Decode(&c); err != nil {
		return Config{}, &ConfigJSONError{Err: err}
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return Config{}, &ConfigJSONError{}
	}
	c.probeSources = sources
	if err := c.probeEnvironment().validate(context.Background(), c.ProbePeer); err != nil {
		return Config{}, err
	}
	d := DefaultLayout()
	if c.Layout.Releases == "" {
		c.Layout.Releases = d.Releases
	}
	if c.Layout.Current == "" {
		c.Layout.Current = d.Current
	}
	if c.Layout.Identity == "" {
		c.Layout.Identity = d.Identity
	}
	if c.Layout.State == "" {
		c.Layout.State = d.State
	}
	if c.Layout.Journal == "" {
		c.Layout.Journal = d.Journal
	}
	if c.Layout.Lock == "" {
		c.Layout.Lock = d.Lock
	}
	if c.Layout.Staging == "" {
		c.Layout.Staging = d.Staging
	}
	if c.Layout.Trust == "" {
		c.Layout.Trust = d.Trust
	}
	if err := notSet(
		setting{"node_id", c.NodeID == uuid.Nil},
		setting{"incarnation_id", c.IncarnationID == uuid.Nil},
	); err != nil {
		return Config{}, err
	}
	boot, fromConfig, err := resolveBootID(c.BootID, bootFile)
	if err != nil {
		return Config{}, err
	}
	c.BootID = boot
	c.bootIDFromConfig = fromConfig
	if err := notSet(
		setting{"platform.os_id", c.Platform.OSID == ""},
		setting{"platform.os_version", c.Platform.OSVersion == ""},
		setting{"platform.architecture", c.Platform.Architecture == ""},
		setting{"platform.updater_version", c.Platform.UpdaterVersion == ""},
	); err != nil {
		return Config{}, err
	}
	if err := notSet(
		setting{"release_trust", c.ReleaseTrust == ""},
		setting{"desired_trust", c.DesiredTrust == ""},
		setting{"desired_state", c.DesiredState == ""},
		setting{"meter_checkpoint", c.MeterCheckpoint == ""},
	); err != nil {
		return Config{}, err
	}
	if _, err := meterWaitDuration(c.MeterCheckpointWaitMS); err != nil {
		return Config{}, err
	}
	if err := validateOrigins(c.AllowedArtifactOrigins); err != nil {
		return Config{}, err
	}
	return c, nil
}

// Engine builds the node engine. Isolation, DNS and the tunnel probe come
// from a challenge-bound attestation in the journal directory (D-053, §13.9).
// Service commands that are empty fail closed at stop.
func (c Config) Engine() (*Engine, error) {
	wait, err := meterWaitDuration(c.MeterCheckpointWaitMS)
	if err != nil {
		return nil, &SettingError{Setting: "meter_checkpoint_wait_ms", Err: err}
	}
	if err := c.probeEnvironment().validate(context.Background(), c.ProbePeer); err != nil {
		return nil, &SettingError{Setting: "probe_peer", Err: err}
	}
	rel, err := readTrust(c.ReleaseTrust)
	if err != nil {
		return nil, &SettingError{Setting: "release_trust", Path: c.ReleaseTrust, Err: err}
	}
	desired, err := readTrust(c.DesiredTrust)
	if err != nil {
		return nil, &SettingError{Setting: "desired_trust", Path: c.DesiredTrust, Err: err}
	}
	client, err := NewMTLSClient(c.MTLSCert, c.MTLSKey, c.MTLSCA)
	if err != nil {
		return nil, err
	}
	node := Node{ID: c.NodeID, Incarnation: c.IncarnationID, BootID: c.BootID, Revoked: c.Revoked}
	gate := FileGate{Path: filepath.Join(c.Layout.Journal, "forwarding.blocked")}
	origins := append([]string(nil), c.AllowedArtifactOrigins...)
	var sender ResultSink
	if c.ResultURL != "" {
		if err := checkURLPolicy(c.ResultURL, urlPolicy{AllowLoopback: c.AllowLoopback, AllowedOrigins: origins}); err != nil {
			return nil, &SettingError{Setting: "result_url", Err: err}
		}
		sender = HTTPSink{URL: c.ResultURL, Client: client, AllowLoopback: c.AllowLoopback, AllowedOrigins: origins}
	}
	return &Engine{
		Layout:       c.Layout,
		Node:         node,
		Platform:     c.Platform,
		ReleaseTrust: rel,
		DesiredTrust: desired,
		Source: GuardSource{
			Inner: FileSource{
				Path: c.DesiredState, Trust: desired, Node: node,
				Revoked: append([]uuid.UUID(nil), c.RevokedReleaseIDs...),
			},
			Gate: gate,
		},
		HTTP:              client,
		Meter:             FileMeter{Path: c.MeterCheckpoint, Wait: wait},
		Services:          CommandServices{StopCmd: c.StopCommand, StartCmd: c.StartCommand},
		Health:            &NodeChecks{Journal: c.Layout.Journal, Node: node, rt: &checkRT{}},
		Gate:              gate,
		Migrator:          noMigrator{},
		Sender:            sender,
		Download:          DefaultDownload(),
		AllowLoopback:     c.AllowLoopback,
		AllowedOrigins:    origins,
		ProbePeer:         cloneProbePeer(c.ProbePeer),
		probeEnv:          c.probeEnvironment(),
		bootIDFromConfig:  c.bootIDFromConfig,
		RevokedReleaseIDs: append([]uuid.UUID(nil), c.RevokedReleaseIDs...),
	}, nil
}

// resolveBootID prefers the kernel boot id. configured is used only when that
// file is missing or not a UUID. fromConfig is true in that fallback.
func resolveBootID(configured uuid.UUID, path string) (id uuid.UUID, fromConfig bool, err error) {
	b, rerr := os.ReadFile(path)
	if rerr == nil {
		parsed, perr := uuid.Parse(strings.TrimSpace(string(b)))
		if perr == nil && parsed != uuid.Nil {
			return parsed, false, nil
		}
	}
	if configured == uuid.Nil {
		return uuid.Nil, false, ErrBootIDRequired
	}
	return configured, true, nil
}

func readTrust(path string) (*envelope.TrustStore, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	ts, err := envelope.ParseNodeTrustStoreJSON(b)
	if err != nil {
		return nil, fmt.Errorf("updater: trust %s: %w", filepath.Base(path), err)
	}
	return ts, nil
}

// ExitBusy identifies live lock contention (D-155).
const ExitBusy = 3

// ExitAgentPending means recover -agent acquired the lock and found an
// open transaction. Only this result calls for an independent updater run.
const ExitAgentPending = 4

// ExitCode maps an engine error to a process status. 2 means member
// forwarding must stay off (§13.5, §13.9) and takes precedence over ExitBusy.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	if errors.Is(err, ErrMembersBlocked) {
		return 2
	}
	if errors.Is(err, errAgentPending) {
		return ExitAgentPending
	}
	var op *OpError
	if errors.As(err, &op) && op.Code == apierr.UpdateBusy && op.Detail == "lock" {
		return ExitBusy
	}
	return 1
}

// FileGate is the stand-in forwarding latch the agent reads before it
// enables member forwarding. The real nftables gate belongs to the agent.
// Block preserves an existing latch; Unblock removes and fsyncs it. Both are
// idempotent. A new latch gets an opaque identity for withdrawal detection.
// D-125 acknowledges this exact identity only after withdrawal/finalization;
// the latch alone is not evidence that the agent has completed its barrier.
type FileGate struct {
	Path string
}

func (g FileGate) Block(context.Context) error {
	if g.Path == "" {
		return errors.New("updater: no forwarding gate")
	}
	if err := os.MkdirAll(filepath.Dir(g.Path), 0o700); err != nil {
		return err
	}
	if _, err := readMeterFile(g.Path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return fsutil.WriteFileAtomic(g.Path, []byte(uuid.NewString()+"\n"), 0o600)
}

func (g FileGate) Unblock(context.Context) error {
	if g.Path == "" {
		return errors.New("updater: no forwarding gate")
	}
	err := os.Remove(g.Path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return fsutil.SyncDir(filepath.Dir(g.Path))
}

// Blocked reports whether the latch file is present.
func (g FileGate) Blocked() bool {
	if g.Path == "" {
		return true
	}
	_, err := os.Lstat(g.Path)
	return err == nil
}

// noMigrator refuses a schema change. Config.Engine installs it so a release
// that needs a migration fails before services stop when no migrator was
// supplied (D-034c).
type noMigrator struct{}

func (noMigrator) Migrate(context.Context, int, int, string, string) error {
	return permanent(apierr.MigrationFailed, "no state migrator configured")
}

func (e *Engine) migrationUnsupported() bool {
	if e.Migrator == nil {
		return true
	}
	_, ok := e.Migrator.(noMigrator)
	return ok
}

func (m FileMeter) OpenEpoch(context.Context) (string, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", err
	}
	return id.String(), nil
}

// CommandServices runs the configured stop and start commands. An empty
// command fails closed: the updater does not guess systemd. Start appends
// the release directory as the last argument and does not execute anything
// from the manifest (§13.5).
type CommandServices struct {
	StopCmd  []string
	StartCmd []string
}

func (c CommandServices) Stop(ctx context.Context) error {
	return runArgv(ctx, c.StopCmd, nil)
}

func (c CommandServices) Start(ctx context.Context, releaseDir string) error {
	if releaseDir == "" {
		return errors.New("updater: empty release directory")
	}
	return runArgv(ctx, c.StartCmd, []string{releaseDir})
}

// RequestRecovery queues the packaged updater without waiting for its job.
// The updater can stop the requesting agent during a switch or rollback.
func RequestRecovery(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return runArgv(ctx, []string{"systemctl", "--no-block", "start", "fvpn-updater.service"}, nil)
}

func runArgv(ctx context.Context, argv, extra []string) error {
	if len(argv) == 0 || argv[0] == "" {
		return errors.New("updater: service command is not configured")
	}
	args := append(append([]string{}, argv[1:]...), extra...)
	// A service job can wait on other units even after boot readiness.
	// Bound each call independently so a failed start can still roll back.
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], args...)
	// Leave output on the null device. A descendant retaining a pipe must
	// not keep Wait blocked after the command is killed.
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("updater: service command failed: %w", err)
	}
	return nil
}

// FileSource reads a desired-state envelope from disk and verifies it on
// every read (§13.4, §14.7). The agent writes the file; the updater does
// not trust it until the signature checks.
type FileSource struct {
	Path    string
	Trust   *envelope.TrustStore
	Node    Node
	Revoked []uuid.UUID
	Now     func() time.Time
	Log     *slog.Logger
}

func (s FileSource) Current(context.Context) (Work, error) {
	b, err := os.ReadFile(s.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// A dangling symlink is an unreadable configured file, not a
			// fresh layout with no desired state.
			if _, statErr := os.Lstat(s.Path); !errors.Is(statErr, os.ErrNotExist) {
				return Work{}, err
			}
			s.logger().Info("desired-state file is absent")
			return Work{}, ErrNoWork
		}
		return Work{}, err
	}
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	return WorkFromEnvelope(b, s.Trust, s.Node, now, s.Revoked)
}

func (s FileSource) logger() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// GuardSource turns member forwarding off when the desired state cannot be
// verified. ErrNoWork is not a failure: a valid state with no job leaves
// the latch to the last publication decision (§13.2).
type GuardSource struct {
	Inner Source
	Gate  Gate
}

func (s GuardSource) Current(ctx context.Context) (Work, error) {
	w, err := s.Inner.Current(ctx)
	if err != nil && !errors.Is(err, ErrNoWork) && s.Gate != nil {
		_ = s.Gate.Block(ctx)
	}
	return w, err
}

// WorkFromEnvelope verifies a desired-state envelope and builds the work
// item. revoked is the unsigned release-support list from the agent. A
// present signed revoked_release_ids member, including an empty array, is
// returned in SignedRevoked and does not replace that list. An absent
// member leaves SignedRevoked nil so the caller keeps today's unsigned
// behaviour. PolicyGeneration is the envelope's config_generation (D-043),
// not the update job generation. ErrNoWork still carries that policy and
// any signed revocations so a revoked current release can be stopped
// without an install job.
func WorkFromEnvelope(raw []byte, trust *envelope.TrustStore, node Node, now time.Time, revoked []uuid.UUID) (Work, error) {
	signed, _, err := envelope.Verify(raw, trust, envelope.PurposeDesiredState, now)
	if err != nil {
		if errors.Is(err, envelope.ErrKeyUntrusted) {
			return Work{}, permanent(apierr.KeyUntrusted, "desired state")
		}
		return Work{}, permanent(apierr.SignatureInvalid, "desired state")
	}
	var ds api.DesiredState
	if err := json.Unmarshal(signed, &ds); err != nil {
		return Work{}, permanent(apierr.SignatureInvalid, "desired state")
	}
	if ds.NodeId != node.ID || ds.NodeIncarnationId != node.Incarnation {
		return Work{}, permanent(apierr.IncarnationMismatch, "desired state")
	}
	// Validity is half-open [issued_at, expires_at) (§14.7).
	if now.Before(ds.IssuedAt) || !now.Before(ds.ExpiresAt) {
		return Work{}, permanent(apierr.AuthorizationExpired, "desired state")
	}
	if len(ds.ServingReleaseIds) == 0 {
		return Work{}, permanent(apierr.MinimumVersionViolation, "empty serving set")
	}
	work := Work{
		Serving:          append([]uuid.UUID(nil), ds.ServingReleaseIds...),
		Revoked:          append([]uuid.UUID(nil), revoked...),
		PolicyGeneration: ds.ConfigGeneration,
		PolicyKnown:      true,
	}
	if ds.RevokedReleaseIds != nil {
		ids := append([]uuid.UUID(nil), (*ds.RevokedReleaseIds)...)
		work.SignedRevoked = &ids
	}
	// The disk reader previously treated both omitted and null update as no
	// work. Keep that behavior; central producers must emit the required member.
	if !ds.Update.IsSpecified() || ds.Update.IsNull() {
		work.Intent.PublicationIntent = ds.PublicationIntent
		work.Intent.NodeId = ds.NodeId
		work.Intent.IncarnationId = ds.NodeIncarnationId
		return work, ErrNoWork
	}
	update, _ := ds.Update.Get()
	if update.NodeId != node.ID || update.IncarnationId != node.Incarnation {
		return Work{}, permanent(apierr.IncarnationMismatch, "update intent")
	}
	work.Intent = update
	return work, nil
}

// HTTPSink posts an update result. The contract answers 202. 409 is
// ACK_CONFLICT. Other 4xx responses except 429 are permanent rejections.
// Transport/5xx failures and throttling stay pending (D-062d). Installer
// RESOURCE_NOT_FOUND is retriable until central accepts local evidence (D-089).
type HTTPSink struct {
	Now            func() time.Time // tests may inject the HTTP Retry-After clock
	URL            string
	Client         *http.Client
	AllowLoopback  bool
	AllowedOrigins []string
}

func (s HTTPSink) Submit(ctx context.Context, payload []byte) (Accepted, bool, error) {
	policy := urlPolicy{AllowLoopback: s.AllowLoopback, AllowedOrigins: s.AllowedOrigins}
	if err := checkURLPolicy(s.URL, policy); err != nil {
		return Accepted{}, false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL, bytes.NewReader(payload))
	if err != nil {
		return Accepted{}, false, permanent(apierr.ValidationFailed, "result request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "fvpn-updater/"+Version)
	var probe struct {
		ResultID string `json:"result_id"`
	}
	if json.Unmarshal(payload, &probe) == nil {
		if id, err := uuid.Parse(probe.ResultID); err == nil {
			req.Header.Set("Idempotency-Key", id.String())
		}
	}
	resp, err := clientWithDial(s.Client, policy).Do(req)
	if err != nil {
		return Accepted{}, false, transient(apierr.StoreUnavailable, "result submit")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil || len(body) > 1<<20 {
		body = nil
	}
	apiCode := responseCode(body)
	switch resp.StatusCode {
	case http.StatusAccepted:
		if err != nil {
			return Accepted{}, false, &DeliveryError{HTTPStatus: resp.StatusCode, Op: transient(apierr.StoreUnavailable, "result response")}
		}
		var ack api.UpdateResultAck
		if err := json.Unmarshal(body, &ack); err != nil {
			return Accepted{}, false, &DeliveryError{HTTPStatus: resp.StatusCode, Op: transient(apierr.ValidationFailed, "result ack")}
		}
		return Accepted{AcceptedAsHistory: ack.AcceptedAsHistory, Raw: append([]byte(nil), body...)}, false, nil
	case http.StatusConflict:
		return Accepted{HTTPStatus: resp.StatusCode, APICode: apiCode, Reason: responseReason(body)}, true, nil
	default:
		code := apierr.Code(apiCode)
		if code == "" || code == apierr.StoreUnavailable {
			code = apierr.ValidationFailed
		}
		retry := false
		var retryAt time.Time
		switch {
		case installerResultPending(payload, resp.StatusCode, apiCode):
			code, retry = apierr.ResourceNotFound, true
		case resp.StatusCode >= 500:
			code, retry = apierr.StoreUnavailable, true
		case resp.StatusCode == http.StatusTooManyRequests:
			code, retry = apierr.RateLimited, true
			now := time.Now()
			if s.Now != nil {
				now = s.Now()
			}
			retryAt = retryAfter(resp.Header.Get("Retry-After"), now)
		case resp.StatusCode < 400:
			code, retry = apierr.ValidationFailed, true
		}
		return Accepted{}, false, &DeliveryError{HTTPStatus: resp.StatusCode, APICode: apiCode, RetryAt: retryAt,
			Op: opErr(code, "result submit", retry)}
	}
}

// NewMTLSClient builds the agent HTTP client. Empty paths mean the default
// system roots and no client certificate. The error text does not include
// file contents. Errors are *SettingError naming mtls_cert, mtls_key or
// mtls_ca; one that could not read a file wraps the *fs.PathError.
func NewMTLSClient(certFile, keyFile, caFile string) (*http.Client, error) {
	if certFile == "" && keyFile == "" && caFile == "" {
		return &http.Client{Timeout: 30 * time.Second}, nil
	}
	if (certFile == "") != (keyFile == "") {
		missing := "mtls_cert"
		if keyFile == "" {
			missing = "mtls_key"
		}
		return nil, &SettingError{Setting: missing, Err: ErrMTLSPair}
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if certFile != "" {
		pair, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			setting, path := "mtls_cert", certFile
			var pe *fs.PathError
			if errors.As(err, &pe) && pe.Path == keyFile && keyFile != certFile {
				setting, path = "mtls_key", keyFile
			}
			return nil, &SettingError{Setting: setting, Path: path, Err: &causeError{msg: "updater: mtls certificate", cause: err}}
		}
		cfg.Certificates = []tls.Certificate{pair}
	}
	if caFile != "" {
		b, err := os.ReadFile(caFile)
		if err != nil {
			return nil, &SettingError{Setting: "mtls_ca", Path: caFile, Err: &causeError{msg: "updater: mtls ca", cause: err}}
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(b) {
			return nil, &SettingError{Setting: "mtls_ca", Path: caFile, Err: errors.New("updater: mtls ca")}
		}
		cfg.RootCAs = pool
	}
	return &http.Client{
		Timeout:   30 * time.Second,
		Transport: &http.Transport{TLSClientConfig: cfg},
	}, nil
}
