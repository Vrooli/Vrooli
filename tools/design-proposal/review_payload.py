"""One review payload for a work: everything a studio renders, and rates, in a single object.

Assembles — from `tools/deliverable-records` (the ledger) and `tools/assessment` (the engine) — the exact
version, its self-assessed number and whether it may close, its aspect outcomes, its pinned capture evidence,
the rating context (the prior operator score a slider rests on, and the AI critics' marks), the routed
worklist, and each critic's earned trust. A studio (web-studio, book-studio, video-studio) renders this; it
owns nothing of its own.

    python3 tools/design-proposal/review_payload.py --folder <work-folder> [--work <id>]
"""
from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
if str(HERE) not in sys.path:
    sys.path.insert(0, str(HERE))
import propose  # noqa: E402


def review(folder: Path, *, work: str | None = None, sensors_dir: Path | None = None) -> dict:
    """The review payload for every version in a work folder (its owner home), newest data first."""
    folder = Path(folder)
    records = propose._records()
    assessment = propose._assessment()
    config = assessment.Config.load(sensors_dir or propose.ASSESSMENT)
    entries = records.scan([folder], recursive=False)["entries"]
    if work is not None:
        entries = [entry for entry in entries if entry["manifest"]["deliverable_id"] == work]
    trust = assessment.trust(entries, config)
    versions = []
    for entry in sorted(entries, key=lambda row: (row["manifest"]["deliverable_id"], row["manifest"]["version"])):
        manifest = entry["manifest"]
        assessed = assessment.assess_entry(entry, config, trust)
        findings = []
        for event in entry["verdicts"]:
            problem = records._problem(event, entry["dispositions"])
            if problem:  # an operator verdict asking for change, still open or with a due day
                findings.append({"ref": event["ref"], "decision": event["decision"],
                                 "aspect": event.get("aspect", "overall"), "owner": event.get("owner"),
                                 "note": event.get("note", ""), **problem})
        versions.append({
            "deliverable_id": manifest["deliverable_id"],
            "version": manifest["version"],
            "title": manifest["title"],
            "kind": manifest["kind"],
            "status": entry["status"],
            "number": assessed["overall"],
            "can_close": assessed["can_close"],
            "aspects": assessed["aspects"],
            "evidence": {"path": entry.get("evidence_path"),
                         "parts": [part["path"] for part in manifest.get("parts", [])]},
            "ratings": records.rating_context(Path(entry["owner"]), manifest["deliverable_id"])["aspects"],
            "findings": findings,
            "worklist": assessment.worklist([entry], config, trust),
        })
    return {"folder": str(folder), "critics": trust["critics"], "versions": versions}


def _cli(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--folder", required=True)
    parser.add_argument("--work", help="one deliverable_id")
    parser.add_argument("--out", help="write the payload JSON here (for a studio to fetch)")
    args = parser.parse_args(argv)
    document = json.dumps(review(Path(args.folder), work=args.work), indent=2, sort_keys=True, default=str)
    if args.out:
        Path(args.out).write_text(document)
        print(f"wrote {args.out}")
    else:
        print(document)
    return 0


if __name__ == "__main__":
    raise SystemExit(_cli())
