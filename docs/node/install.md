# Ubuntu node installer

`fvpn-node-install` is the host installer for one Freedom VPN exit node (§6.3, PKG01, §18.2). The supported baseline is Ubuntu 24.04 LTS on amd64 or arm64. Any other OS, version, or architecture is refused with exit 4 and `UNSUPPORTED_PLATFORM`.

The binary lives in the signed release archive next to `fvpn-agent`, `fvpn-updater`, and `fvpn-watchdog`. `deploy/node/install.sh` is only a download bootstrap. It does not enroll a node, install packages, or keep a secret.

## Verified download (§18.2, PKG01)

The release pipeline replaces `@@INSTALLER_SHA256@@` and `@@TRUST_ROOT@@` in `deploy/node/install.sh` before it publishes the script. A placeholder pin or a missing trust root is refused before any download.

```sh
install.sh \
  --manifest-url https://releases.example/r/<release_id>/manifest.json \
  --artifact-url https://releases.example/r/<release_id>/ubuntu-24.04-amd64.tar.zst \
  --out /var/tmp/fvpn-release \
  -- install --manifest /var/tmp/fvpn-release/manifest.json \
       --artifact /var/tmp/fvpn-release/artifact.tar.zst \
       --trust /var/tmp/fvpn-release/trust.json \
       --trust-bundle /var/tmp/fvpn-release/node-trust.json \
       --desired-trust /var/tmp/fvpn-release/node-trust.json \
       ...
```

Here `node-trust.json` is the central `fvpn-vault export-trust` output, delivered
through an already authenticated channel. Use an export containing the central
desired-state public key as well as the lease and recovery keys. Supply it to
`--trust-bundle`; omitting `--desired-trust` copies that bundle byte for byte.
The example supplies it explicitly to both flags. On every `install`, including
an `already_current` rerun, the selected desired trust must be readable, parse as
a node trust store, and contain a non-revoked `desired-state` key whose window
includes the installer clock (`not_before <= now < not_after`). Failure exits
64 before host identification, any host command or host change, and names
`--desired-trust` or, when omitted, `--trust-bundle`. The release verification
root passed to `--trust` need not contain those central keys.
See [Node trust files](#node-trust-files).

The script allows `https` URLs, and `http` only to `127.0.0.1` or `localhost` for a lab. It refuses a path segment of `latest`, a query string, a fragment, and a redirect (`curl` is not given `--location`). It downloads the named manifest envelope and the archive, extracts `fvpn-node-install`, compares that file to the pinned SHA-256, runs `fvpn-node-install verify-archive`, and execs the binary with the operator's arguments. Signature checks stay in `packaging/release`. The script does not invent install flags: repeat the `--out` paths on the `install` command.

`release_id` is a UUID. The installer refuses a `latest` tag in the path, the product version, or a component version (§13.4, §13.9).

## Token intake (§18.2, ENR03)

The enrollment token is never a command-line argument. `--token` and `--token=...` are refused with exit 64 before flag parsing, so the value does not need to be passed in a way that lands in shell history.

Pass `--token-file <path>` or omit it and type the token at the interactive prompt (the prompt reads `/dev/tty` and does not echo). The file must be a regular file, mode exactly `0600`, and not a symlink. After `fvpn-agent enroll` succeeds, the installer shreds the file (overwrite, sync, remove). A failed enrollment leaves the operator's file in place. `FVPN_ENROLLMENT_TOKEN` is stripped from child environments and is not read.

On a re-run of a node that already has identity, a missing token file is ignored. The first successful install has already shredded it.

Before it asks for the token or changes anything on the host, an `install` that will enroll opens a TLS connection to control's enrollment address, `--enroll-url` or else `--control-url`, the way `fvpn-agent enroll` will: directly, without a proxy, trusting only `--server-ca`, with TLS 1.2 or later and 5 seconds each to connect and to finish the handshake. It sends nothing on the connection and closes it. When the connection cannot be opened, `install` exits 5 with `DEPENDENCY_UNAVAILABLE`, names the address and the flag it came from, says why in words (the host name did not resolve, nothing accepts connections there, this host has no route to it, it did not answer in time, something answers there but does not speak TLS, its certificate is signed by an authority `--server-ca` does not name, does not name that host, is expired or not valid for a server or could not be verified, or the TLS handshake failed) and says that install stopped before it changed anything on the host. Because the check sends no request, a `--control-url` that leads to the agent listener passes it, and enrollment then names that mistake. A run on a node that already has an identity does not enroll and does not check.

When enrollment fails, `fvpn-agent enroll` prints `fvpn-agent: enrollment failed:` and the reason in words, and the installer exits 1. For a refusal, `fvpn-agent enroll` uses only recognized error codes and otherwise reports the HTTP status. For a malformed enrollment reply it reports `control returned an invalid enrollment response` without decoder details. Redirects, malformed status lines or trailers and malformed certificates get the same fixed diagnostic. A malformed reply followed by extra bytes also produces that diagnostic. Enrollment closes the connection after each exchange so trailing bytes stay out of the process log.

控制服務拒絕註冊時，`fvpn-agent enroll` 只採用已知的錯誤碼，否則回報 HTTP 狀態。若註冊回應格式錯誤，只會顯示 `control returned an invalid enrollment response`，不會列出解碼細節。

A recognized refusal explains why enrollment stopped. Control may not know the code, or the code may have expired, been revoked or been used by another install. The node may have been revoked or retired after its code was used, or its current install may still be active. A failure to reach control is named by its kind: the host name in `control_url` did not resolve, nothing accepts connections at the address, the address cannot be reached, control did not answer in time, the address answers without TLS, control's certificate is not signed by an authority in `server_ca_file`, does not name the host or is expired, or `control_url` leads to the agent listener, which asks for a node certificate the machine does not have yet; enroll at the public listener with `--enroll-url`. The reason never includes the enrollment code (`node/agent/enrollfailure.go`).

Before anything reaches control, `fvpn-agent enroll`, `run`, `step` and `status` say in one line what stops them and name the file. An enrollment code that cannot be read names its file, or standard input, and says whether there is no file there, this user may not read it, it is empty or it holds more than one line; nothing was sent to control. A configuration the agent cannot use names `agent.json` and what is wrong: there is no file, it is not valid JSON (with the byte where it stops), a setting holds the wrong kind of value or is one the agent does not know, a required setting is not set, or a value is refused. A missing `host_reserve_bps` keeps its fixed line and exit `64`. A start failure names the boot id file, the node trust bundle, the agent database (including one written by a newer agent release), the server CA, `control_url`, or a running program that is not the release `current` and the updater's journal name as current; `fvpn-updater status -text` says which release the journal records. When enrollment succeeds but the enrollment code file cannot be overwritten and removed, `enroll` exits 1 and says to delete it. None of these lines includes the enrollment code or a library's error text (`node/agent/cmd/fvpn-agent/words.go`).

## What install changes (§6.3)

`install` records each host change in `/var/lib/vpn-node/install/journal.json` before it makes the change. The record stores the action and the previous value. On failure it restores only that scope.

Order:

1. Identify Ubuntu 24.04 and amd64 or arm64.
2. Require `nft`, `tc`, `conntrack`, `ip`, and `systemctl`. Probe WireGuard with `ip link add fvwprobe type wireguard` and delete that link. The kernel minimum is 待實測; the probe does not invent one and does not load a module.
3. Require systemd as PID 1 (`/run/systemd/system` or `/proc/1/comm`).
4. Verify the signed manifest, the per-artifact SHA-256, and `release_id` through `packaging/release`.
5. If `netbird` is absent, install `netbird=0.82.0` from `https://pkgs.netbird.io/debian` (`stable`, signed by that repository's public key) and record the package. If a different version is already installed, refuse with `NETBIRD_VERSION`. The upstream `install.sh` is not run.
6. Take `/var/lib/vpn-node/update.lock` (LOCK_EX|LOCK_NB). A held lock exits 3 `busy` and changes nothing further (§13.5).
7. Create the directories below, extract the archive to `/opt/vpn-node/releases/<release_id>`, point `current` at `releases/<release_id>`, install the units, and write config.
8. Create `inet fvpn_install` with exactly one empty regular chain `owner` (comment `managed-by=fvpn-node-install`, no hook). The agent/watchdog alone render `inet fvpn`, including its fail-closed baseline (AT13). Create an empty netns named `fvpn`. Create dummy links `fvmb0` and `fvup0` only when those names are absent. No addresses and no routes are added.
9. Run `fvpn-agent enroll` when `/var/lib/vpn-node/identity/node.json` is absent.
10. Enable IPv4 forwarding last, as §6.3 asks: write `/etc/sysctl.d/60-fvpn-node.conf` (`net.ipv4.ip_forward = 1`) for later boots and set `/proc/sys/net/ipv4/ip_forward` to `1` now (`packaging/installer/forwarding.go:25`). Both changes are journaled first, so a failure before the units start restores the previous file and value. A value other than `0` or `1` stops the install. What crosses the node is still decided by the agent's `inet fvpn` forward rules and its fail-closed baseline.
11. Release the lock, then start units in this order: `fvpn-updater-recover`, `fvpn-watchdog`, `fvpn-agent`, `fvpn-netbird`, `fvpn-node-netbird-up`, `fvpn-updater.timer`.
12. Probe the installed release's `fvpn-updater seed --help` and record its exit code and stderr. When available, run `seed --config /etc/vpn-node/updater.json --manifest <retained envelope> --tree <current release tree>`; the updater re-verifies the baseline and records the verified current baseline itself; seed alone does not advance last-good or prove health.

When steps 1 to 3 or the NetBird step stop the install, the last line says what this host is missing and how to get it: every host program that is not installed, with the Ubuntu packages that provide them (`nft` is in `nftables`, `tc` and `ip` are in `iproute2`); why the WireGuard probe failed; that systemd is not process 1; how this host differs from Ubuntu 24.04 on amd64 or arm64; or which NetBird step failed. `ip`, `curl`, `gpg` and `apt-get` print their own reason just above that line. A `netbird` that is already installed at another version is never replaced: put `netbird=0.82.0` in its place or use a host without it.

`host_reserve_bps` is required and has no default (待實測, §8). `--snat` is a non-loopback IPv4 address. Member and uplink names must match `^fv[a-z0-9_-]{1,13}$` and must differ. Defaults are `fvmb0` and `fvup0`.

`--desired-trust` is the node trust store for desired state. When it is omitted,
the installer copies `--trust-bundle` byte for byte to
`/etc/vpn-node/desired-trust.json`. Every `install` checks the selected input
before identifying the host or running any host command: it must be readable,
parse as a node trust store, and contain a non-revoked `desired-state` key valid
at the installer clock in `[not_before, not_after)`. A refusal exits 64 before
any host change and names the selected flag, including on reruns. Verification
remains restricted by key purpose; lease and recovery keys in the bundle cannot
authorize desired state.

The empty netns `fvpn` is a name reservation. `node/enforce` programs table `inet fvpn` in the host network namespace, so the data-plane interfaces stay there.

### Node trust files

These are the installer-generated paths. If configuration has been customized,
follow `trust_bundle` in `agent.json` and `release_trust` / `desired_trust` in
`updater.json` to the actual files. All three use the node trust store format
accepted by `envelope.ParseNodeTrustStoreJSON`. Keys have separate purposes;
loading a release-only store does not authorize a desired-state signature.

| Installed file | Installer input | Reader and when read | Required key purposes for that reader | Failed verification |
|---|---|---|---|---|
| `/etc/vpn-node/trust.json` | `--trust-bundle` | `fvpn-agent`, once when its engine starts (`trust_bundle`). The usage store receives the same in-memory trust. | `desired-state` for desired state/policy, `lease` for serving leases, `recovery` for usage checkpoints. | The agent rejects invalid desired state or leases; previously accepted authorization can remain in force until its validity checks fail. Without valid authorization, member forwarding stays off. An invalid recovery checkpoint is rejected without adopting it. |
| `/etc/vpn-node/release-trust.json` | `--trust` | `fvpn-updater`, when each invocation builds its engine (`release_trust`). | `release` for release manifests, including seed and rollback verification. | The release fails verification (`KeyUntrusted` or `SignatureInvalid` for key/signature failures) and cannot be accepted as a verified candidate or rollback target. |
| `/etc/vpn-node/desired-trust.json` | `--desired-trust`; if omitted, a byte-for-byte copy of `--trust-bundle`. Every `install` checks readability, node trust store parsing and a non-revoked `desired-state` key valid at its clock in `[not_before, not_after)`; failure exits 64 before any host command or change. | `fvpn-updater`, when each invocation builds its engine (`desired_trust`); the loaded store verifies each desired-state read. | `desired-state`, including the central key signing the desired-state envelope. | `WorkFromEnvelope` returns permanent `KeyUntrusted` or `SignatureInvalid`; `GuardSource` calls `Gate.Block` to block member forwarding. A verified state with no update job (`ErrNoWork`) does not trigger this block. |

Replacing a file is not proof that its reader adopted it. The agent does not
reload trust on SIGHUP: that signal reloads resolver credentials only. Restart
`fvpn-agent.service` after replacing its trust file. The updater is a oneshot
started by `fvpn-updater.timer`; its next invocation reads both configured trust
files. For prompt adoption, let an active invocation finish, then start
`fvpn-updater.service` again. Restarting the timer is unnecessary, and replacing
a file does not change the trust held by an already running updater.

After a central change, export fresh trust with `fvpn-vault export-trust`,
authenticate its delivery, and replace the following node files with that
export, preserving the old public records, capped validity windows and
revocations included in it:

| Central change | Node files to replace | Process action |
|---|---|---|
| Rotate or revoke `desired-state` | `trust.json` and `desired-trust.json` | Restart the agent; run a fresh updater invocation. Both readers need the change. |
| Rotate or revoke `lease` | `trust.json` | Restart the agent. |
| Rotate or revoke `recovery` | `trust.json` | Restart the agent, which also rebuilds its usage store. |
| Apply a release trust update (including release-root addition, retirement or revocation) | `release-trust.json` | Run a fresh updater invocation. Nodes consume the exported store, not the signed release trust update envelope. |
| Rotate or revoke `ledger-epoch` | None | No node process action; this purpose is central-only and excluded from node exports. |

Replace each complete file atomically. There is no required order between the
separate files, but a desired-state rollout is incomplete until both readers
have adopted the export. An updater still holding old desired trust can block
when the restarted agent writes desired state signed by the new key.
Central rotation selects the new signer immediately;
old-key overlap does not make a node trust the new key. Revocations likewise
take effect at a reader only after it adopts the changed store. Confirm actual
verification on the node before continuing the [central rotation runbook](../pki/rotation.md).
A successful signature check alone does not authorize forwarding or clear all
updater blocks. An installer `upgrade` does not refresh these trust files, and
an `already_current` install rerun is not a trust rollout mechanism.

Nodes installed by an earlier installer without `--desired-trust` still have a
copy of `--trust` in `desired-trust.json`. An `upgrade` or `already_current`
install rerun does not rewrite their trust files, even when the new input check
passes. To repair such
a node, authenticate a fresh central `fvpn-vault export-trust` export containing
the desired-state key, atomically replace `desired-trust.json` with it, and
start a fresh updater invocation after any active invocation finishes, as for
desired-state rotation above. If the agent's `trust.json` also needs the new
export, replace it and restart the agent too.

### Authenticated updater reporting (F10-02, §13.6, §13.10.3)

`--control-url` and `--server-ca` are required operator-provisioned inputs.
The URL must be an HTTPS origin, for example `https://control.example.com:443`
(an optional trailing `/` is normalized). Credentials, path prefixes, queries,
fragments, invalid ports, metadata and forbidden literal addresses are refused.
The CA must be a readable PEM certificate bundle. Enrollment authenticates that
server with this CA before the installer writes the node's updater config.
No production hostname or separate reporting host is invented.

`--enroll-url` is optional. Control serves enrollment on its public listener
and every later agent route on the agent mTLS listener, and each listener
refuses the other's routes. Give the agent listener as `--control-url` and the
public listener as `--enroll-url`, for example
`--enroll-url https://control.example.com:8443 --control-url https://control.example.com:9443`.
The enroll URL follows the same origin rules, and a refused value exits 64
before host changes. When it differs from the control URL, the installer runs
`fvpn-agent enroll` with a copy of `agent.json` whose `control_url` is the
enroll origin (`packaging/installer/enroll.go:30`). The copy holds no secret,
sits in a new private temporary directory and is removed when enrollment
returns. `agent.json` and `updater.json` keep the control URL. The server CA
must authenticate both listeners. Without `--enroll-url`, enrollment uses
`agent.json` as before.

The installer records the enroll origin as `enroll_url` in
`/etc/vpn-node/firstboot.json`, so `reenroll` and first boot enroll at the same
place. A rerun records the `--enroll-url` it is given and clears the record
when the flag is absent, so pass the same value on every rerun. A damaged
`firstboot.json` stops `reenroll` and first boot before they change anything.

The generated `/etc/vpn-node/updater.json` contains:

| Field | Authenticated/configured source |
|---|---|
| `result_url` | Validated control origin plus the contract route `/api/v1/agent/update-results` (`POST`). |
| `mtls_ca` | `/etc/vpn-node/ca.pem`, copied from `--server-ca`, the same server trust as the agent. |
| `mtls_cert`, `mtls_key` | Enrolled node files `/var/lib/vpn-node/identity/cert.pem` and `key.pem`; the key stays on the node. |
| `allowed_artifact_origins` | Exactly the supplied control origin, including its port. The updater uses this existing field for both result delivery and artifacts. It permits private/CGNAT addresses only at this origin; it is not a subnet wildcard. |
| `allow_loopback` | False by default. `install --allow-loopback` is **TEST ONLY** for an isolated HTTPS lab control. This flag, `--fault-after` and `FVPN_INSTALL_SERVICE_MANAGER=file` require the disposable installer image with `container=docker` and `FVPN_INSTALL_LAB=1`. Never mount production state or keys into this lab. |

The enrollment response's `identity/ca.pem` is the **node certificate issuer**;
it need not be the HTTPS server issuer and is not used as the result sink's
server trust. Re-enrollment changes the client identity while preserving the
reporting origin and server CA. Updater URL/dial checks and TLS hostname checks
remain in force, including DNS-resolved-address checks and URL checks on redirects.
Only the control origin is provisioned here: artifact mirrors needing other
private origins require explicit operator configuration of the existing updater
allowlist; the installer does not discover them from arbitrary URLs.

Missing/invalid origin or CA input exits 64 before host changes. The installer
never emits an empty result endpoint or chooses local-only reporting. A missing
CA file at runtime prevents updater engine construction; the wrong CA fails TLS
delivery and retains the durable result for retry. Local apply/seed success is
not central acceptance. `fvpn-updater flush --config /etc/vpn-node/updater.json`
sends pending results using the rendered configuration; only the received ACK
records central acceptance. No endpoint/CA editing step is required.

A same-release install rerun repairs pre-F10-02 reporting fields and server CA
under the install journal/shared lock, including the `already_current` path.
It restores the reporting allowlist to the supplied control origin and preserves
unrelated updater fields, node identity, boot-fallback absence, usage and updater
journal. Reapply any deliberately configured private artifact-mirror origins
when reprovisioning with `install`. A second identical rerun leaves these public
configuration files unchanged. [Follow-up 7](install-followup7-2026-10-31.md)
records the actual generated-config mTLS delivery test and external acceptance.

With `allow_loopback` enabled, `fvpn-updater` prints this line once on standard error when `run`, `recover`, `flush`, `apply` or `seed` loads the configuration. The `status` command prints no notice.

`TEST ONLY. allow_loopback requires a separate lab journal, release tree and trust directory.`

### Re-run (§6.3, AT07)

A second `install` of the same `release_id` and the same manifest digest, with matching units, directory modes, and `agent.json`, prints `already_current` and exits 0. It does not restart units or change identity or `usage.db`. It reconciles the hookless installer marker and removes the legacy empty `inet fvpn owner` chain, then repeats the baseline probe/seed; the updater must treat the same verified baseline as idempotent and refuse a journal with different content.

The same `release_id` with a different manifest digest is `IMMUTABLE` (exit 1). An equal or lower `release_sequence` with a different id is `DOWNGRADE` (exit 1). A higher sequence replaces binaries and units, moves `current`, and does not enroll again. A same-release run that finds a missing unit or a drifted directory mode prints `repaired`, restores those files and modes, and leaves identity bytes in place. Forwarding that reads `0`, or a missing or changed `60-fvpn-node.conf`, also prints `repaired`: the rerun rewrites the file and turns forwarding back on.

`--dns-config <file>` gives install the agent's `dns` object ([node DNS configuration](README.md#config-example)). The file must be a regular file of at most 64 KiB holding one JSON `dns` object, decoded strictly (`packaging/installer/agentdns.go:54`). Before any host change, install loads the rendered `agent.json` with the agent's own loader. A file the agent would refuse, such as an unknown field, a target that is not host-local, or a resolver without credentials, stops the run with exit 64 and leaves the host and `agent.json` as they were. A same-release rerun whose `--dns-config` changes the object prints `repaired`: it stops `fvpn-agent.service`, writes the new `agent.json` and starts the agent again. The same file again prints `already_current` and restarts nothing.

Without `--dns-config`, every rerun, including a newer release, carries the installed `dns` object into the `agent.json` it renders (`packaging/installer/agentdns.go:21`). A `dns` object added to `/etc/vpn-node/agent.json` by hand is kept the same way. The fast path compares the decoded configuration, so a hand edit that only adds `dns` or changes formatting still reports `already_current` and leaves the file untouched. A carried `dns` object the agent would refuse stops the rerun with exit 1 before any host change and leaves `agent.json` as it was. Fix or remove the object and run install again. A hand edit to `dns` needs an agent restart; a rerun that takes the fast path does not restart the agent.

### Ownership marker migration (D-116)

`inet fvpn` belongs to `node/enforce`; its exact chain set is `forward`, `input`, `output`, and `postrouting`. The installer adds no objects there. The separate `inet fvpn_install` table contains only the empty, hookless `owner` chain. A regular chain outside `inet fvpn` does not intercept packets and is tolerated by the strict foreign-chain verifier.

`install`, including `already_current`, and `upgrade` create the marker if absent and migrate follow-up 3 installations under the shared update lock. Migration deletes only the empty regular `inet fvpn owner` chain with the exact installer comment. An unexpected hook, comment, rule, or extra object in the marker table is refused with `NFT_MARKER`; the installer does not flush or repair unfamiliar objects. Subsequent runs keep the same single marker and leave all rendered rules intact. Migration is forward-only: rollback never recreates the incompatible fifth chain. Old journal records naming `inet fvpn` no longer authorize deleting that table.

The marker is runtime ownership evidence, not a forwarding gate. Reboot clears kernel nft state; `check` reports an absent marker without classifying that alone as drift, and the next install/rerun or upgrade recreates it. The agent/watchdog recreate their own baseline independently. See [follow-up 4 implementation evidence](install-followup4-2026-10-31.md).

**ENR-05 serving evidence is now available:** [devstack 18, run `09cb1198`](../e2e/runs/2026-10-31/followup18/README.md) proves installer-driven migration of the exact follow-up 3 marker, strict serving verification, native member traffic, held nonzero usage and service restoration on the D-116 installer node. Sequence 2 / ACK 1 retains one event with 1,376 upload / 1,001 download bytes across the wrapper; ledger hashes and raw CLI snapshots match. Services, fresh serving heartbeat and TCP/UDP traffic return; releasing the hold reaches sequence/ACK 3. The campaign is **13 pass / 0 blocked / 1 fail**, exit 1: its serving-node upgrade handshake failed on source `84b6a342`, before #307/#310. These scoped passes do not turn that upgrade into a success. [Follow-up 6](install-followup6-2026-10-31.md) records the evidence boundaries and devstack 19 hand-off.

## check

`check` is read-only. It does not take the lock. `--json` prints one JSON object; without it, the same fields are text. Exit 0 is `healthy`. Exit 2 is `drifted`, with a single line and no stack trace.

Without `--json`, each drift on the `drifts:` line is followed by an indented line that says in words what it means. For a missing directory, a changed directory mode, changed unit files, the IPv4 forwarding drift and an old ownership marker, that line says that running the same install command again, with the installed release and the same flags, repairs it. It says so only while the release `check` expects is the one install recorded; once the updater has moved the node to another release, it points to `fvpn-updater status` instead. A service that is not running points to its `journalctl -u` log, and a failed update or a recovery-required journal points to `fvpn-updater status`. An `updater_journal` drift says why `check` could not read which release the updater serves: the journal is missing after the updater took its baseline, `fvpn-updater status` stopped, did not print JSON or named a current release that is not a release ID, or the journal records no current release. The `not_installed`, `current` and `pending_release` reasons say whether the install record, the current release link or the upgrade hand-off is missing, could not be read and why, or is not JSON, and for the link, where it leads instead. A `units` reason names the unit files that are missing, changed or unreadable in `/etc/systemd/system`, and a copy in the release that `check` could not read. A `directory` reason says whether the directory is missing, something else is at its path, or a file stands above it; an `identity` reason says when `check` could not look for `node.json`; an `ip_forward` reason says whether the running value is off or could not be read and whether the drop-in in `/etc/sysctl.d` is missing, changed or unreadable; and a `netbird` reason says whether no `netbird` command was found or `netbird version` failed or printed nothing. `--json` keeps the drift codes alone (`packaging/installer/checkwords.go`).

It reports OS and arch, the current `release_id` and its manifest digest when available, unit states, directory modes, the lock holder when the recorded pid is alive, whether identity exists and which incarnation `node.json` carries, whether `usage.db` exists (never its contents), the NetBird client version and whether `netbird status` contains `Management: Connected`, the pending record (including `manifest_path` and `request_id`), the recorded baseline result and probe exit code/stderr, the marker table name/presence and legacy-owner presence (`installer_marker`), and the drift list. A legacy or malformed marker is drift. The baseline result records the last installer attempt, not a fresh journal health check.

`installed.json` is the install-time record, exposed as `install_record`. When a journal exists, `check` invokes the installed updater's read-only `status --journal` snapshot and uses `current_release_id` to check the live symlink and unit templates (`release_source: updater_journal`). A successful updater switch does not rewrite installation history or cause a false `current` mismatch. `manifest_sha256` is omitted when status cannot supply the current digest; the old digest remains only in `install_record`. Missing or unreadable seeded journals, invalid current IDs, a recovery-required latch, and an actual pointer mismatch remain drift. A pre-seed legacy install falls back to `installed.json`. A check during an update may observe temporary drift; retry after the updater's terminal result.

`check` exposes the terminal `updater.state` and `recovery_required` in JSON and text. A sealed failed attempt can leave the current installation consistent, so layout `healthy` alone does not mean the update succeeded. Read `fvpn-updater status` for the terminal state/stage and health; `apply` stderr includes the failed outcome and error code. `fvpn-updater status -text` says the same snapshot in words.

IPv4 forwarding that reads `0`, or a missing or changed `/etc/sysctl.d/60-fvpn-node.conf`, is the drift `ip_forward`. A management disconnect is reported and is not, by itself, drift. The updater oneshot is inactive between timer fires; `failed` is drift. `fvpn-node-firstboot` is not required to be active after enrollment.

`check` does not open `agent.db`. To see what the agent itself has recorded, run `/opt/vpn-node/current/fvpn-agent status -config /etc/vpn-node/agent.json`. It prints one labeled line per subject, in words: whether the node has enrolled (its node and install IDs) or an enrollment request still waits for control, the certificate serial and expiry, whether control revoked the node or its clone check froze the identity, the desired-state generation the agent holds and the one it last applied, the serving lease, what the newest observation report found (member forwarding on or off, why it is off, and which checks failed or did not run), and how many reports wait for control or were refused as conflicting. A recorded time already behind the host clock is marked as passed; the agent itself judges deadlines by its time anchor. The command opens the database read-only and never writes, migrates or creates it. While the agent runs, it reads the agent's last commit through the WAL; after a clean stop it creates no `-wal` or `-shm` file, so it also works on a full disk (§17.1). It exits 0, with one `database:` line saying the node has not enrolled, when there is no `agent.db`; 2 for a usage error; 64 when `host_reserve_bps` is missing; and 1 when the database cannot be read (`node/agent/cmd/fvpn-agent/status.go`).

## upgrade

`upgrade` verifies the signed release and compares its sequence with the installed release under the shared lock, before extraction or staging. A lower sequence, or an equal sequence with a different release ID, returns `DOWNGRADE` / exit 1 without changing the release trees, staging files, pending record or marker. The same release ID with a different manifest returns `IMMUTABLE`. After an updater switch, the active release sequence comes from its digest-checked journal envelope; `installed.json` remains install history. Unreadable current-release evidence is refused.

For an eligible release, `upgrade` stages the archive and extracted tree, and writes `/var/lib/vpn-node/update-staging/pending-release.json` (mode 0600). The existing fields remain: `release_id`, `manifest_sha256`, `artifact_path`, `tree_path`, `updater_command`. It adds `manifest_path`, pointing to the verified signed envelope retained as `<release_id>.manifest.json` beside the archive, and `request_id`, a fresh UUID for every invocation (D-080, D-089).

The installer does not move `current`. It releases the shared lock and starts `fvpn-updater.service`. The updater consumes the record on its next `run`, or explicitly with:

```sh
/opt/vpn-node/current/fvpn-updater apply --config /etc/vpn-node/updater.json \
  --pending /var/lib/vpn-node/update-staging/pending-release.json
/opt/vpn-node/current/fvpn-updater status --config /etc/vpn-node/updater.json
```

The updater re-verifies the envelope and its private snapshot of the archive, extracts the candidate itself, then uses its journaled verify/switch/restart/health/rollback path (§13.4–§13.7). `tree_path` and `updater_command` are informational, never authoritative inputs to installation. Replaying identical record bytes is idempotent. Running `upgrade` again writes a fresh `request_id`, but D-110 binds the updater job to the release, manifest digest and incarnation. Identical record replay keeps the same terminal job and sealed result; changed record bytes for that identity are refused. A different request ID alone does not create new work. A missing desired-state file is no work and exits 0; an installer job alone never authorizes member forwarding.

`staged` describes the installer hand-off, not completion. Inspect `fvpn-updater status` for the installer-sourced job and outcome; the automatic service run may already have consumed the pending file when `upgrade` returns. A held lock exits 3 `busy` before staging.

The merged updater supports `seed`. Install and reenroll invoke the installed binary with the retained signed envelope and resolved current tree. `install/baseline.json` records the command exit and stderr; `fvpn-updater status` independently exposes `seeded_baseline`. Seeding authenticates the archive and compares the entire live tree; it does not claim dataplane health or authorize forwarding. A seed refusal returns `baseline_failed` after the installation has completed: it does not roll back the installed tree or rewrite existing updater evidence. `check` reports the failed baseline and any live/journal mismatch. Use journaled `upgrade` for an established baseline.

Initial and same-release installs retain the verified archive before seed; see the updater's [Offline installation paragraph](../updates/node-updater.md#installer-hand-off-d-080-d-089-d-110) for retention, offline seed scope and missing/invalid-cache recovery. Cost: the compressed size of each distinct retained archive, plus a temporary copy while staging or repairing it; the updater also needs scratch space for its own archive snapshot and reference extraction. Keep the archive while offline reseeding is required.

Installer-sourced results are supported centrally. Local `status` does not prove central acceptance. The real agent writes `state/meter.checkpoint` after verified withdrawal and durable finalization for the updater's exact latch UUID, echoed as `barrier_id` (D-125). The updater requires byte equality with its persisted block identity within the original boot/deadline before stopping services and switching releases; a legacy or unrelated checkpoint cannot authorize a switch. Final candidate health requires signed desired-state/lease responses, the candidate's challenge-bound attestation and reachable probe targets. A missing checkpoint or failed health check remains a failure; never manufacture either result.

[Follow-up 5](install-followup5-2026-10-31.md) passed the full privileged suite, including the real checkpoint, journaled switch and all five candidate health checks. Its isolated unpublished-node fixture uses signed fake control, a real TCP listener and TEST ONLY NetBird management/relay status. It does not establish native member traffic, central result acceptance or physical arm64 execution. Stopping the listener independently proves that real candidate health fails closed.

[Follow-up 6](install-followup6-2026-10-31.md) consumes #307/#310/#320/#323 with the real agent and FileMeter, verifies the successful receipt's post-block accounting, and exercises post-switch revoke/re-enrollment and seed across caller umasks. Both local follow-ups remain installer-side evidence. Devstack 19 must separately prove the upgrade starting from a genuinely serving node on the combined source.

<a id="temporary-updater-contract-retire-after-follow-up-15--agent-core-follow-up-24"></a>

### Updater extraction and terminal results

Extraction modes are independent of the caller's umask (F9-02): the release root and nested directories are explicitly 0755; regular files retain the archive permission bits, with zero defaulting to 0644. Installer extraction and updater seed use the same extractor. Standalone seed no longer needs a matching umask. Seed still refuses permission drift. On a mismatch, preserve signed-reference and resolved-current file/mode inventories before any remediation; a successful seed must not be manufactured by repairing the tree during verification.

Devstack 18's candidate run `8a1124a1` passed the switch/health stage but failed subsequent reenrollment with `HASH_MISMATCH`. [Updater 17's diagnosis](../updates/node-updater.md#post-upgrade-seed-diagnosis--2026-10-31) reproduces the divergence only with the historical pre-#307 extractor. `baseline.go` resolves the current release and delegates the full tree check; the previous release, current symlink and state sidecars are outside the hashed subtree. No additional installer product fix is established. The old run remains failure evidence; the fresh follow-up 6 test consumes explicit-mode extraction without tree repair or a weaker hash check.

Initial `apply` and replay of an already sealed nondestructive final-sample failure exit 1 and print `outcome=failed` with the stored error code; `recover` of that blocked failure exits 2. Destructive recovery-required failures retain exit 2. Exit 2 is the forwarding-blocked sentinel (`ErrMembersBlocked`), not candidate success. Replay does not change the job or sealed receipt. A verified rollback has the distinct `rolled_back` outcome; it is not a successful candidate update.

Both packaged updater oneshots accept exits 0 and 2 as systemd success (`SuccessExitStatus=0 2`); exit 1 fails the unit. The timer invokes the same updater service. Service-start acceptance therefore does not prove update success or permit forwarding. Inspect terminal journal state and health after the service finishes; `check` also treats a failed updater unit or recovery-required state as drift. The [merged updater contract](../updates/node-updater.md) defines these outcomes; [follow-up 4](install-followup4-2026-10-31.md) preserves the prior failures as history.

## remove

`remove` stops and disables the units, deletes the unit files, removes the exact hookless `inet fvpn_install` marker after read-back validation, and deletes the netns and dummy links listed in `/var/lib/vpn-node/install/owned.json`. Both remove and purge leave `inet fvpn` to the agent; neither deletes its table or chains. Legacy `created_table` ownership records do not authorize deleting the agent's table. Unexpected contents in `fvpn_install` cause refusal instead of deletion. It stops the units one at a time; when a unit is still running after `systemctl stop`, or its unit file cannot be deleted, `remove` stops there and names that unit and the ones it did not reach, so it never removes the network objects or, with `--purge`, the identity while a service still runs. When `systemctl disable` fails for a unit whose unit file is still there, `remove` stops there too and keeps that unit file, so a second run can disable it; a unit whose file an earlier run already deleted has nothing left to disable. When `systemctl daemon-reload` fails after the unit files are deleted, `remove` goes on and its message says that systemd could not reload its unit list and may still list the removed units until `systemctl daemon-reload` succeeds.

`remove` deletes `/etc/sysctl.d/60-fvpn-node.conf` only when the installer created it and the file still holds the installer's text, and sets IPv4 forwarding back to `0` only when the installer was the one that turned it on (`created_sysctl_file` and `enabled_ip_forward` in `owned.json`). A host that already forwarded before install keeps forwarding.

Without `--purge`, identity, `usage.db`, and `/var/lib/vpn-node/update-journal` stay. The message says they were kept. `--purge` deletes those trees and says `purge:`. Retired identity under `identity.retired/` is removed only with `--purge`.

## reenroll (§6.2, AT07)

```sh
fvpn-node-install reenroll --json --token-file /run/fvpn-token
```

Use a token for the same node record with `reenroll`. With a token for another node record, the agent refuses the retained usage store and never writes `setup.key`. After 60 seconds `fvpn-node-netbird-up.service` times out waiting for the file and `reenroll` fails, naming that unit. To move the host to another node record, use `remove --purge` and then `install`.

`--token-file` is required. Enrollment goes to the `enroll_url` that install
recorded, or to `agent.json`'s control URL when none is recorded.
`--enroll-url <https-origin>` overrides it; it is checked before anything moves,
and after a successful enrollment it replaces the recorded value. The command stops the units, moves the identity files (including `setup.key` and `setup.meta`), the NetBird state and the agent store (`agent.db`, its WAL and SHM, and `desired-state.json`) to `/var/lib/vpn-node/identity.retired/<utc>/`, sets that directory to mode 0700, and does not delete it. `fvpn-agent enroll` is a no-op while `agent.db` still records an identity, so those files have to move with the certificate. `usage.db` is not moved.

Before it stops a unit, `reenroll` checks the enrollment address the same way as `install`, trusting the installed `/etc/vpn-node/ca.pem`. When the connection cannot be opened, it exits 5 with `DEPENDENCY_UNAVAILABLE`, names the address and where it came from (`--enroll-url`, the recorded `enroll_url` or `agent.json`'s `control_url`), says why in the same words, and says that the node keeps serving with its current identity. When `agent.json` names no control URL, enrollment itself reports that.

It then enrolls with the new token, shreds the token file, refreshes `updater.json` with the enrolled node ID and new incarnation, starts the units again, and probes/seeds the current release baseline through its own updater binary.

When reenroll stops, its last line says why and what is left. A node with no `node.json` is refused before anything stops, and the line names that path. A held lock exits 3 `busy` and names the lock file. A damaged `firstboot.json` is named before anything changes. When a unit is still running after its stop, reenroll stops there, names the unit and its state, and does not move the identity, so the node keeps its old identity. A move into `identity.retired/<utc>/` that fails names the file or folder it could not move, create or read, says whether permission was denied, the disk was full or the folder is on another file system, and says what was put back. A failed enrollment puts the old identity back, keeps the token file and says so; `fvpn-agent enroll` prints its own reason on the line above, and the installer names its exit status. The units stay stopped until a later reenroll succeeds or an operator starts them.

After re-enrollment on the same node (§10.6), the agent retries `ErrIdentity` under the node lock with `RetirePreviousAt`. The new incarnation adopts `usage.db` and retires the previous stream inside that file. The [usage uploader](usage-upload.md#re-enrollment-hand-off-d-105) can send pending events with the current certificate, preserving their original bytes and `origin_incarnation_id`. Compare the retained events after startup, since the file itself changes.

A different `node_id` still returns `ErrIdentity` on retry. The agent logs `usage store`, cannot start the meter and returns from each step before requesting bootstrap. Forwarding stays off. The enrollment command saves the identity. Only the running agent can fetch the bootstrap credential and write `setup.key`.

Central rejects the old certificate (ENR-02, §6.2). Follow-up 6 tests that rejection against fake control; the real central path remains attributed to [devstack 18's reenrollment evidence](../e2e/runs/2026-10-31/followup18/09cb1198-435f-4609-9d0b-d53e6c1ed441/installer-reenroll.md).

## image-prepare (§6.3, ENR03)

`image-prepare` refuses while `node.json` or `key.pem` exists unless `--i-am-building-an-image` is set (`identity_present`, exit 1). With the flag it deletes generated secrets: agent key, certificate, CSR, CA, setup key, and `node.json`; `agent.db` and `desired-state.json`; `usage.db` and its WAL; NetBird state under `/var/lib/netbird` and `/etc/netbird`; SSH host keys `ssh_host_*`. It truncates `/etc/machine-id` (and `/var/lib/dbus/machine-id` when that path is a regular file) so the id is regenerated on first boot. If a file cannot be deleted or emptied, `image-prepare` stops there instead of going on, so a clone never carries it. It does not delete binaries, unit files, retained signed artifacts or the updater seed evidence. The journal is preserved; image preparation does not reset updater transactions or claim a new baseline.

`image-prepare` first stops every unit; when one is still running after `systemctl stop`, it stops there before it deletes anything, because a running unit could write a key or state file again. Member units are disabled so a clone does not start `fvpn-node-netbird-up` before a setup key exists; when `systemctl disable` fails for one of them, `image-prepare` stops there and says that a clone would start that unit at its first boot before it enrolls. `fvpn-node-firstboot.service` stays enabled. It runs when `/var/lib/vpn-node/firstboot.token` exists and `node.json` does not. Place that token, mode 0600, before the first boot. The unit calls `fvpn-node-install firstboot`, which enrolls at the recorded `enroll_url` (or `agent.json`'s control URL when none is recorded), enables the member units, and starts them. `image-prepare` keeps the recorded `enroll_url`. The token is not stored in the image. Firstboot refreshes the updater identity while retaining the original verified baseline. Its systemd oneshot starts the member units synchronously after enrollment, so it has no `Before=fvpn-agent` ordering that could deadlock those start jobs. Clones must receive distinct enrollment credentials and obtain distinct incarnations; seed evidence is release evidence, not node identity.

When first boot stops, `journalctl -u fvpn-node-firstboot` shows the same kind of line. A failed enrollment keeps the token file, so the unit tries again at the next boot or when it is started again. A held lock exits 3 `busy` and names the lock file, and a damaged `firstboot.json` is named.

## version

`fvpn-node-install version`, `fvpn-agent version` and `fvpn-watchdog version` print one line naming the program and the build it was compiled from, read from the Go build information in the binary: the module version Go stamped from the source tree (a tag such as `v1.4.0`, a pseudo-version for an untagged commit, or `(devel)` when no version control information was available) and, when the build recorded it, the first twelve characters of the source commit, marked `modified` when the tree had uncommitted changes. For example `fvpn-agent v1.4.0 (commit 0123456789ab)`. The release a node runs is still `agent_release` in `agent.json`, which the node reports to control. `fvpn-node-install -h` prints its usage line.

## Directories

| Path | Mode | Role |
|---|---|---|
| `/etc/sysctl.d/60-fvpn-node.conf` | 0644 | IPv4 forwarding for later boots; deleted by `remove` when the installer created it |
| `/etc/vpn-node` | 0755 | `agent.json`, `updater.json`, CA, trust bundles, `installed.json`, `firstboot.json` (token path and `enroll_url`; no secret) |
| `/var/lib/vpn-node` | 0700 | durable node state |
| `/var/lib/vpn-node/identity` | 0700 | key, certificate, `node.json`, `setup.key` |
| `/var/lib/vpn-node/identity.retired/<utc>` | 0700 | previous identity after `reenroll` |
| `/var/lib/vpn-node/state` | 0700 | `agent.db`, `usage.db`, desired state |
| `/var/lib/vpn-node/update-journal` | 0700 | updater journal |
| `/var/lib/vpn-node/update-staging` | 0700 | staged archive, signed manifest envelopes and `pending-release.json` |
| `/var/lib/vpn-node/install` | 0700 | installer journal, `owned.json` and `baseline.json` |
| `/var/lib/vpn-node/firstboot.token` | 0600 | first-boot token; not part of the image |
| `/opt/vpn-node/releases/<release_id>` | 0755 | one extracted release |
| `/opt/vpn-node/current` | link | relative link `releases/<release_id>` |
| `/run/vpn-node` | 0755 | shared heartbeat/runtime directory; preserved until reboot |
| `/run/fvpn-netbird` | 0700 | NetBird daemon-owned socket directory |
| `/var/lib/vpn-node/update.lock` | 0600 | exclusive flock (§13.5) |

## Units

Templates are `deploy/node/systemd/`. They are ordered after `network-online.target`. Long-running units use `Restart=on-failure`, `RestartSec=2s`, `RestartMaxDelaySec=30s`, `RestartSteps=5`, and start-limit `120s` / burst 5 in the `[Unit]` section. Hardening is `NoNewPrivileges=yes`, `ProtectSystem=strict`, `ProtectHome=yes`, `PrivateTmp=yes`, `UMask=0077`.

The agent has `TimeoutStopSec=15s`: its cooperative shutdown budget is at most 10 s for the remaining Step plus 3 s for Close, with 2 s margin before systemd's forced-stop backstop. Binary replacement allows 20 s per installer `systemctl stop` call; it records and reports a failed or timed-out stop and aborts before changing binaries or units. In a joint stop, the watchdog stays up until the agent has stopped (`Before=fvpn-agent.service` gives reverse stop ordering); stopping the agent alone leaves the watchdog running. See the [dated stop-path audit and measurements](install-followup9-2026-11-01.md).

| Unit | Capabilities | Why |
|---|---|---|
| `fvpn-agent.service` | `CAP_NET_ADMIN`, `CAP_NET_RAW` (ambient too) | nftables, tc, ip, and raw sockets / conntrack. After NetBird and update recovery. Not `Requires=` on recovery. |
| `fvpn-watchdog.service` | `CAP_NET_ADMIN` only | nftables and tc baseline. No `PartOf`, `BindsTo`, or `Requires` on the agent (§17.1, "Agent 卡住或退出"). |
| `fvpn-updater.service` | none | Writes files and calls `systemctl`. `Type=oneshot`, `SuccessExitStatus=0 2`. Reads the kernel boot id. |
| `fvpn-updater.timer` | none | `OnBootSec=2min`, `OnUnitActiveSec=5min`. The interval is 待實測 (§13.6). |
| `fvpn-updater-recover.service` | none | `fvpn-updater recover` before member services. Exit 2 means members stay blocked and is success (§13.5). |
| `fvpn-netbird.service` | `CAP_NET_ADMIN`, `CAP_NET_RAW` | WireGuard device. `PrivateDevices=no` so `/dev/net/tun` stays visible. No setup key in the unit. |
| `fvpn-node-netbird-up.service` | `CAP_NET_ADMIN`, `CAP_NET_RAW` | `netbird up --setup-key-file` plus `--disable-firewall`. The key is a path, never an argument value. |
| `fvpn-node-firstboot.service` | none | One-shot enroll on a prepared image. |

The updater uses `/proc/sys/kernel/random/boot_id` first; optional `boot_id` in `updater.json` is only a fallback if the kernel value is unavailable or invalid. New installer configurations omit it. Neither updater unit rewrites configuration or grants write access to `/etc/vpn-node`. The obsolete `refresh-boot-id` subcommand was removed; `check` does not need it.

ENR-06: NetBird serves `unix:///run/fvpn-netbird/netbird.sock`, inside its own `RuntimeDirectory=fvpn-netbird` with mode 0700. The daemon working directory is its already writable `/var/lib/netbird`, so relative update-result cleanup does not target `/`. Only `fvpn-netbird.service` creates/removes that directory; a stop or restart removes the old socket and the next start creates it again. This grants write access to one daemon-owned directory instead of broadening `/run` access. Installer `netbird-up` and `check` pass `--daemon-addr`; the agent unit sets `NB_DAEMON_ADDR` for its live `netbird status --json` probe. Follow-up 4 confirmed that this #279 layout covers the exact F9-01 read-only socket failure in the privileged container suite; see the [dated confirmation](install-followup4-2026-10-31.md#f9-01-confirmation). Manual diagnostics use:

```sh
netbird status --daemon-addr unix:///run/fvpn-netbird/netbird.sock
```

Every consumer declaring `RuntimeDirectory=vpn-node` sets `RuntimeDirectoryPreserve=yes` and mode 0755. Each may create the shared directory if absent, but none removes it on stop/restart, including the updater's oneshots. This keeps the agent's writable mount and heartbeat path valid while the independent watchdog is running. Reboot clears `/run`; the first starting consumer recreates it. Do not run `systemctl clean` on these runtime directories while consumers are active. These lifecycle semantics come from [systemd.exec](https://www.freedesktop.org/software/systemd/man/latest/systemd.exec.html#RuntimeDirectoryPreserve=); the socket flag and environment override are provided by the [pinned NetBird CLI](https://github.com/netbirdio/netbird/blob/v0.82.0/client/cmd/root.go).

The generated updater start command uses a fixed shell command for the two service names. The updater adapter's appended release directory is an unused positional argument, not an additional systemd unit name. The journal owns the current-link switch.

The watchdog is a separate service. Stopping or crashing the agent does not stop the watchdog.

`fvpn-watchdog check -config /etc/vpn-node/agent.json` says what the watchdog would decide now and changes nothing. It takes no lock and reads only the agent heartbeat, this machine's monotonic clock and whether `table inet fvpn` exists. It prints a `heartbeat:` line (how long ago the agent wrote it, its generation, whether it serves members, whether it confirmed the fail-closed baseline and its policy deadline) and a `decision:` line (leave the rules as they are, or install the fail-closed baseline and why). `fvpn-watchdog once` does one pass and says in a sentence what it did: left the rules as they are, skipped the pass because another program holds the node lock, or installed the fail-closed baseline and why. Both exit `0` when they did their job, `1` when they could not, and `2` on a usage error. A configuration or boot id the watchdog cannot use, a lock it cannot take and a baseline write that failed each get a message that names the file or the step and what is wrong, without the underlying error text. `fvpn-watchdog run` logs a failed pass once as `watchdog pass failed` with its `step` and `kind` (`missing`, `permission_denied` or `failed`), and logs `watchdog pass recovered` when passes succeed again; it keeps trying on every pass either way.

## Exit codes

| Exit | Name | When |
|---|---|---|
| 0 | ok | `installed`, `already_current`, `repaired`, `healthy`, `staged` when the updater service start was accepted, `removed`, `reenrolled`, `prepared`, `enrolled` |
| 1 | failed | rollback, enrollment failure, `DOWNGRADE`, `IMMUTABLE`, `identity_present`, `updater_failed` |
| 2 | drifted | `check` found drift |
| 3 | busy | `/var/lib/vpn-node/update.lock` is held |
| 4 | platform | `UNSUPPORTED_PLATFORM` |
| 5 | dependency | `DEPENDENCY_UNAVAILABLE` or `NETBIRD_VERSION` |
| 64 | usage | flags, a token on argv, a token file that is not mode 0600 |

`upgrade` can print status `staged` and still exit 1 when `fvpn-updater run` fails. The JSON status is the staging result. The exit status reflects service-start acceptance, including the unit’s accepted exit 2; inspect the journal for the sealed apply result.

### What a refusal says

A refusal is one line on stderr, `<code>: <words>`, and the exit status above. It names the flag and, for a file, the path behind it, so the operator can fix the command without reading code.

- `install` names every required flag that is missing in one line, for example `usage: --server-ca and --snat are not set`. `--host-reserve-bps` has no default and must be greater than zero.
- `install`, `upgrade` and `verify-archive` name each of `--manifest`, `--artifact` and `--trust` that is missing. `upgrade` and `verify-archive` exit `1` for it.
- A refused `--control-url` or `--enroll-url` says what is wrong: not https, a user name or password, a path, query or fragment, a port outside 1 to 65535, a cloud metadata host, a loopback address without TEST ONLY `--allow-loopback`, or a link-local, multicast or unspecified address. It never repeats the URL, which could carry a password.
- `--netbird-management-url` must be an `https://` address with a host. `--datapath-member` and `--datapath-uplink` refusals name the flag and the name given, and say when the two are the same. `--snat` refusals say whether the value is not IPv4, loopback or unspecified.
- `--server-ca`, the token file, `--manifest`, `--trust` and `--artifact` refusals give the path, the flag and why: no such file, permission denied, a directory, a symlink, not a regular file, no PEM certificate, or the token file's mode. A token file prepared for first boot is named `(first boot)`. The token is never read into a message.
- A manifest refusal says whether no key in `--trust` trusts its signer now, its signature does not verify, it is not a signed release manifest, its `release_id` is not a UUID or a component version is not a pin. An archive refusal says whether the manifest lists no Ubuntu 24.04 archive for the host's architecture or the archive's size or SHA-256 differs from the manifest.
- With no `--token-file` and no terminal, `install` says that `--token-file` is not set and there is no terminal to type the enrollment token into.
- An `upgrade` refused as `DOWNGRADE` names both releases and their sequences and says whether the new sequence is lower or the same. `IMMUTABLE` names the release and both manifest SHA-256 digests. `installed_state` says which record could not be read or which records disagree (`installed.json`, the `current` link or the update journal) and that nothing was staged. When `fvpn-updater status` fails, the line gives the command to run to see why.
- An `upgrade` that cannot stage says which directory or file it could not create or write and why, for example a full disk or a read-only file system. One that stages but cannot start the updater says that the release is staged and that `fvpn-updater status` says what the updater did with it.
- When the release is already installed, `install` still brings the updater's reporting settings up to date. If it cannot read the updater settings or `--server-ca`, it names the file and why and says that it changed nothing. If a write fails, it names the file, for example one that is a symbolic link, and says whether the install journal put back every file it had changed. When `reenroll` or first boot has enrolled the new identity but cannot write it into the updater settings, it says so and that the node's services were not started; an updater configuration that does not load points to `fvpn-updater status -config` for the setting that is wrong.
- When a fresh `install` or a new release stops part way, the line names the step and the path, for example `cannot write /etc/vpn-node/ca.pem: the disk is full`, a symbolic link where a file goes, or a file where a directory goes, which install never replaces. A unit that cannot be stopped, enabled or started is named with what systemd said, on one line. The line ends with what happened to the run's changes: install undid them, or undoing them also failed and the install journal lists each change. A failed undo names the change it could not put back and why, for example `cannot put back the earlier /etc/vpn-node/agent.json: its copy ... could not be read`, or a change that rollback left alone because it is outside the installer's paths. A unit that does not start leaves the release installed, and install stops the services it had started; `journalctl -u <unit>` says why the unit did not start. A release archive that does not unpack says why, for example that the disk does not have room for the unpacked release or that the archive has no `fvpn-watchdog` program.
- When a run cannot read, undo or move aside the install journal of an earlier run that stopped part way, the line names the journal and why, and says whether that run's changes were undone first. When it cannot keep an enrollment token typed at the prompt in a private file, it names the folder, never the token. When a rerun of the installed release cannot record the enrollment address in the first-boot settings, or cannot put the updater's copy of the release archive or the release manifest in place, it names the file and why, for example that something else is already at that path. When `reenroll` cannot record the enrollment address, it also says that the agent has enrolled and that the node's services were not started.
- An `NFT_MARKER` refusal says what in the nftables ruleset is in the way, for example `chain owner in table inet fvpn_install has hook set`, a rule in that chain or another object in the marker table, and `check` gives the same reason under `installer_marker`. When an `nft` command itself stops, the line names the command. A forwarding refusal names `/proc/sys/net/ipv4/ip_forward` and says why it could not be read or what value it holds other than `0` or `1`, which the installer leaves alone. A `baseline_failed` refusal says whether the `seed --help` probe or `seed` itself stopped, with its exit status and the first line the updater printed, or that the current release link does not point into `/opt/vpn-node/releases`; the installed release stays in place.
- A unit step that fails says what systemd did: the `systemctl` command and how it ended, for example `systemctl start fvpn-agent.service stopped with exit status 1`, and for a unit that does not start, what systemd recorded and the last line the unit logged, for example `systemd says the unit's program exited with an error`. A unit that failed to start too many times in a row says that `systemctl reset-failed <unit>` lets it try again. A stop that does not finish in time says so, and `systemctl status <unit>` shows what systemd is still doing. When `reenroll` or first boot cannot start a unit, the line says that the node enrolled and names the units after it that were not started; when first boot cannot enable a unit, it says that first boot stopped before starting the services; when `image-prepare` cannot enable the first-boot unit, it says that a clone of the disk does not enroll at its first boot until that unit is enabled.
- When `image-prepare` cannot delete a generated file (an identity or state file, the usage store, NetBird state or an SSH host key), empty a machine ID file or write the first-boot settings, it names the file and why, and says the disk is not ready to clone until `image-prepare --i-am-building-an-image` runs again and finishes. When first boot cannot read or write the machine ID, it says that it stopped before enrolling and kept the token file, so it tries again at the next boot. When `remove` cannot delete the installer's marker table, it says that it did not undo the network namespace, dummy links or IPv4 forwarding the installer set up (or purge, with `--purge`) and to run the same command again; when `--purge` cannot delete a path, it names the path and says that the paths after it were left. When a unit is still running after its stop, in `remove`, `reenroll` or `image-prepare`, the line names the unit, its state and how the stop ended; when either cannot disable a unit, it says how `systemctl disable` ended and what it kept.

## Host-safety checks (§6.3)

These sentences are what a test or an operator can check.

- The installer never runs `nft flush ruleset`.
- It creates only the hookless `inet fvpn_install` marker. Its sole mutation inside `inet fvpn` is deleting the exact empty legacy installer `owner` chain during migration; remove, purge and rollback preserve that table.
- It never deletes an nft table it did not create. A foreign table survives install, rollback, and remove.
- It never adds or replaces the host default route.
- It never writes `/etc/resolv.conf` and never restarts systemd-resolved.
- Rollback removes directories and files this attempt created, and restores files it replaced, and leaves every other path alone. `/var/lib/vpn-node` and `/var/lib/vpn-node/install/` stay so the journal remains. A directory the attempt created outside the installer's own paths, such as a missing `/usr/share/keyrings` or `/etc/apt/sources.list.d`, also stays.
- A WireGuard probe link named `fvwprobe` does not remain after a successful probe or a failed install.
- Dummy links it creates have no addresses and no routes.
- The enrollment token is not accepted on the command line.
- `--token-file` must be mode 0600, and it is shredded only after enrollment succeeds.
- `remove` without `--purge` does not delete identity, `usage.db`, or the update journal.
- `reenroll` moves identity aside and does not delete it.
- `image-prepare` does not strip an enrolled identity unless `--i-am-building-an-image` is present.

`apt-get update` metadata is not rolled back if a later step fails after the NetBird repository was added. The package, the list file, and the keyring are. That gap is recorded in the journal as the package action only when install of the package was reached.

## Lock (§13.5)

The lock file is `/var/lib/vpn-node/update.lock`. The installer, the agent, and the updater use `LOCK_EX|LOCK_NB` on that file. The holder record is JSON `{pid, boot_id, start_time}` written only after the flock succeeds. The file is not unlinked when the lock is busy. `start_time` is field 22 of `/proc/<pid>/stat`.

`packaging/installer` uses the exported `node/nodelock` package. Lock holders use the kernel boot id first and configured `boot_id` only as fallback. The agent takes the lock inside `node/agent/engine.go` while it applies a serving dataplane, and releases it at the end of that apply. The updater takes it for `run`, `apply`, `recover`, `flush` and retention. The watchdog tries it before each pass and skips that pass while another program holds it; `fvpn-watchdog check` does not take it. The installer holds it across filesystem and nft changes and releases it before starting `fvpn-updater`.

## Lab wrappers

On matching pushes and pull requests, the Installer workflow runs lint, library tests and builds for linux/amd64 and linux/arm64. Starting the workflow by hand also runs the `lab` job on a hosted `ubuntu-24.04` runner. It runs `make -f mk/installer.mk installer-test` with systemd as PID 1 in privileged containers.

`RerunInstaller` is:

```sh
fvpn-node-install install --json \
  --manifest <manifest.json> --artifact <artifact.tar.zst> --trust <trust.json> \
  --control-url <https-url> --server-ca <ca.pem> --trust-bundle <node-trust.json> \
  --host-reserve-bps <positive-integer> --snat <ipv4> \
  --netbird-management-url <https-url> \
  --token-file <path-mode-0600>
```

Omit `--token-file` on a re-run when identity already exists. Hash, before and after, with the agent stopped if the hash must be byte-stable: `identity/key.pem`, `identity/cert.pem`, `identity/node.json`, `state/usage.db` (and `usage.db-wal` when present), `/etc/machine-id`, and `readlink /opt/vpn-node/current`. `already_current` keeps those hashes. Use `upgrade` for the journaled apply path to a newer release.

`ControlledReinstall` is:

```sh
fvpn-node-install reenroll --json --token-file <path-mode-0600>
```

Exit 0 and status `reenrolled` means the new `node.json` incarnation differs, `identity.retired/<utc>/` exists and is mode 0700, and `usage.db` was not deleted. The old certificate's rejection by central is still lab evidence (ENR-02).

## Evidence limits after follow-up 7

[Follow-up 7](install-followup7-2026-10-31.md) consumes devstack 19's successful
serving-node correlated upgrade and candidate revoke/re-enrollment seed, and
updates 10's installer → updater → production central receipt extension.
The privileged installer test separately proves delivery through the unchanged
rendered updater config to its mTLS test central. These are scoped observations,
not blanket AT or fleet-rollout acceptance.

Physical arm64 execution, cold boot, power-loss recovery, production signing /
distribution / rollout and real-device kernel/throughput bounds remain 待實測.
The 30 s checkpoint wait and 100 ms poll are engineering bounds, not measured
SLOs. This lane does not close D-105 retired-stream delivery, full
AT07/AT09/AT25/AT26, SECOPS-21, or the cross-lane network investigations.
