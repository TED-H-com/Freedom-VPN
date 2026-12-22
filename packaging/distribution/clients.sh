#!/usr/bin/env bash
# Bundle the unmodified official NetBird desktop installers.
set -euo pipefail
export LC_ALL=C TZ=UTC
unset ZIPOPT
out=${1:?output directory required}
mtime=${2:?commit timestamp required}
pin=$(sed -n 's/^const NetBirdPin = "\(.*\)"$/\1/p' packaging/installer/constants.go)
[[ $pin =~ ^[0-9]+\.[0-9]+\.[0-9]+$ && $mtime =~ ^[0-9]+$ && $out = /* ]] || exit 1

assets=$PWD/packaging/distribution
work=$(mktemp -d "$out/.clients.XXXXXX")
trap 'rm -rf "$work"' EXIT
cd "$work"

download() {
  curl -q --fail --silent --show-error --location --proto '=https' --proto-redir '=https' \
    --connect-timeout 15 --max-time 120 --retry 2 --retry-max-time 180 --output "$1" "$2"
}

download LICENSE.txt "https://raw.githubusercontent.com/netbirdio/netbird/v$pin/LICENSE"
install -m 0644 "$assets/START.txt" START.txt
for arch in amd64 arm64; do
  for file in "netbird_${pin}_darwin_$arch.pkg" "netbird_installer_${pin}_windows_$arch.exe"; do
    download "$file" "https://github.com/netbirdio/netbird/releases/download/v$pin/$file"
  done
done

# Compare the complete list so a missing pin also stops the build.
sha256sum -- LICENSE.txt *.pkg *.exe | cmp - "$assets/clients.sha256"
chmod 0644 -- LICENSE.txt *.pkg *.exe
touch -d "@$mtime" -- START.txt LICENSE.txt *.pkg *.exe
for arch in amd64 arm64; do
  zip -X -q -0 "freedom-vpn-client-darwin-$arch.zip" START.txt LICENSE.txt "netbird_${pin}_darwin_$arch.pkg"
  zip -X -q -0 "freedom-vpn-client-windows-$arch.zip" START.txt LICENSE.txt "netbird_installer_${pin}_windows_$arch.exe"
done
mv -- *.zip "$out/"
