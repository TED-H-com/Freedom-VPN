"""Exercise dispatch and integrity checks without running non-native programs."""

from pathlib import Path
from unittest.mock import patch
import hashlib
import subprocess
import tempfile
import unittest
import zipfile

import native_smoke
from test_central import REVISION, server_files, write_server


class NativeSmoke(unittest.TestCase):
    @patch('platform.machine', return_value='x86_64')
    @patch('platform.system', return_value='Linux')
    @patch.dict('os.environ', GITHUB_SHA=REVISION)
    def test_linux_validates_kit_before_running_programs(self, *_):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp) / 'bundles'
            root.mkdir()
            archive = root / 'freedom-vpn-server-linux-amd64.tar.gz'

            def check(files):
                write_server(archive, files)
                digest = hashlib.sha256(archive.read_bytes()).hexdigest()
                (root / 'SHA256SUMS').write_text(digest + '  ' + archive.name)
                native_smoke.check_native(root, 'linux', 'amd64')

            with patch.object(native_smoke, 'run') as run, patch.object(native_smoke, 'check_settings') as settings:
                def smoke(path, flag):
                    if path.name == 'fvpn-dns-relay':
                        self.assertEqual(flag, '-version')
                        return subprocess.CompletedProcess([], 0, b'fvpn-dns-relay v1.0.1', b'')
                    self.assertEqual(flag, '-h')
                    return subprocess.CompletedProcess([], 0, b'-config -check-config', b'')

                run.side_effect = smoke
                for path, data in [('server/examples/nodes.json', None),
                                   ('server/examples/control.json', b'{"password":"TEST ONLY"}'),
                                   ('server/portal/favicon.svg', None),
                                   ('server/portal/mockServiceWorker.js', b'TEST ONLY')]:
                    files = server_files()
                    if data is None:
                        del files[path]
                    else:
                        files[path] = data
                    with self.subTest(path=path), self.assertRaises(ValueError):
                        check(files)
                run.assert_not_called()
                settings.assert_not_called()
                check(server_files())
                self.assertEqual(run.call_count, 3)
                settings.assert_called_once()
                run.side_effect = None
                run.return_value = subprocess.CompletedProcess([], 0, b'-config -check-config', b'')
                with self.assertRaisesRegex(ValueError, 'missing relay version'):
                    check(server_files())
                settings.assert_called_once()

    @patch('platform.machine', return_value='arm64')
    @patch('platform.system', return_value='Linux')
    def test_detects_runner_mismatch_before_opening_a_candidate(self, *_):
        with self.assertRaisesRegex(ValueError, 'runner mismatch'):
            native_smoke.check_native(Path('missing'), 'linux', 'amd64')

    def test_mac_and_windows_check_pin_and_version(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp).resolve()
            for system in ('darwin', 'windows'):
                name = ('netbird_1.2.3_darwin_arm64.pkg' if system == 'darwin'
                        else 'netbird_installer_1.2.3_windows_arm64.exe')
                data = b'TEST ONLY'
                pin = hashlib.sha256(data).hexdigest() + '  ' + name
                package = root / f'freedom-vpn-client-{system}-arm64.zip'
                with zipfile.ZipFile(package, 'w') as bundle:
                    bundle.writestr(name, data)
                digest = hashlib.sha256(package.read_bytes()).hexdigest()
                (root / 'SHA256SUMS').write_text(digest + '  ' + package.name)
                version = b'1.2.3\n'

                def fake(tool, *args):
                    if tool == 'pkgutil':
                        directory = args[-1] / 'Payload/NetBird.app/Contents/MacOS'
                        directory.mkdir(parents=True)
                        for program in ('netbird', 'netbird-ui'):
                            (directory / program).touch()
                    elif tool == '7z':
                        directory = Path(args[2][2:])
                        directory.mkdir()
                        (directory / 'netbird-ui.exe').touch()
                    else:
                        self.assertEqual(args, ('version',))
                        return subprocess.CompletedProcess([], 0, version, b'')

                read = Path.read_text

                def fixture(path):
                    return pin if path.name == 'clients.sha256' else read(path)

                with patch('platform.machine', return_value='arm64'), \
                        patch('platform.system', return_value=system), \
                        patch.object(Path, 'read_text', fixture), \
                        patch.object(native_smoke, 'run', fake):
                    native_smoke.check_native(root, system, 'arm64')
                    version = b'1.2.4'
                    with self.assertRaisesRegex(ValueError, 'version'):
                        native_smoke.check_native(root, system, 'arm64')
                    pin = ''
                    with self.assertRaisesRegex(ValueError, 'pin'):
                        native_smoke.check_native(root, system, 'arm64')
                    package.write_bytes(b'corrupted')
                    with self.assertRaisesRegex(ValueError, 'checksum'):
                        native_smoke.check_native(root, system, 'arm64')
