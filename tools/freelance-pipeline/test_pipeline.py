import json
import sys
from pathlib import Path

import pipeline


NOW = "2026-12-15T18:00:00Z"


def _write(path, data):
    path.write_text(json.dumps(data) if not isinstance(data, str) else data)
    return path


def _listing(**overrides):
    row = {
        "id": "listing-1", "title": "Fix WordPress registration page", "url": "https://example.invalid/job/1",
        "category": "K3", "published_at": "2026-12-15T17:30:00Z", "observed_at": "2026-12-15T17:45:00Z",
        "source_checked_at": "2026-12-15T17:55:00Z", "status": "open", "work_remains": True,
        "route_permitted": True,
        "funding": {"evidence": "escrow_funded", "amount": 200, "currency": "USD",
                    "source_url": "https://example.invalid/job/1"},
    }
    row.update(overrides)
    return row


def test_building_category_is_a_capability_gap_not_an_operator_decision(tmp_path):
    caps = _write(tmp_path / "caps.json", {"categories": {"K3": {"name": "WordPress work", "status": "building"}}})
    source = _write(tmp_path / "input.json", [_listing()])
    summary = pipeline.ingest(source, tmp_path / "state", caps, NOW)
    assert summary["decisions"] == {"capability_gap": 1}
    assert summary["qualified_unsent"] == 0
    assert summary["unsent_only"] is True
    assert summary["capability_gaps"][0]["category"] == "K3"
    assert summary["capability_gaps"][0]["near_miss_count"] == 1
    record = summary["opportunities"][0]
    assert record["detection_latency_minutes"] == 15.0 and record["detection_sla_met"] is True


def test_only_funded_proven_fresh_permitted_direct_work_qualifies_unsent(tmp_path):
    caps = _write(tmp_path / "caps.json", {"categories": {
        "K3": {"name": "WordPress work", "status": "proven"},
        "K1": {"name": "Automation workflows", "status": "building"},
    }})
    good = _listing(id="good")
    paid_on_delivery = _listing(id="pod", funding={"evidence": "paid_on_delivery", "source_url": "x"})
    stale = _listing(id="stale", published_at="2026-12-10T10:00:00Z")
    unproven = _listing(id="unproven", category="K1")
    source = _write(tmp_path / "input.json", {"items": [good, paid_on_delivery, stale, unproven]})
    summary = pipeline.ingest(source, tmp_path / "state", caps, NOW)
    by_id = {row["id"]: row for row in summary["opportunities"]}
    assert by_id["good"]["decision"] == "prepare_unsent_proposal"
    assert by_id["pod"]["decision"] == "pass"
    assert any("funding evidence" in reason for reason in by_id["pod"]["reasons"])
    assert by_id["stale"]["decision"] == "pass"
    assert any("original publication" in reason for reason in by_id["stale"]["reasons"])
    assert by_id["unproven"]["decision"] == "capability_gap"
    assert summary["qualified_unsent"] == 1


def test_deduplicates_native_ids_and_preserves_first_seen(tmp_path):
    caps = _write(tmp_path / "caps.json", {"categories": {"K3": {"name": "WordPress work", "status": "proven"}}})
    first = _write(tmp_path / "first.json", [_listing(observed_at="2026-12-15T17:50:00Z")])
    pipeline.ingest(first, tmp_path / "state", caps, "2026-12-15T17:55:00Z")
    second = _write(tmp_path / "second.json", [
        _listing(observed_at="2026-12-15T18:00:00Z", title="Updated title"),
        _listing(observed_at="2026-12-15T18:00:00Z"),
    ])
    summary = pipeline.ingest(second, tmp_path / "state", caps, NOW)
    assert summary["total_opportunities"] == 1
    record = summary["opportunities"][0]
    assert record["title"] == "Updated title"
    assert record["first_seen"] == "2026-12-15T17:50:00+00:00" or record["first_seen"].startswith("2026-12-15T17:50:00")
