#!/usr/bin/env python3
"""Plan a long-form episode: scaled beats, narration budget and a citation appendix.

The short-form storyboard tool caps at 180 s, so nothing in the pipeline could even
*plan* the long-form educational films the studio is for. This is that planning layer.
It takes a mixed production plan (`studio_plan.py`) and the chosen format's beat
structure and produces a whole episode:

- **sections** — the format's beats (cold-open … payoff) scaled to the target runtime,
  contiguous and summing exactly to the runtime, each with a narration word budget and a
  shot budget;
- **claims** — one citation slot per beat. A factual/educational film must ship with
  cited research for fact-checking, so any claim with text must carry a source; the gate
  (`validate`) refuses an uncited claim.
- **assets** — the sourcing/rights checklist the film inherits from its sources.

Nothing here renders or publishes; it produces the episode brief and the fact-check
companion a producer or agent acts on.

Usage:
    python3 tools/media-production/episode_plan.py plan --channel pbs-space-time --topic "why time slows near mass" --out ep.json
    python3 tools/media-production/episode_plan.py plan --kit archival-documentary --runtime 1200 --json
    python3 tools/media-production/episode_plan.py validate ep.json
"""
from __future__ import annotations

import argparse
import json
import math
import sys
from pathlib import Path
from typing import Any

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import studio_plan  # noqa: E402  (sibling tool, the decision tree)

SCHEMA = "vrooli.video.episode-plan/v1"
DEFAULT_WPM = 150            # educational narration pace
TARGET_SHOT_SECONDS = 8.0    # long-form shots hold longer than short-form cuts
FALLBACK_STRUCTURE = [
    {"role": "cold-open", "seconds": [0, 30],
     "guidance": "Open on the concrete thing doing something surprising; name the question, not the topic."},
    {"role": "context", "seconds": [30, 240],
     "guidance": "Give the viewer the ordinary picture they already hold, then show where it breaks."},
    {"role": "turn", "seconds": [240, 480],
     "guidance": "The move that reframes the question; one drawn metaphor, not a bullet list."},
    {"role": "develop", "seconds": [480, 720],
     "guidance": "Work the idea on a second, different case so it stops looking like a special case."},
    {"role": "payoff", "seconds": [720, 840],
     "guidance": "State what is now settled, what remains open, and why it matters."},
    {"role": "close", "seconds": [840, 900],
     "guidance": "End on honest consequence; no summary slide, no page chrome."},
]


class PlanError(Exception):
    pass


def _scale_sections(structure: list[dict], runtime: int) -> list[dict]:
    """Scale a format's beat structure to the target runtime, contiguous and exact."""
    beats = [(s.get("role", "beat"), (s.get("seconds") or [0, 0])[:2], s.get("guidance", "")) for s in structure]
    beats = [(role, secs, guide) for role, secs, guide in beats if isinstance(secs, list) and len(secs) == 2]
    if len(beats) < 3:
        beats = [(s["role"], s["seconds"], s["guidance"]) for s in FALLBACK_STRUCTURE]
    span = float(beats[-1][1][1] - beats[0][1][0]) or float(runtime)
    origin = float(beats[0][1][0])
    sections = []
    for i, (role, secs, guide) in enumerate(beats):
        start = (secs[0] - origin) / span * runtime
        end = (secs[1] - origin) / span * runtime
        sections.append({
            "role": role,
            "start_seconds": round(start, 2),
            "end_seconds": round(end, 2),
            "guidance": guide,
        })
    # Pin exact contiguity: 0 .. runtime with no drift.
    sections[0]["start_seconds"] = 0.0
    for i in range(1, len(sections)):
        sections[i]["start_seconds"] = sections[i - 1]["end_seconds"]
    sections[-1]["end_seconds"] = float(runtime)
    for section in sections:
        secs = section["end_seconds"] - section["start_seconds"]
        section["duration_seconds"] = round(secs, 2)
        section["narration_words"] = int(math.ceil(secs / 60.0 * DEFAULT_WPM))
        section["shots"] = _subdivide(section["start_seconds"], section["end_seconds"])
        section["shot_budget"] = len(section["shots"])
    return sections


def _subdivide(start: float, end: float) -> list[dict]:
    """Split a long beat into contiguous shots that satisfy the short-form shot limits."""
    span = end - start
    count = max(1, int(math.ceil(span / TARGET_SHOT_SECONDS)))
    step = span / count
    shots = []
    for i in range(count):
        s = start + i * step
        e = start + (i + 1) * step
        shots.append({"index": i + 1, "start_seconds": round(s, 2),
                      "end_seconds": round(e, 2), "duration_seconds": round(e - s, 2)})
    shots[0]["start_seconds"] = round(start, 2)
    shots[-1]["end_seconds"] = round(end, 2)
    return shots


def compose(channel: str | None = None, kit: str | None = None, visual: str | None = None,
            caption: str | None = None, topic: str = "", runtime: int | None = None,
            seed: int = 1) -> dict:
    plan = studio_plan.compose(channel=channel, kit=kit, visual=visual, caption=caption,
                               topic=topic, seed=seed)
    format_key = plan["spine"]["format"]
    fmt = studio_plan.load_formats().get(format_key, {})
    band = fmt.get("runtime_seconds") or {}
    lo = int(band.get("min") or plan["runtime_seconds"]["min"] or 60)
    hi = int(band.get("max") or plan["runtime_seconds"]["max"] or lo)
    if runtime:
        target = min(max(int(runtime), lo), hi)
    else:
        target = int(plan["runtime_seconds"]["default"] or band.get("default") or lo)
        target = min(max(target, lo), hi)

    structure = fmt.get("structure") or []
    sections = _scale_sections(structure, target)
    shot_budget = sum(s["shot_budget"] for s in sections)
    narration_words = sum(s["narration_words"] for s in sections)

    claims = [{
        "id": f"claim-{i + 1}",
        "section": section["role"],
        "text": "",
        "citation": "",
        "status": "needs-source",
    } for i, section in enumerate(sections)]

    assets = {
        "rights": "every asset (clip, still, screenshot, music) needs a provenance and rights note before it reaches the timeline",
        "sourcing": [c for c in plan["capabilities"] if c in {"sourcing", "capture", "broll"}],
        "adapters": plan["adapters"],
    }

    episode = {
        "schema": SCHEMA,
        "topic": topic,
        "seed": seed,
        "runtime_seconds": {
            "target": target,
            "min": lo,
            "max": hi,
        },
        "words_per_minute": DEFAULT_WPM,
        "narration_words": narration_words,
        "shot_budget": shot_budget,
        "spine": plan["spine"],
        "look": plan["look"],
        "captions": plan["captions"],
        "packaging": plan["packaging"],
        "research": plan["research"],
        "capabilities": plan["capabilities"],
        "adapters": plan["adapters"],
        "mix": plan["mix"],
        "clone_risk": plan["clone_risk"],
        "copy_without": plan["copy_without"],
        "sections": sections,
        "claims": claims,
        "assets": assets,
    }
    episode["handoff"] = _handoff(episode)
    return episode


def _handoff(ep: dict) -> str:
    rt = ep["runtime_seconds"]
    lines = []
    lines.append(f"Long-form episode on: {ep.get('topic') or '<topic>'} — target {rt['target']}s "
                 f"({rt['target'] // 60}m{rt['target'] % 60:02d}s), band {rt['min']}-{rt['max']}s.")
    lines.append(f"Format: {ep['spine']['format']} ({ep['spine']['format_name']}) | "
                 f"Spine: {ep['spine']['source_id']} | Look: {ep['look']['source_id']} ({ep['look']['style']}) | "
                 f"Captions: {ep['captions']['source_id']}")
    lines.append(f"Narration budget: ~{ep['narration_words']} words at {ep['words_per_minute']} wpm; "
                 f"shot budget: ~{ep['shot_budget']} shots (beats hold longer than shorts).")
    lines.append("")
    lines.append("Beats:")
    for s in ep["sections"]:
        lines.append(f"  [{s['start_seconds']:>5.0f}-{s['end_seconds']:>5.0f}s] {s['role']:<16} "
                     f"~{s['narration_words']} words / ~{s['shot_budget']} shots — {s['guidance']}")
    lines.append("")
    lines.append("Cited research (this ships WITH the film for fact-checking):")
    lines.append("  Every factual claim gets a source. Fill each claim slot, then run "
                 "`episode_plan.py validate`; an uncited claim fails the gate.")
    lines.append(f"  Slots: {', '.join(c['id'] for c in ep['claims'])}")
    lines.append("")
    if ep["copy_without"]:
        lines.append(f"Fair use ({ep['clone_risk']} clone risk). Never: " + "; ".join(ep["copy_without"]))
    else:
        lines.append(f"Fair use ({ep['clone_risk']} clone risk).")
    lines.append("")
    lines.append("Next: fill the beat scripts to the word budget, source every claim and asset, then build each "
                 "beat's shots (already timed in `sections[].shots`) into the film folder, render the master with a "
                 "receipt, and ask the operator for an exact-version review.")
    return "\n".join(lines)


def validate(doc: dict) -> list[str]:
    errors: list[str] = []
    if doc.get("schema") != SCHEMA:
        errors.append(f"schema must be {SCHEMA!r}")
    rt = doc.get("runtime_seconds") or {}
    target = rt.get("target")
    sections = doc.get("sections") or []
    if not isinstance(target, (int, float)) or target <= 0:
        errors.append("runtime_seconds.target must be a positive number")
    if len(sections) < 3:
        errors.append("an episode needs at least 3 beats")
    last_end = 0.0
    for i, section in enumerate(sections):
        start = section.get("start_seconds")
        end = section.get("end_seconds")
        if not isinstance(start, (int, float)) or not isinstance(end, (int, float)):
            errors.append(f"section {i}: missing start/end seconds")
            continue
        if i == 0 and abs(start) > 1e-6:
            errors.append(f"section {i}: must start at 0")
        if abs(start - last_end) > 1e-6:
            errors.append(f"section {i} ({section.get('role')}): starts at {start}, previous ended at {last_end}")
        if end <= start:
            errors.append(f"section {i} ({section.get('role')}): end {end} <= start {start}")
        shots = section.get("shots") or []
        if not shots:
            errors.append(f"section {i} ({section.get('role')}): no shots")
        shot_cursor = start
        for j, shot in enumerate(shots):
            ss, se = shot.get("start_seconds"), shot.get("end_seconds")
            if not isinstance(ss, (int, float)) or not isinstance(se, (int, float)):
                errors.append(f"section {i} shot {j}: missing seconds")
                continue
            if abs(ss - shot_cursor) > 1e-6:
                errors.append(f"section {i} shot {j}: starts at {ss}, previous ended at {shot_cursor}")
            if se - ss > 12.001:
                errors.append(f"section {i} shot {j}: duration {se - ss:.2f}s exceeds the 12s shot limit")
            if se - ss < 0.799:
                errors.append(f"section {i} shot {j}: duration {se - ss:.2f}s is below the 0.8s shot floor")
            shot_cursor = se
        if shots and isinstance(end, (int, float)) and abs(shot_cursor - end) > 1e-6:
            errors.append(f"section {i} ({section.get('role')}): shots end at {shot_cursor}, section ends at {end}")
        last_end = end
    if isinstance(target, (int, float)) and abs(last_end - target) > 0.5:
        errors.append(f"sections end at {last_end}, but runtime target is {target}")
    fmt = studio_plan.load_formats().get((doc.get("spine") or {}).get("format", ""), {})
    band = fmt.get("runtime_seconds") or {}
    if isinstance(target, (int, float)) and band:
        if not (band.get("min", 0) <= target <= band.get("max", target)):
            errors.append(f"runtime {target} is outside the format band {band.get('min')}-{band.get('max')}")
    educational = bool((doc.get("research") or {}).get("citations"))
    for claim in doc.get("claims") or []:
        if claim.get("text") and not (claim.get("citation") or "").strip():
            errors.append(f"claim {claim.get('id')}: has text but no citation (fact-check gate)")
    if educational and not (doc.get("claims") or []):
        errors.append("an educational episode must carry a citation appendix (claims[])")
    return errors


def validation_errors() -> list[str]:
    """Compose and validate a long-form episode for every source; [] means clean."""
    errors: list[str] = []
    sources = [(c.get("id"), c) for c in studio_plan.load_channels()] + \
              [(k.get("id"), k) for k in studio_plan.load_kits()]
    for sid, _ in sources:
        found = studio_plan.find_anchor(sid)
        if not found:
            continue
        try:
            episode = compose(channel=sid if found[1] == "channel" else None,
                              kit=sid if found[1] == "kit" else None, seed=1)
        except Exception as error:  # noqa: BLE001
            errors.append(f"episode plan {sid}: {error}")
            continue
        for problem in validate(episode):
            errors.append(f"episode plan {sid}: {problem}")
    return errors


def cmd_plan(args) -> int:
    episode = compose(channel=args.channel, kit=args.kit, visual=args.visual, caption=args.caption,
                      topic=args.topic, runtime=args.runtime, seed=args.seed)
    if args.out:
        Path(args.out).write_text(json.dumps(episode, indent=2), encoding="utf-8")
        if not args.json:
            print(f"wrote {args.out}")
    if args.json:
        print(json.dumps(episode, indent=2))
    elif not args.out:
        print(episode["handoff"])
    return 0


def cmd_validate(args) -> int:
    try:
        doc = json.loads(Path(args.episode).read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as error:
        print(f"error: {error}", file=sys.stderr)
        return 2
    errors = validate(doc)
    if args.json:
        print(json.dumps({"ok": not errors, "errors": errors}, indent=2))
        return 1 if errors else 0
    if errors:
        print(f"FAIL: {len(errors)} problem(s)")
        for error in errors:
            print(f"  - {error}")
        return 1
    substantive = sum(1 for c in doc.get("claims", []) if c.get("text"))
    print(f"ok: {len(doc.get('sections', []))} beats, {doc['runtime_seconds']['target']}s, "
          f"{substantive} cited claim(s)")
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="cmd", required=True)

    p_plan = sub.add_parser("plan", help="Compose a long-form episode plan")
    group = p_plan.add_mutually_exclusive_group(required=True)
    group.add_argument("--channel", help="Spine reference channel id")
    group.add_argument("--kit", help="Spine production kit id")
    p_plan.add_argument("--visual", help="Look source (style id, or channel/kit id); auto-mixed when omitted")
    p_plan.add_argument("--caption", help="Caption kit id")
    p_plan.add_argument("--topic", default="")
    p_plan.add_argument("--runtime", type=int, help="Target runtime in seconds (clamped to the format band)")
    p_plan.add_argument("--seed", type=int, default=1)
    p_plan.add_argument("--out", help="Write the episode plan JSON here")
    p_plan.add_argument("--json", action="store_true")
    p_plan.set_defaults(func=cmd_plan)

    p_validate = sub.add_parser("validate", help="Validate an episode plan (contiguity, band, citation gate)")
    p_validate.add_argument("episode")
    p_validate.add_argument("--json", action="store_true")
    p_validate.set_defaults(func=cmd_validate)

    args = parser.parse_args()
    try:
        return args.func(args)
    except studio_plan.PlanError as error:
        print(f"error: {error}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
