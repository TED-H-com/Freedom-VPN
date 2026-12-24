"""Exercise central activation against subprocess fixtures, without root or a service manager."""

import contextlib
import fcntl
import importlib.util
import io
import json
import os
from pathlib import Path
import shutil
import tempfile
import unittest
from unittest.mock import patch

HELPER = Path("deploy/central/activate.py")
HOST = ["--control-host", "control.example.com"]
CONFIRM = ["--confirm-test-only", "--default-policy-removed"]

# Commands run in the isolated configuration directory. Only these executables
# appear on the helper's PATH. The real env runs the fake unit binaries.
RUNUSER = r"""
[[ "$1 $2 $3 $4 $5" == "-u fvpn -- /usr/bin/env -i" ]]
[[ -z ${FVPN_MIGRATE_ON_START+x} && -z ${HTTPS_PROXY+x} ]]
shift 3
exec "$@"
"""

BINARY = r"""
role=${0##*fvpn-}
[[ "$1" == -config && "$2" == "$PWD/control.json" && $# == 3 ]]
[[ "$FVPN_DATABASE_URL_FILE" == "$PWD/secrets/database-$role.url" ]]
if [[ $role == worker ]]; then
    [[ $FVPN_METRICS_ADDRESS == 127.0.0.1:9092 ]]
else
    [[ -z ${FVPN_METRICS_ADDRESS+x} ]]
fi
echo "$role $3" >>events
if [[ -e "$role$3.fail" ]]; then echo TEST-ONLY-PRIVATE; exit 1; fi
case "$3" in
    -check-config)
        if [[ -f $role.billing ]]; then echo "$(<"$role.billing")"
        else echo '{"billing_live":false}'; fi ;;
    -check-connections)
        [[ ! -e $role.pid ]]
        echo 'All 10 checks passed.' ;;
    *) exit 90 ;;
esac
"""

SYSTEMCTL = r"""
case "$1" in
    show)
        [[ $2 == --all && $3 == --property=* ]]
        name=$4
        role=${name#fvpn-}
        role=${role%.service}
        echo "show $role" >>events
        if [[ -f $role.unknown ]]; then echo TEST-ONLY-PRIVATE; exit 1; fi
        echo LoadState=loaded
        echo FragmentPath="$PWD/units/$name"
        echo DropInPaths=
        echo NeedDaemonReload=no
        if [[ -f $role.enabled ]]; then echo UnitFileState=enabled; else echo UnitFileState=disabled; fi
        if [[ -f $role.pid ]]; then
            echo ActiveState=active
            echo MainPID="$(<"$role.pid")"
        else
            echo ActiveState=inactive
            echo MainPID=0
        fi
        if [[ -f $role.override ]]; then echo "$(<"$role.override")"; fi ;;
    start|enable)
        verb=$1
        shift
        for name in "$@"; do
            role=${name#fvpn-}
            role=${role%.service}
            echo "$verb $role" >>events
            if [[ $verb == start ]]; then
                [[ ! -e $role.pid ]]
                echo 123 >"$role.pid"
            elif [[ ! -e $role.ignore ]]; then
                >"$role.enabled"
            fi
            if [[ -f $role.$verb.fail ]]; then echo TEST-ONLY-PRIVATE; exit 1; fi
        done ;;
    *) echo unexpected >>events; exit 91 ;;
esac
"""

CURL = r"""
[[ $1 == --disable && "$*" == *"--noproxy *"* && "$*" == *'--write-out \n%{http_code}'* ]]
[[ "$*" != *"--insecure"* && "$*" != *"--location"* && "$*" != *" -k "* ]]
case "${!#}" in
    https://control.example.com:8443/readyz)
        role=control; path=readyz
        [[ "$*" == *"--connect-to :8443:127.0.0.1:8443 --cacert $PWD/certs/server-ca.pem"* ]] ;;
    http://127.0.0.1:9091/metrics) role=control; path=metrics ;;
    http://127.0.0.1:9092/readyz) role=worker; path=readyz ;;
    http://127.0.0.1:9092/metrics) role=worker; path=metrics ;;
    *) exit 92 ;;
esac
echo "$role $path" >>events
[[ -f $role.pid ]]
if [[ -f $role.$path.fail ]]; then exit 60; fi
if [[ -f $role.$path.body ]]; then
    echo "$(<"$role.$path.body")"
elif [[ $path == readyz ]]; then
    if [[ $role == control ]]; then echo ready; fi
else
    for engine in policies usage; do
        if [[ $role == worker && $engine == usage ]]; then continue; fi
        for mode in none shadow enforce; do
            value=0
            if [[ $mode == shadow ]]; then value=1; fi
            echo "fvpn_fup_mode_override{engine=\"$engine\",mode=\"$mode\"} $value"
        done
    done
fi
if [[ -f $role.change ]]; then echo 234 >"$role.pid"; fi
if [[ $role == worker && -f restart-control ]]; then echo 345 >control.pid; fi
code=200
if [[ -f $role.$path.code ]]; then code=$(<"$role.$path.code"); fi
printf '\n%s' "$code"
"""


class Activation(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()
        spec = importlib.util.spec_from_file_location("activate", HELPER)
        self.helper = h = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(h)
        h.CONFIG = self.root
        h.UNITS = self.root / "units"
        h.BIN = self.root / "bin"
        h.PATH = str(h.BIN)
        h.ATTEMPTS = 2
        h.BIN.mkdir()
        shutil.copytree(h.SHIPPED, h.UNITS)
        (self.root / "certs").mkdir()
        self.write("certs/server-ca.pem")
        self.write("control.json", json.dumps({"policies_config_file": str(self.root / "policies.json")}))
        self.write("policies.json", '{"fup_mode":"shadow"}')
        self.events = self.write("events", "")
        for name, script in (("runuser", RUNUSER), ("fvpn-control", BINARY), ("fvpn-worker", BINARY),
                             ("systemctl", SYSTEMCTL), ("curl", CURL)):
            self.write("bin/" + name, "#!/bin/bash\nset -eu\necho TEST-ONLY-PRIVATE >&2\n" + script).chmod(0o700)

    def write(self, name, data="TEST ONLY"):
        path = self.root / name
        path.write_text(data)
        return path

    def invoke(self, action, code=0, flags=None, uid=0):
        self.events.write_text("")
        if flags is None:
            flags = HOST + (CONFIRM if action == "apply" else [])
        output = io.StringIO()
        with (patch.object(os, "geteuid", return_value=uid), patch("time.sleep"),
              patch.dict(os.environ, FVPN_MIGRATE_ON_START="true", HTTPS_PROXY="TEST-ONLY-PRIVATE"),
              contextlib.redirect_stdout(output), contextlib.redirect_stderr(output)):
            try:
                result = self.helper.main([action, *flags])
            except SystemExit as exc:
                result = exc.code
        text = output.getvalue()
        self.assertNotIn("TEST-ONLY-PRIVATE", text)
        self.assertNotIn(str(self.root), text)
        self.assertEqual(result, code, text)
        self.calls = self.events.read_text().splitlines()
        self.writes = [c for c in self.calls if c.startswith(("start ", "enable ", "unexpected"))]
        if action != "apply":
            self.assertEqual(self.writes, [])
        if code:
            self.assertNotIn("Central services ready", text)
        return text

    def test_dry_run_and_refusals_have_no_side_effects(self):
        plan = self.invoke("dry-run", flags=[], uid=1000)
        self.assertLess(plan.index("-check-config"), plan.index("-check-connections"))
        self.assertEqual(self.calls, [])
        self.invoke("apply", 1, uid=1000)
        self.assertEqual(self.calls, [])
        for flags in (HOST, HOST + CONFIRM[:1], HOST + CONFIRM[1:], CONFIRM,
                      CONFIRM + ["--control-host", "user@control.example.com"],
                      CONFIRM + HOST + ["--ca-file", "relative"],
                      CONFIRM + HOST + ["--unknown", "TEST-ONLY-PRIVATE"]):
            self.invoke("apply", 2, flags)
            self.assertEqual(self.calls, [])

    def test_preflight_apply_status_resume_and_restart(self):
        self.invoke("status", 1)
        self.assertEqual(self.calls, ["show control", "show worker"])
        checks = ["control -check-config", "worker -check-config",
                  "control -check-connections", "worker -check-connections"]
        self.invoke("preflight")
        self.assertEqual(self.calls[2:], checks + ["show control", "show worker"])
        self.invoke("apply")
        self.assertEqual(self.writes, ["start control", "start worker", "enable control", "enable worker"])
        self.assertEqual(self.calls[2:6], checks)
        self.assertLess(self.calls.index("control metrics"), self.calls.index("start worker"))
        self.assertLess(self.calls.index("worker metrics"), self.calls.index("enable control"))
        self.assertIn("Central services ready", self.invoke("status"))
        self.assertNotIn("control -check-config", self.calls)
        self.invoke("apply")
        self.assertEqual(self.writes, [])
        self.assertFalse(any("-check-connections" in c for c in self.calls))
        for role in ("worker", "control"):
            (self.root / (role + ".pid")).unlink()
        self.invoke("apply")
        self.assertEqual(self.writes, ["start control", "start worker"])
        self.assertEqual(self.calls[2:6], checks)

    def test_interruption_after_start_and_partial_enable_resume_from_readback(self):
        lost = self.write("control.start.fail")
        self.invoke("apply", 1)
        self.assertEqual(self.writes, ["start control"])
        lost.unlink()
        partial = self.write("worker.ignore")
        self.invoke("apply", 1)
        self.assertEqual(self.writes, ["start worker", "enable control", "enable worker"])
        self.assertNotIn("control -check-connections", self.calls)
        self.assertIn("worker -check-connections", self.calls)
        partial.unlink()
        self.invoke("apply")
        self.assertEqual(self.writes, ["enable worker"])

    def test_SEC01_offline_and_online_failures_stop_activation(self):
        for role in ("worker", "control"):
            for flag in ("-check-config", "-check-connections"):
                failure = self.write(role + flag + ".fail")
                self.assertIn(role + " " + flag, self.invoke("apply", 1))
                self.assertEqual(self.writes, [])
                if flag == "-check-config":
                    self.assertFalse(any("-check-connections" in c for c in self.calls))
                failure.unlink()
            for report in ('{"billing_live":true}', '{"billing_live":0}', '{}', 'TEST-ONLY-PRIVATE'):
                billing = self.write(role + ".billing", report)
                self.assertIn("live_mode=false", self.invoke("apply", 1))
                self.assertEqual(self.writes, [])
                self.assertFalse(any("-check-connections" in c for c in self.calls))
                billing.unlink()

    def test_refuse_staging_drift_unknown_state_and_parallel_apply(self):
        for key, value in (("migrate_on_start", True), ("MIGRATE_ON_START", True),
                           ("metrics_address", "127.0.0.1:9092"), ("policies_config_file", "elsewhere.json")):
            original = (self.root / "control.json").read_text()
            self.write("control.json", json.dumps({**json.loads(original), key: value}))
            self.invoke("apply", 1)
            self.assertEqual(self.calls, [])
            self.write("control.json", original)
        for file, data in (("policies.json", '{"fup_mode":"enforce"}'), ("worker.unknown", ""),
                           ("control.override", "DropInPaths=override"), ("worker.override", "ActiveState=failed"),
                           ("worker.override", "NeedDaemonReload=yes"), ("worker.override", "UnitFileState=masked"),
                           ("units/fvpn-worker.service", "different"), ("worker.pid", "123")):
            path = self.root / file
            original = path.read_bytes() if path.exists() else None
            self.write(file, data)
            self.invoke("apply", 1)
            self.assertEqual(self.writes, [])
            if original is None:
                path.unlink()
            else:
                path.write_bytes(original)
        fd = os.open(self.root, os.O_RDONLY)
        try:
            fcntl.flock(fd, fcntl.LOCK_EX)
            self.assertIn("Another preflight", self.invoke("apply", 1))
            self.assertEqual(self.calls, [])
        finally:
            os.close(fd)

    def test_API01_control_must_be_ready_and_shadow_before_worker(self):
        for name, value in (("readyz.code", "202"), ("readyz.code", "302"), ("readyz.fail", ""),
                            ("readyz.body", "TEST-ONLY-PRIVATE"), ("metrics.code", "503"),
                            ("metrics.body", 'fvpn_fup_mode_override{engine="policies",mode="shadow"} 1')):
            fault = self.write("control." + name, value)
            message = self.invoke("apply", 1)
            if value == "202":
                self.assertIn("202", message)
                self.assertEqual(self.writes, ["start control"])
            else:
                self.assertEqual(self.writes, [])
            self.assertFalse((self.root / "worker.pid").exists())
            fault.unlink()
        self.write("control.change")
        self.assertIn("changed during read-back", self.invoke("apply", 1))
        self.assertEqual(self.writes, [])

    def test_API01_worker_pending_blocks_enable_and_status(self):
        fault = self.write("worker.readyz.code", "202")
        self.assertIn("202", self.invoke("apply", 1))
        self.assertEqual(self.writes, ["start control", "start worker"])
        self.assertEqual(self.calls.count("worker readyz"), self.helper.ATTEMPTS)
        self.assertIn("202", self.invoke("status", 1))
        fault.unlink()
        self.invoke("apply")
        self.assertEqual(self.writes, ["enable control", "enable worker"])
        self.write("worker.metrics.body", 'fvpn_fup_mode_override{engine="policies",mode="enforce"} 1')
        self.assertIn("shadow mode unconfirmed", self.invoke("status", 1))

    def test_status_refuses_a_control_restart_during_worker_probe(self):
        self.invoke("apply")
        self.write("restart-control")
        self.assertIn("changed", self.invoke("status", 1))
        self.invoke("status")
