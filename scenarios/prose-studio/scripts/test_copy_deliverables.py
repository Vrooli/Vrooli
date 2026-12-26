"""Tests for the Content Desk -> Prose Studio copy bridge."""
from __future__ import annotations

import json
from pathlib import Path
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import copy_deliverables as bridge  # noqa: E402

PACKET = """# Approval packet — Aquila — AQ-001

**Status:** prepared_not_submitted
**Campaign:** `aquila-launch-partners` · **Line:** O15 · **Project:** vrooli-marketing
**Lead:** Console.dev <hello@console.dev>

## Exact first message (draft)

**To:** Console.dev <hello@console.dev>
**Subject:** Aquila: a browser workspace for coding-agent work

```text
Hi __VERIFY_PUBLIC_CONTACT_NAME__ — I am building Aquila.

__APPROVED_FOOTER_SENDER_IDENTITY_AND_OPT_OUT__
```

This is the first node of a complete branching script.
"""


class ReadPacketTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.dir = Path(self.temp.name) / "prepared" / "aquila-launch-partners" / "AQ-001"
        self.dir.mkdir(parents=True)
        self.path = self.dir / "packet.md"
        self.path.write_text(PACKET, encoding="utf-8")

    def test_extracts_the_exact_reader_facing_copy(self):
        record = bridge._read_packet(self.path)
        self.assertEqual(record["id"], "outreach-aq-001")
        self.assertEqual(record["line"], "O15")
        self.assertEqual(record["subject"], "Aquila: a browser workspace for coding-agent work")
        self.assertEqual(record["recipient"], "Console.dev <hello@console.dev>")
        self.assertIn("I am building Aquila.", record["copy"])
        self.assertNotIn("This is the first node", record["copy"])
        self.assertNotIn("**To:**", record["copy"])

    def test_manifest_is_a_reviewable_copy(self):
        manifest = bridge._manifest(bridge._read_packet(self.path), at="2026-12-18")
        self.assertEqual(manifest["kind"], "copy")
        self.assertEqual(manifest["version"], "v1")
        self.assertEqual(manifest["path"], "outreach-aq-001/v1/copy.md")
        self.assertTrue(manifest["review_requested"])
        self.assertEqual(manifest["line"], "O15")
        self.assertEqual(manifest["provenance"]["source"], "content-desk-outreach")
        self.assertLessEqual(len(manifest["summary"]), 400)

    def test_registration_retains_the_copy_and_is_idempotent(self):
        record = bridge._read_packet(self.path)
        owner = Path(self.temp.name) / "owner"
        first = bridge.register_record(owner, record, runtime_home=None)
        self.assertEqual(first["deliverable_id"], "outreach-aq-001")
        retained = owner / "outreach-aq-001" / "v1" / "copy.md"
        self.assertIn("I am building Aquila.", retained.read_text(encoding="utf-8"))
        manifest = json.loads((owner / ".deliverables" / "outreach-aq-001" / "v1" / "manifest.json").read_text(encoding="utf-8"))
        self.assertEqual(manifest["kind"], "copy")
        second = bridge.register_record(owner, record, runtime_home=None)
        self.assertEqual(second["deliverable_id"], "outreach-aq-001")
        self.assertEqual(second["version"], "v1")


if __name__ == "__main__":
    unittest.main()
