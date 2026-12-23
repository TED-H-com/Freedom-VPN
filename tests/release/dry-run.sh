#!/usr/bin/env bash
# Release dry run (§13.3): build both node trees, package them, write the
# release evidence twice and compare, rebuild every node binary from the
# source archive, then build, sign and verify a manifest. The signing key is a
# TEST ONLY key generated in a temporary directory and deleted with it.
# Nothing is uploaded or registered.
#
# Run from a clean checkout: make release-dryrun
set -euo pipefail
echo 'TEST ONLY release dry run. All signing keys and artifacts are temporary.' >&2

GO=${GO:-go}
export CGO_ENABLED=0 GOTOOLCHAIN=local GOWORK=off GOFLAGS=

root=$(git rev-parse --show-toplevel)
cd "$root"
if [ -n "$(git status --porcelain)" ]; then
  echo "release dry run: the checkout has changes; commit or stash them first" >&2
  exit 1
fi

mkdir -p .agent/tmp
work=$(mktemp -d "$PWD/.agent/tmp/fvpn-release-dryrun.XXXXXX")
trap 'rm -rf "$work"' EXIT

rev=$(git rev-parse HEAD)
mtime=$(git log -1 --format=%ct HEAD)
created=$(date -u -d "@$mtime" +%Y-%m-%dT%H:%M:%SZ)
not_before=$(date -u -d "@$((mtime - 86400))" +%Y-%m-%dT%H:%M:%SZ)
not_after=$(date -u -d "@$((mtime + 30 * 86400))" +%Y-%m-%dT%H:%M:%SZ)
base="https://releases.example.com/dry-run-${rev:0:12}/"
netbird=$(sed -n 's/^const NetBirdPin = "\(.*\)"$/\1/p' packaging/installer/constants.go)
[ -n "$netbird" ] || { echo "release dry run: NetBird pin not found" >&2; exit 1; }
packages="./node/agent/cmd/fvpn-agent ./node/updater/cmd/fvpn-updater ./node/watchdog/cmd/fvpn-watchdog ./packaging/installer/cmd/fvpn-node-install"

$GO build -trimpath -o "$work/fvpn-release" ./packaging/release/cmd/fvpn-release
release="$work/fvpn-release"

declare -A installed
for arch in amd64 arm64; do
  tree="$work/tree-$arch"
  install -d -m 0755 "$tree/lib/systemd"
  for pkg in $packages; do
    GOOS=linux GOARCH=$arch $GO build -trimpath -o "$tree/$(basename "$pkg")" "$pkg"
  done
  cp deploy/node/systemd/*.service deploy/node/systemd/*.timer "$tree/lib/systemd/"
  installed[$arch]=$(du -sb "$tree" | cut -f1)
  "$release" package -dir "$tree" -out "$work/node-ubuntu2404-$arch.tar.zst" -mtime "$mtime"
done

evidence() {
  "$release" evidence \
    -artifact amd64="$work/node-ubuntu2404-amd64.tar.zst" \
    -artifact arm64="$work/node-ubuntu2404-arm64.tar.zst" \
    -repo . \
    -modcache "$($GO env GOMODCACHE)" \
    -goroot "$($GO env GOROOT)" \
    -base-url "$base" \
    -created "$mtime" \
    -license-review packaging/release/license-review.json \
    -include deploy/node/systemd \
    -out-dir "$1"
}
evidence "$work/evidence" | tee "$work/evidence.txt"
evidence "$work/evidence-again" >/dev/null
for f in sbom.spdx.json NOTICES.txt source.tar.zst; do
  cmp "$work/evidence/$f" "$work/evidence-again/$f"
done
echo "evidence: a second run wrote the same bytes"
commit=$(sed -n 's/^source_commit=//p' "$work/evidence.txt")
[ "$commit" = "$rev" ] || { echo "release dry run: evidence names $commit, checkout is $rev" >&2; exit 1; }

mkdir "$work/source"
$GO run ./tests/release/unzst <"$work/evidence/source.tar.zst" | tar -x -C "$work/source"
src="$work/source/freedom-vpn-${rev:0:12}"
for arch in amd64 arm64; do
  (cd "$src" && GOOS=linux GOARCH=$arch $GO build -trimpath -buildvcs=false $packages)
done
echo "source: every node binary builds from source.tar.zst for amd64 and arm64"

"$release" keygen -key-id release-dryrun-test -out "$work/release-key.json" \
  -trust-out "$work/release-trust.json" -not-before "$not_before" -not-after "$not_after"

cat >"$work/build-input.json" <<JSON
{
  "product_version": "0.0.0-dryrun",
  "release_sequence": "1",
  "created_at": "$created",
  "source_commit": "$rev",
  "build_id": "dryrun-${rev:0:12}",
  "components": {"node_agent": "0.0.0-dryrun", "node_updater": "0.0.0-dryrun", "netbird": "$netbird", "enforcement": "0.0.0-dryrun"},
  "compatibility": {
    "control_api_major": 1,
    "policy_schema_versions": [1],
    "usage_event_schema_versions": [1],
    "minimum_updater_version": "1.0.0",
    "state_schema_from": [1],
    "state_schema_to": 1,
    "requires_service_restart": true,
    "migration_id": null
  },
  "rollback": {"allowed_release_ids": [], "state_readable_by_previous": true, "required_free_bytes": "4096", "health_profile": "vpn-node-standard-v1"},
  "evidence": {
    "sbom_url": "${base}sbom.spdx.json",
    "sbom_path": "$work/evidence/sbom.spdx.json",
    "notices_url": "${base}NOTICES.txt",
    "source_url": "${base}source.tar.zst"
  },
  "artifacts": [
    {"os_id": "ubuntu", "os_versions": ["24.04"], "architecture": "amd64", "path": "$work/node-ubuntu2404-amd64.tar.zst", "url": "${base}node-ubuntu2404-amd64.tar.zst", "installed_size_bytes": "${installed[amd64]}"},
    {"os_id": "ubuntu", "os_versions": ["24.04"], "architecture": "arm64", "path": "$work/node-ubuntu2404-arm64.tar.zst", "url": "${base}node-ubuntu2404-arm64.tar.zst", "installed_size_bytes": "${installed[arm64]}"}
  ]
}
JSON

"$release" build-manifest -in "$work/build-input.json" -out "$work/manifest.signed.json"
"$release" sign -signed "$work/manifest.signed.json" -key "$work/release-key.json" -out "$work/manifest.envelope.json"
"$release" verify -envelope "$work/manifest.envelope.json" -trust "$work/release-trust.json" -at "$created" \
  -artifact amd64="$work/node-ubuntu2404-amd64.tar.zst" \
  -artifact arm64="$work/node-ubuntu2404-arm64.tar.zst"
echo "TEST ONLY release dry run passed for $rev. Nothing was published or changed in production."
