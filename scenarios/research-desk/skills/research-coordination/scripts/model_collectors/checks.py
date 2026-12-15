"""Collector: Reach check results, from check receipts and from the `results` rules MODEL.json carries.

1. Receipts: every `<topic>/model/receipts/check-*.json` that model_checks.py wrote with a known value (1 or
   0) becomes a `check` reading sourced to the receipt. model_checks.py appends it itself; re-reading keeps
   none from being lost, and model.py drops the duplicate.
2. Results rules: a check with a `results` rule is evaluated per target from the newest file the rule names;
   the reading's time is that file's modification time and its source carries the content hash, so an
   unchanged file is read once.

Command checks are run by `model_checks.py run`, never here. Unknown results emit nothing.
"""

from __future__ import annotations

import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))
import model_checks  # noqa: E402

sys.path.insert(0, str(Path(__file__).resolve().parent))
import _shared  # noqa: E402


def receipt_readings(topic_dir: Path) -> list[dict]:
    out = []
    for path in sorted((topic_dir / "model" / "receipts").glob("check-*.json")):
        receipt = _shared.load_json(path)
        reading = model_checks.receipt_reading(receipt, path) if isinstance(receipt, dict) else None
        if reading:
            out.append(reading)
    return out


def rule_readings(topic_dir: Path, model: dict) -> list[dict]:
    out = []
    for check in model.get("checks", []):
        spec = check.get("results")
        if not isinstance(spec, dict) or model_checks.check_rule(spec):
            continue
        for target in check.get("targets", []):
            result = model_checks.evaluate(topic_dir, spec, target)
            if result["value"] is None:
                continue
            file = result["files"][0]
            row = {"at": file["modified_at"], "ws": check["workstream"], "reading": "good", "metric": "check",
                   "value": result["value"], "unit": "pass", "check": check["id"], "target": target, "judge": "checks"}
            if result.get("version"):
                row["version"] = result["version"]
            row["source"] = {"kind": "checks", "ref": f"{file['path']}#sha256={file['sha256']}"}
            out.append(row)
    return out


def collect(topic_dir: Path, model: dict, since: str | None) -> list[dict]:
    """`since` is not used: receipts and results files dedupe by source."""
    return receipt_readings(topic_dir) + rule_readings(topic_dir, model)
