#!/usr/bin/env bash
set -euo pipefail
revision=${1:-$(git rev-parse HEAD)}
src="dist/distribution/$revision"
temp=$(mktemp -d "dist/distribution/.check.XXXXXXXX")
trap 'rm -rf "$temp"' EXIT
cp --reflink=auto "$src/"* "$temp/"
reject() {
  if python3 -IOB tests/release/check-bundles.py "$temp" "$1" > /dev/null 2>&1; then
    echo "Unexpected success under python -O: $2" >&2
    exit 1
  fi
}
reject 0000000000000000000000000000000000000000 'wrong revision'
head -1 "$src/SHA256SUMS" >>"$temp/SHA256SUMS"
reject "$revision" 'duplicate manifest entry'
cp "$src/SHA256SUMS" "$temp/SHA256SUMS"
cp "$src/freedom-vpn-client-darwin-arm64.zip" "$temp/freedom-vpn-client-darwin-amd64.zip"
(cd "$temp" && sha256sum -- *.tar.gz *.zip >SHA256SUMS)
reject "$revision" 'rehashed but swapped installer'
python3 -IOB tests/release/check-bundles.py "$src" "$revision"
