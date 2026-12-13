#!/usr/bin/env python3
"""Freedom VPN backup repository metrics (`deploy/backup/backup-metrics.py`).

Spec references: §16.5, §17.2 (docs/ops/backups.md §5.2).

`backup.sh metrics` pipes `pgbackrest --output=json info` into this script
with the command's exit status. The script writes the repository's state as a
Prometheus text file, replacing the previous file in one rename, for a
node_exporter textfile collector or any other reader of that format:

  fvpn_backup_repository_ok                      1 when info succeeded and the
                                                 stanza's status code is 0
  fvpn_backup_repository_status_code             the stanza's pgBackRest status
                                                 code, when info returned the stanza
  fvpn_backup_sets{type}                         backup sets of each type
  fvpn_backup_error_sets{type}                   sets of each type that pgBackRest
                                                 flags with `error` (it found page
                                                 checksum errors while copying)
  fvpn_backup_last_stop_timestamp_seconds{type}  stop time of the newest backup
                                                 set of each type present
  fvpn_backup_metrics_timestamp_seconds          when this file was written

A failed info command, unreadable output or a missing stanza writes only the
first and last gauges, so a stale backup time is never carried forward.

Exit status: 0 when the repository is ok, 1 when the file was written and the
repository is not ok, 2 on a usage error or when the file could not be written.
"""

import argparse
import json
import os
import re
import sys
import tempfile
import time

BACKUP_TYPES = ("full", "diff", "incr")
STANZA_PATTERN = re.compile(r"^[A-Za-z0-9_-]+$")


def parse_args(argv):
    parser = argparse.ArgumentParser(
        prog="backup-metrics.py",
        description="Write pgBackRest repository state as a Prometheus text file.",
    )
    parser.add_argument("--stanza", required=True, help="pgBackRest stanza name")
    parser.add_argument(
        "--info-status",
        required=True,
        type=int,
        help="exit status of `pgbackrest --output=json info`",
    )
    parser.add_argument("--out", required=True, help="metrics file to replace")
    args = parser.parse_args(argv)
    if not STANZA_PATTERN.match(args.stanza):
        parser.error("invalid stanza name: %s" % args.stanza)
    if not args.out.endswith(".prom"):
        parser.error("--out must end in .prom: %s" % args.out)
    return args


def whole_seconds(value):
    # pgBackRest writes Unix seconds as JSON integers; refuse anything else.
    if isinstance(value, bool) or not isinstance(value, int) or value < 0:
        return None
    return value


def read_stanza(raw, info_status, stanza):
    """Return (stanza object, reason) where reason explains a missing stanza."""
    if info_status != 0:
        return None, "pgbackrest info exited with status %d" % info_status
    try:
        stanzas = json.loads(raw)
    except ValueError as err:
        return None, "pgbackrest info output is not JSON: %s" % err
    if not isinstance(stanzas, list):
        return None, "pgbackrest info output is not a JSON array"
    for entry in stanzas:
        if isinstance(entry, dict) and entry.get("name") == stanza:
            return entry, ""
    return None, "pgbackrest info did not return stanza %s" % stanza


def status_code(entry):
    status = entry.get("status")
    if not isinstance(status, dict):
        return None
    code = status.get("code")
    if isinstance(code, bool) or not isinstance(code, int):
        return None
    return code


def backup_sets(entry):
    """Count backup sets, flagged sets and the newest stop time of each type."""
    counts = {kind: 0 for kind in BACKUP_TYPES}
    errors = {kind: 0 for kind in BACKUP_TYPES}
    newest = {}
    backups = entry.get("backup")
    if not isinstance(backups, list):
        return counts, errors, newest
    for backup in backups:
        if not isinstance(backup, dict):
            continue
        kind = backup.get("type")
        if kind not in counts:
            continue
        counts[kind] += 1
        if backup.get("error") is True:
            errors[kind] += 1
        stamps = backup.get("timestamp")
        stop = whole_seconds(stamps.get("stop")) if isinstance(stamps, dict) else None
        if stop is not None and stop > newest.get(kind, -1):
            newest[kind] = stop
    return counts, errors, newest


def render(entry, written_at):
    code = status_code(entry) if entry is not None else None
    ok = 1 if code == 0 else 0
    lines = [
        "# HELP fvpn_backup_repository_ok 1 when pgbackrest info succeeded and the stanza's status code is 0.",
        "# TYPE fvpn_backup_repository_ok gauge",
        "fvpn_backup_repository_ok %d" % ok,
    ]
    if code is not None:
        lines += [
            "# HELP fvpn_backup_repository_status_code The stanza's pgBackRest status code from pgbackrest info; 0 is ok.",
            "# TYPE fvpn_backup_repository_status_code gauge",
            "fvpn_backup_repository_status_code %d" % code,
        ]
    if entry is not None:
        counts, errors, newest = backup_sets(entry)
        lines += [
            "# HELP fvpn_backup_sets Backup sets of each type in the repository.",
            "# TYPE fvpn_backup_sets gauge",
        ]
        lines += ['fvpn_backup_sets{type="%s"} %d' % (kind, counts[kind]) for kind in BACKUP_TYPES]
        lines += [
            "# HELP fvpn_backup_error_sets Backup sets of each type that pgBackRest flags with error, for page checksum errors found while copying.",
            "# TYPE fvpn_backup_error_sets gauge",
        ]
        lines += ['fvpn_backup_error_sets{type="%s"} %d' % (kind, errors[kind]) for kind in BACKUP_TYPES]
        if newest:
            lines += [
                "# HELP fvpn_backup_last_stop_timestamp_seconds Stop time of the newest backup set of each type, in Unix seconds.",
                "# TYPE fvpn_backup_last_stop_timestamp_seconds gauge",
            ]
            lines += [
                'fvpn_backup_last_stop_timestamp_seconds{type="%s"} %d' % (kind, newest[kind])
                for kind in BACKUP_TYPES
                if kind in newest
            ]
    lines += [
        "# HELP fvpn_backup_metrics_timestamp_seconds When backup-metrics.py wrote this file, in Unix seconds.",
        "# TYPE fvpn_backup_metrics_timestamp_seconds gauge",
        "fvpn_backup_metrics_timestamp_seconds %d" % written_at,
    ]
    return ok, "\n".join(lines) + "\n"


def replace_file(path, text):
    """Write text to a temporary file beside path, then rename it over path."""
    directory = os.path.dirname(os.path.abspath(path))
    fd, tmp = tempfile.mkstemp(prefix=".fvpn-backup-metrics-", suffix=".tmp", dir=directory)
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as handle:
            handle.write(text)
            handle.flush()
            os.fchmod(handle.fileno(), 0o644)
            os.fsync(handle.fileno())
        os.replace(tmp, path)
    except BaseException:
        try:
            os.unlink(tmp)
        except FileNotFoundError:
            pass
        raise


def main(argv):
    args = parse_args(argv)
    raw = sys.stdin.read()
    entry, reason = read_stanza(raw, args.info_status, args.stanza)
    ok, text = render(entry, int(time.time()))
    try:
        replace_file(args.out, text)
    except OSError as err:
        print("backup-metrics.py: cannot write %s: %s" % (args.out, err), file=sys.stderr)
        return 2
    if ok:
        return 0
    if not reason:
        code = status_code(entry)
        if code is None:
            reason = "stanza %s has no status code" % args.stanza
        else:
            reason = "stanza %s has status code %d" % (args.stanza, code)
    print("backup-metrics.py: repository not ok: %s" % reason, file=sys.stderr)
    return 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
