"""Production snapshots, structured findings, propagation and trust ledger tests."""
from __future__ import annotations

import hashlib
import json
from pathlib import Path

import pytest

from book_studio.quality import QualityError, QualityLedger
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
            "pdf_sha256": "d" * 64, "physical_proof_status": "not_run",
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


def test_trust_joins_operator_and_critic_ratings_only_when_calibrated(tmp_path):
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
        "score": 9, "scale": "relative", "judge": "critic:demo-2026", "at": "2026-12-16T00:00:00Z",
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
        "score": 8, "scale": "operator-0-10", "judge": "operator", "at": "2026-12-16T01:00:00Z",
    })
    _write(store / "reviews" / "manifest.json", {
        "schema_version": 1, "count": 1,
        "verdicts": [{
            "file": "second.json", "sha256": "b" * 64, "deliverable_id": "book-two",
            "version": "v0.2.0", "decision": "approve", "score": 9, "scale": "operator-0-10",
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


def test_facet_inference_prefers_earliest_keyword(tmp_path):
    store, first, _second, _third = _fixture(tmp_path)
    ledger = QualityLedger(tmp_path / "quality", store)
    assert ledger._infer_facet("Illustrations lead the page, and the cover follows later.") == "illustration"
    assert ledger._infer_facet("The cover title is too small and the interior spreads are sparse.") == "cover"
    assert ledger._infer_facet("The answer key is missing from the interactive lesson.") == "interactive"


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
