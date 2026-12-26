"""Proof builder helper tests for presentation geometry and manifest planning."""
from __future__ import annotations

import json
from pathlib import Path

from PIL import Image

from book_studio.proof_builder import _crop_cover_front, _sanitize_config, build_page_map


def test_build_page_map_orders_front_spread_and_back_pages():
    plan = {"front_matter_pages": 4, "back_matter_pages": 4,
            "spreads": [
                {"spread_id": "s-01", "page_type": "FB"},
                {"spread_id": "s-02", "page_type": "HP"},
            ]}
    mapping = build_page_map(plan, "demo-book", "0.1.0")
    assert mapping["page_count"] == 12
    assert [row["kind"] for row in mapping["pages"]] == (
        ["front-matter"] * 4 + ["spread"] * 4 + ["back-matter"] * 4
    )
    assert mapping["pages"][4] == {"page": 5, "kind": "spread", "side": "left",
                                   "page_type": "FB", "spread_id": "s-01"}
    assert mapping["pages"][9] == {"page": 10, "kind": "back-matter", "side": "left",
                                   "page_type": None, "spread_id": None}


def test_crop_cover_front_uses_receipt_geometry():
    wrap = Image.new("RGB", (600, 300), "white")
    receipt = {"geometry": {"bleed_in": "0.125", "spine_width_in": "0.1"},
               "trim": {"width_in": 2, "height_in": 2}}
    # 120 dpi gives left = (0.125 + 2 + 0.1) * 120 = 267, width = 240, height = 240.
    cropped = _crop_cover_front(wrap, receipt)
    assert cropped.size == (240, 240)


def test_sanitize_config_resolves_relative_paths_and_defaults(tmp_path):
    config_path = tmp_path / "proof.json"
    config_path.write_text(json.dumps({
        "book_key": "demo-book", "title": "Demo Book", "version": "0.1.0",
        "store_version": "0.1.0-generated-proof", "template_id": "novel",
        "source": "source.json", "package_root": "packages", "work_dir": "work",
    }), encoding="utf-8")
    resolved = _sanitize_config(json.loads(config_path.read_text()), config_path)
    assert resolved["source"] == str((tmp_path / "source.json").resolve())
    assert resolved["package_root"] == str((tmp_path / "packages").resolve())
    assert resolved["work_dir"] == str((tmp_path / "work").resolve())
    assert resolved["covers"] == []
    assert resolved["require_unique_art"] is True
    assert resolved["ocr"] is True
    assert resolved["allow_existing_package"] is False
    assert resolved["register_deliverable"] is True
    assert resolved["review_requested"] is True
    assert resolved["guidance"]["posture"] == "adaptive"
    assert resolved["guidance"]["skills"] == [
        "book-studio-book-design", "book-studio-cover-design", "book-studio-illustration-design",
    ]
    assert "launchpad skills" in resolved["guidance"]["note"]


def test_sanitize_config_preserves_explicit_guidance(tmp_path):
    config_path = tmp_path / "proof.json"
    config_path.write_text(json.dumps({
        "book_key": "demo-book", "title": "Demo Book", "version": "0.1.0",
        "store_version": "0.1.0-generated-proof", "template_id": "novel",
        "source": "source.json", "package_root": "packages", "work_dir": "work",
        "guidance": {
            "posture": "open",
            "skills": [{"id": "book-studio-book-design", "revision": 2, "usage": "adapted"}],
            "deviations": [{"note": "Commissioned a bespoke plate treatment", "why": "the default frame capped the scene"}],
        },
    }), encoding="utf-8")
    resolved = _sanitize_config(json.loads(config_path.read_text()), config_path)
    assert resolved["guidance"]["posture"] == "open"
    assert resolved["guidance"]["skills"][0]["usage"] == "adapted"
    assert resolved["guidance"]["deviations"][0]["why"].startswith("the default frame")
