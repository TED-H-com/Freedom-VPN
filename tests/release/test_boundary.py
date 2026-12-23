"""Offline boundary checks. No Docker, signing, or running release binaries."""

from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest


def offline_path(root):
    for name in ('docker', 'go'):
        stub = Path(root, name)
        stub.write_text('#!/bin/sh\nexit 97\n')
        stub.chmod(0o700)
    return f'{root}:/usr/bin:/bin'


class ReleaseBoundary(unittest.TestCase):
    def test_dev_stack_refuses_foreign_storage_before_tools(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            scripts = root / 'deploy/devstack'
            shutil.copytree('deploy/devstack', scripts)
            foreign = root / 'existing'
            foreign.mkdir()
            sentinel = foreign / 'keep'
            sentinel.touch()
            (root / '.agent').mkdir()
            alias = root / '.agent/e2e-state-lab'
            alias.symlink_to(foreign)
            for script in ['up.sh', 'down.sh']:
                for directory in [foreign, alias]:
                    result = subprocess.run(['sh', scripts / script], capture_output=True,
                                            env={'PATH': offline_path(tmp), 'FVPN_E2E_PREFIX': 'lab',
                                                 'FVPN_E2E_STATE': str(directory), 'E2E_RESET': '1'})
                    self.assertEqual(result.returncode, 2, result.stderr)
                    self.assertIn(b'FVPN_E2E_STATE', result.stderr)
                    self.assertIn(b'TEST ONLY', result.stderr)
                    self.assertTrue(sentinel.exists())

            alias.unlink()
            (alias / 'render').mkdir(parents=True)
            (alias / 'ready').write_text('ready\n')
            (alias / 'render/compose.env').write_text(f'FVPN_E2E_STATE={foreign}\n')
            for script in ['up.sh', 'down.sh']:
                result = subprocess.run(['sh', scripts / script], capture_output=True,
                                        env={'PATH': offline_path(tmp), 'FVPN_E2E_PREFIX': 'lab'})
                self.assertEqual(result.returncode, 2, result.stderr)
                self.assertIn(b'unexpected compose.env setting', result.stderr)
                self.assertTrue(sentinel.exists())

    def test_netbird_refuses_redirected_state_before_setup(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            state = root / '.state'
            shutil.copyfile('deploy/dev/netbird/labstate.py', root / 'labstate.py')
            state.symlink_to(root)
            for script in ('prepare.py', 'bootstrap.py', 'login-members.py', 'reset.py', 'scrub-recordings.py'):
                shutil.copyfile(Path('deploy/dev/netbird') / script, root / script)
                result = subprocess.run([sys.executable, '-B', root / script], capture_output=True,
                                        env={'PATH': ''})
                self.assertNotEqual(result.returncode, 0)
                self.assertIn(b'TEST ONLY: refusing linked files', result.stderr)

            state.unlink()
            state.mkdir()
            (state / 'prefix').write_text('fvpn-lab\n')
            (state / 'config.yaml').write_text(
                '{"server":{"exposedAddress":"http://netbird.example.invalid:18080"}}')
            for name, value in [('FVPN_NB_PREFIX', 'fvpn-other'), ('FVPN_NB_API_PORT', '18081')]:
                result = subprocess.run([sys.executable, '-B', root / 'prepare.py'], capture_output=True,
                                        env={'PATH': '', 'FVPN_NB_PREFIX': 'fvpn-lab', name: value})
                self.assertNotEqual(result.returncode, 0)
                self.assertIn(name.encode(), result.stderr)
                self.assertEqual((state / 'prefix').read_text(), 'fvpn-lab\n')
            subprocess.run([sys.executable, '-B', root / 'prepare.py'], check=True,
                           env={'PATH': '', 'FVPN_NB_PREFIX': 'fvpn-lab'}, capture_output=True)

    def test_dev_portals_label_only_the_disposable_copy(self):
        notice = Path('deploy/devstack/portal-notice.html').read_text()
        self.assertIn('TEST ONLY', notice)
        self.assertIn('模擬登入與付款', notice)
        self.assertIn('Sign-in and payments are simulated', notice)
        self.assertIn('<body>', Path('apps/portal/index.html').read_text())
        self.assertNotIn('TEST ONLY', Path('apps/portal/index.html').read_text())
        for script in ['deploy/devstack/up.sh', 'apps/portal/e2e/dev-stack.mjs']:
            self.assertIn('deploy/devstack/portal-notice.html', Path(script).read_text())

    def test_contract_examples_marked_outside_wire_documents(self):
        guide = Path('contracts/examples/TEST-ONLY.md').read_text()
        self.assertIn('TEST ONLY', guide)
        self.assertIn('production', guide)
        self.assertIn('key directories', guide)
        self.assertNotIn('examples', Path('contracts/embed.go').read_text().split('//go:embed')[1].splitlines()[0])

    def test_release_notices(self):
        server = Path('packaging/distribution/build.sh').read_text()
        self.assertNotIn('candidate', server.lower())
        self.assertIn('your own distribution key', server)
        self.assertIn('Arm64 hardware testing is pending', server)
        for script, phrase in [('distribution-sign.sh', 'unchanged'),
                               ('dry-run.sh', 'Nothing was published'),
                               ('live.sh', 'disposable database'),
                               ('native_smoke.py', 'still need testing'),
                               ('installed.py', 'Nothing was changed'),
                               ('platforms.py', 'Device testing is pending')]:
            source = Path(__file__).with_name(script).read_text()
            self.assertIn(phrase, source)
            if script.endswith('.sh'):
                self.assertIn("echo 'TEST ONLY", source)

    def test_restore_drill_never_overwrites_existing_output(self):
        with tempfile.TemporaryDirectory() as tmp:
            target = Path(tmp, 'existing')
            target.write_text('unchanged')
            alias = Path(tmp, 'report.json')
            alias.symlink_to(target)
            for name in [alias, target]:
                result = subprocess.run(['bash', 'deploy/backup/verify.sh', '--json-out', name,
                                         '--primary-container', 'unused', '--repo-volume', 'unused'],
                                        env={'PATH': offline_path(tmp)}, capture_output=True)
                self.assertEqual(result.returncode, 2, result.stderr)
                self.assertIn(b'--json-out requires a new file', result.stderr)
                self.assertEqual(target.read_text(), 'unchanged')
        self.assertIn('Nothing was changed in the primary database',
                      Path('deploy/backup/verify.sh').read_text())
