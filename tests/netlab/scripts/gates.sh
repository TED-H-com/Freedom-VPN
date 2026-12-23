#!/usr/bin/env bash
# Foreground D-096 campaign. No host networking and no external test traffic.
set -euo pipefail
cd "$(dirname "$0")/../../.."
export GOMAXPROCS=4 GOFLAGS=-p=4 CGO_ENABLED=0 GOTOOLCHAIN=local
python3 -B tests/netlab/scripts/gate.py "${1:-real-netbird}"
