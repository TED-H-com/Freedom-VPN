"""Platform verification must inspect the embedded program and reject cross-arch swaps."""

import struct
import unittest

from platforms import check_binary


class Platforms(unittest.TestCase):
    def test_cli_and_gui_architectures(self):
        for arch, pe, macho in [('amd64', 0x8664, 0x1000007), ('arm64', 0xaa64, 0x100000c)]:
            win = bytearray(128)
            win[:2] = b'MZ'
            struct.pack_into('<I', win, 60, 80)
            struct.pack_into('<4sH', win, 80, b'PE\0\0', pe)
            mac = struct.pack('<II', 0xfeedfacf, macho)
            for platform, header in [('windows', win), ('darwin', mac)]:
                with self.subTest(platform=platform, arch=arch):
                    check_binary(header, platform, arch)
                    other = 'amd64' if arch == 'arm64' else 'arm64'
                    with self.assertRaises(ValueError):
                        check_binary(header, platform, other)
                    with self.assertRaises((ValueError, struct.error)):
                        check_binary(header[:1], platform, arch)
