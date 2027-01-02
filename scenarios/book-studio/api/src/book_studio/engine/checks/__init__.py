"""Data-driven registry for print and geometry checks."""
from __future__ import annotations

import json
from pathlib import Path

RULES_PATH = Path(__file__).with_name("rules.json")
_RULES = json.loads(RULES_PATH.read_text(encoding="utf-8"))
_BY_ID = {rule["id"]: rule for rule in _RULES["rules"]}


def rule(check_id: str) -> dict:
    """Return a registered rule; unknown IDs fail closed."""
    try:
        return _BY_ID[check_id]
    except KeyError as error:
        raise ValueError(f"unregistered book check: {check_id}") from error


def profile(check_id: str) -> dict | None:
    """Resolve an optional vendor profile named by the check rule."""
    profile_id = rule(check_id).get("profile")
    if profile_id is None:
        return None
    path = RULES_PATH.parents[1] / "data" / "platforms.json"
    rows = json.loads(path.read_text(encoding="utf-8"))["platforms"]
    result = next((row for row in rows if row["id"] == profile_id), None)
    if result is None:
        raise ValueError(f"check {check_id} references missing platform profile {profile_id}")
    return result


def list_rules() -> list[dict]:
    profile_fields = (
        "id", "bleed_in", "trim_sizes_in", "custom_trim_range_in",
        "spine_factor_in_per_page_by_paper", "minimum_cover_page_count",
        "minimum_pages_for_spine_text", "barcode_box",
    )
    rows = []
    for item in _RULES["rules"]:
        resolved = profile(item["id"])
        row = dict(item)
        if resolved:
            row["profile_specs"] = {field: resolved[field] for field in profile_fields if field in resolved}
        rows.append(row)
    return rows
