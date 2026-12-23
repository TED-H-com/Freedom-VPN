package installer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/agent"
	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
	"golang.org/x/sys/unix"
)

// Install identifies the host, verifies one named release and enrolls
// through fvpn-agent (§6.3, PKG01, ENR03). A second run with the same
// archive reports already_current and does not touch identity, the usage
// store or the update journal (AT07). Once the updater has a journal,
// only the journaled upgrade path may change the active release.
func Install(ctx context.Context, env *Env, req InstallRequest) (*Result, error) {
	if env == nil {
		env = &Env{}
	}
	if err := validateInstall(&req); err != nil {
		return nil, err
	}
	if err := validateDesiredTrust(req, env.now()); err != nil {
		return nil, err
	}
	var dns *agent.DNSConfig
	var err error
	if req.DNSConfigFile != "" {
		dns, err = readDNSConfig(req.DNSConfigFile)
	} else {
		dns, err = carriedDNS(env.layout())
	}
	if err != nil {
		return nil, err
	}
	req.dns = dns
	p, err := Identify(env)
	if err != nil {
		return nil, err
	}
	if err := checkTools(env); err != nil {
		return nil, err
	}
	if err := probeWireGuard(ctx, env); err != nil {
		return nil, err
	}
	if err := requireSystemd(env); err != nil {
		return nil, err
	}
	l := env.layout()
	if err := requireNoReenrollment(l); err != nil {
		return nil, err
	}
	enrolled, err := enrollmentCommitted(ctx, l)
	if err != nil {
		return nil, err
	}
	tempToken := ""
	if !enrolled {
		// Enrollment needs control, so check that its address answers
		// before asking for a code or changing anything on the host.
		if !identityPresent(l) {
			if err := installReach(ctx, env, req); err != nil {
				return nil, err
			}
		}
		if req.TokenFile == "" {
			line, err := promptToken()
			if err != nil {
				return nil, err
			}
			path, err := writeTokenTemp(os.TempDir(), line)
			if err != nil {
				return nil, err
			}
			tempToken = path
			req.TokenFile = path
		}
		from := "--token-file"
		if tempToken != "" {
			from = "written from the prompt"
		}
		if err := checkTokenFile(req.TokenFile, from); err != nil {
			if tempToken != "" {
				_ = shredFile(tempToken)
			}
			return nil, err
		}
	} else if req.TokenFile != "" {
		if _, statErr := os.Lstat(req.TokenFile); statErr == nil {
			if err := checkTokenFile(req.TokenFile, "--token-file"); err != nil {
				return nil, err
			}
		}
	}
	defer func() {
		if tempToken != "" {
			_ = shredFile(tempToken)
		}
	}()

	verified, err := VerifyArchive(req.ManifestPath, req.ArtifactPath, req.TrustPath, p.Arch, env.now())
	if err != nil {
		return nil, err
	}
	if req.dns != nil {
		rendered, err := renderAgent(l, req, verified.Manifest)
		if err != nil {
			return nil, err
		}
		if err := checkDNS(rendered, req.DNSConfigFile != ""); err != nil {
			return nil, err
		}
	}
	if path, lookErr := env.look("netbird"); lookErr == nil && path != "" {
		out, verr := env.output(ctx, "netbird", "version")
		if verr != nil || !netbirdVersionOK(string(out)) {
			return nil, errf(ExitDependency, "NETBIRD_VERSION", "%s; %s", netbirdVersionWords(path, out, verr), netbirdKeepWords)
		}
	}

	operation, lk, err := lockInstaller(ctx, l)
	if err != nil {
		return nil, err
	}
	defer operation.Release()
	released := false
	release := func() {
		if !released {
			_ = lk.Release()
			released = true
		}
	}
	defer release()

	if pending, err := activationPending(filepath.Join(l.VarDir, "firstboot.pending")); err != nil {
		return nil, err
	} else if pending {
		return nil, errf(ExitFailed, "failed", "first boot is unfinished. Run fvpn-node-install firstboot to complete enrollment and activation before retrying install")
	}
	if !trustedParents(l) {
		return nil, errf(ExitFailed, "failed", "%s", errUnverifiedTree)
	}
	if err := recoverJournal(ctx, env, &lk); err != nil {
		return nil, err
	}
	if err := requireNoReenrollment(l); err != nil {
		return nil, err
	}
	enrolled, err = enrollmentCommitted(ctx, l)
	if err != nil {
		return nil, err
	}
	if !enrolled && req.TokenFile == "" {
		return nil, errf(ExitFailed, "failed", "enrollment state changed. Retry install with the original token file")
	}
	ownership, err := readOwnership(l, true)
	if err != nil {
		return nil, err
	}
	if ownership.ForwardingCleanupPending {
		return nil, errf(ExitFailed, "failed", "IPv4 forwarding cleanup is unfinished. Reconcile the running setting and finish remove before retrying install")
	}
	cur, has, journaled, err := installCurrent(ctx, l)
	if err != nil {
		return nil, err
	}
	id := verified.Manifest.ReleaseId.String()
	if has && cur.ReleaseID == id && cur.ManifestSHA256 != verified.SHA {
		return nil, errf(ExitFailed, "IMMUTABLE", "%s", immutableWords(id, cur.ManifestSHA256, verified.SHA))
	}
	if has && cur.ReleaseID != id && seqCmp(cur.ReleaseSequence, verified.Manifest.ReleaseSequence.String()) >= 0 {
		return nil, errf(ExitFailed, "DOWNGRADE", "%s", downgradeWords(cur.ReleaseID, cur.ReleaseSequence, id, verified.Manifest.ReleaseSequence.String()))
	}
	if journaled && cur.ReleaseID != id {
		return nil, errf(ExitFailed, "installed_state", "the update journal manages release %s, so use upgrade to switch to release %s", cur.ReleaseID, id)
	}
	same := has && cur.ReleaseID == id && cur.ManifestSHA256 == verified.SHA
	agentMatches := agentConfigMatch(l, req, verified)
	dest := l.releaseDir(id)
	archive := filepath.Join(l.StagingDir, releaseArtifact(verified, p.Arch).Sha256+".tar.zst")
	current, _ := filepath.EvalSymlinks(l.CurrentLink)
	activation := filepath.Join(l.InstallDir, "activation.pending")
	pending, err := activationPending(activation)
	if err != nil {
		return nil, err
	}
	ready := same && !pending && enrolled && current == dest && modesMatch(l) && agentMatches && forwardingOn(l)
	if ready {
		if err := retainArchive(l, nil, req.ArtifactPath, p.Arch, verified); err != nil {
			return nil, err
		}
		if err := extractRelease(archive, dest, p.Arch, verified, l); err != nil {
			return nil, err
		}
	}
	if ready && unitsMatch(l, id) {
		if err := repairUpdaterReporting(ctx, env, req); err != nil {
			return nil, err
		}
		if err := recordEnrollURL(l, req.EnrollURL); err != nil {
			return nil, err
		}
		if err := reconcileMarker(ctx, env); err != nil {
			return nil, err
		}
		if err := fsutil.WriteFileAtomic(l.releaseManifest(id), verified.Raw, 0o600); err != nil {
			return nil, stepRefusal(err, "cannot write the release manifest %s", l.releaseManifest(id))
		}
		release()
		baseline, err := seedBaseline(ctx, env)
		if err != nil {
			return nil, err
		}
		node, _ := readNode(l)
		return &Result{
			Status: statusAlreadyCurrent, ReleaseID: id, ManifestSHA256: verified.SHA,
			IncarnationID: node.NodeIncarnationID,
			Message:       "already_current",
			Baseline:      baseline,
		}, nil
	}

	j, err := openJournal(env)
	if err != nil {
		return nil, stepRefusal(err, "cannot start the install journal in %s", l.InstallDir)
	}
	enrollmentStarted := false
	fail := func(e error) (*Result, error) {
		return nil, installFailure(e, j.Rollback(ctx), l, enrollmentStarted)
	}
	j.beforeRestart = lk.Release
	// Refuse a conflict before touching services and recheck at the write.
	if _, err := needForwardingWrite(l); err != nil {
		return fail(err)
	}
	if err := makeDirs(j, l); err != nil {
		return fail(err)
	}
	if req.FaultAfter == "directories" {
		_ = j.Rollback(ctx)
		return nil, errf(ExitFailed, "rolled_back", "fault after directories")
	}
	if err := j.WriteFile(l.releaseManifest(id), verified.Raw, 0o600); err != nil {
		return fail(err)
	}
	if err := retainArchive(l, j, req.ArtifactPath, p.Arch, verified); err != nil {
		return fail(err)
	}
	installedPkg, err := ensureNetbird(ctx, env, j)
	if err != nil {
		return fail(err)
	}
	// Verify the destination before stopping any units: even rollback
	// must not start a program from a mismatched tree.
	if _, err := os.Lstat(dest); os.IsNotExist(err) {
		if err := j.record(Record{Action: "mkdir", Path: dest, Prev: "absent", Mode: "0755"}); err != nil {
			return fail(err)
		}
	}
	if err := extractRelease(archive, dest, p.Arch, verified, l); err != nil {
		return fail(err)
	}
	// The agent reads agent.json only at start, and a same-release rerun
	// leaves running units running. When the rerun changes agent.json, for
	// example with a new --dns-config, stop the agent here, before the new
	// file is written, so the start below loads it and a rollback restores
	// the old file before starting the agent again.
	if same && !agentMatches {
		if err := j.recordStop(ctx, UnitAgent, "stop requested for a changed agent.json"); err != nil {
			return fail(err)
		}
		if err := stopForBinaryReplace(ctx, env.services(), UnitAgent); err != nil {
			return fail(unitStopRefusal(j, UnitAgent, "stopping %s for a changed agent.json failed: %s", UnitAgent, unitWords(err)))
		}
	}
	if has && !same {
		for _, unit := range stopOrder {
			if err := j.recordStop(ctx, unit, "stop requested for binary replace"); err != nil {
				return fail(err)
			}
			if err := stopForBinaryReplace(ctx, env.services(), unit); err != nil {
				return fail(unitStopRefusal(j, unit, "stopping %s to replace its release failed: %s", unit, unitWords(err)))
			}
		}
	}
	if target, err := filepath.EvalSymlinks(l.CurrentLink); err != nil || target != dest || !same {
		rel := "releases/" + id
		if err := j.Symlink(l.CurrentLink, rel); err != nil {
			return fail(err)
		}
	}
	// In reverse order, disable new links while their unit files still
	// exist, restore the files, reload systemd, and only then restart.
	if err := j.Note("reload", "", "", "restore systemd units"); err != nil {
		return fail(err)
	}
	if err := installUnits(j, l, id); err != nil {
		return fail(err)
	}
	if err := env.services().DaemonReload(ctx); err != nil {
		return fail(errf(ExitFailed, "failed", "reloading systemd after installing the units failed: %s", unitWords(err)))
	}
	for _, unit := range requiredUnits {
		enabled, err := env.services().Enabled(ctx, unit)
		if err != nil {
			return fail(err)
		}
		if enabled {
			continue
		}
		if err := j.Note("enable", unit, unit, "previously disabled"); err != nil {
			return fail(err)
		}
		if err := env.services().Enable(ctx, unit); err != nil {
			return fail(errf(ExitFailed, "failed", "enabling %s failed: %s", unit, unitWords(err)))
		}
		if enabled, err := env.services().Enabled(ctx, unit); err != nil || !enabled {
			return fail(errf(ExitFailed, "failed", "cannot confirm that %s is enabled. Check systemd and retry install", unit))
		}
	}
	if err := writePublic(j, l, req); err != nil {
		return fail(err)
	}
	agentRaw, err := renderAgent(l, req, verified.Manifest)
	if err != nil {
		return fail(err)
	}
	if err := j.WriteFile(l.agentConfig(), agentRaw, 0o644); err != nil {
		return fail(err)
	}
	nb, err := marshalIndent(netbirdConfig{ManagementURL: req.NetbirdManagementURL, InterfaceName: req.MemberIngress})
	if err != nil {
		return fail(err)
	}
	if err := j.WriteFile(l.netbirdFile(), nb, 0o644); err != nil {
		return fail(err)
	}
	fb, err := marshalIndent(firstbootConfig{TokenFile: l.firstbootToken(), EnrollURL: req.EnrollURL})
	if err != nil {
		return fail(err)
	}
	if err := j.WriteFile(l.firstbootFile(), fb, 0o644); err != nil {
		return fail(err)
	}
	if err := initIsolation(ctx, env, j, req.MemberIngress, req.Uplink); err != nil {
		return fail(err)
	}
	// Seal keeps this marker through a failed start or interrupted rollback.
	// The next run must complete activation before reporting already_current.
	if err := j.WriteFile(activation, nil, 0o600); err != nil {
		return fail(err)
	}
	if !enrolled {
		if err := checkEnrollmentPrerequisites(l); err != nil {
			return fail(err)
		}
		if err := j.protectEnrollment(l); err != nil {
			return fail(err)
		}
		enrollmentStarted = true
		if err := enrollAgent(ctx, env, l, req.TokenFile, req.EnrollURL); err != nil {
			kept := "the token file " + req.TokenFile + " was kept for another try"
			if tempToken != "" {
				kept = "the token typed at the prompt was not kept"
			}
			return fail(errf(ExitFailed, "failed", "enrollment failed: %s; %s", enrollWords(err), kept))
		}
		if tempToken == "" {
			_ = shredFile(req.TokenFile)
		}
	}
	if err := writeUpdater(j, env, p, verified.Manifest, req); err != nil {
		return fail(err)
	}
	st := installedState{
		ReleaseID: id, ManifestSHA256: verified.SHA,
		ReleaseSequence:         verified.Manifest.ReleaseSequence.String(),
		ProductVersion:          verified.Manifest.ProductVersion,
		Arch:                    p.Arch,
		InstalledAt:             env.now().UTC().Format(time.RFC3339),
		NetbirdPackageInstalled: installedPkg || (has && cur.NetbirdPackageInstalled),
	}
	raw, err := marshalIndent(st)
	if err != nil {
		return fail(err)
	}
	if err := j.WriteFile(l.installedFile(), raw, 0o644); err != nil {
		return fail(err)
	}
	if err := enableForwarding(j, l); err != nil {
		return fail(err)
	}
	if err := writeOwned(env, j); err != nil {
		return fail(err)
	}
	if err := j.Seal(); err != nil {
		return fail(err)
	}
	release()
	for _, unit := range startOrder {
		if state, err := env.services().Active(ctx, unit); err == nil && state == "active" {
			continue
		}
		if err := j.Note("start", unit, unit, "started"); err != nil {
			return nil, j.startFailure(ctx, err)
		}
		if err := env.services().Start(ctx, unit); err != nil {
			return nil, j.startFailure(ctx, errf(ExitFailed, "failed", "starting %s failed: %s; journalctl -u %s says why", unit, unitWords(err), unit))
		}
	}
	if err := checkActivation(ctx, env.services()); err != nil {
		return nil, j.startFailure(ctx, err)
	}
	if err := j.Finish(); err != nil {
		return nil, errf(ExitFailed, "failed", "cannot record the finished install in the install journal %s: %s; the release is installed and its services were started", l.journalFile(), writeWords(err))
	}
	if err := clearActivation(activation); err != nil {
		return nil, err
	}
	baseline, err := seedBaseline(ctx, env)
	if err != nil {
		return nil, err
	}
	node, _ := readNode(l)
	status := statusInstalled
	if has {
		status = statusRepaired
		if !same {
			status = statusInstalled
		}
	}
	return &Result{
		Status: status, ReleaseID: id, ManifestSHA256: verified.SHA, Baseline: baseline,
		IncarnationID: node.NodeIncarnationID,
	}, nil
}

// Check the remaining output paths and forwarding control before a token
// can be bound. enableForwarding still reads and changes the live value
// last, after enrollment and isolation (§6.3).
func checkEnrollmentPrerequisites(l Layout) error {
	cur, err := os.ReadFile(l.ProcIPForward)
	if err != nil {
		return errf(ExitPlatform, "UNSUPPORTED_PLATFORM", "cannot read the IPv4 forwarding control %s: %s, and the exit needs IPv4 forwarding to carry member traffic", l.ProcIPForward, fileWords(err))
	}
	value := strings.TrimSpace(string(cur))
	if value != "0" && value != "1" {
		return errf(ExitFailed, "failed", "the IPv4 forwarding control %s holds %s, not 0 or 1, so the installer does not change it", l.ProcIPForward, forwardValue(value))
	}
	if value == "0" {
		// Open without truncating or writing. A read-only control is fine
		// when forwarding is already enabled.
		f, err := os.OpenFile(l.ProcIPForward, os.O_WRONLY, 0)
		if err != nil {
			return stepRefusal(err, "cannot open %s to turn on IPv4 forwarding", l.ProcIPForward)
		}
		if err := f.Close(); err != nil {
			return stepRefusal(err, "cannot close the IPv4 forwarding control %s", l.ProcIPForward)
		}
	}
	if err := os.MkdirAll(l.SysctlDir, 0o755); err != nil {
		return stepRefusal(err, "cannot create the directory %s for the setting that keeps IPv4 forwarding on", l.SysctlDir)
	}
	if err := unix.Access(l.SysctlDir, unix.W_OK|unix.X_OK); err != nil {
		return stepRefusal(err, "cannot write the IPv4 forwarding setting in %s", l.SysctlDir)
	}
	for _, path := range []string{l.updaterConfig(), l.installedFile(), l.sysctlFile()} {
		st, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return readRefusal(err, "cannot look at %s", path)
		}
		if !st.Mode().IsRegular() {
			return errf(ExitFailed, "failed", "cannot replace %s because it is not a regular file", path)
		}
		if err := unix.Access(path, unix.R_OK); err != nil {
			return readRefusal(err, "cannot read %s to keep a copy before replacing it", path)
		}
	}
	return nil
}

func makeDirs(j *Journal, l Layout) error {
	for _, d := range dirModes(l) {
		if err := j.MkdirAll(d.path, d.mode); err != nil {
			return err
		}
		// An existing directory keeps the mode it had. A re-run repairs it (§6.3).
		if err := j.Chmod(d.path, d.mode); err != nil {
			return err
		}
	}
	return nil
}

func writePublic(j *Journal, l Layout, req InstallRequest) error {
	if err := copyInto(j, req.ServerCA, l.serverCA()); err != nil {
		return err
	}
	if err := copyInto(j, req.TrustBundle, l.trustBundle()); err != nil {
		return err
	}
	if err := copyInto(j, req.TrustPath, l.releaseTrust()); err != nil {
		return err
	}
	desired := req.DesiredTrustPath
	if desired == "" {
		// Share the agent's desired-state trust with the updater. Purpose
		// checks prevent the bundle's lease and recovery keys from authorizing
		// desired state; a release-only root cannot authorize it either.
		desired = req.TrustBundle
	}
	return copyInto(j, desired, l.desiredTrust())
}

func copyInto(j *Journal, src, dst string) error {
	if src == dst {
		return nil
	}
	raw, err := os.ReadFile(src)
	if err != nil {
		return errf(ExitFailed, "failed", "cannot read %s: %s", src, fileWords(err))
	}
	return j.WriteFile(dst, raw, 0o644)
}

func agentConfigMatch(l Layout, req InstallRequest, v Verified) bool {
	want, err := renderAgent(l, req, v.Manifest)
	if err != nil {
		return false
	}
	got, err := os.ReadFile(l.agentConfig())
	if err != nil {
		return false
	}
	if string(got) == string(want) {
		return true
	}
	// An operator who adds the dns object by hand rarely keeps the
	// installer's formatting. Compare the decoded config, so that layout
	// alone does not send a rerun down the reinstall path.
	dec := json.NewDecoder(bytes.NewReader(got))
	dec.DisallowUnknownFields()
	var cfg agent.Config
	if dec.Decode(&cfg) != nil {
		return false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return false
	}
	canon, err := marshalIndent(cfg)
	return err == nil && string(canon) == string(want)
}

func seqCmp(current, next string) int {
	a, errA := decstr.Parse(current)
	b, errB := decstr.Parse(next)
	if errA != nil || errB != nil {
		if current == next {
			return 0
		}
		if current < next {
			return -1
		}
		return 1
	}
	if a.Uint64() < b.Uint64() {
		return -1
	}
	if a.Uint64() > b.Uint64() {
		return 1
	}
	return 0
}
