#!/usr/bin/env bash
# Build candidates only. Node installation still requires a signed release.
set -euo pipefail
export LC_ALL=C TZ=UTC CGO_ENABLED=0 GOTOOLCHAIN=local GOWORK=off GOFLAGS=
umask 022
cd "$(git rev-parse --show-toplevel)"
if [[ -n $(git status --porcelain) ]]; then
  echo 'A clean source checkout is required.' >&2
  exit 1
fi
revision=$(git rev-parse HEAD)
mtime=$(git log -1 --format=%ct "$revision")
root=$PWD
destination="$root/dist/distribution/$revision"
mkdir -p dist/distribution
work=$(mktemp -d "$root/dist/distribution/.build.XXXXXXXX")
trap 'rm -rf "$work"' EXIT
export TMPDIR="$work/tmp" GOTMPDIR="$work/tmp"
out="$work/bundles"
mkdir -p "$TMPDIR" "$out" "$work/src"

# Exclude local .env files, stale binaries and Vite public assets from the release.
git archive "$revision" go.mod go.sum LICENSE apps internal pkg db contracts packaging deploy/central tests/release | tar -x -C "$work/src"
cd "$work/src"
(
  cd apps/portal
  npm ci --no-audit --no-fund
  npm run build
)
server="$work/server"
mkdir -p "$server/bin" "$server/portal"
cp LICENSE "$server/"
cp -R deploy/central/systemd "$server/"
cp -R apps/portal/dist/{index.html,assets} "$server/portal/"
echo "$revision" >"$server/REVISION"
cat >"$server/START.txt" <<EOF
Freedom VPN central server candidate for Linux / 中央服務候選版本
Read the deployment steps before starting the services / 啟動前請先閱讀部署步驟
https://github.com/TED-H-com/Freedom-VPN/blob/$revision/docs/handover/first-deployment.md
Serve portal/ at the origin root. Proxy /api/ and /auth/ to fvpn-control.
Publish exit nodes separately with the signed node release process.
EOF
packages=(
  ./apps/control/cmd/fvpn-control ./apps/worker/cmd/fvpn-worker
  ./internal/db/cmd/fvpn-{migrate,retention-purge} ./internal/usage/cmd/fvpn-usage-admin
  ./internal/netbird/cmd/fvpn-netbird-{bootstrap,inventory}
  ./internal/billing/cmd/fvpn-billing-inventory ./internal/fup/cmd/fvpn-fup-admin
  ./internal/members/cmd/fvpn-member-admin ./internal/signing/cmd/fvpn-vault{,-init,-keys}
)
for arch in amd64 arm64; do
  export GOOS=linux GOARCH=$arch
  go build -mod=readonly -trimpath -buildvcs=false -o "$server/bin/" "${packages[@]}"
  {
    go version
    cat "$(go env GOROOT)/LICENSE"
    go list -mod=readonly -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}@{{.Version}} {{.Dir}}{{end}}{{end}}' "${packages[@]}" |
      sort -u | while read -r module dir; do
        printf '\n%s\n' "$module"
        cat "$dir"/LICENSE*
      done
    (cd apps/portal && node <<'JS'
const fs = require('node:fs');
for (const [dir, pkg] of Object.entries(require('./package-lock.json').packages)) {
  if (!dir || pkg.dev) continue;
  const file = fs.readdirSync(dir).find(name => /^license(\.md)?$/i.test(name));
  if (!file) throw new Error('Missing license for ' + dir);
  console.log('\n' + dir + '@' + pkg.version, fs.readFileSync(dir + '/' + file, 'utf8'));
}
JS
    )
  } >"$server/NOTICES.txt"
  tar --sort=name --owner=0 --group=0 --numeric-owner --mtime="@$mtime" -C "$work" -cf - server |
    gzip -n >"$out/freedom-vpn-server-linux-$arch.tar.gz"
done
bash packaging/distribution/clients.sh "$out" "$mtime"
(cd "$out" && sha256sum -- *.tar.gz *.zip >SHA256SUMS)
python3 -IB tests/release/check-bundles.py "$out" "$revision"

# Never overwrite a previously built release, even on a concurrent run.
mv -nT "$out" "$destination"
if [[ -d $out ]]; then
  cmp "$out/SHA256SUMS" "$destination/SHA256SUMS"
  (cd "$destination" && sha256sum --strict --check SHA256SUMS)
fi
echo "Release candidates: dist/distribution/$revision"
