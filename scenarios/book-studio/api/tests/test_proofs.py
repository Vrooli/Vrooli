"""Proof-library storage, migration and index tests."""
from __future__ import annotations

import hashlib
import json
from pathlib import Path

import pytest
from PIL import Image

from book_studio.proofs import ProofLibrary


def _sha(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def _bundle(tmp_path: Path):
    store = tmp_path / "editions"
    manifest = {"schema": "book-studio.version-manifest.v1", "book": "test", "version": "0.1.0",
                "files": {"interior.pdf": "a" * 64}}
    manifest_bytes = (json.dumps(manifest, sort_keys=True) + "\n").encode()
    edition_id = _sha(manifest_bytes)
    edition = store / edition_id
    edition.mkdir(parents=True)
    (edition / ".edition.json").write_bytes(manifest_bytes)
    bundle = tmp_path / "bundle"
    (bundle / "covers").mkdir(parents=True)
    (bundle / "previews" / "covers").mkdir(parents=True)
    (bundle / "previews" / "spreads").mkdir(parents=True)
    (bundle / "generated" / "raw").mkdir(parents=True)
    for name, size in [
        ("previews/covers/v1-test-cover-front.png", (24, 24)),
        ("previews/covers/v1-test-cover.png", (48, 24)),
        ("previews/interior-contact-sheet.png", (20, 20)),
        ("previews/cover-directions.png", (20, 20)),
        ("previews/spreads/spread-01.png", (20, 20)),
        ("generated/raw/scene-1.png", (40, 20)),
    ]:
        Image.new("RGB", size, "white").save(bundle / name)
    (bundle / "covers" / "v1-test-cover.pdf").write_bytes(b"%PDF-1.4 test")
    (bundle / "covers" / "v1-test-cover.receipt.json").write_text("{}")
    (bundle / "proof-audit.json").write_text(json.dumps({
        "passed": True, "failures": [], "warnings": [],
        "checks": {
            "files": {"passed": True, "checked": 1},
            "pdf": {"pages": 2, "page_count_matches": True, "fonts_passed": True,
                    "dpi_passed": True, "minimum_effective_dpi": 300},
            "composition": {"passed": True}, "epub": {"passed": True},
            "art_diversity": {"all_spreads_unique": True, "unique_hashes": 1, "spreads": 1},
        },
    }))
    summary = {
        "title": "Test Book", "version": "0.1.0", "template_id": "picture-book", "page_count": 2,
        "pdf_sha256": "b" * 64, "pdf_bytes": 2, "epub_sha256": "c" * 64, "epub": {"bytes": 3},
        "covers": [{"name": "v1-test-cover", "style": "gouache-storybook-cover", "style_name": "Test Cover",
                    "front": "previews/covers/v1-test-cover-front.png",
                    "preview": "previews/covers/v1-test-cover.png",
                    "pdf": "v1-test-cover.pdf", "receipt": "v1-test-cover.receipt.json",
                    "contrast": 17.8, "palette": {"ink": "#121820"}}],
        "spreads": [{"spread": 1, "pages": [1, 2], "image": "previews/spreads/spread-01.png"}],
        "scenes": {"scene-1": {"seed": 7, "model": "flux-2-klein-4b", "raw_sha256": "d" * 64,
                                "asset_sha256": "e" * 64}},
    }
    (bundle / "proof-summary.json").write_text(json.dumps(summary))
    (bundle / "store-edition-manifest.json").write_bytes(manifest_bytes)
    (bundle / "BOOK-PROOF.md").write_text("# Test proof\n")
    return bundle, store, edition_id


def test_ingest_copies_presentation_assets_and_builds_index(tmp_path):
    bundle, store, edition_id = _bundle(tmp_path)
    library = ProofLibrary(tmp_path / "proofs")
    record = library.ingest_bundle(bundle, store_dir=store)
    assert record["proof_id"] == edition_id
    assert record["title"] == "Test Book"
    assert record["audit"]["passed"] is True
    assert [gate["id"] for gate in record["audit"]["gates"]][:3] == ["files", "pdf-pages", "pdf-fonts"]
    assert record["covers"][0]["style_id"] == "gouache-storybook-cover"
    assert record["covers"][0]["front_asset"] == "covers/v1-test-cover-front.png"
    assert record["covers"][0]["pdf_asset"] == "covers/v1-test-cover-cover.pdf"
    assert record["preview"]["contact_sheet"] == "contact-sheet.png"
    assert record["preview"]["cover_directions"] == "cover-directions.png"
    root = tmp_path / "proofs" / edition_id
    for relative in ("proof.json", "assets/covers/v1-test-cover-front.png",
                     "assets/covers/v1-test-cover-cover.pdf", "assets/contact-sheet.png",
                     "assets/scenes/scene-1.jpg", "metadata/proof-audit.json", "metadata/BOOK-PROOF.md"):
        assert (root / relative).is_file(), relative
    listed = library.list()
    assert listed["count"] == 1
    assert listed["proofs"][0]["proof_id"] == edition_id
    assert listed["proofs"][0]["cover_count"] == 1
    assert library.show(edition_id)["edition_id"] == edition_id


def test_ingest_rejects_missing_store_edition_and_asset_escape(tmp_path):
    bundle, store, edition_id = _bundle(tmp_path)
    library = ProofLibrary(tmp_path / "proofs")
    with pytest.raises(ValueError, match="not retained in the edition store"):
        library.ingest_bundle(bundle, store_dir=tmp_path / "empty-store")
    record = library.ingest_bundle(bundle, store_dir=store)
    assert record["proof_id"] == edition_id
    asset = library.asset_path(edition_id, "covers/v1-test-cover-front.png")
    assert asset.is_file()
    with pytest.raises(ValueError):
        library.asset_path(edition_id, "../proof.json")
    with pytest.raises(ValueError):
        library.asset_path(edition_id, "/etc/passwd")


def test_ingest_is_idempotent_and_replaces_previous_assets(tmp_path):
    bundle, store, edition_id = _bundle(tmp_path)
    library = ProofLibrary(tmp_path / "proofs")
    first = library.ingest_bundle(bundle, store_dir=store)
    (tmp_path / "proofs" / edition_id / "assets" / "stale.txt").write_text("stale")
    second = library.ingest_bundle(bundle, store_dir=store)
    assert first["covers"] == second["covers"]
    assert not (tmp_path / "proofs" / edition_id / "assets" / "stale.txt").exists()


def test_rebuild_from_retained_edition_recreates_presentation_assets(tmp_path):
    from pypdf import PdfWriter
    store = tmp_path / "editions"
    edition_id = "f" * 64
    edition = store / edition_id
    (edition / "covers").mkdir(parents=True)
    (edition / "assets" / "art").mkdir(parents=True)
    manifest = {"schema": "book-studio.version-manifest.v1", "book": "test", "title": "Rebuilt Book",
                "version": "0.2.0-rebuilt", "engine_package_version": "0.2.0", "template_id": "picture-book",
                "book_type": "picture-book", "files": {}}
    (edition / ".edition.json").write_text(json.dumps(manifest, sort_keys=True) + "\n")
    # make the manifest hash match the edition id
    manifest_bytes = (json.dumps(manifest, indent=2, sort_keys=True) + "\n").encode()
    edition_id = hashlib.sha256(manifest_bytes).hexdigest()
    target = store / edition_id
    edition.rename(target)
    (target / ".edition.json").write_bytes(manifest_bytes)
    def write_pdf(path: Path, pages: int):
        writer = PdfWriter()
        for _ in range(pages):
            writer.add_blank_page(width=612, height=612)
        with path.open("wb") as handle:
            writer.write(handle)
    write_pdf(target / "interior.pdf", 4)
    write_pdf(target / "covers" / "cover-1.pdf", 1)
    (target / "interior.epub").write_bytes(b"epub")
    Image.new("RGB", (40, 20), "white").save(target / "assets" / "art" / "scene-1.png")
    (target / "package-manifest.json").write_text(json.dumps({
        "title": "Rebuilt Book", "package_version": "0.2.0", "template_id": "picture-book", "page_count": 4,
        "files": {"interior.pdf": {"sha256": "a" * 64, "bytes": 1}, "interior.epub": {"sha256": "b" * 64, "bytes": 4}},
        "toolchain": {"pdf": {"composition_checks": {"page_count_multiple": {"passed": True}}}},
    }))
    (target / "source.json").write_text(json.dumps({
        "title": "Rebuilt Book", "spreads": [{"id": "s1", "art_reference": {
            "path": "assets/art/scene-1.png", "sha256": "c" * 64, "prompt": "A scene", "model": "flux-2-klein-4b",
            "seed": 9, "source_style_id": "gouache-picturebook-illustration", "runtime_tier": "local-gpu"}}],
    }))
    (target / "template-plan.json").write_text(json.dumps({
        "title": "Rebuilt Book", "front_matter_pages": 0, "back_matter_pages": 0,
        "spreads": [{"spread_id": "s1", "page_type": "FB"}, {"spread_id": "s2", "page_type": "HP"}],
    }))
    (target / "proof-audit.json").write_text(json.dumps({
        "passed": True, "failures": [], "warnings": [],
        "checks": {"files": {"passed": True, "checked": 1}, "composition": {"passed": True}},
    }))
    (target / "BOOK-PROOF.md").write_text("# rebuilt\n")
    (target / "covers" / "cover-1.receipt.json").write_text(json.dumps({
        "pdf_sha256": "d" * 64, "trim": {"width_in": 8.5, "height_in": 8.5},
        "geometry": {"bleed_in": "0.125", "spine_width_in": "0.075"},
        "inputs": {"interior_pdf_sha256": "e" * 64},
        "generated_direction": {"style_id": "gouache-storybook-cover", "style_name": "Gouache Storybook",
                                "art_sha256": "f" * 64, "zone_contrast": 17.8, "raw_zone_contrast": 2.6,
                                "title_zone": {"band": "top"}, "needs_title_wash": True,
                                "palette": {"paper": "#fff", "ink": "#111", "accent": "#333"},
                                "fonts": {"body": {"family": "Andika"}, "display": {"family": "Archivo"}}},
    }))
    library = ProofLibrary(tmp_path / "proofs")
    record = library.rebuild_from_edition(store, edition_id)
    assert record["title"] == "Rebuilt Book"
    assert record["version"] == "0.2.0"
    assert record["audit"]["passed"] is True
    assert record["covers"][0]["style_id"] == "gouache-storybook-cover"
    assert record["covers"][0]["front_asset"] == "covers/cover-1-front.png"
    assert len(record["scenes"]) == 1 and record["scenes"][0]["seed"] == 9
    assert len(record["spreads"]) == 2
    assert library.list()["count"] == 1
    proof_dir = tmp_path / "proofs" / edition_id / "assets"
    assert (proof_dir / "contact-sheet.png").is_file()
    assert (proof_dir / "spreads" / "spread-01.png").is_file()
    assert (proof_dir / "scenes" / "scene-1.jpg").is_file()
