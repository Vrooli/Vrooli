"""Exercise the host exporter with independent staged bytes and serial streams."""

import base64
import hashlib
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

from observations import check_observations

EXPORT = Path(__file__).with_name("receipt.py").resolve()
BOOT = "ae8ad6be-93b8-45af-bbad-f1d88e2bcc27"


class OfflineWalk(unittest.TestCase):
    def setUp(self):
        self.previous = hashlib.sha256(b"first").hexdigest()
        self.successor = hashlib.sha256(b"second").hexdigest()
        self.records = [
            f"observed download /home/shopper/Downloads/Aquila-0.0.1.AppImage {self.previous}",
            "observed launch {'platform': 'linux', 'arch': 'x64', 'version': '0.0.1'}",
            "observed terminal file AQUILA-SAVED",
            "observed fixture order Test receipt 0001 · Active",
            "observed saved desktop note",
            f"observed installed file {self.successor}",
            "observed automatic restart",
            "observed app info {'platform': 'linux', 'arch': 'x64', 'version': '0.0.3'}",
            "observed desktop note after update My saved desktop note",
            "observed saved data True",
            "observed fixture cancellation Test receipt 0001 · Cancelled and refunded",
            "observed removal complete",
        ]

    def test_no_skipped_or_duplicate_steps(self):
        for i in range(len(self.records)):
            for copies in (0, 2):
                with self.subTest(index=i, copies=copies), self.assertRaises(ValueError):
                    check_observations(
                        self.records[:i] + self.records[i:i+1] * copies + self.records[i+1:],
                        self.previous, self.successor,
                    )

    def export(self, successor=b"second"):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        root = Path(work.name)
        shop = root / "root/opt/shop"
        shop.mkdir(parents=True)
        (shop / "Aquila-0.0.1.AppImage").write_bytes(b"first")
        (shop / "Aquila-0.0.3.AppImage").write_bytes(successor)
        lines = ["fresh and offline " + BOOT, *self.records]
        with (root / "captures").open("wb") as captures:
            for name in ("finds", "gets", "opens", "session", "pays", "updates", "leaves"):
                data = b"\x89PNG\r\n\x1a\n" + name.encode()
                captures.write(name.encode() + b" " + base64.b64encode(data) + b"\n")
                lines.append(f"capture {name} {hashlib.sha256(data).hexdigest()}")
        (root / "boot.log").write_text("\n".join(lines))
        result = subprocess.run([sys.executable, str(EXPORT)], cwd=root, capture_output=True)
        return result, root / BOOT

    def test_host_artifacts_and_retention(self):
        result, out = self.export()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue((out / "listing-preview.json").exists())
        result, out = self.export(b"unexpected")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn(b"at install", result.stderr)
        self.assertFalse((out / "listing-preview.json").exists())
        self.records[9] = "observed saved data False"
        result, out = self.export()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn(b"at retention", result.stderr)
        self.assertTrue((out / "partial.json").exists())
        self.assertFalse((out / "receipt.json").exists())

    def test_manual_reopen_is_only_a_preview(self):
        self.records[6] = "observed no automatic restart, opening the installed successor manually"
        result, out = self.export()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn(b"Automatic restart unverified", result.stderr)
        self.assertFalse(json.loads((out / "receipt.json").read_text())["automatic_restart"])
        self.assertTrue((out / "listing-preview.json").exists())
