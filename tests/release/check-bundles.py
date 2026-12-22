"""Inspect a finished release directory, without installing or executing clients."""

import hashlib
from pathlib import Path
import subprocess
import sys
import tarfile
import zipfile


def check(path, revision):
    server_tools = {
        "control", "worker", "migrate", "usage-admin", "retention-purge",
        "billing-inventory", "netbird-bootstrap", "netbird-inventory",
        "member-admin", "fup-admin", "vault", "vault-init", "vault-keys",
    }
    expected = {"SHA256SUMS"}
    for arch in ("amd64", "arm64"):
        name = f"freedom-vpn-server-linux-{arch}.tar.gz"
        expected.add(name)
        with tarfile.open(path / name) as archive:
            files = {entry.name for entry in archive if entry.isfile()}
            tools = {"server/bin/fvpn-" + tool for tool in server_tools}
            assert {p for p in files if p.startswith("server/bin/")} == tools
            assert archive.extractfile("server/REVISION").read().decode().strip() == revision
            assert "server/portal/index.html" in files
            assert any(f.startswith("server/portal/assets/") and f.endswith(".js") for f in files)
            assert all(m.isdir() or m.isfile() for m in archive)
            assert all(not f.endswith((".json", ".key", ".pem", ".env", ".map", "mockServiceWorker.js")) for f in files)
            for tool in sorted(tools):
                assert archive.getmember(tool).mode & 0o111
                header = archive.extractfile(tool).read(20)
                assert header[:4] == b"\x7fELF"
                assert int.from_bytes(header[18:20], "little") == {"amd64": 62, "arm64": 183}[arch]
        for platform, suffix in (("windows", ".exe"), ("darwin", ".pkg")):
            name = f"freedom-vpn-client-{platform}-{arch}.zip"
            expected.add(name)
            with zipfile.ZipFile(path / name) as bundle:
                assert bundle.testzip() is None
                assert len(bundle.namelist()) == 3
                assert b"BSD" in bundle.read("LICENSE.txt")
                assert b"NetBird" in bundle.read("START.txt")
                binary, = (n for n in bundle.namelist() if n.endswith(f"_{arch}{suffix}"))
                checksum = hashlib.sha256(bundle.read(binary)).hexdigest()
                assert f"{checksum}  {binary}" in Path("packaging/distribution/clients.sha256").read_text().splitlines()
    assert {p.name for p in path.iterdir()} == expected
    assert {line[66:] for line in (path / "SHA256SUMS").read_text().splitlines()} == expected - {"SHA256SUMS"}
    subprocess.run(["sha256sum", "--check", "--strict", "SHA256SUMS"], cwd=path, check=True)


if __name__ == "__main__":
    check(Path(sys.argv[1]), sys.argv[2])
