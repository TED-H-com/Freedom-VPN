# Verify Freedom VPN v1.0.1 / 驗證下載檔

## GitHub Release

Download the archive for your OS and CPU and `SHA256SUMS` from the
[v1.0.1 release](https://github.com/TED-H-com/Freedom-VPN/releases/tag/v1.0.1).
The seven expected assets are two Linux server archives, four desktop ZIPs and their shared checksum list.
**There is no operator signing key or operator signature for this release.**
A checksum detects a difference from the list. It cannot identify the publisher.

從 [v1.0.1 發行頁](https://github.com/TED-H-com/Freedom-VPN/releases/tag/v1.0.1)
下載符合系統與處理器的檔案與 `SHA256SUMS`。應有七個發行檔，包含兩個 Linux 伺服器套件、四個桌面端 ZIP 與共用的雜湊清單。
**本次發行沒有營運者簽章金鑰，檔案未經營運者簽署。** 核對雜湊值只能確認檔案與清單相符，無法證明發布者身分。

1. Check the GitHub Actions run linked from the release. Match its repository
   and source commit to the release tag. Check the results for the files you
   downloaded. Only the run record can tell you which jobs actually ran.
2. In the download directory, run the command below with GNU coreutils. Require
   `OK` **for each file you chose**. With all six archives, omit `--ignore-missing`.
   On other systems, compare your SHA-256 tool's full digest to the line for
   the exact filename.
3. Replace `<file>` with each downloaded archive name and run the second command.
   The workflow records a GitHub build provenance attestation for every archive
   in `SHA256SUMS`. Match the workflow and revision in this build record to
   the release. It carries no operator signature.
   Stop on a failed check. Read `server/START.txt` or `START.txt` after verification.

從發行頁開啟 GitHub Actions 建置紀錄，核對儲存庫、標籤對應的提交版本及實際執行結果。
在下載目錄執行第一行，逐一確認下載的檔名旁出現 `OK`。六個檔案都下載時可移除
`--ignore-missing`。沒有 GNU 工具時，請逐字比對完整的 SHA-256 值與清單中同名檔案的紀錄。
工作流程會為 `SHA256SUMS` 中的每個壓縮檔記錄 GitHub 建置來源證明。將 `<file>` 換成檔名後執行第二行，
核對這份建置紀錄的工作流程與提交版本。紀錄未經營運者簽署。任一檢查失敗就停止安裝。通過後再讀取
`server/START.txt` 或 `START.txt`。

```sh
sha256sum --check --ignore-missing SHA256SUMS
gh attestation verify <file> --repo TED-H-com/Freedom-VPN
```

For the server, also run `sha256sum -c central.sha256` inside `server/`
to check binaries, systemd units, examples, portal files and `activate.py`.
Read the [TEST ONLY activation instructions](../../docs/handover/first-deployment.md#guided-first-start-test-only) before running the helper.
Use dedicated TEST ONLY keys for staging nodes. Exit nodes use their own
[signed update process](../../docs/updates/release-process.md).

解開伺服器套件後，請在 `server/` 執行 `sha256sum -c central.sha256`，另行核對執行檔與
systemd 單元、範例、入口網站檔案與 `activate.py`。執行前請先閱讀[隔離測試啟動引導](../../docs/handover/first-deployment.md#guided-first-start-test-only)。
測試節點須用專用的 TEST ONLY 金鑰。出口節點另走[簽章更新流程](../../docs/updates/release-process.md)。

## Optional offline signing by an operator / 營運者自行離線簽署

For your own distribution, take the reviewed checkout and approved files to
an offline workstation. Use the full source commit as `<revision>`. Put all
six archives and `SHA256SUMS` in `dist/distribution/<revision>/`. From the root
of that checkout, substitute your OpenSSH file paths and sign the checksum list.

若要自行分發，請將審查過的原始碼與檔案移至離線工作站。以完整的提交雜湊值取代
`<revision>`，將六個壓縮檔與 `SHA256SUMS` 放在 `dist/distribution/<revision>/`。
在同一版本的專案根目錄，換成自己的 OpenSSH 檔案路徑，執行下列指令簽署清單。

```sh
FVPN_DISTRIBUTION_SIGNERS=/etc/fvpn/release.allowed_signers FVPN_DISTRIBUTION_SIGNING_KEY=/etc/fvpn/offline/distribution make release-sign
```

Ship `dist/distribution/<revision>.sig` beside that directory. Signing refuses
to overwrite it. Keep the private key offline. Give recipients the expected
revision and your **allowed-signers file out of band**. Its entry starts with
`freedom-vpn-release`, a space and your public key. Recipients use the same
checkout and directory layout, with only the public file for verification.

將 `dist/distribution/<revision>.sig` 放在版本目錄旁一起分發。簽署指令不會覆寫既有簽章。
私鑰留在離線環境。請另透過可信管道交付預期的提交版本及營運者的 allowed-signers 檔，
每筆以 `freedom-vpn-release`、一個空格及公鑰組成。接收者依上述版本和目錄配置備妥檔案，
只需指定公鑰清單即可驗證。

```sh
FVPN_DISTRIBUTION_SIGNERS=/etc/fvpn/release.allowed_signers make release-verify
```

## Build and rehearse / 建置與演練

Use a clean Linux checkout with the [build tools](../../README.md#build-from-source),
OpenSSH and systemd tools. The first line runs unit checks, builds six archives,
tests rejection of modified archives and removes disposable test signatures.
The second needs 7z and qemu-aarch64 on Linux amd64. The manual
[Release dry run](../../.github/workflows/release.yml) accepts `main`, a
`release/*` branch or a version tag. It stages the six unsigned release archives
and checks native binaries on matching runners, including offline Linux
configuration checks, desktop CLI versions and UI files. If you redistribute
the archives, sign the checksum list with your own distribution key.

請在乾淨的 Linux 工作目錄準備[建置工具](../../README.zh-TW.md#從原始碼建置)、OpenSSH
及 systemd 工具。第一行執行單元檢查、建置六個檔案、測試能否拒絕遭修改的檔案，
並移除一次性測試簽章。第二行需在 Linux amd64 安裝 7z 與 qemu-aarch64。
從 `main`、`release/*` 分支或版本標籤手動執行 Release dry run，會備妥六個未經營運者簽署的發行套件，
並在對應平台執行原生程式，檢查 Linux 離線設定、桌面端 CLI 版本及介面程式檔。自行發行時，請用自己的發行金鑰簽署。

```sh
make release-checks release-sign-test
make release-platforms
```

## Installed desktop check / 檢查已安裝的桌面端

After installing the official client and signing in, use Python 3.11+ in
the reviewed checkout. Replace the CLI path and HTTPS origin with your own.

安裝官方 App 並登入後，在相同版本的專案目錄使用 Python 3.11 以上版本執行。
請換成實際的 CLI 路徑及會員入口提供的管理網址。

```sh
python -B tests/release/installed.py --cli /path/to/netbird --management https://netbird.example.com
```

This checks the CLI and daemon versions and the management connection only.
Real-device sign-in and traffic are **not yet measured**. Select an authorized
exit, send controlled traffic and check the device and reporting exit in the
admin portal. Follow the [member guide](../../docs/handover/member-guide.md).

此指令只核對 CLI、背景服務版本及管理連線。真機登入與流量轉送仍待實測。
請依[會員指南](../../docs/handover/member-guide.md)選取獲授權的出口，產生受控測試流量，
並在後台核對裝置與回報的出口。
