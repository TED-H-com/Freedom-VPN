package installer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/agent"
	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
	"github.com/TED-H-com/Freedom-VPN/pkg/decstr"
)

// Install identifies the host, verifies one named release and enrolls
// through fvpn-agent (§6.3, PKG01, ENR03). A second run with the same
// archive reports already_current and does not touch identity, the usage
// store or the update journal (AT07). A newer archive replaces binaries
// and units only.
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
	tempToken := ""
	if !identityPresent(l) {
		// Enrollment needs control, so check that its address answers
		// before asking for a code or changing anything on the host.
		if err := installReach(ctx, env, req); err != nil {
			return nil, err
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

	lk, err := tryLock(ctx, l)
	if err != nil {
		return nil, lockRefusal(l, err)
	}
	released := false
	release := func() {
		if !released {
			_ = lk.Release()
			released = true
		}
	}
	defer release()

	if err := prepareJournal(env); err != nil {
		return nil, err
	}
	cur, has := readInstalled(l)
	id := verified.Manifest.ReleaseId.String()
	if has && cur.ReleaseID == id && cur.ManifestSHA256 != verified.SHA {
		return nil, errf(ExitFailed, "IMMUTABLE", "%s", immutableWords(id, cur.ManifestSHA256, verified.SHA))
	}
	if has && cur.ReleaseID != id && seqCmp(cur.ReleaseSequence, verified.Manifest.ReleaseSequence.String()) >= 0 {
		return nil, errf(ExitFailed, "DOWNGRADE", "%s", downgradeWords(cur.ReleaseID, cur.ReleaseSequence, id, verified.Manifest.ReleaseSequence.String()))
	}
	same := has && cur.ReleaseID == id && cur.ManifestSHA256 == verified.SHA
	agentMatches := agentConfigMatch(l, req, verified)
	if same && unitsMatch(l, id) && modesMatch(l) && agentMatches && forwardingOn(l) {
		if err := repairUpdaterReporting(ctx, env, req); err != nil {
			return nil, err
		}
		if err := recordEnrollURL(l, req.EnrollURL); err != nil {
			return nil, err
		}
		if err := reconcileMarker(ctx, env); err != nil {
			return nil, err
		}
		if err := retainArchive(l, nil, req.ArtifactPath, p.Arch, verified); err != nil {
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
	fail := func(e error) (*Result, error) {
		return nil, installFailure(e, j.Rollback(ctx), l)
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
	// The agent reads agent.json only at start, and a same-release rerun
	// leaves running units running. When the rerun changes agent.json, for
	// example with a new --dns-config, stop the agent here, before the new
	// file is written, so the start below loads it and a rollback restores
	// the old file before starting the agent again.
	if same && !agentMatches {
		if err := j.Note("stop", UnitAgent, UnitAgent, "stop requested for a changed agent.json"); err != nil {
			return fail(err)
		}
		if err := stopForBinaryReplace(ctx, env.services(), UnitAgent); err != nil {
			return fail(unitStopRefusal(j, UnitAgent, "stopping %s for a changed agent.json failed: %s", UnitAgent, unitWords(err)))
		}
	}
	if has && !same {
		for _, unit := range stopOrder {
			if err := j.Note("stop", unit, unit, "stop requested for binary replace"); err != nil {
				return fail(err)
			}
			if err := stopForBinaryReplace(ctx, env.services(), unit); err != nil {
				return fail(unitStopRefusal(j, unit, "stopping %s to replace its release failed: %s", unit, unitWords(err)))
			}
		}
	}
	dest := l.releaseDir(id)
	if err := j.MkdirAll(dest, 0o755); err != nil {
		return fail(err)
	}
	if err := extractRelease(req.ArtifactPath, dest, p.Arch, verified, l); err != nil {
		return fail(err)
	}
	if _, err := os.Lstat(l.CurrentLink); err != nil || !same {
		rel := "releases/" + id
		if err := j.Symlink(l.CurrentLink, rel); err != nil {
			return fail(err)
		}
	}
	if err := installUnits(j, l, id); err != nil {
		return fail(err)
	}
	if err := env.services().DaemonReload(ctx); err != nil {
		return fail(errf(ExitFailed, "failed", "reloading systemd after installing the units failed: %s", unitWords(err)))
	}
	for _, unit := range requiredUnits {
		if err := env.services().Enable(ctx, unit); err != nil {
			return fail(errf(ExitFailed, "failed", "enabling %s failed: %s", unit, unitWords(err)))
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
	if !identityPresent(l) {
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
		if err := j.Note("start", unit, unit, "started"); err != nil {
			return nil, startFailure(err, j.Rollback(ctx))
		}
		if err := env.services().Start(ctx, unit); err != nil {
			return nil, startFailure(errf(ExitFailed, "failed", "starting %s failed: %s; journalctl -u %s says why", unit, unitWords(err), unit), j.Rollback(ctx))
		}
	}
	if err := j.Finish(); err != nil {
		return nil, errf(ExitFailed, "failed", "cannot record the finished install in the install journal %s: %s; the release is installed and its services were started", l.journalFile(), writeWords(err))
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
