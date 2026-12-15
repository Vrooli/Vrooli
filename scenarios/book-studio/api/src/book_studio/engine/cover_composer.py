#!/usr/bin/env python3
"""Compose data-driven cover families into print-ready, single-page wraps."""
from __future__ import annotations
import argparse
import base64
import hashlib
import html
import json
import math
import os
import re
from html.parser import HTMLParser
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import time
from decimal import Decimal

ROOT = Path(__file__).resolve().parent
sys.path.insert(0, str(ROOT))
from checks import profile, rule
from platforms import calculate_cover_dimensions
from book_disk_admission import CliDiskAdmission, DiskPath, BOOK_OUTPUT_PEAK_BYTES, BOOK_DISK_FLOOR_BYTES
from cover.barcode import ean13_svg, isbn_ean13
from PIL import Image
from build_interior import resolve_type_preset

WRAP_THRESHOLDS = rule("cover.wrap_geometry")["thresholds"]
FAMILY_CATALOG = ROOT / "data" / "cover-families"


def _paperback_profile() -> dict:
    resolved = profile("cover.wrap_geometry")
    if resolved is None:
        raise ValueError("cover.wrap_geometry lacks a platform profile")
    return resolved


def digest(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def has_verified_receipt(output: Path, spec_sha256: str | None = None) -> bool:
    receipt = output.with_suffix(".receipt.json")
    if not output.is_file() or not receipt.is_file():
        return False
    try:
        record = json.loads(receipt.read_text(encoding="utf-8"))
        matches_spec = spec_sha256 is None or record["inputs"]["spec_sha256"] == spec_sha256
        return matches_spec and output.stat().st_size == record["pdf_bytes"] and digest(output) == record["pdf_sha256"]
    except (KeyError, OSError, TypeError, ValueError, json.JSONDecodeError):
        return False


def cover_families() -> dict[str, dict]:
    """Load the twelve base family recipes owned by Book Studio."""
    rows = [json.loads(path.read_text(encoding="utf-8")) for path in sorted(FAMILY_CATALOG.glob("*.json"))]
    families = {row["family_id"]: row for row in rows}
    counts = {book: sum(row["book_id"] == book for row in rows) for book in ("BK1", "BK2", "BK3", "BK4")}
    valid = len(families) == len(rows) == 12 and counts == {book: 3 for book in counts}
    for row in rows:
        art = (ROOT / row["art_asset"]).resolve()
        grid = row["grid"]
        try:
            width, height = map(float, grid["viewBox"].split()[2:])
            boxes = (grid["titleBand"], grid["artSlot"])
            valid &= art.is_relative_to(ROOT) and art.is_file() and digest(art) == row["art_sha256"]
            valid &= row["source_family"].startswith(f"families/{row['book_id']}/") and bool(row["rights"])
            valid &= all(len(box) == 4 and all(float(n) >= 0 for n in box) and float(box[0]) + float(box[2]) <= width and float(box[1]) + float(box[3]) <= height for box in boxes)
            valid &= bool(row["composition"] and row["palette"].get("paper") and row["palette"].get("ink") and row["type_pairing"].get("display"))
        except (KeyError, TypeError, ValueError):
            valid = False
    if not valid:
        raise ValueError("cover catalog must contain three bounded, unique recipes and retained art per book")
    return families


def cover_dimensions(page_count: int, trim_width: float, trim_height: float, paper: str, bleed: float | None = None) -> dict:
    return calculate_cover_dimensions(_paperback_profile(), page_count, trim_width, trim_height, paper, bleed)


def run(command: list[str], env: dict[str, str] | None = None) -> str:
    result = subprocess.run(command, check=False, capture_output=True, text=True, env=env)
    if result.returncode:
        raise RuntimeError(f"command failed ({result.returncode}): {command!r}\n{result.stderr[-2000:]}")
    return (result.stdout or result.stderr).strip()


def local_refs(document: str, base: Path) -> list[Path]:
    class Refs(HTMLParser):
        def __init__(self):
            super().__init__()
            self.values = []
        def handle_starttag(self, tag, attrs):
            for key, value in attrs:
                if key.lower() in {"src", "href"} and value and not value.startswith(("http:", "https:", "data:", "#", "mailto:")):
                    self.values.append(value)
    parser = Refs()
    parser.feed(document)
    paths = []
    for value in parser.values:
        asset = (base / value.split("#", 1)[0].split("?", 1)[0]).resolve()
        if not asset.is_relative_to(base.resolve()):
            raise ValueError(f"cover source asset escapes its retained source directory: {value}")
        if not asset.is_file():
            raise ValueError(f"cover source references a missing local asset: {value}")
        paths.append(asset)
    return sorted(set(paths))


ASSET_COVER_STYLES = ROOT.parents[5] / "packages" / "asset-generation" / "styles" / "cover.json"
HEX_COLOR = re.compile(r"^#[0-9a-fA-F]{6}$")


def _relative_luminance(rgb: tuple[int, int, int]) -> float:
    def channel(value: int) -> float:
        c = value / 255.0
        return c / 12.92 if c <= 0.04045 else ((c + 0.055) / 1.055) ** 2.4
    r, g, b = rgb
    return 0.2126 * channel(r) + 0.7152 * channel(g) + 0.0722 * channel(b)


def contrast_ratio(a: tuple[int, int, int], b: tuple[int, int, int]) -> float:
    la, lb = _relative_luminance(a), _relative_luminance(b)
    lighter, darker = max(la, lb), min(la, lb)
    return (lighter + 0.05) / (darker + 0.05)


def _hex_to_rgb(value: str) -> tuple[int, int, int]:
    if not isinstance(value, str) or not HEX_COLOR.fullmatch(value):
        raise ValueError(f"cover palette colour must be #RRGGBB, got {value!r}")
    return tuple(int(value[i:i + 2], 16) for i in (1, 3, 5))


def _rgb_to_hex(rgb: tuple[int, int, int]) -> str:
    return "#" + "".join(f"{max(0, min(255, round(c))):02x}" for c in rgb)


def cover_style(style_id: str) -> dict:
    """Load a cover style owned by packages/asset-generation (never a local copy)."""
    if not isinstance(style_id, str) or not style_id.strip():
        raise ValueError("generated cover requires a registered asset-generation style_id")
    if not ASSET_COVER_STYLES.is_file():
        raise ValueError(f"asset-generation cover style catalog is missing: {ASSET_COVER_STYLES}")
    catalog = json.loads(ASSET_COVER_STYLES.read_text(encoding="utf-8"))
    for row in catalog.get("styles", []):
        if row.get("id") == style_id:
            return row
    raise ValueError(f"unknown asset-generation cover style: {style_id}")


def _sample_cover_palette(image: Image.Image) -> dict:
    """Derive a restrained palette from the generated art instead of system defaults."""
    small = image.convert("RGB").resize((64, 64))
    pixels = list(small.getdata())
    by_luma = sorted(pixels, key=_relative_luminance)
    def mean(rows):
        if not rows:
            return (243, 243, 241)
        return tuple(round(sum(p[i] for p in rows) / len(rows)) for i in range(3))
    paper = mean(by_luma[int(len(by_luma) * 0.78):])
    ink = mean(by_luma[:max(1, int(len(by_luma) * 0.08))])
    if contrast_ratio(paper, ink) < 4.5:
        ink = (18, 24, 30) if _relative_luminance(paper) > 0.45 else (245, 242, 235)
    def saturation(p):
        return max(p) - min(p)
    chromatic = [p for p in pixels if saturation(p) >= 28]
    accent = mean(sorted(chromatic or pixels, key=saturation)[-max(1, len(chromatic or pixels) // 10):])
    if contrast_ratio(accent, paper) < 2.2:
        accent = ink
    return {"paper": _rgb_to_hex(paper), "ink": _rgb_to_hex(ink), "accent": _rgb_to_hex(accent)}


def _title_zone(image: Image.Image, requested: str | None = None) -> dict:
    """Choose a calm title field from the actual art, avoiding busy detail."""
    if requested in {"top", "middle", "bottom"}:
        return {"top": {"x": 0.07, "y": 0.04, "width": 0.86, "height": 0.41},
                "middle": {"x": 0.07, "y": 0.29, "width": 0.86, "height": 0.41},
                "bottom": {"x": 0.07, "y": 0.55, "width": 0.86, "height": 0.41}}[requested]
    # Edge-energy over the art in three broad bands: the calmest band carries live type.
    width, height = 96, int(round(image.height * 96 / max(1, image.width)))
    small = image.convert("L").resize((width, max(1, height)))
    pixels = list(small.getdata())
    def band_detail(start: int, end: int) -> float:
        total, count = 0, 0
        for y in range(max(1, start), min(small.height - 1, end)):
            row = y * width
            for x in range(1, width - 2):
                centre = pixels[row + x]
                total += abs(centre - pixels[row + x + 1]) + abs(centre - pixels[row + x + width])
                count += 2
        return total / count if count else 0.0
    candidates = {
        "top": (0.06, 0.34),
        "middle": (0.34, 0.62),
        "bottom": (0.62, 0.94),
    }
    scores = {}
    for name, (a, b) in candidates.items():
        scores[name] = band_detail(int(small.height * a), int(small.height * b))
    chosen = min(scores, key=scores.get)
    if chosen == "top":
        rect = {"x": 0.07, "y": 0.04, "width": 0.86, "height": 0.41}
    elif chosen == "middle":
        rect = {"x": 0.07, "y": 0.29, "width": 0.86, "height": 0.41}
    else:
        rect = {"x": 0.07, "y": 0.55, "width": 0.86, "height": 0.41}
    rect["band"] = chosen
    rect["detail_score"] = round(scores[chosen], 3)
    return rect


def resolve_cover_direction(spec: dict) -> dict:
    """Validate one data-driven direction and resolve style, art, palette and live-type zone."""
    style = cover_style(spec.get("style_id"))
    art_path = Path(spec["art_path"]).resolve(strict=True)
    if not art_path.is_file():
        raise ValueError("generated cover art must be a regular file")
    if not art_path.is_relative_to(ROOT) and not spec.get("allow_external_art"):
        # Proofs live under the production root; retained copies are the default.
        raise ValueError("generated cover art must live inside the Book Studio production root")
    expected = spec.get("art_sha256")
    if expected and digest(art_path) != expected:
        raise ValueError("generated cover art does not match its declared SHA-256")
    with Image.open(art_path) as image:
        image.load()
        derived = _sample_cover_palette(image)
        zone = _title_zone(image, spec.get("title_zone"))
        # Sample the actual chosen zone for ink contrast.
        crop = image.convert("RGB").crop((
            int(image.width * zone["x"]), int(image.height * zone["y"]),
            int(image.width * (zone["x"] + zone["width"])), int(image.height * (zone["y"] + zone["height"])),
        )).resize((24, 24))
        zone_pixels = list(crop.getdata())
    palette = dict(derived)
    for key in ("paper", "ink", "accent"):
        if key in (spec.get("palette") or {}):
            _hex_to_rgb(spec["palette"][key])
            palette[key] = spec["palette"][key]
    zone_mean = tuple(round(sum(p[i] for p in zone_pixels) / len(zone_pixels)) for i in range(3))
    paper_rgb, ink_rgb = _hex_to_rgb(palette["paper"]), _hex_to_rgb(palette["ink"])
    raw_contrast = contrast_ratio(zone_mean, ink_rgb)
    needs_wash = raw_contrast < 4.5
    contrast = raw_contrast
    if needs_wash:
        # A flat wash replaces the busy art behind the type. Pick the wash/ink
        # pair from the zone's own luminance so the post-wash contrast is real.
        if _relative_luminance(zone_mean) < 0.5:
            palette["ink"], wash_bg = "#ffffff", "#121820"
        else:
            palette["ink"], wash_bg = "#121820", "#ffffff"
        contrast = contrast_ratio(_hex_to_rgb(palette["ink"]), _hex_to_rgb(wash_bg))
    return {
        "style": style,
        "style_id": style["id"],
        "art_path": art_path,
        "art_sha256": digest(art_path),
        "palette": palette,
        "title_zone": zone,
        "zone_mean_hex": _rgb_to_hex(zone_mean),
        "raw_zone_contrast": round(raw_contrast, 2),
        "zone_contrast": round(contrast, 2),
        "needs_title_wash": needs_wash,
    }


def compose_generated_cover_html(spec: dict, resolved: dict | None = None) -> tuple[str, str, Path]:
    """Compose a style-driven generated cover with live licensed type over the art."""
    resolved = resolved or resolve_cover_direction(spec)
    style = resolved["style"]
    art_path = resolved["art_path"]
    palette = resolved["palette"]
    zone = resolved["title_zone"]
    from build_interior import embedded_font_css, resolve_type_preset
    reading_level = spec.get("reading_level") or (style.get("book_types") or ["picture-book"])[0]
    try:
        preset, fonts = resolve_type_preset(reading_level)
    except ValueError:
        preset, fonts = resolve_type_preset("picture-book")
    font_css = embedded_font_css(fonts)
    body_family = html.escape(fonts["body"]["family"])
    display_family = html.escape(fonts["display"]["family"])
    image = "data:image/png;base64," + base64.b64encode(art_path.read_bytes()).decode("ascii")
    paper, ink, accent = palette["paper"], palette["ink"], palette["accent"]
    paper_rgb, ink_rgb, accent_rgb = _hex_to_rgb(paper), _hex_to_rgb(ink), _hex_to_rgb(accent)
    back_ink = ink if contrast_ratio(paper_rgb, ink_rgb) >= 4.5 else ("#121820" if _relative_luminance(paper_rgb) > 0.45 else "#ffffff")
    title_bg_rgb = _hex_to_rgb("#ffffff" if _relative_luminance(ink_rgb) < 0.5 else "#121820") if resolved.get("needs_title_wash") else paper_rgb
    front_accent = accent if contrast_ratio(accent_rgb, title_bg_rgb) >= 3.0 else ink
    back_accent = accent if contrast_ratio(accent_rgb, paper_rgb) >= 3.0 else back_ink
    title = html.escape(spec["title"])
    subtitle = html.escape(spec.get("subtitle", ""))
    author = html.escape(spec.get("author", ""))
    kicker = html.escape(spec.get("kicker", ""))
    promise = html.escape(spec.get("promise", ""))
    def pct(value):
        return f"{round(value * 100, 3)}%"
    zx, zy, zw, zh = (pct(zone[k]) for k in ("x", "y", "width", "height"))
    wash_css = ""
    if resolved.get("needs_title_wash") or spec.get("title_wash"):
        wash_bg = "#ffffff" if _relative_luminance(_hex_to_rgb(ink)) < 0.5 else "#121820"
        wash_css = f"background:linear-gradient(180deg,{wash_bg}e6,{wash_bg}d9);padding:4.2% 4.8%;border-radius:.6%;box-shadow:0 0 0 1px rgba(0,0,0,.04);"
    bright = "#ffffff" if _relative_luminance(_hex_to_rgb(ink)) < 0.5 else "#121820"
    front = f'''<!doctype html><html lang="{html.escape(spec.get("language", "en"))}"><head><meta charset="utf-8"><title>{title}</title><style>{font_css}
*{{box-sizing:border-box}}html,body{{margin:0;width:100%;height:100%;overflow:hidden;background:{paper}}}
.cover{{position:relative;width:100%;height:100%;overflow:hidden;background:{paper};color:{ink};font-family:"{body_family}",sans-serif}}
.art{{position:absolute;inset:0;width:100%;height:100%;object-fit:cover;display:block}}
.type-field{{position:absolute;left:{zx};top:{zy};width:{zw};height:{zh};display:flex;flex-direction:column;justify-content:center;color:{ink};{wash_css}}}
.kicker{{font-family:"{body_family}",sans-serif;font-size:1.7vmin;letter-spacing:.16em;text-transform:uppercase;margin:0 0 1.2vmin;color:{front_accent}}}
h1{{font-family:"{display_family}",sans-serif;font-size:14vmin;line-height:.92;letter-spacing:-.035em;margin:0 0 1.6vmin;text-wrap:balance;color:{ink}}}
.subtitle{{font-family:"{body_family}",sans-serif;font-size:2.15vmin;line-height:1.25;margin:0 0 1.0vmin;color:{ink};opacity:.9}}
.author{{font-family:"{display_family}",sans-serif;font-size:1.95vmin;letter-spacing:.06em;text-transform:uppercase;margin:0;color:{ink}}}
.promise{{position:absolute;left:6%;right:6%;bottom:4%;font-family:"{body_family}",sans-serif;font-size:1.75vmin;line-height:1.35;margin:0;color:{bright};text-shadow:0 1px 8px rgba(0,0,0,.25)}}
</style></head><body><article class="cover" data-style-id="{html.escape(style["id"])}" data-title-band="{zone.get("band", "manual")}"><img class="art" src="{image}" alt=""><div class="type-field">{f'<p class="kicker">{kicker}</p>' if kicker else ''}<h1>{title}</h1>{f'<p class="subtitle">{subtitle}</p>' if subtitle else ''}{f'<p class="author">{author}</p>' if author else ''}</div>{f'<p class="promise">{promise}</p>' if promise else ''}</article></body></html>'''
    bullets = "".join(f"<li>{html.escape(item)}</li>" for item in (spec.get("back_copy") or {}).get("bullets", []))
    lead = html.escape((spec.get("back_copy") or {}).get("lead", spec.get("promise", "")))
    back = f'''<!doctype html><html lang="{html.escape(spec.get("language", "en"))}"><head><meta charset="utf-8"><title>{title} — back</title><style>{font_css}
*{{box-sizing:border-box}}html,body{{margin:0;width:100%;height:100%;overflow:hidden;background:{paper};color:{back_ink};font-family:"{body_family}",sans-serif}}
.back{{position:relative;width:100%;height:100%;padding:7% 8%;display:flex;flex-direction:column;justify-content:center}}
.band{{height:1.5vmin;width:22%;background:{back_accent};margin:0 0 3vmin}}
h1{{font-family:"{display_family}",sans-serif;font-size:4.8vmin;line-height:1.02;letter-spacing:-.02em;margin:0 0 2vmin}}
p{{font-size:2.05vmin;line-height:1.45;margin:0 0 2.4vmin}}
ul{{font-size:1.95vmin;line-height:1.5;margin:0;padding-left:3.2vmin}}
</style></head><body><article class="back"><div class="band"></div><h1>{title}</h1><p>{lead}</p><ul>{bullets}</ul></article></body></html>'''
    return front, back, art_path


def compose_panel_html(spec: dict) -> tuple[str, str, Path]:
    """Turn a family recipe and purposeful copy into front/back panel sources."""
    design, copy = spec["cover_design"], spec["back_copy"]
    grid, palette = design["grid"], design["palette"]
    art = (ROOT / design["art_asset"]).resolve(strict=True)
    if not art.is_relative_to(ROOT) or not art.is_file():
        raise ValueError("cover art must be a retained Book Studio asset")
    box = grid.get("viewBox", "0 0 600 900").split()
    if len(box) != 4 or box[:2] != ["0", "0"]:
        raise ValueError("cover viewBox must start at zero and contain width and height")
    width, height = map(float, box[2:])
    x, y, text_width, text_height = grid["titleBand"]
    ax, ay, aw, ah = grid["artSlot"]
    art_scale = float(grid.get("artScale", 1))
    if not math.isfinite(art_scale) or art_scale <= 0:
        raise ValueError("cover artScale must be positive and finite")
    image = "data:image/svg+xml;base64," + base64.b64encode(art.read_bytes()).decode("ascii")
    family = html.escape(design["composition"])
    title = html.escape(spec["title"])
    subtitle = html.escape(spec["subtitle"])
    colors = {name: value for name, value in palette.items() if isinstance(value, str) and re.fullmatch(r"#[0-9a-fA-F]{6}", value)}
    paper, ink, accent = colors.get("paper", "#ffffff"), colors.get("ink", "#111111"), colors.get("accent", "#555555")
    align = "center" if grid.get("titleAlign") == "center" else "left"
    font = html.escape(design.get("type_pairing", {}).get("display", "serif"))
    body_font = html.escape(design.get("type_pairing", {}).get("text", "serif"))
    size = float(grid.get("displaySize", 48))
    sub_x, sub_y, sub_w, sub_h = grid.get("subtitleBand", [x, y + text_height + 16, text_width, 100])
    label_x, label_y, label_w, label_h = grid.get("labelBand", [x, sub_y + sub_h + 8, sub_w, 28])
    kicker = html.escape(spec.get("kicker", ""))
    promise = html.escape(spec.get("promise", ""))
    front = f'''<!doctype html><meta charset="utf-8"><style>*{{box-sizing:border-box}}html,body{{margin:0}}.cover{{position:relative;width:{width}px;height:{height}px;overflow:hidden;background:{paper};color:{ink}}}.art-window{{position:absolute;left:{ax}px;top:{ay}px;width:{aw}px;height:{ah}px;overflow:hidden}}.art{{position:absolute;left:-{ax*art_scale}px;top:-{ay*art_scale}px;width:{width*art_scale}px;height:{height*art_scale}px;max-width:none}}h1{{position:absolute;left:{x}px;top:{y}px;width:{text_width}px;height:{text_height}px;margin:0;font:{size}px/1.05 {font};text-align:{align};color:{ink}}}.kicker{{position:absolute;left:{x}px;top:{max(0, y-42)}px;width:{text_width}px;color:{accent}}}.subtitle{{position:absolute;left:{sub_x}px;top:{sub_y}px;width:{sub_w}px;height:{sub_h}px;color:{ink}}}.promise{{position:absolute;left:{label_x}px;top:{label_y}px;width:{label_w}px;height:{label_h}px;color:{ink}}}</style><article class="cover {family}"><div class="art-window"><img class="art" src="{image}" alt=""></div><p class="kicker">{kicker}</p><h1>{title}</h1><p class="subtitle">{subtitle}</p><p class="promise">{promise}</p></article>'''
    bullets = "".join(f"<li>{html.escape(item)}</li>" for item in copy["bullets"])
    back = f'''<!doctype html><meta charset="utf-8"><style>*{{box-sizing:border-box}}html,body{{margin:0}}.back{{width:{width}px;height:{height}px;padding:64px;background:{paper};color:{ink};font:20px/1.45 {body_font}}}h1{{font-size:30px;color:{accent}}}</style><article class="back"><h1>{title}</h1><p>{html.escape(copy["lead"])}</p><ul>{bullets}</ul></article>'''
    return front, back, art


def render_panel(source: Path, output: Path, profile: Path, temp_dir: Path, env: dict[str, str], trim_width: float, trim_height: float) -> None:
    css_pixels_per_inch = 100
    scale = WRAP_THRESHOLDS["panel_dpi"] / css_pixels_per_inch
    window = f"{round(trim_width * css_pixels_per_inch)},{round(trim_height * css_pixels_per_inch)}"
    run(["google-chrome", "--headless", "--no-sandbox", "--disable-gpu", "--disable-dev-shm-usage", "--disable-background-networking", "--disable-extensions", "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE localhost", "--no-first-run", "--hide-scrollbars", "--allow-file-access-from-files", f"--force-device-scale-factor={scale:g}", f"--window-size={window}", f"--user-data-dir={profile}", f"--screenshot={output}", source.resolve().as_uri()], env)
    if not output.is_file() or output.stat().st_size < 1024:
        raise ValueError(f"Chrome produced no usable cover panel from {source}")
    with output.open("rb") as stream:
        head = stream.read(24)
    if head[:8] != b"\x89PNG\r\n\x1a\n":
        raise ValueError(f"Chrome cover panel is not PNG: {source}")
    width, height = int.from_bytes(head[16:20], "big"), int.from_bytes(head[20:24], "big")
    expected_pixels = (round(trim_width * WRAP_THRESHOLDS["panel_dpi"]), round(trim_height * WRAP_THRESHOLDS["panel_dpi"]))
    if (width, height) != expected_pixels:
        raise ValueError(f"cover panel must render at {expected_pixels[0]}x{expected_pixels[1]}, got {width}x{height}")


def validate_family_manifest(manifest: dict) -> list[dict]:
    """Require each of the twelve families to supply both requested print trims."""
    families = manifest.get("families")
    formats = manifest.get("formats")
    expected = {"trade-6x9", "picture-square-8_25"}
    if formats != sorted(expected):
        raise ValueError("formats must be trade-6x9 and picture-square-8_25")
    if not isinstance(families, list) or len(families) != 12:
        raise ValueError("cover manifest must contain exactly 12 families")
    ids = [family.get("family_id") for family in families if isinstance(family, dict)]
    if len(ids) != 12 or len(set(ids)) != 12:
        raise ValueError("cover family ids must be twelve unique non-empty strings")
    jobs = []
    for family in families:
        if not isinstance(family["family_id"], str) or not family["family_id"].strip():
            raise ValueError("family_id must be a non-empty string")
        variants = family.get("wraps")
        if not isinstance(variants, dict) or set(variants) != expected:
            raise ValueError(f"{family['family_id']} must provide both required formats")
        for format_id in formats:
            item = variants[format_id]
            if not isinstance(item, dict):
                raise ValueError(f"{family['family_id']}/{format_id} has an incomplete wrap spec")
            required = {"interior_pdf", "title", "paper", "trim_width_in", "trim_height_in"}
            has_sources = {"front_html", "back_html"} <= item.keys()
            has_copy = {"subtitle", "back_copy"} <= item.keys()
            if not required <= item.keys() or not (has_sources or has_copy):
                raise ValueError(f"{family['family_id']}/{format_id} has an incomplete wrap spec")
            trim = (float(item.get("trim_width_in", 0)), float(item.get("trim_height_in", 0)))
            wanted = (6.0, 9.0) if format_id == "trade-6x9" else (8.25, 8.25)
            if trim != wanted:
                raise ValueError(f"{family['family_id']}/{format_id} trim must be {wanted[0]} x {wanted[1]} in")
            jobs.append({"family_id": family["family_id"], "format_id": format_id, "spec": item})
    return jobs


def family_manifest(job: dict) -> dict:
    """Expand book copy and two interior selections over the canonical families."""
    formats = job.get("formats", {})
    expected = {"trade-6x9", "picture-square-8_25"}
    if set(formats) != expected:
        raise ValueError("job must supply trade-6x9 and picture-square-8_25 formats")
    books = job["books"]
    families = []
    for family_id, recipe in cover_families().items():
        book_id = recipe["book_id"]
        book = books[book_id]
        specs = {}
        for format_id, print_format in formats.items():
            specs[format_id] = {
                "title": book["title"], "subtitle": book["subtitle"], "back_copy": book["back_copy"],
                "interior_pdf": print_format["interiors"][book_id], "paper": print_format["paper"],
                "trim_width_in": print_format["trim_width_in"], "trim_height_in": print_format["trim_height_in"],
                "paper_color": print_format.get("paper_color", "#ffffff"), "spine_label": print_format.get("spine_label", ""),
            }
        families.append({"family_id": family_id, "wraps": specs})
    manifest = {"formats": sorted(expected), "families": families}
    validate_family_manifest(manifest)
    return manifest


def _build_one(spec_path: Path, output_path: Path, capacity_cli: str = "vrooli", spec_override: dict | None = None) -> int:
    lease = None
    scratch = None
    temp_dir = None
    output = None
    receipt_path = None
    panel_sources = None
    spec_hash = None
    owns_output = False
    cleanup_verified = True
    try:
        spec_path = spec_path.resolve(strict=True)
        spec = spec_override if spec_override is not None else json.loads(spec_path.read_text(encoding="utf-8"))
        spec_hash = hashlib.sha256((json.dumps(spec, sort_keys=True) + "\n").encode()).hexdigest() if spec_override is not None else digest(spec_path)
        generated_direction = None
        if "style_id" in spec and "art_path" in spec:
            generated_direction = resolve_cover_direction(spec)
            panel_sources = compose_generated_cover_html(spec, generated_direction)
            cover_art = panel_sources[2]
            front_assets, back_assets = [cover_art], []
        elif "cover_design" in spec:
            panel_sources = compose_panel_html(spec)
            cover_art = panel_sources[2]
            front_assets, back_assets = [cover_art], []
        else:
            front = Path(spec["front_html"]).resolve(strict=True)
            back = Path(spec["back_html"]).resolve(strict=True)
            cover_art = None
            front_assets = local_refs(front.read_text(encoding="utf-8"), front.parent)
            back_assets = local_refs(back.read_text(encoding="utf-8"), back.parent)
        interior_pdf = Path(spec["interior_pdf"]).resolve(strict=True)
        interior_info = run(["pdfinfo", "-box", str(interior_pdf)])
        pages_match = re.search(r"^Pages:\s+(\d+)\s*$", interior_info, re.M)
        trim_match = re.search(r"^Page size:\s+([0-9.]+) x ([0-9.]+) pts", interior_info, re.M)
        if not pages_match or not trim_match:
            raise ValueError("cannot determine exact page count and trim from the selected interior PDF")
        page_count = int(pages_match.group(1))
        trim_width, trim_height = float(spec["trim_width_in"]), float(spec["trim_height_in"])
        expected_trim = (trim_width * 72, trim_height * 72)
        actual_trim = (float(trim_match.group(1)), float(trim_match.group(2)))
        if any(not math.isclose(a, e, abs_tol=WRAP_THRESHOLDS["page_size_tolerance_pt"]) for a, e in zip(actual_trim, expected_trim)):
            raise ValueError(f"cover trim {expected_trim} points does not match interior PDF trim {actual_trim} points")
        title = spec["title"]
        paper = spec["paper"]
        dims = cover_dimensions(page_count, trim_width, trim_height, paper, float(spec["bleed_in"]) if "bleed_in" in spec else None)
        output = output_path.resolve()
        receipt_path = output.with_suffix(".receipt.json")
        if output.exists() or receipt_path.exists():
            raise FileExistsError("refusing to overwrite an existing cover-wrap version or receipt")
        owns_output = True
        anchor = output.parent
        while not anchor.exists() and anchor != anchor.parent:
            anchor = anchor.parent
        temp_anchor = Path(tempfile.gettempdir()).resolve(strict=True)
        paths = [
            DiskPath(spec_path.parent, "cover-wrap-spec", 1),
            DiskPath(interior_pdf.parent, "final-interior-pdf-page-count-and-trim", 1),
            DiskPath(ROOT.resolve(), "book-production-tools-and-assets", 1),
            DiskPath(anchor, "cover-wrap-pdf-and-panel-staging", BOOK_OUTPUT_PEAK_BYTES),
            DiskPath(temp_anchor, "short-chrome-tmp-and-lease-control", 128 * 1024 * 1024),
        ] + [DiskPath(asset.parent, "cover-panel-local-image-or-font-input", 1) for asset in front_assets + back_assets]
        if panel_sources is None:
            paths += [DiskPath(front.parent, "cover-front-art-and-copy", 1), DiskPath(back.parent, "cover-back-art-and-copy", 1)]
        lease = CliDiskAdmission(capacity_cli).acquire(paths, floor_bytes=0)
        output.parent.mkdir(parents=True, exist_ok=True)
        scratch = Path(tempfile.mkdtemp(prefix=".cover-wrap-", dir=output.parent))
        temp_dir = Path(tempfile.mkdtemp(prefix="cwp-", dir=temp_anchor))
        if panel_sources:
            front, back = scratch / "front-source.html", scratch / "back-source.html"
            front.write_text(panel_sources[0], encoding="utf-8")
            back.write_text(panel_sources[1], encoding="utf-8")
        env = os.environ.copy()
        env.update({"TMPDIR": str(temp_dir), "XDG_CACHE_HOME": str(scratch / ".cache"), "FONTCONFIG_CACHE": str(scratch / ".font-cache")})
        front_png, back_png = scratch / "front.png", scratch / "back.png"
        render_panel(front, front_png, scratch / ".front-profile", temp_dir, env, trim_width, trim_height)
        lease.check()
        render_panel(back, back_png, scratch / ".back-profile", temp_dir, env, trim_width, trim_height)
        bleed = float(dims["bleed_in"])
        spine = float(dims["spine_width_in"])
        front_x = float(dims["bleed_in"] + Decimal(str(trim_width)) + dims["spine_width_in"])
        spine_x = float(dims["bleed_in"] + Decimal(str(trim_width)))
        back_uri = back_png.resolve().as_uri()
        front_uri = front_png.resolve().as_uri()
        bgcolor = spec.get("paper_color", "#ffffff")
        spine_label = spec.get("spine_label", title) if dims["spine_text_allowed"] else ""
        label_html = f'<div class="spine-label">{html.escape(spine_label)}</div>' if spine_label else ""
        barcode = _paperback_profile()["barcode_box"]
        barcode_w, barcode_h = map(float, barcode["suggested_size_in"])
        safe = float(barcode["minimum_clearance_from_spine_and_trim_in"])
        barcode_left = trim_width - safe - barcode_w
        barcode_top = trim_height - safe - barcode_h
        if barcode_left < safe:
            raise ValueError(f"back panel is too narrow to reserve the required {barcode_w:g} x {barcode_h:g} in barcode area")
        barcode_svg = ""
        if "isbn" in spec:
            isbn = isbn_ean13(spec["isbn"])
            svg_uri = "data:image/svg+xml;base64," + base64.b64encode(ean13_svg(isbn).encode()).decode("ascii")
            barcode_svg = f'<img src="{svg_uri}" alt="ISBN {html.escape(isbn)} barcode">'
        total_w, total_h = dims["wrap_width_in"], dims["wrap_height_in"]
        wrap = f'''<!doctype html><html><head><meta charset="utf-8"><title>{html.escape(title)} wrap</title><style>
@page{{size:{total_w}in {total_h}in;margin:0}}*{{box-sizing:border-box}}html,body{{margin:0;width:{total_w}in;height:{total_h}in;overflow:hidden}}body{{position:relative;background:{html.escape(bgcolor)}}}
.panel{{position:absolute;top:{bleed}in;width:{trim_width}in;height:{trim_height}in;background:{html.escape(bgcolor)}}}.panel img{{width:100%;height:100%;display:block}}.back{{left:{bleed}in}}.front{{left:{front_x}in}}.spine{{position:absolute;left:{spine_x}in;top:{bleed}in;width:{spine}in;height:{trim_height}in;background:{html.escape(bgcolor)}}}.spine-label{{position:absolute;left:50%;top:50%;transform:translate(-50%,-50%) rotate(90deg);white-space:nowrap;font:8pt Georgia,serif}}.barcode-safe{{position:absolute;left:{barcode_left}in;top:{barcode_top}in;width:{barcode_w}in;height:{barcode_h}in;background:#fff}}
</style></head><body><div class="panel back"><img src="{back_uri}" alt="Back cover"><div class="barcode-safe" aria-label="Barcode safe area reserved">{barcode_svg}</div></div><div class="spine">{label_html}</div><div class="panel front"><img src="{front_uri}" alt="Front cover"></div></body></html>'''
        wrap_html = scratch / "wrap.html"
        wrap_html.write_text(wrap, encoding="utf-8")
        raw_pdf = scratch / "raw-wrap.pdf"
        run(["google-chrome", "--headless", "--no-sandbox", "--disable-gpu", "--disable-dev-shm-usage", "--disable-background-networking", "--disable-extensions", "--no-first-run", "--no-pdf-header-footer", f"--user-data-dir={scratch / '.wrap-profile'}", f"--print-to-pdf={raw_pdf}", wrap_html.resolve().as_uri()], env)
        lease.check()
        run(["gs", "-dSAFER", "-dBATCH", "-dNOPAUSE", "-sDEVICE=pdfwrite", "-dCompatibilityLevel=1.4", "-dPDFSETTINGS=/prepress", f"-sOutputFile={output}", str(raw_pdf)])
        info = run(["pdfinfo", "-box", str(output)])
        wrap_pages = re.search(r"^Pages:\s+(\d+)\s*$", info, re.M)
        wrap_size = re.search(r"^Page size:\s+([0-9.]+) x ([0-9.]+) pts", info, re.M)
        if not wrap_pages or int(wrap_pages.group(1)) != 1 or not wrap_size:
            raise ValueError("cover wrap PDF must be exactly one continuous page")
        expected_wrap_points = (total_w * 72, total_h * 72)
        actual_wrap_points = (float(wrap_size.group(1)), float(wrap_size.group(2)))
        if any(not math.isclose(a, e, abs_tol=WRAP_THRESHOLDS["page_size_tolerance_pt"]) for a, e in zip(actual_wrap_points, expected_wrap_points)):
            raise ValueError(f"cover wrap PDF size {actual_wrap_points} differs from computed wrap {expected_wrap_points}")
        run(["pdftoppm", "-f", "1", "-l", "1", "-png", "-r", "72", str(output), str(scratch / "wrap-preview")])
        preview = scratch / "wrap-preview-1.png"
        if not preview.is_file() or preview.stat().st_size < 128:
            raise ValueError("pdftoppm did not render the final cover wrap")
        receipt = {"title": title, "page_count_from_interior_pdf": page_count, "paper": paper, "trim": {"width_in": trim_width, "height_in": trim_height}, "geometry": {key: str(value) if isinstance(value, Decimal) else value for key, value in dims.items()}, "barcode_safe_area": {"width_in": barcode_w, "height_in": barcode_h, "inset_from_trim_and_spine_in": safe, "white_background": True}, "pdf_bytes": output.stat().st_size, "pdf_sha256": digest(output), "inputs": {"spec_sha256": spec_hash, "front_sha256": digest(front), "front_asset_sha256": {str(a): digest(a) for a in front_assets}, "back_sha256": digest(back), "back_asset_sha256": {str(a): digest(a) for a in back_assets}, "interior_pdf_sha256": digest(interior_pdf)}, "steps": ["Chrome 300dpi cover panels", "Chrome one-page wrap", "Ghostscript PDF normalize", "pdfinfo trim proof", "pdftoppm final proof"], "kdp_formula_source": "https://kdp.amazon.com/en_US/help/topic/G201857950", "kdp_barcode_source": "https://kdp.amazon.com/en_US/help/topic/G5HDYGP4BXLX4RUW", "physical_proof_status": "not performed"}
        if generated_direction:
            receipt["generated_direction"] = {
                "style_id": generated_direction["style_id"],
                "style_name": generated_direction["style"]["name"],
                "aesthetic_refs": generated_direction["style"].get("aesthetic_refs", []),
                "art_sha256": generated_direction["art_sha256"],
                "palette": generated_direction["palette"],
                "title_zone": generated_direction["title_zone"],
                "zone_mean_hex": generated_direction["zone_mean_hex"],
                "raw_zone_contrast": generated_direction["raw_zone_contrast"],
                "zone_contrast": generated_direction["zone_contrast"],
                "needs_title_wash": generated_direction["needs_title_wash"],
                "fonts": {role: {"id": font["id"], "family": font["family"], "sha256": font["sha256"], "license": font["license"]} for role, font in resolve_type_preset(spec.get("reading_level") or (generated_direction["style"].get("book_types") or ["picture-book"])[0])[1].items()},
            }
        receipt_path.write_text(json.dumps(receipt, indent=2, sort_keys=True) + "\n", encoding="utf-8")
        shutil.rmtree(scratch)
        shutil.rmtree(temp_dir)
        if scratch.exists() or temp_dir.exists():
            raise RuntimeError("cover wrap scratch cleanup could not be verified")
        completion = lease.complete()
        lease.close()
        print(json.dumps({"output": str(output), "receipt": str(receipt_path), "disk_admission_completion": completion}, sort_keys=True))
        return 0
    except Exception as exc:
        if scratch and scratch.exists():
            shutil.rmtree(scratch, ignore_errors=True)
        if temp_dir and temp_dir.exists():
            shutil.rmtree(temp_dir, ignore_errors=True)
        cleanup_verified = not ((scratch and scratch.exists()) or (temp_dir and temp_dir.exists()))
        if owns_output and output and output.exists():
            output.unlink(missing_ok=True)
        if owns_output and output:
            failure_path = output.with_suffix(f".failure-{time.time_ns()}.json")
            failure_path.parent.mkdir(parents=True, exist_ok=True)
            failure_path.write_text(json.dumps({"spec": str(spec_path), "spec_sha256": spec_hash, "error": str(exc), "cleanup_verified": cleanup_verified}, indent=2, sort_keys=True) + "\n", encoding="utf-8")
        if lease:
            if cleanup_verified:
                try:
                    lease.complete()
                except Exception:
                    pass
            lease.close()
        print(f"cover wrap failed: {exc}", file=sys.stderr)
        return 2


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("spec", type=Path, help="one cover spec or a manifest containing a `wraps` array")
    parser.add_argument("--output", type=Path, required=True, help="PDF path, or output directory for a wraps manifest")
    parser.add_argument("--capacity-cli", default="vrooli", help=argparse.SUPPRESS)
    args = parser.parse_args()
    spec_path = args.spec.resolve(strict=True)
    manifest = json.loads(spec_path.read_text(encoding="utf-8"))
    if isinstance(manifest, dict) and "formats" in manifest and "books" in manifest:
        try:
            manifest = family_manifest(manifest)
        except (KeyError, TypeError, ValueError) as error:
            parser.error(str(error))
    if not isinstance(manifest, dict) or "families" not in manifest:
        return _build_one(spec_path, args.output, args.capacity_cli)
    try:
        wraps = validate_family_manifest(manifest)
    except (KeyError, TypeError, ValueError) as error:
        parser.error(str(error))
    output_dir = args.output.resolve()
    if output_dir.exists() and not output_dir.is_dir():
        parser.error("manifest output must be a directory")
    catalog = cover_families()
    for index, item in enumerate(wraps):
        family, format_id, spec = item["family_id"], item["format_id"], item["spec"]
        if not all(isinstance(value, str) and re.fullmatch(r"[a-zA-Z0-9_-]+", value) for value in (family, format_id)):
            parser.error(f"wraps[{index}] family_id and format_id must be safe path names")
        if family not in catalog:
            parser.error(f"unknown cover family: {family}")
        spec["cover_design"] = catalog[family]
        for key in ("front_html", "back_html", "interior_pdf"):
            if key in spec and not Path(spec[key]).is_absolute():
                spec[key] = str((spec_path.parent / spec[key]).resolve())
        output = output_dir / family / f"{format_id}.pdf"
        attempt = 1
        while output.exists() or output.with_suffix(".receipt.json").exists():
            spec_hash = hashlib.sha256((json.dumps(spec, sort_keys=True) + "\n").encode()).hexdigest()
            if has_verified_receipt(output, spec_hash):
                print(f"cover wrap already verified: {output}")
                output = None
                break
            attempt += 1
            output = output.with_name(f"{format_id}-attempt-{attempt}.pdf")
        if output and _build_one(spec_path, output, args.capacity_cli, spec):
            return 2
    return 0

if __name__ == "__main__":
    raise SystemExit(main())
