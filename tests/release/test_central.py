"""Check staged deployment inputs independently of the outer archive digest."""

import hashlib
import io
import json
import os
from pathlib import Path
import runpy
import subprocess
import tarfile
import tempfile
import unittest

checker = runpy.run_path(str(Path(__file__).with_name("check-bundles.py")))
REVISION = "0" * 40
PORTAL = "server/portal/"
EXAMPLES = "server/examples/"
HELPER = "server/activate.py"
SOURCE = Path("deploy/central/activate.py")


def server_files():
    files = dict.fromkeys(checker["REQUIRED"], b"TEST ONLY")
    files[HELPER] = SOURCE.read_bytes()
    files["server/REVISION"] = (REVISION + "\n").encode()
    for name in checker["BINARIES"]:
        files[name] = b"\x7fELF\x02\x01" + bytes(12) + b"\x3e\x00TEST ONLY"
    for name, source in checker["EXAMPLES"].items():
        files[name] = Path(source).read_bytes()
    files[PORTAL + "assets/main.js"] = b"// TEST ONLY"
    files[PORTAL + "index.html"] = Path("apps/portal/index.html").read_bytes().replace(
        b"/src/main.tsx", b"/assets/main.js")
    for name in ("manifest.webmanifest", "favicon.svg"):
        files[PORTAL + name] = (Path("apps/portal/public") / name).read_bytes()
    for name, size in (("icon-192", 192), ("icon-512", 512), ("icon-maskable-512", 512), ("apple-touch-icon", 180)):
        files[PORTAL + name + ".png"] = (b"\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR" + size.to_bytes(4, "big") * 2)
    return files


def checksums(files):
    return [f"{hashlib.sha256(data).hexdigest()}  {name[7:]}\n"
            for name, data in sorted(files.items())
            if name == HELPER or name.startswith(("server/bin/", "server/systemd/", EXAMPLES, PORTAL))]


def write_server(archive, files, manifest=None):
    files["server/central.sha256"] = "".join(checksums(files) if manifest is None else manifest).encode()
    with tarfile.open(archive, "w:gz") as tar:
        for name, data in files.items():
            member = tarfile.TarInfo(name)
            member.size = len(data)
            member.mode = 0o755 if name in checker["BINARIES"] else 0o644
            tar.addfile(member, io.BytesIO(data))


class CentralChecksums(unittest.TestCase):
    def setUp(self):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        self.root = Path(work.name)
        self.files = server_files()

    def check(self, manifest=None):
        archive = self.root / "server.tar.gz"
        write_server(archive, self.files, manifest)
        checker["check_server"](archive, REVISION, "amd64")

    def test_checked_server_files(self):
        lines = checksums(self.files)
        self.check(lines)
        for name in ('server/bin/fvpn-labcontrol', 'server/vault.key', EXAMPLES + 'extra.json',
                     PORTAL + 'mockServiceWorker.js', PORTAL + 'assets/mockServiceWorker.js'):
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, 'unexpected'):
                self.files[name] = b'TEST ONLY'
                self.check(lines)
            del self.files[name]
        for bad in (lines[1:], lines[:-1], lines + lines[:1]):
            with self.assertRaisesRegex(ValueError, "central checksums"):
                self.check(bad)
        with self.assertRaisesRegex(ValueError, "oversize central checksums"):
            self.check(lines + [" " * 4096])
        for name in ("server/systemd/fvpn-worker.service", PORTAL + "assets/main.js", PORTAL + "icon-192.png"):
            self.files[name] += b"changed"
            with self.assertRaisesRegex(ValueError, "central checksums"):
                self.check(lines)
            self.files[name] = self.files[name][:-7]

    def test_even_rehashed_archive_needs_all_examples_and_portal_files(self):
        for name in list(self.files):
            if name.startswith((EXAMPLES, PORTAL)):
                data = self.files.pop(name)
                with self.subTest(name=name), self.assertRaisesRegex(ValueError, "incomplete|reference"):
                    self.check()
                self.files[name] = data
            if name.startswith(EXAMPLES):
                self.files[name] += b"\n"
                with self.subTest(name=name), self.assertRaisesRegex(ValueError, "differs from source"):
                    self.check()
                self.files[name] = data

    def test_activation_helper_is_required_and_matches_source_even_if_rehashed(self):
        del self.files[HELPER]
        with self.assertRaisesRegex(ValueError, "incomplete"):
            self.check()
        self.files[HELPER] = SOURCE.read_bytes() + b"\n"
        with self.assertRaisesRegex(ValueError, "differs from source"):
            self.check()

    def test_reject_credentials_before_comparing_with_source(self):
        for name, data in (("control.json", b'{"oidc_secret":"TEST ONLY"}'),
                           ("dns-relay-exit.json.example", b'{"key_file":"inline"}'),
                           (".env.example", b'API_KEY=inline'),
                           ("members.json", b'{"netbird_token_file":"inline"}'),
                           ("dns.json", b'{"upstreams":["https://user:TEST@example.invalid"]}'),
                           ("portal-site.conf", b'proxy_set_header Authorization "Bearer TEST";'),
                           ("pgbackrest.conf.example", b"# repo1-cipher-pass=unexpected")):
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, "credential"):
                checker["check_example"](EXAMPLES + name, data)

    def test_portal_references_type_and_size(self):
        for file, before, after in (("index.html", b"/assets/main.js", b"/assets/absent.js"),
                                    ("manifest.webmanifest", b"/icon-192.png", b"/missing.png"),
                                    ("manifest.webmanifest", b"image/png", b"text/html"),
                                    ("manifest.webmanifest", b"192x192", b"512x512"),
                                    ("icon-192.png", b"\xc0", b"\xc1"),
                                    ("apple-touch-icon.png", b"PNG", b"BAD")):
            self.files = server_files()
            self.files[PORTAL + file] = self.files[PORTAL + file].replace(before, after)
            with self.subTest(file=file, before=before), self.assertRaisesRegex(ValueError, "portal"):
                self.check()

    def test_portal_staging_copies_every_manifest_icon(self):
        dist = self.root / "apps/portal/dist"
        (dist / "assets").mkdir(parents=True)
        for name, data in self.files.items():
            if name.startswith(PORTAL):
                (dist / name.removeprefix(PORTAL)).write_bytes(data)
        (dist / "mockServiceWorker.js").touch()
        server = self.root / "server"
        portal = server / "portal"
        portal.mkdir(parents=True)
        command, = (line for line in Path("packaging/distribution/build.sh").read_text().splitlines()
                    if line.startswith("cp -R apps/portal/dist/"))
        subprocess.run(["bash", "-ec", command], cwd=self.root, env=dict(os.environ, server=str(server)),
                       check=True)
        self.assertFalse((portal / "mockServiceWorker.js").exists())
        manifest = json.loads((portal / "manifest.webmanifest").read_bytes())
        for icon in manifest["icons"]:
            path = icon["src"].lstrip("/")
            self.assertEqual((portal / path).read_bytes(), (dist / path).read_bytes())
        self.assertTrue((portal / "apple-touch-icon.png").is_file())

    def test_staged_examples_and_guide(self):
        # Run the real server staging path. Only Go compilation and module
        # discovery are stubbed so release-checks works without the Go cache.
        stub = self.root / "go"
        stub.write_text("""#!/bin/bash
case $1 in
  build) for pkg in "${@:6}"; do echo TEST >"$5/${pkg##*/}"; done ;;
  env) echo . ;;
  version) echo TEST ;;
  list) ;;
  *) exit 1 ;;
esac
""")
        stub.chmod(0o700)
        server = self.root / "server"
        subprocess.run(["bash", "deploy/central/build-dist.sh", "-server", "-out", server],
                       env=dict(os.environ, PATH=f"{self.root}:{os.environ['PATH']}"),
                       check=True, stdout=subprocess.PIPE)
        staged = {EXAMPLES + file.name: file.read_bytes() for file in (server / "examples").iterdir()}
        self.assertEqual(set(staged), set(checker["EXAMPLES"]))
        manifest = (server / "central.sha256").read_text().splitlines(keepends=True)
        self.assertEqual((server / "activate.py").read_bytes(), SOURCE.read_bytes())
        self.assertIn(checksums({HELPER: SOURCE.read_bytes()})[0], manifest)
        plan = subprocess.run(["python3", "-I", "activate.py", "dry-run"], cwd=server,
                              check=True, capture_output=True, text=True)
        self.assertIn("TEST ONLY", plan.stdout)
        for name, data in staged.items():
            self.assertEqual(data, Path(checker["EXAMPLES"][name]).read_bytes(), name)
            checker["check_example"](name, data)
        self.assertEqual(sorted(line for line in manifest if "  examples/" in line), sorted(checksums(staged)))
        guide = Path("docs/handover/first-deployment.md").read_bytes()
        site, = guide.split(b"```nginx\n")[1:]
        self.assertEqual(site.split(b"```")[0], staged[EXAMPLES + "portal-site.conf"])
        deploy = Path("docs/handover/deploy.md").read_bytes()
        for name in ("nodes.json", "policies.json"):
            section = deploy.split(f"`/etc/fvpn/{name}` (".encode(), 1)[1].split(b"\n### ", 1)[0]
            self.assertEqual(section.split(b"```json\n")[1].split(b"```")[0], staged[EXAMPLES + name])

    def test_unit_checks_match_docs(self):
        guide = Path("docs/handover/deploy.md").read_text()
        start = Path("packaging/distribution/build.sh").read_text().split('cat >"$server/START.txt" <<EOF\n')[1].split('\nEOF')[0]
        for action in ("dry-run", "preflight", "status", "apply"):
            self.assertIn(f"python3 -I activate.py {action}", start)
        self.assertIn("--confirm-test-only --default-policy-removed", start)
        enable = "systemctl enable --now fvpn-control.service fvpn-worker.service"
        self.assertIn(enable, Path("docs/handover/first-deployment.md").read_text().splitlines())
        self.assertLess(start.index("fvpn-migrate up"), start.index("fvpn-migrate grants"))
        self.assertLess(start.index("fvpn-migrate grants"), start.index("-check-config"))
        self.assertLess(start.index("-check-connections"), start.index(":8443/readyz"))
        self.assertLess(start.index(":8443/readyz"), start.index(enable))
        for role in ("control", "worker"):
            lines = Path(f"deploy/central/systemd/fvpn-{role}.service").read_text().splitlines()
            user, = (line.split("=")[1] for line in lines if line.startswith("User="))
            cwd, = (line.split("=")[1] for line in lines if line.startswith("WorkingDirectory="))
            env = sorted(line.split("=", 1)[1] for line in lines if line.startswith("Environment="))
            pre, = (line.split("=", 1)[1] for line in lines if line.startswith("ExecStartPre="))
            command = f"runuser -u {user} -- env {' '.join(env)} {pre}"
            self.assertIn(command, guide.splitlines())
            for text in (start, Path("README.md").read_text(), Path("README.zh-TW.md").read_text()):
                self.assertIn(command, text.splitlines())
                self.assertLess(text.index("cd " + cwd + "\n"), text.index(command))
                self.assertLess(text.index(command), text.index(enable))
