#!/usr/bin/env bash
# Stage the two service units in an isolated root. Never start a service.
set -euo pipefail
mkdir -p .agent/tmp
root=$(mktemp -d "$PWD/.agent/tmp/release-units.XXXXXXXX")
trap 'rm -rf "$root"' EXIT
units="$root/etc/systemd/system"
mkdir -p "$units" "$root/usr/local/bin"
for target in basic sysinit network-online multi-user shutdown; do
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
systemd-analyze verify --man=no --root="$root" fvpn-control.service fvpn-worker.service
