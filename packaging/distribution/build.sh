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

# Only tracked sources and the specific deployment examples enter the build.
git archive "$revision" go.mod go.sum LICENSE apps internal pkg db contracts packaging deploy/central deploy/dns-relay tests/release \
  docs/{control,members,dns}/config.example.json docs/usage/usage-config.example.json \
  deploy/backup/pgbackrest.conf.example | tar -x -C "$work/src"
cd "$work/src"
(
  cd apps/portal
  npm ci --no-audit --no-fund
  npm run build
)
server="$work/server"
mkdir -p "$server/bin" "$server/portal"
cp LICENSE "$server/"
cp -R apps/portal/dist/{index.html,assets,favicon.svg,apple-touch-icon.png,manifest.webmanifest,icon-192.png,icon-512.png,icon-maskable-512.png} "$server/portal/"
echo "$revision" >"$server/REVISION"
cat >"$server/START.txt" <<EOF
Freedom VPN v1.0.1 • Linux central server / Linux 中央服務
https://github.com/TED-H-com/Freedom-VPN/releases/tag/v1.0.1
https://github.com/TED-H-com/Freedom-VPN/blob/$revision/packaging/distribution/VERIFY.md
https://github.com/TED-H-com/Freedom-VPN/blob/$revision/docs/handover/first-deployment.md

1. Verify the download / 驗證下載檔

Use your own hosts and accounts. The project hosts no VPN service.
When started manually from main, a release/* branch or a version tag, Release dry run
records GitHub build provenance for every archive in SHA256SUMS. This build record
identifies the workflow and commit. Nothing here is signed with an operator key.
For redistribution, sign the list with your own distribution key (VERIFY.md).
Check the run against the release tag. In the download directory replace <file>
with the archive name and require OK for that file. Stop on any failure.
Arm64 hardware testing is pending.

請自備主機與帳號，專案未提供代管 VPN 服務。從 main、release/* 分支或版本標籤手動執行
Release dry run 時，GitHub 會為 SHA256SUMS 中每個壓縮檔記錄建置來源，供核對工作流程與提交版本。
本套件及內容均未經營運者簽署。若要轉發，請用自己的發行金鑰簽署清單（見 VERIFY.md）。
請先比對建置紀錄與發行標籤，在下載目錄將 <file> 換成檔名，確認該檔案顯示 OK。
任一檢查失敗即停止。Arm64 硬體仍待實機測試。

sha256sum --check --ignore-missing SHA256SUMS
gh attestation verify <file> --repo TED-H-com/Freedom-VPN

2. First install only / 僅供首次安裝

From the extracted server/ directory, check the contents. On a fresh host
with systemd, nginx and PostgreSQL 17, run the installation commands as root.
Examples contain no working credentials. Never overwrite an existing setup.
在解開的 server/ 目錄核對內容。請在已安裝 systemd、nginx 與 PostgreSQL 17 的新主機上
以 root 執行安裝指令。範例不含可用的憑證或密鑰，請勿覆寫現有設定。

sha256sum -c central.sha256
useradd --system --user-group --no-create-home --shell /usr/sbin/nologin fvpn
install -d -o root -g fvpn -m 0750 /etc/fvpn /etc/fvpn/secrets /etc/fvpn/certs
install -d -o fvpn -g fvpn -m 0700 /var/lib/fvpn
install -d -o root -g root -m 0755 /srv/fvpn-portal /etc/nginx/snippets /etc/pgbackrest
install -o root -g root -m 0755 bin/fvpn-* /usr/local/bin/
install -o root -g root -m 0644 systemd/fvpn-control.service systemd/fvpn-worker.service /etc/systemd/system/
install -o root -g fvpn -m 0640 examples/*.json /etc/fvpn/
install -o root -g postgres -m 0640 examples/pgbackrest.conf.example /etc/pgbackrest/pgbackrest.conf
cp -R portal/. /srv/fvpn-portal/
install -m 0644 examples/portal-headers.conf /etc/nginx/snippets/fvpn-portal-headers.conf
install -m 0644 examples/portal-site.conf /etc/nginx/conf.d/portal-site.conf

3. Prepare your settings / 填入自己的設定

The optional examples/.env.example lists the control host and CA for the
isolated preflight and first start. Read its commands after preparing all
configuration files. It does not load secrets or modify services by itself.
For AdGuard Home on a separate host, use bin/fvpn-dns-relay, the two
examples/dns-relay-*.json.example files and examples/fvpn-dns-relay.service.
Keep the unit disabled until the role and dedicated certificates are ready.
隔離測試的控制端名稱、CA 路徑與啟動指令見 examples/.env.example，請另行掛載密鑰。
跨主機 DNS 政策中繼需先選好角色及備妥專用憑證，再啟用隨附的服務範例。
https://github.com/TED-H-com/Freedom-VPN/blob/$revision/docs/dns/relay.md

Use regular files up to 1 MiB each for the main, members, DNS, policies and usage
JSON files, the control TLS chain, key and agent CA bundle, each active or retired
node CA certificate and database_url_file. The nodes JSON limit is 65,537 bytes
including whitespace. Keep PostgreSQL files unchanged during checks and startup.
主設定、會員、DNS、政策與用量的 JSON 檔、控制服務的 TLS 憑證鏈、私密金鑰與代理程式 CA
憑證組合、每張現用或已停用的節點 CA 憑證及 database_url_file 均須使用一般檔案，
每個檔案上限為 1 MiB。節點 JSON 檔上限為 65,537 位元組，含空白字元。
請在檢查與啟動期間保持 PostgreSQL 相關檔案不變。

PostgreSQL file limits / PostgreSQL 檔案限制
https://github.com/TED-H-com/Freedom-VPN/blob/$revision/docs/control/COMPOSITION.md

Use live_mode=false only in a separate test deployment. Prepare service secrets
as fvpn:fvpn 0600 (Step 3). After creating the fvpn database, roles and peer maps
(Step 4), write the runtime connection files and migrate over the local socket.
live_mode=false 僅限獨立測試環境。依步驟 3 備妥服務密鑰，設為 fvpn:fvpn 0600。
依步驟 4 建立 fvpn 資料庫、角色及 peer 對應後，寫入服務連線檔並透過本機通訊端執行遷移。

umask 077
printf '%s\n' 'postgres:///fvpn?host=/var/run/postgresql&user=fvpn_control' > /etc/fvpn/secrets/database-control.url
printf '%s\n' 'postgres:///fvpn?host=/var/run/postgresql&user=fvpn_worker'  > /etc/fvpn/secrets/database-worker.url
chown fvpn:fvpn /etc/fvpn/secrets/database-control.url /etc/fvpn/secrets/database-worker.url
chmod 0600 /etc/fvpn/secrets/database-control.url /etc/fvpn/secrets/database-worker.url
runuser -u postgres -- env FVPN_DATABASE_URL='postgres:///fvpn?host=/var/run/postgresql&user=fvpn_migrator' /usr/local/bin/fvpn-migrate up
runuser -u postgres -- env FVPN_DATABASE_URL='postgres:///fvpn?host=/var/run/postgresql&user=fvpn_migrator' /usr/local/bin/fvpn-migrate grants

Configure pgBackRest Profile A and verify a backup (Step 5). Initialize the staging
vault as fvpn with fvpn-vault-init and your public release trust file (Step 6).
Prepare TLS, OIDC, NetBird and Stripe (Steps 7–9). Edit the installed copies.
依步驟 5 設定 pgBackRest 的 A 方案並驗證備份。依步驟 6 以 fvpn 身分用 fvpn-vault-init
及發行公鑰信任檔初始化測試環境金鑰庫。備妥 TLS、OIDC、NetBird 和 Stripe 後修改已安裝的檔案。

control.json — public_origin, trusted_proxies (127.0.0.1/32 for this front),
  tls_certificate_file, tls_key_file, oidc_issuer, oidc_client_id, oidc_secret_file,
  database_url_file (/etc/fvpn/secrets/database-control.url).
  Set all five *_config_file paths under /etc/fvpn/. Keep migrate_on_start false.
  填入網站來源、信任的代理、TLS、OIDC 與資料庫設定，五個子設定檔都用 /etc/fvpn/ 下的絕對路徑。
nodes.json + usage.json — provider_directory = signing_config_file =
  /var/lib/fvpn/staging-authority/vault. Set ca_key_id from receipt.json.
  Use the vault ceremony's agent-ca.pem for ca_certificate_file and control.json's
  agent_ca_file. Set release_origins and your dns_resolver_ipv4 / dns_resolver_ipv6.
  Set installer_seconds and preinstalled_seconds to 60–2,592,000 in nodes.json.
  兩者指向同一金鑰庫，從收據填入 CA 金鑰 ID，兩處使用同一份 CA 憑證。設定發行來源及解析器位址。
  請將 nodes.json 的 installer_seconds 與 preinstalled_seconds 設為 60 至 2,592,000 秒。
members.json — api_key_file, webhook_secret_files, vault_active_key, vault_key_files
  (32 raw bytes per key), price_ids, return_urls,
  overlay_scope, support_email and approved business settings. Match netbird_url
  (ending in /api), netbird_deployment and netbird_token_file in both members.json
  and nodes.json. Replace every TEST ONLY value with your own test settings.
  Supply 1–16 full return_urls for /member/billing on your origin. Each must
  start with lowercase https:// and fit in 2,048 bytes.
  填入付款與 webhook 密鑰檔、金鑰 ID 與檔案（每把 32 位元組）、價格、返回網址、網路範圍、
  客服信箱及核准的營運參數。兩檔的 NetBird 網址、部署名稱與權杖檔須一致。換掉所有測試值。
  請在 return_urls 填入 1 至 16 個指向本站 /member/billing 的完整網址，
  每個網址須以小寫 https:// 開頭，最多 2,048 位元組。
dns.json + policies.json — set upstreams, bootstrap_dns and dns_upstream_profile.
  Keep fup_mode shadow. Set the nginx hosts and TLS paths and load the site.
  指定上游、啟動解析器及上游設定檔，保留 shadow 模式。換掉 nginx 主機名稱與 TLS 路徑並載入網站。

4. Check and start / 檢查與啟動

Guided first start (TEST ONLY) / 首次啟動引導（僅供獨立測試環境）

Choose this path for an isolated rehearsal after steps 1–3. Work as root in the
verified server/ directory with Python 3.10+, curl, runuser and systemd. Keep
public access closed. Use a fresh test database, separate keys and test providers,
with no members or queued exit changes. Starting worker can process queued jobs.
Keep the packaged units unchanged and free of drop-ins. Use the fvpn account
and group. Root needs access to each service's /proc/PID/environ. Check both
installed versions. Replace control.example.com with the control certificate DNS name.
完成 1–3 後，可在獨立測試主機上以 root 從已驗證的 server/ 目錄執行。需備妥 Python 3.10+、
curl、runuser 及 systemd。保持對外關閉，使用獨立金鑰、測試服務與全新的測試資料庫。
不得有會員或待執行的出口變更，Worker 啟動後會處理工作。保留原始服務單元，不加覆寫設定。
使用 fvpn 帳號與群組，root 須能讀取兩個服務的 /proc/PID/environ。
核對兩個版本，並將 control.example.com 換成控制服務憑證上的名稱。

python3 -I activate.py dry-run
/usr/local/bin/fvpn-control -version
/usr/local/bin/fvpn-worker -version
systemctl daemon-reload
python3 -I activate.py preflight --control-host control.example.com

Preflight runs both local checks as fvpn, then checks connections for stopped
units only. These checks contact the configured dependencies and bind ports
briefly. Running units must pass readiness and shadow checks instead. Use the
Step 10 paths, including /etc/fvpn/policies.json. Keep all inputs unchanged.
Stop on failure. Confirm the target is the dedicated test NetBird instance
before removing Default. Follow Step 12 and verify no policy uses All on that
instance before confirming below.
預檢以 fvpn 檢查本機設定，僅對停止的服務測試相依服務連線並短暫開啟監聽埠。
執行中的服務須通過就緒及 shadow 檢查。沿用步驟 10 的路徑，執行期間請勿改動設定。
失敗即停止。先核對目標是專用測試 NetBird，再依步驟 12 移除 Default，確認該處沒有政策使用 All 後才繼續。

(cd /etc/fvpn && runuser -u fvpn -- /usr/bin/env -i FVPN_DATABASE_URL_FILE=/etc/fvpn/secrets/database-control.url /usr/local/bin/fvpn-netbird-bootstrap -config /etc/fvpn/control.json remove-default-policy)

python3 -I activate.py apply --control-host control.example.com --confirm-test-only --default-policy-removed
python3 -I activate.py status --control-host control.example.com

Apply repeats preflight. It starts missing services in order, verifies control
before starting worker and enables boot startup after both pass. Control uses
TLS on loopback port 8443 with /etc/fvpn/certs/server-ca.pem (override with
--ca-file ABSOLUTE_PATH). Metrics use 127.0.0.1 ports 9091 and 9092. Both
/readyz checks require HTTP 200. HTTP 202 is pending. Status only observes.
After interruption or failure, run status, fix the reported stage and repeat
apply. It never stops or restarts services. Check systemd service defaults and
runtime overrides privately for FVPN_*, PG*, SSL_CERT_* or proxy settings.
If inputs changed or are uncertain, stop worker then control, correct the
settings and repeat preflight and apply. Skip the manual start below.
Finish the remaining Step 12 checks, including agent mTLS refusal and the HTTPS
front. Central readiness does not authorize publication. Keep exits unpublished.
apply 重做預檢，只啟動未執行的服務。先確認 Control，再啟動 Worker。兩者皆通過才設定開機啟動。
Control 在本機 8443 埠驗證 TLS，預設使用 /etc/fvpn/certs/server-ca.pem，可用 --ca-file 指定絕對路徑。
兩個 /readyz 都須回傳 HTTP 200，202 仍在處理中。中斷或失敗後用 status 查詢，修正後重跑 apply。
工具不會停止或重啟服務。私下檢查 systemd 服務預設值及執行期覆寫中的 FVPN_*、PG*、SSL_CERT_* 及代理設定。
若設定已改或不確定，先停 Worker 再停 Control，修正後重跑 preflight 與 apply。
略過下方手動啟動流程，完成步驟 12 其餘檢查，包括確認代理程式端拒絕無憑證連線及驗證 HTTPS 前端。
中央就緒後仍須保持出口未上架。

Manual first start / 手動首次啟動

With both units stopped, check the build and local files, then test connections.
兩個服務都尚未啟動時，先核對版本及本機檔案，再確認連線。

cd /etc/fvpn
/usr/local/bin/fvpn-control -version
/usr/local/bin/fvpn-worker -version
runuser -u fvpn -- env FVPN_DATABASE_URL_FILE=/etc/fvpn/secrets/database-control.url /usr/local/bin/fvpn-control -config /etc/fvpn/control.json -check-config
runuser -u fvpn -- env FVPN_DATABASE_URL_FILE=/etc/fvpn/secrets/database-worker.url FVPN_METRICS_ADDRESS=127.0.0.1:9092 /usr/local/bin/fvpn-worker -config /etc/fvpn/control.json -check-config
runuser -u fvpn -- env FVPN_DATABASE_URL_FILE=/etc/fvpn/secrets/database-control.url /usr/local/bin/fvpn-control -config /etc/fvpn/control.json -check-connections
runuser -u fvpn -- env FVPN_DATABASE_URL_FILE=/etc/fvpn/secrets/database-worker.url FVPN_METRICS_ADDRESS=127.0.0.1:9092 /usr/local/bin/fvpn-worker -config /etc/fvpn/control.json -check-connections

On your dedicated NetBird deployment, remove the permissive Default policy.
Start control first. Replace control.example.com. Stop unless each /readyz
prints 200. A 202 response is pending.
在專用 NetBird 部署移除允許所有連線的 Default 政策。先啟動 Control，換成自己的主機名稱。
任一 /readyz 未顯示 200 即停止，202 仍在處理中。

(cd /etc/fvpn && runuser -u fvpn -- /usr/bin/env -i FVPN_DATABASE_URL_FILE=/etc/fvpn/secrets/database-control.url /usr/local/bin/fvpn-netbird-bootstrap -config /etc/fvpn/control.json remove-default-policy)
systemctl daemon-reload
systemctl enable --now fvpn-control.service
curl -q -fsS --noproxy '*' -o /dev/null -w '%{http_code}\n' --cacert /etc/fvpn/certs/server-ca.pem https://control.example.com:8443/readyz

Only then enable both services and start the worker. Check its readiness.
通過後才啟用兩個服務並啟動 Worker，確認 Worker 已就緒。出口節點另走簽章更新流程。
Exit nodes use separate signed updates.

systemctl enable --now fvpn-control.service fvpn-worker.service
curl -q -fsS --noproxy '*' -o /dev/null -w '%{http_code}\n' http://127.0.0.1:9092/readyz
EOF
for arch in amd64 arm64; do
  # The archived sources stay under the clean checkout, so Go stamps the
  # same version as a standalone central build. Reject missing or stale VCS data.
  bash deploy/central/build-dist.sh -server -arch "$arch" -out "$server"
  (cd "$server" && sha256sum portal/*.* portal/assets/* >>central.sha256)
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
