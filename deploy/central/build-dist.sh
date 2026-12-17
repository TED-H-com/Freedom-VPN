#!/usr/bin/env bash
# Freedom VPN central bundle builder (`deploy/central/build-dist.sh`)
#
# Builds every central binary that the first deployment guide installs in
# /usr/local/bin, copies the central systemd units next to them and writes
# central.sha256 over all of them. Copy the folder to the central host over an
# authenticated channel and check it there with `sha256sum -c central.sha256`.
#
# The PKI tools (make -f mk/pki.mk pki-build), the backup tools under
# deploy/backup and the portal assets are built and copied separately.
set -euo pipefail

usage() {
	cat <<'EOF'
Usage: deploy/central/build-dist.sh [-arch amd64|arm64] [-out DIR]

Builds the central binaries for linux/ARCH into DIR with the central systemd
units and a central.sha256 checksum list.

Options:
  -arch amd64|arm64  central host architecture (default: amd64)
  -out DIR           folder to write, created if missing (default: dist)
  -h, -help          show this help and exit
EOF
}

# Every main package the central host runs, in the order central.sha256 lists
# them. TestHandover_CentralBundleScriptBuildsWhatTheGuideInstalls keeps this
# list equal to the guide's install command.
programs=(
	apps/control/cmd/fvpn-control
	apps/worker/cmd/fvpn-worker
	internal/usage/cmd/fvpn-usage-admin
	internal/db/cmd/fvpn-migrate
	internal/netbird/cmd/fvpn-netbird-bootstrap
	internal/netbird/cmd/fvpn-netbird-inventory
	internal/billing/cmd/fvpn-billing-inventory
	internal/fup/cmd/fvpn-fup-admin
	internal/members/cmd/fvpn-member-admin
	internal/db/cmd/fvpn-retention-purge
)

arch=amd64
out=dist
while [ "$#" -gt 0 ]; do
	case "$1" in
	-arch | --arch)
		[ "$#" -ge 2 ] || { echo "build-dist.sh: -arch needs a value" >&2; usage >&2; exit 2; }
		arch=$2
		shift 2
		;;
	-out | --out)
		[ "$#" -ge 2 ] || { echo "build-dist.sh: -out needs a value" >&2; usage >&2; exit 2; }
		out=$2
		shift 2
		;;
	-h | -help | --help)
		usage
		exit 0
		;;
	*)
		echo "build-dist.sh: unknown argument: $1" >&2
		usage >&2
		exit 2
		;;
	esac
done

case "$arch" in
amd64 | arm64) ;;
*)
	echo "build-dist.sh: -arch must be amd64 or arm64, not $arch" >&2
	exit 2
	;;
esac
if [ -z "$out" ]; then
	echo "build-dist.sh: -out must not be empty" >&2
	exit 2
fi

if command -v sha256sum >/dev/null 2>&1; then
	checksum() { sha256sum "$@"; }
elif command -v shasum >/dev/null 2>&1; then
	checksum() { shasum -a 256 "$@"; }
else
	echo "build-dist.sh: needs sha256sum or shasum" >&2
	exit 1
fi

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
mkdir -p "$out"
out="$(cd "$out" && pwd)"

names=()
cd "$root"
for program in "${programs[@]}"; do
	name=${program##*/}
	echo "building $name for linux/$arch"
	CGO_ENABLED=0 GOTOOLCHAIN=local GOOS=linux GOARCH="$arch" \
		go build -trimpath -o "$out/$name" "./$program"
	names+=("$name")
done
for unit in deploy/central/systemd/*.service deploy/central/systemd/*.timer; do
	cp "$unit" "$out/"
	names+=("${unit##*/}")
done

(cd "$out" && checksum "${names[@]}" >central.sha256)
echo "wrote $out/central.sha256 for ${#names[@]} files"
