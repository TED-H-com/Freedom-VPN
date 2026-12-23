"""Check the inner checksum list independently of the signed archive digest."""

import hashlib
import io
from pathlib import Path
import runpy
import tarfile
import tempfile
import unittest

checker = runpy.run_path(str(Path(__file__).with_name("check-bundles.py")))


class CentralChecksums(unittest.TestCase):
    def test_checked_server_files(self):
        revision = "0" * 40
        files = dict.fromkeys(checker["REQUIRED"], b"TEST ONLY")
        files["server/REVISION"] = (revision + "\n").encode()
        files["server/portal/assets/main.js"] = b"// TEST ONLY"
        for name in checker["BINARIES"]:
            files[name] = b"\x7fELF\x02\x01" + bytes(12) + b"\x3e\x00TEST ONLY"
        lines = [f"{hashlib.sha256(files[name]).hexdigest()}  {name[7:]}\n"
                 for name in sorted(checker["BINARIES"] | checker["UNITS"])]
        with tempfile.TemporaryDirectory() as work:
            archive = Path(work) / "server.tar.gz"

            def check(manifest):
                files["server/central.sha256"] = "".join(manifest).encode()
                with tarfile.open(archive, "w:gz") as tar:
                    for name, data in files.items():
                        member = tarfile.TarInfo(name)
                        member.size = len(data)
                        member.mode = 0o755 if name in checker["BINARIES"] else 0o644
                        tar.addfile(member, io.BytesIO(data))
                checker["check_server"](archive, revision, "amd64")

            check(lines)
            for name in ('server/bin/fvpn-labcontrol', 'server/vault.key',
                         'server/portal/assets/mockServiceWorker.js'):
                with self.subTest(name=name), self.assertRaisesRegex(ValueError, 'unexpected'):
                    files[name] = b'TEST ONLY'
                    check(lines)
                del files[name]
            for bad in (lines[1:], lines[:-1], lines + lines[:1]):
                with self.assertRaisesRegex(ValueError, "central checksums"):
                    check(bad)
            files["server/systemd/fvpn-worker.service"] += b"changed"
            with self.assertRaisesRegex(ValueError, "central checksums"):
                check(lines)
