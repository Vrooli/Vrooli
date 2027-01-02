#!/usr/bin/env python3
"""Self-contained HTML renderer for a planned poster.

Each layout template composes real slot positions from `poster-layouts.json`,
real art when supplied (or a restrained procedural fallback only where the
archetype allows it), and measured text blocks from `poster_model.py`.
"""
from __future__ import annotations

import base64
import html
import random
from pathlib import Path

from .model import font_entries, font_faces_css, plan_poster

NOISE_URI = (
    "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='180' height='180'%3E"
    "%3Cfilter id='n'%3E%3CfeTurbulence type='fractalNoise' baseFrequency='.85' numOctaves='2' stitchTiles='stitch'/%3E"
    "%3C/filter%3E%3Crect width='100%25' height='100%25' filter='url(%23n)' opacity='.42'/%3E%3C/svg%3E"
)


def esc(value: str) -> str:
    return html.escape(value or "", quote=True)


def _image_data_uri(path: str) -> str:
    p = Path(path)
    ext = p.suffix.lower()
    mime = {
        ".png": "image/png",
        ".jpg": "image/jpeg",
        ".jpeg": "image/jpeg",
        ".webp": "image/webp",
        ".svg": "image/svg+xml",
        ".gif": "image/gif",
    }.get(ext, "application/octet-stream")
    return f"data:{mime};base64," + base64.b64encode(p.read_bytes()).decode("ascii")


def _face_family(face_id: str) -> str:
    if face_id == "mono":
        return "ui-monospace, 'DejaVu Sans Mono', monospace"
    entries = font_entries()
    if face_id in entries:
        return f"'{entries[face_id]['family']}', sans-serif"
    return "sans-serif"


def _square_style(box_px: dict) -> str:
    return f"left:{box_px['x']:.2f}px;top:{box_px['y']:.2f}px;width:{box_px['w']:.2f}px;"


def _line_spans(lines: list[str], cls: str = "line") -> str:
    return "".join(f'<span class="{cls}">{esc(line)}</span>' for line in lines)


def _el_html(plan: dict, role: str, extra_class: str = "", style: str = "") -> str:
    el = plan["elements"].get(role)
    if not el:
        return ""
    classes = ["el", role, extra_class]
    if el.get("boxed"):
        classes.append("boxed")
    if el.get("backing"):
        classes.append("backing")
    if el.get("surface"):
        classes.append("surface")
    if el.get("panel"):
        classes.append("panel")
    if el.get("pattern_fill"):
        classes.append("pattern-fill")
    weight = el.get("weight", 500)
    tracking = el.get("tracking_em", 0.0)
    align = el.get("align", "left")
    css = (
        f"left:{el['px']['x']:.2f}px;top:{el['px']['y']:.2f}px;width:{el['px']['w']:.2f}px;"
        f"font-size:{el['size_px']}px;line-height:{el['line_height']};"
        f"font-weight:{weight};letter-spacing:{tracking}em;text-align:{align};"
        f"--fg:{el['fg']};--bg:{el['bg']};{style}"
    )
    return f'<div class="{" ".join(classes)}" style="{css}">{_line_spans(el["lines"])}</div>'


def _art_element(plan: dict, cls: str = "art", style: str = "") -> str:
    if plan.get("image_path"):
        return f'<img class="{cls}" style="{style}" src="{_image_data_uri(plan["image_path"])}" alt="">'
    return ""


def _procedural_atmospheric(palette: dict, seed: int) -> str:
    rng = random.Random(seed ^ 0x1F123BB5)
    g, s, a, m, i = (palette[k] for k in ("ground", "surface", "accent", "muted", "ink"))
    cx = 26 + rng.random() * 45
    cy = 22 + rng.random() * 30
    r = 24 + rng.random() * 20
    tilt = -24 + rng.random() * 48
    return f"""<svg class="art" viewBox="0 0 1000 1250" preserveAspectRatio="xMidYMid slice" aria-hidden="true">
<defs>
  <linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="{g}"/><stop offset=".55" stop-color="{s}"/><stop offset="1" stop-color="{m}"/></linearGradient>
  <radialGradient id="r" cx="50%" cy="50%" r="55%"><stop offset="0" stop-color="{a}" stop-opacity=".88"/><stop offset="1" stop-color="{a}" stop-opacity="0"/></radialGradient>
  <filter id="n"><feTurbulence type="fractalNoise" baseFrequency=".8" numOctaves="3" stitchTiles="stitch"/><feColorMatrix type="saturate" values="0"/></filter>
</defs>
<rect width="1000" height="1250" fill="url(#g)"/>
<rect x="0" y="0" width="1000" height="1250" fill="url(#r)" opacity=".38"/>
<g transform="rotate({tilt:.1f} 500 600)"><rect x="-100" y="{cy*12.5:.0f}" width="1200" height="22" fill="{s}" opacity=".62"/></g>
<circle cx="{cx*10:.0f}" cy="{cy*12.5:.0f}" r="{r*10:.0f}" fill="none" stroke="{i}" stroke-width="3" opacity=".38"/>
<circle cx="{cx*10+32:.0f}" cy="{cy*12.5+18:.0f}" r="{r*6.4:.0f}" fill="{g}" opacity=".92"/>
<rect x="0" y="0" width="1000" height="1250" filter="url(#n)" opacity=".13" style="mix-blend-mode:multiply"/>
</svg>"""


def _procedural_period(palette: dict, seed: int) -> str:
    g, s, a, m, i = (palette[k] for k in ("ground", "surface", "accent", "muted", "ink"))
    rng = random.Random(seed ^ 0x51A7)
    sun_x = 220 + rng.random() * 520
    sun_y = 690 + rng.random() * 60
    sun_r = 110 + rng.random() * 34
    rays = []
    for idx in range(16):
        angle = idx * 22.5
        rays.append(f'<rect x="500" y="300" width="8" height="380" fill="{i}" opacity=".14" transform="rotate({angle} 500 700)"/>')
    hills = (
        f'<path d="M0 730 C180 610 300 690 430 650 C600 600 760 720 1000 620 L1000 1250 L0 1250 Z" fill="{m}" opacity=".75"/>'
        f'<path d="M0 850 C210 760 380 850 560 790 C760 720 870 810 1000 760 L1000 1250 L0 1250 Z" fill="{a}" opacity=".9"/>'
        f'<path d="M0 1010 C240 930 430 1040 680 960 C820 920 900 960 1000 940 L1000 1250 L0 1250 Z" fill="{i}" opacity=".92"/>'
    )
    return f"""<svg class="art" viewBox="0 0 1000 1250" preserveAspectRatio="xMidYMid slice" aria-hidden="true">
<defs><filter id="n"><feTurbulence type="fractalNoise" baseFrequency=".85" numOctaves="3" stitchTiles="stitch"/><feColorMatrix type="saturate" values="0"/></filter></defs>
<rect width="1000" height="1250" fill="{g}"/>
<g opacity=".7">{''.join(rays)}</g>
<circle cx="{sun_x:.0f}" cy="{sun_y:.0f}" r="{sun_r:.0f}" fill="{a}"/>
<circle cx="{sun_x:.0f}" cy="{sun_y:.0f}" r="{sun_r*0.74:.0f}" fill="{g}" opacity=".86"/>
{hills}
<rect x="0" y="0" width="1000" height="1250" filter="url(#n)" opacity=".16" style="mix-blend-mode:multiply"/>
</svg>"""


def _fallback_art(plan: dict) -> str:
    template = plan["template"]
    if plan["image_path"] and template.get("art_mode") == "image-full-bleed":
        return _art_element(plan)
    kind = plan.get("fallback_art")
    if kind == "period-landscape":
        return _procedural_period(plan["palette"], plan["card"]["seed"])
    if kind == "atmospheric":
        return _procedural_atmospheric(plan["palette"], plan["card"]["seed"])
    return ""


def _window_dom(plan: dict) -> str:
    palette = plan["palette"]
    return f"""
<div class="window">
  <div class="win-bar">
    <span class="win-dots"><i></i><i></i><i></i></span>
    <span class="win-title">workspace / launch</span>
    <span class="win-meta">READY</span>
  </div>
  <div class="win-body">
    <aside class="win-rail">
      <span class="rail-mark"></span><span class="rail-item active"></span><span class="rail-item"></span><span class="rail-item"></span><span class="rail-item"></span>
    </aside>
    <div class="win-main">
      <div class="win-chips"><span class="ui-chip">DRAFT</span><span class="ui-chip accent">3 ASSETS</span><span class="ui-chip muted">v2.0</span></div>
      <div class="win-cards">
        <div class="ui-card"><div class="ui-label">PROGRESS</div><div class="ui-title">Ready for review</div><div class="ui-progress"><i></i></div></div>
        <div class="ui-card"><div class="ui-label">FORMAT</div><div class="ui-title">Launch film</div><div class="ui-meta">60 s · 16:9</div></div>
        <div class="ui-card hot"><div class="ui-label">NEXT</div><div class="ui-title">Open review</div></div>
      </div>
    </div>
  </div>
</div>"""


def _device_dom(plan: dict) -> str:
    if plan["image_path"]:
        screen = f'<img class="screen-shot" src="{_image_data_uri(plan["image_path"])}" alt="">'
    else:
        screen = """
<div class="screen-ui">
  <div class="phone-status"><span>9:41</span><span class="phone-pill"></span><span>•••</span></div>
  <div class="phone-head"><div><div class="phone-kicker">WORKSPACE</div><div class="phone-title">Today</div></div><div class="phone-avatar"></div></div>
  <div class="phone-card hot"><div class="phone-card-label">NEXT UP</div><div class="phone-card-title">Review the launch film</div><div class="phone-bar"><i></i></div></div>
  <div class="phone-row"><span class="phone-dot"></span><span>3 assets ready</span><span class="phone-mono">02</span></div>
  <div class="phone-row"><span class="phone-dot accent"></span><span>Channel pack</span><span class="phone-mono">01</span></div>
  <div class="phone-row"><span class="phone-dot"></span><span>Claims checked</span><span class="phone-mono">03</span></div>
  <div class="phone-cta">Open review</div>
</div>"""
    return f'<div class="device"><div class="device-notch"></div><div class="screen">{screen}</div></div>'


def _cutup_headline(plan: dict) -> str:
    el = plan["elements"].get("headline")
    if not el:
        return ""
    pairs = plan.get("cutup_pairs") or []
    if not pairs:
        return _el_html(plan, "headline")
    idx = 0
    lines_html = []
    for line_no, line in enumerate(el["lines"]):
        words = line.split()
        spans = []
        for j, word in enumerate(words):
            pair = pairs[idx % len(pairs)]
            idx += 1
            rotation = -1.4 if (idx % 2) else 1.4
            spans.append(
                f'<span class="cut-word" style="background:{pair["bg"]};color:{pair["fg"]};'
                f'--rot:{rotation}deg;">{esc(word)}</span>'
            )
        lines_html.append(f'<div class="cut-line" style="text-align:{"center" if el.get("align")=="center" else "left"}">{"".join(spans)}</div>')
    css = (
        f"left:{el['px']['x'] - el['px']['w']*0.04:.2f}px;top:{el['px']['y']:.2f}px;width:{el['px']['w']*1.16:.2f}px;"
        f"font-size:{el['size_px']}px;line-height:{el['line_height']};font-weight:{el.get('weight',800)};"
        f"letter-spacing:{el.get('tracking_em',0.0)}em;text-align:{el.get('align','left')};"
    )
    return f'<div class="el headline cutup-headline" style="{css}">{"".join(lines_html)}</div>'


def _template_body(plan: dict) -> str:
    tid = plan["template_id"]
    palette = plan["palette"]
    template = plan["template"]
    surface = plan["surface"]
    width, height = surface["width"], surface["height"]
    seed = plan["card"]["seed"]
    art = _fallback_art(plan)
    els = []
    extra = ""

    if tid == "image-bottom-caption":
        scrim = template.get("scrim", {})
        extra = (
            f'<div class="scrim top" style="height:22%;opacity:.55"></div>'
            f'<div class="scrim bottom" style="height:{100 - scrim.get("start", 0.40)*100:.0f}%;opacity:{scrim.get("strength", 0.95)}"></div>'
        )
        els = [_el_html(plan, "headline"), _el_html(plan, "endline"), _el_html(plan, "brand")]
    elif tid == "image-lower-left-title":
        scrim = template.get("scrim", {})
        rule = template.get("accent_rule", {})
        rule_html = (
            f'<div class="accent-rule" style="left:{rule["x"]*width:.1f}px;top:{rule["y"]*height:.1f}px;'
            f'width:{rule["w"]*width:.1f}px;height:{max(4, rule["h"]*height):.1f}px;"></div>'
        )
        extra = (
            rule_html
            + f'<div class="scrim bottom" style="height:{100 - scrim.get("start", 0.42)*100:.0f}%;opacity:{scrim.get("strength", 0.88)}"></div>'
        )
        els = [_el_html(plan, "headline"), _el_html(plan, "endline"), _el_html(plan, "brand")]
    elif tid == "image-overprint-center":
        treatment = plan["card"]["archetype"].get("headline_treatment")
        if treatment == "period":
            extra += '<div class="period-frame"></div>'
        els = [_el_html(plan, "headline"), _el_html(plan, "endline"), _el_html(plan, "brand")]
    elif tid == "editorial-split":
        slot = template.get("art_slot", {"x": 0.44, "y": 0, "w": 0.56, "h": 1})
        art_style = (
            f"left:{slot['x']*width:.1f}px;top:{slot['y']*height:.1f}px;"
            f"width:{slot['w']*width:.1f}px;height:{slot['h']*height:.1f}px;"
        )
        if plan["image_path"]:
            extra = f'<img class="art-split" style="{art_style}" src="{_image_data_uri(plan["image_path"])}" alt="">'
        else:
            extra = f'<div class="art-split fallback" style="{art_style}"></div>'
        extra += f'<div class="split-edge" style="left:{slot["x"]*width - 3:.1f}px;"></div>'
        rule = template.get("accent_rule", {})
        extra += (
            f'<div class="accent-rule" style="left:{rule["x"]*width:.1f}px;top:{rule["y"]*height:.1f}px;'
            f'width:{rule["w"]*width:.1f}px;height:{max(4, rule["h"]*height):.1f}px;"></div>'
        )
        els = [_el_html(plan, "headline"), _el_html(plan, "endline"), _el_html(plan, "brand")]
    elif tid == "giant-type-crop":
        rule = template.get("accent_rule", {})
        extra = (
            f'<div class="guide left" style="left:5.5%;top:5.5%;height:89%;"></div>'
            f'<div class="guide right" style="right:5.5%;top:5.5%;height:89%;"></div>'
            f'<div class="accent-rule" style="left:{rule["x"]*width:.1f}px;top:{rule["y"]*height:.1f}px;'
            f'width:{rule["w"]*width:.1f}px;height:{max(5, rule["h"]*height):.1f}px;"></div>'
        )
        els = [_el_html(plan, "headline"), _el_html(plan, "endline"), _el_html(plan, "brand")]
    elif tid == "made-of-type":
        colors = plan.get("pattern_colors") or [palette["ink"]]
        c1 = colors[0]
        c2 = colors[1] if len(colors) > 1 else palette["muted"]
        pattern_style = (
            f"--pattern: repeating-linear-gradient(45deg, {c1} 0 14px, {c2} 14px 24px);"
        )
        extra = f'<div class="made-motif" style="--accent:{palette["accent"]};"></div>'
        els = [_el_html(plan, "headline", "pattern-fill", pattern_style), _el_html(plan, "endline"), _el_html(plan, "brand")]
    elif tid == "ui-window":
        els = [_el_html(plan, "headline"), _el_html(plan, "endline"), _el_html(plan, "brand")]
        extra = _window_dom(plan)
        if plan["image_path"]:
            els = [
                _el_html(plan, "headline", "backing"),
                _el_html(plan, "endline", "backing"),
                _el_html(plan, "brand"),
            ]
    elif tid == "tile-grid":
        tiles = []
        palette_cycle = [palette["surface"], palette["muted"], palette["ground"], palette["accent"], palette["surface"], palette["ground"]]
        rng = random.Random(seed ^ 0xC011A6E)
        for idx in range(20):
            bg = palette_cycle[(idx * 3 + idx % 5) % len(palette_cycle)]
            outline = palette["ink"] if idx % 4 == 0 else "transparent"
            glyph = ""
            if idx in {2, 7, 13, 18}:
                glyph = f'<span class="tile-glyph" style="color:{palette["on_accent"] if bg == palette["accent"] else palette["ink"]}">✦</span>'
            elif idx % 5 == 0:
                glyph = f'<span class="tile-bar" style="background:{palette["ink"]}"></span>'
            tiles.append(f'<div class="tile" style="background:{bg};border-color:{outline}">{glyph}</div>')
        extra = f'<div class="tile-field">{"".join(tiles)}</div>'
        els = [
            _el_html(plan, "headline", "panel"),
            _el_html(plan, "endline", "panel"),
            _el_html(plan, "brand", "panel"),
        ]
    elif tid == "cutup-collage":
        scraps = []
        rng = random.Random(seed ^ 0xCAFE)
        for idx in range(5):
            bg = [palette["accent"], palette["surface"], palette["muted"]][idx % 3]
            x = 4 + rng.random() * 78
            y = 4 + rng.random() * 78
            w = 14 + rng.random() * 22
            h = 5 + rng.random() * 12
            rot = -8 + rng.random() * 16
            scraps.append(
                f'<div class="scrap" style="left:{x:.1f}%;top:{y:.1f}%;width:{w:.1f}%;height:{h:.1f}%;'
                f'background:{bg};transform:rotate({rot:.1f}deg);"></div>'
            )
        extra = f'<div class="scrap-field">{"".join(scraps)}</div>'
        els = [
            _cutup_headline(plan),
            _el_html(plan, "endline", "panel"),
            _el_html(plan, "brand", "panel sticker"),
        ]
    elif tid == "app-device":
        extra = f'<div class="app-field" style="background:{palette["ground"]}"></div>' + _device_dom(plan)
        els = [_el_html(plan, "headline"), _el_html(plan, "endline"), _el_html(plan, "brand")]
    else:
        els = [_el_html(plan, "headline"), _el_html(plan, "endline"), _el_html(plan, "brand")]

    return f'<div class="poster template-{tid}">{art}{extra}<div class="noise"></div>{"".join(els)}</div>'


def _common_css(plan: dict) -> str:
    palette = plan["palette"]
    surface = plan["surface"]
    face_id = plan["font_face"]["id"]
    family = _face_family(face_id)
    faces = {face_id, "archivo"} if face_id not in {"mono"} else {"archivo"}
    face_css = "\n".join(font_faces_css(faces).values())
    return f"""
{face_css}
:root {{
  --ground:{palette['ground']}; --ink:{palette['ink']};
  --surface:{palette['surface']}; --on-surface:{palette['on_surface']};
  --accent:{palette['accent']}; --on-accent:{palette['on_accent']};
  --muted:{palette['muted']};
  --face:{family};
  --mono:ui-monospace,'DejaVu Sans Mono',monospace;
}}
*{{box-sizing:border-box}}
html,body{{margin:0;width:{surface['width']}px;height:{surface['height']}px;overflow:hidden;background:var(--ground);}}
body{{font-family:var(--face);color:var(--ink);font-optical-sizing:none;}}
.poster{{position:relative;width:{surface['width']}px;height:{surface['height']}px;overflow:hidden;isolation:isolate;background:var(--ground);}}
.art,.art-split{{position:absolute;inset:0;width:100%;height:100%;object-fit:cover;object-position:center;z-index:0;}}
.art-split{{inset:auto;object-fit:cover;}}
.noise{{position:absolute;inset:0;z-index:3;pointer-events:none;opacity:.075;mix-blend-mode:multiply;background-image:url("{NOISE_URI}");background-size:180px 180px;}}
.scrim{{position:absolute;left:0;right:0;z-index:1;pointer-events:none;}}
.scrim.top{{top:0;background:linear-gradient(180deg,var(--ground) 0%,transparent 100%);}}
.scrim.bottom{{bottom:0;background:linear-gradient(180deg,transparent 0%,var(--ground) 64%,var(--ground) 100%);}}
.accent-rule{{position:absolute;z-index:4;background:var(--accent);}}
.guide{{position:absolute;width:1px;background:var(--ink);opacity:.18;z-index:1;}}
.el{{position:absolute;z-index:5;margin:0;color:var(--fg);white-space:normal;}}
.el>.line{{display:block;white-space:nowrap;position:relative;z-index:1;}}
.el::before{{content:"";position:absolute;z-index:0;}}
.el.boxed::before{{inset:-0.34em -0.42em;background:var(--bg);border:2px solid var(--fg);}}
.el.backing::before{{inset:-0.26em -0.34em;background:var(--bg);}}
.el.panel::before{{inset:-0.18em -0.28em;background:var(--bg);}}
.el.surface::before{{inset:-0.25em -0.35em;background:var(--bg);}}
.el.sticker::before{{inset:-0.22em -0.34em;background:var(--accent);border:none;}}
.pattern-fill{{color:transparent;-webkit-background-clip:text;background-clip:text;background-image:var(--pattern);}}
.pattern-fill .line{{color:transparent;-webkit-background-clip:text;background-clip:text;background-image:inherit;}}
"""


def _template_css(plan: dict) -> str:
    palette = plan["palette"]
    width = plan["surface"]["width"]
    height = plan["surface"]["height"]
    return f"""
.period-frame{{position:absolute;left:5.5%;right:5.5%;top:5.5%;bottom:5.5%;border:2px solid var(--ink);opacity:.55;z-index:2;pointer-events:none;}}
.split-edge{{position:absolute;top:0;bottom:0;width:6px;background:var(--accent);z-index:2;}}
.art-split.fallback{{background:linear-gradient(135deg,var(--ground),var(--surface),var(--muted));}}
.made-motif{{position:absolute;left:14%;right:14%;top:17%;bottom:17%;border:1px solid var(--ink);border-radius:50%;opacity:.15;z-index:1;}}
/* UI window */
.window{{position:absolute;left:5.5%;top:12%;width:89%;height:72%;background:var(--surface);color:var(--on-surface);border:2px solid var(--ink);box-shadow:14px 14px 0 var(--accent);z-index:1;overflow:hidden;}}
.win-bar{{height:11%;min-height:34px;background:var(--ink);color:var(--ground);display:flex;align-items:center;justify-content:space-between;padding:0 2.2%;font-family:var(--mono);font-size:{max(11, round(width*0.012))}px;letter-spacing:.04em;}}
.win-dots{{display:flex;gap:7px;}} .win-dots i{{width:9px;height:9px;border-radius:50%;background:var(--accent);display:block;}} .win-dots i:nth-child(2),.win-dots i:nth-child(3){{background:var(--muted);}}
.win-title{{opacity:.9}} .win-meta{{color:var(--accent);letter-spacing:.12em}}
.win-body{{display:flex;height:89%;}}
.win-rail{{width:8.8%;background:var(--ground);border-right:1.5px solid var(--ink);display:flex;flex-direction:column;align-items:center;padding:7% 0;gap:5%;}}
.rail-mark{{width:34%;aspect-ratio:1;background:var(--accent);border:1.5px solid var(--ink);}} .rail-item{{width:34%;aspect-ratio:1;border:1.5px solid var(--ink);opacity:.5;}} .rail-item.active{{background:var(--ink);opacity:.9;}}
.win-main{{position:relative;flex:1;overflow:hidden;}}
.win-shot{{position:absolute;inset:0;width:100%;height:100%;object-fit:cover;opacity:.32;z-index:0;}}
.win-chips{{position:absolute;left:3%;top:5%;display:flex;gap:8px;z-index:2;}}
.ui-chip{{font-family:var(--mono);font-size:{max(10, round(width*0.011))}px;letter-spacing:.08em;border:1px solid var(--ink);padding:4px 8px;background:var(--surface);}}
.ui-chip.accent{{background:var(--accent);color:var(--on-accent);border-color:var(--accent);}} .ui-chip.muted{{opacity:.55;}}
.win-cards{{position:absolute;right:3.4%;top:8%;width:34%;display:flex;flex-direction:column;gap:{max(8, round(height*0.011))}px;z-index:2;}}
.ui-card{{border:1.5px solid var(--ink);background:var(--surface);padding:5% 5.5%;}}
.ui-card.hot{{background:var(--accent);color:var(--on-accent);border-color:var(--on-accent);}}
.ui-label{{font-family:var(--mono);font-size:{max(9, round(width*0.0095))}px;letter-spacing:.12em;opacity:.72;margin-bottom:5px;}}
.ui-title{{font-weight:700;font-size:{max(13, round(width*0.0185))}px;line-height:1.15;}}
.ui-meta{{font-family:var(--mono);font-size:{max(9, round(width*0.0095))}px;margin-top:6px;opacity:.7;}}
.ui-progress{{height:5px;background:var(--ground);margin-top:10px;position:relative;}} .ui-progress i{{position:absolute;left:0;top:0;bottom:0;width:68%;background:var(--accent);}}
/* Tile grid */
.tile-field{{position:absolute;inset:5.5%;display:grid;grid-template-columns:repeat(4,1fr);grid-template-rows:repeat(5,1fr);gap:{max(6, round(width*0.008))}px;z-index:1;}}
.tile{{border:1.5px solid transparent;position:relative;overflow:hidden;}} .tile-glyph{{position:absolute;right:8%;bottom:5%;font-size:{max(18, round(width*0.032))}px;line-height:1;}} .tile-bar{{position:absolute;left:10%;right:10%;bottom:14%;height:6px;display:block;}}
/* Cut-up collage */
.scrap-field{{position:absolute;inset:0;z-index:1;}} .scrap{{position:absolute;opacity:.78;}}
.cutup-headline{{white-space:normal;}}
.cut-line{{display:block;margin-bottom:.12em;}} .cut-word{{display:inline-block;padding:.05em .15em;margin-right:.12em;transform:rotate(var(--rot));box-shadow:2px 2px 0 rgba(0,0,0,.12);}}
/* App device */
.app-field{{position:absolute;inset:0;z-index:0;}}
.device{{position:absolute;left:54%;top:14%;width:37%;height:70%;background:var(--ink);border-radius:{round(width*0.045)}px;padding:{round(width*0.009)}px;box-shadow:16px 16px 0 var(--accent);z-index:2;}}
.device-notch{{position:absolute;top:14px;left:50%;transform:translateX(-50%);width:30%;height:14px;border-radius:10px;background:var(--ink);z-index:4;}}
.screen{{position:relative;width:100%;height:100%;background:var(--surface);border-radius:{round(width*0.037)}px;overflow:hidden;color:var(--on-surface);}}
.screen-shot{{width:100%;height:100%;object-fit:cover;display:block;}}
.screen-ui{{padding:11% 7% 7%;height:100%;display:flex;flex-direction:column;gap:{max(8, round(height*0.012))}px;background:linear-gradient(180deg,var(--surface),var(--ground));}}
.phone-status{{display:flex;justify-content:space-between;align-items:center;font-family:var(--mono);font-size:{max(8, round(width*0.009))}px;font-weight:600;}}
.phone-pill{{width:26%;height:12px;border-radius:99px;background:var(--ink);opacity:.9;display:block;}}
.phone-head{{display:flex;justify-content:space-between;align-items:center;margin-top:1%;}}
.phone-kicker{{font-family:var(--mono);font-size:{max(8, round(width*0.0085))}px;letter-spacing:.14em;opacity:.65;}} .phone-title{{font-size:{max(20, round(width*0.03))}px;font-weight:800;line-height:1.05;}}
.phone-avatar{{width:{round(width*0.045)}px;height:{round(width*0.045)}px;border-radius:50%;background:var(--accent);border:2px solid var(--ink);}}
.phone-card{{border:2px solid var(--ink);padding:6% 5%;background:var(--surface);}} .phone-card.hot{{background:var(--accent);color:var(--on-accent);border-color:var(--on-accent);}}
.phone-card-label{{font-family:var(--mono);font-size:{max(8, round(width*0.008))}px;letter-spacing:.12em;opacity:.72;}} .phone-card-title{{font-weight:700;font-size:{max(13, round(width*0.019))}px;line-height:1.15;margin-top:4px;}}
.phone-bar{{height:4px;background:var(--ground);margin-top:9px;position:relative;}} .phone-bar i{{position:absolute;left:0;top:0;bottom:0;width:62%;background:var(--ink);}}
.phone-row{{display:flex;align-items:center;gap:8px;font-size:{max(10, round(width*0.0125))}px;border-bottom:1px solid color-mix(in srgb,var(--ink) 18%,transparent);padding-bottom:6px;}}
.phone-dot{{width:9px;height:9px;border-radius:50%;background:var(--ink);display:block;}} .phone-dot.accent{{background:var(--accent);}} .phone-mono{{margin-left:auto;font-family:var(--mono);font-size:{max(8, round(width*0.008))}px;opacity:.6;}}
.phone-cta{{margin-top:auto;background:var(--ink);color:var(--surface);text-align:center;padding:7% 0;font-weight:700;font-size:{max(11, round(width*0.0135))}px;letter-spacing:.02em;}}
"""


def build_html(
    plan_or_card,
    headline: str | None = None,
    endline: str = "",
    brand: str = "",
    image_path: str | None = None,
) -> str:
    # Preserve the historical build_html(card, headline, endline, brand, image) signature.
    if isinstance(plan_or_card, dict) and plan_or_card.get("schema") == "vrooli.video.poster-plan/v1":
        plan = plan_or_card
    else:
        plan = plan_poster(plan_or_card, headline or "", endline, brand, image_path)
    surface = plan["surface"]
    css = _common_css(plan) + _template_css(plan)
    body = _template_body(plan)
    return f"""<!doctype html>
<html lang="en"><head><meta charset="utf-8"><style>{css}</style></head><body>{body}</body></html>"""
