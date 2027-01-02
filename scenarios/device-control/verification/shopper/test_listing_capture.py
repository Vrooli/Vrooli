import hashlib
import tempfile
import unittest
from pathlib import Path

from listing_capture import listing_preview


class TestPreview(unittest.TestCase):
    def test_scope_and_integrity(self):
        with tempfile.TemporaryDirectory() as root:
            directory = Path(root)
            receipt = {
                "boot": "offline",
                "scope": "offline fixture only",
                "captures": {},
                "observations": [
                    "observed terminal file AQUILA-SAVED",
                    "observed download /home/shopper/Downloads/Aquila-0.0.1.AppImage " + "a" * 64,
                    "observed launch {'version': '0.0.1'}",
                ],
            }
            for key in ("opens", "session", "pays", "updates", "leaves"):
                data = b"\x89PNG\r\n\x1a\n" + key.encode()
                (directory / (key + ".png")).write_bytes(data)
                receipt["captures"][key] = hashlib.sha256(data).hexdigest()
            result = listing_preview(directory, receipt)
            self.assertEqual([p["id"] for p in result["pages"]], ["opens", "session"])
            self.assertEqual(result["scope"], "offline fixture only")
            receipt["observations"][-1] = "observed launch {'version': '0.0.3'}"
            with self.assertRaisesRegex(ValueError, "versions differ"):
                listing_preview(directory, receipt)
            receipt["observations"][-1] = "observed launch {'version': '0.0.1'}"
            (directory / "session.png").write_bytes(b"broken")
            with self.assertRaisesRegex(ValueError, "capture mismatch"):
                listing_preview(directory, receipt)
