package installer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
)

// The updater owns current and may roll it back or collect a release at
// any time after handoff. The installer owns this separate executable and
// the exact two unit files it installed from the same verified archive.
func (l Layout) bootHelper() string    { return filepath.Join(l.OptDir, "fvpn-boot-watchdog") }
func (l Layout) bootOwnership() string { return filepath.Join(l.InstallDir, "boot-ownership.json") }
func (l Layout) baselineUnit() string  { return filepath.Join(l.SystemdDir, UnitBaseline) }

type bootClaim struct {
	Helper   string `json:"helper_sha256"`
	Baseline string `json:"baseline_sha256"`
	Netbird  string `json:"netbird_sha256"`
}

func (l Layout) bootFile(path string) bool {
	return path == l.baselineUnit() || path == l.bootHelper() || path == l.bootOwnership() || path == filepath.Join(l.SystemdDir, UnitNetbird)
}

func bootDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func bootConflict(path string) error {
	return errf(ExitFailed, "failed", "cannot verify installer ownership of %s for %s. Preserve any custom file and check the original records. For an interrupted legacy migration use upgrade --repair-boot-only with a verified compatible release", path, UnitBaseline)
}

func trustedBootDir(path string) bool {
	st, err := os.Lstat(path)
	return err == nil && st.IsDir() && trustedReleaseEntry(st)
}

func trustedBootFile(path, digest string) bool {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || !trustedReleaseEntry(st) {
		return false
	}
	raw, err := readRegular(path)
	return err == nil && bootDigest(raw) == digest
}

func readBootClaim(l Layout) (bootClaim, error) {
	var c bootClaim
	raw, err := readRegular(l.bootOwnership())
	if !os.IsNotExist(err) {
		st, statErr := os.Lstat(l.bootOwnership())
		if err != nil || statErr != nil || !trustedBootDir(l.InstallDir) || !trustedReleaseEntry(st) || json.Unmarshal(raw, &c) != nil || len(c.Helper) != 64 || len(c.Baseline) != 64 || len(c.Netbird) != 64 {
			return c, bootConflict(l.bootOwnership())
		}
	}
	return c, nil
}

// A missing file can be repaired or already removed. An existing file
// without an intact matching claim is never ours to stop or overwrite.
func bootOwnership(l Layout) (bootClaim, error) {
	c, err := readBootClaim(l)
	if err != nil {
		return c, err
	}
	for _, f := range []struct{ path, digest string }{{l.baselineUnit(), c.Baseline}, {l.bootHelper(), c.Helper}} {
		if _, err := os.Lstat(f.path); os.IsNotExist(err) {
			continue
		}
		if !trustedBootDir(filepath.Dir(f.path)) || !trustedBootFile(f.path, f.digest) {
			return c, bootConflict(f.path)
		}
	}
	return c, nil
}

// Repair may reconstruct a missing daemon, but must preserve a replacement.
// The pre-claim migration has its own checks in legacyBootPair.
func (c bootClaim) checkRepairDaemon(l Layout) error {
	if c.Netbird == "" {
		return nil
	}
	path := filepath.Join(l.SystemdDir, UnitNetbird)
	if _, err := os.Lstat(path); !os.IsNotExist(err) && (!trustedBootDir(l.SystemdDir) || !trustedBootFile(path, c.Netbird)) {
		return bootConflict(path)
	}
	return nil
}

// Check alternate fragment locations too. An unrelated vendor or runtime
// service can be active without a file in /etc/systemd/system.
func checkBootOwner(ctx context.Context, env *Env) error {
	l := env.layout()
	if _, err := bootOwnership(l); err != nil {
		return err
	}
	return checkBaselineFragment(ctx, env)
}

func checkBaselineFragment(ctx context.Context, env *Env) error {
	return checkBootFragment(ctx, env, UnitBaseline, true)
}

// A file on disk is not proof that PID 1 has loaded it. Refuse alternate
// fragments, drop-ins or stale cached commands before consuming a token.
func checkBootFragment(ctx context.Context, env *Env, unit string, allowAbsent bool) error {
	l := env.layout()
	if _, real := env.services().(systemdManager); !real || l.SystemdDir != DefaultLayout().SystemdDir {
		return nil
	}
	path := filepath.Join(l.SystemdDir, unit)
	raw, err := env.output(ctx, "systemctl", "show", "--property=LoadState,FragmentPath,DropInPaths,NeedDaemonReload", unit)
	if err != nil {
		return bootConflict(path)
	}
	values := map[string]string{}
	for line := range strings.Lines(string(raw)) {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok {
			values[k] = v
		}
	}
	if values["DropInPaths"] != "" {
		return bootConflict(path)
	}
	if allowAbsent && values["LoadState"] == "not-found" && values["FragmentPath"] == "" {
		return nil
	}
	if values["LoadState"] != "loaded" || values["FragmentPath"] != path || values["NeedDaemonReload"] != "no" || !fileExists(path) {
		return bootConflict(path)
	}
	return nil
}

func checkLoadedBootPair(ctx context.Context, env *Env) error {
	for _, unit := range []string{UnitBaseline, UnitNetbird} {
		if err := checkBootFragment(ctx, env, unit, false); err != nil {
			return err
		}
	}
	return nil
}

func bootFilesMatch(l Layout) bool {
	c, err := bootOwnership(l)
	if err != nil || c.Helper == "" || !fileExists(l.baselineUnit()) || !trustedBootFile(filepath.Join(l.SystemdDir, UnitNetbird), c.Netbird) {
		return false
	}
	info, err := os.Lstat(l.bootHelper())
	return err == nil && info.Mode().Perm()&0100 != 0
}

func probeBootHelper(ctx context.Context, env *Env, path string) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	out, err := env.output(ctx, path, "boot-protocol")
	if err != nil || string(out) != "fvpn-boot-v1 boot-baseline verify-enforcement\n" {
		return errf(ExitFailed, "failed", "the verified watchdog does not support %s. Run upgrade with a compatible release before changing identity", UnitBaseline)
	}
	return nil
}

func requireBootUnits(ctx context.Context, env *Env) error {
	l := env.layout()
	if err := checkLoadedBootPair(ctx, env); err != nil {
		return err
	}
	if !bootFilesMatch(l) {
		return errf(ExitFailed, "failed", "required unit %s or its verified checker is missing or incompatible. Run upgrade with a compatible release before changing identity. For pending reenrollment use upgrade --repair-boot-only", UnitBaseline)
	}
	if err := requireUnitFiles(l); err != nil {
		return err
	}
	return probeBootHelper(ctx, env, l.bootHelper())
}

// Authenticate the source via extractRelease before calling this function.
// Read each byte sequence once, so the ownership record describes exactly
// what we publish. Both commands run outside the updater's release trees.
func installBootFiles(ctx context.Context, j *Journal, id string, legacy bool) error {
	env := j.env
	l := env.layout()
	source := filepath.Join(l.releaseDir(id), "fvpn-watchdog")
	helper, err := readRegular(source)
	if err != nil || len(helper) == 0 {
		return bootConflict(l.bootHelper())
	}
	units := map[string][]byte{}
	for _, name := range []string{UnitBaseline, UnitNetbird} {
		raw, err := readRegular(filepath.Join(l.unitSourceDir(id), name))
		if err != nil {
			return bootConflict(name)
		}
		units[name] = []byte(rewriteUnit(string(raw), l))
	}
	if !bytes.Contains(units[UnitBaseline], []byte("\nExecStart="+l.bootHelper()+" boot-baseline -config ")) ||
		!bytes.Contains(units[UnitNetbird], []byte("\nExecStartPre="+l.bootHelper()+" verify-enforcement -config ")) ||
		!bytes.Contains(units[UnitNetbird], []byte("\nRequires="+UnitBaseline+"\n")) ||
		!bytes.Contains(units[UnitNetbird], []byte("\nAfter=network-online.target "+UnitBaseline+"\n")) {
		return errf(ExitFailed, "failed", "release %s lacks compatible boot protection for %s", id, UnitBaseline)
	}
	claim := bootClaim{Helper: bootDigest(helper), Baseline: bootDigest(units[UnitBaseline]), Netbird: bootDigest(units[UnitNetbird])}
	data, err := marshalIndent(claim)
	if err != nil {
		return err
	}
	// Never replace a working checker with an incompatible candidate, even
	// momentarily. Probe the authenticated executable before publication.
	if err := probeBootHelper(ctx, env, source); err != nil {
		return err
	}
	if err := checkBaselineFragment(ctx, env); err != nil {
		return err
	}
	prior, err := bootOwnership(l)
	if err != nil && !(legacy && legacyBootFiles(l, id)) {
		return err
	}
	if j.file.BootRepair {
		if err := prior.checkRepairDaemon(l); err != nil {
			return err
		}
	}
	if err := j.WriteFile(l.bootHelper(), helper, 0755); err != nil {
		return err
	}
	if !trustedBootFile(l.bootHelper(), claim.Helper) {
		return bootConflict(l.bootHelper())
	}
	if err := probeBootHelper(ctx, env, l.bootHelper()); err != nil {
		return err
	}
	if err := j.WriteFile(l.bootOwnership(), data, 0600); err != nil {
		return err
	}
	for _, name := range []string{UnitBaseline, UnitNetbird} {
		if err := j.WriteFile(filepath.Join(l.SystemdDir, name), units[name], 0644); err != nil {
			return err
		}
	}
	if !bootFilesMatch(l) {
		return bootConflict(l.baselineUnit())
	}
	return nil
}

// The first boot-gate migration predates boot-ownership.json. Only an
// explicit repair can recognize its exact pair, and only with a committed
// record that created the baseline from absence alongside the daemon unit.
func legacyBootFiles(l Layout, id string) bool {
	for _, path := range []string{l.bootHelper(), l.bootOwnership()} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			return false
		}
	}
	for _, unit := range []string{UnitBaseline, UnitNetbird} {
		raw, err := readRegular(filepath.Join(l.unitSourceDir(id), unit))
		if err != nil {
			return false
		}
		old := strings.ReplaceAll(string(raw), DefaultLayout().bootHelper(), "/opt/vpn-node/current/fvpn-watchdog")
		if !trustedBootFile(filepath.Join(l.SystemdDir, unit), bootDigest([]byte(rewriteUnit(old, l)))) {
			return false
		}
	}
	return true
}

func legacyBootPair(l Layout, id string) bool {
	if !trustedBootDir(l.InstallDir) || !trustedBootDir(l.SystemdDir) || !legacyBootFiles(l, id) {
		return false
	}
	// A failed repair can have rotated the original migration journal.
	entries, err := os.ReadDir(l.InstallDir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		path := filepath.Join(l.InstallDir, entry.Name())
		if _, err := time.Parse("journal-20060102T150405.000000000Z.json", entry.Name()); err != nil && path != l.journalFile() {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || !trustedReleaseEntry(info) {
			continue
		}
		raw, err := readRegular(path)
		var j journalFile
		if err == nil && json.Unmarshal(raw, &j) == nil && j.validPhase() && j.Phase == "committed" && legacyBootWrites(l, j) {
			return true
		}
	}
	return false
}

func legacyBootWrites(l Layout, j journalFile) bool {
	var baseline, daemon bool
	for _, r := range j.Records {
		if r.Action != "write" || r.Undone || r.Mode != "0644" || r.Data != "" {
			continue
		}
		if r.Path == l.baselineUnit() && r.Prev == "absent" {
			baseline = true
		}
		if r.Path == filepath.Join(l.SystemdDir, UnitNetbird) {
			daemon = true
		}
	}
	return baseline && daemon
}

func removeBootFiles(l Layout) error {
	if _, err := bootOwnership(l); err != nil {
		return err
	}
	for _, path := range []string{l.bootHelper(), l.bootOwnership()} {
		if err := os.Remove(path); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return stepRefusal(err, "cannot remove %s", path)
		}
		if err := fsutil.SyncDir(filepath.Dir(path)); err != nil {
			return stepRefusal(err, "cannot persist removal of %s", path)
		}
	}
	return nil
}
