"""Check task ownership before the foreground NetBird lab can call Docker."""

import os
from pathlib import Path
import subprocess
import tempfile
import time
import unittest


def isolated_locks(directory):
    # Keep the real cross-process bind semantics without contending with
    # live labs or test suites running in other worktrees.
    (Path(directory) / "sitecustomize.py").write_text(r"""
import socket
from pathlib import Path

original = socket.socket.bind
def bind(self, address):
    if isinstance(address, str) and address.startswith("\0fvpn-netlab-"):
        address += Path(__file__).parent.name
    return original(self, address)
socket.socket.bind = bind
""")
    return str(directory)


class LabPrefix(unittest.TestCase):
    def stub_tools(self, directory, tools):
        for tool in tools:
            stub = Path(directory) / tool
            stub.write_text("""#!/bin/sh
echo called >> "$LOG"
if [ "$1" = network ] && [ "$2" = create ]; then printf '%064d' 1; fi
if [ "$1" = run ]; then
    while [ "$#" -gt 1 ]; do
        if [ "$1" = --name ]; then echo "run $2" >> "$LOG"; fi
        if [ "$1" = --cidfile ]; then printf '%064d' 2 > "$2"; fi
        shift
    done
fi
""")
            stub.chmod(0o700)

    def test_real_netbird_make_prefix(self):
        root = Path(__file__).resolve().parents[3]
        scratch = root / ".agent/tmp"
        scratch.mkdir(parents=True, exist_ok=True)
        with tempfile.TemporaryDirectory(dir=scratch) as d:
            log = Path(d) / "calls"
            self.stub_tools(d, ("docker", "go"))
            # Start with no inherited Make options, task or lab prefix.
            env = dict(LOG=str(log), TMPDIR=d, PYTHONPATH=isolated_locks(d),
                       PATH=d + os.pathsep + os.environ["PATH"])
            task = "FVPN_TASK_ID=test-task"
            cases = (
                ([], {}, "fvpn-w1-netlab-real"),
                ([task], {}, "fvpn-test-task-real"),
                ([task, "FVPN_LAB_PREFIX=fvpn-test-task-custom"], {}, "fvpn-test-task-custom"),
                ([task, "FVPN_LAB_PREFIX=fvpn-other-real"], {}, None),
                ([task], {"FVPN_LAB_PREFIX": "fvpn-test-task-env"}, "fvpn-test-task-env"),
                ([task], {"FVPN_LAB_PREFIX": "fvpn-other-env"}, None),
            )
            for makefile in ("mk/netlab.mk", "Makefile"):
                for args, overrides, expected in cases:
                    with self.subTest(makefile=makefile, args=args, overrides=overrides):
                        log.write_text("")
                        result = subprocess.run(
                            ["make", "-f", makefile, "netlab-real-netbird", *args],
                            cwd=root, env={**env, **overrides}, capture_output=True,
                            text=True, timeout=10)
                        if expected is None:
                            self.assertNotEqual(result.returncode, 0)
                            self.assertIn("requires an isolated", result.stderr)
                            self.assertEqual(log.read_text(), "")
                        else:
                            self.assertEqual(result.returncode, 0, result.stderr)
                            self.assertIn("run " + expected, log.read_text().splitlines())

    def test_only_this_task_can_launch_a_named_lab(self):
        root = Path(__file__).resolve().parents[3]
        scratch = root / ".agent/tmp"
        scratch.mkdir(parents=True, exist_ok=True)
        with tempfile.TemporaryDirectory(dir=scratch) as d:
            self.stub_tools(d, ("docker", "make", "go"))
            for prefix, accepted in (
                ("fvpn-test-task-real", True),
                ("fvpn-another-task-real", False),
                ("fvpn-test-task-", False),
                ("fvpn-test-task-real other", False),
                ("fvpn-test-task-down/..", False),
            ):
                output = Path(d) / "log"
                output.write_text("")
                result = subprocess.run(
                    ["bash", "tests/netlab/scripts/gates.sh", "lab"], cwd=root,
                    env=dict(os.environ, FVPN_TASK_ID="test-task", FVPN_LAB_PREFIX=prefix,
                             LOG=str(output), PYTHONPATH=isolated_locks(d),
                             PATH=d + os.pathsep + os.environ["PATH"]),
                    capture_output=True, timeout=10)
                self.assertEqual(result.returncode == 0, accepted, prefix)
                self.assertEqual(bool(output.read_text()), accepted, prefix)


ROOT = Path(__file__).resolve().parents[3]
CID = "a" * 64


class GateOwnership(unittest.TestCase):
    def setUp(self):
        base = ROOT / ".agent/tmp"
        base.mkdir(parents=True, exist_ok=True)
        temp = tempfile.TemporaryDirectory(dir=base)
        self.addCleanup(temp.cleanup)
        self.work = Path(temp.name)
        self.pythonpath = isolated_locks(self.work)
        self.stub("pgrep", 'if [ "$CROWD" = yes ]; then printf "1 gate\\n2 gate\\n3 gate\\n"; fi')
        self.stub("sleep", 'exit 1')  # Never sleep through the old pgrep loop.
        self.stub("go", 'echo go >> "$LOG"; test "$FAIL" != go')
        self.stub("make", 'echo make >> "$LOG"; test "$FAIL" != make')
        self.stub("docker", """
case "$1" in
    build)
        while [ "$1" != -t ]; do shift; done
        echo "build $2" >> "$LOG"
        ;;
    network)
        if [ "$2" = create ]; then printf '%064d\\n' 1; fi
        ;;
    run)
        echo run >> "$LOG"
        if [ "$FAIL" = run ]; then exit 1; fi
        while [ "$#" -gt 1 ]; do
            if [ "$1" = --cidfile ]; then
                echo "$CID" > "$2"
                if [ "$FAIL" = start ]; then exit 1; fi
                if [ "$FAIL" = invalid ]; then echo 'invalid-id' > "$2"; fi
            fi
            shift
        done
        echo "$CID"
        ;;
    exec)
        echo exec >> "$LOG"
        # Later commands must not be able to redirect cleanup.
        if [ "$FAIL" = exec ]; then printf '%064d' 3 > "$TMPDIR/container.id"; fi
        if [ "$HOLD" = yes ]; then
            while [ ! -e "$LOG.release" ]; do /bin/sleep 0.05; done
        fi
        test "$FAIL" != exec
        ;;
    rm|rmi) echo "$*" >> "$LOG" ;;
esac
""")

    def stub(self, name, body):
        path = self.work / name
        path.write_text("#!/bin/sh\n" + body + "\n")
        path.chmod(0o700)

    def start(self, name, task=None, mode="real-netbird", **options):
        log = self.work / name
        log.touch()
        env = dict(PATH=str(self.work) + os.pathsep + os.environ["PATH"],
                   TMPDIR=str(self.work), PYTHONPATH=self.pythonpath,
                   LOG=str(log), CID=CID, **options)
        if task:
            env["FVPN_TASK_ID"] = task
        proc = subprocess.Popen(["bash", "tests/netlab/scripts/gates.sh", mode],
                                cwd=ROOT, env=env, stdout=subprocess.DEVNULL,
                                stderr=subprocess.DEVNULL)
        self.addCleanup(proc.wait, timeout=10)
        self.addCleanup(Path(str(log) + ".release").touch)
        return proc, log

    def wait_for_exec(self, proc, log):
        deadline = time.monotonic() + 10
        while "exec" not in log.read_text().splitlines():
            self.assertIsNone(proc.poll(), "gate exited before acquiring a slot")
            self.assertLess(time.monotonic(), deadline)
            time.sleep(0.02)

    def test_duplicate_prefix_excluded_before_build(self):
        owner, first = self.start("first", HOLD="yes")
        self.wait_for_exec(owner, first)
        other, second = self.start("second", FAIL="run")
        self.assertNotEqual(other.wait(timeout=5), 0)
        self.assertEqual(second.read_text(), "")
        self.assertIsNone(owner.poll())

    def test_cleanup_only_owns_acquired_ids_and_tags(self):
        images = set()
        for mode in ("real-netbird", "lab"):
            for failure in (("go" if mode == "real-netbird" else "make"), "run", "start", "invalid", "exec", ""):
                with self.subTest(mode=mode, failure=failure):
                    proc, log = self.start(mode + failure, mode=mode, FAIL=failure)
                    self.assertEqual(proc.wait(timeout=10) == 0, not failure)
                    calls = log.read_text().splitlines()
                    removed = [line for line in calls if line.startswith("rm ")]
                    self.assertEqual(removed, ["rm -fv " + CID] if failure in ("start", "exec", "") else [])
                    built = {line.split()[1] for line in calls if line.startswith("build ")}
                    self.assertFalse(images & built, "image tag reused across invocations")
                    images.update(built)
                    cleaned = {tag for line in calls if line.startswith("rmi ") for tag in line.split()[1:]}
                    self.assertEqual(cleaned, built)

    def test_only_holders_count_toward_two_slots(self):
        first, a = self.start("a", "test-a", HOLD="yes", CROWD="yes")
        second, b = self.start("b", "test-b", HOLD="yes", CROWD="yes")
        self.wait_for_exec(first, a)
        self.wait_for_exec(second, b)
        waiting, c = self.start("c", "test-c", CROWD="yes")
        full, d = self.start("d", "test-d", FVPN_LAB_SLOT_WAIT_SECONDS="1")
        self.assertNotEqual(full.wait(timeout=5), 0)
        self.assertEqual(d.read_text(), "")
        self.assertIsNone(waiting.poll())
        self.assertEqual(c.read_text(), "")
        Path(str(a) + ".release").touch()
        self.assertEqual(first.wait(timeout=10), 0)
        self.assertEqual(waiting.wait(timeout=10), 0)
        self.assertIn("exec", c.read_text().splitlines())
        self.assertIsNone(second.poll())
