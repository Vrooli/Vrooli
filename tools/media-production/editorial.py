#!/usr/bin/env python3
"""Compile an editorial brief into a Prose Studio narration document request."""

import argparse
import json
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
STORY_DIR = ROOT / "templates" / "video" / "craft" / "story"
FORMATS_DIR = ROOT / "templates" / "video" / "formats"
HOOKS_FILE = ROOT / "templates" / "video" / "marketing" / "hooks.json"
ALLOWED_JOINS = {"but", "therefore", "so", "and-then", "because", "meanwhile", "which-means"}


def _known_format_ids():
    ids = set()
    lane_file = STORY_DIR / "lane-formats.json"
    if lane_file.is_file():
        ids |= {c["id"] for c in json.loads(lane_file.read_text()).get("formats", [])}
    if FORMATS_DIR.is_dir():
        for path in FORMATS_DIR.glob("*.json"):
            try:
                ids.add(json.loads(path.read_text())["id"])
            except Exception:
                pass
    return ids


def _known_structure_ids():
    path = STORY_DIR / "structures.json"
    if not path.is_file():
        return set()
    return {s["id"] for s in json.loads(path.read_text()).get("structures", [])}


def _hook_ids():
    if not HOOKS_FILE.is_file():
        return set()
    return {h["id"] for h in json.loads(HOOKS_FILE.read_text()).get("archetypes", [])}


def compile_script(brief):
    """Compile a v4 brief into the canonical `vrooli.media.script/v1` record."""
    if brief.get("schema") not in (None, "vrooli.media.script/v1", "vrooli.video.brief/v1"):
        raise ValueError("brief schema must be vrooli.video.brief/v1 when set")
    format_id = str(brief.get("format") or "").strip()
    if not format_id:
        raise ValueError("format is required (a lane or format record id)")
    known_formats = _known_format_ids()
    if known_formats and format_id not in known_formats:
        raise ValueError(f"unknown format {format_id!r}; add a lane format or production format record first")
    runtime = brief.get("runtime_seconds", brief.get("runtime_s"))
    if not isinstance(runtime, (int, float)) or runtime <= 0:
        raise ValueError("runtime_s/runtime_seconds must be a positive number")
    basis = str(brief.get("runtime_basis") or "").strip()
    if not basis:
        raise ValueError("runtime_basis is required (the card's band or a stated reason)")
    structure = str(brief.get("structure") or "").strip()
    if not structure:
        raise ValueError("structure is required")
    known_structures = _known_structure_ids()
    if known_structures and structure not in known_structures:
        raise ValueError(f"unknown structure {structure!r}; use one of {', '.join(sorted(known_structures))}")
    hook = brief.get("hook")
    if not isinstance(hook, dict):
        raise ValueError("hook object with archetype and line is required")
    archetype = str(hook.get("archetype") or "").strip()
    line = str(hook.get("line") or "").strip()
    if not archetype or not line:
        raise ValueError("hook.archetype and hook.line are required")
    known_hooks = _hook_ids()
    if known_hooks and archetype not in known_hooks:
        raise ValueError(f"unknown hook archetype {archetype!r}; use one of {', '.join(sorted(known_hooks))}")
    subject = str(brief.get("subject") or hook.get("subject") or "").strip()
    if not subject:
        raise ValueError("subject is required (top-level or hook.subject)")
    raw_beats = brief.get("beats")
    if not isinstance(raw_beats, list) or len(raw_beats) < 2:
        raise ValueError("at least two beats are required")
    beats = []
    for index, beat in enumerate(raw_beats, 1):
        if not isinstance(beat, dict):
            raise ValueError(f"beat {index} must be an object")
        text = str(beat.get("text") or beat.get("story") or "").strip()
        if not text:
            raise ValueError(f"beat {index} needs text/story")
        join = str(beat.get("join") or "").strip().lower()
        if join not in ALLOWED_JOINS:
            raise ValueError(f"beat {index} needs a declared join in {sorted(ALLOWED_JOINS)}")
        entry = {"text": text, "join": join}
        for field in ("intent", "role"):
            if beat.get(field):
                entry[field] = beat[field]
        beats.append(entry)
    ending = brief.get("ending")
    if not isinstance(ending, dict):
        raise ValueError("ending object is required")
    mode = ending.get("mode", "standalone")
    if mode not in {"standalone", "continuation"}:
        raise ValueError("Ending mode must be standalone or continuation")
    payoff = str(ending.get("payoff") or "").strip()
    if not payoff:
        raise ValueError("The opening promise needs a payoff")
    continuation = str(ending.get("next_question") or "").strip()
    if (mode == "continuation") != bool(continuation):
        raise ValueError("Supply a next question only for a continuation")
    action = ending.get("engagement", {}) or {}
    kind = action.get("kind", "none")
    prompt = str(action.get("prompt") or "").strip()
    if kind not in {"none", "predict", "comment", "follow"} or (kind != "none") != bool(prompt):
        raise ValueError("Engagement needs a supported kind and matching prompt")
    if kind == "comment" and brief.get("comments_enabled") is not True:
        raise ValueError("Comment prompts require confirmed comment availability")
    package = brief.get("package")
    if not isinstance(package, dict):
        raise ValueError("package is required (titles, thumbnail, expectation) before production")
    if len(package.get("titles") or []) < 3:
        raise ValueError("package.titles needs at least three candidate titles")
    if not isinstance(package.get("thumbnail") or package.get("thumbnail_concept"), dict) or not (package.get("thumbnail") or package.get("thumbnail_concept")):
        raise ValueError("package.thumbnail concept is required")
    expectation = package.get("expectation")
    if not isinstance(expectation, list) or not expectation:
        raise ValueError("package.expectation is required")

    def count_words(text):
        return len(re.findall(r"[A-Za-z0-9']+", str(text or "")))

    words = brief.get("words")
    if not isinstance(words, (int, float)) or words <= 0:
        words = count_words(line) + sum(count_words(b["text"]) for b in beats) + count_words(payoff)
    record = {
        "schema": "vrooli.media.script/v1",
        "id": brief.get("id") or brief.get("title") or "script",
        "title": brief.get("title") or brief.get("id") or format_id,
        "format": format_id,
        "structure": structure,
        "runtime_seconds": float(runtime),
        "runtime_basis": basis,
        "words": int(words),
        "subject": subject,
        "hook": {"archetype": archetype, "line": line, **({"device": hook["device"]} if hook.get("device") else {}), "subject": subject},
        "beats": beats,
        "ending": {"mode": mode, "payoff": payoff, **({"next_question": continuation} if continuation else {})},
        "package": {
            "titles": package.get("titles"),
            "thumbnail": package.get("thumbnail") or package.get("thumbnail_concept"),
            "expectation": expectation,
        },
    }
    if brief.get("format_card"):
        record["format_card"] = brief["format_card"]
    if brief.get("ad_format"):
        record["ad_format"] = brief["ad_format"]
    return record


def sentence(prefix, value):
    value = value.strip()
    if not value:
        raise ValueError(f"Missing {prefix}")
    suffix = "" if value.endswith((".", "?", "!")) else "."
    return f"{prefix} {value}{suffix}"


def compile_request(brief):
    ending = brief["ending"]
    mode = ending["mode"]
    if mode not in {"standalone", "continuation"}:
        raise ValueError("Ending mode must be standalone or continuation")
    payoff = ending["payoff"].strip()
    if not payoff:
        raise ValueError("The opening promise needs a payoff")
    continuation = ending.get("next_question", "").strip()
    if (mode == "continuation") != bool(continuation):
        raise ValueError("Supply a next question only for a continuation")
    action = ending.get("engagement", {})
    kind = action.get("kind", "none")
    prompt = action.get("prompt", "").strip()
    if kind not in {"none", "predict", "comment", "follow"} or (kind != "none") != bool(prompt):
        raise ValueError("Engagement needs a supported kind and matching prompt")
    if kind == "comment" and brief.get("comments_enabled") is not True:
        raise ValueError("Comment prompts require confirmed comment availability")

    outline = []
    for beat in brief["beats"]:
        summary = f"{brief['voice_and_audience']} {beat['story']}"
        if "learning" in beat:
            learning = beat["learning"]
            summary += " " + sentence("Viewer should learn:", learning["claim"])
            summary += " " + sentence("Show this through:", learning["visual_evidence"])
            if learning.get("prediction"):
                summary += " " + sentence("Let the viewer predict before showing the result:", learning["prediction"])
        if "evidence" in beat:
            evidence = beat["evidence"]
            for field, label in (
                ("anchor", "Source anchor for editors (leave unspoken):"),
                ("verified_claim", "State only this source-supported claim:"),
                ("scope", "Keep this distinction explicit:"),
                ("visual_check", "Time the passage against this visible evidence:"),
            ):
                summary += " " + sentence(label, evidence[field])
            summary += " Preserve supplied numerical values and the direction of any implication or bound."
        outline.append(dict(intent=beat["intent"], summary=summary, target_words=beat["target_words"]))
    ending_parts = [sentence("Resolve the opening promise:", payoff)]
    if continuation:
        ending_parts.append(sentence("After that payoff, set up a concrete next experiment:", continuation))
    if prompt:
        ending_parts.append(sentence("Include this engagement prompt naturally:", prompt))
    outline.append(dict(intent="Ending", summary=" ".join([brief["voice_and_audience"], *ending_parts]), target_words=ending["target_words"]))
    targets = [beat["target_words"] for beat in outline]
    if not 2 <= len(outline) <= 8 or any(type(target) is not int or target < 1 for target in targets) or sum(targets) > 900:
        raise ValueError("The narration profile needs 2–8 beats, positive integer targets, and at most 900 words")
    return {"document": {"id": brief["id"], "title": brief["title"],
                         "profile_key": "prose-studio/video-narration-local",
                         "outline": outline}}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("brief", type=Path)
    parser.add_argument("--script-record", action="store_true", help="Emit a vrooli.media.script/v1 record instead of the narration request")
    parser.add_argument("--out", type=Path, help="Write the JSON result to this path")
    args = parser.parse_args()
    brief = json.loads(args.brief.read_text())
    result = compile_script(brief) if args.script_record else compile_request(brief)
    text = json.dumps(result, indent=2) + "\n"
    if args.out:
        args.out.write_text(text, encoding="utf-8")
    else:
        print(text, end="")
