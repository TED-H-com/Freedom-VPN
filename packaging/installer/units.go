package installer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"

	"github.com/TED-H-com/Freedom-VPN/node/updater"
	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
	"github.com/TED-H-com/Freedom-VPN/packaging/release"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
)

// rewriteUnit replaces production prefixes so a relocated test layout can
// run the same unit text. Longer paths are replaced first.
func rewriteUnit(content string, l Layout) string {
	d := DefaultLayout()
	pairs := [][2]string{
		{d.IdentityDir, l.IdentityDir},
		{d.UpdateJournal, l.UpdateJournal},
		{d.StagingDir, l.StagingDir},
		{d.CurrentLink, l.CurrentLink},
		{d.ReleasesDir, l.ReleasesDir},
		{d.NetbirdRunDir, l.NetbirdRunDir},
		{d.NetbirdLib, l.NetbirdLib},
		{d.NetbirdEtc, l.NetbirdEtc},
		{d.EtcDir, l.EtcDir},
		{d.VarDir, l.VarDir},
		{d.RunDir, l.RunDir},
		{d.OptDir, l.OptDir},
		{d.MachineID, l.MachineID},
		{d.firstbootToken(), l.firstbootToken()},
	}
	sort.Slice(pairs, func(i, j int) bool { return len(pairs[i][0]) > len(pairs[j][0]) })
	for _, p := range pairs {
		if p[0] == "" || p[0] == p[1] {
			continue
		}
		content = strings.ReplaceAll(content, p[0], p[1])
	}
	return content
}

// Check before opening and again on the descriptor. A concurrent change
// to a FIFO or symlink must not block a reader holding the node lock.
func openRegular(path string) (*os.File, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return nil, syscall.EISDIR
	}
	if !st.Mode().IsRegular() {
		return nil, os.ErrInvalid
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	if info, err := f.Stat(); err != nil || !os.SameFile(st, info) {
		_ = f.Close()
		return nil, os.ErrInvalid
	}
	return f, nil
}

func readRegular(path string) ([]byte, error) {
	f, err := openRegular(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

func installUnitSet(ctx context.Context, j *Journal, id string, names, enable []string, legacy bool) error {
	env := j.env
	l := env.layout()
	// In reverse order, disable new links while their unit files still
	// exist, restore the files, reload systemd, and only then restart.
	if err := j.Note("reload", "", "", "restore systemd units"); err != nil {
		return err
	}
	if err := installBootFiles(ctx, j, id, legacy); err != nil {
		return err
	}
	if err := installUnits(j, l, id, names); err != nil {
		return err
	}
	if err := env.services().DaemonReload(ctx); err != nil {
		return errf(ExitFailed, "failed", "reloading systemd after installing the units failed: %s", unitWords(err))
	}
	if err := checkLoadedBootPair(ctx, env); err != nil {
		return err
	}
	if !bootFilesMatch(l) {
		return bootConflict(l.baselineUnit())
	}
	for _, unit := range enable {
		enabled, err := env.services().Enabled(ctx, unit)
		if err != nil {
			return err
		}
		if enabled {
			continue
		}
		if err := j.Note("enable", unit, unit, "previously disabled"); err != nil {
			return err
		}
		if err := env.services().Enable(ctx, unit); err != nil {
			return errf(ExitFailed, "failed", "enabling %s failed: %s", unit, unitWords(err))
		}
		if enabled, err := env.services().Enabled(ctx, unit); err != nil || !enabled {
			return errf(ExitFailed, "failed", "cannot confirm that %s is enabled. Check systemd and retry install", unit)
		}
	}
	return nil
}

func installUnits(j *Journal, l Layout, releaseID string, names []string) error {
	srcDir := l.unitSourceDir(releaseID)
	for _, name := range names {
		if name == UnitBaseline || name == UnitNetbird {
			continue
		}
		raw, err := readRegular(filepath.Join(srcDir, name))
		if err != nil {
			return errf(ExitFailed, "failed", "cannot read the systemd unit %s from the release in %s: %s", name, srcDir, fileWords(err))
		}
		body := rewriteUnit(string(raw), l)
		if err := j.WriteFile(filepath.Join(l.SystemdDir, name), []byte(body), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func unitsMatch(l Layout, releaseID string) bool {
	if !bootFilesMatch(l) {
		return false
	}
	// The previous release may predate the gate. The installed pair then
	// belongs to the verified installer migration, independent of current.
	if _, err := os.Lstat(filepath.Join(l.unitSourceDir(releaseID), UnitBaseline)); os.IsNotExist(err) {
		names := slices.DeleteFunc(slices.Clone(requiredUnits), func(u string) bool { return u == UnitBaseline || u == UnitNetbird })
		return unitSetMatches(l, releaseID, names)
	}
	return unitSetMatches(l, releaseID, requiredUnits)
}

func unitSetMatches(l Layout, releaseID string, names []string) bool {
	srcDir := l.unitSourceDir(releaseID)
	for _, name := range names {
		raw, err := readRegular(filepath.Join(srcDir, name))
		if err != nil {
			return false
		}
		got, err := readRegular(filepath.Join(l.SystemdDir, name))
		if err != nil {
			return false
		}
		if string(got) != rewriteUnit(string(raw), l) {
			return false
		}
	}
	return true
}

func dirModes(l Layout) []struct {
	path string
	mode os.FileMode
} {
	return []struct {
		path string
		mode os.FileMode
	}{
		{l.EtcDir, 0o755},
		{l.VarDir, 0o700},
		{l.IdentityDir, 0o700},
		{l.StateDir, 0o700},
		{l.UpdateJournal, 0o700},
		{l.StagingDir, 0o700},
		{l.InstallDir, 0o700},
		{l.OptDir, 0o755},
		{l.ReleasesDir, 0o755},
		{l.RunDir, 0o755},
	}
}

func modesMatch(l Layout) bool {
	for _, d := range dirModes(l) {
		st, err := os.Stat(d.path)
		if err != nil || !st.IsDir() || st.Mode().Perm() != d.mode {
			return false
		}
	}
	return true
}

func releaseArtifact(v Verified, arch string) api.ManifestArtifact {
	for _, a := range v.Manifest.Artifacts {
		if string(a.Architecture) == arch && string(a.OsId) == release.BaselineOSID && slices.Contains(a.OsVersions, release.BaselineOSVersion) {
			return a
		}
	}
	return api.ManifestArtifact{}
}

// Build the reference tree privately, on the same filesystem as the
// immutable release. Only publish a new tree or reuse an exact match.
func extractRelease(artifact, dest, arch string, v Verified, l Layout) error {
	return verifyRelease(artifact, dest, arch, v, l, true)
}

// TreeHash covers contents and child modes but excludes owners and the root.
// Check each directory before descending through it or opening its children.
func trustedParents(l Layout) bool {
	for _, dir := range []string{l.OptDir, l.ReleasesDir} {
		info, err := os.Lstat(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.IsDir() || !trustedReleaseEntry(info) {
			return false
		}
	}
	return true
}

func trustedRelease(l Layout, dest string) bool {
	return trustedParents(l) && filepath.Walk(dest, func(path string, info os.FileInfo, err error) error {
		if err != nil || !trustedReleaseEntry(info) || (path == dest && !info.IsDir()) {
			return errUnverifiedTree
		}
		return nil
	}) == nil
}

func trustedReleaseEntry(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Uid == uint32(os.Geteuid()) && info.Mode().Perm()&0022 == 0 && (info.IsDir() || info.Mode().IsRegular())
}

func verifyRelease(artifact, dest, arch string, v Verified, l Layout, publish bool) error {
	f, err := openRegular(artifact)
	if err != nil {
		return errf(ExitFailed, "failed", "cannot read the release archive %s: %s", artifact, fileWords(err))
	}
	defer f.Close()
	a := releaseArtifact(v, arch)
	max := int64(a.InstalledSizeBytes.Uint64())
	if max <= 0 {
		return errf(ExitFailed, "failed", "the release manifest gives no installed size for the %s archive, and install unpacks a release only up to that size", arch)
	}
	parent := ""
	if publish {
		parent = filepath.Dir(dest)
	}
	scratch, err := os.MkdirTemp(parent, ".extract-*")
	if err != nil {
		return stepRefusal(err, "cannot create a temporary directory to unpack %s", artifact)
	}
	defer os.RemoveAll(scratch)
	tree := filepath.Join(scratch, "tree")
	// Verify the actual stream, including bytes beyond the tar end marker.
	// Upgrade can supply a mutable input, and a cached file can be replaced.
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() || uint64(info.Size()) != a.SizeBytes.Uint64() {
		return errf(ExitFailed, "failed", "the release archive %s changed after verification", artifact)
	}
	h := sha256.New()
	stream := io.TeeReader(io.LimitReader(f, int64(a.SizeBytes)), h)
	err = updater.ExtractArchive(stream, tree, updater.ExtractOptions{
		MaxBytes: max,
		Deny:     []string{l.IdentityDir, l.StateDir, l.UpdateJournal},
	})
	if err != nil {
		return errf(ExitFailed, "failed", "cannot unpack the release archive %s into %s: %s", artifact, dest, unpackWords(err))
	}
	if _, err := io.Copy(io.Discard, stream); err != nil || hex.EncodeToString(h.Sum(nil)) != a.Sha256 {
		return errf(ExitFailed, "failed", "the release archive %s changed after verification", artifact)
	}
	for _, name := range []string{"fvpn-agent", "fvpn-updater", "fvpn-watchdog", "fvpn-node-install"} {
		if st, err := os.Stat(filepath.Join(tree, name)); err != nil || !st.Mode().IsRegular() {
			return errf(ExitFailed, "failed", "the release archive has no %s program, so it is not a complete node release", name)
		}
	}
	for _, name := range requiredUnits {
		st, err := os.Stat(filepath.Join(tree, "lib", "systemd", name))
		// Historical archives may predate this unit. Only allow that
		// when comparing the entire current tree to its signed archive.
		if !publish && name == UnitBaseline && os.IsNotExist(err) {
			continue
		}
		if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
			return errf(ExitFailed, "failed", "the release archive has no systemd unit %s, so it is not a complete node release", name)
		}
	}
	if !trustedRelease(l, tree) {
		return errUnverifiedTree
	}
	if st, err := os.Lstat(dest); err == nil {
		if !trustedRelease(l, dest) {
			return errUnverifiedTree
		}
		want, refErr := fsutil.TreeHash(tree)
		got, existingErr := fsutil.TreeHash(dest)
		if !st.IsDir() || refErr != nil || existingErr != nil || got != want {
			return errf(ExitFailed, "failed", "the existing release directory %s does not match the verified archive", dest)
		}
		return nil
	} else if !os.IsNotExist(err) {
		return readRefusal(err, "cannot inspect the release directory %s", dest)
	}
	if !publish {
		return errUnverifiedTree
	}
	if err := os.Rename(tree, dest); err != nil {
		return stepRefusal(err, "cannot install the release directory %s", dest)
	}
	return nil
}

// A successful stop, including for an absent unit, says nothing about
// whether the next identity can be started. Check before retiring the old one.
func requireUnitFiles(l Layout) error {
	for _, unit := range requiredUnits {
		info, err := os.Lstat(filepath.Join(l.SystemdDir, unit))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return errf(ExitFailed, "failed", "required unit %s is missing or unavailable. Restore the unit files from the verified release, reload systemd and retry before changing the identity", unit)
		}
	}
	return nil
}
