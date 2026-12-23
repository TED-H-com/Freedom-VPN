#!/usr/bin/env bash
# Only for a locally built, reviewed archive. No production database or services.
set -euo pipefail
echo 'TEST ONLY: testing the extracted archives with a disposable database and fake providers.' >&2
: "${FVPN_TEST_DATABASE_URL:?set the test-only PostgreSQL administrator DSN}"
[[ $(uname -sm) == "Linux x86_64" ]] || { echo 'Requires Linux amd64' >&2; exit 1; }
export QEMU_AARCH64=${QEMU_AARCH64:-qemu-aarch64}
command -v "$QEMU_AARCH64" >/dev/null
revision=${1:-$(git rev-parse HEAD)}
[[ $revision =~ ^[0-9a-f]{40}$ ]] || exit 1
dir="$PWD/dist/distribution/$revision"
python3 -IB tests/release/check-bundles.py "$dir" "$revision"
# Chromium creates a Unix-domain socket under TMPDIR. A deep checkout
# can exceed the socket path limit even with a short scratch name.
cache=${XDG_CACHE_HOME:-"$HOME/.cache"}
mkdir -p "$cache"
case $(stat -f -c %T "$cache") in tmpfs|ramfs) echo 'Disk cache required' >&2; exit 1;; esac
tmp=$(mktemp -d "$cache/fvpn.XXXXXXXX")
trap 'rm -rf "$tmp"' EXIT
for arch in amd64 arm64; do
  mkdir "$tmp/$arch"
  tar -xzf "$dir/freedom-vpn-server-linux-$arch.tar.gz" --no-same-owner -C "$tmp/$arch"
done
export TMPDIR="$tmp" GOTMPDIR="$tmp" FVPN_TEST_BUNDLES="$tmp" CI=1
unset PORTAL_E2E_SKIP_WEBSERVER
(cd apps/portal && npm run e2e)
