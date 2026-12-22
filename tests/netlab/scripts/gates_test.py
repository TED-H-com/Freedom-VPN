"""Check task ownership before the foreground NetBird lab can call Docker."""

import os
from pathlib import Path
import subprocess
import tempfile
import unittest


class LabPrefix(unittest.TestCase):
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
