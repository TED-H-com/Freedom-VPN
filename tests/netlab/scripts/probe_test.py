"""Check probe source selection without opening sockets."""
import unittest
from unittest.mock import patch

from probe import run_case


class ProbeSourceTests(unittest.TestCase):
    def test_only_bind_explicit_source(self):
        for proto, source in (("tcp", "100.64.8.1"), ("udp", "100.64.8.2"),
                              ("dns", "100.64.8.1"), ("tcp6", "2001:db8::1")):
            with self.subTest(proto=proto), patch("probe.socket.socket") as create:
                sock = create.return_value
                sock.recvfrom.return_value = (b"reply", None)
                case = dict(name="test", proto=proto, dst="example.invalid", port=53, expect="allow")
                self.assertTrue(run_case(case)["ok"])
                sock.bind.assert_not_called()
                self.assertTrue(run_case(dict(case, bind=source))["ok"])
                sock.bind.assert_called_once_with((source, 0))

    def test_wildcard_is_a_bad_fixture_even_for_deny(self):
        for proto, source in (("tcp", "0.0.0.0"), ("udp", "0.0.0.0"), ("tcp6", "::")):
            with self.subTest(proto=proto), patch("probe.socket.socket") as create:
                with self.assertRaises(ValueError):
                    run_case(dict(name="test", proto=proto, dst="example.invalid",
                                  port=53, expect="deny", bind=source))
                create.return_value.bind.assert_not_called()
                create.return_value.close.assert_called_once()


if __name__ == "__main__":
    unittest.main()
