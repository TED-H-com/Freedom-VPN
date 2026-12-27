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
