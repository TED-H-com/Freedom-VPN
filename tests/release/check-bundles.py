"""Validate the six release archives without installing or executing clients."""

import gzip
import hashlib
from html.parser import HTMLParser
import json
from pathlib import Path
import re
import sys
import tarfile
import zipfile

TOOLS = {
    "control", "worker", "migrate", "usage-admin", "retention-purge",
    "billing-inventory", "netbird-bootstrap", "netbird-inventory",
    "member-admin", "fup-admin", "vault", "vault-init", "vault-keys", "dns-relay",
}
BINARIES = {"server/bin/fvpn-" + tool for tool in TOOLS}
DIRECTORIES = {"server", "server/bin", "server/examples", "server/portal", "server/portal/assets", "server/systemd"}
UNITS = {"server/systemd/fvpn-control.service", "server/systemd/fvpn-worker.service",
         "server/systemd/fvpn-retention-purge.service", "server/systemd/fvpn-retention-purge.timer"}
EXAMPLES = {
    "server/examples/.env.example": "deploy/central/.env.example",
    "server/examples/dns-relay-central.json.example": "deploy/dns-relay/central.json",
    "server/examples/dns-relay-exit.json.example": "deploy/dns-relay/exit.json",
    "server/examples/fvpn-dns-relay.service": "deploy/dns-relay/fvpn-dns-relay.service",
    "server/examples/control.json": "docs/control/config.example.json",
    "server/examples/members.json": "docs/members/config.example.json",
    "server/examples/nodes.json": "deploy/central/examples/nodes.json",
    "server/examples/dns.json": "docs/dns/config.example.json",
    "server/examples/policies.json": "deploy/central/examples/policies.json",
    "server/examples/usage.json": "docs/usage/usage-config.example.json",
    "server/examples/portal-site.conf": "apps/portal/nginx/portal-site.conf",
    "server/examples/portal-headers.conf": "apps/portal/nginx/portal-headers.conf",
    "server/examples/pgbackrest.conf.example": "deploy/backup/pgbackrest.conf.example",
}
PORTAL = "server/portal"
PNG = {"/apple-touch-icon.png": 180, "/icon-192.png": 192,
       "/icon-512.png": 512, "/icon-maskable-512.png": 512}
INSTALL_FILES = {PORTAL + path for path in {*PNG, "/favicon.svg", "/manifest.webmanifest", "/index.html"}}
HELPER = "server/activate.py"
CHECKED = BINARIES | UNITS | EXAMPLES.keys() | INSTALL_FILES | {HELPER}
REQUIRED = CHECKED | {"server/LICENSE", "server/NOTICES.txt", "server/REVISION",
                      "server/START.txt", "server/central.sha256"}
ASSETS = Path("packaging/distribution")


def check_example(name, data):
    # Check the source too: a credential accidentally committed there would
    # survive a byte comparison and a fresh set of archive checksums.
    text = data.decode("utf-8")
    if name.endswith((".json", ".json.example")):
        # Only documented file references and public identifiers belong in
        # sensitive fields. Inspect decoded strings, including escaped values.
        allowed = {
            "tls_key_file": "secrets/server.key",
            "oidc_secret_file": "secrets/oidc-client-secret",
            "api_key_file": "/run/secrets/TEST-ONLY-payment-api-key",
            "webhook_secret_files": ["/run/secrets/TEST-ONLY-webhook-secret"],
            "vault_active_key": "TEST-ONLY-v1",
            "vault_key_files": {"TEST-ONLY-v1": "/run/secrets/TEST-ONLY-billing-vault-key"},
            "netbird_token_file": ("/etc/fvpn/secrets/netbird.token" if name.endswith("/nodes.json")
                                   else "/run/secrets/TEST-ONLY-netbird-token"),
            "ca_key_id": "0196ed00-0000-7000-8000-000000000010",
            "database_url_file": "secrets/database-url",
        }

        if name in {"server/examples/dns-relay-central.json.example",
                    "server/examples/dns-relay-exit.json.example"}:
            allowed = {"key_file": "/etc/fvpn-dns-relay/key.pem"}

        def fields(pairs):
            obj = {}
            for key, value in pairs:
                if key in obj or (re.search(r"key|secret|token|pass|credential|database_url", key, re.I)
                                  and (key not in allowed or value != allowed[key])):
                    raise ValueError("unexpected credential field in " + name)
                obj[key] = value
            return obj

        text = json.dumps(json.loads(text, object_pairs_hook=fields))
    else:
        text = text.replace("# # repo1-cipher-pass=TEST ONLY - NOT A SECRET\n", "")
    if re.search(r"-----BEGIN [^-]*PRIVATE KEY|://[^/\s]+@|\b(?:bearer|basic)\s+\S+|"
                 r"\b(?:sk_(?:live|test)|whsec|gh[pors]|nbp)_[\w-]+|"
                 r"(?:pass(?:word|phrase)?|secret|token|s3-key|api[_-]?key)\s*[:=]|"
                 r"[A-Za-z0-9+/]{40,}={0,2}", text, re.I):
        raise ValueError("possible credential in " + name)
    if data != Path(EXAMPLES[name]).read_bytes():
        raise ValueError("example differs from source: " + name)


class PortalReferences(HTMLParser):
    def __init__(self):
        super().__init__()
        self.paths = set()
        self.has_script = False

    def handle_starttag(self, tag, attrs):
        if tag in ("link", "script", "img"):
            path = dict(attrs).get("href" if tag == "link" else "src")
            if path:
                self.paths.add(path)
                self.has_script |= tag == "script" and path.endswith(".js")


def check_portal(files, seen):
    page = PortalReferences()
    page.feed(files[PORTAL + "/index.html"].decode("utf-8"))
    page.close()
    if (not {"/favicon.svg", "/apple-touch-icon.png", "/manifest.webmanifest"} <= page.paths
            or not page.has_script or any(PORTAL + path not in seen for path in page.paths)):
        raise ValueError("missing portal reference")
    icons = json.loads(files[PORTAL + "/manifest.webmanifest"])["icons"]
    if {icon["src"] for icon in icons} != {"/favicon.svg", *PNG} - {"/apple-touch-icon.png"}:
        raise ValueError("unexpected portal icon list")
    for icon in icons:
        path = icon["src"]
        expected = ("image/svg+xml", "any") if path == "/favicon.svg" else ("image/png", f"{PNG[path]}x{PNG[path]}")
        if (icon["type"], icon["sizes"]) != expected:
            raise ValueError("incorrect portal icon type or dimensions")
    if files[PORTAL + "/favicon.svg"] != Path("apps/portal/public/favicon.svg").read_bytes():
        raise ValueError("incorrect portal favicon")
    for path, size in PNG.items():
        header = b"\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR" + size.to_bytes(4, "big") * 2
        if not files[PORTAL + path].startswith(header):
            raise ValueError("incorrect portal PNG type or dimensions")


def check_server(path, revision, arch):
    seen = set()
    portal = {}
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
            if name not in REQUIRED:
                if not re.fullmatch(r"server/portal/assets/[\w.-]+\.(?:js|css)", name, re.ASCII):
                    raise ValueError("unexpected server file")
                if Path(name).name == "mockServiceWorker.js":
                    raise ValueError("unexpected test worker in portal assets")
            if name in CHECKED or name.startswith(PORTAL + "/assets/"):
                with archive.extractfile(member) as content:
                    if name == HELPER:
                        source = Path("deploy/central/activate.py").read_bytes()
                        if member.size != len(source) or content.read() != source:
                            raise ValueError("activation helper differs from source")
                        digest = hashlib.sha256(source)
                    elif name in EXAMPLES or name in INSTALL_FILES:
                        if member.size > 1 << 20:
                            raise ValueError("oversize example or portal file")
                        data = content.read()
                        if name in EXAMPLES:
                            check_example(name, data)
                        else:
                            portal[name] = data
                        digest = hashlib.sha256(data)
                    else:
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
    if not REQUIRED <= seen:
        raise ValueError("incomplete server archive")
    if sorted(manifest) != sorted(checksums):
        raise ValueError("invalid or duplicate central checksums")
    check_portal(portal, seen - DIRECTORIES)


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
