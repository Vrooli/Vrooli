"""Guidance recorded at build time survives snapshot rebuilds.

Builder configs carry the explicit posture/skills/deviations for an edition.
The retained package stores that block as ``guidance.json``; snapshot sync must
read it back instead of overwriting a recorded build with ``unrecorded``.
"""
from __future__ import annotations

import hashlib
import json
from pathlib import Path

from book_studio.quality import QualityLedger
from book_studio.snapshot import _config_guidance, build_snapshot


def _write(path: Path, value) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(value, indent=2, sort_keys=True) + "\n", encoding="utf-8")


def _edition(store: Path) -> str:
    stage = store.parent / ".guidance-stage"
    stage.mkdir(parents=True)
    source = {
        "schema_version": 1, "template_id": "picture-book", "title": "Recorded Guidance",
        "provenance": {"generated_with_ai": True, "content_origin": "test", "generation_runs": []},
        "spreads": [],
    }
    _write(stage / "source.json", source)
    _write(stage / "template-plan.json", {
        "template_id": "picture-book", "title": "Recorded Guidance", "page_count": 32,
        "trim": {"width_in": 8.5, "height_in": 8.5},
    })
    _write(stage / "package-manifest.json", {"page_version": "0.1.0", "page_count": 32})
    _write(stage / "guidance.json", {
        "posture": "open",
        "ambition": "Make the most memorable read-aloud picture book in this category",
        "skills": [{"id": "book-studio-book-design", "revision": 2, "usage": "launchpad"}],
        "deviations": [{"note": "Commissioned a bespoke cover plate", "why": "defaults capped the concept"}],
        "recorded": True,
    })
    files = {
        path.relative_to(stage).as_posix(): hashlib.sha256(path.read_bytes()).hexdigest()
        for path in sorted(stage.rglob("*")) if path.is_file()
    }
    manifest = {
        "schema": "book-studio.version-manifest.v1", "book": "recorded-guidance",
        "title": "Recorded Guidance", "version": "0.2.0-generated-proof",
        "template_id": "picture-book", "book_type": "picture-book", "files": files,
        "source_sha256": files["source.json"], "page_map_hash": files["template-plan.json"],
    }
    manifest_path = stage / "manifest.json"
    _write(manifest_path, manifest)
    edition_id = hashlib.sha256(manifest_path.read_bytes()).hexdigest()
    target = store / edition_id
    target.mkdir(parents=True)
    for path in sorted(stage.rglob("*")):
        if path.is_file() and path.name != "manifest.json":
            dest = target / path.relative_to(stage)
            dest.parent.mkdir(parents=True, exist_ok=True)
            dest.write_bytes(path.read_bytes())
    (target / ".edition.json").write_bytes(manifest_path.read_bytes())
    import shutil

    shutil.rmtree(stage)
    return edition_id


def test_recorded_guidance_survives_sync_rebuild(tmp_path):
    store = tmp_path / "editions"
    store.mkdir()
    edition_id = _edition(store)
    snapshot = build_snapshot(store, edition_id)
    assert snapshot["guidance"]["posture"] == "open"
    assert snapshot["guidance"]["recorded"] is True
    assert snapshot["guidance"]["ambition"].startswith("Make the most memorable")
    assert snapshot["guidance"]["skills"][0]["id"] == "book-studio-book-design"
    assert snapshot["guidance"]["deviations"][0]["why"].startswith("defaults capped")
    assert not any(item.startswith("guidance:") for item in snapshot["unknowns"])

    ledger = QualityLedger(tmp_path / "quality", store)
    ledger.sync()
    rebuilt = ledger.snapshot(edition_id)
    assert rebuilt["guidance"]["posture"] == "open"
    assert rebuilt["guidance"]["recorded"] is True
    assert rebuilt["guidance"]["skills"][0]["id"] == "book-studio-book-design"
    assert rebuilt["snapshot_id"] == snapshot["snapshot_id"]


def test_build_config_guidance_requires_exact_source_hash_match(tmp_path):
    source = tmp_path / "source.json"
    source.write_text(json.dumps({"title": "Recorded Guidance"}), encoding="utf-8")
    source_hash = hashlib.sha256(source.read_bytes()).hexdigest()
    config_root = tmp_path / "proofs" / "demo"
    _write(config_root / "proof-config.json", {
        "book_key": "recorded-guidance", "title": "Recorded Guidance",
        "version": "0.2.0", "store_version": "0.2.0-generated-proof",
        "template_id": "picture-book", "source": "../../source.json",
        "guidance": {
            "posture": "adaptive", "skills": ["book-studio-book-design"],
            "deviations": [{"note": "Bespoke cover plate"}],
        },
    })
    # source path resolves two levels above the config directory (tmp_path/source.json)
    manifest = {
        "template_id": "picture-book", "book": "recorded-guidance",
        "title": "Recorded Guidance", "version": "0.2.0-generated-proof",
        "source_sha256": source_hash,
    }
    found = _config_guidance(manifest, config_root=tmp_path / "proofs")
    assert found["posture"] == "adaptive"
    assert found["recorded"] is True
    assert found["source"].startswith("build-config:")
    assert found["config_sha256"]
    wrong_source = {**manifest, "source_sha256": "0" * 64}
    assert _config_guidance(wrong_source, config_root=tmp_path / "proofs") == {}
