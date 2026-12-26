"""Book release readiness and tracking from exact operator verdicts."""
from __future__ import annotations

import hashlib
import json
from pathlib import Path
import tempfile
import unittest

from book_studio.editions import FileEditionRepository, EDITABLE, digest
from book_studio.library import build_catalog
from book_studio.quality import QualityLedger
from book_studio.releases import (
    list_releases,
    prepare,
    readiness,
    record_event,
    status,
)


class ReleaseReadinessTests(unittest.TestCase):
    def setUp(self) -> None:
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.store = self.root / "store"
        self.edition_id = self._import_edition()

    def _import_edition(self) -> str:
        package = self.root / "edition-package"
        package.mkdir()
        files = {
            "interior.pdf": b"editable PDF fixture",
            "interior.epub": b"editable EPUB fixture",
            "source.json": b'{"title":"Test Book"}',
            "page-map.json": b'{"pages":[{"index":1,"blocks":[]}]}',
        }
        for name, data in files.items():
            (package / name).write_bytes(data)
        manifest = package / "manifest.json"
        manifest.write_text(json.dumps({
            "schema": EDITABLE,
            "book": "Test Book",
            "version": "0.1.0",
            "files": {name: digest(package / name) for name in files},
        }), encoding="utf-8")
        return FileEditionRepository(self.store).import_package(manifest, digest(manifest)).identity

    def _deliverable(self, *, publish_as_is: bool | None = None, decision: str = "rate_only", score: int = 8) -> Path:
        version = self.store / ".deliverables" / "test-book" / "v0.1.0"
        version.mkdir(parents=True, exist_ok=True)
        manifest_path = version / "manifest.json"
        if not manifest_path.exists():
            manifest_path.write_text(json.dumps({
                "schema_version": 1,
                "deliverable_id": "test-book",
                "version": "v0.1.0",
                "title": "Test Book · Proof",
                "kind": "book",
                "line": "O3",
                "at": "2026-12-15",
                "summary": "A complete test book proof.",
                "made_with": [{"name": "Test art tool", "use": "illustrations", "license": "internal"}],
                "path": f"{self.edition_id}/interior.pdf",
                "parts": [
                    {"role": "epub", "path": f"{self.edition_id}/interior.epub", "sha256": "0" * 64},
                    {"role": "preview", "path": f"{self.edition_id}/preview.png", "sha256": "1" * 64},
                ],
                "provenance": {"source": "scenario-storage", "ref": f"editions/{self.edition_id}/.edition.json"},
                "review_requested": True,
                "bytes": 1,
                "sha256": "2" * 64,
                "recorded_at": "2026-12-15T00:00:00Z",
            }), encoding="utf-8")
        if publish_as_is is not None or decision != "rate_only" or score != 8:
            verdict_dir = version / "verdicts"
            verdict_dir.mkdir(parents=True, exist_ok=True)
            verdict = {
                "schema_version": 1,
                "deliverable_id": "test-book",
                "version": "v0.1.0",
                "sha256": "2" * 64,
                "manifest_sha256": hashlib.sha256(manifest_path.read_bytes()).hexdigest(),
                "decision": decision,
                "source": "operator-chat",
                "ref": "test-verdict-1",
                "at": "2026-12-15T18:00:00Z",
                "score": score,
            }
            if publish_as_is is not None:
                verdict["publish_as_is"] = publish_as_is
            (verdict_dir / "verdict.json").write_text(json.dumps(verdict), encoding="utf-8")
        return manifest_path

    def test_unreviewed_edition_is_not_ready_and_cannot_prepare(self) -> None:
        self._deliverable()
        data = readiness(self.store)
        self.assertEqual(data["counts"]["production_ready_editions"], 0)
        edition = next(row for book in data["books"] for row in book["editions"])
        self.assertFalse(edition["production_ready"])
        self.assertEqual(edition["review_state"], "unreviewed")
        with self.assertRaisesRegex(ValueError, "not production-ready"):
            prepare(self.store, self.edition_id)

    def test_revision_verdict_blocks_prepare(self) -> None:
        self._deliverable(publish_as_is=False, decision="revise", score=4)
        data = readiness(self.store)
        edition = next(row for book in data["books"] for row in book["editions"])
        self.assertFalse(edition["production_ready"])
        self.assertEqual(edition["review_state"], "needs_revision")
        with self.assertRaisesRegex(ValueError, "not production-ready"):
            prepare(self.store, self.edition_id)

    def test_operator_approval_prepares_packet_and_tracks_events(self) -> None:
        self._deliverable(publish_as_is=True, decision="approve", score=9)
        catalog = build_catalog(self.store)
        ready = [row for book in catalog["books"] for row in book["editions"] if row["production_ready"]]
        self.assertEqual([row["edition_id"] for row in ready], [self.edition_id])
        packet = prepare(self.store, self.edition_id)
        self.assertEqual(packet["edition_id"], self.edition_id)
        self.assertEqual(packet["status"], "prepared")
        self.assertTrue(packet["operator_approval"]["publish_as_is"])
        self.assertEqual(packet["listing"]["author"], "Matt Halloran")
        directory = self.store / "releases" / self.edition_id
        self.assertTrue((directory / "release-brief.md").is_file())
        self.assertEqual(status(self.store, self.edition_id)["derived_status"], "prepared")
        record_event(self.store, self.edition_id, {"kind": "listing_opened", "evidence": "receipt.json", "url": "https://example.test/book"})
        self.assertEqual(status(self.store, self.edition_id)["derived_status"], "listed")
        with self.assertRaisesRegex(ValueError, "requires an evidence"):
            record_event(self.store, self.edition_id, {"kind": "sale", "amount": "12.99"})
        record_event(self.store, self.edition_id, {"kind": "sale", "amount": "12.99", "currency": "USD", "evidence": "order-1.json"})
        self.assertEqual(status(self.store, self.edition_id)["derived_status"], "selling")
        listing = list_releases(self.store)
        self.assertEqual(listing["count"], 1)
        self.assertEqual(listing["releases"][0]["edition_id"], self.edition_id)

    def test_open_quality_blocker_blocks_prepare_until_accepted(self) -> None:
        self._deliverable(publish_as_is=True, decision="approve", score=9)
        ledger = QualityLedger(self.root / "quality", self.store)
        ledger.sync()
        finding = ledger.create_finding({
            "edition_id": self.edition_id,
            "facet": "cover",
            "severity": "blocker",
            "statement": "Cover title is unreadable at thumbnail size.",
        })
        data = readiness(self.store)
        edition = next(row for book in data["books"] for row in book["editions"])
        self.assertEqual(edition["quality"]["status"], "blocked")
        self.assertEqual(data["counts"]["quality_blocked_editions"], 1)
        with self.assertRaisesRegex(ValueError, "quality check has 1 open blocker"):
            prepare(self.store, self.edition_id)
        ledger.update_finding(finding["id"], {
            "status": "accepted",
            "resolution_note": "Operator accepts this blocker for the private proof.",
        })
        packet = prepare(self.store, self.edition_id)
        self.assertIn("quality_check", packet)
        self.assertNotEqual(packet["quality_check"]["status"], "blocked")
        self.assertEqual(packet["quality_check"]["blocker_count"], 0)
        self.assertTrue((self.store / "releases" / self.edition_id / "release-brief.md").is_file())


if __name__ == "__main__":
    unittest.main()
