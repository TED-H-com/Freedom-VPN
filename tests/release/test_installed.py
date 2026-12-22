"""TEST ONLY offline checks of an installed desktop client report."""

import json
from pathlib import Path
import subprocess
import unittest
from unittest.mock import patch

import installed

URL = "https://management.example.invalid"


class InstalledClient(unittest.TestCase):
    def test_local_report_and_identity(self):
        for system in ("Windows", "Darwin"):
            with self.subTest(system), patch("platform.system", return_value=system), \
                    patch("platform.machine", return_value="ARM64"), \
                    patch.object(installed, "run") as run:
                management = dict(url=URL + ":443/", connected=True)
                pin = installed.version_pin()
                report = dict(daemonVersion=pin, management=management)
                cli = Path("netbird")

                def check(version=pin):
                    run.side_effect = [subprocess.CompletedProcess([], 0, version.encode(), b""),
                                       subprocess.CompletedProcess([], 0, json.dumps(report).encode(), b"")]
                    return installed.verify(cli, URL)

                self.assertEqual(check(), (system.lower(), "arm64", pin))
                run.assert_called_with(cli, "status", "--json")
                with self.assertRaisesRegex(ValueError, "version"):
                    check("1.0.0")
                report["daemonVersion"] = "1.0.0"
                with self.assertRaisesRegex(ValueError, "daemon"):
                    check()
                report["daemonVersion"] = pin
                for bad in [{"url": 1}, {"connected": False}, {"connected": "true"}, {"url": URL + ".other"},
                            {"url": "http://management.example.invalid"},
                            {"url": "https://user:TEST-ONLY@management.example.invalid"}]:
                    report["management"] = {**management, **bad}
                    with self.assertRaises(ValueError) as caught:
                        check()
                    self.assertNotIn("TEST-ONLY", str(caught.exception))
                    self.assertNotIn("management.example", str(caught.exception))
