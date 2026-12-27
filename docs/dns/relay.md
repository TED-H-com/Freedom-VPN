# DNS policy relay · DNS 政策中繼

[English setup](#setup) · [首次部署第 16 步](../handover/first-deployment.md#step-16-wire-the-adguard-home-resolver)

## 部署

中央主機執行 AdGuard Home、出口主機執行節點代理程式時，可用同一支
`fvpn-dns-relay` 串接兩端。中繼只傳送代理程式的政策設定、讀回與驗證查詢。
會員的 DNS 仍透過 NetBird 直接連到解析器。每組中繼僅供一台出口使用。

1. 在兩端使用各自主機架構的 Linux 套件。執行檔位於 `server/bin/`，角色設定與服務檔位於 `server/examples/`。
   先在中央主機安裝，再安裝出口端。
2. 使用中繼專用的私有 CA，分別簽發伺服器與用戶端憑證，設定個別的 DNS SAN
   和對應用途。只傳送 CA 公開憑證與該主機的憑證鏈，各自的私鑰留在原機。
   請勿使用節點、發行或測試金鑰。
3. 依下表替換範例值。中央主機只允許該出口的來源 IPv4 連入 TCP 9853。
   AdGuard 管理端與代理程式只能在受信任主機的本機回環位址傳送認證。
   保留 AdGuard 帳密驗證。限制本機帳號，保護組態目錄及回環通訊埠。
4. 兩端均完成啟動檢查後，將第 16 步的 `admin_url` 設為
   `http://127.0.0.1:954`，`dns_addr` 設為 `127.0.0.1:953`。
   保留原有 `credentials_file`。管理員上架前，應在節點詳情確認
   `dns_policy_evidence` 的文件、摘要與世代一致，結果為 `applied`，
   且 `dns_policy` 檢查通過。服務啟動本身無法證明 DNS 政策生效。
5. 如有錯誤，先核對兩端來源位址、專用 CA、憑證用途與名稱、時間、
   AdGuard 及帳密。更新憑證後重新啟動中繼。主機未達就緒條件時維持下架。

## Setup

Use one pair per exit when the exit and the central AdGuard Home instance
run on separate hosts. Members still query the resolver through NetBird.
Only the node's policy API requests and synthetic DNS checks use this link.

Use the correct binary for each host. The Linux kit includes
`bin/fvpn-dns-relay`, `examples/dns-relay-central.json.example`,
`examples/dns-relay-exit.json.example` and `examples/fvpn-dns-relay.service`.
For the install commands below, use the binary from `bin/` and the unit from
`examples/` in place of the build output and the source tree unit.

To build from the release checkout,
set `GOARCH` to `amd64` or `arm64` for the destination.

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o fvpn-dns-relay ./internal/dnsrelay/cmd/fvpn-dns-relay
```

Provision a dedicated private CA and two distinct leaf certificates with
DNS SANs. Keep the CA key offline. Generate each leaf key on its own host.
Use separate credentials from the node, release and test keys. Require
AdGuard authentication and restrict local accounts on both trusted hosts.
The two loopback admin hops carry HTTP Basic credentials. Reserve the exit's
two low ports for the service. Check that unprivileged users cannot bind
them when the relay stops.

Edit a copy of the appropriate [central](../../deploy/dns-relay/central.json)
or [exit](../../deploy/dns-relay/exit.json) sample as `relay.json`.

| Setting | Central 主控 | Exit 出口 |
|---|---|---|
| `relay_addr` | Local NIC IPv4 and TCP port on which to listen | Reachable fixed IPv4 and TCP port of central |
| `exit_ip` | Exit source IPv4 as observed after NAT | Omit |
| `peer_name` | Exit client certificate DNS SAN | Central server certificate DNS SAN |
| `cert_file` | Server chain, serverAuth | Client chain, clientAuth |
| `admin_addr` | AdGuard HTTP on loopback | Local node admin listener on loopback |
| `dns_addr` | AdGuard DNS on loopback | Local UDP and TCP probe listener on loopback |

Allow TCP 9853 only from the exit's observed address at the central firewall.
Keep AdGuard's admin port on loopback. For each host, install the PEM CA,
leaf chain and local key as shown below. Run as root on that host, beginning
with central. Create the dedicated service account once.

```sh
useradd --system --user-group --no-create-home --shell /usr/sbin/nologin fvpn-dns-relay
install -d -o root -g fvpn-dns-relay -m 0750 /etc/fvpn-dns-relay
install -o root -g fvpn-dns-relay -m 0640 relay.json ca.pem cert.pem /etc/fvpn-dns-relay/
install -o fvpn-dns-relay -g fvpn-dns-relay -m 0600 key.pem /etc/fvpn-dns-relay/
install -m 0755 fvpn-dns-relay /usr/local/bin/
install -m 0644 deploy/dns-relay/fvpn-dns-relay.service /etc/systemd/system/
systemctl daemon-reload
runuser -u fvpn-dns-relay -- /usr/local/bin/fvpn-dns-relay -check-config && systemctl enable --now fvpn-dns-relay.service
```

The preflight checks local files and endpoints offline. Restart both services
after rotating credentials. Set the exit agent's `admin_url` to
`http://127.0.0.1:954` and `dns_addr` to `127.0.0.1:953` in Step 16. Keep the
per-resolver credentials file. Check matching document ID, hash, generation,
`applied` and a passed `dns_policy` on the admin node detail before publication.

Only fixed policy API routes and the adapter's single-question IN A probes
are accepted. UDP truncation is passed back to the adapter for TCP retry.
The inter-host link uses TLS 1.3 with mutual authentication and a source
address check. If calls fail, verify addresses, both certificates, time,
AdGuard listeners and credentials. Keep the exit unpublished while evidence
is missing. To withdraw this configuration, first unpublish, restore the
previous working resolver configuration and verify its read-back, then run
`systemctl disable --now fvpn-dns-relay.service` on both hosts.
