package installer

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/agent"
	"github.com/TED-H-com/Freedom-VPN/node/updater"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/envelope"
	"github.com/google/uuid"
)

// ifNameRE is the enforce interface rule (AGENTS.md §4).
var ifNameRE = regexp.MustCompile(`^fv[a-z0-9_-]{1,13}$`)

// InstallRequest is one install or re-run (§6.3, PKG01).
type InstallRequest struct {
	ManifestPath     string
	ArtifactPath     string
	TrustPath        string
	DesiredTrustPath string
	TokenFile        string
	ControlURL       string
	// EnrollURL is the HTTPS origin of control's public listener. When it
	// differs from ControlURL, enrollment posts there and every later agent
	// call uses ControlURL, the agent mTLS listener. Empty means ControlURL.
	EnrollURL            string
	ServerCA             string
	TrustBundle          string
	HostReserveBPS       uint64
	MemberIngress        string
	Uplink               string
	SNAT                 string
	NetbirdManagementURL string
	// DNSConfigFile names a file holding agent.json's dns object, the host-
	// local resolver targets (D-061). It replaces the installed dns object.
	// Empty keeps the installed one.
	DNSConfigFile string
	// AllowLoopback is TEST ONLY, for an HTTPS control on loopback.
	AllowLoopback bool
	// FaultAfter is TEST ONLY. The only accepted value is "directories".
	FaultAfter string

	// dns is the dns object rendered into agent.json: the --dns-config file,
	// or the installed agent.json's. Install sets it; callers leave it nil.
	dns *agent.DNSConfig
}

// Result is the machine-readable outcome. Status already_current is exit 0.
type Result struct {
	ReviewID       string          `json:"review_id,omitempty"`
	Status         string          `json:"status"`
	ReleaseID      string          `json:"release_id,omitempty"`
	ManifestSHA256 string          `json:"manifest_sha256,omitempty"`
	IncarnationID  string          `json:"incarnation_id,omitempty"`
	Message        string          `json:"message,omitempty"`
	UpdaterCommand string          `json:"updater_command,omitempty"`
	ManifestPath   string          `json:"manifest_path,omitempty"`
	RequestID      string          `json:"request_id,omitempty"`
	Baseline       *BaselineResult `json:"baseline,omitempty"`
}

type installedState struct {
	ReleaseID               string `json:"release_id"`
	ManifestSHA256          string `json:"manifest_sha256"`
	ReleaseSequence         string `json:"release_sequence"`
	ProductVersion          string `json:"product_version"`
	Arch                    string `json:"arch"`
	InstalledAt             string `json:"installed_at"`
	NetbirdPackageInstalled bool   `json:"netbird_package_installed"`
}

type nodeInfo struct {
	NodeID            string `json:"node_id"`
	NodeIncarnationID string `json:"node_incarnation_id"`
}

type netbirdConfig struct {
	ManagementURL string `json:"management_url"`
	InterfaceName string `json:"interface_name"`
}

type firstbootConfig struct {
	TokenFile string `json:"token_file"`
	// EnrollURL is the enrollment origin recorded by install. reenroll and
	// first boot enroll there. Absent means agent.json's control_url.
	EnrollURL string `json:"enroll_url,omitempty"`
}

func (r *Result) Text() string {
	if r == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("status: ")
	b.WriteString(r.Status)
	if r.ReleaseID != "" {
		b.WriteString("\nrelease_id: ")
		b.WriteString(r.ReleaseID)
	}
	if r.ManifestSHA256 != "" {
		b.WriteString("\nmanifest_sha256: ")
		b.WriteString(r.ManifestSHA256)
	}
	if r.IncarnationID != "" {
		b.WriteString("\nincarnation_id: ")
		b.WriteString(r.IncarnationID)
	}
	if r.Message != "" {
		b.WriteString("\n")
		b.WriteString(r.Message)
	}
	if r.UpdaterCommand != "" {
		b.WriteString("\nupdater_command: ")
		b.WriteString(r.UpdaterCommand)
	}
	if r.ManifestPath != "" {
		b.WriteString("\nmanifest_path: " + r.ManifestPath)
	}
	if r.RequestID != "" {
		b.WriteString("\nrequest_id: " + r.RequestID)
	}
	if r.Baseline != nil {
		b.WriteString("\nbaseline: " + r.Baseline.Status)
	}
	b.WriteString("\n")
	return b.String()
}

func validateDesiredTrust(req InstallRequest, now time.Time) error {
	path, flag := req.DesiredTrustPath, "--desired-trust"
	if path == "" {
		path, flag = req.TrustBundle, "--trust-bundle"
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return errf(ExitUsage, "usage", "%s must be a readable node trust store", flag)
	}
	trust, err := envelope.ParseNodeTrustStoreJSON(raw)
	if err != nil {
		return errf(ExitUsage, "usage", "%s must be a node trust store", flag)
	}
	if !trust.HasUsableKey(envelope.PurposeDesiredState, now) {
		return errf(ExitUsage, "usage", "%s must contain a non-revoked desired-state key valid at the installer clock (not_before <= now < not_after)", flag)
	}
	return nil
}

func validateInstall(req *InstallRequest) error {
	if req.MemberIngress == "" {
		req.MemberIngress = "fvmb0"
	}
	if req.Uplink == "" {
		req.Uplink = "fvup0"
	}
	var missing []string
	for _, f := range []struct {
		flag  string
		empty bool
	}{
		{"--manifest", req.ManifestPath == ""},
		{"--artifact", req.ArtifactPath == ""},
		{"--trust", req.TrustPath == ""},
		{"--control-url", req.ControlURL == ""},
		{"--server-ca", req.ServerCA == ""},
		{"--trust-bundle", req.TrustBundle == ""},
		{"--host-reserve-bps", req.HostReserveBPS == 0},
		{"--netbird-management-url", req.NetbirdManagementURL == ""},
		{"--snat", req.SNAT == ""},
	} {
		if f.empty {
			missing = append(missing, f.flag)
		}
	}
	if len(missing) > 0 {
		msg := notSetWords(missing)
		if req.HostReserveBPS == 0 {
			msg += "; --host-reserve-bps has no default and must be greater than zero"
		}
		return errf(ExitUsage, "usage", "%s", msg)
	}
	origin, err := originFlag("--control-url", req.ControlURL, req.AllowLoopback)
	if err != nil {
		return err
	}
	req.ControlURL = origin
	if req.EnrollURL != "" {
		enroll, err := enrollOrigin(req.EnrollURL, req.AllowLoopback)
		if err != nil {
			return err
		}
		req.EnrollURL = enroll
	}
	ca, err := os.ReadFile(req.ServerCA)
	if err != nil {
		return errf(ExitUsage, "usage", "cannot read the control server CA %s (--server-ca): %s", req.ServerCA, fileWords(err))
	}
	if !x509.NewCertPool().AppendCertsFromPEM(ca) {
		return errf(ExitUsage, "usage", "the control server CA %s (--server-ca) holds no PEM certificate", req.ServerCA)
	}
	if problem := httpsURLProblem(req.NetbirdManagementURL); problem != "" {
		return errf(ExitUsage, "usage", "--netbird-management-url %s; give the https:// address of the NetBird management server", problem)
	}
	for _, i := range []struct{ flag, name string }{{"--datapath-member", req.MemberIngress}, {"--datapath-uplink", req.Uplink}} {
		if !ifNameRE.MatchString(i.name) {
			return errf(ExitUsage, "usage", "%s %q is not a name this product may use; it must match ^fv[a-z0-9_-]{1,13}$ (fv, then 1 to 13 lower-case letters, digits, _ or -)", i.flag, i.name)
		}
	}
	if req.MemberIngress == req.Uplink {
		return errf(ExitUsage, "usage", "--datapath-member and --datapath-uplink are both %q; the member and uplink interfaces must differ", req.MemberIngress)
	}
	ip := net.ParseIP(req.SNAT)
	switch {
	case ip == nil || ip.To4() == nil:
		return errf(ExitUsage, "usage", "--snat %q is not an IPv4 address; give the uplink's own IPv4 address", req.SNAT)
	case ip.IsLoopback():
		return errf(ExitUsage, "usage", "--snat %s is a loopback address; give the uplink's own IPv4 address", req.SNAT)
	case ip.IsUnspecified():
		return errf(ExitUsage, "usage", "--snat %s is the unspecified address; give the uplink's own IPv4 address", req.SNAT)
	}
	if req.FaultAfter != "" && req.FaultAfter != "directories" {
		return errf(ExitUsage, "usage", "--fault-after takes only directories (TEST ONLY)")
	}
	return nil
}

// controlOrigin checks a control origin that is not read from a flag here:
// agent.json's control_url on a re-render, or the recorded enroll_url.
// The explicit install origin is also the authenticated enrollment origin.
func controlOrigin(raw string, allowLoopback bool) (string, error) {
	return originFlag("control URL", raw, allowLoopback)
}

func renderAgent(l Layout, req InstallRequest, manifest api.ReleaseManifest) ([]byte, error) {
	cfg := agent.Config{
		StateDir:         l.StateDir,
		IdentityDir:      l.IdentityDir,
		JournalDir:       l.UpdateJournal,
		LockPath:         l.LockPath,
		ControlURL:       req.ControlURL,
		ServerCAFile:     l.serverCA(),
		TrustBundle:      l.trustBundle(),
		DesiredStatePath: l.StateDir + "/desired-state.json",
		HeartbeatPath:    l.RunDir + "/heartbeat",
		Datapath: agent.DatapathConfig{
			MemberIngress: req.MemberIngress,
			Uplink:        req.Uplink,
			SNAT:          req.SNAT,
		},
		AgentRelease:   manifest.Components.NodeAgent,
		ReleaseID:      manifest.ReleaseId.String(),
		HostReserveBPS: req.HostReserveBPS,
		NetbirdBackend: "kernel",
		UpdaterRecover: l.updaterBin(),
		UpdaterConfig:  l.updaterConfig(),
		UpdaterJournal: l.UpdateJournal + "/journal.db",
		BootIDFile:     l.ProcBootID,
		DNS:            req.dns,
	}
	return marshalIndent(cfg)
}

func renderUpdater(l Layout, p Platform, manifest api.ReleaseManifest, node nodeInfo, req InstallRequest) ([]byte, error) {
	origin, err := controlOrigin(req.ControlURL, req.AllowLoopback)
	if err != nil {
		return nil, err
	}
	nodeID, err := uuid.Parse(node.NodeID)
	if err != nil {
		return nil, errf(ExitFailed, "failed", "the node identity file %s has a node_id that is not a UUID", l.nodeFile())
	}
	inc, err := uuid.Parse(node.NodeIncarnationID)
	if err != nil {
		return nil, errf(ExitFailed, "failed", "the node identity file %s has a node_incarnation_id that is not a UUID", l.nodeFile())
	}
	policy, usage := 1, 1
	if len(manifest.Compatibility.PolicySchemaVersions) > 0 {
		policy = manifest.Compatibility.PolicySchemaVersions[0]
	}
	if len(manifest.Compatibility.UsageEventSchemaVersions) > 0 {
		usage = manifest.Compatibility.UsageEventSchemaVersions[0]
	}
	cfg := updater.Config{
		Layout: updater.Layout{
			Releases: l.ReleasesDir,
			Current:  l.CurrentLink,
			Identity: l.IdentityDir,
			State:    l.StateDir,
			Journal:  l.UpdateJournal,
			Lock:     l.LockPath,
			Staging:  l.StagingDir,
			Trust:    l.releaseTrust(),
		},
		NodeID:        nodeID,
		IncarnationID: inc,
		Platform: updater.Platform{
			OSID:            p.OSID,
			OSVersion:       p.OSVersion,
			Architecture:    p.Arch,
			UpdaterVersion:  manifest.Components.NodeUpdater,
			ControlAPIMajor: manifest.Compatibility.ControlApiMajor,
			PolicySchema:    policy,
			UsageSchema:     usage,
			StateSchema:     manifest.Compatibility.StateSchemaTo,
		},
		ReleaseTrust:           l.releaseTrust(),
		DesiredTrust:           l.desiredTrust(),
		DesiredState:           l.StateDir + "/desired-state.json",
		MeterCheckpoint:        l.StateDir + "/meter.checkpoint",
		StopCommand:            []string{"systemctl", "stop", UnitAgent, UnitWatchdog},
		StartCommand:           []string{"/bin/sh", "-c", "exec systemctl start " + UnitWatchdog + " " + UnitAgent, "fvpn-updater-start"},
		MTLSCert:               l.IdentityDir + "/cert.pem",
		MTLSKey:                l.IdentityDir + "/key.pem",
		MTLSCA:                 l.serverCA(),
		ResultURL:              origin + "/api/v1/agent/update-results",
		AllowLoopback:          req.AllowLoopback,
		AllowedArtifactOrigins: []string{origin},
	}
	// UUID is an array, so encoding/json's omitempty does not omit a zero
	// value. Shadow the field to genuinely omit the optional boot fallback.
	return marshalIndent(struct {
		updater.Config
		BootID *uuid.UUID `json:"boot_id,omitempty"`
	}{Config: cfg})
}

func readNode(l Layout) (nodeInfo, error) {
	raw, err := os.ReadFile(l.nodeFile())
	if err != nil {
		return nodeInfo{}, errf(ExitFailed, "failed", "cannot read the node identity file %s: %s", l.nodeFile(), fileWords(err))
	}
	var n nodeInfo
	if err := json.Unmarshal(raw, &n); err != nil {
		return nodeInfo{}, errf(ExitFailed, "failed", "the node identity file %s is not valid JSON", l.nodeFile())
	}
	return n, nil
}

func identityPresent(l Layout) bool {
	_, err := os.Stat(l.nodeFile())
	return err == nil
}

func readInstalled(l Layout) (installedState, bool) {
	raw, err := os.ReadFile(l.installedFile())
	if err != nil {
		return installedState{}, false
	}
	var st installedState
	if json.Unmarshal(raw, &st) != nil || st.ReleaseID == "" {
		return installedState{}, false
	}
	return st, true
}

func marshalIndent(v any) ([]byte, error) {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

func writeUpdater(j *Journal, env *Env, p Platform, manifest api.ReleaseManifest, req InstallRequest) error {
	node, err := readNode(env.layout())
	if err != nil {
		return err
	}
	raw, err := renderUpdater(env.layout(), p, manifest, node, req)
	if err != nil {
		return err
	}
	return j.WriteFile(env.layout().updaterConfig(), raw, 0o644)
}

// Repair pre-F10-02 installs even on the already_current path. Preserve all
// unrelated updater settings and the absence of a configured boot fallback.
// The caller holds the shared lock; both public files use the install journal.
func repairUpdaterReporting(ctx context.Context, env *Env, req InstallRequest) error {
	l := env.layout()
	raw, err := os.ReadFile(l.updaterConfig())
	if err != nil {
		return repairRefusal("cannot read the updater settings %s: %s", l.updaterConfig(), fileWords(err))
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return repairRefusal("the updater settings %s are not a JSON object", l.updaterConfig())
	}
	origin, err := controlOrigin(req.ControlURL, req.AllowLoopback)
	if err != nil {
		return err
	}
	changed := false
	for name, value := range map[string]any{
		"result_url": origin + "/api/v1/agent/update-results",
		"mtls_ca":    l.serverCA(), "allow_loopback": req.AllowLoopback,
		"allowed_artifact_origins": []string{origin},
	} {
		want, _ := json.Marshal(value)
		var compact bytes.Buffer
		_ = json.Compact(&compact, fields[name])
		if !bytes.Equal(compact.Bytes(), want) {
			fields[name], changed = want, true
		}
	}
	ca, err := os.ReadFile(req.ServerCA)
	if err != nil {
		return repairRefusal("cannot read --server-ca %s: %s", req.ServerCA, fileWords(err))
	}
	installedCA, _ := os.ReadFile(l.serverCA())
	if !changed && bytes.Equal(ca, installedCA) {
		return nil
	}
	raw, err = marshalIndent(fields)
	if err != nil {
		return err
	}
	j, err := openJournal(env)
	if err != nil {
		return repairRefusal("%s", AsError(stepRefusal(err, "cannot start the install journal in %s", l.InstallDir)).Msg)
	}
	what := ""
	for _, w := range []struct {
		path string
		data []byte
	}{{l.serverCA(), ca}, {l.updaterConfig(), raw}} {
		if err = j.WriteFile(w.path, w.data, 0o644); err != nil {
			what = journalWriteWords(w.path, err)
			break
		}
	}
	if err == nil {
		if err = j.Finish(); err != nil {
			what = "cannot record the finished change in the install journal " + l.journalFile() + ": " + writeWords(err)
		}
	}
	if err != nil {
		return errf(ExitFailed, "failed", "the updater settings were not brought up to date: %s; %s", what, rollbackWords(j.Rollback(ctx), l))
	}
	return nil
}

// repairRefusal stops the already-installed path before it changes a file.
func repairRefusal(format string, args ...any) error {
	return errf(ExitFailed, "failed", "%s; this release is already installed, and install changed nothing", fmt.Sprintf(format, args...))
}
