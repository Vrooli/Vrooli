#!/usr/bin/env python3
"""The Video Studio decision tree: compose a fair-use production plan.

This is the missing mental model made executable. A plan is built by *mixing*
library items from more than one source, never by cloning a single channel:

- the **spine** (a reference channel or a production kit) lends the narrative
  loop: topic selection, narrative, pacing, format and runtime;
- the **look** (a different channel, kit, or a named style) lends the visual
  grammar: style, palette, typography, motion and camera;
- the **captions** come from a text/caption kit (channels and kits do not route
  captions, so this is always a graft);
- the **packaging** lends title/thumbnail guidance.

Because a plan pulls its spine from one source and its look from another, the
result is a remix rather than a copy, which is what makes the output ours and
fair. The composer reports the provenance of every element and a `clone_risk`,
and it carries each source's `copy_without` constraints into the handoff.

Registries live under `templates/video/`. Nothing here renders or publishes;
it produces the brief a producer or agent acts on.

Usage:
    python3 tools/media-production/studio_plan.py sources
    python3 tools/media-production/studio_plan.py plan --channel kurzgesagt --topic "the end of the universe"
    python3 tools/media-production/studio_plan.py plan --kit math-video --visual 3blue1brown --json
    python3 tools/media-production/studio_plan.py validate
"""
from __future__ import annotations

import argparse
import json
import random
import sys
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parents[2]
VIDEO_DIR = ROOT / "templates" / "video"
CHANNELS_DIR = VIDEO_DIR / "channels"
KITS_DIR = VIDEO_DIR / "kits"
FORMATS_DIR = VIDEO_DIR / "formats"
STYLES_FILE = VIDEO_DIR / "styles" / "catalog.json"
CAPTION_KITS_FILE = VIDEO_DIR / "craft" / "text" / "kits.json"
CAPABILITIES_DIR = VIDEO_DIR / "capabilities"
ADAPTERS_DIR = VIDEO_DIR / "adapters"

SCHEMA = "vrooli.video.production-plan/v1"

# Capabilities every film needs regardless of source.
BASE_CAPABILITIES = ["research", "review", "delivery"]


class PlanError(Exception):
    pass


def load_json(path: Path) -> Any:
    try:
        return json.loads(path.read_text(encoding="utf-8"))
    except FileNotFoundError:
        raise PlanError(f"missing data file: {path}") from None
    except json.JSONDecodeError as error:
        raise PlanError(f"{path}: {error}") from None


def _records_dir(directory: Path) -> list[dict]:
    if not directory.is_dir():
        return []
    out = []
    for path in sorted(directory.glob("*.json")):
        record = load_json(path)
        if isinstance(record, dict):
            out.append(record)
    return out


def load_channels() -> list[dict]:
    return _records_dir(CHANNELS_DIR)


def load_kits() -> list[dict]:
    return _records_dir(KITS_DIR)


def load_formats() -> dict[str, dict]:
    return {rec.get("id", ""): rec for rec in _records_dir(FORMATS_DIR) if rec.get("id")}


def load_styles() -> dict[str, dict]:
    catalog = load_json(STYLES_FILE)
    return {style.get("id", ""): style for style in catalog.get("styles", []) if style.get("id")}


def load_caption_kits() -> dict[str, dict]:
    data = load_json(CAPTION_KITS_FILE)
    return {kit.get("id", ""): kit for kit in data.get("kits", []) if kit.get("id")}


def load_capabilities() -> dict[str, dict]:
    return {rec.get("id", ""): rec for rec in _records_dir(CAPABILITIES_DIR) if rec.get("id")}


def load_adapters() -> dict[str, dict]:
    return {rec.get("id", ""): rec for rec in _records_dir(ADAPTERS_DIR) if rec.get("id")}


def routes_of(record: dict) -> dict[str, list[str]]:
    """Normalize channels and kits to one route shape."""
    nested = record.get("routes") or {}
    return {
        "formats": list(nested.get("formats") or record.get("formats") or []),
        "styles": list(nested.get("styles") or record.get("styles") or []),
        "capabilities": list(nested.get("capabilities") or record.get("capabilities") or []),
        "adapters": list(nested.get("adapters") or record.get("adapters") or []),
    }


def kind_of(record: dict) -> str:
    return "kit" if record.get("schema", "").endswith("production-kit/v1") else "channel"


def find_anchor(anchor_id: str) -> tuple[dict, str] | None:
    for record in load_channels():
        if record.get("id") == anchor_id:
            return record, "channel"
    for record in load_kits():
        if record.get("id") == anchor_id:
            return record, "kit"
    return None


def _pick(candidates: list[str], seed: int) -> str:
    ordered = sorted(set(c for c in candidates if c))
    if not ordered:
        return ""
    return ordered[random.Random(seed).randrange(len(ordered))]


def _resolve_visual(visual: str | None, spine_id: str, spine: dict, seed: int,
                    styles: dict[str, dict], category: str | None) -> dict:
    """Resolve the look source: an explicit style id, an explicit channel/kit, or an auto-mix."""
    if visual:
        if visual in styles:
            style = styles[visual]
            return {"source_kind": "style", "source_id": visual, "source_name": style.get("name", visual),
                    "style": visual, "record": None, "auto": False}
        found = find_anchor(visual)
        if not found:
            raise PlanError(f"--visual {visual!r} is neither a known style nor a channel/kit")
        record, kind = found
        return {"source_kind": kind, "source_id": visual, "source_name": record.get("name", visual),
                "style": "", "record": record, "auto": False}

    # Auto-mix: prefer a different source of the same kind whose styles differ from the spine's.
    spine_styles = set(routes_of(spine)["styles"])
    spine_kind = kind_of(spine)
    pool = [r for r in (load_channels() + load_kits()) if r.get("id") != spine_id]
    same_kind = [r for r in pool if kind_of(r) == spine_kind]
    differing = [r for r in same_kind if set(routes_of(r)["styles"]) - spine_styles]
    candidates = differing or same_kind or pool
    if not candidates:
        return {"source_kind": "style", "source_id": "", "source_name": "(none)",
                "style": "", "record": None, "auto": True}
    record = candidates[random.Random(seed + 7).randrange(len(candidates))]
    return {"source_kind": kind_of(record), "source_id": record.get("id", ""),
            "source_name": record.get("name", ""), "style": "", "record": record, "auto": True}


def _style_candidates(look: dict, category: str | None, styles: dict[str, dict]) -> list[str]:
    if look.get("style"):
        return [look["style"]]
    candidates = routes_of(look["record"])["styles"] if look.get("record") else []
    if category:
        filtered = [s for s in candidates if styles.get(s, {}).get("category") == category]
        candidates = filtered or candidates
    return candidates


def compose(channel: str | None = None, kit: str | None = None, visual: str | None = None,
            caption: str | None = None, packaging: str | None = None, category: str | None = None,
            topic: str = "", seed: int = 1) -> dict:
    if bool(channel) == bool(kit):
        raise PlanError("provide exactly one of --channel or --kit")

    formats = load_formats()
    styles = load_styles()
    caption_kits = load_caption_kits()

    anchor_id = channel or kit or ""
    found = find_anchor(anchor_id)
    if not found:
        raise PlanError(f"unknown spine source {anchor_id!r} (see `sources`)")
    spine, spine_kind = found
    spine_routes = routes_of(spine)

    # --- format (spine's narrative container) ---
    fmt_candidates = [f for f in spine_routes["formats"] if f in formats]
    if category:
        narrowed = [f for f in fmt_candidates if formats[f].get("category") == category]
        fmt_candidates = narrowed or fmt_candidates
    if not fmt_candidates:
        raise PlanError(f"spine {anchor_id!r} routes no known formats; cannot compose")
    format_key = _pick(fmt_candidates, seed)
    fmt = formats[format_key]

    # --- look (a different source, so the plan is a remix) ---
    look = _resolve_visual(visual, anchor_id, spine, seed, styles, category)
    style_key = _pick(_style_candidates(look, category, styles), seed + 3)
    style = styles.get(style_key, {})
    if not style_key:
        raise PlanError(f"look source {look.get('source_id') or '(auto)'} routes no known styles; pass --visual <style|channel|kit>")

    # --- captions (always a graft; anchors do not route caption kits) ---
    caption_key = caption or _pick(list(caption_kits.keys()), seed + 5)
    if caption_key not in caption_kits:
        raise PlanError(f"unknown caption kit {caption_key!r}")
    cap = caption_kits[caption_key]

    # --- packaging (titles + thumbnail guidance) ---
    pack_id = packaging
    if not pack_id:
        if spine_kind == "channel":
            pack_id = anchor_id
        elif look.get("source_kind") == "channel":
            pack_id = look["source_id"]
        else:
            pack_id = anchor_id
    pack_found = find_anchor(pack_id)
    if not pack_found:
        raise PlanError(f"unknown packaging source {pack_id!r}")
    pack_rec, pack_kind = pack_found
    pack_guidance = pack_rec.get("packaging") or pack_rec.get("promise") or ""

    # --- capabilities + adapters (union across the mixed sources) ---
    look_routes = routes_of(look["record"]) if look.get("record") else {"capabilities": [], "adapters": []}
    capabilities = sorted(set(spine_routes["capabilities"]) | set(look_routes["capabilities"]) | set(BASE_CAPABILITIES))
    adapters = sorted(set(spine_routes["adapters"]) | set(look_routes["adapters"]))

    # --- runtime: spine clamped into the format's band ---
    runtime = _runtime(spine.get("runtime") or {}, fmt.get("runtime_seconds") or {})

    # --- research + citations ---
    educational = (spine.get("kind") == "educational"
                   or "education" in (fmt.get("category") or ""))
    research = {
        "required": educational,
        "citations": educational,
        "posture": ["research", "sourcing"] if educational else ["research"],
        "note": ("Educational/factual film: attach a cited research note for every claim and a "
                 "rights/provenance record for every sourced asset; the operator holds publication."
                 if educational else "Attach a provenance record for every sourced asset."),
    }

    # --- fair-use mix provenance + clone risk ---
    mix = [
        {"element": "format", "value": format_key, "source": anchor_id, "role": "spine"},
        {"element": "narrative", "value": "topic_selection+narrative+pacing", "source": anchor_id, "role": "spine"},
        {"element": "style", "value": style_key, "source": look.get("source_id") or "(auto)", "role": "look"},
        {"element": "captions", "value": caption_key, "source": caption_key, "role": "caption"},
        {"element": "packaging", "value": "title+thumbnail", "source": pack_id, "role": "packaging"},
    ]
    anchor_sources = {anchor_id, look.get("source_id") or "", pack_id} - {""}
    if len(anchor_sources) >= 2:
        clone_risk = "low"
    elif caption_key:
        clone_risk = "elevated"
    else:
        clone_risk = "high"

    copy_without = sorted(set(spine.get("copy_without") or []))
    fair_use = (
        f"Built from {len(anchor_sources)} anchor source(s) ({', '.join(sorted(anchor_sources))}) plus the "
        f"'{caption_key}' caption kit. Spine from '{anchor_id}', look from '{look.get('source_id') or 'auto'}'. "
        "This is a remix, not a copy: never reuse a source's protected assets, mascot, palette, music or scripts."
    )

    plan = {
        "schema": SCHEMA,
        "topic": topic,
        "seed": seed,
        "spine": {
            "source_kind": spine_kind, "source_id": anchor_id, "source_name": spine.get("name", anchor_id),
            "promise": spine.get("promise", ""), "topic_selection": spine.get("topic_selection", ""),
            "narrative": spine.get("narrative", ""), "pacing": spine.get("pacing", ""),
            "audio": spine.get("audio", ""), "format": format_key, "format_name": fmt.get("name", format_key),
            "structure": fmt.get("structure", []), "hook": fmt.get("hook", {}),
        },
        "look": {
            "source_kind": look.get("source_kind"), "source_id": look.get("source_id"),
            "source_name": look.get("source_name"), "auto_mixed": look.get("auto", False),
            "style": style_key, "style_name": style.get("name", style_key),
            "visual_grammar": (look.get("record") or style).get("visual_grammar") or style.get("description", ""),
            "palette": style.get("palette", []), "typography": style.get("typography", ""),
            "motion_grammar": style.get("motion_grammar", ""), "camera": style.get("camera", ""),
            "invariants": style.get("invariants", []),
        },
        "captions": {
            "source_id": caption_key, "name": cap.get("name", caption_key),
            "caption_family": cap.get("caption_family", ""), "hook_lockup_family": cap.get("hook_lockup_family", ""),
            "overlay_roles": cap.get("overlay_roles", []), "reveals": cap.get("reveals", []),
        },
        "packaging": {"source_kind": pack_kind, "source_id": pack_id, "guidance": pack_guidance},
        "runtime_seconds": runtime,
        "capabilities": capabilities,
        "adapters": adapters,
        "research": research,
        "mix": mix,
        "clone_risk": clone_risk,
        "fair_use": fair_use,
        "copy_without": copy_without,
    }
    plan["handoff"] = _handoff(plan)
    return plan


def _runtime(spine: dict, fmt: dict) -> dict:
    src = {"min": spine.get("min"), "max": spine.get("max"), "default": spine.get("default")}
    band = {"min": fmt.get("min"), "max": fmt.get("max"), "default": fmt.get("default")}
    if all(isinstance(band.get(k), (int, float)) for k in ("min", "max", "default")):
        lo = max(int(src.get("min") or band["min"]), int(band["min"]))
        hi = min(int(src.get("max") or band["max"]), int(band["max"]))
        if lo > hi:  # no overlap: trust the format
            lo, hi = int(band["min"]), int(band["max"])
        default = int(src.get("default") or band["default"])
        default = min(max(default, lo), hi)
        return {"min": lo, "max": hi, "default": default}
    if isinstance(src.get("default"), (int, float)):
        return {"min": int(src.get("min") or src["default"]), "max": int(src.get("max") or src["default"]),
                "default": int(src["default"])}
    return {"min": 0, "max": 0, "default": 0}


def _handoff(plan: dict) -> str:
    spine, look, cap = plan["spine"], plan["look"], plan["captions"]
    rt = plan["runtime_seconds"]
    lines = []
    topic = plan.get("topic") or "<topic>"
    lines.append(f"Produce a {rt['default']}s ({rt['min']}-{rt['max']}s) film on: {topic}.")
    lines.append("")
    lines.append(f"SPINE (narrative) from {spine['source_kind']} '{spine['source_id']}' ({spine['source_name']}):")
    if spine.get("topic_selection"):
        lines.append(f"  - topic selection: {spine['topic_selection']}")
    if spine.get("narrative"):
        lines.append(f"  - narrative: {spine['narrative']}")
    if spine.get("pacing"):
        lines.append(f"  - pacing: {spine['pacing']}")
    if spine.get("audio"):
        lines.append(f"  - audio: {spine['audio']}")
    lines.append(f"  - format: {spine['format']} ({spine['format_name']})")
    lines.append("")
    lines.append(f"LOOK (visual grammar) from {look['source_kind']} '{look['source_id']}' "
                 f"({look['source_name']}{' — auto-mixed' if look.get('auto_mixed') else ''}):")
    lines.append(f"  - style: {look['style']} ({look['style_name']})")
    if look.get("visual_grammar"):
        lines.append(f"  - grammar: {look['visual_grammar']}")
    if look.get("motion_grammar"):
        lines.append(f"  - motion: {look['motion_grammar']}")
    pal = ", ".join(p.get("hex", "") for p in (look.get("palette") or []) if isinstance(p, dict))
    if pal:
        lines.append(f"  - palette: {pal}")
    lines.append("")
    lines.append(f"CAPTIONS from caption kit '{cap['source_id']}' ({cap['name']}): "
                 f"{cap.get('caption_family', '')} / {cap.get('hook_lockup_family', '')}.")
    lines.append(f"PACKAGING: {plan['packaging'].get('guidance') or '(spine guidance)'}")
    lines.append("")
    lines.append(f"Capabilities: {', '.join(plan['capabilities'])}")
    lines.append(f"Adapters: {', '.join(plan['adapters'])}")
    lines.append(f"Research: {'required' if plan['research']['required'] else 'light'}; "
                 f"citations {'required' if plan['research']['citations'] else 'optional'} — {plan['research']['note']}")
    lines.append("")
    lines.append(f"Fair use ({plan['clone_risk']} clone risk): {plan['fair_use']}")
    if plan["copy_without"]:
        lines.append("Never:")
        for item in plan["copy_without"]:
            lines.append(f"  - {item}")
    lines.append("")
    lines.append("Next: `video-studio productions create --kit <kit> --format "
                 f"{spine['format']}` (or the closest kit), lock the style card, register the master with a "
                 "render receipt, then ask the operator for an exact-version review.")
    return "\n".join(lines)


def cmd_sources(args) -> int:
    rows = []
    for record in load_channels():
        rows.append(("channel", record.get("id"), record.get("kind"), record.get("name")))
    for record in load_kits():
        rows.append(("kit", record.get("id"), record.get("kind"), record.get("name")))
    if args.json:
        print(json.dumps({"schema": "vrooli.video.plan-sources/v1",
                          "sources": [{"kind": k, "id": i, "class": c, "name": n} for k, i, c, n in rows]}, indent=2))
        return 0
    for kind, ident, klass, name in rows:
        print(f"{kind:7} {ident:24} {str(klass):12} {name}")
    return 0


def cmd_plan(args) -> int:
    plan = compose(channel=args.channel, kit=args.kit, visual=args.visual, caption=args.caption,
                   packaging=args.packaging, category=args.category, topic=args.topic, seed=args.seed)
    if args.json:
        print(json.dumps(plan, indent=2))
    else:
        print(plan["handoff"])
    return 0


def validation_errors() -> list[str]:
    """Compose a plan for every source; return the list of problems (empty == clean)."""
    errors = []
    sources = [(c.get("id"), c) for c in load_channels()] + [(k.get("id"), k) for k in load_kits()]
    for sid, _ in sources:
        found = find_anchor(sid)
        if not found:
            errors.append(f"studio plan {sid}: not found")
            continue
        try:
            plan = compose(channel=sid if found[1] == "channel" else None,
                           kit=sid if found[1] == "kit" else None, seed=1)
        except PlanError as error:
            errors.append(f"studio plan {sid}: {error}")
            continue
        if not plan["spine"]["format"] or not plan["look"]["style"] or not plan["captions"]["source_id"]:
            errors.append(f"studio plan {sid}: incomplete plan")
        if plan["clone_risk"] == "high":
            errors.append(f"studio plan {sid}: auto-mix still clone risk high")
    return errors


def cmd_validate(args) -> int:
    errors = validation_errors()
    count = len(load_channels()) + len(load_kits())
    if errors:
        print(f"FAIL: {len(errors)} source(s) could not compose a clean plan")
        for error in errors:
            print(f"  - {error}")
        return 1
    print(f"ok: {count} sources compose a clean, mixed production plan")
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="cmd", required=True)

    p_sources = sub.add_parser("sources", help="List spine/look/packaging sources")
    p_sources.add_argument("--json", action="store_true")
    p_sources.set_defaults(func=cmd_sources)

    p_plan = sub.add_parser("plan", help="Compose one production plan")
    group = p_plan.add_mutually_exclusive_group(required=True)
    group.add_argument("--channel", help="Spine reference channel id")
    group.add_argument("--kit", help="Spine production kit id")
    p_plan.add_argument("--visual", help="Look source: a style id, or a different channel/kit id (auto-mixed when omitted)")
    p_plan.add_argument("--caption", help="Caption kit id (a graft source)")
    p_plan.add_argument("--packaging", help="Packaging source id (defaults to the spine)")
    p_plan.add_argument("--category", help="Restrict format/style to a category")
    p_plan.add_argument("--topic", default="", help="The episode topic for the handoff")
    p_plan.add_argument("--seed", type=int, default=1)
    p_plan.add_argument("--json", action="store_true")
    p_plan.set_defaults(func=cmd_plan)

    p_validate = sub.add_parser("validate", help="Compose a plan for every source and check it is a clean mix")
    p_validate.set_defaults(func=cmd_validate)

    args = parser.parse_args()
    try:
        return args.func(args)
    except PlanError as error:
        print(f"error: {error}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
