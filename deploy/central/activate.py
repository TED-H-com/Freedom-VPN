"""TEST ONLY first start of the packaged central services on an isolated Linux host."""

import argparse
import fcntl
import grp
import json
import os
from pathlib import Path
import pwd
import re
import subprocess
import sys
import time
from typing import NamedTuple

CONFIG = Path("/etc/fvpn")
BIN = Path("/usr/local/bin")
UNITS = Path("/etc/systemd/system")
SYSTEMD = Path("/usr/lib/systemd")
PROC = Path("/proc")
SHIPPED = Path(__file__).resolve().parent / "systemd"
PATH = "/usr/sbin:/usr/bin:/sbin:/bin"
ROLES = ("control", "worker")
METRICS = {"control": "127.0.0.1:9091", "worker": "127.0.0.1:9092"}
ATTEMPTS = 15

PLAN = """TEST ONLY plan. No checks or changes.
1. Follow START.txt through settings and reload the installed systemd units.
2. Run preflight --control-host NAME. Both units must pass -check-config as fvpn.
   Stopped units must pass -check-connections. Running units need fresh probes.
3. Verify Step 12 removed the NetBird Default policy and no policy uses All.
4. Run apply --control-host NAME --confirm-test-only --default-policy-removed.
   Repeat preflight, start control, verify TLS /readyz and shadow metrics,
   then start and check worker. Enable both after read-back. Skip running units.
5. Run status --control-host NAME. Finish Step 12 manually. Keep exits unpublished."""


class Refusal(Exception):
    """Only fixed service and stage names may appear in an operator diagnostic."""


class Unit(NamedTuple):
    pid: int
    enabled: bool
    invocation: str


class Parser(argparse.ArgumentParser):
    def error(self, message):
        # argparse's default diagnostic may repeat arbitrary input.
        self.print_usage(sys.stderr)
        self.exit(2, "Invalid arguments. See --help. Never pass credentials.\n")


def arguments(argv):
    parser = Parser(description=__doc__, allow_abbrev=False)
    parser.add_argument("action", choices=("dry-run", "status", "preflight", "apply"))
    parser.add_argument("--control-host", help="control certificate DNS name for port 8443 on loopback")
    parser.add_argument("--ca-file", type=Path, default=CONFIG / "certs/server-ca.pem",
                        help="absolute server CA path (default /etc/fvpn/certs/server-ca.pem)")
    parser.add_argument("--confirm-test-only", action="store_true",
                        help="confirm isolated test providers and data, no members or queued exit changes")
    parser.add_argument("--default-policy-removed", action="store_true", help="confirm Step 12 NetBird policy read-back")
    args = parser.parse_args(argv)
    host = args.control_host or ""
    if args.action != "dry-run" and (not host or len(host) > 253 or any(
            not re.fullmatch(r"[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?", label)
            for label in host.split("."))):
        parser.exit(2, "Supply --control-host NAME using the control certificate DNS name only.\n")
    if not args.ca_file.is_absolute():
        parser.exit(2, "Use an absolute --ca-file path.\n")
    if args.action == "apply" and not (args.confirm_test_only and args.default_policy_removed):
        parser.exit(2, "Apply requires --confirm-test-only and --default-policy-removed after Step 12 verification.\n")
    return args


def run(command, failure, timeout=30, *, env=None, **credentials):
    # No shell, inherited service overrides, proxy settings or child diagnostics.
    if env is None:
        env = {"PATH": PATH, "LC_ALL": "C"}
    try:
        return subprocess.run(command, cwd=CONFIG, env=env, **credentials,
                              stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                              check=True, timeout=timeout).stdout
    except subprocess.TimeoutExpired:
        raise Refusal("Command timed out. " + failure) from None
    except (OSError, subprocess.SubprocessError):
        raise Refusal(failure) from None


def settings(path):
    # The Go checks own validation. Read only the extra staging constraints here.
    # Go accepts case-insensitive field names. Refuse ambiguous spellings.
    def fields(pairs):
        obj = {}
        for key, value in pairs:
            if key != key.casefold() or key in obj:
                raise ValueError
            obj[key] = value
        return obj

    try:
        if not path.is_file():
            raise ValueError
        with path.open("rb") as src:
            raw = src.read((1 << 20) + 1)
        if len(raw) <= 1 << 20:
            obj = json.loads(raw.decode(), object_pairs_hook=fields)
            if isinstance(obj, dict):
                return obj
    except (ValueError, OSError, RecursionError):
        pass
    raise Refusal(f"Check {path.name} in Step 10. Use a regular JSON file with unique lowercase fields.")


def staging(args):
    config = settings(CONFIG / "control.json")
    if config.get("migrate_on_start", False) is not False:
        raise Refusal("Set migrate_on_start=false and complete migrations and grants in Step 4.")
    if (config.get("public_address", ":8443") not in (":8443", "0.0.0.0:8443", "127.0.0.1:8443")
            or config.get("metrics_address", METRICS["control"]) != METRICS["control"]):
        raise Refusal("Use the START.txt listener layout. Control must answer locally on 8443 and 9091.")
    policy = CONFIG / "policies.json"
    if (config.get("policies_config_file") not in (str(policy), policy.name)
            or settings(policy).get("fup_mode") != "shadow"):
        raise Refusal("Use /etc/fvpn/policies.json with fup_mode=shadow in Step 10.")
    if not args.ca_file.is_file():
        raise Refusal("Install the Step 7 server CA or specify --ca-file.")


def role_environment(role):
    env = {"FVPN_DATABASE_URL_FILE": f"{CONFIG}/secrets/database-{role}.url"}
    if role == "worker":
        env["FVPN_METRICS_ADDRESS"] = METRICS[role]
    return env


def service_credentials():
    try:
        uid = pwd.getpwnam("fvpn").pw_uid
        gid = grp.getgrnam("fvpn").gr_gid
        groups = os.getgrouplist("fvpn", gid)
    except (KeyError, OSError):
        raise Refusal("Check the fvpn service account and group in START.txt.") from None
    if not uid or not gid or 0 in groups:
        raise Refusal("Use an unprivileged fvpn service account and group.")
    return {"user": uid, "group": gid, "extra_groups": groups}


def check(role, flag):
    binary = BIN / ("fvpn-" + role)
    print(f"Checking {role} {flag} as fvpn", flush=True)
    # Run the Go binary directly so subprocess.run kills and reaps the check
    # itself on timeout, before the enclosing activation lock is released.
    output = run([binary, "-config", CONFIG / "control.json", flag],
                 f"{role} {flag} failed. Use its manual START.txt check as fvpn to diagnose locally.",
                 180, env=role_environment(role), **service_credentials())
    if flag == "-check-config":
        try:
            report = json.loads(output)
        except (ValueError, RecursionError):
            report = None
        if not isinstance(report, dict) or report.get("billing_live") is not False:
            raise Refusal(f"{role} did not confirm live_mode=false. Check Step 9 and the installed build.")


def affects_checks(name):
    return (name.startswith((b"FVPN_", b"PG", b"SSL_CERT_"))
            or name.upper() in (b"HTTP_PROXY", b"HTTPS_PROXY", b"NO_PROXY"))


def manager_environment():
    # Global service defaults and IPC overrides are separate from PID 1's
    # own environment (PassEnvironment). Never evaluate or display values.
    failure = ("Cannot confirm a clean systemd service environment. Check global overrides privately. "
               "After changes stop worker then control and repeat preflight.")
    block = run(["systemctl", "show-environment"], failure)
    for line in block.splitlines():
        name, sep, _ = line.partition(b"=")
        if not sep or not re.fullmatch(rb"[A-Za-z_][A-Za-z_0-9]*", name) or affects_checks(name):
            raise Refusal(failure)


def unit_environment(role, info, pid, starting):
    """Return False only for a newly requested unit still in systemd before exec."""
    expected = sorted(f"{key}={value}" for key, value in role_environment(role).items())
    if (sorted(info["Environment"].split()) != expected
            or any(info.get(key) for key in ("EnvironmentFiles", "PassEnvironment", "UnsetEnvironment", "PAMName"))):
        raise Refusal(f"Unexpected {role} environment. Restore the packaged units and run systemctl daemon-reload.")
    if pid:
        # A running service may have inherited overrides since removed.
        failure = (f"Cannot verify the running {role} executable or environment. Stop worker then control, "
                   "check overrides privately and repeat preflight.")
        try:
            process = PROC / str(pid)
            image = (process / "exe").stat()
            if not os.path.samestat(image, (BIN / ("fvpn-" + role)).stat()):
                if starting and any(os.path.samestat(image, (SYSTEMD / name).stat())
                                    for name in ("systemd", "systemd-executor")):
                    return False
                raise Refusal(failure)
            entries = (process / "environ").read_bytes().split(b"\0")
            if not os.path.samestat(image, (process / "exe").stat()):
                raise Refusal(failure)
        except OSError:
            raise Refusal(failure) from None
        actual = sorted(entry for entry in entries if affects_checks(entry.partition(b"=")[0]))
        if actual != [item.encode() for item in expected]:
            raise Refusal(failure)
    return True


def unit_snapshot(role, starting, timeout=30):
    name = f"fvpn-{role}.service"
    failure = f"Cannot verify {name}. Check the installed unit, drop-ins and systemctl daemon-reload."
    props = ("LoadState,FragmentPath,DropInPaths,NeedDaemonReload,ActiveState,MainPID,InvocationID,UnitFileState,"
             "Environment,EnvironmentFiles,PassEnvironment,UnsetEnvironment,PAMName")
    result = run(["systemctl", "show", "--all", "--property=" + props, name], failure, timeout)
    try:
        info = dict(line.split("=", 1) for line in result.decode().splitlines())
        installed = UNITS / name
        if (info["LoadState"] != "loaded" or info["NeedDaemonReload"] != "no"
                or info["FragmentPath"] != str(installed) or info["DropInPaths"]
                or info["UnitFileState"] not in ("enabled", "disabled")
                or not installed.is_file() or installed.read_bytes() != (SHIPPED / name).read_bytes()):
            raise Refusal(failure)
        pid = int(info["MainPID"])
        if info["ActiveState"] == "failed":
            raise Refusal(f"{name} failed. Inspect its journal, fix the cause and run systemctl reset-failed {name}.")
        invocation = info["InvocationID"] if pid else ""
        if (pid < 0 or pid == 1 or info["ActiveState"] != ("active" if pid else "inactive")
                or pid and (not re.fullmatch("[0-9a-f]{32}", invocation) or invocation == "0" * 32)):
            raise Refusal(f"{name} state is uncertain. Wait for jobs to settle and retry status.")
        state = Unit(pid, info["UnitFileState"] == "enabled", invocation)
        return state, unit_environment(role, info, pid, starting)
    except (KeyError, OSError, ValueError):
        raise Refusal(failure) from None


def unit(role, *, starting=False):
    state, executed = unit_snapshot(role, starting)
    if executed:
        return state
    # Type=simple can report a successful start before exec. Follow only
    # this PID and systemd invocation, with one deadline for all rechecks.
    remaining = 2
    deadline = time.monotonic() + remaining
    while remaining > 0:
        time.sleep(min(0.05, remaining))
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            break
        current, executed = unit_snapshot(role, starting, remaining)
        if current != state:
            raise Refusal(f"{role} changed during launch. Inspect its journal and retry status.")
        remaining = deadline - time.monotonic()
        if executed and remaining > 0:
            return state
    raise Refusal(f"{role} launch timed out. Inspect its journal and retry status.")


def fetch(url, label, *options):
    # --disable must come first to ignore .curlrc. No redirects or proxy.
    raw = run(["curl", "--disable", "--silent", "--noproxy", "*", "--max-time", "3",
               "--max-filesize", "4194304", "--write-out", "\\n%{http_code}", *options, url],
              f"{label} unreachable. Check listeners, TLS name and server CA.", 5)
    body, sep, code = raw.rpartition(b"\n")
    if code == b"202":
        raise Refusal(f"{label} returned HTTP 202. Still pending.")
    if not sep or code != b"200":
        raise Refusal(f"{label} needs HTTP 200. Check the unit journal and database.")
    return body


def probe(role, args):
    local = "http://" + METRICS[role]
    if role == "control":
        reply = fetch(f"https://{args.control_host}:8443/readyz", "control /readyz",
                      "--connect-to", ":8443:127.0.0.1:8443", "--cacert", args.ca_file)
        engines = ("policies", "usage")
    else:
        reply = fetch(local + "/readyz", "worker /readyz")
        engines = ("policies",)
    if reply != (b"ready\n" if role == "control" else b""):
        raise Refusal(f"Unexpected {role} /readyz response. Verify the listener and installed build.")
    metrics = fetch(local + "/metrics", role + " /metrics")
    actual = [line for line in metrics.splitlines() if line.startswith(b"fvpn_fup_mode_override{")]
    expected = [f'fvpn_fup_mode_override{{engine="{engine}",mode="{mode}"}} {int(mode == "shadow")}'.encode()
                for engine in engines for mode in ("none", "shadow", "enforce")]
    if sorted(actual) != sorted(expected):
        raise Refusal(f"{role} shadow mode unconfirmed. Check Step 10 and restart both units after edits.")


def unchanged(states):
    for role, state in states.items():
        if unit(role) != state:
            raise Refusal(f"{role} changed during read-back. Inspect its journal and retry status.")
    manager_environment()


def ready(role, args, state, attempts=1):
    if not state.pid:
        raise Refusal(f"{role} is stopped. Run preflight before apply.")
    for attempt in range(attempts):
        try:
            probe(role, args)
            break
        except Refusal:
            if attempt + 1 == attempts:
                raise
            time.sleep(1)
    print(f"Observed {role} active, /readyz HTTP 200 and shadow mode")


def observe():
    states = {role: unit(role) for role in ROLES}
    manager_environment()
    for role, state in states.items():
        print(f"Observed {role} {'active' if state.pid else 'inactive'}, {'enabled' if state.enabled else 'disabled'}")
    return states


def verify_pair(args, states):
    for role in ROLES:
        ready(role, args, states[role])
    unchanged(states)


def status(args):
    states = observe()
    verify_pair(args, states)
    if not all(state.enabled for state in states.values()):
        raise Refusal("Startup at boot is disabled. Review prerequisites and resume with apply.")
    print("Central services ready and enabled. Continue Step 12 checks. Keep exits unpublished.")


def activate(args):
    print("1. Check staging settings and installed units")
    staging(args)
    before = observe()
    if before["worker"].pid and not before["control"].pid:
        raise Refusal("Worker is running without control. Stop worker and investigate before retrying.")
    print("2. Check local files and test payment mode")
    for role in ROLES:
        check(role, "-check-config")
    print("3. Check connections for stopped units and probe running units")
    for role in ROLES:
        if before[role].pid:
            print(f"{role} already owns its ports. Checking readiness without -check-connections.")
            ready(role, args, before[role])
        else:
            check(role, "-check-connections")
    unchanged(before)
    if args.action == "preflight":
        print("Preflight passed. Verify Step 12 NetBird policy removal before apply. No units changed.")
        return

    print("4. Start missing units in order and verify each")
    running = before.copy()
    for role in ROLES:
        if not running[role].pid:
            print(f"Requesting {role} start", flush=True)
            run(["systemctl", "start", f"fvpn-{role}.service"], f"Check the {role} start job and unit journal.")
            running[role] = unit(role, starting=True)
        ready(role, args, running[role], ATTEMPTS)
        # A peer can restart while this service is coming up. Recheck both
        # before starting worker and again before making startup persistent.
        unchanged(running)

    print("5. Enable startup at boot and read back both units")
    missing = [f"fvpn-{role}.service" for role in ROLES if not running[role].enabled]
    if missing:
        # Worker startup and retries may have made the control probe stale.
        verify_pair(args, running)
        run(["systemctl", "enable", *missing], "Enablement uncertain. Check systemctl is-enabled for both units.")
    status(args)


def main(argv):
    args = arguments(argv)
    if args.action == "dry-run":
        print(PLAN)
        return 0
    print("TEST ONLY central services. Keep public access closed.")
    try:
        if os.geteuid() != 0:
            raise Refusal("Run as root on the isolated staging host.")
        if args.action == "status":
            status(args)
        else:
            # Serialize checks that bind ports and activation without a state file.
            fd = os.open(CONFIG, os.O_RDONLY | os.O_DIRECTORY)
            try:
                fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
                activate(args)
            finally:
                os.close(fd)
        return 0
    except Refusal as err:
        print("Cannot proceed.", err, file=sys.stderr)
    except BlockingIOError:
        print("Another preflight or apply is running. Wait for it to finish.", file=sys.stderr)
    except OSError:
        print("Check /etc/fvpn and file permissions on this host.", file=sys.stderr)
    except KeyboardInterrupt:
        print("Interrupted. A systemd job may still be running.", file=sys.stderr)
    print("Units may still be running. Keep access closed. Check status, repair and repeat apply to resume.",
          file=sys.stderr)
    return 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
