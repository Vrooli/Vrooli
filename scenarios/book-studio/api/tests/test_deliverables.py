"""Deliverable registration links retained book editions to the weekly report."""
from __future__ import annotations

import hashlib
import json
from pathlib import Path

from book_studio.deliverables import build_manifest, identity_for, register_edition, sync_store
from book_studio.library import build_catalog


def _write_edition(store: Path, *, template_id: str = "picture-book",
                   version: str = "0.1.0-generated-proof", interactive: dict | None = None) -> Path:
    store.mkdir(parents=True, exist_ok=True)
    directory = store / "pending-edition"
    directory.mkdir()
    files = {}
    names = ["interior.pdf", "interior.epub", "source.json", "page-map.json", "proof-audit.json",
             "BOOK-PROOF.md", "scene-provenance.json", "covers/v1-test-cover.pdf"]
    if interactive:
        names = ["interactive.html", "interior.pdf", "interior.epub", "interactive-manifest.json",
                 "source.json", "print-proof.png", "phone.png", "keys.png", "page-map.json"]
    for name in names:
        path = directory / name
        path.parent.mkdir(parents=True, exist_ok=True)
        if name.endswith(".json"):
            if name == "proof-audit.json":
                payload = {"passed": True}
            elif name == "scene-provenance.json":
                payload = {"scene-1": {"model": "flux-2-klein-4b"}, "scene-2": {"model": "flux-2-klein-4b"}}
            elif name == "page-map.json":
                payload = {"page_count": 24, "pages": [{}] * 24}
            elif name == "source.json":
                payload = {"provenance": {"generation_runs": [{"model": "flux-2-klein-4b"}]}}
            else:
                payload = {"test": True}
            path.write_text(json.dumps(payload), encoding="utf-8")
        else:
            path.write_bytes(b"%PDF-1.4 test\n" if name.endswith(".pdf") else b"test\n")
        files[name] = "0" * 64 if not name.endswith(".pdf") else "1" * 64
    manifest = {
        "schema": "book-studio.version-manifest.v1",
        "book": "A Test Book",
        "title": "A Test Book",
        "version": version,
        "template_id": template_id,
        "files": files,
    }
    if interactive:
        manifest["book"] = "A Test Book — A Test Book · Lesson first"
        manifest["interactive"] = interactive
    manifest_bytes = json.dumps(manifest).encode("utf-8")
    (directory / ".edition.json").write_bytes(manifest_bytes)
    identity = hashlib.sha256(manifest_bytes).hexdigest()
    target = store / identity
    directory.rename(target)
    return target


def test_build_manifest_derives_proof_deliverable(tmp_path):
    store = tmp_path / "editions"
    edition = _write_edition(store)
    deliverable_id, version, kind = identity_for(edition)
    assert (deliverable_id, version, kind) == ("a-test-book-picture-book", "v0.1.0", "book")
    record = build_manifest(edition, at="2026-12-16")
    assert record["kind"] == "book"
    assert record["line"] == "O3"
    assert record["at"] == "2026-12-16"
    assert record["path"].endswith("/interior.pdf")
    assert record["preview"]["path"].endswith("/covers/v1-test-cover.pdf")
    assert "weekly_outcome" in record and record["weekly_outcome"]["summary"]
    assert "24-page" in record["summary"]
    assert "2 unique generated scenes" in record["summary"]
    assert any("FLUX" in row["license"] for row in record["made_with"])
    roles = {part["role"] for part in record["parts"]}
    assert {"epub", "source", "proof-audit", "cover-test-cover"} <= roles


def test_register_edition_is_idempotent_and_visible_in_catalog(tmp_path):
    store = tmp_path / "editions"
    edition = _write_edition(store)
    identity = edition.name
    first = register_edition(store, identity, at="2026-12-16")
    assert first["status"] == "registered"
    manifest_path = store / ".deliverables" / "a-test-book-picture-book" / "v0.1.0" / "manifest.json"
    assert manifest_path.is_file()
    stored = json.loads(manifest_path.read_text(encoding="utf-8"))
    assert stored["path"] == f"{identity}/interior.pdf"
    assert stored["bytes"] > 0 and stored["sha256"]
    second = register_edition(store, identity, at="2026-12-16")
    assert second["status"] == "exists"
    catalog = build_catalog(store)
    assert catalog["counts"]["deliverable_records"] == 1
    book = next(item for item in catalog["books"] if item["key"] == "a-test-book")
    edition_row = book["editions"][0]
    assert edition_row["primary_deliverable"]["weekly_outcome"]["title"].startswith("A Test Book")


def test_interactive_edition_manifest_and_sync(tmp_path):
    store = tmp_path / "editions"
    edition = _write_edition(
        store, template_id="interactive-lesson",
        version="0.3.0-interactive-lesson-first",
        interactive={"lesson_title": "A Test Book", "lesson_slug": "a-test-book", "style_id": "workbook-staged-writer",
                     "variant": {"slug": "lesson-first", "label": "Lesson first"}},
    )
    deliverable_id, version, kind = identity_for(edition)
    assert (deliverable_id, version, kind) == ("a-test-book", "v0.3.0-interactive-lesson-first", "workbook")
    manifest = build_manifest(edition, at="2026-12-16")
    assert manifest["path"].endswith("/interactive.html")
    assert manifest["preview"]["path"].endswith("/print-proof.png")
    assert manifest["kind"] == "workbook"
    assert "lesson first" in manifest["weekly_outcome"]["title"].lower()
    result = sync_store(store, at="2026-12-16")
    assert result["registered"] == 1 and not result["errors"]
