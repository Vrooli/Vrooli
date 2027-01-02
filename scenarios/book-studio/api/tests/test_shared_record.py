"""A judgement given in Book Studio is recorded once, in the owner record every other reader uses."""
from __future__ import annotations

import json
from pathlib import Path
import sys

import pytest

from book_studio.deliverables import DELIVERABLE_TOOL, register_edition
from book_studio.library import build_catalog
from book_studio.quality import QualityError, QualityLedger

from .test_deliverables import _write_edition

sys.path.insert(0, str(DELIVERABLE_TOOL))
import deliverable_records  # noqa: E402  (the shared reader the assessment tool and research climbs use)


def _studio(tmp_path: Path, *, registered: bool = True):
    store = tmp_path / "editions"
    edition = _write_edition(store).name
    if registered:
        register_edition(store, edition, at="2026-12-16", runtime_home=tmp_path / "no-runtime-home")
    ledger = QualityLedger(tmp_path / "quality", store)
    ledger.sync()
    return store, edition, ledger


def _version(store: Path) -> dict:
    """The one registered version as the shared reader scans it."""
    result = deliverable_records.scan([store])
    assert result["issues"] == []
    (entry,) = result["entries"]
    assert entry["status"] == "verified" and entry["verdicts_valid"]
    return entry


def _said(events: list[dict]) -> list[tuple]:
    return sorted((event.get("aspect", "overall"), event["decision"], event.get("score")) for event in events)


def test_an_operator_message_becomes_his_verdicts_in_the_owner_record(tmp_path):
    store, edition, ledger = _studio(tmp_path)
    sent = ledger.create_finding({
        "edition_id": edition, "statement": "The ending drags.", "decision": "revise",
        "ratings": {"overall": 4, "typography": 6, "prose": 3},
        "marks": [{"type": "page", "page": 7, "note": "This line overlaps the art."}],
    }, actor="local")
    assert sent["shared_record"]["status"] == "recorded" and len(sent["shared_record"]["recorded"]) == 4
    entry = _version(store)
    assert entry["critiques"] == []
    assert _said(entry["verdicts"]) == [("overall", "rate_only", 4), ("overall", "revise", None),
                                        ("prose", "rate_only", 3), ("type", "rate_only", 6)]
    message = next(event for event in entry["verdicts"] if event["decision"] == "revise")
    assert message["note"] == "The ending drags.\npage 7: This line overlaps the art."
    assert message["parts"] == [{"kind": "page", "ref": "7"}]
    assert all(event["ref"].startswith(f"book-studio:finding/{sent['id']}#") for event in entry["verdicts"])
    # The shared reader's own view: his overall score and one open problem carrying his words.
    assert deliverable_records.scores(entry)["operator"]["judge"] == "operator"
    assert [event["decision"] for event in entry["verdicts"]
            if deliverable_records._problem(event, entry["dispositions"])] == ["revise"]


def test_recording_is_idempotent_and_never_imports_its_own_verdicts_back(tmp_path):
    store, edition, ledger = _studio(tmp_path)
    sent = ledger.create_finding({"edition_id": edition, "statement": "Too dark.", "rating": 5}, actor="local")
    assert ledger.export_verdicts()["counts"] == {"unchanged": 1}
    synced = QualityLedger(tmp_path / "quality", store).sync()
    assert synced["verdicts"]["created_count"] == 0 and synced["exported"]["recorded"] == []
    assert [item["id"] for item in ledger.findings()] == [sent["id"]]
    assert len(_version(store)["verdicts"]) == 2


def test_a_changed_score_is_a_later_verdict_and_triage_records_nothing(tmp_path):
    store, edition, ledger = _studio(tmp_path)
    sent = ledger.create_finding({"edition_id": edition, "statement": "Flat.", "ratings": {"prose": 3}}, actor="local")
    triaged = ledger.update_finding(sent["id"], {"status": "investigating", "severity": "high"}, actor="agent:codex")
    assert triaged["shared_record"]["status"] == "unchanged"
    raised = ledger.update_finding(sent["id"], {"ratings": {"prose": 6}}, actor="local")
    assert len(raised["shared_record"]["recorded"]) == 1
    prose = [event for event in _version(store)["verdicts"] if event.get("aspect") == "prose"]
    assert [event["score"] for event in prose] == [3, 6]
    assert prose[0]["at"] < prose[1]["at"]


def test_keep_on_the_whole_version_approves_it_and_a_later_rating_does_not_revoke_that(tmp_path):
    store, edition, ledger = _studio(tmp_path)

    def state() -> str:
        book = next(item for item in build_catalog(store)["books"] if item["key"] == "a-test-book")
        return book["editions"][0]["primary_deliverable"]["review_state"]

    assert state() == "unreviewed"
    ledger.create_finding({"edition_id": edition, "decision": "keep", "statement": "Love this one."}, actor="local")
    assert state() == "production_ready"
    ledger.create_finding({"edition_id": edition, "ratings": {"cover": 9}}, actor="local")
    assert state() == "production_ready"
    entry = _version(store)
    assert [event["decision"] for event in entry["verdicts"] if "note" in event] == ["approve"]
    assert not any(deliverable_records._problem(event, entry["dispositions"]) for event in entry["verdicts"])


def test_keep_on_a_marked_part_is_feedback_on_that_part_not_an_approval(tmp_path):
    store, edition, ledger = _studio(tmp_path)
    ledger.create_finding({"edition_id": edition, "decision": "keep", "statement": "This page is perfect.",
                           "marks": [{"type": "page", "page": 3}]}, actor="local")
    (event,) = _version(store)["verdicts"]
    assert event["decision"] == "feedback_only" and event["parts"] == [{"kind": "page", "ref": "3"}]
    book = next(item for item in build_catalog(store)["books"] if item["key"] == "a-test-book")
    assert book["editions"][0]["primary_deliverable"]["review_state"] == "reviewed"


def test_an_agents_score_is_a_critique_and_its_notes_alone_are_not_a_judgement(tmp_path):
    store, edition, ledger = _studio(tmp_path)
    note = ledger.create_finding({"edition_id": edition, "statement": "Rebuilt with the new cover."},
                                 actor="agent:claude-code")
    assert note["assessor"] == "ai" and note["shared_record"] == {"status": "none"}
    scored = ledger.create_finding({"edition_id": edition, "statement": "Type is small.", "decision": "revise",
                                    "ratings": {"typography": 5}}, actor="agent:claude-code")
    assert scored["shared_record"]["status"] == "recorded"
    entry = _version(store)
    assert entry["verdicts"] == []
    assert {event["judge"] for event in entry["critiques"]} == {"critic:claude-code"}
    assert _said(entry["critiques"]) == [("overall", "feedback_only", None), ("type", "rate_only", 5)]


def test_only_an_author_of_the_same_kind_changes_what_a_message_says(tmp_path):
    _store, edition, ledger = _studio(tmp_path)
    mine = ledger.create_finding({"edition_id": edition, "statement": "Too dark.", "rating": 4}, actor="local")
    with pytest.raises(QualityError, match="only the operator changes its ratings"):
        ledger.update_finding(mine["id"], {"rating": 9}, actor="agent:codex")
    with pytest.raises(QualityError, match="only the operator changes its statement, decision"):
        ledger.update_finding(mine["id"], {"statement": "Fine.", "decision": "keep"}, actor="book-critic")
    assert ledger.update_finding(mine["id"], {"status": "fixed", "rating": 4}, actor="agent:codex")["status"] == "fixed"
    theirs = ledger.create_finding({"edition_id": edition, "ratings": {"cover": 8}}, actor="book-critic")
    with pytest.raises(QualityError, match="only an AI changes its ratings"):
        ledger.update_finding(theirs["id"], {"ratings": {"cover": 2}}, actor="local")
    assert ledger.get_finding(mine["id"])["ratings"] == {"overall": 4}


def test_feedback_on_an_unregistered_edition_is_kept_and_recorded_once_it_is_registered(tmp_path):
    store, edition, ledger = _studio(tmp_path, registered=False)
    sent = ledger.create_finding({"edition_id": edition, "statement": "Good start.", "rating": 7}, actor="local")
    assert sent["shared_record"]["status"] == "unregistered"
    assert ledger.get_finding(sent["id"])["rating"] == 7
    assert ledger.export_verdicts()["problems"][0]["finding_id"] == sent["id"]
    register_edition(store, edition, at="2026-12-16", runtime_home=tmp_path / "no-runtime-home")
    assert len(ledger.export_verdicts()["recorded"]) == 2
    assert _said(_version(store)["verdicts"]) == [("overall", "feedback_only", None), ("overall", "rate_only", 7)]


def test_a_verdict_imported_from_the_owner_record_is_not_written_back(tmp_path):
    store, edition, ledger = _studio(tmp_path)
    manifest = json.loads(next((store / ".deliverables").glob("*/*/manifest.json")).read_text())
    deliverable_records.record_verdict(store, {
        "deliverable_id": manifest["deliverable_id"], "version": manifest["version"], "sha256": manifest["sha256"],
        "decision": "revise", "score": 3, "note": "Illustrations look worse.", "source": "operator-chat",
        "ref": "operator-proof-review-1", "at": "2026-12-16T00:00:00Z"})
    synced = ledger.sync()
    assert synced["verdicts"]["created_count"] == 1 and synced["exported"]["counts"] == {"none": 1}
    assert len(_version(store)["verdicts"]) == 1
