#!/usr/bin/env python3
"""Poster registry, typography measurement and slot-based layout planning.

The renderer and CLI share this module so poster quality checks run on the same
measured boxes that are drawn: slot safe margins, balanced line breaks, fitted
type sizes, palette contrast and real-art requirements.
"""
from __future__ import annotations

import base64
import json
import math
import random
import re
from functools import lru_cache
from pathlib import Path
from typing import Callable

ROOT = Path(__file__).resolve().parents[3]
CATALOG_DIR = Path(__file__).resolve().parents[1] / "catalog"
REGISTRY = CATALOG_DIR / "poster-archetypes.json"
LAYOUTS = CATALOG_DIR / "poster-layouts.json"
FONT_MANIFEST = ROOT / "packages" / "design-fonts" / "fonts" / "manifest.json"
FONT_DIR = FONT_MANIFEST.parent
FLOORS_CLI = ROOT / "packages" / "video-floors" / "bin" / "rules.mjs"

HEX_RE = re.compile(r"^#[0-9a-fA-F]{6}$")
REQUIRED_ARCHETYPE = [
    "id", "code", "name", "idea_type", "layout", "layout_template", "art_requirement",
    "headline_treatment", "art_brief", "picture_share", "headline_words",
    "headline_size_share", "headline_case", "headline_weight", "headline_tracking",
    "headline_align", "type_picture_relation", "colour_strategy",
    "colour_strategy_id", "logo", "typeface_family", "font_role", "design_aesthetics", "exemplars",
]
ALLOWED_TREATMENTS = {"plain", "quiet", "boxed", "period", "ui"}
ALLOWED_ART = {"required", "optional", "none"}


class PosterError(Exception):
    pass


def load_registry() -> dict:
    return json.loads(REGISTRY.read_text(encoding="utf-8"))


def load_layouts() -> dict:
    return json.loads(LAYOUTS.read_text(encoding="utf-8"))


def design_ids() -> set[str]:
    ids: set[str] = set()
    for path in sorted((ROOT / "templates" / "design" / "aesthetics").glob("*.json")):
        data = json.loads(path.read_text(encoding="utf-8"))
        for record in data.get("records", []):
            if record.get("id"):
                ids.add(record["id"])
    return ids


def word_count(text: str) -> int:
    return len(re.findall(r"[A-Za-z0-9'’-]+", text or ""))


def _rgb(hex_color: str) -> tuple[int, int, int]:
    clean = hex_color.lstrip("#")
    return tuple(int(clean[i : i + 2], 16) for i in (0, 2, 4))


def relative_luminance(hex_color: str) -> float:
    vals = []
    for c in _rgb(hex_color):
        v = c / 255
        vals.append(v / 12.92 if v <= 0.03928 else ((v + 0.055) / 1.055) ** 2.4)
    return 0.2126 * vals[0] + 0.7152 * vals[1] + 0.0722 * vals[2]


def contrast_ratio(fg: str, bg: str) -> float:
    a, b = relative_luminance(fg), relative_luminance(bg)
    return (max(a, b) + 0.05) / (min(a, b) + 0.05)


def best_text_on(bg: str, palette: dict) -> tuple[str, float]:
    candidates = [palette["ink"], palette["on_surface"], "#111111", "#ffffff"]
    scored = [(contrast_ratio(c, bg), c) for c in dict.fromkeys(candidates)]
    scored.sort(reverse=True)
    ratio, color = scored[0]
    return color, ratio


def rect_intersects(a: tuple[float, float, float, float], b: tuple[float, float, float, float]) -> bool:
    ax, ay, aw, ah = a
    bx, by, bw, bh = b
    return ax < bx + bw and bx < ax + aw and ay < by + bh and by < ay + ah


def validate() -> list[str]:
    errors: list[str] = []
    try:
        data = load_registry()
        layouts = load_layouts()
    except Exception as exc:  # noqa: BLE001
        return [f"cannot load poster data: {exc}"]

    if data.get("schema") != "vrooli.video.poster-archetypes/v1":
        errors.append("registry schema must be vrooli.video.poster-archetypes/v1")
    if layouts.get("schema") != "vrooli.video.poster-layouts/v1":
        errors.append("layouts schema must be vrooli.video.poster-layouts/v1")
    if data.get("layouts") not in {"catalog/poster-layouts.json", "scenarios/graphics-studio/catalog/poster-layouts.json"}:
        errors.append("registry layouts pointer must name catalog/poster-layouts.json")

    type_scale = layouts.get("type_scale", {})
    min_end = type_scale.get("min_endline_share", 0.017)
    min_brand = type_scale.get("min_brand_share", 0.019)
    min_head = type_scale.get("min_headline_share", 0.045)
    peak_ratio = type_scale.get("peak_ratio", 2.6)
    if min_head < min_end * peak_ratio:
        errors.append("type_scale min_headline_share must satisfy peak_ratio against min_endline_share")
    if min_head < min_end * 2.5:
        errors.append("type_scale headline floor is incompatible with poster-one-peak")

    # Surfaces
    surfaces = layouts.get("surfaces", {})
    if not surfaces:
        errors.append("poster-layouts surfaces must not be empty")
    for sid, surf in surfaces.items():
        for key in ("width", "height", "safe_margin"):
            if not isinstance(surf.get(key), (int, float)) or surf[key] <= 0:
                errors.append(f"surface {sid}: {key} must be positive")
        if surf.get("safe_margin", 0) > 0.12:
            errors.append(f"surface {sid}: safe_margin is implausibly large")

    # Layout templates
    templates = layouts.get("templates", {})
    templates_ids = set(templates)
    if len(templates_ids) < 6:
        errors.append("poster-layouts must define at least 6 layout templates")
    for tid, template in templates.items():
        slots = template.get("slots", {})
        for role in ("headline", "endline", "brand"):
            if role not in slots:
                errors.append(f"layout {tid}: missing slot {role}")
        text_rects = []
        for role, slot in slots.items():
            for key in ("x", "y", "w", "h"):
                if not isinstance(slot.get(key), (int, float)):
                    errors.append(f"layout {tid}/{role}: {key} must be a number")
            x, y, w, h = (slot.get(k, 0) for k in ("x", "y", "w", "h"))
            if x < 0.05 or y < 0.05 or x + w > 0.95 or y + h > 0.95:
                errors.append(f"layout {tid}/{role}: slot leaves the 5% safe margin")
            if w <= 0 or h <= 0:
                errors.append(f"layout {tid}/{role}: slot has non-positive size")
            rect = (x, y, w, h)
            for other_role, other in text_rects:
                if rect_intersects(rect, other):
                    errors.append(f"layout {tid}: text slots {role} and {other_role} overlap")
            text_rects.append((role, rect))
            if not slot.get("role"):
                errors.append(f"layout {tid}/{role}: slot role is required")
        if template.get("art_mode") not in {"image-full-bleed", "image-split", "optional-screenshot", "none"}:
            errors.append(f"layout {tid}: unknown art_mode {template.get('art_mode')!r}")
        if template.get("requires_art") and template.get("art_mode") != "image-split" and template.get("art_mode") != "image-full-bleed":
            errors.append(f"layout {tid}: requires_art needs an image art mode")
        if "art_slot" in template:
            slot = template["art_slot"]
            if not (0 <= slot.get("x", -1) <= 1 and 0 <= slot.get("y", -1) <= 1 and slot.get("w", 0) > 0 and slot.get("h", 0) > 0):
                errors.append(f"layout {tid}: invalid art_slot")
            if slot.get("x", 0) + slot.get("w", 0) > 1.001 or slot.get("y", 0) + slot.get("h", 0) > 1.001:
                errors.append(f"layout {tid}: art_slot bleeds outside canvas")

    # Palettes
    palettes = data.get("palettes", [])
    if len(palettes) < 4:
        errors.append("at least 4 palettes required")
    palette_ids: set[str] = set()
    for palette in palettes:
        pid = palette.get("id", "")
        if not pid or pid in palette_ids:
            errors.append(f"palette id missing or duplicate: {pid!r}")
        palette_ids.add(pid)
        for key in ("ground", "ink", "surface", "on_surface", "accent", "on_accent", "muted"):
            if not HEX_RE.match(str(palette.get(key, ""))):
                errors.append(f"palette {pid}: {key} must be #rrggbb")
        if all(HEX_RE.match(str(palette.get(k, ""))) for k in ("ground", "ink", "surface", "on_surface", "accent", "on_accent")):
            for fg, bg, label in (("ink", "ground", "ink/ground"), ("on_surface", "surface", "on_surface/surface"), ("on_accent", "accent", "on_accent/accent")):
                ratio = contrast_ratio(palette[fg], palette[bg])
                if ratio < 4.5:
                    errors.append(f"palette {pid}: {label} contrast {ratio:.2f} is below 4.5")

    # Typefaces
    typefaces = data.get("typefaces", [])
    roles: set[str] = set()
    face_ids = set()
    for face in typefaces:
        if not face.get("id") or not face.get("family"):
            errors.append(f"typeface record incomplete: {face!r}")
        face_ids.add(face.get("id"))
        roles.update(face.get("roles", []))
    if not {"archivo", "literata", "andika"} <= face_ids:
        errors.append("typefaces must include bundled archivo, literata and andika")
    manifest = json.loads(FONT_MANIFEST.read_text(encoding="utf-8"))
    font_ids = {f.get("id") for f in manifest.get("fonts", [])}
    if not {"archivo", "literata", "andika"} <= font_ids:
        errors.append("design-fonts manifest must provide archivo, literata and andika")
    for face in manifest.get("fonts", []):
        if not (FONT_DIR / Path(face["file"]).name).is_file():
            errors.append(f"missing bundled font bytes for {face.get('id')}")

    # Archetypes
    aes = design_ids()
    archetypes = data.get("archetypes", [])
    if len(archetypes) != 16:
        errors.append(f"expected 16 archetypes, found {len(archetypes)}")
    seen_ids: set[str] = set()
    seen_codes: set[str] = set()
    for a in archetypes:
        label = a.get("id", a.get("code", "?"))
        for key in REQUIRED_ARCHETYPE:
            if key not in a or a[key] in ("", None, []):
                errors.append(f"archetype {label}: missing or empty {key}")
        if label in seen_ids:
            errors.append(f"duplicate archetype id {label}")
        seen_ids.add(label)
        if a.get("code") in seen_codes:
            errors.append(f"duplicate archetype code {a.get('code')}")
        seen_codes.add(a.get("code"))
        template = templates.get(a.get("layout_template"))
        if not template:
            errors.append(f"archetype {label}: unknown layout_template {a.get('layout_template')!r}")
        else:
            if template.get("requires_art") and a.get("art_requirement") != "required":
                errors.append(f"archetype {label}: template requires art but art_requirement is {a.get('art_requirement')!r}")
            if a.get("art_requirement") == "required" and template.get("art_mode") == "none":
                errors.append(f"archetype {label}: art is required but layout template has no art layer")
        if a.get("art_requirement") not in ALLOWED_ART:
            errors.append(f"archetype {label}: unknown art_requirement {a.get('art_requirement')!r}")
        if a.get("headline_treatment") not in ALLOWED_TREATMENTS:
            errors.append(f"archetype {label}: unknown headline_treatment {a.get('headline_treatment')!r}")
        if a.get("art_requirement") == "required" and a.get("fallback_art"):
            errors.append(f"archetype {label}: required-art archetypes must not declare fallback_art")
        words = a.get("headline_words", [])
        if not (isinstance(words, list) and len(words) == 2 and 1 <= words[0] <= words[1] <= 9):
            errors.append(f"archetype {label}: headline_words must be [min,max] inside 1..9")
        size = a.get("headline_size_share", [])
        if not (isinstance(size, list) and len(size) == 2 and min_head <= size[0] <= size[1] <= 0.45):
            errors.append(f"archetype {label}: headline_size_share must be [min,max] inside {min_head}..0.45")
        for aesthetic in a.get("design_aesthetics", []):
            if aesthetic not in aes:
                errors.append(f"archetype {label}: unknown design aesthetic {aesthetic!r}")
        if a.get("font_role") not in roles:
            errors.append(f"archetype {label}: font_role {a.get('font_role')!r} not declared")
        if not str(a.get("headline_tracking", "")).endswith("em"):
            errors.append(f"archetype {label}: headline_tracking must be an em value")
        relation = str(a.get("type_picture_relation", "")).lower()
        if relation in {"separate-band", "band-above-picture", "split-from-picture"}:
            errors.append(f"archetype {label}: forbidden split-headline relation")
    randomisation = data.get("randomisation", {})
    if not randomisation.get("hard_banned_typefaces"):
        errors.append("randomisation.hard_banned_typefaces is required")
    return errors


@lru_cache(maxsize=4)
def _font_manifest() -> dict:
    return json.loads(FONT_MANIFEST.read_text(encoding="utf-8"))


def font_entries() -> dict[str, dict]:
    return {entry["id"]: entry for entry in _font_manifest().get("fonts", [])}


def font_file_path(face_id: str) -> Path:
    entries = font_entries()
    if face_id not in entries:
        # Mono/system fallback uses the bundled grotesk for measurement only.
        face_id = "archivo"
    return FONT_DIR / Path(entries[face_id]["file"]).name


def font_faces_css(face_ids: set[str]) -> dict[str, str]:
    out: dict[str, str] = {}
    entries = font_entries()
    for fid in face_ids:
        if fid not in entries:
            continue
        entry = entries[fid]
        path = FONT_DIR / Path(entry["file"]).name
        data = base64.b64encode(path.read_bytes()).decode("ascii")
        out[fid] = (
            f"@font-face{{font-family:\"{entry['family']}\";"
            f"src:url(data:font/ttf;base64,{data}) format('truetype');font-display:block}}"
        )
    return out


def choose_face(registry: dict, font_role: str, rng, pinned: str | None = None) -> dict:
    faces = registry.get("typefaces", [])
    if pinned:
        for face in faces:
            if face["id"] == pinned:
                return face
        raise PosterError(f"unknown typeface {pinned!r}; choose from {[f['id'] for f in faces]}")
    matches = [f for f in faces if font_role in f.get("roles", [])]
    pool = matches or [f for f in faces if f["id"] in {"archivo", "literata", "andika"}]
    return rng.choice(pool)


PALETTE_PREFERENCES = {
    "dark-field-one-glow": ["black-lime", "cobalt-cream", "ultramarine-white"],
    "brand-colour-as-picture": ["cobalt-cream", "ultramarine-white", "pink-teal", "butter-moss"],
    "period-palette": ["oxblood-sand", "newsprint-red", "cream-vermilion"],
    "full-saturation-fluoro": ["butter-moss", "pink-teal", "cobalt-cream", "tomato-indigo"],
    "two-colours-plus-neutral": ["cream-vermilion", "tomato-indigo", "sage-charcoal", "newsprint-red"],
}


def choose_palette(registry: dict, colour_strategy_id: str, rng, pinned: str | None = None) -> dict:
    palettes = registry.get("palettes", [])
    if pinned:
        for p in palettes:
            if p["id"] == pinned:
                return p
        raise PosterError(f"unknown palette {pinned!r}; choose from {[p['id'] for p in palettes]}")
    preferred = PALETTE_PREFERENCES.get(colour_strategy_id, [])
    pool = [p for p in palettes if p["id"] in preferred] or palettes
    return rng.choice(pool)


def pick_card(registry: dict, args) -> dict:
    layouts = load_layouts()
    rng = random.Random(args.seed)
    archetypes = registry["archetypes"]
    # Optional resource filter: an explicit --no-art returns only composable typographic layouts.
    if getattr(args, "archetype", None):
        pool = [a for a in archetypes if a["id"] == args.archetype]
        if not pool:
            raise PosterError(f"unknown archetype {args.archetype!r}; choose from {[a['id'] for a in archetypes]}")
        archetype = pool[0]
    else:
        if getattr(args, "no_art", False):
            pool = [a for a in archetypes if a.get("art_requirement") != "required"]
        else:
            pool = archetypes
        if not pool:
            raise PosterError("no archetypes match those filters")
        archetype = rng.choice(pool)
    palette = choose_palette(registry, archetype["colour_strategy_id"], rng, getattr(args, "palette", None))
    face = choose_face(registry, archetype["font_role"], rng, getattr(args, "typeface", None))
    aesthetic = rng.choice(archetype["design_aesthetics"])
    surface = getattr(args, "surface", None) or "poster.feed"
    surfaces = layouts["surfaces"]
    if surface not in surfaces:
        raise PosterError(f"unknown surface {surface!r}; choose from {list(surfaces)}")
    surf = surfaces[surface]
    return {
        "schema": "vrooli.video.poster-card/v1",
        "seed": args.seed,
        "surface": {"id": surface, "width": surf["width"], "height": surf["height"], "safe_margin": surf["safe_margin"]},
        "archetype": {k: v for k, v in archetype.items()},
        "palette": palette,
        "typeface": face,
        "design_aesthetic": aesthetic,
        "randomisation_note": registry.get("randomisation", {}).get("rules", []),
    }


# ---- text measurement and fitting ------------------------------------------------


def _parse_tracking(value: str | float) -> float:
    if isinstance(value, (int, float)):
        return float(value)
    m = re.match(r"^(-?[0-9.]+)em$", str(value).strip())
    return float(m.group(1)) if m else 0.0


@lru_cache(maxsize=64)
def _font_metrics(face_id: str, weight: int) -> tuple[dict[int, int], int] | None:
    try:
        from fontTools.ttLib import TTFont
        from fontTools.varLib.instancer import instantiateVariableFont
    except Exception:  # noqa: BLE001
        return None
    path = font_file_path(face_id)
    try:
        font = TTFont(path)
        if "fvar" in font:
            axes = {a.axisTag: (a.minValue, a.defaultValue, a.maxValue) for a in font["fvar"].axes}
            location = {}
            if "wght" in axes:
                lo, _, hi = axes["wght"]
                location["wght"] = max(lo, min(hi, float(weight)))
            if location:
                font = instantiateVariableFont(font, location, inplace=False)
        cmap = font.getBestCmap()
        hmtx = font["hmtx"]
        advances = {}
        for code, glyph in cmap.items():
            advances[code] = hmtx[glyph][0]
        return advances, font["head"].unitsPerEm
    except Exception:  # noqa: BLE001
        return None


def measure_text(text: str, face_id: str, weight: int, size_px: float, tracking_em: float = 0.0) -> float:
    if not text:
        return 0.0
    metrics = _font_metrics(face_id, int(round(weight)))
    if metrics is None:
        # Conservative fallback: wide heavy display glyphs on average.
        advance = 0.64 if weight >= 650 else 0.56
        width = sum(advance if ch != " " else 0.28 for ch in text) * size_px
    else:
        advances, upem = metrics
        total = 0
        for ch in text:
            total += advances.get(ord(ch), int(upem * 0.5))
        width = total / upem * size_px
    width += tracking_em * size_px * max(0, len(text) - 1)
    return width


def wrap_balanced(text: str, measure: Callable[[str], float], max_width: float, max_lines: int) -> list[str] | None:
    words = text.split()
    if not words:
        return []
    if any(measure(word) > max_width + 0.5 for word in words):
        return None
    if len(words) == 1:
        return [words[0]]
    n = len(words)
    width_cache: dict[tuple[int, int], float] = {}

    def line_width(i: int, j: int) -> float:
        key = (i, j)
        if key not in width_cache:
            width_cache[key] = measure(" ".join(words[i:j]))
        return width_cache[key]

    best: dict[tuple[int, int], tuple[float, list[str]]] = {}

    def solve(start: int, lines_left: int) -> tuple[float, list[str]] | None:
        key = (start, lines_left)
        if key in best:
            return best[key]
        if start == n:
            return (0.0, [])
        if lines_left == 0:
            return None
        if n - start == 1:
            width = line_width(start, n)
            if width <= max_width + 0.5:
                result = (0.0, [words[start]])
                best[key] = result
                return result
            return None
        choice = None
        # Try every possible next line end; keep enough words for remaining lines.
        max_end = n - (0 if lines_left == 1 else 0)
        for end in range(start + 1, max_end + 1):
            width = line_width(start, end)
            if width > max_width + 0.5:
                break
            rest = solve(end, lines_left - 1) if end < n else (0.0, [])
            if rest is None:
                continue
            slack = max_width - width
            is_last = end == n
            cost = (slack ** 2) * (0.3 if is_last else 1.0) + rest[0]
            if choice is None or cost < choice[0]:
                choice = (cost, [" ".join(words[start:end])] + rest[1])
        if choice is not None:
            best[key] = choice
        return choice

    result = None
    for lines in range(1, max_lines + 1):
        candidate = solve(0, lines)
        if candidate is not None and (result is None or candidate[0] <= result[0]):
            result = candidate
    if result is None:
        return None
    # Prefer the fewest lines if the cost is nearly tied; avoids unnecessary stacks.
    for lines in range(1, max_lines + 1):
        candidate = solve(0, lines)
        if candidate is not None and candidate[0] <= result[0] * 1.08:
            return candidate[1]
    return result[1]


def fit_text(
    text: str,
    face_id: str,
    weight: int,
    tracking_em: float,
    slot_px: tuple[float, float, float, float],
    min_px: int,
    max_px: int,
    max_lines: int,
    line_height: float,
    upper: bool = False,
    width_factor: float = 1.0,
) -> dict | None:
    if not text.strip():
        return None
    display = text.upper() if upper else text
    slot_w = slot_px[2] * 0.94 * width_factor
    slot_h = slot_px[3]

    def attempt(size: int):
        def measure(part: str) -> float:
            return measure_text(part, face_id, weight, size, tracking_em)

        lines = wrap_balanced(display, measure, slot_w, max_lines)
        if not lines:
            return None
        widths = [measure(line) for line in lines]
        if max(widths) > slot_w + 0.5:
            return None
        total_h = len(lines) * size * line_height
        if total_h > slot_h + 0.5:
            return None
        return {
            "size_px": size,
            "lines": lines,
            "line_widths": widths,
            "max_width": max(widths),
            "total_height": total_h,
        }

    if max_px < min_px:
        return None
    if attempt(min_px) is None:
        return None
    lo, hi = min_px, max_px
    best = attempt(lo)
    while lo <= hi:
        mid = (lo + hi) // 2
        result = attempt(mid)
        if result:
            best = result
            lo = mid + 1
        else:
            hi = mid - 1
    return best


def _slot_px(slot: dict, width: int, height: int) -> tuple[float, float, float, float]:
    return (slot["x"] * width, slot["y"] * height, slot["w"] * width, slot["h"] * height)


def _place(fitted: dict, slot: dict, width: int, height: int, align: str, valign: str) -> dict:
    sx, sy, sw, sh = _slot_px(slot, width, height)
    line_w = fitted["max_width"]
    total_h = fitted["total_height"]
    if valign == "bottom":
        y = sy + sh - total_h
    elif valign == "center":
        y = sy + (sh - total_h) / 2
    else:
        y = sy
    if align == "center":
        x = sx + (sw - line_w) / 2
    elif align == "right":
        x = sx + sw - line_w
    else:
        x = sx
    return {
        "box": {
            "x": round(x / width, 5),
            "y": round(y / height, 5),
            "w": round(line_w / width, 5),
            "h": round(total_h / height, 5),
        },
        "px": {"x": round(x, 2), "y": round(y, 2), "w": round(line_w, 2), "h": round(total_h, 2)},
        "lines": fitted["lines"],
        "size_px": fitted["size_px"],
        "size_share": round(fitted["size_px"] / min(width, height), 5),
        "line_height": round(fitted.get("line_height", 1.0), 3),
    }


# ---- image sampling --------------------------------------------------------------


def _image_sample(image_path: str | None, width: int, height: int):
    if not image_path:
        return None
    try:
        from PIL import Image
    except Exception:  # noqa: BLE001
        return None
    try:
        image = Image.open(image_path).convert("RGB")
        target_w = max(64, width // 6)
        target_h = max(64, height // 6)
        scale = max(target_w / image.width, target_h / image.height)
        resized = image.resize((max(1, round(image.width * scale)), max(1, round(image.height * scale))))
        left = (resized.width - target_w) // 2
        top = (resized.height - target_h) // 2
        return resized.crop((left, top, left + target_w, top + target_h))
    except Exception:  # noqa: BLE001
        return None


def _region_luminance(sample, box: dict) -> float | None:
    if sample is None:
        return None
    sw, sh = sample.size
    x0 = max(0, min(sw - 1, int(box["x"] * sw)))
    y0 = max(0, min(sh - 1, int(box["y"] * sh)))
    x1 = max(x0 + 1, min(sw, int((box["x"] + box["w"]) * sw)))
    y1 = max(y0 + 1, min(sh, int((box["y"] + box["h"]) * sh)))
    region = sample.crop((x0, y0, x1, y1))
    pixels = list(region.getdata())
    if not pixels:
        return None
    total = 0.0
    for r, g, b in pixels:
        def channel(v):
            c = v / 255
            return c / 12.92 if c <= 0.03928 else ((c + 0.055) / 1.055) ** 2.4
        total += 0.2126 * channel(r) + 0.7152 * channel(g) + 0.0722 * channel(b)
    return total / len(pixels)


def _region_luminance_stats(sample, box: dict) -> tuple[float, float, float] | None:
    if sample is None:
        return None
    sw, sh = sample.size
    x0 = max(0, min(sw - 1, int(box["x"] * sw)))
    y0 = max(0, min(sh - 1, int(box["y"] * sh)))
    x1 = max(x0 + 1, min(sw, int((box["x"] + box["w"]) * sw)))
    y1 = max(y0 + 1, min(sh, int((box["y"] + box["h"]) * sh)))
    region = sample.crop((x0, y0, x1, y1))
    pixels = list(region.getdata())
    if not pixels:
        return None
    def channel(v):
        c = v / 255
        return c / 12.92 if c <= 0.03928 else ((c + 0.055) / 1.055) ** 2.4
    lums = sorted(0.2126 * channel(r) + 0.7152 * channel(g) + 0.0722 * channel(b) for r, g, b in pixels)
    n = len(lums)
    avg = sum(lums) / n
    low = lums[max(0, int(n * 0.08))]
    high = lums[min(n - 1, int(n * 0.92))]
    return avg, low, high


def _bg_for_luminance(lum: float) -> str:
    # Approximate hex grey for contrast sampling at the average luminance.
    # relative_luminance(#808080) is ~0.216; solve via sRGB inverse on grey.
    v = lum ** (1 / 2.4) * 1.055 - 0.055 if lum > 0.0031308 else lum * 12.92
    c = max(0, min(255, round(v * 255)))
    return f"#{c:02x}{c:02x}{c:02x}"


# ---- planning -------------------------------------------------------------------


def _treat_color(card: dict, template: dict, template_id: str, archetype: dict, role: str, box: dict, image_path: str | None, sample) -> dict:
    palette = card["palette"]
    treatment = archetype.get("headline_treatment", "plain")
    if template_id == "ui-window" and role in {"headline", "endline"}:
        return {"fg": palette["on_surface"], "bg": palette["surface"], "backing": False, "boxed": False, "surface": True}
    if template["art_mode"] == "image-full-bleed":
        if template.get("scrim"):
            return {"fg": palette["ink"], "bg": palette["ground"], "backing": False, "boxed": False, "scrim": True}
        if role == "headline" and treatment == "boxed":
            return {"fg": palette["on_surface"], "bg": palette["surface"], "backing": False, "boxed": True}
        if image_path:
            stats = _region_luminance_stats(sample, box)
            if stats is not None:
                avg, low, high = stats
                low_bg, high_bg = _bg_for_luminance(low), _bg_for_luminance(high)
                required = 3.0 if role == "headline" else 4.5
                candidates = [palette["ink"], "#111111", "#ffffff"]
                scored = []
                for color in candidates:
                    worst = min(contrast_ratio(color, low_bg), contrast_ratio(color, high_bg))
                    scored.append((worst, color))
                scored.sort(reverse=True)
                ratio, fg = scored[0]
                if ratio >= required:
                    return {"fg": fg, "bg": _bg_for_luminance(avg), "backing": False, "boxed": False}
            # Fallback to a solid palette ground backing for honest contrast.
            return {"fg": palette["ink"], "bg": palette["ground"], "backing": True, "boxed": False}
        # Procedural fallback art: caption blocks keep text on a solid ground.
        if (archetype.get("fallback_art") or template.get("fallback_art")) == "period-landscape" and role == "headline":
            return {"fg": palette["ink"], "bg": palette["ground"], "backing": False, "boxed": False}
        return {"fg": palette["ink"], "bg": palette["ground"], "backing": True, "boxed": False}
    if treatment == "boxed" and role == "headline":
        return {"fg": palette["on_surface"], "bg": palette["surface"], "backing": False, "boxed": True}
    return {"fg": palette["ink"], "bg": palette["ground"], "backing": False, "boxed": False}


def plan_poster(card: dict, headline: str, endline: str = "", brand: str = "", image_path: str | None = None) -> dict:
    layouts = load_layouts()
    registry = load_registry()
    template_id = card["archetype"]["layout_template"]
    template = layouts["templates"].get(template_id)
    if not template:
        raise PosterError(f"unknown layout template {template_id!r}")
    archetype = card["archetype"]
    surface = card["surface"]
    width, height = surface["width"], surface["height"]
    short = min(width, height)
    palette = card["palette"]
    face = card["typeface"]
    face_id = face["id"]
    image_path = str(Path(image_path).resolve()) if image_path else None
    if image_path and not Path(image_path).is_file():
        raise PosterError(f"image not found: {image_path}")
    if archetype.get("art_requirement") == "required" and not image_path:
        brief = archetype.get("art_brief", "")
        raise PosterError(
            f"archetype {archetype['id']} requires real artwork; pass --image <path> "
            f"or use --no-art to pick a typographic archetype. Brief: {brief}"
        )
    sample = _image_sample(image_path, width, height)
    type_scale = layouts["type_scale"]
    min_head_px = math.ceil(type_scale["min_headline_share"] * short)
    max_head_px = math.floor(archetype["headline_size_share"][1] * short)
    if max_head_px < min_head_px:
        max_head_px = min_head_px
    headline_weight = int(archetype.get("headline_weight", 700))
    tracking = _parse_tracking(archetype.get("headline_tracking", "0em"))
    upper = archetype.get("headline_case") == "upper"
    slots = template["slots"]
    headline_slot = slots["headline"]
    align = headline_slot.get("align") or archetype.get("headline_align", "left")
    valign = headline_slot.get("valign", "center")
    h_slot_px = _slot_px(headline_slot, width, height)
    line_height = 0.93 if upper and max_head_px / short > 0.08 else 1.0
    fitted = fit_text(
        headline, face_id, headline_weight, tracking, h_slot_px, min_head_px, max_head_px,
        headline_slot.get("max_lines", 4), line_height, upper=upper,
        width_factor=0.92 if template_id == "cutup-collage" else 1.0,
    )
    if not fitted:
        raise PosterError(
            f"headline {headline!r} does not fit archetype {archetype['id']} in the {card['surface']['id']} slot; "
            f"shorten it to <= {archetype['headline_words'][1]} words or use a different archetype."
        )
    headline_place = _place(fitted, headline_slot, width, height, align, valign)
    headline_place.update({"line_height": line_height, "align": align, "weight": headline_weight, "tracking_em": tracking, "upper": upper})

    # Endline: bounded by both floor and the peak ratio.
    head_px = headline_place["size_px"]
    min_end_px = math.ceil(type_scale["min_endline_share"] * short)
    max_end_px = max(min_end_px, min(math.floor(0.024 * short), math.floor(head_px / type_scale["peak_ratio"])))
    end_place = None
    if endline.strip():
        end_slot = slots["endline"]
        end_align = end_slot.get("align") or "left"
        end_valign = end_slot.get("valign", "top")
        end_fit = fit_text(
            endline, face_id, 500, 0.0, _slot_px(end_slot, width, height),
            min_end_px, max_end_px, end_slot.get("max_lines", 2), 1.28,
        )
        if not end_fit:
            raise PosterError(
                f"endline does not fit archetype {archetype['id']}; keep it short (<= 12 words) or move detail to the caption."
            )
        end_place = _place(end_fit, end_slot, width, height, end_align, end_valign)
        end_place.update({"line_height": 1.28, "align": end_align, "weight": 500, "tracking_em": 0.0, "upper": False})

    brand_place = None
    if brand.strip():
        brand_slot = slots["brand"]
        brand_align = brand_slot.get("align") or "left"
        brand_valign = brand_slot.get("valign", "top")
        min_brand_px = math.ceil(type_scale["min_brand_share"] * short)
        max_brand_px = max(min_brand_px, min(math.floor(0.022 * short), math.floor(head_px / type_scale["peak_ratio"])))
        brand_fit = fit_text(
            brand, face_id, 800, 0.08, _slot_px(brand_slot, width, height),
            min_brand_px, max_brand_px, 1, 1.0, upper=True,
        )
        if not brand_fit:
            raise PosterError("brand label does not fit its slot; use <= 2 short words.")
        brand_place = _place(brand_fit, brand_slot, width, height, brand_align, brand_valign)
        brand_place.update({"line_height": 1.0, "align": brand_align, "weight": 800, "tracking_em": 0.08, "upper": True})

    elements: list[dict] = []
    contrast_samples: list[dict] = []
    placements = [("headline", headline, headline_place)]
    if end_place:
        placements.append(("endline", endline, end_place))
    if brand_place:
        placements.append(("brand", brand, brand_place))
    for role, text, placed in placements:
        color = _treat_color(card, template, template_id, archetype, role, placed["box"], image_path, sample)
        placed["fg"] = color["fg"]
        placed["bg"] = color["bg"]
        placed["backing"] = color.get("backing", False)
        placed["boxed"] = color.get("boxed", False)
        placed["surface"] = color.get("surface", False)
        placed["role"] = role
        placed["text"] = text
        placed["typeface"] = face_id
        placed["words"] = word_count(text)
        elements.append({
            "role": role, "text": text, "words": placed["words"],
            "size_share": placed["size_share"], "typeface": face_id,
            "box": placed["box"],
        })
        ratio = contrast_ratio(color["fg"], color["bg"])
        contrast_samples.append({
            "id": role, "role": role, "fg": color["fg"], "bg": color["bg"],
            "ratio": round(ratio, 2), "size_share": placed["size_share"],
        })

    # Pattern / collage safe colour pairs that the renderer will actually draw.
    pattern_colors: list[str] = []
    if template_id == "made-of-type":
        pattern_colors = [palette["ink"]]
        for candidate in (palette["accent"], palette["surface"], palette["muted"]):
            if contrast_ratio(candidate, palette["ground"]) >= 3.0:
                pattern_colors.append(candidate)
        # Primary ink is already sampled on ground; record all pattern colours.
        contrast_samples = [s for s in contrast_samples if s["id"] != "headline"]
        for c in pattern_colors:
            contrast_samples.append({
                "id": f"pattern-{c}", "role": "headline", "fg": c, "bg": palette["ground"],
                "ratio": round(contrast_ratio(c, palette["ground"]), 2),
                "size_share": headline_place["size_share"],
            })
    cutup_pairs: list[dict] = []
    if template_id == "cutup-collage":
        # Seeded safe paper/ink/accent scraps; every pair is checked.
        seq = []
        for bg_role in ("ground", "surface", "ink", "accent", "ground", "accent"):
            bg = palette[bg_role]
            if bg_role == "ground":
                fg = palette["ink"]
            elif bg_role == "surface":
                fg = palette["on_surface"]
            elif bg_role == "ink":
                fg = palette["ground"]
            else:
                fg = palette["on_accent"]
            if contrast_ratio(fg, bg) < 4.5:
                fg, _ = best_text_on(bg, palette)
            seq.append({"bg": bg, "fg": fg})
        cutup_pairs = seq
        for idx, pair in enumerate(seq):
            contrast_samples.append({
                "id": f"scrap-{idx}", "role": "headline", "fg": pair["fg"], "bg": pair["bg"],
                "ratio": round(contrast_ratio(pair["fg"], pair["bg"]), 2),
                "size_share": headline_place["size_share"],
            })

    return {
        "schema": "vrooli.video.poster-plan/v1",
        "card": card,
        "layouts": layouts,
        "registry": registry,
        "template": template,
        "template_id": template_id,
        "fallback_art": archetype.get("fallback_art") or template.get("fallback_art"),
        "image_path": image_path,
        "image_sample": sample,
        "elements": {p["role"]: p for p in [headline_place] + ([end_place] if end_place else []) + ([brand_place] if brand_place else [])},
        "spec_elements": elements,
        "contrast_samples": contrast_samples,
        "pattern_colors": pattern_colors,
        "cutup_pairs": cutup_pairs,
        "headline_text": headline,
        "endline_text": endline,
        "brand_text": brand,
        "font_face": face,
        "surface": surface,
        "palette": palette,
    }


def plan_to_spec(plan: dict) -> dict:
    card = plan["card"]
    archetype = card["archetype"]
    return {
        "schema": "vrooli.video.poster-spec/v1",
        "seed": card["seed"],
        "surface": card["surface"],
        "archetype": {"id": archetype["id"], "code": archetype["code"], "name": archetype["name"]},
        "layout_template": plan["template_id"],
        "palette": card["palette"]["id"],
        "typeface": card["typeface"]["id"],
        "design_aesthetic": card["design_aesthetic"],
        "headline": plan["headline_text"],
        "endline": plan["endline_text"],
        "brand": plan["brand_text"],
        "art": {
            "requirement": archetype.get("art_requirement"),
            "provided": bool(plan["image_path"]),
            "mode": plan["template"].get("art_mode"),
        },
        "poster": {
            "template": plan["template_id"],
            "headline_relation": str(archetype.get("type_picture_relation", "overprint")).lower(),
            "headline_band_above_picture": False,
            "elements": plan["spec_elements"],
            "contrast_samples": plan["contrast_samples"],
        },
    }


def spec_for(card: dict, headline: str, endline: str = "", brand: str = "", image_path: str | None = None) -> dict:
    return plan_to_spec(plan_poster(card, headline, endline, brand, image_path))
