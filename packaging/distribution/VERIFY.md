# Verify a Freedom VPN distribution

The Linux server and the four official desktop packages share a checksum list.
Exit nodes use the separate signed update protocol described in the
[deployment guide](../../docs/handover/deploy.md).

## Build and rehearse

Use a clean checkout on Linux with Go, Node, Python 3.11+, OpenSSH, systemd
tools, zip, tar and curl. Run these commands from the repository root.

```sh
make release-checks release-sign-test
make release-platforms
```

The first command runs unit checks, packages the six archives, rejects
changed archives and verifies signatures with disposable test keys. It
deletes the test signatures. The second also needs 7z and qemu-aarch64 on
Linux amd64. The manual Release dry run workflow on main stages the same
candidate set and checks native binaries on matching runners. Opening a
client application, signing in and selecting an exit still need a desktop
and an authorized account.

## Sign the approved files offline

Copy the approved revision directory and the matching reviewed checkout to
the signing workstation. Verify the revision and each build record first.
Use a dedicated OpenSSH signing key. Distribute the public key independently
to recipients in an OpenSSH allowed signers file whose entry starts with
`freedom-vpn-release` followed by a space and the public key.

```sh
export FVPN_DISTRIBUTION_SIGNERS=/etc/fvpn/release.allowed_signers
export FVPN_DISTRIBUTION_SIGNING_KEY=/etc/fvpn/offline/distribution
make release-sign
unset FVPN_DISTRIBUTION_SIGNING_KEY
make release-verify
```

Keep the six archives and `SHA256SUMS` together under
`dist/distribution/<revision>/`. Supply `dist/distribution/<revision>.sig`
alongside that directory. Signing refuses to overwrite an existing signature.

## Check a download

Obtain the expected revision and trusted public key from your release
administrator. In the reviewed checkout at that revision, put the files
in the layout above, set only `FVPN_DISTRIBUTION_SIGNERS` and run
`make release-verify`. Stop on any error. After verification, read
`START.txt` in the archive for your platform. Keep production credentials
outside all release directories.

## 繁體中文

在乾淨的 Linux 工作目錄執行 `make release-checks release-sign-test`，
可建置六個候選包並用一次性金鑰演練。正式簽章請在離線環境設定上方的
可信簽署者清單及專用金鑰，執行 `make release-sign`。出口節點另走簽章更新流程。

接收端應透過獨立管道取得可信公鑰和版本，將六個檔案及 `SHA256SUMS` 放進
`dist/distribution/<revision>/`，把 `<revision>.sig` 放在上一層。在相同版本
的原始碼目錄設定 `FVPN_DISTRIBUTION_SIGNERS` 並執行 `make release-verify`。
驗證失敗請停止安裝。驗證成功後依壓縮檔的 `START.txt` 操作。桌面端還需
用授權帳號實際登入、選取出口並確認流量。

## Installed desktop check

After installing the official client and signing in, run the following from
the reviewed checkout with Python 3.11 or later. Replace the CLI path and
the HTTPS origin with the values for your installation.

```sh
python -B tests/release/installed.py --cli /path/to/netbird --management https://netbird.example.com
```

The check reads the local CLI and daemon versions and compares the connected
management service with the portal address. It prints only platform, architecture
and version on success. To verify the data path, select an authorized exit,
generate test traffic and check the device and reporting exit in the admin portal.

在安裝官方客戶端並登入後，於專案目錄執行上方指令。請使用實際安裝的 CLI
路徑與會員入口提供的管理網址。檢查通過表示管理連線成立。另請選取出口並
產生測試流量，在後台確認對應的裝置與出口。
