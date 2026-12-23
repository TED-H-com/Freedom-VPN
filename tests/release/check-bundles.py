"""Validate the six release archives without installing or executing clients."""

import gzip
import hashlib
from pathlib import Path
import re
import sys
import tarfile
import zipfile

TOOLS = {
    "control", "worker", "migrate", "usage-admin", "retention-purge",
    "billing-inventory", "netbird-bootstrap", "netbird-inventory",
    "member-admin", "fup-admin", "vault", "vault-init", "vault-keys",
}
BINARIES = {"server/bin/fvpn-" + tool for tool in TOOLS}
DIRECTORIES = {"server", "server/bin", "server/portal", "server/portal/assets", "server/systemd"}
UNITS = {"server/systemd/fvpn-control.service", "server/systemd/fvpn-worker.service",
         "server/systemd/fvpn-retention-purge.service", "server/systemd/fvpn-retention-purge.timer"}
REQUIRED = BINARIES | UNITS | {"server/LICENSE", "server/NOTICES.txt", "server/REVISION",
                               "server/START.txt", "server/portal/index.html", "server/central.sha256"}
ASSETS = Path("packaging/distribution")


def check_server(path, revision, arch):
    seen = set()
    has_script = False
    checksums = []
    manifest = []
    # Streaming is important here. Seeking back to each ELF in a compressed
    # tar would repeatedly inflate the preceding executables.
    with gzip.open(path, "rb") as raw, tarfile.open(fileobj=raw, mode="r|", bufsize=131072) as archive:
        for member in archive:
            name = member.name
            if name in seen or len(seen) >= 512:
                raise ValueError("duplicate or excessive archive entries")
            seen.add(name)
            if member.isdir() and name in DIRECTORIES:
                continue
            if not member.isfile() or not 0 < member.size <= 512 << 20 or member.mode & 0o7000:
                raise ValueError("invalid server archive entry")
            if name in BINARIES or name in UNITS:
                with archive.extractfile(member) as content:
                    header = content.read(20)
                    if name in BINARIES:
                        machine = int.from_bytes(header[18:20], "little")
                        if (not member.mode & 0o111 or header[:6] != b"\x7fELF\x02\x01"
                                or machine != {"amd64": 62, "arm64": 183}[arch]):
                            raise ValueError("invalid server executable")
                    digest = hashlib.sha256(header)
                    while chunk := content.read(131072):
                        digest.update(chunk)
                checksums.append(f"{digest.hexdigest()}  {name.removeprefix('server/')}")
            elif name == "server/central.sha256":
                if member.size > 4096:
                    raise ValueError("oversize central checksums")
                manifest = archive.extractfile(member).read().decode("ascii").splitlines()
            elif name == "server/REVISION":
                if archive.extractfile(member).read(42) != (revision + "\n").encode():
                    raise ValueError("wrong server revision")
            elif name not in REQUIRED:
                if not re.fullmatch(r"server/portal/assets/[\w.-]+\.(?:js|css)", name, re.ASCII):
                    raise ValueError("unexpected server file")
                if Path(name).name == "mockServiceWorker.js":
                    raise ValueError("unexpected test worker in portal assets")
                has_script |= name.endswith(".js")
    if not REQUIRED <= seen or not has_script:
        raise ValueError("incomplete server archive")
    if sorted(manifest) != sorted(checksums):
        raise ValueError("invalid or duplicate central checksums")


def check_client(path, system, arch, pins):
    prefix, suffix = {"windows": ("netbird_installer_", ".exe"), "darwin": ("netbird_", ".pkg")}[system]
    installer, = (n for n in pins if n.startswith(prefix) and n.endswith(f"_{system}_{arch}{suffix}"))
    with zipfile.ZipFile(path) as bundle:
        if sorted(bundle.namelist()) != sorted([installer, "LICENSE.txt", "START.txt"]):
            raise ValueError("unexpected client files")
        for name in (installer, "LICENSE.txt", "START.txt"):
            entry = bundle.getinfo(name)
            if entry.file_size > 256 << 20 or entry.compress_type != zipfile.ZIP_STORED:
                raise ValueError("invalid client entry")
            with bundle.open(name) as f:
                if hashlib.file_digest(f, "sha256").hexdigest() != pins[name]:
                    raise ValueError("client file differs from pin")


def check(path, revision):
    jobs = {}
    for arch in ("amd64", "arm64"):
        jobs[f"freedom-vpn-server-linux-{arch}.tar.gz"] = ("linux", arch)
        for system in ("windows", "darwin"):
            jobs[f"freedom-vpn-client-{system}-{arch}.zip"] = (system, arch)
    if {p.name for p in path.iterdir()} != set(jobs) | {"SHA256SUMS"}:
        raise ValueError("unexpected distribution files")
    digests = {}
    for name in jobs:
        file = path / name
        if file.is_symlink() or not file.is_file():
            raise ValueError("expected regular archive")
        with file.open("rb") as src:
            digests[name] = hashlib.file_digest(src, "sha256").hexdigest()
    manifest = path / "SHA256SUMS"
    lines = sorted(f"{digest}  {name}" for name, digest in digests.items())
    if (manifest.is_symlink() or not manifest.is_file() or manifest.stat().st_size > 4096
            or sorted(manifest.read_text().splitlines()) != lines):
        raise ValueError("invalid or duplicate checksums")
    pins = {s[66:]: s[:64] for s in (ASSETS / "clients.sha256").read_text().splitlines()}
    pins["START.txt"] = hashlib.sha256((ASSETS / "START.txt").read_bytes()).hexdigest()
    for name, (system, arch) in jobs.items():
        if system == "linux":
            check_server(path / name, revision, arch)
        else:
            check_client(path / name, system, arch, pins)
        print(name + ": OK")


if __name__ == "__main__":
    check(Path(sys.argv[1]), sys.argv[2])
