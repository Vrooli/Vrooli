"""Production snapshots, structured findings, propagation and trust ledger tests."""
from __future__ import annotations

import hashlib
import json
from pathlib import Path
import re

import pytest

from book_studio.quality import QualityConflict, QualityError, QualityLedger, QualityNotFound
from book_studio.quality import main as quality_main
from book_studio.snapshot import build_snapshot, load_quality_config


def _write(path: Path, value) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    if isinstance(value, (dict, list)):
        path.write_text(json.dumps(value, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    else:
        path.write_text(str(value), encoding="utf-8")


def _edition(store: Path, *, key: str, style: str, model: str = "flux-2-klein-4b",
             posture: str = "adaptive", skill: str = "book-studio-book-design") -> str:
    files = {}
    staging = store.parent / f".stage-{key}"
    if staging.exists():
        import shutil

        shutil.rmtree(staging)
    staging.mkdir(parents=True)
    source = {
        "schema_version": 1,
        "template_id": "picture-book",
        "title": f"Book {key}",
        "subtitle": "A test story",
        "reader_promise": "A clear promise",
        "language": "en",
        "design": {"paper": "#fff", "accent": "#a33"},
        "provenance": {
            "generated_with_ai": True,
            "content_origin": "Generated test proof",
            "generation_runs": [{
                "date": "2026-12-16", "model": model, "tier": "local-gpu", "route": "image-tools-ai",
                "style_id": "gouache-picturebook-illustration", "seed": 7, "job_id": "job-7",
                "prompt_sha256": "a" * 64, "output_sha256": "b" * 64, "output_asset": f"assets/{key}.jpg",
            }],
            "guidance": {
                "posture": posture,
                "skills": [{"id": skill, "revision": 2, "usage": "applied"}],
                "deviations": [{"note": "Used a larger title than the default"}],
                "recorded": True,
            },
        },
        "spreads": [{
            "id": "s-01", "page_type": "FB",
            "art_reference": {
                "path": f"assets/{key}.jpg", "sha256": "c" * 64, "model": model, "seed": 7,
                "source_job_id": "job-7", "source_style_id": "gouache-picturebook-illustration",
                "source_style_name": "Gouache", "prompt_sha256": "a" * 64,
                "form": {"palette": "warm", "lighting": "soft"},
                "aesthetic_refs": ["surfaces-materials-finishes#paper"],
            },
        }],
    }
    plan = {
        "template_id": "picture-book", "title": f"Book {key}", "page_count": 32,
        "trim": {"width_in": 8.5, "height_in": 8.5}, "front_matter_pages": 4, "back_matter_pages": 4,
        "spread_count": 12, "total_words": 400, "distinct_page_types": 6,
    }
    for name, value in {
        "interior.pdf": "%PDF-1.7",
        "interior.epub": "test",
        "page-map.json": {},
        "covers/v1.pdf": "%PDF-1.7 test wrap",
        "source.json": source,
        "template-plan.json": plan,
        "package-manifest.json": {
            "package_version": "0.1.0", "template_id": "picture-book", "page_count": 32,
            "trim": {"width_in": 8.5, "height_in": 8.5},
            "typography": {"body": {"id": "literata", "family": "Literata"}},
            "toolchain": {"pdf": {"composition_checks": {"page_count_multiple": {"passed": True}}}},
            "digital": {"conformance": {"status": "passed"}},
            "figures": [{"rights": "Original AI-generated illustration"}],
        },
        "proof-audit.json": {
            "passed": True, "failures": [], "warnings": ["cover legibility notice"],
            "checks": {"files": {"passed": True}, "composition": {"passed": True}, "ocr": {"passed": True}},
        },
        "scene-provenance.json": {
            "scene-1": {"asset_path": f"assets/{key}.jpg", "asset_sha256": "c" * 64, "model": model,
                        "seed": 7, "style_id": "gouache-picturebook-illustration", "job_id": "job-7"},
        },
        "covers/v1.receipt.json": {
            "pdf_sha256": hashlib.sha256(b"%PDF-1.7 test wrap").hexdigest(), "physical_proof_status": "not_run",
            "trim": {"width_in": 8.5, "height_in": 8.5},
            "geometry": {"bleed_in": "0.125", "spine_width_in": "0.2"},
            "inputs": {"interior_pdf_sha256": "e" * 64},
            "generated_direction": {
                "style_id": style, "style_name": style.title(), "art_sha256": "f" * 64,
                "zone_contrast": 12.5, "raw_zone_contrast": 4.2, "needs_title_wash": True,
                "title_zone": {"band": "top"}, "palette": {"paper": "#fff", "ink": "#111"},
                "fonts": {"display": {"id": "archivo", "family": "Archivo", "license": "OFL-1.1"},
                          "body": {"id": "literata", "family": "Literata", "license": "OFL-1.1"}},
            },
        },
        "cover-directions/v1.json": {
            "role": "cover", "style_id": style, "style_name": style.title(), "seed": 11,
            "route": {"id": "image-tools-ai"},
            "provenance": {"prompt_sha256": "1" * 64, "seed": 11},
            "form": {"palette": {"option": "warm", "source": "set"},
                     "composition": {"option": "quiet", "source": "random"}},
            "form_axis_sources": {"palette": "set", "composition": "random"},
            "output": {"width_px": 1500, "height_px": 2250},
        },
        "art-directions/s-01.json": {
            "role": "illustration", "style_id": "gouache-picturebook-illustration",
            "style_name": "Gouache", "seed": 7, "route": {"id": "image-tools-ai"},
            "provenance": {"prompt_sha256": "a" * 64, "negative_sha256": "9" * 64, "seed": 7},
            "form": {"palette": {"option": "warm", "source": "default"}},
            "form_axis_sources": {"palette": "default"},
            "output": {"width_px": 2550, "height_px": 1275},
        },
    }.items():
        _write(staging / name, value)
    for path in sorted(staging.rglob("*")):
        if path.is_file() and path.name != "manifest.json":
            files[path.relative_to(staging).as_posix()] = hashlib.sha256(path.read_bytes()).hexdigest()
    manifest = {
        "schema": "book-studio.version-manifest.v1",
        "book": key, "title": f"Book {key}", "version": "0.1.0-generated-proof",
        "template_id": "picture-book", "book_type": "picture-book", "files": files,
        "source_sha256": files["source.json"], "page_map_hash": files["template-plan.json"],
    }
    manifest_path = staging / "manifest.json"
    _write(manifest_path, manifest)
    edition_id = hashlib.sha256(manifest_path.read_bytes()).hexdigest()
    target = store / edition_id
    target.mkdir(parents=True, exist_ok=True)
    for path in staging.iterdir():
        if path.name == "manifest.json":
            continue
        dest = target / path.name
        if path.is_dir():
            import shutil

            shutil.copytree(path, dest, dirs_exist_ok=True)
        else:
            dest.parent.mkdir(parents=True, exist_ok=True)
            dest.write_bytes(path.read_bytes())
    (target / ".edition.json").write_bytes(manifest_path.read_bytes())
    import shutil

    shutil.rmtree(staging)
    return edition_id


def _fixture(tmp_path: Path):
    store = tmp_path / "editions"
    store.mkdir()
    first = _edition(store, key="one", style="gouache-storybook-cover")
    second = _edition(store, key="two", style="gouache-storybook-cover", posture="strict")
    third = _edition(store, key="three", style="risograph-zine-cover")
    return store, first, second, third


def test_snapshot_captures_posture_forms_guidance_and_unknowns(tmp_path):
    store, first, _second, _third = _fixture(tmp_path)
    snapshot = build_snapshot(store, first)
    assert snapshot["schema_version"] == "book-studio.production-snapshot.v1"
    assert snapshot["book"]["title"] == "Book one"
    assert snapshot["guidance"]["posture"] == "adaptive"
    assert snapshot["guidance"]["skills"][0]["id"] == "book-studio-book-design"
    skill_path = Path(__file__).resolve().parents[2] / "skills" / "book-studio-book-design" / "SKILL.md"
    assert snapshot["guidance"]["skills"][0]["digest"] == hashlib.sha256(skill_path.read_bytes()).hexdigest()[:12]
    assert snapshot["guidance"]["deviations"][0]["note"].startswith("Used a larger title")
    assert snapshot["recipe"]["routes"] == ["image-tools-ai"]
    assert snapshot["recipe"]["models"] == ["flux-2-klein-4b"]
    assert snapshot["recipe"]["fonts"]
    cover = snapshot["recipe"]["styles"]["covers"][0]
    assert cover["style_id"] == "gouache-storybook-cover"
    assert {row["axis"]: row["source"] for row in cover["form"]} == {
        "palette": "set", "composition": "random",
    }
    illustration = snapshot["recipe"]["styles"]["illustrations"][0]
    assert illustration["style_id"] == "gouache-picturebook-illustration"
    assert illustration["form"][0]["source"] == "default"
    assert illustration["route"] == "image-tools-ai"
    assert illustration["job_id"] == "job-7"
    assert snapshot["evidence"]["audit"]["passed"] is True
    assert snapshot["evidence"]["audit"]["warnings"] == ["cover legibility notice"]
    assert snapshot["features"]["cover_styles"] == ["gouache-storybook-cover"]
    assert snapshot["features"]["skills"] == ["book-studio-book-design@2"]
    assert snapshot["features"]["posture"] == "adaptive"
    assert snapshot["unknowns"] == []
    # snapshot id is stable across repeated captures
    again = build_snapshot(store, first)
    assert again["snapshot_id"] == snapshot["snapshot_id"]


def test_snapshot_index_marks_catalog_latest_and_create_reports_auto_flags(tmp_path):
    store, first, second, _third = _fixture(tmp_path)
    catalog = {
        "schema_version": 1,
        "books": [{"key": "one", "latest_edition_id": first, "editions": []}],
    }
    (store / "catalog.json").write_text(json.dumps(catalog), encoding="utf-8")
    ledger = QualityLedger(tmp_path / "quality", store)
    synced = ledger.sync()
    assert synced["count"] == 3
    rows = ledger.snapshot_index()["snapshots"]
    by_id = {row["edition_id"]: row for row in rows}
    assert by_id[first]["book_key"] == "one"
    assert by_id[first]["is_latest"] is True
    assert by_id[second]["is_latest"] is False
    finding = ledger.create_finding({
        "edition_id": first, "facet": "cover", "severity": "medium", "decision": "revise",
        "statement": "The cover title needs more contrast.", "root_cause": {"class": "style-data"},
    })
    assert finding["auto_flags_created"] == 1
    assert finding["auto_flagged_edition_ids"] == [second]
    assert [flag["edition_id"] for flag in ledger.list_flags(finding_id=finding["id"])] == [second]


def test_snapshot_summary_exposes_review_requested_from_deliverable(tmp_path):
    store = tmp_path / "editions"
    store.mkdir()
    edition_id = _edition(store, key="requested", style="paper-essay-cover")
    _write(store / ".deliverables" / "requested-book" / "v0.1.0" / "manifest.json", {
        "schema": "book-studio.deliverable-manifest.v1",
        "deliverable_id": "requested-book",
        "path": f"{edition_id}/interior.pdf",
        "version": "v0.1.0",
        "at": "2026-12-16",
        "review_requested": True,
    })
    ledger = QualityLedger(tmp_path / "quality", store)
    synced = ledger.sync()
    row = next(item for item in synced["snapshots"] if item["edition_id"] == edition_id)
    assert row["review_requested"] is True


def test_historical_snapshot_marks_unrecorded_guidance_honestly(tmp_path):
    store = create_legacy = tmp_path / "editions"
    create_legacy.mkdir()
    # Reuse helper then strip guidance from source to emulate an older edition.
    edition_id = _edition(store, key="legacy", style="paper-essay-cover", posture="unrecorded", skill="unused")
    source_path = store / edition_id / "source.json"
    source = json.loads(source_path.read_text())
    source["provenance"].pop("guidance", None)
    source_path.write_text(json.dumps(source))
    snapshot = build_snapshot(store, edition_id)
    assert snapshot["guidance"]["posture"] == "unrecorded"
    assert any(item.startswith("guidance:") for item in snapshot["unknowns"])


def test_quality_findings_update_propagation_and_trust(tmp_path):
    store, first, second, third = _fixture(tmp_path)
    ledger = QualityLedger(tmp_path / "quality", store)
    synced = ledger.sync()
    assert synced["count"] == 3
    assert synced["updated"] == 3
    again = ledger.sync()
    assert again["updated"] == 0

    with pytest.raises(QualityError, match="facet"):
        ledger.create_finding({"edition_id": first, "facet": "nope", "statement": "Bad facet"})
    with pytest.raises(QualityError, match="rating"):
        ledger.create_finding({"edition_id": first, "facet": "cover", "statement": "Bad rating", "rating": 11})
    with pytest.raises(QualityError, match="scope.page"):
        ledger.create_finding({"edition_id": first, "facet": "interior", "statement": "Bad page",
                               "scope": {"type": "page", "page": 99}})

    finding = ledger.create_finding({
        "edition_id": first,
        "facet": "cover",
        "severity": "high",
        "statement": "The cover title needs more contrast at thumbnail size.",
        "desired_outcome": "Readable title at 100 px tall.",
        "scope": {"type": "cover", "cover": "v1"},
        "rating": 4,
        "decision": "revise",
        "root_cause": {"class": "style-data", "shared_entity": "cover-style:gouache-storybook-cover",
                       "owner": "asset-generation"},
    })
    assert finding["status"] == "open"
    assert finding["scope"]["cover"] == "v1"
    assert finding["root_cause"]["shared_entity"] == "cover-style:gouache-storybook-cover"

    propagation = ledger.propagation(finding["id"])
    by_id = {row["edition_id"]: row for row in propagation["candidates"]}
    assert second in by_id
    assert third not in by_id
    reasons = {row["feature"] for row in by_id[second]["matched"]}
    assert "cover_styles" in reasons
    assert "skills" in reasons
    assert by_id[second]["score"] > 2.5

    updated = ledger.update_finding(finding["id"], {
        "status": "fixed", "fix_edition_id": second, "resolution_note": "Raised title contrast.",
        "linked_editions": [second],
    }, actor="agent")
    assert updated["status"] == "fixed"
    assert updated["fix_edition_id"] == second
    assert updated["linked_editions"] == [second]
    assert updated["history"][-1]["action"] == "updated"
    with pytest.raises(QualityError, match="immutable"):
        ledger.update_finding(finding["id"], {"edition_id": second})

    trust = ledger.trust()
    assert trust["totals"]["editions"] == 3
    assert trust["totals"]["findings"] == 1
    assert trust["totals"]["open_findings"] == 0
    assert trust["totals"]["ratings"] == 1
    cover_rows = {row["id"]: row for row in trust["dimensions"]["cover_styles"]["items"]}
    assert cover_rows["gouache-storybook-cover"]["editions"] == 2
    assert cover_rows["gouache-storybook-cover"]["ratings"]["calibrated_count"] == 1
    assert cover_rows["gouache-storybook-cover"]["trust_state"] == "experimental"
    assert any("mean 4.00/10" in reason for reason in cover_rows["gouache-storybook-cover"]["reasons"])
    assert cover_rows["risograph-zine-cover"]["editions"] == 1
    template_rows = {row["id"]: row for row in trust["dimensions"]["templates"]["items"]}
    assert template_rows["picture-book"]["editions"] == 3
    # open blocker counts through shared_entity
    blocker = ledger.create_finding({
        "edition_id": third, "facet": "cover", "severity": "blocker",
        "statement": "Cover art is cropped.",
        "root_cause": {"class": "style-data", "shared_entity": "cover-style:risograph-zine-cover"},
    })
    assert blocker["severity"] == "blocker"
    trust = ledger.trust()
    cover_rows = {row["id"]: row for row in trust["dimensions"]["cover_styles"]["items"]}
    assert cover_rows["risograph-zine-cover"]["open_blockers"] == 1
    assert cover_rows["risograph-zine-cover"]["trust_state"] == "experimental"


def test_trust_joins_operator_and_critic_ratings_only_when_calibrated(tmp_path, monkeypatch):
    store, first, second, _third = _fixture(tmp_path)
    ledger = QualityLedger(tmp_path / "quality", store)
    ledger.sync()
    deliverable = store / ".deliverables" / "book-one" / "v0.1.0"
    _write(deliverable / "manifest.json", {
        "deliverable_id": "book-one", "version": "v0.1.0", "kind": "book",
        "path": f"{first}/interior.pdf", "at": "2026-12-16",
    })
    _write(deliverable / "verdicts" / "critic.json", {
        "deliverable_id": "book-one", "version": "v0.1.0", "decision": "rate_only",
        "aspect": "cover", "score": 9, "scale": "relative", "judge": "critic:demo-2026", "at": "2026-12-16T00:00:00Z",
    })
    trust = ledger.trust()
    cover_rows = {row["id"]: row for row in trust["dimensions"]["cover_styles"]["items"]}
    gouache = cover_rows["gouache-storybook-cover"]
    assert gouache["ratings"]["count"] == 1
    assert gouache["ratings"]["calibrated_count"] == 0
    assert gouache["trust_state"] == "experimental"
    assert any("uncalibrated" in reason for reason in gouache["reasons"])

    _write(deliverable / "verdicts" / "operator.json", {
        "deliverable_id": "book-one", "version": "v0.1.0", "decision": "approve",
        "aspect": "cover", "score": 8, "scale": "operator-0-10", "judge": "operator", "at": "2026-12-16T01:00:00Z",
    })
    _write(store / "reviews" / "manifest.json", {
        "schema_version": 1, "count": 1,
        "verdicts": [{
            "file": "second.json", "sha256": "b" * 64, "deliverable_id": "book-two",
            "version": "v0.2.0", "decision": "approve", "aspect": "cover", "score": 9, "scale": "operator-0-10",
            "judge": None, "at": "2026-12-16T02:00:00Z", "manifest_sha256": second,
            "subject_sha256": "c" * 64,
        }],
    })
    trust = ledger.trust()
    cover_rows = {row["id"]: row for row in trust["dimensions"]["cover_styles"]["items"]}
    gouache = cover_rows["gouache-storybook-cover"]
    assert gouache["ratings"]["count"] == 3
    assert gouache["ratings"]["calibrated_count"] == 2
    assert gouache["ratings"]["operator_count"] == 2
    assert gouache["ratings"]["critic_count"] == 1
    assert gouache["ratings"]["calibrated_average"] == 8.5
    assert gouache["trust_state"] == "verified"
    assert any("meets verification policy" in reason for reason in gouache["reasons"])

    # The best rated accessible wrap wins. A damaged copy falls through to the
    # next book, and only the absence of both should activate Web Studio.
    from book_studio import cover_references
    monkeypatch.setattr(cover_references, "DIST", tmp_path)
    ledger.config["web_style_references"] = {"gouache-storybook-cover": "study"}
    _write(tmp_path / "library/specimens/test.svg", "study")
    _write(tmp_path / "library/catalog.json", [{"type": "Styles", "id": "study", "revision": "r1",
           "specimens": [{"path": "library/specimens/test.svg", "revision": hashlib.sha256(b"study").hexdigest()}]}])
    for expected in [second, first]:
        result = ledger.resolve_prompt(edition_id=first)
        ref = result["book_references"][0]
        assert ref["edition_id"] == expected and ref["style"] == "gouache-storybook-cover"
        assert ref["path"] in result["prompt"] and "do not approve" in result["prompt"]
        assert not result["web_references"]
        Path(ref["path"]).write_bytes(b"changed")
    result = ledger.resolve_prompt(edition_id=first)
    assert not result["book_references"] and result["web_references"][0]["style"] == "study"


def test_check_reports_own_shared_and_linked_findings(tmp_path):
    store, first, second, third = _fixture(tmp_path)
    ledger = QualityLedger(tmp_path / "quality", store)
    ledger.sync()
    assert ledger.check(third)["status"] == "pass"
    finding = ledger.create_finding({
        "edition_id": first, "facet": "cover", "severity": "blocker",
        "statement": "The cover style clips the title on narrow thumbnails.",
        "root_cause": {"class": "style-data", "shared_entity": "cover-style:gouache-storybook-cover"},
    })
    own = ledger.check(first)
    assert own["status"] == "blocked"
    assert own["own_count"] == 1 and own["shared_count"] == 0
    shared = ledger.check(second)
    assert shared["status"] == "blocked"
    assert shared["shared_count"] == 1
    assert shared["shared_findings"][0]["edition_id"] == first
    assert "confirmed shared entity" in shared["shared_findings"][0]["why"]
    assert ledger.check(third)["shared_count"] == 0

    propagation = ledger.propagation(finding["id"])
    by_id = {row["edition_id"]: row for row in propagation["candidates"]}
    assert by_id[second]["already_linked"] is False
    ledger.update_finding(finding["id"], {"linked_editions": [third]})
    propagation = ledger.propagation(finding["id"])
    by_id = {row["edition_id"]: row for row in propagation["candidates"]}
    assert by_id[second]["already_linked"] is False
    linked = ledger.check(third)
    assert linked["status"] == "blocked"
    assert linked["shared_count"] == 1
    assert "linked affected edition" in linked["shared_findings"][0]["why"]

    ledger.update_finding(finding["id"], {"status": "fixed"})
    assert ledger.check(third)["status"] == "pass"


def test_trust_shared_entity_skill_matches_revisioned_skill_key(tmp_path):
    store, first, _second, _third = _fixture(tmp_path)
    ledger = QualityLedger(tmp_path / "quality", store)
    ledger.sync()
    ledger.create_finding({
        "edition_id": first, "facet": "prose", "severity": "high",
        "statement": "The shared design skill omitted chapter rhythm guidance.",
        "root_cause": {"class": "skill-guidance", "shared_entity": "skill:book-studio-book-design"},
    })
    trust = ledger.trust()
    rows = {row["id"]: row for row in trust["dimensions"]["skills"]["items"]}
    row = rows["book-studio-book-design@2"]
    assert row["open_findings"] == 1
    assert row["open_blockers"] == 1
    assert row["trust_state"] == "experimental"


def test_import_offline_review_export_is_idempotent(tmp_path):
    store, first, second, _third = _fixture(tmp_path)
    ledger = QualityLedger(tmp_path / "quality", store)
    ledger.sync()
    payload = {
        "schema": "book-review-feedback/v1",
        "review": "test review",
        "exported_at": "2026-12-16T00:00:00Z",
        "overall": {"notes": "System note"},
        "proofs": {
            first: {
                "proof_id": first, "title": "Book one", "decision": "revise", "rating": "6",
                "bestCover": "v1", "notes": "The cover title is too small and the interior spreads are sparse.",
                "covers": {"v1": "prefer"},
            },
            "f" * 64: {"proof_id": "f" * 64, "title": "Missing", "notes": "Should skip"},
        },
        "interactive": {},
        "catalog_groups": {
            "one": {"title": "Book one group", "edition_id": second, "decision": "keep", "rating": "8",
                    "notes": "Interactive navigation is clear."},
        },
    }
    first_import = ledger.import_review(payload)
    assert first_import["already_imported"] is False
    assert first_import["created_count"] == 4  # note, best cover, vote, group note
    assert first_import["skipped_count"] == 1
    findings = ledger.findings(edition_id=first)
    facets = {item["facet"] for item in findings}
    assert "cover" in facets
    note = next(item for item in findings if item["statement"].startswith("The cover title"))
    assert note["rating"] == 6
    assert note["decision"] == "revise"
    assert note["source"]["kind"] == "book-review-feedback/v1"
    second_import = ledger.import_review(payload)
    assert second_import["already_imported"] is True
    assert len(ledger.findings()) == 4


def test_causes_groups_shared_entities_owners_and_affected_editions(tmp_path):
    store, first, second, third = _fixture(tmp_path)
    ledger = QualityLedger(tmp_path / "quality", store)
    ledger.sync()
    finding = ledger.create_finding({
        "edition_id": first, "facet": "cover", "severity": "blocker",
        "statement": "The cover style title zone clips at thumbnail size.",
        "root_cause": {"class": "style-data", "shared_entity": "cover-style:gouache-storybook-cover"},
    })
    result = ledger.causes()
    assert result["count"] == 1
    assert result["open_findings"] == 1
    assert result["blockers"] == 1
    cause = result["causes"][0]
    assert cause["key"] == "cover-style:gouache-storybook-cover"
    assert cause["owner"] == "packages/asset-generation · packages/book-interiors"
    assert cause["affected_edition_count"] == 2
    affected = {row["edition_id"]: row for row in cause["affected_editions"]}
    assert affected[first]["scopes"] == ["own"]
    assert affected[second]["scopes"] == ["shared"]
    assert third not in affected

    ledger.update_finding(finding["id"], {"linked_editions": [third]})
    cause = ledger.causes()["causes"][0]
    affected = {row["edition_id"]: row for row in cause["affected_editions"]}
    assert cause["affected_edition_count"] == 3
    assert affected[third]["scopes"] == ["shared"]


def test_compare_and_verify_fix_edition(tmp_path):
    store, first, second, third = _fixture(tmp_path)
    ledger = QualityLedger(tmp_path / "quality", store)
    ledger.sync()
    diff = ledger.compare(first, second)
    assert diff["from"]["edition_id"] == first
    assert diff["to"]["edition_id"] == second
    assert "posture" in diff["changed_features"]
    assert diff["guidance"]["posture"] == {"from": "adaptive", "to": "strict", "changed": True}
    assert diff["audit"]["changed"] is False

    finding = ledger.create_finding({
        "edition_id": first, "facet": "cover", "severity": "high",
        "statement": "Cover direction needs a different style.",
        "root_cause": {"class": "style-data", "shared_entity": "cover-style:gouache-storybook-cover"},
        "fix_edition_id": third,
    })
    verification = ledger.verify(finding["id"])
    assert verification["status"] == "ready_for_review"
    assert verification["cause_absent_from_fix"] is True
    assert verification["relevant_features"] == ["cover_styles"]
    checks = {row["id"]: row for row in verification["checks"]}
    assert checks["fix_edition_audit_passed"]["passed"] is True
    assert checks["no_open_blockers_on_fix"]["passed"] is True
    assert checks["relevant_recipe_changed"]["passed"] is True
    assert checks["cause_entity_absent_from_fix"]["passed"] is True

    ledger.update_finding(finding["id"], {"fix_edition_id": None})
    assert ledger.verify(finding["id"])["status"] == "no_fix_edition"
    ledger.update_finding(finding["id"], {"fix_edition_id": "f" * 64})
    assert ledger.verify(finding["id"])["status"] == "missing_fix_edition"


def test_high_finding_auto_flags_related_editions_and_resolves_on_close(tmp_path):
    store, first, second, third = _fixture(tmp_path)
    ledger = QualityLedger(tmp_path / "quality", store)
    ledger.sync()
    finding = ledger.create_finding({
        "edition_id": first, "facet": "cover", "severity": "high",
        "statement": "The cover title band is muddy at thumbnail size.",
        "root_cause": {"class": "style-data", "shared_entity": "cover-style:gouache-storybook-cover"},
    })
    flags = ledger.list_flags()
    assert len(flags) == 1
    flag = flags[0]
    assert flag["edition_id"] == second
    assert flag["finding_id"] == finding["id"]
    assert flag["status"] == "open"
    assert "shared cover style" in flag["why"]
    # The related book is blocked by the open investigation flag even before the
    # operator marks it linked.
    shared_check = ledger.check(second)
    assert shared_check["status"] == "blocked"
    assert shared_check["flag_count"] == 1
    assert shared_check["blocking_flag_count"] == 1
    assert ledger.check(third)["flag_count"] == 0
    # Low severity findings do not auto-flag.
    drift = ledger.create_finding({
        "edition_id": first, "facet": "prose", "severity": "low",
        "statement": "A chapter heading could be stronger.",
    })
    assert ledger.list_flags(finding_id=drift["id"]) == []
    resolved = ledger.update_flag(flag["id"], {"status": "resolved", "resolution_note": "Regenerated with shared style fix."})
    assert resolved["status"] == "resolved"
    assert ledger.check(second)["flag_count"] == 0
    ledger.update_flag(flag["id"], {"status": "open"})
    ledger.update_finding(finding["id"], {"status": "fixed", "resolution_note": "Fixed the shared style."})
    assert all(item["status"] == "resolved" for item in ledger.list_flags(finding_id=finding["id"]))
    assert ledger.check(second)["flag_count"] == 0


def test_resolve_prompt_combines_posture_skills_invariants_and_review_evidence(tmp_path):
    store, first, _second, _third = _fixture(tmp_path)
    ledger = QualityLedger(tmp_path / "quality", store)
    ledger.sync()
    ledger.create_finding({
        "edition_id": first, "facet": "cover", "severity": "high",
        "statement": "Title contrast fails on the cover.",
    })
    strict = ledger.resolve_prompt(posture="strict", template_id="picture-book")
    assert strict["posture"] == "strict"
    assert strict["skills"] == [
        "book-studio-book-design", "book-studio-cover-design", "book-studio-illustration-design",
    ]
    assert "required recipe" in strict["prompt"]
    assert "Hard invariants" in strict["prompt"]
    open_prompt = ledger.resolve_prompt(
        posture="open", template_id="picture-book", edition_id=first,
        skills=["custom-skill"], deviations=[{"note": "Replaced the default cover grid", "why": "stronger negative space"}],
        ambition="Beat matched peers",
    )
    assert open_prompt["posture"] == "open"
    assert "custom-skill" in open_prompt["skills"]
    assert "do not let the skill" in open_prompt["prompt"].lower()
    assert "Replaced the default cover grid" in open_prompt["prompt"]
    assert "Title contrast fails on the cover." in open_prompt["prompt"]
    assert open_prompt["check"]["own_count"] == 1
    with pytest.raises(QualityError, match="posture"):
        ledger.resolve_prompt(posture="yolo")
    with pytest.raises(QualityError, match="posture"):
        ledger.resolve_prompt(posture="unrecorded")
    # An edition with a recorded posture resolves that posture when none is passed.
    adaptive = ledger.resolve_prompt(edition_id=first)
    assert adaptive["posture"] == "adaptive"
    assert adaptive["template_id"] == "picture-book"


def _legacy_edition(store: Path) -> str:
    import shutil

    staging = store.parent / ".stage-legacy"
    if staging.exists():
        shutil.rmtree(staging)
    staging.mkdir(parents=True)
    source = {
        "title": "Legacy Book", "subtitle": "An older flow book", "language": "en",
        "trim": {"width_in": 6.0, "height_in": 9.0},
        "provenance": {
            "generated_with_ai": True,
            "content_origin": "Original machine-assisted text",
            "generation_runs": [{"date": "2026-11-10", "model": "legacy-writer", "output_asset": "assets/fig.png"}],
        },
        "figures": [{
            "id": "fig-source", "path": "assets/fig.png", "sha256": "a" * 64,
            "model": "manual diagram", "seed": 0, "origin": "Original diagram drawn locally",
            "rights": "Original diagram", "declared_dpi": 300,
            "usages": [{"block_id": "ch-1", "placement": "full"}],
        }],
    }
    customization = {
        "id": "legacy-field-v1", "revision": 2,
        "style": {"design_id": "legacy-field-design", "font_family": "Georgia"},
        "cover": {"type_pairing": {"display": "Georgia, serif", "body": "Arial, sans-serif"}},
    }
    engine = {
        "package_version": "0.1.0", "layout": "default",
        "digital": {"conformance": {"status": "passed"}},
        "trim": {"body_pt": 10.0, "width_in": 6.0, "height_in": 9.0},
        "figures": [{
            "id": "fig-engine", "path": "assets/fig.png", "sha256": "a" * 64,
            "model": "manual diagram", "seed": 0, "origin": "Original diagram drawn locally",
            "rights": "Original diagram", "declared_dpi": 300,
            "usages": [{"block_id": "ch-1", "placement": "full"}],
        }],
    }
    payload = {
        "source.json": source, "customization.json": customization, "engine-manifest.json": engine,
        "page-map.json": {"page_count": 12, "pages": [{"page": i} for i in range(1, 13)]},
        "trim.json": {"width_in": 6.0, "height_in": 9.0, "body_pt": 10.0},
    }
    for name, value in payload.items():
        _write(staging / name, value)
    files = {
        path.relative_to(staging).as_posix(): hashlib.sha256(path.read_bytes()).hexdigest()
        for path in sorted(staging.rglob("*")) if path.is_file()
    }
    manifest = {
        "schema": "book-studio.version-manifest.v1", "book": "legacy-book",
        "version": "0.1.0", "engine_package_version": "0.1.0", "files": files,
    }
    manifest_path = staging / "manifest.json"
    _write(manifest_path, manifest)
    edition_id = hashlib.sha256(manifest_path.read_bytes()).hexdigest()
    target = store / edition_id
    target.mkdir(parents=True, exist_ok=True)
    for path in staging.iterdir():
        if path.name != "manifest.json":
            if path.is_dir():
                shutil.copytree(path, target / path.name, dirs_exist_ok=True)
            else:
                shutil.copyfile(path, target / path.name)
    (target / ".edition.json").write_bytes(manifest_path.read_bytes())
    shutil.rmtree(staging)
    return edition_id


def test_snapshot_enriches_legacy_flow_edition_evidence(tmp_path):
    store = tmp_path / "editions"
    store.mkdir()
    edition_id = _legacy_edition(store)
    snapshot = build_snapshot(store, edition_id)
    assert snapshot["book"]["page_count"] == 12
    assert snapshot["book"]["engine_package_version"] == "0.1.0"
    assert snapshot["brief"]["trim"]["width_in"] == 6.0
    assert snapshot["recipe"]["customization"]["id"] == "legacy-field-v1"
    assert len(snapshot["recipe"]["styles"]["illustrations"]) == 1
    figure = snapshot["recipe"]["styles"]["illustrations"][0]
    assert figure["id"] == "fig-engine"
    assert figure["model"] == "manual diagram"
    assert figure["dpi"] == 300
    assert figure["placements"] == [{"block_id": "ch-1", "placement": "full"}]
    assert snapshot["features"]["cover_styles"] == ["legacy-field-design"]
    assert set(snapshot["features"]["fonts"]) >= {"georgia", "arial-sans-serif"}
    assert "manual diagram" in snapshot["features"]["models"]
    assert snapshot["evidence"]["epubcheck"]["status"] == "passed"
    assert snapshot["evidence"]["rights"]["figure_rights"] == ["Original diagram"]
    assert snapshot["execution"]["generation_run_count"] == 1
    assert not any(item.startswith("covers:") for item in snapshot["unknowns"])
    assert not any(item.startswith("illustrations:") for item in snapshot["unknowns"])
    assert any(item.startswith("evidence.audit:") for item in snapshot["unknowns"])
    assert snapshot["snapshot_id"] == build_snapshot(store, edition_id)["snapshot_id"]


def test_sync_imports_exact_verdicts_idempotently_without_double_rating(tmp_path):
    store, first, second, _third = _fixture(tmp_path)
    deliverable = store / ".deliverables" / "book-one" / "v0.1.0"
    _write(deliverable / "manifest.json", {
        "deliverable_id": "book-one", "version": "v0.1.0", "kind": "book",
        "path": f"{first}/interior.pdf", "at": "2026-12-16",
    })
    _write(deliverable / "verdicts" / "revise.json", {
        "deliverable_id": "book-one", "version": "v0.1.0", "decision": "revise", "score": 4,
        "at": "2026-12-16T00:00:00Z", "ref": "operator-review-1",
        "note": "The cover and illustrations still feel like a generic document; the ending is weak.",
    })
    _write(deliverable / "verdicts" / "approve-no-note.json", {
        "deliverable_id": "book-one", "version": "v0.1.0", "decision": "approve", "score": 5,
        "at": "2026-12-16T00:30:00Z",
    })
    _write(store / "reviews" / "manifest.json", {
        "schema_version": 1, "count": 1,
        "verdicts": [{
            "file": "critic.json", "sha256": "b" * 64, "deliverable_id": "book-two",
            "version": "v0.2.0", "decision": "rate_only", "score": 7.5, "scale": "relative",
            "judge": "critic:book-two-followup", "note": "Navigation is clearer, but the print locator remains partial.",
            "at": "2026-12-16T01:00:00Z", "manifest_sha256": second, "subject_sha256": "c" * 64,
            "ref": "critic-followup",
        }],
    })
    ledger = QualityLedger(tmp_path / "quality", store)
    synced = ledger.sync()
    assert synced["verdicts"]["created_count"] == 2
    assert synced["verdicts"]["ignored_count"] == 1
    findings = ledger.findings()
    assert len(findings) == 2
    imported = ledger.findings(edition_id=first)[0]
    assert imported["facet"] == "cover"
    assert imported["kind"] == "defect" and imported["severity"] == "high"
    assert imported["rating"] == 4 and imported["decision"] == "revise"
    assert imported["status"] == "open"
    assert imported["root_cause"]["class"] == "unknown"
    assert imported["source"]["origin"] == "deliverable-verdict"
    assert imported["source"]["sha256"]
    assert "imported-verdict" in imported["tags"]
    critic = ledger.findings(edition_id=second)[0]
    assert critic["rating"] is None
    assert critic["source"]["score"] == 7.5
    assert critic["source"]["origin"] == "review-manifest"
    trust = ledger.trust()
    assert trust["totals"]["ratings"] == 3  # two deliverable verdicts + one review-manifest rating
    assert trust["totals"]["calibrated_ratings"] == 2

    second_sync = ledger.sync()
    assert second_sync["updated"] == 0
    assert second_sync["verdicts"]["created_count"] == 0
    assert second_sync["verdicts"]["existing_count"] == 2
    assert second_sync["verdicts"]["already_imported"] is True
    assert len(ledger.findings()) == 2


def test_facet_inference_returns_every_facet_in_order_of_first_appearance(tmp_path):
    store, first, _second, _third = _fixture(tmp_path)
    ledger = QualityLedger(tmp_path / "quality", store)
    assert ledger._infer_facets("Illustrations lead the page, and the cover follows later.") == [
        "illustration", "interior", "cover",
    ]
    assert ledger._infer_facets("The cover title is too small and the interior spreads are sparse.") == [
        "cover", "interior",
    ]
    assert ledger._infer_facets("The answer key is missing from the interactive lesson.") == ["interactive"]
    assert ledger._infer_facets("Lovely.") == []


def test_engine_proof_configs_declare_explicit_guidance():
    scenario_root = Path(__file__).resolve().parents[2]
    configs = sorted((scenario_root / "api" / "src" / "book_studio" / "engine" / "proofs").glob("*/*config.json"))
    assert configs
    for path in configs:
        data = json.loads(path.read_text(encoding="utf-8"))
        guidance = data.get("guidance")
        assert isinstance(guidance, dict), path
        assert guidance.get("posture") in {"strict", "adaptive", "open"}, path
        assert guidance.get("skills"), path
        for item in guidance["skills"]:
            skill_id = item if isinstance(item, str) else item.get("id")
            assert (scenario_root / "skills" / skill_id / "SKILL.md").is_file(), (path, skill_id)


def test_quality_config_declares_data_driven_vocabulary():
    config = load_quality_config()
    assert config["default_posture"] in config["postures"]
    assert {"strict", "adaptive", "open", "unrecorded"} <= set(config["postures"])
    assert any(item["id"] == "cover" for item in config["facets"])
    assert any(item["id"] == "blocker" for item in config["severities"])
    assert config["invariants"]
    assert config["shared_entity_prefixes"]["cover-style"] == "cover_styles"
    assert config["propagation"]["min_score"] > 0
    assert any("cover" in group["facets"] for group in config["propagation"]["groups"])
    assert any(rule["facet"] == "cover" for rule in config["facet_inference"])
    assert config["trust_policy"]["min_verified_editions"] >= 2
    assert config["guidance_defaults"]["skills_by_template"]["default"]


# ----- feedback messages (docs/reference/feedback-api.md) -----
PNG = b"\x89PNG\r\n\x1a\n" + b"\x00" * 32
SPREAD_MARK = {
    "type": "spread", "spread": 2, "page": 7,
    "region": {"x": 0.12, "y": 0.20, "width": 0.30, "height": 0.18},
    "asset": "spreads/spread-02.png", "note": "the duck",
}


def _synced(tmp_path):
    store, first, second, third = _fixture(tmp_path)
    ledger = QualityLedger(tmp_path / "quality", store)
    ledger.sync()
    return ledger, first, second, third


def _send(ledger, edition_id, **fields):
    return ledger.create_finding({"edition_id": edition_id, **fields}, actor="local")


def test_message_with_only_a_verdict_takes_triage_from_the_verdict(tmp_path):
    ledger, first, _second, _third = _synced(tmp_path)
    keep = _send(ledger, first, decision="keep")
    assert (keep["kind"], keep["severity"], keep["status"]) == ("decision", "note", "accepted")
    assert (keep["statement"], keep["title"], keep["facets"], keep["facet"]) == ("", "Keep", ["other"], "other")
    assert (keep["ratings"], keep["rating"], keep["marks"], keep["scope"], keep["attachments"]) == (
        {}, None, [], {"type": "edition"}, [])
    discuss = _send(ledger, first, decision="discuss")
    assert (discuss["kind"], discuss["severity"], discuss["status"]) == ("decision", "medium", "open")
    revise = _send(ledger, first, decision="revise", severity="high")
    assert (revise["kind"], revise["severity"], revise["status"]) == ("defect", "high", "open")
    with pytest.raises(QualityError, match="statement, verdict, rating, mark or attachment"):
        _send(ledger, first, statement="   ")


def test_message_with_only_ratings_files_under_rated_facets(tmp_path):
    ledger, first, _second, _third = _synced(tmp_path)
    finding = _send(ledger, first, ratings={"prose": 5, "overall": 6, "cover": 8})
    assert finding["facets"] == ["cover", "prose"]  # config order, not payload order
    assert finding["ratings"] == {"overall": 6, "cover": 8, "prose": 5}
    assert finding["rating"] == 6
    assert finding["title"] == "Overall 6/10, Cover 8/10, Prose 5/10"
    with pytest.raises(QualityError, match="unknown aspect"):
        _send(ledger, first, ratings={"vibes": 4})
    with pytest.raises(QualityError, match="ratings.cover"):
        _send(ledger, first, ratings={"cover": 11})


def test_message_with_only_a_mark_derives_facet_scope_and_mark_id(tmp_path):
    ledger, first, _second, _third = _synced(tmp_path)
    finding = _send(ledger, first, marks=[{"type": "cover", "cover": "v1", "point": {"x": 0.5, "y": 0.25}}])
    mark = finding["marks"][0]
    assert re.fullmatch(r"[0-9a-f]{8}", mark["id"])
    assert finding["facets"] == ["cover"]
    assert finding["scope"] == {"type": "cover", "cover": "v1"}
    assert finding["title"] == "cover v1"
    stored = ledger.get_finding(finding["id"])
    assert stored["marks"] == finding["marks"]


def test_facet_derivation_order_marks_then_ratings_then_text(tmp_path):
    ledger, first, _second, _third = _synced(tmp_path)
    assert _send(ledger, first, statement="The page gutter is tight.",
                 marks=[{"type": "cover", "cover": "v1"}],
                 ratings={"typography": 4, "illustration": 5})["facets"] == ["cover", "illustration", "typography"]
    # Spread marks imply no facet; ratings come next, and text is only used when both are silent.
    assert _send(ledger, first, statement="Cover font", marks=[SPREAD_MARK],
                 ratings={"prose": 4})["facets"] == ["prose"]
    assert _send(ledger, first, statement="The spine is crooked and the illustration bleeds.")["facets"] == [
        "cover", "illustration", "print",
    ]
    explicit = _send(ledger, first, statement="Cover is fine", facets=["metadata", "cover"])
    assert (explicit["facets"], explicit["facet"]) == (["metadata", "cover"], "metadata")


def test_legacy_aliases_and_conflicts(tmp_path):
    ledger, first, _second, _third = _synced(tmp_path)
    finding = _send(ledger, first, facet="interior", rating=3, statement="Spread is crowded.",
                    scope={"type": "spread", "spread": 3})
    assert (finding["facets"], finding["ratings"]) == (["interior"], {"overall": 3})
    assert finding["marks"][0]["spread"] == 3 and finding["scope"] == {"type": "spread", "spread": 3}
    with pytest.raises(QualityError, match="facets\\[0\\]"):
        _send(ledger, first, facet="cover", facets=["prose"], statement="x")
    with pytest.raises(QualityError, match="ratings.overall"):
        _send(ledger, first, rating=3, ratings={"overall": 4})
    with pytest.raises(QualityError, match="not both"):
        _send(ledger, first, scope={"type": "page", "page": 2}, marks=[{"type": "page", "page": 3}])


@pytest.mark.parametrize("mark, message", [
    ({"type": "margin"}, "type must be one of"),
    ({"type": "cover"}, "cover is required"),
    ({"type": "spread", "page": 2}, "spread is required"),
    ({"type": "page", "page": 0}, "page must be a positive integer"),
    ({"type": "page", "page": 99}, "exceeds the edition page count"),
    ({"type": "asset", "asset": "../secrets.png"}, "relative path"),
    ({"type": "asset", "asset": "/etc/passwd"}, "relative path"),
    ({"type": "cover", "cover": "v1", "region": {"x": 0.1, "y": 0.1, "width": 0.2, "height": 0.2},
      "point": {"x": 0.1, "y": 0.1}}, "not both"),
    ({"type": "cover", "cover": "v1", "region": {"x": 0.9, "y": 0.1, "width": 0.2, "height": 0.2}}, "inside the image"),
    ({"type": "cover", "cover": "v1", "region": {"x": 0.1, "y": 0.1, "width": 0, "height": 0.2}}, "positive width"),
    ({"type": "cover", "cover": "v1", "point": {"x": 1.5, "y": 0.1}}, "point.x must be a number from 0 to 1"),
    ({"type": "cover", "cover": "v1", "id": "XYZ"}, "8 hexadecimal"),
    ({"type": "cover", "cover": "v1", "crop_attachment_id": "0" * 32}, "attachment not found"),
    ({"type": "cover", "cover": "v1", "colour": "red"}, "unknown field"),
])
def test_mark_validation_rejects_malformed_marks(tmp_path, mark, message):
    ledger, first, _second, _third = _synced(tmp_path)
    with pytest.raises(QualityError, match=message):
        _send(ledger, first, marks=[mark])


def test_mark_limits_and_duplicate_ids(tmp_path):
    ledger, first, _second, _third = _synced(tmp_path)
    with pytest.raises(QualityError, match="at most 24 marks"):
        _send(ledger, first, marks=[{"type": "page", "page": 1}] * 25)
    with pytest.raises(QualityError, match="used twice"):
        _send(ledger, first, marks=[{"type": "page", "page": 1, "id": "aaaaaaaa"},
                                    {"type": "page", "page": 2, "id": "aaaaaaaa"}])


def test_multi_facet_propagation_skips_facets_cleared_by_a_high_rating(tmp_path):
    ledger, first, second, third = _synced(tmp_path)
    # Cover concerns flag the edition sharing the cover style; illustration concerns flag every
    # edition sharing the illustration style. A facet rated >= auto_flag.clear_rating brings no rules.
    cover_only = _send(ledger, first, decision="revise", statement="Fix it.",
                       facets=["cover", "illustration"], ratings={"illustration": 9})
    assert cover_only["auto_flagged_edition_ids"] == [second]
    flag = ledger.list_flags(finding_id=cover_only["id"])[0]
    assert (flag["finding_facets"], flag["finding_facet"]) == (["cover"], "cover")
    illustration_only = _send(ledger, first, decision="revise", statement="Fix it.",
                              facets=["cover", "illustration"], ratings={"cover": 7})
    assert illustration_only["auto_flagged_edition_ids"] == sorted([second, third])
    # Each facet is judged on its own rules and anchor; a flag records the facets that qualified.
    both = _send(ledger, first, decision="revise", statement="Fix it.", facets=["cover", "illustration"])
    assert both["auto_flagged_edition_ids"] == sorted([second, third])
    flags = {flag["edition_id"]: flag for flag in ledger.list_flags(finding_id=both["id"])}
    assert flags[second]["finding_facets"] == ["cover", "illustration"]
    assert (flags[third]["finding_facets"], flags[third]["finding_facet"]) == (["illustration"], "illustration")
    propagation = ledger.propagation(both["id"])
    assert propagation["concern_facets"] == ["cover", "illustration"]
    candidates = {row["edition_id"]: row for row in propagation["candidates"]}
    assert candidates[second]["facets"] == ["cover", "illustration"]
    assert candidates[third]["facets"] == ["illustration"]
    assert {"cover_styles", "illustration_styles"} <= {item["feature"] for item in candidates[second]["matched"]}
    assert "cover_styles" not in {item["feature"] for item in candidates[third]["matched"]}
    shared = {row["id"]: row for row in ledger.check(third)["shared_findings"]}
    assert set(shared) == {illustration_only["id"], both["id"]}
    assert all(row["facets"] == ["illustration"] for row in shared.values())
    # Linked editions keep the finding's full facet list.
    ledger.update_finding(cover_only["id"], {"linked_editions": [third]})
    linked = next(flag for flag in ledger.list_flags(finding_id=cover_only["id"]) if flag["edition_id"] == third)
    assert linked["finding_facets"] == ["cover", "illustration"]
    assert next(row for row in ledger.check(third)["shared_findings"] if row["id"] == cover_only["id"])["facets"] == [
        "cover", "illustration"]


def test_one_facets_anchor_never_vouches_for_another_facets_features(tmp_path):
    ledger, first, second, _third = _synced(tmp_path)
    # Facet A has a heavy feature but no anchor present; facet B has the anchor but too little weight.
    # A union of their rules would relate the books; per-facet evaluation must not.
    ledger.propagation_config = {**ledger.propagation_config, "min_score": 2.5, "groups": [
        {"id": "a", "facets": ["cover"], "anchors": ["routes"], "include_common": False,
         "rules": [{"feature": "cover_styles", "label": "shared cover style", "weight": 4.0}]},
        {"id": "b", "facets": ["typography"], "anchors": ["fonts"], "include_common": False,
         "rules": [{"feature": "fonts", "label": "shared fonts", "weight": 0.5}]},
        {"id": "other", "facets": ["other"], "anchors": [], "rules": []},
    ]}
    finding = _send(ledger, first, decision="revise", statement="Fix.", facets=["cover", "typography"])
    assert "auto_flagged_edition_ids" not in finding
    assert ledger.propagation(finding["id"])["candidates"] == []
    assert ledger.check(second)["shared_findings"] == []


def test_verdict_descriptions_match_the_flag_and_triage_policy():
    config = load_quality_config()
    flagging = set(config["auto_flag"]["flag_decisions"])
    closed = set(config["trust_policy"]["closed_statuses"])
    for decision in config["decisions"]:
        assert decision["description"], decision["id"]
        assert ("flagged" in decision["description"]) == (decision["id"] in flagging), decision["id"]
        assert ("settled." in decision["description"].split(". ", 1)[-1] and decision["defaults"]["status"] in closed) or (
            decision["defaults"]["status"] not in closed), decision["id"]


def test_patching_ratings_reapplies_auto_flags_and_rederives_untouched_fields(tmp_path):
    ledger, first, second, third = _synced(tmp_path)
    cleared = _send(ledger, first, decision="revise", ratings={"cover": 9, "illustration": 9})
    assert cleared["facets"] == ["cover", "illustration"]
    assert ledger.list_flags(finding_id=cleared["id"]) == []
    assert cleared["title"] == "Revise · Cover 9/10, Illustrations 9/10"
    lowered = ledger.update_finding(cleared["id"], {"ratings": {"cover": 9, "illustration": 3}})
    assert sorted(flag["edition_id"] for flag in ledger.list_flags(finding_id=cleared["id"])) == sorted([second, third])
    assert lowered["title"] == "Revise · Cover 9/10, Illustrations 3/10"
    assert "ratings" in lowered["history"][-1]["changed"]
    # `rating` patches only the overall rating.
    overall = ledger.update_finding(cleared["id"], {"rating": 5})
    assert overall["ratings"] == {"overall": 5, "cover": 9, "illustration": 3}
    # A verdict change moves triage fields the writer never set; explicit values stay.
    kept = ledger.update_finding(cleared["id"], {"decision": "keep", "title": "Settled"})
    assert (kept["kind"], kept["severity"], kept["status"], kept["title"]) == ("decision", "note", "accepted", "Settled")
    assert all(flag["status"] == "resolved" for flag in ledger.list_flags(finding_id=cleared["id"]))
    triaged = _send(ledger, first, decision="discuss", severity="high", statement="Hmm.")
    patched = ledger.update_finding(triaged["id"], {"decision": "keep"})
    assert (patched["severity"], patched["status"]) == ("high", "accepted")
    with pytest.raises(QualityError, match="statement, verdict"):
        ledger.update_finding(kept["id"], {"decision": None, "ratings": None})


def test_legacy_finding_reads_back_in_the_normal_form(tmp_path):
    ledger, first, _second, _third = _synced(tmp_path)
    legacy_id = "1" * 32
    _write(tmp_path / "quality" / "findings" / f"{legacy_id}.json", {
        "schema_version": "book-studio.quality-finding.v1", "id": legacy_id, "edition_id": first,
        "created_at": "2026-12-01T00:00:00Z", "updated_at": "2026-12-01T00:00:00Z", "actor": "operator-sync",
        "facet": "illustration", "rating": 3, "scope": {"type": "cover", "cover": "v1"}, "decision": "revise",
        "kind": "defect", "severity": "high", "status": "open", "title": "Muddy art",
        "statement": "Muddy art.", "history": [],
    })
    ledger._findings_cache = None
    finding = ledger.get_finding(legacy_id)
    assert (finding["facets"], finding["facet"]) == (["illustration"], "illustration")
    assert (finding["ratings"], finding["rating"]) == ({"overall": 3}, 3)
    assert finding["marks"] == [{"id": finding["marks"][0]["id"], "type": "cover", "cover": "v1"}]
    assert finding["marks"][0]["id"] == ledger.get_finding(legacy_id)["marks"][0]["id"]  # stable across reads
    assert (finding["scope"], finding["attachments"]) == ({"type": "cover", "cover": "v1"}, [])
    assert ledger.findings(facet="illustration")[0]["id"] == legacy_id
    patched = ledger.update_finding(legacy_id, {"status": "investigating"})
    stored = json.loads((tmp_path / "quality" / "findings" / f"{legacy_id}.json").read_text())
    assert stored["facets"] == ["illustration"] and stored["ratings"] == {"overall": 3}
    assert (patched["title"], patched["status"]) == ("Muddy art", "investigating")


def test_imported_verdicts_are_written_in_the_new_form(tmp_path):
    store, first, _second, _third = _fixture(tmp_path)
    deliverable = store / ".deliverables" / "book-one" / "v0.1.0"
    _write(deliverable / "manifest.json", {"deliverable_id": "book-one", "version": "v0.1.0",
                                           "path": f"{first}/interior.pdf"})
    _write(deliverable / "verdicts" / "revise.json", {
        "deliverable_id": "book-one", "decision": "revise", "score": 4, "at": "2026-12-16T00:00:00Z",
        "note": "The cover and illustrations feel generic.",
    })
    ledger = QualityLedger(tmp_path / "quality", store)
    ledger.sync()
    stored = json.loads(next((tmp_path / "quality" / "findings").glob("*.json")).read_text())
    assert stored["facets"] == ["cover", "illustration"]
    assert stored["ratings"] == {"overall": 4} and stored["rating"] == 4
    assert stored["marks"] == [] and stored["attachments"] == []


def test_every_finding_says_whether_the_operator_or_an_ai_assessed_it(tmp_path):
    store, first, _second, _third = _fixture(tmp_path)
    for name, judge in (("mine", None), ("critic", "critic:cover-critic-v2")):
        deliverable = store / ".deliverables" / f"book-{name}" / "v0.1.0"
        _write(deliverable / "manifest.json", {"deliverable_id": f"book-{name}", "version": "v0.1.0",
                                               "path": f"{first}/interior.pdf"})
        _write(deliverable / "verdicts" / "revise.json", {
            "deliverable_id": f"book-{name}", "decision": "revise", "score": 4, "at": "2026-12-16T00:00:00Z",
            "note": f"The cover feels generic ({name}).", **({"judge": judge} if judge else {}),
        })
    ledger = QualityLedger(tmp_path / "quality", store)
    ledger.sync()
    imported = {item["source"]["deliverable_id"]: item["assessor"] for item in ledger.findings()}
    assert imported == {"book-mine": "operator", "book-critic": "ai"}
    assert _send(ledger, first, statement="Too dark.")["assessor"] == "operator"
    agent = ledger.create_finding({"edition_id": first, "statement": "Type is small.", "ratings": {"typography": 5}},
                                  actor="cover-critic")
    assert agent["assessor"] == "ai" and ledger.get_finding(agent["id"])["assessor"] == "ai"
    stored = json.loads((tmp_path / "quality" / "findings" / f"{agent['id']}.json").read_text())
    assert "assessor" not in stored


def test_attachments_are_sniffed_named_safely_referenced_and_pruned(tmp_path):
    ledger, first, second, _third = _synced(tmp_path)
    image = ledger.attach(first, PNG, name="..\\../shots/cro\x07p‮.png", media_type="text/html")
    assert re.fullmatch(r"[0-9a-f]{32}", image["id"])
    assert (image["name"], image["media_type"], image["size"]) == ("crop.png", "image/png", len(PNG))
    meta = ledger.attachment(image["id"])
    assert meta["disposition"] == "inline"
    assert Path(meta["path"]).read_bytes() == PNG
    assert Path(meta["path"]).parent == (tmp_path / "quality" / "attachments" / image["id"]).resolve()
    html = ledger.attach(first, b"<!DOCTYPE html><script>alert(1)</script>", name="page.png", media_type="image/png")
    svg = ledger.attach(first, b"<?xml version='1.0'?><svg xmlns='http://www.w3.org/2000/svg'/>", name="a.svg")
    notes = ledger.attach(first, "# Notes\nPlain words.".encode(), name="notes.md", media_type="text/markdown")
    blob = ledger.attach(first, b"\x00\x01binary", name="data.bin", media_type="image/png")
    assert [ledger.attachment(item["id"])["media_type"] for item in (html, svg, notes, blob)] == [
        "text/html", "image/svg+xml", "text/markdown", "application/octet-stream"]
    assert {ledger.attachment(item["id"])["disposition"] for item in (html, svg, notes, blob)} == {"attachment"}
    with pytest.raises(QualityError, match="sha256"):
        ledger.attach(first, PNG, name="x.png", sha256="0" * 64)
    with pytest.raises(QualityError, match="empty"):
        ledger.attach(first, b"", name="x.png")
    limit, ledger.max_attachment_bytes = ledger.max_attachment_bytes, 8
    with pytest.raises(QualityError, match="exceeds"):
        ledger.attach(first, PNG, name="x.png")
    ledger.max_attachment_bytes = limit

    other = ledger.attach(second, PNG, name="other.png")
    with pytest.raises(QualityError, match="another edition"):
        _send(ledger, first, attachments=[other["id"]])
    finding = _send(ledger, first, attachments=[notes["id"]],
                    marks=[{"type": "cover", "cover": "v1", "crop_attachment_id": image["id"]}])
    assert finding["attachments"] == [{key: notes[key] for key in ("id", "name", "media_type", "size", "sha256")}]
    assert finding["title"] == "cover v1 · 1 attachment"
    for referenced in (image["id"], notes["id"]):
        with pytest.raises(QualityConflict):
            ledger.detach(referenced)
    assert ledger.detach(html["id"])["deleted"] is True
    with pytest.raises(QualityNotFound):
        ledger.attachment(html["id"])

    from datetime import datetime, timedelta, timezone
    later = datetime.now(timezone.utc) + timedelta(days=8)
    assert ledger.prune_attachments(now=datetime.now(timezone.utc)) == []
    assert sorted(ledger.prune_attachments(now=later)) == sorted([svg["id"], blob["id"], other["id"]])
    assert ledger.attachment(image["id"]) and ledger.attachment(notes["id"])
    # Retention counts from when a patch stops referring to an attachment, not from its upload.
    ledger.update_finding(finding["id"], {"attachments": [], "statement": "Cover crop only."})
    released = datetime.now(timezone.utc)
    assert ledger.prune_attachments(now=released + timedelta(days=3)) == []
    assert ledger.prune_attachments(now=released + timedelta(days=8)) == [notes["id"]]


def test_check_and_prompt_describe_facets_ratings_and_marks_for_agents(tmp_path):
    ledger, first, _second, _third = _synced(tmp_path)
    crop = ledger.attach(first, PNG, name="duck.png")
    finding = _send(ledger, first, statement="The duck is muddy.", ratings={"overall": 4, "illustration": 3},
                    marks=[{**SPREAD_MARK, "crop_attachment_id": crop["id"]}, {"type": "cover", "cover": "puddle-v2"}])
    row = ledger.check(first)["own_findings"][0]
    assert row["facets"] == ["cover", "illustration"] and row["ratings"] == {"overall": 4, "illustration": 3}
    assert row["mark_descriptions"] == [
        f"spread 2, page 7, box 12–42% across, 20–38% down of spreads/spread-02.png “the duck” "
        f"(crop attachment {crop['id']})",
        "cover puddle-v2",
    ]
    prompt = ledger.resolve_prompt(edition_id=first)["prompt"]
    line = next(item for item in prompt.splitlines() if "The duck is muddy." in item)
    assert line.startswith("- [own/cover+illustration/medium/open] The duck is muddy.")
    assert "ratings: Overall 4/10, Illustrations 3/10" in line
    assert "marks: spread 2, page 7, box 12–42% across" in line and "cover puddle-v2" in line
    assert finding["id"] == row["id"]


def test_worker_exit_codes_distinguish_missing_and_conflicting_attachments(tmp_path, capsys):
    ledger, first, _second, _third = _synced(tmp_path)
    attachment = ledger.attach(first, PNG, name="a.png")
    _send(ledger, first, attachments=[attachment["id"]])
    base = ["--quality-dir", str(tmp_path / "quality"), "--store-dir", str(tmp_path / "editions")]
    assert quality_main([*base, "detach", attachment["id"]]) == 4
    assert quality_main([*base, "attachment", "0" * 32]) == 3
    assert quality_main([*base, "attachment", "nope"]) == 2
    assert quality_main([*base, "attachment", attachment["id"]]) == 0
    shown = json.loads(capsys.readouterr().out)
    assert shown["disposition"] == "inline" and shown["path"].endswith("/content")


def test_web_studies_require_matching_bytes_and_defer_to_verified_book_styles(tmp_path):
    import hashlib
    import json
    from book_studio.cover_references import web_references

    folder = tmp_path / "library/specimens"
    folder.mkdir(parents=True)
    file = folder / "study.svg"
    file.write_bytes(b"study")
    row = {"id": "botanical", "type": "Styles", "revision": "r1",
           "specimens": [{"path": "library/specimens/study.svg",
                          "revision": hashlib.sha256(file.read_bytes()).hexdigest()}]}
    args = (["cover"], {"cover": "botanical"})
    assert web_references(*args, set(), tmp_path) == []
    (folder.parent / "catalog.json").write_text(json.dumps([row]))
    assert web_references(*args, set(), tmp_path)[0]["path"] == str(file)
    assert web_references(*args, {"cover"}, tmp_path) == []
    file.write_bytes(b"changed")
    assert web_references(*args, set(), tmp_path) == []


def test_library_batch_uses_reviews_excludes_retained_titles_and_feeds_future_prompt(tmp_path):
    ledger, first, second, third = _synced(tmp_path)
    concern = _send(ledger, first, statement="The gutter swallows the duck.", severity="high")
    ledger.config["library_studies"] = [
        {"title": title, "book_type": "picture-book", "cover_style": "gouache-storybook-cover",
         "task": "Test silhouettes across a spread."}
        for title in ["Book one", "One More Duck"]]
    plan = ledger.trust()["library_plan"]
    assert [item["key"] for item in plan] == ["one-more-duck"]
    assert concern["id"] in plan[0]["prompt"] and "gutter" in plan[0]["prompt"]
    assert "Library study" in plan[0]["prompt"]
    assert "gutter" in ledger.resolve_prompt(template_id="picture-book")["prompt"]


def test_pdf_credits_survive_rebuild_without_changing_bytes_or_synthesizing_review(tmp_path):
    import io
    from pypdf import PdfWriter
    from book_studio.intake_pdf import import_pdf

    stream = io.BytesIO()
    writer = PdfWriter()
    writer.add_blank_page(width=612, height=792)
    writer.write(stream)
    raw = stream.getvalue()
    store = tmp_path / "editions"
    edition = import_pdf(raw, hashlib.sha256(raw).hexdigest(), store)["edition_id"]
    ledger = QualityLedger(tmp_path / "quality", store)
    sheet = {"source": "run 7", "tasks": [
        {"task": "manuscript", "agent": "editor", "execution": "draft", "model": "text-v1"},
        {"task": "layout", "agent": "designer", "execution": "ReportLab", "model": None}]}
    before = ledger.capture_snapshot(edition)
    receipt = ledger.record_credits(edition, sheet, actor="test")
    assert receipt == ledger.record_credits(edition, sheet, actor="test")
    assert ledger.sync()["updated"] == 0
    snapshot = ledger.snapshot(edition)
    assert snapshot["snapshot_id"] != before["snapshot_id"]
    assert snapshot["recipe"]["credits"]["tasks"] == sheet["tasks"]
    assert snapshot["features"]["models"] == ["text-v1"]
    dims = ledger.trust()["dimensions"]
    assert [r["id"] for r in dims["agents"]["items"]] == ["designer", "editor"]
    assert [r["id"] for r in dims["task_models"]["items"]] == ["manuscript · text-v1"]
    assert ledger.findings() == [] and snapshot["evidence"]["deliverable"] == before["evidence"]["deliverable"]
    assert (store / edition / "read-aloud-review.pdf").read_bytes() == raw
    with pytest.raises(QualityError):
        ledger.record_credits(edition, {**sheet, "approved": True}, actor="test")
    sheet["tasks"][0]["model"] = None
    ledger.record_credits(edition, sheet, actor="test")
    assert ledger.snapshot(edition)["features"]["models"] == []
    assert len(json.loads(ledger._credits_path(edition).read_text())["history"]) == 1
    from book_studio.commission import compose
    request = compose(ledger, {"brief": "Learn how to order tea", "route": "lesson"})
    _write(ledger.root / "requests" / (request["id"] + ".json"), request)
    skill = "book-studio-interactive-design"
    with pytest.raises(QualityError):
        ledger.record_credits(edition, dict(sheet, request_id=request["id"], applied_skills=["missing"]), actor="test")
    ledger.record_credits(edition, dict(sheet, request_id=request["id"], applied_skills=[skill]), actor="test")
    ledger.sync()
    assert [row["id"] for row in ledger.trust()["dimensions"]["skills"]["items"]] == [
        skill + "@" + request["skills"][skill]]
    ledger.record_credits(edition, sheet, actor="test")
    assert not ledger.trust()["dimensions"]["skills"]["items"]


def test_skill_credit_needs_applied_use_and_matching_rated_briefs(tmp_path):
    store, first, second, _ = _fixture(tmp_path)
    ledger = QualityLedger(tmp_path / "quality", store)
    ledger.sync()

    def row():
        return next(r for r in ledger.trust()["dimensions"]["skills"]["items"]
                    if r["id"] == "book-studio-book-design@2")

    def rate(edition, ratings, actor="operator"):
        ledger.create_finding({"edition_id": edition, "ratings": ratings,
                               "statement": "Review", "kind": "preference"}, actor=actor)

    rate(first, {"cover": 1, "prose": 8})
    rate(first, {"content": 9})
    rate(second, {"overall": 10, "cover": 2})
    rate(second, {"prose": 10}, actor="assistant")
    skill = row()
    assert skill["ratings"]["calibrated_average"] == 8.5
    assert skill["ratings"]["critic_count"] == 1
    assert skill["rated_briefs"] == 1
    assert skill["trust_state"] == "experimental"
    rate(second, {"prose": 7})
    assert row()["trust_state"] == "verified"
    snapshot = next(s for s in ledger.snapshots() if s["edition_id"] == second)
    snapshot["guidance"]["skills"][0]["usage"] = "considered"
    assert row()["editions"] == 2
    assert row()["trust_state"] == "experimental"
    facets = {r["id"]: r for r in ledger.trust()["dimensions"]["review_facets"]["items"]}
    assert facets["cover"]["ratings"]["calibrated_average"] == 1.5
    assert facets["prose"]["ratings"]["calibrated_average"] == 7.5


def test_lean_trust_contract(tmp_path):
    """Replay promotions and vetoes against the executable Lean specification."""
    import shutil
    import subprocess

    lean = shutil.which("lean")
    if not lean:
        pytest.skip("Lean toolchain unavailable")
    store, first, second, _ = _fixture(tmp_path)
    ledger = QualityLedger(tmp_path / "quality", store)
    ledger.sync()
    policy = ledger.trust_policy
    assert (policy["min_verified_editions"], policy["min_verified_briefs"],
            policy["min_verified_ratings"], policy["verified_min_average"]) == (2, 2, 1, 7)
    assert "cover" not in policy["skill_facets"]["book-studio-book-design"]
    proof = Path(__file__).resolve().parents[2] / "proofs/Trust.lean"
    commands = [proof.read_text(), "open BookStudio"]
    total = 0

    def compare():
        row = ledger.trust()["dimensions"]["skills"]["items"][0]
        evidence = [row["editions"], row["audit_passed"], row["open_blockers"],
                    row["rated_briefs"], row["ratings"]["calibrated_count"], total]
        negation = "" if row["trust_state"] == "verified" else "¬"
        commands.append(f"example : {negation} verified ⟨{', '.join(map(str, evidence))}⟩ := by unfold verified; decide")

    compare()
    for edition, score in [(first, 8), (first, 9), (second, 7), (second, 0)]:
        ledger.create_finding({"edition_id": edition, "ratings": {"content": score},
                               "kind": "preference", "statement": "Review"})
        total += score
        compare()
    replay = tmp_path / "Replay.lean"
    replay.write_text("\n".join(commands))
    subprocess.run([lean, str(replay)], check=True)
