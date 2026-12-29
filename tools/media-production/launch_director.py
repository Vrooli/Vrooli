#!/usr/bin/env python3
"""Choose launch-video approaches and design styles from project data.

Two orthogonal axes:
1. Design style — defaults to the scenario's canonical visual identity
   (`ui/src/design-tokens.css` `--color-*`/`--font-*` contract, then
   `.vrooli/styling.json`), with seeded aesthetics as the fallback.
2. Launch approach — a data-driven reference approach from the open catalog in
   `templates/video/launch/approaches.json` plus optional per-file extensions
   in `templates/video/launch/approaches/<id>.json` (UI choreography, kinetic
   type, editorial evidence, cinematic hero, task demo, sizzle, founder
   manifesto). Catalog records are starting points, not a closed taxonomy or a
   mandate; adapt/combine them or scaffold a new one with `new-approach`.

Flagship `directions` generates materially different approaches, not three
recolours of one film, and projects their structure to the requested full
runtime (`--runtime`). A short look study cannot substitute for a complete
story candidate. Every output is a `vrooli.video.launch-direction/v1` record
that can be attached to Video Studio's format stage.
"""
from __future__ import annotations

import argparse
import json
import random
import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
APPROACHES_FILE = ROOT / "templates" / "video" / "launch" / "approaches.json"
APPROACHES_DIR = ROOT / "templates" / "video" / "launch" / "approaches"
SKILLS_DIR = ROOT / "scenarios" / "prompt-manager" / "store" / "skills" / "packs" / "core"
STYLE_DIMENSIONS_FILE = ROOT / "templates" / "video" / "craft" / "pipeline" / "style-dimensions.json"
SCENARIO_ROOT = ROOT / "scenarios"
TODAY = "2026-12-16"

DIAL_KEYS = [
    "energy", "density", "ground", "depth", "camera", "type", "texture", "colour",
    "product", "sound", "voice", "arc", "rhetorical_device", "turn", "climax",
    "ending", "opening_state", "copy_placement", "human_presence",
]
APPROACH_REQUIRED = [
    "id", "name", "format", "thesis", "promise", "signature_move", "dials", "structure",
    "shot_grammar", "ground", "typography", "motion", "sound", "required_assets",
    "technologies", "quality_rules", "failure_modes", "best_for", "sources",
]
CANONICAL_ROLES = {
    "background": "--color-background",
    "foreground": "--color-foreground",
    "surface": "--color-surface",
    "surface_input": "--color-surface-input",
    "primary": "--color-primary",
    "primary_foreground": "--color-primary-foreground",
    "text_secondary": "--color-text-secondary",
    "text_faint": "--color-text-faint",
    "border": "--color-border-default",
    "accent": "--color-accent",
}


class LaunchDirectorError(Exception):
    pass


def display_path(path: Path) -> str:
    try:
        return str(path.relative_to(ROOT))
    except ValueError:
        return str(path)


def load_approaches() -> list[dict]:
    if not APPROACHES_FILE.is_file():
        raise LaunchDirectorError(f"missing {APPROACHES_FILE.relative_to(ROOT)}")
    data = json.loads(APPROACHES_FILE.read_text(encoding="utf-8"))
    approaches = list(data.get("approaches", []))
    if APPROACHES_DIR.is_dir():
        for path in sorted(APPROACHES_DIR.glob("*.json")):
            try:
                record = json.loads(path.read_text(encoding="utf-8"))
            except json.JSONDecodeError as error:
                raise LaunchDirectorError(f"{path.relative_to(ROOT)}: invalid JSON: {error}") from error
            record["_path"] = display_path(path)
            approaches.append(record)
    return approaches


def load_approach_doc() -> dict:
    if not APPROACHES_FILE.is_file():
        raise LaunchDirectorError(f"missing {APPROACHES_FILE.relative_to(ROOT)}")
    return json.loads(APPROACHES_FILE.read_text(encoding="utf-8"))


def load_formats() -> dict[str, dict]:
    formats = {}
    for path in sorted((ROOT / "templates" / "video" / "formats").glob("*.json")):
        data = json.loads(path.read_text(encoding="utf-8"))
        formats[data.get("id", path.stem)] = data
    return formats


def validate() -> list[str]:
    errors = []
    try:
        doc = load_approach_doc()
    except (LaunchDirectorError, json.JSONDecodeError) as error:
        return [str(error)]
    if doc.get("schema") != "vrooli.video.launch-approaches/v1":
        errors.append("approaches schema must be vrooli.video.launch-approaches/v1")
    style = doc.get("design_style") or {}
    if not style.get("precedence"):
        errors.append("design_style.precedence must be non-empty")
    if not style.get("never"):
        errors.append("design_style.never must be non-empty")
    approaches = load_approaches()
    if len(approaches) < 5:
        errors.append("at least 5 launch approaches required")
    formats = load_formats()
    ids = set()
    for approach in approaches:
        aid = approach.get("id", "?")
        for key in APPROACH_REQUIRED:
            if key not in approach or approach[key] in ("", None, []):
                errors.append(f"approach {aid}: missing or empty {key!r}")
        if not re.match(r"^[a-z0-9]+(?:-[a-z0-9]+)*$", str(aid)):
            errors.append(f"approach {aid}: id must be kebab-case")
        if aid in ids:
            errors.append(f"approach {aid}: duplicate id")
        ids.add(aid)
        fmt = approach.get("format")
        if fmt not in formats:
            errors.append(f"approach {aid}: unknown format {fmt!r}")
        elif formats[fmt].get("category") != "product-launch":
            errors.append(f"approach {aid}: format {fmt!r} is not in product-launch category")
        dials = approach.get("dials") or {}
        for key in DIAL_KEYS:
            if not str(dials.get(key, "")).strip():
                errors.append(f"approach {aid}: dial {key!r} is required")
        structure = approach.get("structure") or []
        if len(structure) < 3:
            errors.append(f"approach {aid}: structure needs at least 3 beats")
        last_end = 0.0
        for beat in structure:
            sec = beat.get("seconds") if isinstance(beat, dict) else None
            if not (isinstance(sec, list) and len(sec) == 2 and 0 <= sec[0] < sec[1]):
                errors.append(f"approach {aid}: beat {beat.get('role') if isinstance(beat, dict) else '?'} has invalid seconds")
                continue
            if sec[0] + 1e-9 < last_end:
                errors.append(f"approach {aid}: beat {beat.get('role')} overlaps or goes backward")
            last_end = sec[1]
            for key in ("role", "buys", "guidance"):
                if not str(beat.get(key, "")).strip():
                    errors.append(f"approach {aid}: beat {beat.get('role', '?')} missing {key}")
        for key, minimum in (("shot_grammar", 3), ("quality_rules", 4), ("failure_modes", 2),
                             ("best_for", 1), ("required_assets", 2), ("technologies", 1), ("sources", 1)):
            value = approach.get(key)
            if not isinstance(value, list) or len(value) < minimum:
                errors.append(f"approach {aid}: {key} needs at least {minimum} entries")
    return errors


def parse_css_tokens(css_path: Path) -> dict[str, str]:
    """Parse the first canonical :root-style token block, first declaration wins."""
    text = css_path.read_text(encoding="utf-8")
    # Strip block comments so commented tokens are not treated as active.
    text = re.sub(r"/\*.*?\*/", "", text, flags=re.S)
    tokens: dict[str, str] = {}
    blocks = re.finditer(r"(?:^|\n)\s*(?::root|html:root|\[data-theme[^\]]*\]|\.theme-[A-Za-z0-9_-]+)[^{}]*\{([^{}]*)\}", text)
    first_block = None
    for match in blocks:
        body = match.group(1)
        if "--color-background" in body or "--color-primary" in body:
            first_block = body
            break
    if first_block is None:
        # fall back to every declaration in file
        first_block = text
    for name, value in re.findall(r"(--[A-Za-z0-9_-]+)\s*:\s*([^;]+);", first_block):
        tokens.setdefault(name.strip(), value.strip())
    return tokens


def first_font_family(value: str) -> str:
    if not value:
        return ""
    first = value.split(",")[0].strip().strip("\"'")
    return first


def extract_scenario_style(scenario: str) -> dict:
    scenario_dir = (SCENARIO_ROOT / scenario).resolve()
    if not scenario_dir.is_dir():
        raise LaunchDirectorError(f"scenario {scenario!r} not found under scenarios/")
    display_name = scenario
    service_path = scenario_dir / ".vrooli" / "service.json"
    if service_path.is_file():
        try:
            service = json.loads(service_path.read_text(encoding="utf-8")).get("service") or {}
            display_name = service.get("displayName") or scenario
        except json.JSONDecodeError:
            pass

    tokens_css = scenario_dir / "ui" / "src" / "design-tokens.css"
    styling_json = scenario_dir / ".vrooli" / "styling.json"
    sources = []
    conflicts = []
    palette = {}
    typography = {}
    standard = "seeded-aesthetics-fallback"
    details = {}

    if tokens_css.is_file():
        tokens = parse_css_tokens(tokens_css)
        for role, prop in CANONICAL_ROLES.items():
            value = tokens.get(prop, "")
            var_match = re.match(r"var\(\s*(--[A-Za-z0-9_-]+)\s*\)", value or "")
            if var_match:
                value = tokens.get(var_match.group(1), "")
            if value and re.match(r"^(#[0-9A-Fa-f]{3,8}|rgba?\(|hsla?\()", value):
                palette[role] = value
            elif value:
                palette[role] = value
        font_sans = first_font_family(tokens.get("--font-sans", ""))
        font_mono = first_font_family(tokens.get("--font-mono", ""))
        if font_sans:
            typography["font_sans"] = font_sans
        if font_mono:
            typography["font_mono"] = font_mono
        typography["scale"] = {
            k: tokens[k] for k in ("--text-display-size", "--text-title-size", "--text-heading-size",
                                   "--text-body-size", "--text-caption-size")
            if k in tokens
        }
        details["radius"] = {k: tokens[k] for k in tokens if k.startswith("--radius-")}
        details["motion_ms"] = {k: tokens[k] for k in tokens if k.startswith("--dur-")}
        details["token_file"] = str(tokens_css.relative_to(ROOT))
        sources.append({"kind": "scenario-design-tokens", "path": details["token_file"], "standard": "canonical --color-* / --font-* contract"})
        standard = "scenario-design-tokens"

    if styling_json.is_file():
        styling = json.loads(styling_json.read_text(encoding="utf-8"))
        sp = styling.get("palette") or {}
        st = styling.get("typography") or {}
        styling_palette = {
            k: v for k, v in {
                "background": sp.get("background"), "surface": sp.get("surface_primary"),
                "surface_alt": sp.get("surface_alt"), "foreground": sp.get("text_primary"),
                "text_secondary": sp.get("text_secondary"), "primary": sp.get("accent_primary"),
                "secondary": sp.get("accent_secondary"), "border": sp.get("card_border"),
            }.items() if isinstance(v, str) and v
        }
        if styling_palette and not palette:
            palette.update(styling_palette)
            standard = "scenario-styling-json"
        elif styling_palette and tokens_css.is_file():
            for key, value in styling_palette.items():
                if key in palette and str(palette[key]).lower() != str(value).lower():
                    conflicts.append({"role": key, "canonical": palette[key], "styling_json": value})
        if not typography:
            headline = (st.get("headline") or {}).get("font")
            body = (st.get("body") or {}).get("font")
            if headline:
                typography["font_display"] = headline
            if body:
                typography["font_sans"] = body
        details["style_id"] = styling.get("style_id")
        details["mood"] = styling.get("mood", [])
        details["influences"] = styling.get("influences", [])
        details["motion_guidance"] = styling.get("motion")
        details["imagery_guidance"] = styling.get("imagery")
        sources.append({"kind": "scenario-styling-json", "path": str(styling_json.relative_to(ROOT)), "standard": "structured styling pack"})

    required = ("background", "foreground", "primary", "surface")
    missing = [role for role in required if not palette.get(role)]
    if not typography.get("font_sans"):
        missing.append("font_sans")
    complete = not missing
    if not complete and standard == "scenario-design-tokens":
        # Do not claim the updated standard if core roles are missing.
        standard = "scenario-design-tokens-partial"
    return {
        "schema": "vrooli.video.scenario-style/v1",
        "scenario": scenario,
        "display_name": display_name,
        "standard": standard,
        "complete": complete,
        "missing": missing,
        "palette": palette,
        "typography": typography,
        "details": details,
        "sources": sources,
        "conflicts": conflicts,
        "note": "Scenario design tokens are extracted programmatically; brand-manager is not allowed to silently override a newer canonical design-tokens.css. Report drift instead.",
    }


def brand_manager_status(scenario: str) -> dict:
    """Optional read-only comparison against the brand-manager assignment."""
    try:
        completed = subprocess.run(
            ["brand-manager", "assignments", "status", scenario, "--json"],
            capture_output=True, text=True, timeout=8,
        )
        if completed.returncode != 0:
            return {"available": False, "note": "brand-manager unavailable or no assignment"}
        try:
            return {"available": True, "status": json.loads(completed.stdout)}
        except json.JSONDecodeError:
            return {"available": True, "status": completed.stdout.strip()[:400]}
    except Exception:
        return {"available": False, "note": "brand-manager CLI not available"}


def load_style_dimensions() -> dict:
    if not STYLE_DIMENSIONS_FILE.is_file():
        return {}
    return json.loads(STYLE_DIMENSIONS_FILE.read_text(encoding="utf-8"))


def choose_dimension(entries: list[dict], category: str, rng: random.Random) -> dict:
    pool = [e for e in entries if category in e.get("suits", [])] or entries
    if not pool:
        return {}
    return rng.choice(pool)


def story_beats_for_runtime(structure: list[dict], runtime: float | None) -> list[dict]:
    """Project an approach's starting beat rhythm onto the target full runtime."""
    if not structure:
        return []
    if runtime is None:
        return [
            {"role": beat.get("role"), "seconds": list(beat.get("seconds", [])),
             "buys": beat.get("buys"), "guidance": beat.get("guidance")}
            for beat in structure
        ]
    total = max(float((beat.get("seconds") or [0, 1])[1]) for beat in structure)
    if total <= 0:
        total = float(len(structure))
    beats = []
    for index, beat in enumerate(structure):
        sec = beat.get("seconds") or [0, total]
        start = float(sec[0]) / total * runtime
        end = float(sec[1]) / total * runtime
        if index == len(structure) - 1:
            end = runtime
        if index == 0:
            start = 0.0
        beats.append({
            "role": beat.get("role"),
            "seconds": [round(start, 3), round(end, 3)],
            "buys": beat.get("buys"),
            "guidance": beat.get("guidance"),
        })
    return beats


def build_direction(approach: dict, scenario_style: dict | None, seed: int, role: str,
                    style_mode: str, index: int, runtime: float | None = None) -> dict:
    rng = random.Random(seed)
    dims = load_style_dimensions()
    category = "product-launch"
    story_device = choose_dimension(dims.get("story_devices", []), category, rng)
    motion_language = choose_dimension(dims.get("motion_languages", []), category, rng)
    sound_palette = choose_dimension(dims.get("sound_palettes", []), category, rng)
    if scenario_style and scenario_style.get("complete") and style_mode != "rng":
        palette_source = "scenario"
        palette = scenario_style["palette"]
        typography = scenario_style["typography"]
        secondary_aesthetic = "scenario-brand"
        palette_system = {"id": "scenario-brand-tokens", "name": f"{scenario_style['display_name']} canonical tokens", "guidance": "Brand palette extracted from the scenario's current design token contract."}
        type_treatment = {"id": "scenario-brand-typography", "name": f"{scenario_style['display_name']} brand type", "guidance": f"Use {typography.get('font_sans', 'the brand display face')} and its hierarchy; no unrelated display face."}
        design_aesthetics = [secondary_aesthetic]
        style_standard = scenario_style["standard"]
    else:
        palette_source = "seeded-aesthetics"
        palette_system = choose_dimension(dims.get("palette_systems", []), category, rng)
        type_treatment = choose_dimension(dims.get("type_treatments", []), category, rng)
        palette = {"palette_system": palette_system.get("id"), "guidance": palette_system.get("guidance")}
        typography = {"display": type_treatment.get("name"), "guidance": type_treatment.get("guidance")}
        design_aesthetics = ["neo-swiss"]
        style_standard = "seeded-aesthetics"
    text_kit = choose_dimension(dims.get("text_kits", []), category, rng) if dims.get("text_kits") else {}
    components = [approach["id"], palette_source, palette_system.get("id", ""), type_treatment.get("id", ""),
                  story_device.get("id", ""), motion_language.get("id", ""), sound_palette.get("id", "")]
    card = {
        "schema": "vrooli.video.launch-direction/v1",
        "ok": True,
        "generated_at": TODAY,
        "direction_index": index,
        "direction_role": role,
        "bold": role == "bold",
        "approach": {
            "id": approach["id"],
            "name": approach["name"],
            "format": approach["format"],
            "thesis": approach["thesis"],
            "promise": approach["promise"],
            "signature_move": approach["signature_move"],
            "dials": approach["dials"],
            "structure": approach["structure"],
            "shot_grammar": approach["shot_grammar"],
            "ground": approach["ground"],
            "typography": approach["typography"],
            "motion": approach["motion"],
            "sound": approach["sound"],
            "required_assets": approach["required_assets"],
            "technologies": approach["technologies"],
            "quality_rules": approach["quality_rules"],
            "failure_modes": approach["failure_modes"],
            "sources": approach["sources"],
        },
        "format": approach["format"],
        "category": category,
        "seed": seed,
        "style_mode": "scenario" if palette_source == "scenario" else "rng",
        "design_style_source": style_standard,
        "palette_source": palette_source,
        "palette": palette,
        "typography": typography,
        "palette_system": palette_system,
        "type_treatment": type_treatment,
        "story_device": story_device,
        "motion_language": motion_language,
        "sound_palette": sound_palette,
        "text_kit": text_kit,
        "design_aesthetics": design_aesthetics,
        "scenario_style": scenario_style,
        "target_runtime_seconds": runtime,
        "story_beats": story_beats_for_runtime(approach.get("structure") or [], runtime),
        "full_story_required": True,
        "story_scope_note": (
            "Approach beats are a starting rhythm and are projected to the requested full runtime. "
            "Short look excerpts may test a visual direction but cannot be selected as a complete "
            "flagship direction candidate; compare complete full-runtime story treatments/animatics."
        ),
        "style_key": "|".join(str(c) for c in components),
        "distinctness_basis": "approach id + ground/camera/type/texture/arc dials + orthogonal style dimensions",
    }
    if role == "bold":
        card["direction_note"] = "Deliberately bold direction: push the approach's most distinctive dials while keeping scenario brand tokens, approved claims and disclosure fixed."
    return card


def approach_distance(a: dict, b: dict) -> int:
    if a.get("id") == b.get("id"):
        return 0
    left, right = a.get("dials") or {}, b.get("dials") or {}
    return sum(1 for key in DIAL_KEYS if left.get(key) != right.get(key))


def style_distance(a: dict, b: dict) -> int:
    return approach_distance(a.get("approach", {}), b.get("approach", {}))


def choose_approaches(count: int, seed: int, only: str | None, exclude: list[str]) -> list[dict]:
    approaches = load_approaches()
    if only:
        matches = [a for a in approaches if a["id"] == only]
        if not matches:
            raise LaunchDirectorError(f"unknown approach {only!r}; choose from {', '.join(a['id'] for a in approaches)}")
        approaches = matches
        if count > 1:
            raise LaunchDirectorError("--approach can only generate one direction; omit it for multiple distinct approaches")
    else:
        approaches = [a for a in approaches if a["id"] not in set(exclude)]
    if len(approaches) < count:
        raise LaunchDirectorError(f"need {count} distinct approaches, only {len(approaches)} available after exclusions")
    rng = random.Random(seed)
    remaining = list(approaches)
    rng.shuffle(remaining)
    chosen = [remaining.pop(0)]
    while len(chosen) < count:
        best = None
        best_score = -1
        for candidate in remaining:
            score = min(approach_distance(candidate, existing) for existing in chosen)
            # incorporate seeded tie-breaking
            score_with_jitter = score + rng.random() * 0.01
            if score_with_jitter > best_score:
                best_score = score_with_jitter
                best = candidate
        if best is None:
            break
        chosen.append(best)
        remaining.remove(best)
    return chosen


def generate_directions(scenario: str | None, count: int, seed: int, only: str | None,
                        exclude: list[str], style_mode: str,
                        runtime: float | None = None) -> list[dict]:
    if runtime is not None and (isinstance(runtime, bool) or not isinstance(runtime, (int, float)) or runtime <= 0):
        raise LaunchDirectorError("runtime must be a positive number of seconds")
    scenario_style = None
    if scenario:
        scenario_style = extract_scenario_style(scenario)
        if style_mode == "auto":
            style_mode = "scenario" if scenario_style.get("complete") else "rng"
    elif style_mode == "auto":
        style_mode = "rng"
    approaches = choose_approaches(count, seed, only, exclude)
    directions = []
    for index, approach in enumerate(approaches):
        role = "anchor" if index == 0 else ("bold" if index == len(approaches) - 1 else "contrast")
        if count == 1:
            role = "anchor"
        directions.append(build_direction(approach, scenario_style, seed + index * 1009, role, style_mode, index, runtime=runtime))
    # Guarantee the flagship promise: distinct approaches and >=4 dial differences.
    for i, left in enumerate(directions):
        for right in directions[i + 1:]:
            if style_distance(left, right) < 4:
                raise LaunchDirectorError(
                    f"directions {left['approach']['id']} and {right['approach']['id']} differ on fewer than 4 dials; choose a wider approach set"
                )
    return directions


def new_approach(args) -> int:
    aid = args.id
    if not re.match(r"^[a-z0-9]+(?:-[a-z0-9]+)*$", aid):
        raise LaunchDirectorError("approach id must be kebab-case")
    formats = load_formats()
    if args.format not in formats:
        raise LaunchDirectorError(f"unknown format {args.format!r}")
    if formats[args.format].get("category") != "product-launch":
        raise LaunchDirectorError(f"format {args.format!r} is not in product-launch category")
    existing = load_approaches()
    if any(a.get("id") == aid for a in existing):
        raise LaunchDirectorError(f"approach {aid!r} already exists")
    APPROACHES_DIR.mkdir(parents=True, exist_ok=True)
    path = APPROACHES_DIR / f"{aid}.json"
    if path.exists():
        raise LaunchDirectorError(f"{display_path(path)} already exists")
    technologies = formats[args.format].get("technologies") or ["html-film"]
    record = {
        "id": aid,
        "name": args.name,
        "format": args.format,
        "thesis": args.thesis,
        "promise": "TODO: the viewer outcome after one watch.",
        "signature_move": "TODO: one distinctive move the product's story earns.",
        "dials": {key: "TODO" for key in DIAL_KEYS},
        "structure": [
            {"role": "hook", "seconds": [0, 4], "buys": "TODO: attention", "guidance": "TODO: concrete opening direction."},
            {"role": "proof", "seconds": [4, 12], "buys": "TODO: trust", "guidance": "TODO: concrete proof direction."},
            {"role": "turn", "seconds": [12, 20], "buys": "TODO: meaning", "guidance": "TODO: concrete turn direction."},
            {"role": "close", "seconds": [20, 30], "buys": "TODO: next action", "guidance": "TODO: concrete closing direction."},
        ],
        "shot_grammar": ["TODO: concrete shot grammar", "TODO: second grammar rule", "TODO: third grammar rule"],
        "ground": "TODO: designed ground/world",
        "typography": "TODO: brand type role/hierarchy",
        "motion": "TODO: motion behavior/cuts/transitions",
        "sound": "TODO: sound/music/voice dramaturgy",
        "required_assets": ["TODO: required asset 1", "TODO: required asset 2"],
        "technologies": technologies,
        "quality_rules": ["TODO: observable quality rule 1", "TODO: rule 2", "TODO: rule 3", "TODO: rule 4"],
        "failure_modes": ["TODO: failure mode 1", "TODO: failure mode 2"],
        "best_for": ["TODO: suitable brief/audience"],
        "sources": ["TODO: source/evidence path"],
    }
    path.write_text(json.dumps(record, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    print(f"created {display_path(path)}; edit the TODO fields, run validate, then sync-skills")
    return 0


def slugify(text: str) -> str:
    return re.sub(r"[^a-z0-9]+", "-", text.lower()).strip("-")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="cmd", required=True)

    p = sub.add_parser("validate", help="Validate approach registry and tests")
    p.add_argument("--json", action="store_true")

    p = sub.add_parser("scenario-style", help="Extract canonical design style from a scenario")
    p.add_argument("scenario")
    p.add_argument("--json", action="store_true")
    p.add_argument("--check-brand", action="store_true")

    p = sub.add_parser("list", help="List launch approaches")
    p.add_argument("--json", action="store_true")

    p = sub.add_parser("pick", help="Pick one seeded launch direction")
    p.add_argument("--scenario")
    p.add_argument("--approach")
    p.add_argument("--seed", type=int, default=1)
    p.add_argument("--style-mode", choices=["auto", "scenario", "rng"], default="auto")
    p.add_argument("--runtime", type=float, default=None, help="Target full runtime in seconds; projects story beats")
    p.add_argument("--out")
    p.add_argument("--json", action="store_true")

    p = sub.add_parser("directions", help="Generate materially distinct launch directions")
    p.add_argument("--scenario")
    p.add_argument("--count", type=int, default=3)
    p.add_argument("--seed", type=int, default=1)
    p.add_argument("--style-mode", choices=["auto", "scenario", "rng"], default="auto")
    p.add_argument("--approach")
    p.add_argument("--runtime", type=float, default=None, help="Target full runtime in seconds; projects story beats")
    p.add_argument("--exclude", default="", help="Comma-separated approach ids to avoid")
    p.add_argument("--out")
    p.add_argument("--json", action="store_true")

    p = sub.add_parser("new-approach", help="Scaffold a new approach record under templates/video/launch/approaches/")
    p.add_argument("id")
    p.add_argument("--name", required=True)
    p.add_argument("--format", required=True)
    p.add_argument("--thesis", required=True)

    args = parser.parse_args()
    try:
        if args.cmd == "validate":
            errors = validate()
            if errors:
                if args.json:
                    print(json.dumps({"ok": False, "errors": errors}, indent=2))
                else:
                    for error in errors:
                        print("ERROR:", error, file=sys.stderr)
                return 1
            if args.json:
                print(json.dumps({"ok": True, "approaches": len(load_approaches())}, indent=2))
            else:
                print(f"ok: {len(load_approaches())} launch approaches valid")
            return 0
        if args.cmd == "scenario-style":
            style = extract_scenario_style(args.scenario)
            if args.check_brand:
                style["brand_manager"] = brand_manager_status(args.scenario)
            print(json.dumps(style, indent=2))
            return 0
        if args.cmd == "list":
            approaches = load_approaches()
            if args.json:
                print(json.dumps(approaches, indent=2))
            else:
                for approach in approaches:
                    print(f"{approach['id']:<26} -> {approach['format']:<24} {approach['name']}")
            return 0
        if args.cmd == "pick":
            directions = generate_directions(args.scenario, 1, args.seed, args.approach, [], args.style_mode, runtime=args.runtime)
            result = directions[0]
            if args.out:
                Path(args.out).write_text(json.dumps(result, indent=2) + "\n", encoding="utf-8")
            print(json.dumps(result, indent=2))
            return 0
        if args.cmd == "directions":
            exclude = [item.strip() for item in args.exclude.split(",") if item.strip()]
            directions = generate_directions(args.scenario, args.count, args.seed, args.approach, exclude, args.style_mode, runtime=args.runtime)
            scenario_style = directions[0].get("scenario_style") if directions else None
            payload = {
                "schema": "vrooli.video.launch-directions/v1",
                "ok": True,
                "scenario": args.scenario,
                "seed": args.seed,
                "count": len(directions),
                "target_runtime_seconds": args.runtime,
                "full_story_required": True,
                "scenario_style": scenario_style,
                "directions": directions,
            }
            if args.out:
                Path(args.out).write_text(json.dumps(payload, indent=2) + "\n", encoding="utf-8")
            print(json.dumps(payload, indent=2))
            return 0
        if args.cmd == "new-approach":
            return new_approach(args)
    except LaunchDirectorError as error:
        print(f"Error: {error}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
