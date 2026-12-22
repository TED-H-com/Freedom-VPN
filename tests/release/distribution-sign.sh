#!/usr/bin/env bash
# TEST ONLY. Exercise the offline signature path with disposable keys and six real candidates.
set -euo pipefail
mkdir -p .agent/tmp
work=$(mktemp -d "$PWD/.agent/tmp/dist-sign.XXXXXXXX")
trap 'rm -rf "$work"' EXIT
rev=${1:-$(git rev-parse HEAD)}
dir="$work/$rev"
mkdir "$dir"
cp --reflink=auto "dist/distribution/$rev/"* "$dir/"
export FVPN_DISTRIBUTION_SIGNING_KEY="$work/test"
export FVPN_DISTRIBUTION_SIGNERS="$work/allowed"
for name in test other; do
  ssh-keygen -q -t ed25519 -N '' -C 'TEST ONLY' -f "$work/$name"
  printf 'freedom-vpn-release %s\n' "$(cat "$work/$name.pub")" >"$work/$name.allowed"
done
script=packaging/distribution/sign.sh
reject() {
  if bash "$script" "$1" "$dir" >"$work/error" 2>&1; then
    echo "unexpected success: $2" >&2
    exit 1
  fi
}
cp "$work/other.allowed" "$work/allowed"
reject sign "untrusted signer"
test ! -e "$dir.sig"
cp "$work/test.allowed" "$work/allowed"
bash "$script" sign "$dir"
bash "$script" verify "$dir"
reject sign "overwriting an existing signature"
cp "$work/other.allowed" "$work/allowed"
reject verify "untrusted signer"
cp "$work/test.allowed" "$work/allowed"
cp "$dir/SHA256SUMS" "$work/original"
printf '\n' >>"$dir/SHA256SUMS"
reject verify "modified checksum list"
cp "$work/original" "$dir/SHA256SUMS"
printf 'changed' >>"$dir/freedom-vpn-client-windows-arm64.zip"
reject verify "modified client"
echo 'Distribution signature and rejection cases passed'
