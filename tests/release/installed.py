"""Read-only acceptance check on a Windows or macOS device after NetBird sign-in."""

import argparse
import json
from pathlib import Path
import platform
import re
import subprocess
from urllib.parse import urlsplit

from native_smoke import run


def version_pin():
    data = (Path(__file__).resolve().parents[2] / "packaging/installer/constants.go").read_text()
    return re.search(r'^const NetBirdPin = "([0-9.]+)"$', data, re.MULTILINE)[1]


def origin(value):
    if not isinstance(value, str):
        raise ValueError("expected an HTTPS management origin")
    try:
        url = urlsplit(value)
        if (url.scheme == "https" and url.hostname and url.username is None and
                url.path in ("", "/") and not url.query and not url.fragment and url.port != 0):
            return url.hostname, url.port or 443
    except (TypeError, ValueError, UnicodeError):
        pass
    raise ValueError("expected an HTTPS management origin")


def verify(cli, expected):
    system = platform.system().lower()
    arch = {"amd64": "amd64", "x86_64": "amd64", "arm64": "arm64", "aarch64": "arm64"}.get(
        platform.machine().lower())
    if system not in ("windows", "darwin") or not arch:
        raise ValueError("requires a supported desktop")
    target = origin(expected)
    pin = version_pin()
    version = run(cli, "version")
    if (version.stdout + version.stderr).decode().strip() != pin:
        raise ValueError("unexpected CLI version")
    report = json.loads(run(cli, "status", "--json").stdout)
    if not isinstance(report, dict) or report.get("daemonVersion") != pin:
        raise ValueError("unexpected daemon version")
    management = report.get("management")
    if not isinstance(management, dict) or management.get("connected") is not True:
        raise ValueError("management is disconnected")
    if origin(management.get("url")) != target:
        raise ValueError("different management service")
    return system, arch, pin


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cli", required=True, type=Path, help="path to the installed official CLI")
    parser.add_argument("--management", required=True, help="management origin from Getting Started")
    args = parser.parse_args()
    try:
        result = verify(args.cli.resolve(strict=True), args.management)
    except (ValueError, OSError, subprocess.SubprocessError):
        parser.exit(1, "Check failed. Verify the installed version, management address and sign-in.\n")
    print("Read-only check. Nothing was changed. Management connected on this device:", *result)
