"""Review records must survive a private restore with the original judgements."""
import shutil
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from rehearse_desk import fingerprint, ledger, verify  # noqa: E402


class ReviewRecoveryTests(unittest.TestCase):
    def test_operator_verdict_restores_and_missing_verdict_is_detected(self):
        with tempfile.TemporaryDirectory() as temp:
            owner = Path(temp) / "owner"
            owner.mkdir()
            (owner / "copy.md").write_text("Sample note to the studio.", encoding="utf-8")
            records, _ = ledger._imports()
            records.register(owner, {
                "deliverable_id": "restore-test", "version": "v1", "at": "2026-12-18", "path": "copy.md",
                "kind": "copy", "title": "Recovery test", "summary": "Local recovery fixture",
                "provenance": {"source": "content-desk-outreach", "ref": "packet.md"},
            })
            item = ledger.show(owner, "restore-test")
            ledger.record_verdict(owner, {
                "deliverable_id": "restore-test", "version": "v1", "sha256": item["sha256"],
                "decision": "rate_only", "source": "hub", "ref": "local-fixture", "at": "2026-12-18T05:00:00Z",
                "judge": "operator", "score": 8, "aspect": "prose",
            })
            hashes = fingerprint(owner)
            restored = Path(temp) / "restored"
            shutil.copytree(owner, restored)
            self.assertEqual(verify(restored, hashes)["verdictFilesByJudge"], {"operator": 1})
            self.assertEqual(ledger.show(restored, "restore-test")["aspects"]["prose"]["n"], 8)
            next(restored.rglob("verdicts/*.json")).unlink()
            with self.assertRaisesRegex(ValueError, "changed"):
                verify(restored, hashes)
