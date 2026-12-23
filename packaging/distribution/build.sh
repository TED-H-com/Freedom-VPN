#!/usr/bin/env bash
# Build unsigned distribution archives. Node installation still requires a signed release.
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
cp -R apps/portal/dist/{index.html,assets} "$server/portal/"
echo "$revision" >"$server/REVISION"
cat >"$server/START.txt" <<EOF
Freedom VPN central server for Linux / Linux 中央服務
These archives are unsigned until you sign them with your own distribution key.
請您使用自己的發行金鑰簽署這批套件。建置流程不會自動簽署。
Test on your own hardware before deployment. Arm64 hardware testing is pending.
部署前請您先在自己的主機上測試。Arm64 硬體仍待實機測試。
Read the deployment steps before starting the services / 啟動前請先閱讀部署步驟
https://github.com/TED-H-com/Freedom-VPN/blob/$revision/docs/handover/first-deployment.md
The staging units use separate database roles. Place the shared configuration in
/etc/fvpn/control.json and use separate database-control.url and database-worker.url
under /etc/fvpn/secrets/. Run each service's -check-config as its runtime account.
Both units run the check before serving or processing jobs. It opens no connections.
Verify the binaries and units with sha256sum -c central.sha256 from server/.
Use fvpn-migrate separately. Stage the vault and certificates before enabling either unit.
伺服器範例使用不同的資料庫角色，請先備妥金鑰、憑證及設定並獨立完成資料庫遷移。
啟動服務前會執行 -check-config。這項離線檢查不會測試外部服務或資料庫連線。
Serve portal/ at the origin root. Proxy /api/ and /auth/ to fvpn-control.
Publish exit nodes separately with the signed node release process.
EOF
for arch in amd64 arm64; do
  # The archived sources stay under the clean checkout, so Go stamps the
  # same version as a standalone central build. Reject missing or stale VCS data.
  bash deploy/central/build-dist.sh -server -arch "$arch" -out "$server"
  for binary in "$server"/bin/*; do
    go version -m "$binary" | awk -v revision="$revision" '
      $1 == "build" && $2 == "vcs.revision=" revision { found = 1 }
      $1 == "build" && $2 == "vcs.modified=false" { clean = 1 }
      END { exit !(found && clean) }
    ' || { echo "Invalid source revision in $binary" >&2; exit 1; }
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
  ) >>"$server/NOTICES.txt"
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
echo "Unsigned release archives: dist/distribution/$revision"
