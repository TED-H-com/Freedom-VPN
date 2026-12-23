"""Smoke-test trusted local builds on Linux and inspect the actual desktop programs."""

import gzip
import os
from pathlib import Path
import shutil
import struct
import subprocess
import sys
import tarfile
import tempfile
import zipfile


def check_binary(header, platform, arch):
    if platform == 'windows':
        if header[:2] != b'MZ':
            raise ValueError('missing executable header')
        offset, = struct.unpack_from('<I', header, 60)
        magic, machine = struct.unpack_from('<4sH', header, offset)
        if magic != b'PE\0\0' or machine != {'amd64': 0x8664, 'arm64': 0xaa64}[arch]:
            raise ValueError(f'expected Windows {arch}')
    else:
        magic, cpu = struct.unpack_from('<II', header)
        if magic != 0xfeedfacf or cpu != {'amd64': 0x1000007, 'arm64': 0x100000c}[arch]:
            raise ValueError(f'expected macOS {arch}')


def extract(archive, name, target):
    with target.open('wb') as out:
        subprocess.run(['7z', 'x', '-so', archive, name], check=True, stdout=out, timeout=60)
    if not target.stat().st_size:
        raise ValueError(f'missing {name} in {archive}')


def desktop(path, platform, arch, work):
    suffix = '.pkg' if platform == 'darwin' else '.exe'
    installer = work / ('installer' + suffix)
    with zipfile.ZipFile(path / f'freedom-vpn-client-{platform}-{arch}.zip') as archive:
        name, = (n for n in archive.namelist() if n.endswith(suffix))
        with archive.open(name) as src, installer.open('wb') as dst:
            shutil.copyfileobj(src, dst)
    if platform == 'darwin':
        payload = work / 'Payload.gz'
        extract(installer, f'netbird_{arch}.pkg/Payload', payload)
        installer = work / 'Payload.cpio'
        with gzip.open(payload) as src, installer.open('wb') as dst:
            shutil.copyfileobj(src, dst)
    for name in ('netbird', 'netbird-ui'):
        member = (f'./Applications/NetBird.app/Contents/MacOS/{name}'
                  if platform == 'darwin' else name + '.exe')
        binary = work / 'program'
        extract(installer, member, binary)
        with binary.open('rb') as f:
            check_binary(f.read(4096), platform, arch)
    print(f'{platform}/{arch} installer CLI and GUI architectures checked. Device testing is pending.')


def server(path, arch, work):
    emulator = [] if arch == 'amd64' else [os.getenv('QEMU_AARCH64', 'qemu-aarch64')]
    with tarfile.open(path / f'freedom-vpn-server-linux-{arch}.tar.gz') as archive:
        for name in ('fvpn-control', 'fvpn-worker'):
            binary = work / name
            with archive.extractfile('server/bin/' + name) as src, binary.open('wb') as dst:
                shutil.copyfileobj(src, dst)
            binary.chmod(0o700)
            result = subprocess.run([*emulator, binary, '-h'], capture_output=True, check=True,
                                    timeout=30)
            if b'-config' not in result.stdout + result.stderr:
                raise ValueError(f'{name} did not report the configuration option')
    print(f'linux/{arch} control and worker help checks passed. This does not measure hardware performance.')


if __name__ == '__main__':
    root = Path(sys.argv[1]).resolve()
    for arch in ('amd64', 'arm64'):
        with tempfile.TemporaryDirectory(dir=root.parent) as scratch:
            work = Path(scratch)
            server(root, arch, work)
            for platform in ('windows', 'darwin'):
                desktop(root, platform, arch, work)
