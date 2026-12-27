"""Offline checks for the disposable NetBird lab's state writer."""
import os
from pathlib import Path
import stat
import tempfile
import unittest
from unittest.mock import patch

# Importing the writer must not require or open a running lab's state.
with patch('labstate.lab_state', return_value=None):
    import bootstrap


class BootstrapStateTests(unittest.TestCase):
    def test_gateway_reset_during_instance_poll(self):
        # Real TCP accept + early close, not a preconstructed URLError.
        import socket
        import threading
        with socket.socket() as listener:
            listener.bind(('127.0.0.1', 0))
            listener.listen()
            listener.settimeout(5)

            def close_early():
                conn, _ = listener.accept()
                with conn:
                    conn.settimeout(5)
                    conn.recv(4096)

            worker = threading.Thread(target=close_early)
            worker.start()
            with patch.object(bootstrap, 'API', 'http://127.0.0.1:%d/api' % listener.getsockname()[1]):
                with self.assertRaisesRegex(RuntimeError, '^NetBird unavailable$'):
                    bootstrap.call('GET', '/instance')
            worker.join()

    def test_private_replacement_ignores_stale_temporary_link(self):
        with tempfile.TemporaryDirectory() as directory:
            state = Path(directory)
            target = state / 'fixture'
            target.write_text('original')
            other = state / 'other'
            other.write_text('unchanged')
            (state / 'fixture.tmp').symlink_to(other)
            old_mask = os.umask(0)
            try:
                with patch.object(bootstrap, 'STATE', state):
                    bootstrap.save('fixture', 'replacement')
            finally:
                os.umask(old_mask)
            self.assertEqual(stat.S_IMODE(target.stat().st_mode), 0o600)
            self.assertEqual(target.read_text(), 'replacement')
            self.assertEqual(other.read_text(), 'unchanged')

    def test_failed_publish_leaves_only_original(self):
        with tempfile.TemporaryDirectory() as directory:
            state = Path(directory)
            target = state / 'fixture'
            target.write_text('original')
            with patch.object(bootstrap, 'STATE', state), patch('os.replace', side_effect=OSError):
                with self.assertRaises(OSError):
                    bootstrap.save('fixture', 'replacement')
            self.assertEqual(list(state.iterdir()), [target])
            self.assertEqual(target.read_text(), 'original')


if __name__ == '__main__':
    unittest.main()
