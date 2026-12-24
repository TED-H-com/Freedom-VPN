"""Exercise central activation against subprocess fixtures, without root or a service manager."""

import contextlib
import fcntl
import importlib.util
import io
import json
import os
from pathlib import Path
import shlex
import shutil
import signal
import subprocess
import tempfile
import unittest
from unittest.mock import patch

HELPER = Path("deploy/central/activate.py")
HOST = ["--control-host", "control.example.com"]
CONFIRM = ["--confirm-test-only", "--default-policy-removed"]

# Only fixture executables appear on PATH. The manual bootstrap uses real env -i.
RUNUSER = r"""
[[ "$1 $2 $3" == "-u fvpn --" ]]
shift 3
exec "$@"
"""

BOOTSTRAP = r"""
[[ "$1" == -config && "$2" == "$PWD/control.json" && "$3" == remove-default-policy && $# == 3 ]]
[[ "$FVPN_DATABASE_URL_FILE" == "$PWD/secrets/database-control.url" ]]
[[ -z ${FVPN_NODES_CONFIG_FILE+x} && -z ${PGSERVICE+x} && -z ${HTTPS_PROXY+x} ]]
echo bootstrap >>events
"""

BINARY = r"""
role=${0##*fvpn-}
[[ -z ${FVPN_MIGRATE_ON_START+x} && -z ${HTTPS_PROXY+x} ]]
[[ "$1" == -config && "$2" == "$PWD/control.json" && $# == 3 ]]
[[ "$FVPN_DATABASE_URL_FILE" == "$PWD/secrets/database-$role.url" ]]
if [[ $role == worker ]]; then
    [[ $FVPN_METRICS_ADDRESS == 127.0.0.1:9092 ]]
else
    [[ -z ${FVPN_METRICS_ADDRESS+x} ]]
fi
echo "$role $3" >>events
if [[ -e "$role$3.slow" ]]; then echo $$ >slow.pid; exec /bin/sleep 5; fi
if [[ -e "$role$3.fail" ]]; then echo TEST-ONLY-PRIVATE; exit 1; fi
case "$3" in
    -check-config)
        if [[ -f $role.billing ]]; then echo "$(<"$role.billing")"
        else echo '{"billing_live":false}'; fi ;;
    -check-connections)
        [[ ! -e $role.pid ]]
        if [[ -f manager.late ]]; then echo "$(<manager.late)" >manager; fi
        echo 'All 10 checks passed.' ;;
    *) exit 90 ;;
esac
"""

SYSTEMCTL = r"""
case "$1" in
    show-environment)
        echo manager >>events
        [[ ! -f manager.fail ]]
        if [[ -f manager ]]; then echo "$(<manager)"; else echo "LANG=C"; fi ;;
    show)
        [[ $2 == --all && $3 == --property=* ]]
        for prop in Environment EnvironmentFiles PassEnvironment UnsetEnvironment PAMName; do
            [[ ,${3#--property=}, == *",$prop,"* ]]
        done
        name=$4
        role=${name#fvpn-}
        role=${role%.service}
        echo "show $role" >>events
        if [[ -f $role.unknown ]]; then echo TEST-ONLY-PRIVATE; exit 1; fi
        echo LoadState=loaded
        echo FragmentPath="$PWD/units/$name"
        echo DropInPaths=
        echo NeedDaemonReload=no
        env="FVPN_DATABASE_URL_FILE=$PWD/secrets/database-$role.url"
        if [[ $role == worker ]]; then env="FVPN_METRICS_ADDRESS=127.0.0.1:9092 $env"; fi
        echo "Environment=$env"
        echo EnvironmentFiles=
        echo PassEnvironment=
        echo UnsetEnvironment=
        echo PAMName=
        if [[ -f $role.enabled ]]; then echo UnitFileState=enabled; else echo UnitFileState=disabled; fi
        if [[ -f $role.pid ]]; then
            echo ActiveState=active
            echo MainPID="$(<"$role.pid")"
            if [[ ,${3#--property=}, == *,InvocationID,* ]]; then
                printf 'InvocationID=%032x\n' "$(<"$role.pid")"
            fi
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
                if [[ $role == control ]]; then echo 123 >"$role.pid"; else echo 124 >"$role.pid"; fi
                if [[ -f manager.start ]]; then echo "$(<manager.start)" >manager; fi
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
if [[ -f $role.change ]]; then
    if [[ $role == control ]]; then echo 234 >control.pid; else echo 235 >worker.pid; fi
fi
if [[ $role == worker && -f restart-control ]]; then echo 345 >control.pid; fi
code=200
if [[ -f $role.$path.code ]]; then code=$(<"$role.$path.code"); fi
printf '\n%s' "$code"
if [[ $role == worker && $path == metrics && -f after-worker ]]; then
    case "$(<after-worker)" in
        unavailable) echo 503 >control.readyz.code ;;
        shadow) echo missing >control.metrics.body ;;
        pending) echo 202 >worker.readyz.code ;;
        restart-control) >control.change ;;
        restart-worker) >worker.change ;;
    esac
fi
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
        h.PROC = self.root / "proc"
        h.BIN = self.root / "bin"
        h.SYSTEMD = self.root / "lib/systemd"
        h.SYSTEMD.mkdir(parents=True)
        for name in ("systemd", "systemd-executor"):
            (h.SYSTEMD / name).touch()
        h.PATH = str(h.BIN)
        h.ATTEMPTS = 2
        h.BIN.mkdir()
        shutil.copytree(h.SHIPPED, h.UNITS)
        for pid in (123, 124, 234, 235, 345):
            role = "worker" if pid in (124, 235) else "control"
            directory = h.PROC / str(pid)
            directory.mkdir(parents=True)
            (directory / "exe").symlink_to(h.BIN / ("fvpn-" + role))
            env = f"LANG=C\0FVPN_DATABASE_URL_FILE={self.root}/secrets/database-{role}.url\0"
            if role == "worker":
                env += "FVPN_METRICS_ADDRESS=127.0.0.1:9092\0"
            (directory / "environ").write_text(env)
        (self.root / "certs").mkdir()
        self.write("certs/server-ca.pem")
        self.write("control.json", json.dumps({"policies_config_file": str(self.root / "policies.json")}))
        self.write("policies.json", '{"fup_mode":"shadow"}')
        self.events = self.write("events", "")
        for name, script in (("runuser", RUNUSER), ("fvpn-netbird-bootstrap", BOOTSTRAP),
                             ("fvpn-control", BINARY), ("fvpn-worker", BINARY),
                             ("systemctl", SYSTEMCTL), ("curl", CURL)):
            self.write("bin/" + name, "#!/bin/bash\nset -eu\necho TEST-ONLY-PRIVATE >&2\n" + script).chmod(0o700)

    def write(self, name, data="TEST ONLY"):
        path = self.root / name
        path.write_text(data)
        return path

    def invoke(self, action, code=0, flags=None, uid=0, on_wait=None):
        self.events.write_text("")
        if flags is None:
            flags = HOST + (CONFIRM if action == "apply" else [])
        output = io.StringIO()
        self.elapsed = 0

        def sleep(seconds):
            self.elapsed += seconds
            self.assertLess(self.elapsed, 10, "unbounded wait")
            if on_wait:
                on_wait()

        with (patch.object(os, "geteuid", return_value=uid), patch.object(self.helper, "time") as clock,
              patch.object(self.helper, "service_credentials", return_value={}),
              patch.dict(os.environ, FVPN_MIGRATE_ON_START="true", HTTPS_PROXY="TEST-ONLY-PRIVATE"),
              contextlib.redirect_stdout(output), contextlib.redirect_stderr(output)):
            clock.sleep.side_effect = sleep
            clock.monotonic.side_effect = lambda: self.elapsed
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

    @contextlib.contextmanager
    def launching(self, role, image):
        proc = self.helper.PROC / ("123" if role == "control" else "124")
        exe = proc / "exe"
        binary = exe.readlink()
        env = proc / "environ"
        expected = env.read_bytes()
        exe.unlink()
        exe.symlink_to(image)

        def finish_exec():
            exe.unlink()
            exe.symlink_to(binary)
            env.write_bytes(expected)

        try:
            yield env, finish_exec
        finally:
            finish_exec()
            for name in self.helper.ROLES:
                for suffix in (".pid", ".enabled", ".override"):
                    (self.root / (name + suffix)).unlink(missing_ok=True)

    def test_SEC01_simple_start_waits_for_each_exec_before_reading_environment(self):
        for role, launcher in (("control", "systemd"), ("worker", "systemd-executor")):
            with self.subTest(role=role), self.launching(role, self.helper.SYSTEMD / launcher) as (env, finish):
                env.write_bytes(b"LANG=C\0")

                def after_delay():
                    self.assertNotIn(role + " readyz", self.events.read_text())
                    if self.elapsed >= 0.5:
                        finish()

                self.invoke("apply", on_wait=after_delay)
                self.assertGreaterEqual(self.elapsed, 0.5)
                self.assertEqual(self.writes, ["start control", "start worker", "enable control", "enable worker"])

    def test_SEC01_launch_rejects_changed_identity_or_real_override_before_probe(self):
        launcher = self.helper.SYSTEMD / "systemd-executor"
        for role in self.helper.ROLES:
            for fault in ("pid", "invocation", "stopped", "environment"):
                with self.subTest(role=role, fault=fault), self.launching(role, launcher) as (env, finish):
                    def replace():
                        self.assertTrue((env.parent / "exe").samefile(launcher), "retried an invalid service")
                        finish()
                        if fault == "pid":
                            self.write(role + ".pid", "234" if role == "control" else "235")
                        elif fault == "invocation":
                            self.write(role + ".override", "InvocationID=" + "a" * 32)
                        elif fault == "stopped":
                            (self.root / (role + ".pid")).unlink()
                        else:
                            env.write_bytes(env.read_bytes() + b"FVPN_MIGRATE_ON_START=TEST-ONLY-PRIVATE\0")

                    message = self.invoke("apply", 1, on_wait=replace)
                    self.assertIn("environment" if fault == "environment" else "changed", message)
                    self.assertNotIn(role + " readyz", self.calls)
                    self.assertEqual(self.writes, ["start control"] if role == "control" else
                                     ["start control", "start worker"])

    def test_SEC01_launch_wait_is_bounded_and_only_for_new_systemd_children(self):
        impostor = self.write("systemd")
        launcher = self.helper.SYSTEMD / "systemd-executor"
        for role in self.helper.ROLES:
            wrong_role = self.helper.BIN / ("fvpn-worker" if role == "control" else "fvpn-control")
            for image in (impostor, wrong_role, launcher):
                with self.subTest(role=role, image=image.name), self.launching(role, image):
                    message = self.invoke("apply", 1)
                    self.assertNotIn(role + " readyz", self.calls)
                    self.assertEqual(self.writes, ["start control"] if role == "control" else
                                     ["start control", "start worker"])
                    if image == launcher:
                        self.assertIn(role + " launch timed out", message)
                        self.assertGreater(self.elapsed, 0)
                        self.assertLessEqual(self.elapsed, 2.01)
                    else:
                        self.assertEqual(self.elapsed, 0)
                    for action in ("status", "preflight", "apply"):
                        self.invoke(action, 1)
                        self.assertEqual(self.elapsed, 0)
                        self.assertEqual(self.writes, [])

    def test_SEC01_bootstrap_uses_only_preflight_inputs(self):
        template = Path("packaging/distribution/build.sh").read_text()
        lines = [line for line in template.splitlines() if " remove-default-policy" in line]
        self.assertEqual(len(lines), 2)
        binary = self.helper.BIN / "fvpn-netbird-bootstrap"
        for line in lines:
            self.assertIn("/usr/local/bin/fvpn-netbird-bootstrap", line)
            command = line.replace("/etc/fvpn", shlex.quote(str(self.root)))
            command = command.replace("/usr/local/bin/fvpn-netbird-bootstrap", shlex.quote(str(binary)))
            result = subprocess.run(["/bin/bash", "-ec", command + '\ntest "$PWD" = "$PATH"'],
                                    cwd=self.helper.BIN, capture_output=True, timeout=5,
                                    env=dict(PATH=str(self.helper.BIN), FVPN_NODES_CONFIG_FILE="stale",
                                             FVPN_DATABASE_URL_FILE="stale", PGSERVICE="stale", HTTPS_PROXY="stale"))
            self.assertEqual(result.returncode, 0)
        self.assertEqual(self.events.read_text().splitlines(), ["bootstrap", "bootstrap"])

    def test_SEC01_reject_manager_overrides_before_checks_and_start(self):
        for key in ("FVPN_MIGRATE_ON_START", "FVPN_MEMBERS_CONFIG_FILE", "PGSERVICE", "HTTPS_PROXY"):
            marker = self.write("manager", "LANG=C\n" + key + "=TEST-ONLY-PRIVATE")
            self.assertIn("environment", self.invoke("preflight", 1))
            self.assertFalse(any("-check-" in call for call in self.calls))
            marker.unlink()
        for file in ("manager.fail", "manager", "manager.late"):
            marker = self.write(file, "invalid" if file == "manager" else "FVPN_MIGRATE_ON_START=TEST-ONLY-PRIVATE")
            self.assertIn("environment", self.invoke("apply", 1))
            self.assertEqual(self.writes, [])
            marker.unlink()
        self.write("manager", "LANG=C\nOTHER=FVPN_MEMBERS_CONFIG_FILE")
        self.write("manager.start", "FVPN_MEMBERS_CONFIG_FILE=TEST-ONLY-PRIVATE")
        self.assertIn("environment", self.invoke("apply", 1))
        self.assertEqual(self.writes, ["start control"])

    def test_SEC01_reject_loaded_unit_and_previously_inherited_overrides(self):
        for prop in ("Environment", "EnvironmentFiles", "PassEnvironment", "UnsetEnvironment", "PAMName"):
            marker = self.write("worker.override", prop + "=TEST-ONLY-PRIVATE")
            self.invoke("apply", 1)
            self.assertEqual(self.writes, [])
            marker.unlink()
        self.invoke("apply")
        env = self.root / "proc/123/environ"
        env.write_bytes(env.read_bytes() + b"FVPN_MEMBERS_CONFIG_FILE=TEST-ONLY-PRIVATE\0")
        for action in ("status", "preflight", "apply"):
            self.assertIn("environment", self.invoke(action, 1))
            self.assertEqual(self.writes, [])
        env.unlink()
        self.invoke("status", 1)

    def test_SEC01_direct_check_drops_root_groups(self):
        h = self.helper
        with (patch("pwd.getpwnam") as account, patch("grp.getgrnam") as group,
              patch("os.getgrouplist", return_value=[42, 43]) as groups, patch("subprocess.run") as run):
            account.return_value.pw_uid = 41
            group.return_value.gr_gid = 42
            h.check("worker", "-check-connections")
            args, options = run.call_args
            self.assertEqual(args[0], [h.BIN / "fvpn-worker", "-config", h.CONFIG / "control.json",
                                       "-check-connections"])
            account.assert_called_once_with("fvpn")
            group.assert_called_once_with("fvpn")
            groups.assert_called_once_with("fvpn", 42)
            self.assertEqual((options["user"], options["group"], options["extra_groups"]), (41, 42, [42, 43]))
            self.assertEqual(options["env"], {"FVPN_DATABASE_URL_FILE": str(h.CONFIG / "secrets/database-worker.url"),
                                              "FVPN_METRICS_ADDRESS": "127.0.0.1:9092"})
            groups.return_value = [0, 42]
            with self.assertRaises(h.Refusal):
                h.check("control", "-check-config")
            account.side_effect = KeyError
            with self.assertRaises(h.Refusal):
                h.check("control", "-check-config")
            run.assert_called_once()

    def test_timed_out_check_is_reaped_before_unlock(self):
        slow = self.write("worker-check-connections.slow")
        run = self.helper.run
        popen = subprocess.Popen
        children = []

        def track(*args, **kwargs):
            children.append(popen(*args, **kwargs))
            return children[-1]

        def bounded(command, failure, timeout=30, **kwargs):
            if "-check-connections" not in command or "fvpn-worker" not in str(command):
                return run(command, failure, timeout, **kwargs)
            try:
                return run(command, failure, 0.3, **kwargs)
            finally:
                pid = int((self.root / "slow.pid").read_text())
                self.assertEqual(children[-1].pid, pid)
                self.assertEqual(children[-1].returncode, -signal.SIGKILL)
                with self.assertRaises(ChildProcessError):
                    os.waitpid(pid, os.WNOHANG)
                fd = os.open(self.root, os.O_RDONLY)
                try:
                    with self.assertRaises(BlockingIOError):
                        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
                finally:
                    os.close(fd)

        with patch("subprocess.Popen", track), patch.object(self.helper, "run", bounded):
            self.assertIn("timed out", self.invoke("apply", 1))
        self.assertEqual(self.writes, [])
        slow.unlink()
        self.invoke("preflight")

    def test_API01_both_services_need_fresh_evidence_before_enable(self):
        for fault, effect, reason in (("unavailable", "control.readyz.code", "control /readyz needs HTTP 200"),
                                      ("shadow", "control.metrics.body", "shadow mode unconfirmed"),
                                      ("pending", "worker.readyz.code", "202"),
                                      ("restart-control", "control.change", "control changed"),
                                      ("restart-worker", "worker.change", "worker changed")):
            for role in self.helper.ROLES:
                (self.root / (role + ".pid")).unlink(missing_ok=True)
            marker = self.write("after-worker", fault)
            self.assertIn(reason, self.invoke("apply", 1))
            self.assertEqual(self.writes, ["start control", "start worker"])
            marker.unlink()
            (self.root / effect).unlink()
        self.invoke("apply")
        self.assertEqual(self.writes, ["enable control", "enable worker"])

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
        observed = ["show control", "show worker", "manager"]
        self.assertEqual(self.calls, observed)
        checks = ["control -check-config", "worker -check-config",
                  "control -check-connections", "worker -check-connections"]
        self.invoke("preflight")
        self.assertEqual(self.calls, observed + checks + observed)
        self.invoke("apply")
        self.assertEqual(self.writes, ["start control", "start worker", "enable control", "enable worker"])
        self.assertEqual(self.calls[3:7], checks)
        self.assertLess(self.calls.index("control metrics"), self.calls.index("start worker"))
        self.assertLess(self.calls.index("worker metrics"), self.calls.index("enable control"))
        enabled = self.calls.index("enable control")
        self.assertEqual(self.calls[enabled-7:enabled], ["control readyz", "control metrics",
                                                       "worker readyz", "worker metrics", *observed])
        self.assertIn("Central services ready", self.invoke("status"))
        self.assertNotIn("control -check-config", self.calls)
        self.invoke("apply")
        self.assertEqual(self.writes, [])
        self.assertFalse(any("-check-connections" in c for c in self.calls))
        for role in ("worker", "control"):
            (self.root / (role + ".pid")).unlink()
        self.invoke("apply")
        self.assertEqual(self.writes, ["start control", "start worker"])
        self.assertEqual(self.calls[3:7], checks)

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
