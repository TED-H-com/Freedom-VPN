#!/usr/bin/env bash
# Run from the repository root with the released v1.0.0 source available.
# No worktree checkout, root, host networking or systemd required.
set -euo pipefail
mkdir -p .agent/tmp
scratch=$(mktemp -d "$PWD/.agent/tmp/boot-history-XXXXXXXX")
trap 'rm -rf -- "$scratch"' EXIT
mkdir "$scratch/tmp"
export GIT_NO_LAZY_FETCH=1 TMPDIR="$scratch/tmp" GOTMPDIR="$scratch/tmp"
git archive e2613805 go.mod go.sum node pkg contracts | tar -xf - -C "$scratch"
git archive e2613805 deploy/node/systemd | tar -xf - -C "$scratch"
(cd "$scratch" && go build -buildvcs=false -trimpath -o old ./node/watchdog/cmd/fvpn-watchdog)
go build -buildvcs=false -trimpath -o "$scratch/new" ./node/watchdog/cmd/fvpn-watchdog
# The only executable on the test watchdog's PATH is a read-only kernel
# fixture. Use the exact listing also exercised by the watchdog unit tests.
python3 - "$scratch" <<'PY'
from pathlib import Path
import sys

data = Path("node/watchdog/cmd/fvpn-watchdog/boot_test.go").read_text()
listing = data.split("const dropListing = `", 1)[1].split("`", 1)[0].replace("fv-fh", "fvmb0")
stub = Path(sys.argv[1]) / "nft"
stub.write_text("#!/bin/sh\n[ \"$*\" = '-j list ruleset' ] || exit 1\nprintf '%s\\n' '" + listing + "'\n")
stub.chmod(0o700)
PY
FVPN_BOOT_HISTORY="$scratch" go test -count=1 -v -run '^TestAT25_ReleasedWatchdogRollback$' ./packaging/installer
