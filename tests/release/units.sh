#!/usr/bin/env bash
# Stage central and node units in an isolated root. Never start a service.
set -euo pipefail
mkdir -p .agent/tmp
root=$(mktemp -d "$PWD/.agent/tmp/release-units.XXXXXXXX")
trap 'rm -rf "$root"' EXIT
units="$root/etc/systemd/system"
mkdir -p "$units" "$root/usr/local/bin"
for target in basic sysinit local-fs network-online multi-user shutdown timers time-set time-sync; do
  printf '[Unit]\nDescription=TEST ONLY %s\nDefaultDependencies=no\n' "$target" >"$units/$target.target"
done
for service in control worker; do
  name=fvpn-$service
  unit="$units/$name.service"
  cp "deploy/central/systemd/$name.service" "$unit"
  # Verification only checks executable presence. Actual CLI checks use the release binaries.
  install -m0755 /bin/true "$root/usr/local/bin/$name"
  grep -Fx "Environment=FVPN_DATABASE_URL_FILE=/etc/fvpn/secrets/database-$service.url" "$unit"
  grep -Fx "ExecStartPre=/usr/local/bin/$name -config /etc/fvpn/control.json -check-config" "$unit"
  grep -Fx "ExecStart=/usr/local/bin/$name -config /etc/fvpn/control.json" "$unit"
  grep -Fx 'User=fvpn' "$unit"
  grep -Fx 'ProtectSystem=strict' "$unit"
done
grep -Fx 'Environment=FVPN_METRICS_ADDRESS=127.0.0.1:9092' "$units/fvpn-worker.service"
mkdir -p "$root/opt/vpn-node/current" "$root/usr/bin"
for name in fvpn-agent fvpn-watchdog fvpn-updater fvpn-node-install; do
  install -m0755 /bin/true "$root/opt/vpn-node/current/$name"
done
install -m0755 /bin/true "$root/opt/vpn-node/fvpn-boot-watchdog"
for name in flock true netbird; do
  install -m0755 /bin/true "$root/usr/bin/$name"
done
cp deploy/node/systemd/*.service deploy/node/systemd/*.timer "$units/"
grep -Fx 'Requires=fvpn-baseline.service' "$units/fvpn-netbird.service"
grep -Fx 'After=network-online.target fvpn-baseline.service' "$units/fvpn-netbird.service"
grep -Fx 'Type=oneshot' "$units/fvpn-baseline.service"
grep -Fx 'RemainAfterExit=yes' "$units/fvpn-baseline.service"
files=("$units"/fvpn-*.service "$units"/fvpn-*.timer)
systemd-analyze verify --man=no --root="$root" "${files[@]##*/}"
