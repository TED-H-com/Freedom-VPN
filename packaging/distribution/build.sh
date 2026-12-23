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
Freedom VPN v1.0.0 • Linux central server / Linux 中央服務
https://github.com/TED-H-com/Freedom-VPN/releases/tag/v1.0.0
https://github.com/TED-H-com/Freedom-VPN/blob/$revision/packaging/distribution/VERIFY.md
https://github.com/TED-H-com/Freedom-VPN/blob/$revision/docs/handover/first-deployment.md

Deploy on your own hosts and accounts. There is no hosted Freedom VPN service.
There is no operator signing key or operator signature for the archives.
Check the GitHub Actions run and compare the archive with SHA256SUMS before use.
Follow VERIFY.md for build provenance if the workflow provides an attestation.
Stop on any failed check. From server/ check the binaries and units again.
If you pass the archives on, sign them with your own distribution key (VERIFY.md).
Test on your own hardware before deployment. Arm64 hardware testing is pending.

請自備主機與帳號。專案未提供代管 VPN 服務。本版沒有營運者簽章金鑰，壓縮檔未經營運者簽署。
使用前請核對 GitHub Actions 建置紀錄與 SHA256SUMS。若有建置來源證明，請依 VERIFY.md 驗證。
任一檢查失敗即停止。解壓縮後請在 server/ 再核對執行檔及服務單元。
若要轉發這批壓縮檔，請用您自己的發行金鑰簽署（見 VERIFY.md）。
部署前請您先在自己的主機上測試。Arm64 硬體仍待實機測試。

sha256sum -c central.sha256

Follow the first deployment guide above. Install binaries from bin/ and units
from systemd/. Prepare the staging vault, credentials and TLS certificates.
Run fvpn-migrate up and fvpn-migrate grants separately as the migrator.
Serve portal/ at the origin root. Proxy /api/ and /auth/ to fvpn-control.
Use /etc/fvpn/control.json and the unit settings, including the separate
database-control.url and database-worker.url files under /etc/fvpn/secrets/.
As fvpn, check fvpn-control and fvpn-worker with -version. Before starting,
use -config /etc/fvpn/control.json with -check-config for offline checks,
then with -check-connections to test dependencies and listening addresses.
Both units repeat only the offline check. Exit nodes use separate signed updates.

依上方首次部署指南安裝 bin/ 的程式與 systemd/ 的單元，備妥測試環境金鑰庫、驗證資料及 TLS 憑證。
以遷移帳號另行執行 fvpn-migrate up 和 fvpn-migrate grants。入口網站 portal/ 放在網站根目錄，
將 /api/ 與 /auth/ 轉送給 fvpn-control。兩個服務共用 /etc/fvpn/control.json，依各自的單元設定，
分別讀取 /etc/fvpn/secrets/ 下的 database-control.url 和 database-worker.url。
以 fvpn 身分用 -version 核對 fvpn-control 與 fvpn-worker。啟動前帶入 -config /etc/fvpn/control.json，先用 -check-config
離線檢查，再用 -check-connections 測試相依服務與監聽位址。兩個單元啟動前只會重做離線檢查。
出口節點另走簽章更新流程。

After checks pass, follow Step 12 through systemctl daemon-reload and the control
/readyz check. With control running, enable both units and start the worker.
檢查通過後，依步驟 12 執行 systemctl daemon-reload，先啟動 control 並確認 /readyz 通過。
再用下列指令啟用兩個服務並啟動 worker。

systemctl enable --now fvpn-control.service fvpn-worker.service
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
