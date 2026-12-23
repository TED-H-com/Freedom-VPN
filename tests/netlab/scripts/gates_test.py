"""Check task ownership before the foreground NetBird lab can call Docker."""

import os
from pathlib import Path
import subprocess
import tempfile
import unittest


class LabPrefix(unittest.TestCase):
    def test_real_netbird_make_prefix(self):
        root = Path(__file__).resolve().parents[3]
        scratch = root / ".agent/tmp"
        scratch.mkdir(parents=True, exist_ok=True)
        with tempfile.TemporaryDirectory(dir=scratch) as d:
            log = Path(d) / "calls"
            for tool in ("docker", "go", "pgrep"):
                stub = Path(d) / tool
                stub.write_text("""#!/bin/sh
echo called >> "$LOG"
if [ "$1" = run ]; then
    while [ "$#" -gt 1 ]; do
        if [ "$1" = --name ]; then echo "run $2" >> "$LOG"; fi
        shift
    done
fi
""")
                stub.chmod(0o700)
            # Start with no inherited Make options, task or lab prefix.
            env = dict(LOG=str(log), TMPDIR=d, PATH=d + os.pathsep + os.environ["PATH"])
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
            for tool in ("docker", "make", "pgrep"):
                stub = Path(d) / tool
                stub.write_text('#!/bin/sh\necho called >> "$LOG"\n')
                stub.chmod(0o700)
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
                             LOG=str(output), PATH=d + os.pathsep + os.environ["PATH"]),
                    capture_output=True, timeout=10)
                self.assertEqual(result.returncode == 0, accepted, prefix)
                self.assertEqual(bool(output.read_text()), accepted, prefix)
