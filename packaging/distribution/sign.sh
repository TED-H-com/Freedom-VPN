#!/usr/bin/env bash
# Detached signature for the six central/desktop archives. Exit node signing is separate.
set -euo pipefail
action=${1:?expected sign or verify}
dir=${2:-"dist/distribution/$(git rev-parse HEAD)"}
dir=${dir%/}
revision=${dir##*/}
[[ $revision =~ ^[0-9a-f]{40}$ ]] || { echo 'Expected a directory named for its source revision' >&2; exit 1; }
signers=${FVPN_DISTRIBUTION_SIGNERS:?provide the trusted OpenSSH allowed_signers file}
manifest="$dir/SHA256SUMS"
verify() {
  ssh-keygen -Y verify -f "$signers" -I freedom-vpn-release -n freedom-vpn-distribution -s "$1" <"$manifest"
}
check() {
  python3 -IB tests/release/check-bundles.py "$dir" "$revision"
}
case "$action" in
  sign)
    test ! -e "$dir.sig" || { echo 'Signature already exists' >&2; exit 1; }
    check
    tmp=$(mktemp "$dir.sig.XXXXXXXX")
    trap 'rm -f "$tmp"' EXIT
    ssh-keygen -Y sign -f "${FVPN_DISTRIBUTION_SIGNING_KEY:?provide an offline key path}" \
      -n freedom-vpn-distribution <"$manifest" >"$tmp"
    verify "$tmp"
    chmod 644 "$tmp"
    ln -T "$tmp" "$dir.sig"
    ;;
  verify)
    verify "$dir.sig"
    check
    ;;
  *) echo 'Expected sign or verify' >&2; exit 1 ;;
esac
