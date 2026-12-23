package installer

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/packaging/release"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/envelope"
	"github.com/google/uuid"
)

// releaseRE matches the agent_release pin. `latest` is rejected (§13.4).
var releaseRE = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+_-]{0,63}$`)

// Verified is a release archive the installer may stage (§13.4, PKG01).
type Verified struct {
	Manifest api.ReleaseManifest
	SHA      string
	Signed   []byte
	Raw      []byte
}

// VerifyArchive checks the signed manifest and the artifact hash by calling
// packaging/release. It does not reimplement the signature check. Every
// caller (install, upgrade and verify-archive) takes the three paths from
// --manifest, --artifact and --trust, so a refusal names the flag and the
// path behind it.
func VerifyArchive(manifestPath, artifactPath, trustPath, arch string, now time.Time) (Verified, error) {
	var missing []string
	for _, f := range []struct{ flag, path string }{{"--manifest", manifestPath}, {"--artifact", artifactPath}, {"--trust", trustPath}} {
		if f.path == "" {
			missing = append(missing, f.flag)
		}
	}
	if len(missing) > 0 {
		return Verified{}, errf(ExitFailed, "failed", "%s", notSetWords(missing))
	}
	if err := refuseLatestPath(manifestPath, "--manifest"); err != nil {
		return Verified{}, err
	}
	if err := refuseLatestPath(artifactPath, "--artifact"); err != nil {
		return Verified{}, err
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return Verified{}, errf(ExitFailed, "failed", "cannot read the release manifest %s (--manifest): %s", manifestPath, fileWords(err))
	}
	trustRaw, err := os.ReadFile(trustPath)
	if err != nil {
		return Verified{}, errf(ExitFailed, "failed", "cannot read the release trust root %s (--trust): %s", trustPath, fileWords(err))
	}
	ts, err := envelope.ParseNodeTrustStoreJSON(trustRaw)
	if err != nil {
		return Verified{}, errf(ExitFailed, "failed", "the release trust root %s (--trust) is not a node trust store", trustPath)
	}
	signed, _, err := release.Verify(raw, ts, now)
	if err != nil {
		return Verified{}, signatureRefusal(err, manifestPath, trustPath)
	}
	manifest, err := release.ParsedManifest(signed)
	if err != nil {
		return Verified{}, errf(ExitFailed, "failed", "the signed part of the release manifest %s (--manifest) does not parse", manifestPath)
	}
	if err := refuseLatestManifest(manifest); err != nil {
		return Verified{}, err
	}
	if _, err := uuid.Parse(manifest.ReleaseId.String()); err != nil || manifest.ReleaseId == uuid.Nil {
		return Verified{}, errf(ExitFailed, "failed", "the release manifest %s (--manifest) has a release_id that is not a UUID", manifestPath)
	}
	if manifest.Components.Netbird != NetBirdPin {
		return Verified{}, errf(ExitDependency, "NETBIRD_VERSION", "manifest netbird component is %s, want %s", manifest.Components.Netbird, NetBirdPin)
	}
	for _, comp := range []struct{ name, version string }{
		{"node_agent", manifest.Components.NodeAgent},
		{"node_updater", manifest.Components.NodeUpdater},
		{"enforcement", manifest.Components.Enforcement},
	} {
		if comp.version == "" || comp.version == "latest" || !releaseRE.MatchString(comp.version) {
			return Verified{}, errf(ExitFailed, "failed", "the %s version in the release manifest %s (--manifest) is not a pinned version", comp.name, manifestPath)
		}
	}
	if arch == "" {
		arch = "amd64"
	}
	if err := release.CheckArtifact(manifest, arch, artifactPath); err != nil {
		return Verified{}, artifactRefusal(err, manifestPath, artifactPath, arch)
	}
	sum, err := release.EnvelopeSHA256(raw)
	if err != nil {
		return Verified{}, errf(ExitFailed, "failed", "cannot compute the digest of the release manifest %s (--manifest)", manifestPath)
	}
	return Verified{Manifest: manifest, SHA: sum, Signed: signed, Raw: raw}, nil
}

// signatureRefusal says why release.Verify refused the manifest without
// repeating its text, which can quote the document.
func signatureRefusal(err error, manifestPath, trustPath string) *Error {
	switch {
	case errors.Is(err, envelope.ErrKeyUntrusted):
		return errf(ExitFailed, "failed", "the release manifest %s (--manifest) is not signed by a release key that %s (--trust) trusts now; the key is unknown, revoked, expired or not yet valid", manifestPath, trustPath)
	case errors.Is(err, envelope.ErrSignatureInvalid):
		return errf(ExitFailed, "failed", "the release manifest %s (--manifest) has a signature that does not verify or a malformed envelope", manifestPath)
	}
	return errf(ExitFailed, "failed", "the release manifest %s (--manifest) is not a valid signed release manifest for both baseline architectures", manifestPath)
}

// artifactRefusal says why release.CheckArtifact refused the archive. It
// reads the code at the start of the release error, never the rest.
func artifactRefusal(err error, manifestPath, artifactPath, arch string) *Error {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "UNSUPPORTED_PLATFORM:"):
		return errf(ExitFailed, "failed", "the release manifest %s (--manifest) lists no Ubuntu %s %s archive", manifestPath, release.BaselineOSVersion, arch)
	case strings.Contains(msg, "VALIDATION_FAILED:"):
		return errf(ExitFailed, "failed", "the release manifest %s (--manifest) lists more than one Ubuntu %s %s archive", manifestPath, release.BaselineOSVersion, arch)
	}
	st, err := os.Stat(artifactPath)
	if err != nil {
		return errf(ExitFailed, "failed", "cannot read the release archive %s (--artifact): %s", artifactPath, fileWords(err))
	}
	if st.IsDir() {
		return errf(ExitFailed, "failed", "cannot read the release archive %s (--artifact): it is a directory", artifactPath)
	}
	f, err := os.Open(artifactPath)
	if err != nil {
		return errf(ExitFailed, "failed", "cannot read the release archive %s (--artifact): %s", artifactPath, fileWords(err))
	}
	_ = f.Close()
	return errf(ExitFailed, "failed", "the release archive %s (--artifact) is not the %s archive that the release manifest %s (--manifest) lists: its size or SHA-256 differs", artifactPath, arch, manifestPath)
}

func refuseLatestPath(path, flag string) error {
	base := strings.ToLower(filepath.Base(path))
	if base == "latest" || base == "latest.tar.zst" || base == "latest.json" {
		return errf(ExitFailed, "failed", "refusing a latest tag: %s (%s) names latest; give the exact release file", path, flag)
	}
	low := strings.ToLower(filepath.ToSlash(path))
	if strings.Contains(low, "/latest/") || strings.HasSuffix(low, "/latest") {
		return errf(ExitFailed, "failed", "refusing a latest tag: %s (%s) names latest; give the exact release file", path, flag)
	}
	return nil
}

func refuseLatestManifest(m api.ReleaseManifest) error {
	if strings.EqualFold(m.ProductVersion, "latest") {
		return errf(ExitFailed, "failed", "refusing product_version latest")
	}
	if strings.EqualFold(m.Components.Netbird, "latest") || strings.EqualFold(m.Components.NodeAgent, "latest") {
		return errf(ExitFailed, "failed", "refusing component version latest")
	}
	return nil
}
