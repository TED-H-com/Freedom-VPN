#!/bin/sh
# Remove every object this prefix created. Another prefix is left alone,
# including one whose name only starts with this prefix (e2e vs e2e-exports).
# Shared neutral build-cache images and upstream tags are left alone.
# Ownership is deploy/devstack/prefix.sh: exact fvpn-<prefix> or a known token.
set -eu
cd "$(dirname "$0")/../.."
ROOT=$(pwd)
SHORT=${FVPN_E2E_PREFIX:-e2e}
PREFIX=fvpn-$SHORT
STATE=${FVPN_E2E_STATE:-$ROOT/.agent/e2e-state-$SHORT}
export FVPN_E2E_PREFIX=$SHORT
export FVPN_E2E_STATE=$STATE
# shellcheck disable=SC1091
. "$ROOT/deploy/devstack/prefix.sh"
echo "TEST ONLY: removing the isolated dev stack" >&2
prefix_valid "$SHORT" || { echo "invalid FVPN_E2E_PREFIX" >&2; exit 2; }
if [ "$STATE" != "$ROOT/.agent/e2e-state-$SHORT" ] ||
    [ "$(realpath -m "$STATE/render/compose.env")" != "$STATE/render/compose.env" ]; then
    echo "FVPN_E2E_STATE must name this prefix's dedicated .agent/e2e-state directory without symlinks" >&2
    exit 2
fi
mkdir -p "$STATE"

# Load the slot this state was prepared with, when it exists, so compose
# names the same networks it created. Defaults cover a stack that never started.
if [ -f "$STATE/render/compose.env" ]; then
    # Treat the rendered slot as data. It cannot set storage paths or run commands.
    while IFS= read -r setting; do
        if ! printf '%s\n' "$setting" | grep -Eq '^(FVPN_E2E_PREFIX=[a-z][a-z0-9-]*|FVPN_E2E_PORT_[A-Z]+=[0-9]+|FVPN_E2E_(LAB|ORIGIN)_PREFIX=[0-9.]+)$'; then
            echo "FVPN_E2E_STATE contains an unexpected compose.env setting" >&2
            exit 2
        fi
        export "$setting"
    done < "$STATE/render/compose.env"
    [ "$FVPN_E2E_PREFIX" = "$SHORT" ] || { echo "wrong FVPN_E2E_PREFIX in compose.env" >&2; exit 2; }
fi

docker compose -p "$PREFIX" -f "$ROOT/deploy/devstack/compose.yaml" down -v --remove-orphans --timeout 20 || true

ids=$(docker ps -a --format '{{.ID}} {{.Names}}' | while read -r id name; do
    if prefix_owned "$SHORT" "$name"; then
        printf '%s\n' "$id"
    fi
done || true)
if [ -n "$ids" ]; then
    # shellcheck disable=SC2086
    docker rm -f $ids >/dev/null
fi
nets=$(docker network ls --format '{{.Name}}' | prefix_filter "$SHORT" || true)
if [ -n "$nets" ]; then
    # shellcheck disable=SC2086
    docker network rm $nets >/dev/null || true
fi
vols=$(docker volume ls --format '{{.Name}}' | prefix_filter "$SHORT" || true)
if [ -n "$vols" ]; then
    # shellcheck disable=SC2086
    docker volume rm $vols >/dev/null || true
fi
images=$(docker images --format '{{.Repository}}:{{.Tag}}' | prefix_filter "$SHORT" || true)
if [ -n "$images" ]; then
    # shellcheck disable=SC2086
    docker rmi $images >/dev/null || true
fi

left=$(
    {
        docker ps -a --format '{{.Names}}'
        docker network ls --format '{{.Name}}'
        docker volume ls --format '{{.Name}}'
        docker images --format '{{.Repository}}:{{.Tag}}'
    } | prefix_filter "$SHORT" || true
)
if [ -n "$left" ]; then
    echo "prefix objects remain:" >&2
    echo "$left" >&2
    exit 1
fi
echo "e2e stack is down"
