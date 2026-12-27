"""Run the binaries inside a release archive on a matching, disposable native runner."""

import base64
import hashlib
import json
import os
from pathlib import Path
import platform
import runpy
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


def check_settings(work):
    """TEST ONLY. Provision disposable file inputs without contacting any service."""
    def load(name):
        return json.loads((work / name).read_bytes())

    def write(name, data):
        (work / name).write_text(json.dumps(data))

    # The vault needs one public release root. Discard its temporary private
    # key without putting it or the test TLS identity in the archive.
    private = run('openssl', 'genpkey', '-algorithm', 'ED25519').stdout
    public = subprocess.run(['openssl', 'pkey', '-pubout', '-outform', 'DER'], input=private,
                            capture_output=True, timeout=60, check=True).stdout
    write('trust.json', {'keys': [{
        'key_id': 'test-release', 'algorithm': 'ed25519', 'purposes': ['release'],
        'public_key_b64': base64.b64encode(public[-32:]).decode(),
        'not_before': '2020-01-01T00:00:00Z', 'not_after': '2100-01-01T00:00:00Z',
    }]})
    purposes = ('node-ca', 'bootstrap-secret', 'desired-state', 'lease', 'recovery', 'ledger-epoch')
    write('ceremony.json', {
        'provider': 'file', 'release_trust_file': '/proc/self/cwd/trust.json',
        'release_key_id': 'test-release', 'ca': {'common_name': 'TEST ONLY', 'validity': '240h'},
        'purposes': {k: {'validity': '240h', 'overlap': '0s'} for k in purposes},
    })
    subprocess.run([work / 'fvpn-vault-init', '-config', 'ceremony.json', '-out', 'authority'],
                   cwd=work, timeout=60, check=True)

    secrets = work / 'secrets'
    secrets.mkdir(mode=0o700)
    run('openssl', 'req', '-x509', '-nodes', '-newkey', 'ec', '-pkeyopt', 'ec_paramgen_curve:P-256',
        '-days', '1', '-subj', '/CN=control.example.invalid', '-keyout', secrets / 'server.key',
        '-out', secrets / 'server.crt')
    for name in ('oidc-client-secret', 'stripe.key', 'webhook.secret', 'netbird.token', 'vault.key'):
        path = secrets / name
        path.write_bytes(os.urandom(32) if name == 'vault.key' else b'TEST ONLY')
        path.chmod(0o600)
    control, members, nodes, usage = map(load, ('control.json', 'members.json', 'nodes.json', 'usage.json'))
    control['database_url_file'] = 'secrets/database-control.url'
    control['agent_ca_file'] = nodes['ca_certificate_file'] = 'authority/agent-ca.pem'
    nodes['ca_key_id'] = load('authority/receipt.json')['ca_key_id']
    usage['signing_config_file'] = nodes['provider_directory'] = 'authority/vault'
    members['netbird_token_file'] = nodes['netbird_token_file'] = 'secrets/netbird.token'
    members['api_key_file'] = 'secrets/stripe.key'
    members['webhook_secret_files'] = ['secrets/webhook.secret']
    members['vault_key_files'] = {members['vault_active_key']: 'secrets/vault.key'}
    write('control.json', control)
    write('members.json', members)
    write('nodes.json', nodes)
    write('usage.json', usage)

    # Only the intended role's file exists for each successful check. Also
    # require the worker to fail while only the control DSN is readable.
    def check(role, expect_failure=False):
        env = {'FVPN_DATABASE_URL_FILE': f'secrets/database-{role}.url'}
        if role == 'worker':
            env['FVPN_METRICS_ADDRESS'] = '127.0.0.1:9092'
        result = subprocess.run([work / ('fvpn-' + role), '-config', 'control.json', '-check-config'],
                                cwd=work, env=env, capture_output=True, timeout=60)
        if expect_failure:
            if result.returncode != 1 or b'FAIL  database_url_file' not in result.stdout + result.stderr:
                raise ValueError('worker must require its own database file')
        elif result.returncode:
            raise ValueError(role + ' offline check failed: ' + (result.stdout + result.stderr).decode())

    for role in ('control', 'worker'):
        dsn = secrets / f'database-{role}.url'
        dsn.write_text(f'postgres:///fvpn?host=/var/run/postgresql&user=fvpn_{role}')
        check(role)
        if role == 'control':
            check('worker', expect_failure=True)
        dsn.unlink()


def check_linux(root, arch, work):
    archive = checked_archive(root, f'freedom-vpn-server-linux-{arch}.tar.gz')
    checker = runpy.run_path(str(Path(__file__).with_name('check-bundles.py')))
    checker['check_server'](archive, os.environ.get('GITHUB_SHA', root.name), arch)
    # Only extract allowlisted regular files, after checking the entire archive.
    tools = ('fvpn-control', 'fvpn-worker', 'fvpn-vault-init', 'fvpn-dns-relay')
    wanted = {'server/bin/' + tool for tool in tools} | checker['EXAMPLES'].keys()
    with tarfile.open(archive, 'r|gz') as bundle:
        for member in bundle:
            if member.name in wanted:
                path = work / Path(member.name).name
                with bundle.extractfile(member) as src, path.open('xb') as dst:
                    shutil.copyfileobj(src, dst)
                if path.name in tools:
                    path.chmod(0o700)
    for tool in ('fvpn-control', 'fvpn-worker'):
        result = run(work / tool, '-h')
        if not all(flag in result.stdout + result.stderr for flag in (b'-config', b'-check-config')):
            raise ValueError('missing configuration flag for ' + tool)
    if not run(work / 'fvpn-dns-relay', '-version').stdout.startswith(b'fvpn-dns-relay '):
        raise ValueError('missing relay version')
    check_settings(work)


def check_native(root, system, arch):
    actual = platform.machine().lower()
    if system != platform.system().lower() or actual not in {
            'amd64': ('x86_64', 'amd64'), 'arm64': ('aarch64', 'arm64')}[arch]:
        raise ValueError(f'runner mismatch: {platform.system()} {actual}')

    with tempfile.TemporaryDirectory(dir=root.parent) as tmp:
        work = Path(tmp)
        if system == 'linux':
            check_linux(root, arch, work.resolve())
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
