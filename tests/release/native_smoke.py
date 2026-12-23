"""Run the binaries inside a release archive on a matching, disposable native runner."""

import hashlib
from pathlib import Path
import platform
import shutil
import subprocess
import sys
import tarfile
import tempfile
import zipfile


def checked_archive(root, filename):
    lines = (root / 'SHA256SUMS').read_text().splitlines()
    digest, = (line[:64] for line in lines if line[64:] == '  ' + filename)
    archive = root / filename
    with archive.open('rb') as f:
        if hashlib.file_digest(f, 'sha256').hexdigest() != digest:
            raise ValueError('bad checksum for ' + filename)
    return archive


def run(*command):
    return subprocess.run(command, check=True, capture_output=True, timeout=60)


def check_native(root, system, arch):
    actual = platform.machine().lower()
    if system != platform.system().lower() or actual not in {
            'amd64': ('x86_64', 'amd64'), 'arm64': ('aarch64', 'arm64')}[arch]:
        raise ValueError(f'runner mismatch: {platform.system()} {actual}')

    with tempfile.TemporaryDirectory(dir=root.parent) as tmp:
        work = Path(tmp)
        if system == 'linux':
            name = f'freedom-vpn-server-linux-{arch}.tar.gz'
            with tarfile.open(checked_archive(root, name)) as bundle:
                for tool in ('fvpn-control', 'fvpn-worker'):
                    program = work / tool
                    with bundle.extractfile('server/bin/' + tool) as src, program.open('wb') as dst:
                        shutil.copyfileobj(src, dst)
                    program.chmod(0o700)
                    result = run(program, '-h')
                    if b'-config' not in result.stdout + result.stderr:
                        raise ValueError('missing configuration flag for ' + tool)
            return

        pin = Path('packaging/distribution/clients.sha256').read_text().splitlines()
        name = f'freedom-vpn-client-{system}-{arch}.zip'
        with zipfile.ZipFile(checked_archive(root, name)) as bundle:
            installer, = (p for p in bundle.namelist() if p.endswith(('.pkg', '.exe')))
            data = bundle.read(installer)
            if hashlib.sha256(data).hexdigest() + '  ' + installer not in pin:
                raise ValueError('installer differs from the repository pin')
            package = work / Path(installer).name
            package.write_bytes(data)
        if system == 'windows':
            run('7z', 'x', package, '-o' + str(work / 'bin'), 'netbird.exe', 'netbird-ui.exe')
            cli, gui = work / 'bin/netbird.exe', work / 'bin/netbird-ui.exe'
        else:
            run('pkgutil', '--expand-full', package, work / 'expanded')
            cli, = work.glob('expanded/**/NetBird.app/Contents/MacOS/netbird')
            gui = cli.with_name('netbird-ui')
        version = run(cli, 'version')
        reported = (version.stdout + version.stderr).decode().strip()
        if not gui.is_file() or not reported or f'_{reported}_' not in installer:
            raise ValueError('unexpected NetBird version or missing UI')
        print('NetBird', reported)


if __name__ == '__main__':
    check_native(Path(sys.argv[1]).resolve(), sys.argv[2], sys.argv[3])
    print('Native binary checks passed. Device sign-in and exit selection still need testing.', sys.argv[2], sys.argv[3])
