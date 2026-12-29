"""Proof audit verifies hashes, PDF/EPUB structure, art diversity and optional OCR."""
from __future__ import annotations

import hashlib
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch
from zipfile import ZIP_DEFLATED, ZIP_STORED, ZipFile, ZipInfo

ENGINE = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
if str(ENGINE) not in sys.path:
    sys.path.insert(0, str(ENGINE))

import proof_audit


class ProofAuditUnitTests(unittest.TestCase):
    def test_visual_review_requires_exact_art_and_complete_observations(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            (root / "interior.pdf").write_bytes(b"proof")
            (root / "plate.jpg").write_bytes(b"art")
            manifest = {"figures": [{"id": "p1", "path": "plate.jpg"}]}
            pending = proof_audit.inspect_continuity(root, manifest, None)
            self.assertIsNone(pending["passed"])
            review = {"edition": pending["expected"], "observations": {}}
            def passes():
                return proof_audit.inspect_continuity(root, manifest, review)["passed"]

            self.assertFalse(passes())
            note = dict(cast="same bob", material="torn edge", setting="moonlit sill", decision="revise")
            review["observations"]["p1"] = note
            self.assertFalse(passes())
            note["decision"] = "keep"
            self.assertTrue(passes())
            review["cover_sha256"] = "absent"
            self.assertFalse(passes())
            del review["cover_sha256"]
            (root / "plate.jpg").write_bytes(b"replacement")
            self.assertFalse(passes())

    def test_file_hash_verification_reports_missing_and_mismatched_files(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            (root / "a.txt").write_text("hello")
            expected = hashlib.sha256(b"hello").hexdigest()
            ok = proof_audit.verify_file_hashes(root, {"a.txt": expected})
            self.assertTrue(ok["passed"])
            bad = proof_audit.verify_file_hashes(root, {"a.txt": "0" * 64, "missing.txt": "1" * 64})
            self.assertFalse(bad["passed"])
            self.assertEqual(bad["mismatches"], ["a.txt"])
            self.assertEqual(bad["missing"], ["missing.txt"])

    def test_art_diversity_detects_reused_spread_assets(self):
        unique = proof_audit.inspect_art_diversity({"figures": [
            {"path": "a.png", "sha256": "a" * 64},
            {"path": "b.png", "sha256": "b" * 64},
        ]})
        self.assertTrue(unique["all_spreads_unique"])
        self.assertEqual(unique["unique_hashes"], 2)
        reused = proof_audit.inspect_art_diversity({"figures": [
            {"path": "a.png", "sha256": "a" * 64},
            {"path": "a.png", "sha256": "a" * 64},
        ]})
        self.assertFalse(reused["all_spreads_unique"])
        self.assertEqual(reused["max_reuse"], 2)

    def test_art_lettering_ocr_flags_confident_text_but_ignores_short_noise(self):
        blocks = {"one.png": [
            {"text": "THE END", "confidence": 0.95},
            {"text": "oe", "confidence": 0.99},
            {"text": "noise", "confidence": 0.4},
        ], "two.png": [{"text": "watercolor", "confidence": 0.2}]}
        with tempfile.TemporaryDirectory() as temp:
            paths = [Path(temp) / name for name in blocks]
            for path in paths:
                path.write_text("x")
            with patch.object(proof_audit, "_ocr_blocks", side_effect=lambda path: blocks[path.name]):
                report = proof_audit.inspect_art_lettering(paths)
            self.assertFalse(report["passed"])
            self.assertEqual(len(report["failures"]), 1)
            self.assertEqual(report["rows"][0]["suspects"][0]["text"], "THE END")

    def test_epub_structure_requires_stored_mimetype_and_core_documents(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / "book.epub"
            with ZipFile(path, "w") as archive:
                info = ZipInfo("mimetype", (2026, 1, 1, 0, 0, 0)); info.compress_type = ZIP_STORED
                archive.writestr(info, "application/epub+zip")
                for name in ("META-INF/container.xml", "EPUB/package.opf", "EPUB/nav.xhtml", "EPUB/text/book.xhtml"):
                    item = ZipInfo(name, (2026, 1, 1, 0, 0, 0)); item.compress_type = ZIP_DEFLATED
                    archive.writestr(item, "<x/>")
            self.assertTrue(proof_audit.inspect_epub_structure(path)["passed"])
            with ZipFile(path) as archive:
                names = archive.namelist()
            self.assertIn("EPUB/package.opf", names)

    def test_retained_proof_manifest_audits_without_blocking_failures(self):
        root = ENGINE.parents[5]
        manifests = sorted(root.glob("artifacts/book-proof-*/packages/*/*/source/manifest.json"))
        store = Path.home() / ".vrooli/data/vrooli/book-studio/editions"
        for path in sorted(store.glob("*/package-manifest.json")):
            try:
                data = json.loads(path.read_text(encoding="utf-8"))
            except (OSError, json.JSONDecodeError):
                continue
            if isinstance(data, dict) and data.get("template_id"):
                manifests.append(path)
        if not manifests:
            self.skipTest("no retained proof manifest in this checkout or store")
        # Audit the most recently retained manifest so newly generated proofs
        # are covered without assuming hash-sorted order picks the newest one.
        manifests.sort(key=lambda path: path.stat().st_mtime)
        report = proof_audit.inspect_manifest(manifests[-1])
        self.assertTrue(report["passed"], report["failures"])
        self.assertTrue(report["checks"]["pdf"]["fonts_passed"])
        self.assertTrue(report["checks"]["epub"]["passed"])
        self.assertTrue(report["checks"]["composition"]["passed"])


if __name__ == "__main__":
    unittest.main()
