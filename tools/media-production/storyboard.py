#!/usr/bin/env python3
"""Storyboard engine for multi-shot video: validate, scaffold and compile.

A storyboard is the missing planning layer between a format record and an HTML
film. It pins exact shot timings, roles, visual intent, voice, sound, joins,
claims and packaging so a production can make a multi-shot film of any runtime
instead of one repeated card.

Commands:
  validate <storyboard.json> [--json]
  new --format <key> --title <title> --duration <s> [--seed N] [--out file]
  compile <storyboard.json> --out <dir> [--json]

The compiled output is an animated animatic (`index.html`) plus machine-readable
`shots.json`, `captions.json` and a human-readable `storyboard.md`. A producer can
render the animatic as previs or use the exact timings and captions as the
skeleton of a final pixel-crafted composition.

Storyboards are launchpads: replace defaults, add motion devices and record
stronger departures in the production snapshot.
"""
from __future__ import annotations

import argparse
import html
import json
import math
import re
import shutil
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
RULES_FILE = ROOT / "templates" / "video" / "craft" / "story" / "storyboard-rules.json"
STRUCTURES_FILE = ROOT / "templates" / "video" / "craft" / "story" / "structures.json"
SCHEMA = "vrooli.video.storyboard/v1"
SHOT_SCHEMA = "vrooli.video.craft.storyboard-shots/v1"


class StoryboardError(Exception):
    pass


def load_rules(path: Path | None = None) -> dict:
    try:
        return json.loads((path or RULES_FILE).read_text(encoding="utf-8"))
    except FileNotFoundError:
        raise StoryboardError(f"missing storyboard rules: {path or RULES_FILE}") from None
    except json.JSONDecodeError as error:
        raise StoryboardError(f"{path or RULES_FILE}: {error}") from None


def load_format(format_key: str) -> dict:
    local = str(Path(__file__).resolve().parent)
    if local not in sys.path:
        sys.path.insert(0, local)
    import video_registry as vr
    for item in vr.load_formats():
        if item["id"] == format_key:
            return item
    raise StoryboardError(f"unknown format {format_key!r}; run video_registry.py list to see ids")


def load_structure_ids() -> set[str]:
    try:
        doc = json.loads(STRUCTURES_FILE.read_text(encoding="utf-8"))
        return {row["id"] for row in doc.get("structures", []) if row.get("id")}
    except (FileNotFoundError, json.JSONDecodeError):
        return set()


def role_class(role: str, rules: dict) -> str:
    low = (role or "").lower()
    for klass, tokens in (rules.get("roles", {}).get("class_map") or {}).items():
        if any(token in low for token in tokens):
            return klass
    # Fall back to craft classification for unknown custom role names.
    local = str(Path(__file__).resolve().parent)
    if local not in sys.path:
        sys.path.insert(0, local)
    import video_craft
    return video_craft.classify_role(low)


def voice_text(shot: dict) -> str:
    voice = shot.get("voice")
    if isinstance(voice, str):
        return voice.strip()
    if isinstance(voice, dict):
        return str(voice.get("line") or "").strip()
    return ""


def headline_text(shot: dict) -> str:
    return str(shot.get("headline") or "").strip()


def visual_field(shot: dict, key: str) -> str:
    visual = shot.get("visual")
    if not isinstance(visual, dict):
        return ""
    return str(visual.get(key) or "").strip()


def _number(value) -> float | None:
    if isinstance(value, bool):
        return None
    if isinstance(value, (int, float)):
        return float(value)
    return None


def _min_shots(runtime: float, rules: dict) -> int:
    shot_rules = rules.get("shot", {})
    if runtime < 15:
        return int(shot_rules.get("min_shots_under_15s", 3))
    if runtime < 35:
        return int(shot_rules.get("min_shots_15_to_35s", 4))
    if runtime < 55:
        return int(shot_rules.get("min_shots_35_to_55s", 6))
    return int(shot_rules.get("min_shots_over_55s", 8))


def validate_storyboard(doc: dict, rules: dict | None = None, *,
                        check_format: bool = True) -> tuple[list[str], list[str]]:
    """Return (errors, warnings) for a storyboard document."""
    rules = rules or load_rules()
    errors: list[str] = []
    warnings: list[str] = []
    if not isinstance(doc, dict):
        return ["storyboard must be a JSON object"], []

    if doc.get("schema") != SCHEMA:
        errors.append(f"schema must be {SCHEMA}")
    for field in ("id", "title", "format_key", "audience", "one_idea", "aspect_ratio", "disclosure"):
        if not isinstance(doc.get(field), str) or not doc[field].strip():
            errors.append(f"missing or empty {field}")
    if not re.match(r"^[a-z0-9]+(?:-[a-z0-9]+)*$", str(doc.get("id") or "")):
        errors.append("id must be kebab-case")

    runtime = _number(doc.get("runtime_seconds"))
    runtime_rules = rules.get("runtime", {})
    if runtime is None or runtime <= 0:
        errors.append("runtime_seconds must be a positive number")
        runtime = 0.0
    else:
        if runtime < runtime_rules.get("min_seconds", 1):
            errors.append(f"runtime_seconds {runtime:g} is shorter than {runtime_rules.get('min_seconds')}s")
        if runtime > runtime_rules.get("max_seconds", 600):
            errors.append(f"runtime_seconds {runtime:g} is longer than {runtime_rules.get('max_seconds')}s")

    fps = _number(doc.get("fps"))
    if fps is None or not (1 <= fps <= 120):
        errors.append("fps must be a number between 1 and 120")

    format_key = str(doc.get("format_key") or "").strip()
    fmt = None
    if check_format and format_key:
        try:
            fmt = load_format(format_key)
        except StoryboardError as error:
            errors.append(str(error))
    if fmt:
        bounds = fmt.get("runtime_seconds") or {}
        if runtime and bounds:
            low, high = bounds.get("min"), bounds.get("max")
            if low is not None and runtime < low:
                errors.append(f"runtime {runtime:g}s is below format {format_key} minimum {low}s")
            if high is not None and runtime > high:
                errors.append(f"runtime {runtime:g}s is above format {format_key} maximum {high}s")
        if doc.get("aspect_ratio") and fmt.get("aspect_ratios") and doc["aspect_ratio"] not in fmt["aspect_ratios"]:
            warnings.append(f"aspect_ratio {doc['aspect_ratio']} is not in format {format_key} aspects {fmt['aspect_ratios']}")

    structure_id = doc.get("story_structure")
    if structure_id:
        known = load_structure_ids()
        if known and structure_id not in known:
            errors.append(f"story_structure {structure_id!r} is not in craft/story/structures.json")
    else:
        warnings.append("story_structure is not named; record the structure the edit follows")

    shots = doc.get("shots")
    shot_rules = rules.get("shot", {})
    allowed_classes = set((rules.get("roles", {}).get("allowed_classes") or []))
    allowed_kinds = set((rules.get("visual", {}).get("allowed_kinds") or []))
    min_seconds = float(shot_rules.get("min_seconds", 0.5))
    max_seconds = float(shot_rules.get("max_seconds", 15))
    target_low, target_high = (shot_rules.get("target_seconds") or [2, 9])[:2]

    if not isinstance(shots, list) or not shots:
        errors.append("shots must be a non-empty list")
        shots = []

    ids: set[str] = set()
    classes: list[str] = []
    kinds: list[str] = []
    cursor = 0.0
    total_voice_words = 0
    prev_class = None
    streak = 0
    max_streak = int(rules.get("visual", {}).get("max_same_kind_streak", 99))

    for index, shot in enumerate(shots):
        prefix = f"shots[{index}]"
        if not isinstance(shot, dict):
            errors.append(f"{prefix}: must be an object")
            continue
        sid = str(shot.get("id") or "").strip()
        if not sid:
            errors.append(f"{prefix}: missing id")
        elif sid in ids:
            errors.append(f"{prefix}: duplicate id {sid!r}")
        else:
            ids.add(sid)
        prefix = f"shots[{sid or index}]"

        start = _number(shot.get("start_seconds"))
        end = _number(shot.get("end_seconds"))
        if start is None or end is None:
            errors.append(f"{prefix}: start_seconds and end_seconds must be numbers")
            continue
        if start < 0 or end <= start:
            errors.append(f"{prefix}: end_seconds must be greater than start_seconds")
            continue
        gap = abs(start - cursor)
        if gap > float(shot_rules.get("max_timing_gap_seconds", 0.05)):
            errors.append(f"{prefix}: starts at {start:g}s but previous shot ended at {cursor:g}s (gap/overlap {gap:.2f}s)")
        duration = end - start
        if duration < min_seconds:
            errors.append(f"{prefix}: duration {duration:.2f}s is below {min_seconds}s")
        if duration > max_seconds:
            errors.append(f"{prefix}: duration {duration:.2f}s exceeds {max_seconds}s; split the beat")
        if duration < float(target_low) or duration > float(target_high):
            warnings.append(f"{prefix}: duration {duration:.2f}s is outside target {target_low}-{target_high}s")

        role = str(shot.get("role") or "").strip()
        if not role:
            errors.append(f"{prefix}: missing role")
        klass = str(shot.get("class") or "").strip() or role_class(role, rules)
        if allowed_classes and klass not in allowed_classes:
            errors.append(f"{prefix}: class {klass!r} not in {sorted(allowed_classes)}")
        classes.append(klass)

        visual = shot.get("visual")
        if not isinstance(visual, dict):
            errors.append(f"{prefix}: visual must be an object")
            visual = {}
        kind = str(visual.get("kind") or "").strip()
        if allowed_kinds and kind not in allowed_kinds:
            errors.append(f"{prefix}: visual.kind {kind!r} must be one of {sorted(allowed_kinds)}")
        kinds.append(kind)
        if not str(visual.get("subject") or visual.get("description") or "").strip():
            errors.append(f"{prefix}: visual needs subject or description")
        if not str(visual.get("motion") or "").strip():
            warnings.append(f"{prefix}: visual.motion is not specified")
        if kind == "mixed" and not visual.get("notes"):
            warnings.append(f"{prefix}: mixed visual has no notes on what is live vs generated")

        if not headline_text(shot) and not voice_text(shot):
            errors.append(f"{prefix}: needs a headline (on-screen) or voice line")
        if index > 0 and not shot.get("join_in"):
            errors.append(f"{prefix}: join_in is required after the first shot (name the cut/transition)")

        voice = voice_text(shot)
        if voice:
            total_voice_words += len(re.findall(r"[A-Za-z0-9']+", voice))

        on_screen = shot.get("on_screen")
        if on_screen is not None and not isinstance(on_screen, (list, str)):
            errors.append(f"{prefix}: on_screen must be a string or list of strings")

        claims = shot.get("claims")
        if claims is None and shot.get("claim") is not None:
            claims = [shot.get("claim")]
        if claims is not None:
            if not isinstance(claims, list):
                claims = [claims]
            for cindex, claim in enumerate(claims):
                if isinstance(claim, str):
                    errors.append(f"{prefix}.claims[{cindex}]: claim must be an object with text and evidence")
                elif not isinstance(claim, dict):
                    errors.append(f"{prefix}.claims[{cindex}]: claim must be an object")
                else:
                    if not str(claim.get("text") or "").strip():
                        errors.append(f"{prefix}.claims[{cindex}]: missing text")
                    if not str(claim.get("evidence") or "").strip():
                        errors.append(f"{prefix}.claims[{cindex}]: missing evidence (claims must be traceable)")

        if prev_class == klass:
            streak += 1
        else:
            streak = 1
        prev_class = klass
        cursor = end

    if runtime and shots:
        if abs(cursor - runtime) > float(shot_rules.get("max_timing_gap_seconds", 0.05)):
            errors.append(f"shots end at {cursor:g}s but runtime_seconds is {runtime:g}s")

    minimum = _min_shots(runtime, rules) if runtime else 0
    if len(shots) < minimum:
        errors.append(f"{len(shots)} shot(s) is too few for a {runtime:g}s film; need at least {minimum} multi-shot beats")

    required = set((rules.get("roles", {}).get("required_classes") or []))
    present = set(classes)
    missing_roles = sorted(required - present)
    if missing_roles:
        errors.append(f"storyboard is missing required role class(es): {', '.join(missing_roles)}")
    secondary = present - required
    if len(secondary) < int(rules.get("roles", {}).get("min_secondary_classes", 1)):
        errors.append(f"storyboard needs at least {rules.get('roles', {}).get('min_secondary_classes', 1)} more role classes beyond {sorted(required)}")

    visual_rules = rules.get("visual", {})
    distinct_kinds = set(k for k in kinds if k)
    kind_need = 0
    if runtime >= 45:
        kind_need = int(visual_rules.get("min_distinct_kinds_for_45s", 3))
    elif runtime >= 15:
        kind_need = int(visual_rules.get("min_distinct_kinds_for_15s", 2))
    if len(distinct_kinds) < kind_need:
        errors.append(f"storyboard needs at least {kind_need} distinct visual kinds; found {sorted(distinct_kinds)}")
    if max_streak and streak > max_streak and len(kinds) > max_streak:
        warnings.append(f"{max_streak + 1}+ consecutive shots share class {prev_class!r}; vary the beat grammar")

    voice_rules = rules.get("voice", {})
    if total_voice_words and runtime:
        wpm = total_voice_words / runtime * 60.0
        low, high = voice_rules.get("min_wpm", 80), voice_rules.get("max_wpm", 220)
        if wpm < low or wpm > high:
            warnings.append(f"voice rate {wpm:.0f} wpm is outside the {low}-{high} wpm guidance band")
    elif not total_voice_words:
        warnings.append("storyboard has no voice lines; confirm this is a text-led film")

    package = doc.get("package")
    if not isinstance(package, dict):
        errors.append("package must be an object with titles, thumbnail and expectation")
    else:
        pkg_rules = rules.get("package", {})
        titles = package.get("titles")
        if not isinstance(titles, list) or len([t for t in titles if isinstance(t, str) and t.strip()]) < int(pkg_rules.get("min_titles", 3)):
            errors.append(f"package.titles needs at least {pkg_rules.get('min_titles', 3)} non-empty titles")
        thumb = package.get("thumbnail")
        if pkg_rules.get("require_thumbnail_concept", True):
            if not (isinstance(thumb, dict) and str(thumb.get("concept") or "").strip()) and not (isinstance(thumb, str) and thumb.strip()):
                errors.append("package.thumbnail needs a concept")
        expectation = package.get("expectation")
        if pkg_rules.get("require_expectation", True):
            if not isinstance(expectation, list) or len([e for e in expectation if str(e).strip()]) < 2:
                errors.append("package.expectation needs at least two viewer expectation lines")

    header = doc.get("header")
    if header is not None and not isinstance(header, (str, dict)):
        errors.append("header must be a string or object")
    return errors, warnings


# ---------------------------------------------------------------------------
# Scaffold from format + craft shot plan
# ---------------------------------------------------------------------------

def classify_beat_role(role: str, rules: dict) -> str:
    klass = role_class(role, rules)
    if klass == "proof" and any(token in role.lower() for token in ("context", "story", "problem", "before", "premise", "setup", "question")):
        return "context"
    return klass


def _split_beat(start: float, end: float, target: float) -> list[tuple[float, float]]:
    span = end - start
    if span <= target * 1.35:
        return [(start, end)]
    count = max(2, int(math.ceil(span / target)))
    step = span / count
    return [(start + i * step, start + (i + 1) * step if i < count - 1 else end) for i in range(count)]


def new_storyboard(format_key: str, title: str, runtime: float, *, seed: int = 1,
                   style_id: str | None = None, story_structure: str | None = None,
                   rules: dict | None = None) -> dict:
    rules = rules or load_rules()
    local = str(Path(__file__).resolve().parent)
    if local not in sys.path:
        sys.path.insert(0, local)
    import video_craft
    fmt = load_format(format_key)
    plan = video_craft.plan_format(format_key, seed=seed, runtime_seconds=runtime, style_id=style_id)
    runtime_rules = rules.get("shot", {})
    target = float((runtime_rules.get("target_seconds") or [2.5, 9])[1]) * 0.8

    kind_by_class = {
        "hook": ["type", "art", "type"],
        "context": ["type", "diagram", "art"],
        "turn": ["diagram", "type", "screen"],
        "demo": ["screen", "diagram", "art", "code", "3d", "photo"],
        "proof": ["art", "screen", "diagram", "photo"],
        "cta": ["type"],
    }
    layout_by_kind = {
        "type": ["hero-statement", "split-statement", "stat-card"],
        "diagram": ["diagram-build", "split-proof", "stacked-rows"],
        "screen": ["browser-frame", "split-proof", "stacked-cards"],
        "art": ["full-bleed", "split-proof", "grid"],
        "photo": ["full-bleed", "split-proof"],
        "3d": ["full-bleed", "split-proof"],
        "code": ["code-panel", "split-proof"],
        "video": ["full-bleed"],
        "mixed": ["split-proof"],
    }
    palette = ["#f4efe4", "#161616", "#1f4e8c", "#d83a2e", "#1f6f5c", "#f2b134"]

    shots = []
    palette_turn = 0
    for beat in plan["beats"]:
        start, end = beat["seconds"]
        for part_index, (pstart, pend) in enumerate(_split_beat(start, end, target)):
            klass = classify_beat_role(beat["role"], rules)
            kinds = kind_by_class.get(klass, ["type"])
            kind = kinds[(len(shots) + palette_turn) % len(kinds)]
            layouts = layout_by_kind.get(kind, ["hero-statement"])
            layout = layouts[(len(shots) + part_index) % len(layouts)]
            palette_turn = (palette_turn + 1) % len(palette)
            shots.append({
                "id": f"s{len(shots) + 1}",
                "role": beat["role"],
                "class": klass,
                "start_seconds": round(pstart, 3),
                "end_seconds": round(pend, 3),
                "headline": "TODO: on-screen line (<= 8 words)",
                "voice": {"line": "TODO: spoken line for this beat", "delivery": "direct, warm"},
                "visual": {
                    "kind": kind,
                    "layout": layout,
                    "subject": "TODO: concrete visual subject",
                    "description": "TODO: what changes on screen and why it proves the line",
                    "motion": f"{beat['shot_card']['move']} ({layout})",
                    "ground": palette[palette_turn % len(palette)],
                    "ink": "#f8f4ec" if palette[palette_turn % len(palette)] in ("#161616", "#1f4e8c", "#d83a2e", "#1f6f5c") else "#161616",
                },
                "join_in": None if not shots else {
                    "type": (beat.get("join_from_previous") or {}).get("id", "hard-cut-on-impact"),
                    "how": (beat.get("join_from_previous") or {}).get("how", "Hard cut on motion."),
                },
                "audio": {"music": "Original bed continues; accent the beat entry.", "sfx": "short tick or soft impact"},
                "on_screen": ["TODO: supporting on-screen label"],
            })
    # joins only exist after the first split part as well
    for index, shot in enumerate(shots):
        if index > 0 and not shot.get("join_in"):
            shot["join_in"] = {"type": "hard-cut-on-impact", "how": "Cut on motion or impact."}
    doc = {
        "schema": SCHEMA,
        "id": re.sub(r"[^a-z0-9]+", "-", title.lower()).strip("-") or f"{format_key}-storyboard",
        "title": title,
        "format_key": format_key,
        "runtime_seconds": round(float(runtime), 3),
        "aspect_ratio": (fmt.get("aspect_ratios") or ["9:16"])[0],
        "fps": 30,
        "story_structure": story_structure or "jack-mason-six",
        "audience": "TODO: exact person this film is for",
        "one_idea": "TODO: the one sentence a viewer should remember",
        "header": "TODO: persistent header lockup if the format uses one",
        "shots": shots,
        "package": {
            "titles": [title, "TODO: alternate title", "TODO: alternate title"],
            "thumbnail": {"concept": "TODO: one concrete thumbnail concept"},
            "expectation": ["TODO: what the viewer is promised", "TODO: what the film actually delivers"],
        },
        "audio_plan": {
            "voice": "TODO: narrator direction and pace",
            "music": "TODO: original or rights-cleared bed",
            "sfx": "TODO: cue palette",
            "loudness": "-14 LUFS online / -1.5 dBTP ceiling default",
        },
        "disclosure": "TODO: required AI/synthetic/affiliate disclosure in audience-facing language",
        "provenance": {
            "generated_from_format": format_key,
            "seed": seed,
            "shot_plan_source": "tools/media-production/video_craft.py",
            "note": "Scaffold from format structure and craft shot plan; fill every TODO and replace any shot that does not serve the film.",
        },
    }
    return doc


# ---------------------------------------------------------------------------
# Compile storyboard to animatic + captions + shot list
# ---------------------------------------------------------------------------

def _clean_sentence(text: str) -> str:
    return re.sub(r"\s+", " ", text).strip()


def split_caption_text(text: str, max_chars: int = 42) -> list[str]:
    text = _clean_sentence(text)
    if not text:
        return []
    pieces = re.split(r"(?<=[.?!;:])\s+", text)
    out: list[str] = []
    for piece in pieces:
        piece = piece.strip()
        if not piece:
            continue
        if len(piece) <= max_chars:
            out.append(piece)
            continue
        # split at commas or word boundaries into near-equal lines
        words = piece.split()
        if not words:
            continue
        target = min(max_chars, max(18, math.ceil(len(piece) / math.ceil(len(piece) / max_chars))))
        line = ""
        for word in words:
            candidate = (line + " " + word).strip()
            if len(candidate) > max_chars and line:
                out.append(line)
                line = word
            else:
                line = candidate
        if line:
            out.append(line)
    return out


def derive_captions(doc: dict, max_chars: int = 42) -> list[dict]:
    captions = []
    for shot in doc.get("shots", []):
        start = float(shot["start_seconds"])
        end = float(shot["end_seconds"])
        explicit = shot.get("captions")
        if isinstance(explicit, list) and explicit:
            chunks = [str(item) for item in explicit if str(item).strip()]
        else:
            spoken = voice_text(shot) or str(shot.get("caption") or "").strip() or headline_text(shot) or visual_field(shot, "caption")
            chunks = split_caption_text(spoken, max_chars=max_chars)
        if not chunks:
            continue
        total_chars = sum(max(1, len(chunk)) for chunk in chunks)
        span = end - start
        cursor = start
        for chunk_index, chunk in enumerate(chunks):
            share = span * len(chunk) / total_chars
            cue_end = end if chunk_index == len(chunks) - 1 else cursor + share
            cue = {
                "id": f"{shot['id']}-{chunk_index + 1}",
                "start": round(cursor, 3),
                "end": round(cue_end, 3),
                "text": chunk,
                "shot": shot["id"],
            }
            if shot.get("caption_family"):
                cue["family"] = shot["caption_family"]
            captions.append(cue)
            cursor = cue_end
    return captions


def compile_storyboard(doc: dict, out_dir: Path, *, asset_root: Path | None = None,
                       max_chars: int = 42) -> dict:
    rules = load_rules()
    errors, warnings = validate_storyboard(doc, rules)
    if errors:
        raise StoryboardError("; ".join(errors))
    out_dir.mkdir(parents=True, exist_ok=True)
    assets_dir = out_dir / "assets"
    assets_dir.mkdir(exist_ok=True)
    base_dir = asset_root or Path.cwd()

    asset_map: dict[str, str] = {}

    def copy_asset(raw: str) -> str | None:
        raw = str(raw or "").strip()
        if not raw:
            return None
        if raw in asset_map:
            return asset_map[raw]
        candidate = Path(raw)
        if not candidate.is_absolute():
            candidate = base_dir / candidate
            if not candidate.exists():
                candidate = Path.cwd() / raw
        if not candidate.exists() or not candidate.is_file():
            raise StoryboardError(f"asset not found: {raw}")
        safe_name = re.sub(r"[^A-Za-z0-9._-]+", "-", candidate.name)
        destination = assets_dir / safe_name
        shutil.copy2(candidate, destination)
        rel = f"assets/{safe_name}"
        asset_map[raw] = rel
        return rel

    prepared_shots = []
    for index, shot in enumerate(doc.get("shots", [])):
        row = json.loads(json.dumps(shot))
        visual = row.setdefault("visual", {})
        if isinstance(visual.get("asset"), str):
            visual["asset_rel"] = copy_asset(visual["asset"])
        if isinstance(visual.get("assets"), list):
            rels = []
            for item in visual["assets"]:
                raw = item.get("src") if isinstance(item, dict) else item
                rel = copy_asset(raw)
                if rel:
                    rels.append({"src": rel, "label": item.get("label", "") if isinstance(item, dict) else ""})
            visual["asset_rels"] = rels
        row["start_seconds"] = float(row["start_seconds"])
        row["end_seconds"] = float(row["end_seconds"])
        row["duration_seconds"] = round(row["end_seconds"] - row["start_seconds"], 3)
        row["class"] = row.get("class") or role_class(row.get("role", ""), rules)
        prepared_shots.append(row)

    compiled = {
        "schema": SHOT_SCHEMA,
        "storyboard_id": doc.get("id"),
        "title": doc.get("title"),
        "format_key": doc.get("format_key"),
        "runtime_seconds": float(doc["runtime_seconds"]),
        "fps": doc.get("fps", 30),
        "aspect_ratio": doc.get("aspect_ratio"),
        "story_structure": doc.get("story_structure"),
        "one_idea": doc.get("one_idea"),
        "shots": prepared_shots,
        "package": doc.get("package"),
        "audio_plan": doc.get("audio_plan"),
        "disclosure": doc.get("disclosure"),
        "warnings": warnings,
    }
    (out_dir / "shots.json").write_text(json.dumps(compiled, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    captions = derive_captions({**doc, "shots": prepared_shots}, max_chars=max_chars)
    (out_dir / "captions.json").write_text(json.dumps({"captions": captions}, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    (out_dir / "storyboard.md").write_text(render_markdown(compiled), encoding="utf-8")
    (out_dir / "index.html").write_text(render_animatic_html(compiled), encoding="utf-8")
    return {
        "out": str(out_dir),
        "shots": len(prepared_shots),
        "captions": len(captions),
        "runtime_seconds": compiled["runtime_seconds"],
        "warnings": warnings,
        "files": ["index.html", "shots.json", "captions.json", "storyboard.md"],
    }


def render_markdown(compiled: dict) -> str:
    lines = [
        f"# {compiled['title']}",
        "",
        f"- Storyboard: `{compiled['storyboard_id']}` · format `{compiled['format_key']}` · {compiled['runtime_seconds']:g}s · {compiled['aspect_ratio']} @ {compiled['fps']}fps",
        f"- Structure: {compiled.get('story_structure') or '—'}",
        f"- One idea: {compiled.get('one_idea') or '—'}",
        "",
        "| # | Time | Role / class | Visual | Headline | Voice | Join in |",
        "|---|---|---|---|---|---|---|",
    ]
    for shot in compiled["shots"]:
        visual = shot.get("visual") or {}
        join = shot.get("join_in")
        join_text = join.get("type") if isinstance(join, dict) else (join or "—")
        headline = headline_text(shot).replace("|", "\\|")
        spoken = voice_text(shot).replace("|", "\\|")
        visual_label = f"{visual.get('kind', '?')} / {visual.get('layout', '—')}"
        lines.append(
            f"| {shot['id']} | {shot['start_seconds']:.2f}–{shot['end_seconds']:.2f}s | {shot.get('role')} / {shot.get('class')} | "
            f"{visual_label} | {headline or '—'} | {spoken or '—'} | {join_text or '—'} |"
        )
    lines.extend(["", "## Package", ""])
    package = compiled.get("package") or {}
    for title in package.get("titles", []):
        lines.append(f"- Title: {title}")
    thumb = package.get("thumbnail")
    if isinstance(thumb, dict):
        lines.append(f"- Thumbnail: {thumb.get('concept', '—')}")
    for item in package.get("expectation", []):
        lines.append(f"- Expectation: {item}")
    lines.extend(["", f"Disclosure: {compiled.get('disclosure', '—')}", ""])
    if compiled.get("warnings"):
        lines.append("## Warnings")
        for warning in compiled["warnings"]:
            lines.append(f"- {warning}")
    return "\n".join(lines) + "\n"


def render_animatic_html(compiled: dict) -> str:
    """Compile a deterministic multi-shot animated animatic from storyboard data."""
    shots = compiled["shots"]
    data = json.dumps(compiled, ensure_ascii=False).replace("</", "<\\/")
    return """<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>__TITLE__</title>
<style>
  * { box-sizing: border-box; }
  html, body { margin: 0; width: 100%; height: 100%; overflow: hidden; background: #121216; }
  #stage { position: fixed; inset: 0; overflow: hidden; background: #121216; font-family: Inter, ui-sans-serif, system-ui, -apple-system, sans-serif; }
  .scene { position: absolute; inset: 0; display: none; overflow: hidden; }
  .ground { position: absolute; inset: 0; }
  .grain { position: absolute; inset: 0; pointer-events: none; opacity: .07; mix-blend-mode: multiply;
    background-image: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='220' height='220'%3E%3Cfilter id='n'%3E%3CfeTurbulence type='fractalNoise' baseFrequency='.84' numOctaves='3' stitchTiles='stitch'/%3E%3CfeColorMatrix type='saturate' values='0'/%3E%3C/filter%3E%3Crect width='220' height='220' filter='url(%23n)' opacity='.85'/%3E%3C/svg%3E"); }
  .word { display: inline-block; will-change: transform, opacity; margin-right: .22em; }
  .headline { position: absolute; margin: 0; font-weight: 820; letter-spacing: -.045em; line-height: 1.38; text-wrap: balance; }
  .sub { position: absolute; margin: 0; font-weight: 560; letter-spacing: -.02em; line-height: 1.25; opacity: .86; }
  .heroBlock { position: absolute; left: 6%; right: 6%; top: 26%; display: flex; flex-direction: column; gap: 28px; }
  .heroBlock .headline, .heroBlock .sub { position: static; }
  .band { position: absolute; left: 0; right: 0; bottom: 0; background: linear-gradient(180deg, transparent, rgba(8,8,10,.72)); }
  .scene img.hero { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; will-change: transform; }
  .scrim { position: absolute; inset: 0; background: linear-gradient(180deg, rgba(5,5,8,.1) 20%, rgba(5,5,8,.72) 100%); }
  .plate { position: absolute; border-radius: 28px; overflow: hidden; box-shadow: 0 30px 70px rgba(0,0,0,.30); }
  .plate img { width: 100%; height: 100%; object-fit: cover; display: block; }
  .cards { position: absolute; display: grid; gap: 22px; }
  .card { border-radius: 26px; padding: 28px 30px; background: rgba(255,255,255,.10); border: 1px solid rgba(255,255,255,.18); backdrop-filter: blur(8px); box-shadow: 0 20px 44px rgba(0,0,0,.18); }
  .card .idx { font-size: 26px; font-weight: 820; opacity: .58; letter-spacing: -.02em; }
  .card .label { font-size: 34px; font-weight: 720; letter-spacing: -.03em; line-height: 1.1; margin-top: 8px; }
  .rows { position: absolute; display: flex; flex-direction: column; gap: 18px; }
  .row { display: flex; gap: 20px; align-items: center; border-radius: 22px; padding: 22px 26px; background: rgba(255,255,255,.10); border: 1px solid rgba(255,255,255,.16); }
  .row .n { width: 64px; height: 64px; border-radius: 18px; background: currentColor; display: flex; align-items: center; justify-content: center; font-weight: 860; font-size: 34px; flex: 0 0 64px; }
  .row .t { font-size: 32px; font-weight: 650; letter-spacing: -.02em; line-height: 1.18; }
  .row .n span { color: var(--ink); }
  .frame { position: absolute; border-radius: 26px; overflow: hidden; background: #fff; box-shadow: 0 30px 70px rgba(0,0,0,.28); }
  .frame .bar { height: 44px; display: flex; align-items: center; gap: 10px; padding: 0 18px; background: rgba(255,255,255,.14); }
  .frame .dot { width: 12px; height: 12px; border-radius: 50%; background: currentColor; opacity: .45; }
  .frame img { width: 100%; height: calc(100% - 44px); object-fit: cover; display: block; background: rgba(255,255,255,.2); }
  .frame .code { padding: 24px; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 30px; line-height: 1.45; white-space: pre-wrap; opacity: .9; overflow: hidden; }
  .disclosure { position: absolute; left: 6%; right: 6%; bottom: 3%; font-size: 30px; font-weight: 500; line-height: 1.3; opacity: .7; letter-spacing: -.005em; text-align: center; }
  .todo-note { position: absolute; left: 6%; bottom: 5%; font-size: 16px; opacity: .45; }
</style>
</head>
<body>
<div id="stage"></div>
<script>
window.STORYBOARD = __DATA__;
(function () {
  const SB = window.STORYBOARD;
  const stage = document.getElementById("stage");
  const W = 1080;
  const portrait = (SB.aspect_ratio || "9:16") === "9:16";
  const H = portrait ? 1920 : 608;
  if (!portrait) stage.style.aspectRatio = "16 / 9";
  const stageW = () => document.documentElement.clientWidth || W;
  const stageH = () => document.documentElement.clientHeight || H;
  stage.style.setProperty("--ink", "#161616");
  const clamp = (v, a = 0, b = 1) => Math.max(a, Math.min(b, v));
  const prog = (t, start, dur) => clamp((t - start) / Math.max(0.001, dur));
  const outCubic = (x) => 1 - Math.pow(1 - x, 3);
  const outQuint = (x) => 1 - Math.pow(1 - x, 5);
  const lerp = (a, b, x) => a + (b - a) * x;
  function hexToRgb(hex) {
    const m = /^#?([a-f\\d]{2})([a-f\\d]{2})([a-f\\d]{2})$/i.exec(hex || "");
    return m ? [parseInt(m[1], 16), parseInt(m[2], 16), parseInt(m[3], 16)] : [244, 239, 228];
  }
  function rgba(hex, a) {
    const [r, g, b] = hexToRgb(hex);
    return `rgba(${r},${g},${b},${a})`;
  }
  function mk(tag, cls, htmlText) {
    const el = document.createElement(tag);
    if (cls) el.className = cls;
    if (htmlText !== undefined) el.innerHTML = htmlText;
    return el;
  }
  function esc(text) {
    return String(text || "").replace(/[&<>"]/g, ch => ({"&":"&amp;","<":"&lt;",">":"&gt;","\\"":"&quot;"}[ch]));
  }
  function wordMarkup(text, cls) {
    const words = String(text || "").trim().split(/\\s+/).filter(Boolean);
    return words.map((word, i) => `<span class="${cls}" data-w="${i}">${esc(word)}</span>`).join(" ");
  }
  const shotsEl = [];
  SB.shots.forEach((shot, index) => {
    const section = mk("section", "scene");
    section.dataset.shot = shot.id;
    const v = shot.visual || {};
    const ground = v.ground || ["#f4efe4", "#161616", "#1f4e8c", "#d83a2e", "#1f6f5c"][index % 5];
    const ink = v.ink || (["#f4efe4", "#f8f4ec"].includes(ground) ? "#161616" : "#f8f4ec");
    section.style.background = `radial-gradient(1100px 800px at 16% 8%, ${rgba(ink === "#161616" ? "#ffffff" : "#ffffff", 0.12)}, transparent 55%), ${ground}`;
    section.style.color = ink;
    section.style.setProperty("--ink", ink);
    const layout = v.layout || "hero-statement";
    const headline = shot.headline || shot.role || "";
    const sub = (typeof shot.on_screen === "string" ? shot.on_screen : (Array.isArray(shot.on_screen) ? shot.on_screen.join(" · ") : "")) || "";
    const points = Array.isArray(shot.on_screen) ? shot.on_screen.map(String) : (shot.on_screen ? [String(shot.on_screen)] : [sub]).filter(Boolean);
    const asset = v.asset_rel || (v.asset_rels && v.asset_rels[0] && v.asset_rels[0].src) || "";
    const extraAssets = v.asset_rels || [];

    if (asset && (layout === "full-bleed" || layout === "split-proof" || layout === "cta-cover" || ((v.kind === "photo" || v.kind === "3d" || v.kind === "art") && extraAssets.length <= 1))) {
      const img = mk("img", "hero");
      img.src = asset; img.alt = "";
      img.style.transformOrigin = "50% 45%";
      section.appendChild(img);
      const scrim = mk("div", "scrim");
      section.appendChild(scrim);
      const plateHead = mk("h1", "headline", wordMarkup(headline, "word"));
      plateHead.style.cssText = "left:6%;right:6%;bottom:24%;font-size:86px;";
      if (portrait === false) plateHead.style.fontSize = "66px";
      section.appendChild(plateHead);
      if (sub && layout !== "full-bleed") {
        const subEl = mk("p", "sub", esc(sub));
        subEl.style.cssText = "left:6%;right:6%;bottom:13%;font-size:34px;color:#f8f4ec;text-align:center;";
        section.appendChild(subEl);
      }
    } else if (layout === "grid" || (v.kind === "art" && extraAssets.length > 1)) {
      const grid = mk("div", "cards");
      grid.style.cssText = "left:6%;right:6%;top:24%;grid-template-columns:repeat(2, minmax(0,1fr));";
      const imgs = extraAssets.length ? extraAssets : [];
      if (imgs.length) {
        imgs.slice(0, 4).forEach((item, i) => {
          const card = mk("div", "plate");
          card.style.cssText = `position:relative;aspect-ratio:4/5;border-radius:26px;`;
          const image = mk("img"); image.src = item.src; image.alt = "";
          card.appendChild(image);
          const label = mk("div", "", `<div style="position:absolute;left:16px;right:16px;bottom:14px;font-weight:760;font-size:30px;color:#fff;text-shadow:0 4px 18px rgba(0,0,0,.55);">${esc(item.label || "")}</div>`);
          card.appendChild(label);
          grid.appendChild(card);
        });
      } else {
        points.slice(0, 4).forEach((point, i) => {
          const card = mk("div", "card");
          card.innerHTML = `<div class="idx">0${i + 1}</div><div class="label">${esc(point)}</div>`;
          grid.appendChild(card);
        });
      }
      section.appendChild(grid);
      const h = mk("h1", "headline", wordMarkup(headline, "word"));
      h.style.cssText = "left:6%;right:6%;top:7%;font-size:76px;";
      section.appendChild(h);
    } else if (v.kind === "diagram" || layout === "diagram-build" || layout === "stacked-rows") {
      const h = mk("h1", "headline", wordMarkup(headline, "word"));
      h.style.cssText = "left:6%;right:6%;top:9%;font-size:78px;";
      section.appendChild(h);
      const rows = mk("div", "rows");
      rows.style.cssText = "left:6%;right:6%;top:34%;";
      const items = points.length ? points : ["TODO: point", "TODO: point", "TODO: point"];
      items.slice(0, 5).forEach((point, i) => {
        const row = mk("div", "row");
        row.innerHTML = `<div class="n" style="background:${ink === "#161616" ? "#161616" : "#f8f4ec"};color:${ink === "#161616" ? "#f8f4ec" : "#161616"};"><span style="color:${ink === "#161616" ? "#f8f4ec" : "#161616"};">${i + 1}</span></div><div class="t">${esc(point)}</div>`;
        row.style.opacity = "0";
        rows.appendChild(row);
      });
      section.appendChild(rows);
    } else if (v.kind === "screen" || layout === "browser-frame" || layout === "code-panel") {
      const frame = mk("div", "frame");
      frame.style.cssText = "left:7%;right:7%;top:27%;height:44%;color:" + ink + ";";
      if (asset) {
        frame.innerHTML = `<div class="bar"><span class="dot"></span><span class="dot"></span><span class="dot"></span></div><img src="${esc(asset)}" alt="">`;
      } else {
        frame.innerHTML = `<div class="bar"><span class="dot"></span><span class="dot"></span><span class="dot"></span></div><div class="code">${esc(points.join("\\n") || headline)}</div>`;
      }
      section.appendChild(frame);
      const h = mk("h1", "headline", wordMarkup(headline, "word"));
      h.style.cssText = "left:6%;right:6%;top:7%;font-size:76px;";
      section.appendChild(h);
    } else {
      const block = mk("div", "heroBlock");
      const h = mk("h1", "headline", wordMarkup(headline, "word"));
      const fs = portrait ? (headline.length > 38 ? 84 : headline.length > 20 ? 102 : 122) : 70;
      h.style.cssText = `font-size:${fs}px;`;
      block.appendChild(h);
      if (sub) {
        const subEl = mk("p", "sub", esc(sub));
        subEl.style.cssText = `font-size:${portrait ? 36 : 30}px;`;
        block.appendChild(subEl);
      }
      section.appendChild(block);
      if (points.length > 1) {
        const rows = mk("div", "rows");
        rows.style.cssText = "left:6%;right:6%;top:68%;";
        points.slice(0, 3).forEach((point) => {
          const row = mk("div", "row");
          row.innerHTML = `<div class="t">${esc(point)}</div>`;
          row.style.opacity = "0";
          rows.appendChild(row);
        });
        section.appendChild(rows);
      }
    }
    if (index === SB.shots.length - 1 && SB.disclosure) {
      const d = mk("div", "disclosure", esc(SB.disclosure));
      d.style.color = ink;
      section.appendChild(d);
    }
    stage.appendChild(section);
    shotsEl.push(section);
  });

  window.__renderAt = function (seconds) {
    const t = clamp(Number(seconds) || 0, 0, SB.runtime_seconds);
    SB.shots.forEach((shot, index) => {
      const el = shotsEl[index];
      const active = t >= shot.start_seconds && (t < shot.end_seconds || (index === SB.shots.length - 1 && t <= SB.runtime_seconds + 0.001));
      el.style.display = active ? "block" : "none";
      if (!active) return;
      const local = t - shot.start_seconds;
      const dur = shot.end_seconds - shot.start_seconds;
      const p = clamp(local / dur);
      const words = el.querySelectorAll(".word");
      words.forEach((word, wi) => {
        const wp = outQuint(prog(local, wi * 0.065, 0.36));
        word.style.opacity = String(wp);
        word.style.transform = `translateY(${(lerp(28, 0, wp)).toFixed(2)}px)`;
      });
      const hero = el.querySelector("img.hero");
      if (hero) {
        const scale = lerp(1.035, 1.10, p);
        const drift = Math.sin(t * 0.8) * 6;
        hero.style.transform = `scale(${scale.toFixed(4)}) translate(${drift.toFixed(2)}px, 0px)`;
      }
      const rows = el.querySelectorAll(".row");
      rows.forEach((row, ri) => {
        const rp = outCubic(prog(local, 0.25 + ri * 0.16, 0.42));
        row.style.opacity = String(rp);
        row.style.transform = `translateX(${(lerp(-34, 0, rp)).toFixed(2)}px)`;
      });
      const cards = el.querySelectorAll(".card");
      cards.forEach((card, ci) => {
        const cp = outCubic(prog(local, 0.12 + ci * 0.10, 0.44));
        card.style.opacity = String(cp);
        card.style.transform = `translateY(${(lerp(30, 0, cp)).toFixed(2)}px) scale(${lerp(0.95, 1, cp).toFixed(4)})`;
      });
      const frame = el.querySelector(".frame");
      if (frame) {
        const fp = outCubic(prog(local, 0.1, 0.46));
        frame.style.opacity = String(fp);
        frame.style.transform = `translateY(${(lerp(34, 0, fp)).toFixed(2)}px) scale(${lerp(0.96, 1, fp).toFixed(4)})`;
      }
      const subEl = el.querySelector(".sub");
      if (subEl) {
        const sp = outCubic(prog(local, 0.24, 0.44));
        subEl.style.opacity = String(0.9 * sp);
        subEl.style.transform = `translateY(${(lerp(22, 0, sp)).toFixed(2)}px)`;
      }
    });
    return true;
  };
  window.__renderAt(0);
})();
</script>
</body>
</html>
""".replace("__TITLE__", html.escape(compiled.get("title") or "Storyboard animatic")).replace("__DATA__", data)


def _check_json(path: Path) -> tuple[dict, list[str], list[str]]:
    try:
        doc = json.loads(path.read_text(encoding="utf-8"))
    except FileNotFoundError:
        raise StoryboardError(f"storyboard not found: {path}") from None
    except json.JSONDecodeError as error:
        raise StoryboardError(f"{path}: {error}") from None
    errors, warnings = validate_storyboard(doc)
    return doc, errors, warnings


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="cmd", required=True)

    p_validate = sub.add_parser("validate", help="Validate a storyboard JSON file")
    p_validate.add_argument("storyboard")
    p_validate.add_argument("--json", action="store_true")

    p_new = sub.add_parser("new", help="Scaffold a multi-shot storyboard from a format record and craft shot plan")
    p_new.add_argument("--format", required=True)
    p_new.add_argument("--title", required=True)
    p_new.add_argument("--duration", type=float, required=True)
    p_new.add_argument("--seed", type=int, default=1)
    p_new.add_argument("--style")
    p_new.add_argument("--structure")
    p_new.add_argument("--out", required=True)
    p_new.add_argument("--json", action="store_true")

    p_compile = sub.add_parser("compile", help="Compile a storyboard to an animated animatic and caption/shot records")
    p_compile.add_argument("storyboard")
    p_compile.add_argument("--out", required=True)
    p_compile.add_argument("--asset-root")
    p_compile.add_argument("--max-caption-chars", type=int, default=42)
    p_compile.add_argument("--json", action="store_true")

    args = parser.parse_args()
    try:
        if args.cmd == "validate":
            doc, errors, warnings = _check_json(Path(args.storyboard))
            report = {"ok": not errors, "errors": errors, "warnings": warnings,
                      "shots": len(doc.get("shots", [])), "runtime_seconds": doc.get("runtime_seconds")}
            if args.json:
                print(json.dumps(report, indent=2))
            else:
                if errors:
                    for error in errors:
                        print("ERROR:", error, file=sys.stderr)
                for warning in warnings:
                    print("WARN:", warning, file=sys.stderr)
                print(f"{'ok' if not errors else 'FAIL'}: {report['shots']} shots, {report['runtime_seconds']}s, {len(errors)} error(s), {len(warnings)} warning(s)")
            return 0 if not errors else 1
        if args.cmd == "new":
            doc = new_storyboard(args.format, args.title, args.duration, seed=args.seed,
                                 style_id=args.style, story_structure=args.structure)
            out = Path(args.out)
            out.parent.mkdir(parents=True, exist_ok=True)
            out.write_text(json.dumps(doc, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
            report = {"out": str(out), "shots": len(doc["shots"]), "runtime_seconds": doc["runtime_seconds"]}
            if args.json:
                print(json.dumps(report, indent=2))
            else:
                print(f"wrote {out} with {len(doc['shots'])} shot(s) for {doc['runtime_seconds']:g}s; fill every TODO, then validate")
            return 0
        if args.cmd == "compile":
            doc, errors, warnings = _check_json(Path(args.storyboard))
            if errors:
                for error in errors:
                    print("ERROR:", error, file=sys.stderr)
                return 1
            result = compile_storyboard(doc, Path(args.out), asset_root=Path(args.asset_root) if args.asset_root else None,
                                        max_chars=args.max_caption_chars)
            if args.json:
                print(json.dumps(result, indent=2))
            else:
                print(f"compiled {result['shots']} shot(s), {result['captions']} caption(s) to {result['out']}")
                for warning in warnings:
                    print("WARN:", warning, file=sys.stderr)
            return 0
    except StoryboardError as error:
        print("ERROR:", error, file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
