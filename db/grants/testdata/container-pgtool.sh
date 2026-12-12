#!/bin/sh
# container-pgtool.sh CONTAINER TOOL [ARGS...]
#
# Runs a PostgreSQL client tool, such as pg_dump or pg_restore, inside a running
# container, so a test can use the server image's own tools of the same major
# version. The PostgreSQL workflow wraps it for the logical restore test in
# db/grants (FVPN_TEST_PG_BINDIR). Standard input and output pass through
# unchanged. The libpq variables the test sets are handed over by name, so their
# values, the password included, never appear on a command line.
#
# The tool connects from inside the container, so PGHOST and PGPORT must reach
# the server from there. The workflow's DSN uses localhost:5432, which the
# service container also listens on because its port is published unchanged
# (5432:5432). A timeout in the test stops only the docker client; the tool in
# the container ends when its connection closes or the job's container stops.
set -eu
if [ "$#" -lt 2 ]; then
	echo "usage: container-pgtool.sh CONTAINER TOOL [ARGS...]" >&2
	exit 2
fi
container=$1
tool=$2
shift 2
set -- "$container" "$tool" "$@"
for v in PGHOST PGPORT PGUSER PGPASSWORD PGDATABASE PGSSLMODE PGCONNECT_TIMEOUT; do
	if eval "[ \"\${$v+set}\" = set ]"; then
		set -- -e "$v" "$@"
	fi
done
exec docker exec -i "$@"
