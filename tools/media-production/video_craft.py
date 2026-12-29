#!/usr/bin/env python3
"""Video craft reference libraries: validate, query and compile a shot plan.

The data under `templates/video/craft/reference/` distils measured craft priors
from public motion/video skill kits into project-owned JSON: motion timings and
eases, shot cards and joins, real-UI capture/interaction timing, sound palettes
and type/layout rules. This tool validates that data (also invoked by
`video_registry.py validate`), lets agents query it, and deterministically
compiles a starting shot plan for any registered format.

The plan is a launchpad, not a mandate: an agent may replace or add shots,
joins and timings and records stronger departures in the production.
"""
from __future__ import annotations

import argparse
import json
import random
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
REFERENCE_DIR = ROOT / "templates" / "video" / "craft" / "reference"
PLAN_SCHEMA = "vrooli.video.craft.shot-plan/v1"
FILES = {
    "sources": "sources.json",
    "motion": "motion.json",
    "shots": "shots.json",
    "ui_motion": "ui-motion.json",
    "sound": "sound.json",
    "type_layout": "type-layout.json",
}
SCHEMAS = {
    "sources": "vrooli.video.craft.reference-sources/v1",
    "motion": "vrooli.video.craft.motion/v1",
    "shots": "vrooli.video.craft.shots/v1",
    "ui_motion": "vrooli.video.craft.ui-motion/v1",
    "sound": "vrooli.video.craft.sound/v1",
    "type_layout": "vrooli.video.craft.type-layout/v1",
}
SHOT_CLASSES = {"hook", "turn", "demo", "proof", "cta"}


class CraftError(Exception):
    pass


def _load(path: Path) -> dict:
    try:
        return json.loads(path.read_text(encoding="utf-8"))
    except FileNotFoundError:
        raise CraftError(f"missing reference data file: {path}") from None
    except json.JSONDecodeError as error:
        raise CraftError(f"{path}: {error}") from None


def load_docs(reference_dir: Path | None = None) -> dict[str, dict]:
    base = reference_dir or REFERENCE_DIR
    return {key: _load(base / filename) for key, filename in FILES.items()}


def _nonempty_str(value) -> bool:
    return isinstance(value, str) and bool(value.strip())


def _ordered_positive_range(value, label: str, errors: list[str]) -> None:
    if not (isinstance(value, list) and len(value) == 2 and all(isinstance(v, (int, float)) for v in value)
            and 0 < value[0] <= value[1]):
        errors.append(f"{label}: expected an ordered positive [min, max] pair, got {value!r}")


def _unique_ids(items, label: str, errors: list[str]) -> set[str]:
    if not isinstance(items, list) or not items:
        errors.append(f"{label}: expected a non-empty list")
        return set()
    seen: set[str] = set()
    for item in items:
        if not isinstance(item, dict):
            errors.append(f"{label}: every entry must be an object")
            continue
        item_id = item.get("id")
        if not _nonempty_str(item_id):
            errors.append(f"{label}: entry missing id")
            continue
        if item_id in seen:
            errors.append(f"{label}: duplicate id {item_id!r}")
        seen.add(item_id)
    return seen


def validate_docs(docs: dict[str, dict]) -> list[str]:
    errors: list[str] = []
    for key, schema in SCHEMAS.items():
        doc = docs.get(key) or {}
        if doc.get("schema") != schema:
            errors.append(f"{key}: schema must be {schema}")

    sources = docs.get("sources") or {}
    source_ids = _unique_ids(sources.get("sources"), "sources.sources", errors)
    for source in sources.get("sources") or []:
        if not isinstance(source, dict):
            continue
        for field in ("repo", "url", "license", "retrieved"):
            if not _nonempty_str(source.get(field)):
                errors.append(f"sources/{source.get('id', '?')}: missing {field}")
        contributes = source.get("contributes")
        if not isinstance(contributes, list) or not contributes or not all(_nonempty_str(c) for c in contributes):
            errors.append(f"sources/{source.get('id', '?')}: contributes must be a non-empty list of strings")

    motion = docs.get("motion") or {}
    durations = motion.get("durations_frames") or {}
    for prop in ("translate", "scale", "opacity", "blur", "rotation", "size"):
        row = durations.get(prop)
        if not isinstance(row, dict) or "median" not in row:
            errors.append(f"motion.durations_frames.{prop}: missing median")
        elif not isinstance(row["median"], (int, float)) or row["median"] <= 0:
            errors.append(f"motion.durations_frames.{prop}: median must be positive")
    easing = motion.get("easing") or {}
    shapes = easing.get("shapes") or []
    _unique_ids(shapes, "motion.easing.shapes", errors)
    for shape in shapes:
        if not isinstance(shape, dict):
            continue
        if not _nonempty_str(shape.get("use")):
            errors.append(f"motion.easing.{shape.get('id', '?')}: missing use")
        travel = shape.get("travel_completed_at")
        if not (isinstance(travel, list) and len(travel) == 3 and all(isinstance(v, (int, float)) and 0 <= v <= 1 for v in travel)
                and travel == sorted(travel)):
            errors.append(f"motion.easing.{shape.get('id', '?')}: travel_completed_at must be 3 ordered values in 0..1")
    physics_ids = _unique_ids(motion.get("physics"), "motion.physics", errors)
    for item in motion.get("physics") or []:
        if isinstance(item, dict):
            for field in ("name", "how", "fits"):
                if not _nonempty_str(item.get(field)):
                    errors.append(f"motion.physics/{item.get('id', '?')}: missing {field}")
    holds = motion.get("holds") or {}
    if not (isinstance(holds.get("end_hold_max_seconds"), (int, float)) and 0 < holds["end_hold_max_seconds"] <= 5):
        errors.append("motion.holds.end_hold_max_seconds must be within (0, 5]")
    roles = motion.get("role_modifiers") or {}
    for role in ("hook", "turn", "proof", "cta"):
        if not isinstance(roles.get(role), dict):
            errors.append(f"motion.role_modifiers.{role}: missing")

    shots = docs.get("shots") or {}
    _unique_ids(shots.get("camera_families"), "shots.camera_families", errors)
    for family in shots.get("camera_families") or []:
        if isinstance(family, dict):
            if not _nonempty_str(family.get("use_when")) or not isinstance(family.get("params"), dict) or not family["params"]:
                errors.append(f"shots.camera_families/{family.get('id', '?')}: needs use_when and params")
    shot_ids = _unique_ids(shots.get("shot_cards"), "shots.shot_cards", errors)
    for card in shots.get("shot_cards") or []:
        if not isinstance(card, dict):
            continue
        cid = card.get("id", "?")
        roles_value = card.get("roles")
        if not (isinstance(roles_value, list) and roles_value and set(roles_value) <= SHOT_CLASSES):
            errors.append(f"shots.shot_cards/{cid}: roles must be a non-empty subset of {sorted(SHOT_CLASSES)}")
        _ordered_positive_range(card.get("duration_seconds"), f"shots.shot_cards/{cid}.duration_seconds", errors)
        for field in ("move", "layout"):
            if not _nonempty_str(card.get(field)):
                errors.append(f"shots.shot_cards/{cid}: missing {field}")
        if not isinstance(card.get("motion"), dict) or not card["motion"]:
            errors.append(f"shots.shot_cards/{cid}: missing motion")
    join_ids = _unique_ids(shots.get("joins"), "shots.joins", errors)
    for join in shots.get("joins") or []:
        if not isinstance(join, dict):
            continue
        jid = join.get("id", "?")
        _ordered_positive_range(join.get("frames"), f"shots.joins/{jid}.frames", errors)
        for field in ("name", "needs", "how", "payoff"):
            if not _nonempty_str(join.get(field)):
                errors.append(f"shots.joins/{jid}: missing {field}")
    if not (isinstance(shots.get("review_rules"), list) and shots["review_rules"]):
        errors.append("shots.review_rules: expected a non-empty list")

    ui_motion = docs.get("ui_motion") or {}
    _unique_ids(ui_motion.get("interactions"), "ui_motion.interactions", errors)
    for interaction in ui_motion.get("interactions") or []:
        if isinstance(interaction, dict):
            for field in ("name", "curve", "why"):
                if not _nonempty_str(interaction.get(field)):
                    errors.append(f"ui_motion/{interaction.get('id', '?')}: missing {field}")
    for key in ("capture_rules", "camera_language"):
        if not (isinstance(ui_motion.get(key), list) and ui_motion[key]):
            errors.append(f"ui_motion.{key}: expected a non-empty list")

    sound = docs.get("sound") or {}
    palette_ids = _unique_ids(sound.get("palettes"), "sound.palettes", errors)
    for palette in sound.get("palettes") or []:
        if isinstance(palette, dict):
            for field in ("name", "how", "fits"):
                if not _nonempty_str(palette.get(field)):
                    errors.append(f"sound.palettes/{palette.get('id', '?')}: missing {field}")
    for recipe in sound.get("direction_recipes") or []:
        if not isinstance(recipe, dict):
            continue
        rid = recipe.get("id", "?")
        for join_id in recipe.get("joins", []):
            if join_id not in join_ids:
                errors.append(f"sound.direction_recipes/{rid}: unknown join {join_id!r}")
        for sound_id in recipe.get("sound", []):
            if sound_id not in palette_ids:
                errors.append(f"sound.direction_recipes/{rid}: unknown sound palette {sound_id!r}")
    _unique_ids(sound.get("direction_recipes"), "sound.direction_recipes", errors)
    if not (source_ids or True):
        errors.append("unreachable")

    type_layout = docs.get("type_layout") or {}
    _unique_ids(type_layout.get("type_roles"), "type_layout.type_roles", errors)
    for key in ("banned_page_chrome", "composition_rules", "typography_rules"):
        if not (isinstance(type_layout.get(key), list) and type_layout[key]):
            errors.append(f"type_layout.{key}: expected a non-empty list")
    for role in type_layout.get("type_roles") or []:
        if isinstance(role, dict) and not (role.get("em_pct_h") or role.get("em_pct_h") == 0):
            errors.append(f"type_layout.type_roles/{role.get('id', '?')}: missing em_pct_h")
    if physics_ids and not (isinstance(motion.get("holds"), dict)):
        errors.append("motion.holds: missing")
    if not shot_ids:
        errors.append("shots.shot_cards: no shot cards")
    return errors


def validate() -> list[str]:
    try:
        docs = load_docs()
    except CraftError as error:
        return [str(error)]
    return validate_docs(docs)


def classify_role(role: str) -> str:
    low = role.lower()
    if any(token in low for token in ("hook", "open", "thesis", "teaser", "promise")):
        return "hook"
    if any(token in low for token in ("cta", "next-step", "next step", "close", "echo", "summary", "end-card", "ending")):
        return "cta"
    if any(token in low for token in ("turn", "mechanism", "twist", "transition")):
        return "turn"
    if any(token in low for token in ("demo", "useful-payoff", "payoff", "showcase")):
        return "demo"
    return "proof"


def _choose_cards(cards: list[dict], role_class: str, rng: random.Random, previous: str | None) -> dict:
    candidates = [c for c in cards if role_class in c.get("roles", [])]
    if not candidates:
        candidates = [c for c in cards if "proof" in c.get("roles", [])] or cards
    pool = [c for c in candidates if c["id"] != previous]
    if not pool:
        pool = candidates
    return rng.choice(sorted(pool, key=lambda c: c["id"]))


def _choose_join(joins: list[dict], role_class: str, rng: random.Random, index: int) -> dict | None:
    if index == 0:
        return None
    by_id = {j["id"]: j for j in joins}
    if role_class == "cta" and "hard-cut-on-impact" in by_id:
        return by_id["hard-cut-on-impact"]
    preferred = ["shape-match", "bar-becomes-line", "numeral-carry", "object-wipe",
                 "sound-bridge", "frame-becomes-card", "hard-cut-on-impact"]
    pool = [by_id[jid] for jid in preferred if jid in by_id]
    if not pool:
        pool = joins
    return rng.choice(sorted(pool, key=lambda j: j["id"]))


def plan_format(format_id: str, *, seed: int = 1, runtime_seconds: float | None = None,
                style_id: str | None = None) -> dict:
    local = str(Path(__file__).resolve().parent)
    if local not in sys.path:
        sys.path.insert(0, local)
    import video_registry as vr

    fmt = next((item for item in vr.load_formats() if item["id"] == format_id), None)
    if fmt is None:
        raise CraftError(f"unknown format {format_id!r}; run video_registry.py list to see ids")
    docs = load_docs()
    errors = validate_docs(docs)
    if errors:
        raise CraftError("; ".join(errors))
    motion = docs["motion"]
    shots = docs["shots"]
    type_layout = docs["type_layout"]
    structure = fmt.get("structure", [])
    if not structure:
        raise CraftError(f"format {format_id!r} has no structure beats")
    base_end = float(structure[-1]["seconds"][1])
    runtime = float(runtime_seconds) if runtime_seconds is not None else base_end
    if runtime <= 0:
        raise CraftError("runtime must be positive")
    scale = runtime / base_end if base_end > 0 else 1.0
    rng = random.Random(seed)
    beats = []
    previous_card = None
    previous_end = 0.0
    for index, beat in enumerate(structure):
        start, end = float(beat["seconds"][0]) * scale, float(beat["seconds"][1]) * scale
        role = str(beat.get("role", f"beat-{index + 1}"))
        role_class = classify_role(role)
        card = _choose_cards(shots["shot_cards"], role_class, rng, previous_card)
        previous_card = card["id"]
        join = _choose_join(shots["joins"], role_class, rng, index)
        if index > 0 and join is not None:
            # The join describes the handoff into this beat; report the
            # previous beat's actual end so gap/overlap is explicit.
            join = {**join, "from_seconds": round(previous_end, 3), "to_seconds": round(start, 3)}
        motion_defaults = motion["role_modifiers"].get("proof" if role_class == "demo" else role_class,
                                                       motion["role_modifiers"]["proof"])
        beats.append({
            "index": index,
            "role": role,
            "class": role_class,
            "seconds": [round(start, 3), round(end, 3)],
            "duration_seconds": round(end - start, 3),
            "guidance": beat.get("guidance", ""),
            "shot_card": {
                "id": card["id"],
                "move": card["move"],
                "layout": card["layout"],
                "recipe_duration_seconds": card["duration_seconds"],
                "motion": card["motion"],
            },
            "join_from_previous": join,
            "motion_defaults": motion_defaults,
        })
        previous_end = end
    result = {
        "schema": PLAN_SCHEMA,
        "format_id": fmt["id"],
        "format_name": fmt.get("name"),
        "category": fmt.get("category"),
        "seed": seed,
        "runtime_seconds": round(runtime, 3),
        "aspect_ratios": fmt.get("aspect_ratios", []),
        "channels": fmt.get("channels", []),
        "style_id": style_id,
        "beats": beats,
        "craft_priors": {
            "motion_pooled_median_frames": motion["durations_frames"].get("pooled_median"),
            "stagger_median_frames": motion["stagger"]["median_interval_frames"],
            "end_hold_max_seconds": motion["holds"]["end_hold_max_seconds"],
            "page_chrome_banned": type_layout["banned_page_chrome"],
            "review_rules": shots["review_rules"],
        },
        "note": "Starting shot plan compiled from format structure and craft reference data. Keep what serves the brief, replace what does not, and record stronger departures.",
    }
    if style_id:
        try:
            style = next(s for s in vr.load_styles() if s["id"] == style_id)
            result["style"] = {"id": style["id"], "name": style["name"], "category": style["category"],
                               "invariants": style.get("invariants", [])}
        except StopIteration:
            raise CraftError(f"unknown style {style_id!r}") from None
    return result


def render_plan_text(plan: dict) -> str:
    lines = [
        f"{plan['format_name']} ({plan['format_id']}) — {plan['runtime_seconds']:g}s, seed {plan['seed']}",
    ]
    if plan.get("style"):
        lines.append(f"style: {plan['style']['name']} ({plan['style']['id']})")
    for beat in plan["beats"]:
        start, end = beat["seconds"]
        join = beat.get("join_from_previous")
        join_text = f" | join: {join['name']} ({join['frames'][0]}-{join['frames'][1]}f)" if join else ""
        lines.append(f"[{start:>5.1f}-{end:<5.1f}] {beat['role']} ({beat['class']}) -> {beat['shot_card']['id']}{join_text}")
        lines.append(f"    {beat['shot_card']['move']}")
    return "\n".join(lines)


LISTINGS = {
    "motion": lambda d: [f"{s['id']:<12} {s['use']}" for s in d["motion"]["easing"]["shapes"]] + [f"{p['id']:<20} {p['how'][:90]}" for p in d["motion"]["physics"]],
    "shots": lambda d: [f"{c['id']:<24} roles={','.join(c['roles'])} {c['duration_seconds']} {c['move'][:70]}" for c in d["shots"]["shot_cards"]],
    "joins": lambda d: [f"{j['id']:<28} {j['frames'][0]}-{j['frames'][1]}f needs={j['needs']} {j['payoff']}" for j in d["shots"]["joins"]],
    "camera": lambda d: [f"{f['id']:<18} {f['use_when']}" for f in d["shots"]["camera_families"]],
    "ui-motion": lambda d: [f"{i['id']:<24} {i.get('duration_seconds', i.get('total_seconds', '?'))}s {i['name']}" for i in d["ui_motion"]["interactions"]],
    "sound": lambda d: [f"{p['id']:<24} {p['how'][:90]}" for p in d["sound"]["palettes"]] + [f"direction:{r['id']:<24} {r['idea'][:80]}" for r in d["sound"]["direction_recipes"]],
    "type-layout": lambda d: [f"{r['role']:<24} {r['em_pct_h']} weight={r.get('weight', '-')}" for r in d["type_layout"]["type_roles"]],
    "physics": lambda d: [f"{p['id']:<20} {p['how'][:90]}" for p in d["motion"]["physics"]],
}


def find_entry(docs: dict[str, dict], target: str) -> dict | None:
    motion, shots, ui, sound, layout = docs["motion"], docs["shots"], docs["ui_motion"], docs["sound"], docs["type_layout"]
    buckets = (
        ("motion.easing", motion["easing"]["shapes"]),
        ("motion.physics", motion["physics"]),
        ("shots.shot_cards", shots["shot_cards"]),
        ("shots.joins", shots["joins"]),
        ("shots.camera_families", shots["camera_families"]),
        ("ui_motion.interactions", ui["interactions"]),
        ("sound.palettes", sound["palettes"]),
        ("sound.direction_recipes", sound["direction_recipes"]),
        ("type_layout.type_roles", layout["type_roles"]),
        ("sources", docs["sources"]["sources"]),
    )
    for kind, items in buckets:
        for item in items:
            if isinstance(item, dict) and item.get("id") == target:
                return {"kind": kind, "entry": item}
    return None


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="cmd", required=True)
    sub.add_parser("validate")
    p_list = sub.add_parser("list", help="List a reference library")
    p_list.add_argument("kind", nargs="?", default="all",
                        choices=["all", *LISTINGS.keys()])
    p_show = sub.add_parser("show", help="Show one reference entry by id")
    p_show.add_argument("id")
    p_plan = sub.add_parser("plan", help="Compile a starting shot plan for a format")
    p_plan.add_argument("--format", required=True)
    p_plan.add_argument("--seed", type=int, default=1)
    p_plan.add_argument("--runtime", type=float)
    p_plan.add_argument("--style")
    p_plan.add_argument("--json", action="store_true")
    args = parser.parse_args()

    if args.cmd == "validate":
        errors = validate()
        if errors:
            for error in errors:
                print("ERROR:", error, file=sys.stderr)
            return 1
        docs = load_docs()
        print(f"ok: {len(docs['shots']['shot_cards'])} shot cards, {len(docs['shots']['joins'])} joins, "
              f"{len(docs['shots']['camera_families'])} camera families, {len(docs['motion']['physics'])} physics, "
              f"{len(docs['sound']['palettes'])} sound palettes, {len(docs['ui_motion']['interactions'])} UI interactions and "
              f"{len(docs['sources']['sources'])} sources valid")
        return 0
    try:
        docs = load_docs()
        errors = validate_docs(docs)
        if errors:
            raise CraftError("; ".join(errors))
        if args.cmd == "list":
            kinds = list(LISTINGS) if args.kind == "all" else [args.kind]
            for kind in kinds:
                print(f"## {kind}")
                for line in LISTINGS[kind](docs):
                    print(line)
            return 0
        if args.cmd == "show":
            found = find_entry(docs, args.id)
            if not found:
                raise CraftError(f"no reference entry with id {args.id!r}")
            print(json.dumps(found, indent=2))
            return 0
        if args.cmd == "plan":
            plan = plan_format(args.format, seed=args.seed, runtime_seconds=args.runtime, style_id=args.style)
            if args.json:
                print(json.dumps(plan, indent=2))
            else:
                print(render_plan_text(plan))
            return 0
    except CraftError as error:
        print("ERROR:", error, file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
