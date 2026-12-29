#!/usr/bin/env python3
"""Video idea candidates, lane packets, hook candidate sets and shortlist tables.

The candidate gate implements the seven bricks, proof note, six checks, package
contract (three titles + thumbnail + expectation), demand stems, chosen hook and
shortlist score. It reads lane format cards, story structures and the shared
hook archetypes from project data; judgments about the idea remain human.
"""
from __future__ import annotations

import argparse
import json
import math
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
STORY_DIR = ROOT / "templates" / "video" / "craft" / "story"
HOOKS_FILE = ROOT / "templates" / "video" / "marketing" / "hooks.json"


class IdeationError(Exception):
    pass


def load(path: Path):
    try:
        return json.loads(path.read_text(encoding="utf-8"))
    except FileNotFoundError:
        raise IdeationError(f"missing data file: {path}") from None
    except json.JSONDecodeError as error:
        raise IdeationError(f"{path}: {error}") from None


def load_structures() -> list[dict]:
    return load(STORY_DIR / "structures.json")["structures"]


def load_lane_formats() -> list[dict]:
    return load(STORY_DIR / "lane-formats.json")["formats"]


def load_hooks() -> dict:
    return load(HOOKS_FILE)


def match_lane(formats: list[dict], lane: str) -> list[dict]:
    if not lane or lane.lower() in {"all", "*"}:
        return formats
    needle = lane.lower().strip()
    prefixes = {
        "minecraft": "mc", "mc": "mc", "roblox": "rb", "rb": "rb",
        "animated-facts": "af", "facts": "af", "af": "af",
        "history": "hist", "hist": "hist", "explainer": "ex", "ex": "ex",
        "storytime": "st", "st": "st", "podcast": "pc", "pc": "pc",
        "viral": "vf", "viral-format": "vf", "vf": "vf",
    }
    prefix = prefixes.get(needle)
    out = []
    for card in formats:
        if needle in card["lane"].lower() or needle in card["id"] or (prefix and card.get("lane_prefix") == prefix):
            out.append(card)
    return out


def candidate_schema_hint() -> dict:
    return {
        "schema": "vrooli.video.candidate/v1",
        "id": "kebab-case-id",
        "title": "working title",
        "lane": "minecraft",
        "format_card": "mc-machinima-personality-short",
        "runtime_seconds": 45,
        "subject": "the subject or premise noun",
        "bricks": {
            "topic": "", "angle": "", "hook": "", "story_structure": "pixar-spine",
            "visual_format": "", "key_visuals": "", "audio": "",
        },
        "proof": [{"source": "outliers.csv#id", "ratio": 24.0, "views": 4900000, "note": "structure copied, subject changed"}],
        "fit_note": "",
        "our_difference": "",
        "checks": {"novelty": False, "fit": False, "proof": False, "packageable": False, "feasible": False, "safe": False},
        "package": {"titles": [], "title_types": [], "thumbnail_concept": {}, "expectation": []},
        "demand": {"stems": []},
        "chosen_hook": {"archetype": "investigator", "line": "", "device": ""},
        "hook_candidates": [],
        "shortlist": {"excitement": 3, "confidence": 3, "effort": 3, "notes": ""},
    }


def cmd_new(args) -> int:
    candidate = candidate_schema_hint()
    if args.id:
        candidate["id"] = args.id
    if args.title:
        candidate["title"] = args.title
    if args.lane:
        candidate["lane"] = args.lane
    if args.format_card:
        candidate["format_card"] = args.format_card
    if args.subject:
        candidate["subject"] = args.subject
    text = json.dumps(candidate, indent=2) + "\n"
    if args.out:
        Path(args.out).write_text(text, encoding="utf-8")
        print(f"Wrote candidate scaffold to {args.out}; fill every field and run validate")
    else:
        print(text, end="")
    return 0


def cmd_packet(args) -> int:
    formats = match_lane(load_lane_formats(), args.lane)
    if args.format_card:
        formats = [f for f in formats if f["id"] == args.format_card] or [f for f in load_lane_formats() if f["id"] == args.format_card]
        if not formats:
            raise IdeationError(f"unknown format card {args.format_card!r}")
    hooks = load_hooks()
    structures = load_structures()
    if args.json:
        packet = {
            "schema": "vrooli.video.ideation-packet/v1",
            "lane": args.lane, "format_card": args.format_card,
            "formats": formats,
            "hooks": hooks["archetypes"],
            "measured_priors": hooks.get("measured_priors", {}),
            "hook_anti_patterns": hooks.get("anti_patterns", []),
            "structures": structures,
            "candidate_shape": candidate_schema_hint(),
            "instructions": [
                "Write ten candidates per slot; each carries the seven bricks, proof note, six checks, package and demand stems.",
                "Hold a proven brick and remix the rest; never copy a winner's surface or script.",
                "Write one hook per archetype in the hook set, then choose the strongest contrast with the best available visual.",
                "The package (three titles, thumbnail concept, expectation contract) exists before production.",
                "Do not fabricate performance numbers or lane proof; write an honest no-lane-proof reason when the lane has none.",
            ],
        }
        print(json.dumps(packet, indent=2, ensure_ascii=False))
        return 0
    lines = [
        f"# Ideation packet — {args.lane or 'all lanes'}{' / ' + args.format_card if args.format_card else ''}",
        "",
        "## Instructions",
        "",
        "- Write ten candidates per slot; fill the seven bricks, proof note, six checks, package and demand stems.",
        "- Hold a proven brick and remix the rest; never copy a winner's surface or script.",
        "- Write one hook per archetype, then pick the strongest contrast with a visual you can actually make.",
        "- Write three titles, one thumbnail concept and the expectation contract before production.",
        "- Never invent lane proof or performance numbers; use an explicit `no-lane-proof` object with a reason.",
        "",
        "## Format cards",
        "",
    ]
    for card in formats:
        lines += [
            f"### `{card['id']}` — {card['name']} ({card['lane']})",
            f"- {card['summary']}",
            f"- Premise: {card['premise'] or '—'}",
            f"- Length: {card['length'] or '—'}",
            f"- Devices: {card['devices'] or '—'}",
            f"- Copies get wrong: {card['copy_failure'] or '—'}",
            f"- Source: {card['source']}",
            "",
        ]
    lines += ["## Hook archetypes", ""]
    for hook in hooks["archetypes"]:
        lines += [
            f"- **{hook['id']}** — {hook['mechanism']}. Template: `{hook['template']}`",
            f"  - {hook['evidence']}",
        ]
    lines += ["", "## Story structures", ""]
    for st in structures:
        lines += [f"- **{st['id']}** ({st['name']}) — {' → '.join(st['beat_template'])}"]
    lines += ["", "## Candidate shape", "", "```json", json.dumps(candidate_schema_hint(), indent=2), "```", ""]
    text = "\n".join(lines)
    if args.out:
        Path(args.out).write_text(text + "\n", encoding="utf-8")
        print(f"Wrote ideation packet to {args.out}")
    else:
        print(text)
    return 0


def cmd_hooks(args) -> int:
    hooks = load_hooks()
    candidates = []
    for hook in hooks["archetypes"]:
        candidates.append({
            "archetype": hook["id"],
            "name": hook["name"],
            "mechanism": hook["mechanism"],
            "template": hook["template"],
            "subject": args.subject,
            "idea": args.idea,
            "line": "",
            "prompt": f"Write a {hook['name'].lower()} hook ({hook['mechanism'].lower()}) for {args.subject or 'the subject'} about {args.idea or 'the idea'}. Use the pattern {hook['template']} only as structure; name the subject and one tension in about 8-15 spoken words.",
        })
    result = {
        "schema": "vrooli.video.hook-set/v1",
        "subject": args.subject,
        "idea": args.idea,
        "format": args.format or args.format_card,
        "instruction": "Fill one line per archetype, keep the contrast between common belief and shown payoff, then choose the strongest hook with a visible first-frame companion.",
        "measured_priors": hooks.get("measured_priors", {}),
        "anti_patterns": hooks.get("anti_patterns", []),
        "candidates": candidates,
    }
    text = json.dumps(result, indent=2) + "\n"
    if args.out:
        Path(args.out).write_text(text, encoding="utf-8")
        print(f"Wrote hook candidate set to {args.out}")
    else:
        print(text, end="")
    return 0


def nonempty(value) -> bool:
    if isinstance(value, str):
        return bool(value.strip())
    if isinstance(value, list):
        return len(value) > 0
    if isinstance(value, dict):
        return len(value) > 0
    return value is not None


def evaluate_candidate(record: dict) -> dict:
    errors: list[str] = []
    warnings: list[str] = []
    if not isinstance(record, dict):
        return {"ok": False, "eligible": False, "errors": ["candidate must be a JSON object"], "warnings": [], "score": None}
    if record.get("schema") != "vrooli.video.candidate/v1":
        errors.append("schema must be vrooli.video.candidate/v1")
    for field in ["id", "title", "lane", "format_card", "fit_note", "our_difference"]:
        if not nonempty(record.get(field)):
            errors.append(f"{field} is required")
    runtime = record.get("runtime_seconds")
    if not isinstance(runtime, (int, float)) or runtime <= 0:
        errors.append("runtime_seconds must be positive")
    bricks = record.get("bricks") or {}
    if not isinstance(bricks, dict):
        errors.append("bricks must be an object")
        bricks = {}
    for brick in ["topic", "angle", "hook", "story_structure", "visual_format", "key_visuals", "audio"]:
        if not nonempty(bricks.get(brick)):
            errors.append(f"bricks.{brick} is required")
    if nonempty(bricks.get("story_structure")):
        ids = {s["id"] for s in load_structures()}
        if bricks["story_structure"] not in ids:
            errors.append(f"bricks.story_structure must be one of {', '.join(sorted(ids))}")
    # Format card must exist in either lane cards or production formats.
    known_cards = {c["id"] for c in load_lane_formats()}
    try:
        import video_registry
        known_cards |= {f["id"] for f in video_registry.load_formats()}
    except Exception:
        pass
    if nonempty(record.get("format_card")) and record["format_card"] not in known_cards:
        errors.append(f"format_card {record['format_card']!r} is not a known lane or format card")
    # Proof must be concrete or an honest no-lane-proof note.
    proof = record.get("proof")
    proof_count = 0
    if isinstance(proof, list):
        proof_count = len(proof)
        if not proof:
            errors.append("proof list must not be empty (or use a no-lane-proof object)")
        for index, row in enumerate(proof):
            if not isinstance(row, dict) or not nonempty(row.get("source")):
                errors.append(f"proof[{index}] needs a source")
                continue
            ratio, views = row.get("ratio"), row.get("views")
            if not isinstance(ratio, (int, float)) and not isinstance(views, (int, float)) and not nonempty(row.get("note")):
                errors.append(f"proof[{index}] needs ratio, views or a note")
            if isinstance(ratio, (int, float)) and ratio >= 50 and isinstance(views, (int, float)) and views < 200000:
                warnings.append(f"proof[{index}]: ratio {ratio} has under 200,000 views; check absolute views")
    elif isinstance(proof, dict):
        if proof.get("kind") != "no-lane-proof" or not nonempty(proof.get("reason")):
            errors.append("proof object must be {kind:'no-lane-proof', reason:'...'}")
        else:
            warnings.append(f"no lane proof claimed: {proof['reason']}")
    else:
        errors.append("proof is required (list of proof rows or no-lane-proof object)")
    checks = record.get("checks") or {}
    if not isinstance(checks, dict):
        errors.append("checks must be an object")
        checks = {}
    failed_checks = []
    for name in ["novelty", "fit", "proof", "packageable", "feasible", "safe"]:
        if not isinstance(checks.get(name), bool):
            errors.append(f"checks.{name} must be true or false")
        elif checks[name] is not True:
            failed_checks.append(name)
    if failed_checks:
        errors.append("candidate fails checks: " + ", ".join(failed_checks))
    package = record.get("package") or {}
    if not isinstance(package, dict):
        errors.append("package must be an object")
        package = {}
    titles = package.get("titles") or []
    if not isinstance(titles, list) or len(titles) < 3:
        errors.append("package.titles needs at least 3 candidates")
        titles = titles if isinstance(titles, list) else []
    for index, title in enumerate(titles):
        if not isinstance(title, str) or not title.strip():
            errors.append(f"package.titles[{index}] is empty")
            continue
        if len(title) > 100:
            errors.append(f"package.titles[{index}] is {len(title)} characters; hard limit is 100")
        elif len(title) > 55:
            warnings.append(f"package.titles[{index}] hook may truncate after 55 characters")
    conceptual = package.get("thumbnail_concept")
    if not isinstance(conceptual, dict) or not conceptual:
        errors.append("package.thumbnail_concept must describe the concept")
    else:
        elements = conceptual.get("elements")
        if isinstance(elements, list) and len(elements) > 3:
            warnings.append("thumbnail concept lists more than 3 elements; mobile legibility drops")
        if titles and isinstance(elements, list):
            title_words = {w.lower().strip(".,!?") for w in " ".join(titles[:1]).split() if len(w) > 3}
            concept_words = {str(e).lower().strip(".,!?") for e in elements}
            if title_words and title_words <= concept_words:
                warnings.append("thumbnail concept repeats the title instead of adding information")
    expectation = package.get("expectation") or []
    if not isinstance(expectation, list) or not expectation:
        errors.append("package.expectation needs the promised object/number/setting/stakes")
    demand = record.get("demand") or {}
    stems = demand.get("stems") if isinstance(demand, dict) else None
    if not isinstance(stems, list) or not stems or any(not nonempty(s) for s in stems):
        errors.append("demand.stems needs at least one non-empty demand stem")
    chosen = record.get("chosen_hook") or {}
    if not isinstance(chosen, dict):
        errors.append("chosen_hook must be an object")
        chosen = {}
    hook_ids = {h["id"] for h in load_hooks()["archetypes"]}
    if not nonempty(chosen.get("archetype")):
        errors.append("chosen_hook.archetype is required")
    elif chosen["archetype"] not in hook_ids:
        errors.append(f"chosen_hook.archetype must be one of {', '.join(sorted(hook_ids))}")
    if not nonempty(chosen.get("line")):
        errors.append("chosen_hook.line is required")
    shortlist = record.get("shortlist") or {}
    score = None
    if not isinstance(shortlist, dict):
        errors.append("shortlist must be an object")
        shortlist = {}
    for key in ["excitement", "confidence", "effort"]:
        value = shortlist.get(key)
        if not isinstance(value, (int, float)) or not (1 <= value <= 5):
            errors.append(f"shortlist.{key} must be a number from 1 to 5")
    if not errors or all(isinstance(shortlist.get(k), (int, float)) for k in ["excitement", "confidence", "effort"]):
        try:
            score = round((float(shortlist.get("excitement", 0)) * float(shortlist.get("confidence", 0))) / max(float(shortlist.get("effort", 1)), 0.01), 2)
        except (TypeError, ValueError, ZeroDivisionError):
            score = None
    ok = not errors
    return {
        "ok": ok,
        "eligible": ok,
        "candidate_id": record.get("id"),
        "title": record.get("title"),
        "lane": record.get("lane"),
        "format_card": record.get("format_card"),
        "proof_count": proof_count,
        "score": score,
        "errors": errors,
        "warnings": warnings,
    }


def cmd_validate(args) -> int:
    path = Path(args.candidate).resolve()
    try:
        record = json.loads(path.read_text(encoding="utf-8"))
    except FileNotFoundError:
        raise IdeationError(f"candidate not found: {path}") from None
    except json.JSONDecodeError as error:
        raise IdeationError(f"{path}: {error}") from None
    result = evaluate_candidate(record)
    if args.json:
        print(json.dumps(result, indent=2))
    else:
        for error in result["errors"]:
            print(f"ERROR {error}")
        for warning in result["warnings"]:
            print(f"WARN  {warning}")
        print(f"Result: {'PASS' if result['ok'] else 'FAIL'} (score {result['score']})")
    return 0 if result["ok"] else 1


def cmd_table(args) -> int:
    directory = Path(args.directory).resolve()
    files = sorted(directory.glob("*.json")) if directory.is_dir() else [directory]
    rows = []
    for path in files:
        try:
            record = json.loads(path.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError) as error:
            rows.append({"file": path.name, "ok": False, "errors": [str(error)], "score": None})
            continue
        result = evaluate_candidate(record)
        result["file"] = path.name
        rows.append(result)
    rows.sort(key=lambda row: (-(row.get("score") or -1), row.get("candidate_id") or row.get("file") or ""))
    lines = [
        "| Rank | Candidate | Lane | Format | Score | Status | Warnings |",
        "|---:|---|---|---|---:|---|---|",
    ]
    for index, row in enumerate(rows, 1):
        status = "eligible" if row.get("eligible") else "blocked"
        lines.append(
            f"| {index} | {row.get('title') or row.get('candidate_id') or row.get('file')} | {row.get('lane') or ''} | "
            f"{row.get('format_card') or ''} | {row.get('score') if row.get('score') is not None else '—'} | {status} | "
            f"{len(row.get('warnings', []))} |"
        )
    print("\n".join(lines))
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="cmd", required=True)

    p = sub.add_parser("new", help="Write a candidate scaffold")
    p.add_argument("--id")
    p.add_argument("--title")
    p.add_argument("--lane")
    p.add_argument("--format-card")
    p.add_argument("--subject")
    p.add_argument("--out")
    p.set_defaults(func=cmd_new)

    p = sub.add_parser("packet", help="Generate an ideation packet for a lane/format")
    p.add_argument("--lane", default="all")
    p.add_argument("--format-card")
    p.add_argument("--out")
    p.add_argument("--json", action="store_true")
    p.set_defaults(func=cmd_packet)

    p = sub.add_parser("hooks", help="Generate the six-archetype hook candidate set")
    p.add_argument("--subject", required=True)
    p.add_argument("--idea", required=True)
    p.add_argument("--format")
    p.add_argument("--format-card")
    p.add_argument("--out")
    p.set_defaults(func=cmd_hooks)

    p = sub.add_parser("validate", help="Validate one candidate")
    p.add_argument("candidate")
    p.add_argument("--json", action="store_true")
    p.set_defaults(func=cmd_validate)

    p = sub.add_parser("table", help="Rank candidate files in a directory")
    p.add_argument("directory")
    p.set_defaults(func=cmd_table)
    args = parser.parse_args()
    try:
        return args.func(args)
    except IdeationError as error:
        print(f"Error: {error}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
