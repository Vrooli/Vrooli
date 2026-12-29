#!/usr/bin/env python3
"""Compile caption and overlay data into sidecar text, ASS and a layer record.

The compiler reads the data-driven kits, caption families, overlay roles, reveal
bank, reading rules and safe-zone profiles in `templates/video/craft/text/`.
It writes sidecar SRT/VTT, styled ASS for captions and overlays, and a
`layers.json` record that `packages/video-floors` evaluates for line length,
reading speed, timing, safe-zone, contrast, clash and ease rules.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import math
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
CRAFT = ROOT / "templates" / "video" / "craft" / "text"
FLOORS_CLI = ROOT / "packages" / "video-floors" / "bin" / "rules.mjs"


class TextLayerError(Exception):
    pass


def load(name: str) -> dict:
    return json.loads((CRAFT / name).read_text(encoding="utf-8"))


def load_input(path: Path, key: str):
    data = json.loads(path.read_text(encoding="utf-8"))
    if isinstance(data, list):
        return data
    if isinstance(data, dict) and key in data:
        return data[key]
    raise TextLayerError(f"{path}: expected a list or an object with {key!r}")


def sha256(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def wcag_luminance(hex_value: str) -> float:
    clean = str(hex_value).lstrip("#")
    if len(clean) != 6:
        return 0.0
    channels = []
    for i in (0, 2, 4):
        c = int(clean[i:i + 2], 16) / 255.0
        channels.append(c / 12.92 if c <= 0.03928 else ((c + 0.055) / 1.055) ** 2.4)
    return 0.2126 * channels[0] + 0.7152 * channels[1] + 0.0722 * channels[2]


def contrast_ratio(fg: str, bg: str) -> float:
    a, b = wcag_luminance(fg), wcag_luminance(bg)
    return (max(a, b) + 0.05) / (min(a, b) + 0.05)


def wrap_text(text: str, max_chars: int, max_lines: int) -> list[str]:
    explicit = [line.strip() for line in str(text).split("\n") if line.strip()]
    if len(explicit) > 1:
        return explicit
    words = str(text).split()
    if not words:
        return [""]
    lines: list[str] = []
    current = ""
    for word in words:
        candidate = f"{current} {word}".strip()
        if len(candidate) <= max_chars or not current:
            current = candidate
        else:
            lines.append(current)
            current = word
    if current:
        lines.append(current)
    # Do not silently split a single caption into more than max_lines; leave the
    # overflow visible to the line-limit rule so the producer notices.
    if len(lines) > max_lines:
        lines = lines[: max_lines - 1] + [" ".join(lines[max_lines - 1:])]
    return lines


def srt_time(seconds: float) -> str:
    ms = max(0, int(round(seconds * 1000)))
    hours, ms = divmod(ms, 3600000)
    minutes, ms = divmod(ms, 60000)
    secs, ms = divmod(ms, 1000)
    return f"{hours:02d}:{minutes:02d}:{secs:02d},{ms:03d}"


def vtt_time(seconds: float) -> str:
    return srt_time(seconds).replace(",", ".")


def ass_time(seconds: float) -> str:
    cs = max(0, int(round(seconds * 100)))
    hours, cs = divmod(cs, 360000)
    minutes, cs = divmod(cs, 6000)
    secs, cs = divmod(cs, 100)
    return f"{hours}:{minutes:02d}:{secs:02d}.{cs:02d}"


def ass_colour(hex_value: str) -> str:
    clean = str(hex_value or "#ffffff").lstrip("#")
    if len(clean) != 6:
        clean = "ffffff"
    rr, gg, bb = clean[0:2], clean[2:4], clean[4:6]
    return f"&H00{bb}{gg}{rr}".upper()


def safe_rect(profile: dict) -> tuple[int, int, int, int, int, int]:
    width, height = profile["frame"]
    m = profile["margins"]
    return width, height, int(m["left"]), int(m["top"]), width - int(m["right"]), height - int(m["bottom"])


def estimate_box(lines: list[str], font_size: int, max_width: int) -> tuple[int, int]:
    longest = max((len(line) for line in lines), default=1)
    width = int(min(max_width, max(80, round(longest * font_size * 0.56 + font_size * 0.8))))
    height = int(round(len(lines) * font_size * 1.25 + font_size * 0.35))
    return width, height


def clamp_box(bbox: dict, safe: tuple[int, int, int, int, int, int]) -> dict:
    _, _, left, top, right, bottom = safe
    width = min(int(bbox["width"]), right - left)
    height = min(int(bbox["height"]), bottom - top)
    x = min(max(int(bbox["x"]), left), right - width)
    y = min(max(int(bbox["y"]), top), bottom - height)
    return {"x": x, "y": y, "width": width, "height": height}


def overlay_zone_bbox(zone: str, width: int, height: int, safe, extra: dict | None = None) -> dict:
    _, _, left, top, right, bottom = safe
    safe_w = right - left
    safe_h = bottom - top
    zone = zone or "center"
    base = dict(extra or {})
    if "lower" in zone or "third" in zone:
        if "right" in zone:
            return clamp_box({**base, "x": right - width, "y": bottom - height, "width": width, "height": height}, safe)
        return clamp_box({**base, "x": left, "y": top + int(safe_h * 0.55), "width": width, "height": height}, safe)
    if "top" in zone:
        return clamp_box({**base, "x": left + (safe_w - width) // 2, "y": top, "width": width, "height": height}, safe)
    if "corner" in zone:
        return clamp_box({**base, "x": right - width, "y": top, "width": width, "height": height}, safe)
    return clamp_box({**base, "x": left + (safe_w - width) // 2, "y": top + (safe_h - height) // 2, "width": width, "height": height}, safe)


def compile_layers(args) -> dict:
    kits = load("kits.json")
    families = {entry["id"]: entry for entry in load("caption-families.json")["families"]}
    roles = {entry["id"]: entry for entry in load("overlay-roles.json")["roles"]}
    reveals = {entry["id"]: entry for entry in load("reveals.json")["reveals"]}
    safe_zones = load("safe-zones.json")
    reading = load("reading.json")

    kit_id = args.kit or kits["kits"][0]["id"]
    kit = next((entry for entry in kits["kits"] if entry["id"] == kit_id), None)
    if not kit:
        raise TextLayerError(f"unknown kit {kit_id!r}; available: {', '.join(entry['id'] for entry in kits['kits'])}")
    profile_id = args.profile or "shorts"
    profile = safe_zones["profiles"].get(profile_id)
    if not profile:
        raise TextLayerError(f"unknown safe-zone profile {profile_id!r}; available: {', '.join(safe_zones['profiles'])}")
    frame_w = args.width or profile["frame"][0]
    frame_h = args.height or profile["frame"][1]
    # If the artwork frame differs from the profile's reference frame, scale margins.
    scaled = {
        "frame": [frame_w, frame_h],
        "margins": {
            side: int(round(profile["margins"][side] * (frame_w / profile["frame"][0] if side in ("left", "right") else frame_h / profile["frame"][1])))
            for side in ("top", "bottom", "left", "right")
        },
    }
    safe = safe_rect(scaled)

    captions_in = load_input(Path(args.captions), "captions")
    overlays_in = load_input(Path(args.overlays), "overlays") if args.overlays else []
    if not captions_in and not overlays_in:
        raise TextLayerError("captions and overlays are both empty")

    fps = args.fps
    duration = args.duration or max(
        [float(item["end"]) for item in captions_in] + [float(item["end"]) for item in overlays_in]
    ) if (captions_in or overlays_in) else 0.0
    if duration <= 0:
        raise TextLayerError("duration must be positive")

    caption_family_id = args.family or kit["caption_family"]
    if caption_family_id not in families:
        raise TextLayerError(f"unknown caption family {caption_family_id!r}")

    compiled_captions = []
    layers = []
    animations = []
    contrast_samples = []
    used_families = {}
    for index, raw in enumerate(captions_in, 1):
        caption_id = str(raw.get("id") or f"caption-{index:02d}")
        start, end = float(raw["start"]), float(raw["end"])
        if end <= start:
            raise TextLayerError(f"caption {caption_id}: end must follow start")
        text = str(raw.get("text", "")).strip()
        if not text:
            raise TextLayerError(f"caption {caption_id}: text is required")
        family_id = raw.get("family") or caption_family_id
        family = families.get(family_id)
        if not family:
            raise TextLayerError(f"caption {caption_id}: unknown family {family_id!r}")
        max_chars = int(raw.get("max_chars") or family.get("max_chars") or reading["sentence"]["max_chars_per_line"])
        max_lines = int(raw.get("max_lines") or family.get("max_lines") or reading["sentence"]["max_lines"])
        lines = wrap_text(text, max_chars, max_lines)
        font_size = int(max(24, round(frame_w / (max_chars * 0.56))))
        box_w, box_h = estimate_box(lines, font_size, safe[4] - safe[2])
        placement = family.get("placement", "lower-safe")
        if placement == "center":
            bbox = {"x": safe[2] + ((safe[4] - safe[2]) - box_w) // 2, "y": safe[3] + int((safe[5] - safe[3]) * 0.42), "width": box_w, "height": box_h}
        elif placement == "face-band":
            bbox = {"x": safe[2] + ((safe[4] - safe[2]) - box_w) // 2, "y": safe[3] + int((safe[5] - safe[3]) * 0.28), "width": box_w, "height": box_h}
        else:
            bbox = {"x": safe[2] + ((safe[4] - safe[2]) - box_w) // 2, "y": safe[5] - box_h - 8, "width": box_w, "height": box_h}
        bbox = clamp_box(bbox, safe)
        reveal_id = raw.get("reveal") or family.get("default_reveal") or kit["reveals"][0]
        reveal = reveals.get(reveal_id, reveals["none"])
        ease = raw.get("ease") or reveal.get("ease", "ease-out")
        fg = raw.get("fg", args.fg)
        bg = raw.get("bg", args.bg)
        ratio = round(contrast_ratio(fg, bg), 2)
        compiled_captions.append({
            "id": caption_id, "text": text, "lines": lines, "start": start, "end": end,
            "family": family_id, "family_class": family["class"], "reveal": reveal_id,
            "bbox": bbox, "font_size": font_size,
        })
        layers.append({"id": caption_id, "role": "caption", "start": start, "end": end, "bbox": bbox, "family": family_id})
        animations.append({"id": f"{caption_id}-entry", "role": "caption", "property": reveal.get("property", "opacity"), "ease": ease, "reveal": reveal_id})
        contrast_samples.append({"id": caption_id, "fg": fg, "bg": bg, "ratio": ratio})
        used_families[family_id] = family["class"]

    compiled_overlays = []
    for index, raw in enumerate(overlays_in, 1):
        overlay_id = str(raw.get("id") or f"overlay-{index:02d}")
        role_id = raw.get("role")
        role = roles.get(role_id)
        if not role:
            raise TextLayerError(f"overlay {overlay_id}: unknown role {role_id!r}")
        start, end = float(raw["start"]), float(raw["end"])
        if end <= start:
            raise TextLayerError(f"overlay {overlay_id}: end must follow start")
        text = str(raw.get("text", "")).strip()
        if not text:
            raise TextLayerError(f"overlay {overlay_id}: text is required")
        lines = wrap_text(text, args.overlay_chars, 3)
        font_size = int(max(22, round(frame_w * 0.032)))
        est_w, est_h = estimate_box(lines, font_size, safe[4] - safe[2])
        if isinstance(raw.get("bbox"), dict):
            b = raw["bbox"]
            bbox = {"x": int(b["x"]), "y": int(b["y"]), "width": int(b["width"]), "height": int(b["height"])}
        else:
            bbox = overlay_zone_bbox(raw.get("position") or role.get("zone", "center"), est_w, est_h, safe)
        reveal_choices = [entry for entry in role.get("reveal_choices", []) if entry in reveals and entry != "none"]
        reveal_id = raw.get("reveal") or (reveal_choices[0] if reveal_choices else kit["reveals"][0])
        reveal = reveals.get(reveal_id, reveals["none"])
        ease = raw.get("ease") or reveal.get("ease", "ease-out")
        fg = raw.get("fg", args.fg)
        bg = raw.get("bg", args.bg)
        compiled_overlays.append({
            "id": overlay_id, "role": role_id, "text": text, "lines": lines, "start": start, "end": end,
            "reveal": reveal_id, "bbox": bbox, "font_size": font_size,
        })
        layers.append({"id": overlay_id, "role": role_id, "start": start, "end": end, "bbox": bbox})
        animations.append({"id": f"{overlay_id}-entry", "role": "overlay", "property": reveal.get("property", "opacity"), "ease": ease, "reveal": reveal_id})
        contrast_samples.append({"id": overlay_id, "fg": fg, "bg": bg, "ratio": round(contrast_ratio(fg, bg), 2)})

    families_used = [{"id": fid, "class": cls} for fid, cls in sorted(used_families.items())]
    text_payload = {
        "duration_seconds": duration,
        "fps": fps,
        "profile": profile_id,
        "frame": {"width": frame_w, "height": frame_h},
        "kit": kit_id,
        "captions": compiled_captions,
        "overlays": compiled_overlays,
        "layers": layers,
        "animations": animations,
        "contrast_samples": contrast_samples,
        "families": families_used,
    }
    record = {"schema": "vrooli.video.text-layers/v1", "text": text_payload}
    return record


def write_srt(path: Path, items: list[dict]) -> None:
    lines = []
    for index, item in enumerate(sorted(items, key=lambda entry: (float(entry["start"]), str(entry["id"]))), 1):
        lines.append(str(index))
        lines.append(f"{srt_time(float(item['start']))} --> {srt_time(float(item['end']))}")
        lines.append("\n".join(item.get("lines") or [item["text"]]))
        lines.append("")
    path.write_text("\n".join(lines), encoding="utf-8")


def write_vtt(path: Path, items: list[dict]) -> None:
    lines = ["WEBVTT", ""]
    for item in sorted(items, key=lambda entry: (float(entry["start"]), str(entry["id"]))):
        lines.append(f"{vtt_time(float(item['start']))} --> {vtt_time(float(item['end']))}")
        lines.append("\n".join(item.get("lines") or [item["text"]]))
        lines.append("")
    path.write_text("\n".join(lines), encoding="utf-8")


def write_ass(path: Path, items: list[dict], frame_w: int, frame_h: int, kind: str, args) -> None:
    header = [
        "[Script Info]",
        "ScriptType: v4.00+",
        f"PlayResX: {frame_w}",
        f"PlayResY: {frame_h}",
        "WrapStyle: 2",
        "ScaledBorderAndShadow: yes",
        "",
        "[V4+ Styles]",
        "Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding",
        f"Style: Default,{args.font},{int(items[0]['font_size']) if items else 48},{ass_colour(args.fg)},{ass_colour(args.fg)},{ass_colour('#000000')},&H64000000,1,0,0,0,100,100,0,0,1,{max(1, int(round(frame_h * 0.002)))},{max(1, int(round(frame_h * 0.001)))},5,0,0,0,1",
        "",
        "[Events]",
        "Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text",
    ]
    events = []
    for item in sorted(items, key=lambda entry: (float(entry["start"]), str(entry["id"]))):
        b = item["bbox"]
        cx = b["x"] + b["width"] // 2
        cy = b["y"] + b["height"] // 2
        text = "\\N".join(item.get("lines") or [item["text"]]).replace("{", "\\{").replace("}", "\\}")
        events.append(f"Dialogue: 0,{ass_time(float(item['start']))},{ass_time(float(item['end']))},Default,{kind},0,0,0,,{{\\an5\\pos({cx},{cy})}}{text}")
    path.write_text("\n".join(header + events) + "\n", encoding="utf-8")


def evaluate_text(record: dict) -> dict:
    with tempfile.NamedTemporaryFile("w", suffix=".json", delete=False, encoding="utf-8") as temp:
        json.dump(record, temp)
        temp_path = Path(temp.name)
    try:
        import subprocess
        completed = subprocess.run(
            ["node", str(FLOORS_CLI), "evaluate", "--input", str(temp_path), "--domain", "text", "--json", "--no-fail"],
            cwd=ROOT, capture_output=True, text=True,
        )
        if completed.returncode:
            raise TextLayerError(completed.stderr.strip() or "video-floors evaluation failed")
        return json.loads(completed.stdout)
    finally:
        temp_path.unlink(missing_ok=True)


def cmd_compile(args) -> int:
    record = compile_layers(args)
    out_dir = Path(args.out_dir).resolve()
    out_dir.mkdir(parents=True, exist_ok=True)
    text = record["text"]
    captions = text["captions"]
    overlays = text["overlays"]
    frame_w = text["frame"]["width"]
    frame_h = text["frame"]["height"]
    files = []
    if captions:
        srt = out_dir / "captions.srt"
        vtt = out_dir / "captions.vtt"
        ass = out_dir / "captions.ass"
        write_srt(srt, captions)
        write_vtt(vtt, captions)
        write_ass(ass, captions, frame_w, frame_h, "caption", args)
        files.extend([{"kind": "captions-srt", "path": srt.name, "sha256": sha256(srt)},
                      {"kind": "captions-vtt", "path": vtt.name, "sha256": sha256(vtt)},
                      {"kind": "captions-ass", "path": ass.name, "sha256": sha256(ass)}])
    if overlays:
        ass = out_dir / "overlays.ass"
        write_ass(ass, overlays, frame_w, frame_h, "overlay", args)
        files.append({"kind": "overlays-ass", "path": ass.name, "sha256": sha256(ass)})
    layers_path = out_dir / "layers.json"
    record["files"] = files
    record["source"] = {"kit": args.kit, "profile": text["profile"], "fps": text["fps"]}
    layers_path.write_text(json.dumps(record, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    files.append({"kind": "layers-json", "path": layers_path.name, "sha256": sha256(layers_path)})
    report = evaluate_text(record)
    failures = [result for result in report["results"] if result["verdict"] == "fail"]
    summary = {
        "ok": not failures or args.allow_fail,
        "out_dir": str(out_dir),
        "kit": text["kit"],
        "profile": text["profile"],
        "families": [entry["id"] for entry in text["families"]],
        "captions": len(captions),
        "overlays": len(overlays),
        "files": files,
        "floor_report": report,
    }
    if args.json:
        print(json.dumps(summary, indent=2))
    else:
        print(f"Compiled {len(captions)} caption(s) and {len(overlays)} overlay(s) into {out_dir}")
        for result in report["results"]:
            if result["verdict"] != "na":
                print(f"  {result['verdict'].upper().ljust(4)} {result['rule_id']} — {result['message']}")
        print(f"Result: {'PASS' if summary['ok'] else 'FAIL'}")
    return 0 if summary["ok"] else 1


def cmd_lint(args) -> int:
    path = Path(args.layers).resolve()
    data = json.loads(path.read_text(encoding="utf-8"))
    if "text" not in data:
        raise TextLayerError("layers file must contain a top-level 'text' object")
    report = evaluate_text(data)
    failures = [result for result in report["results"] if result["verdict"] == "fail"]
    if args.json:
        print(json.dumps({"ok": not failures, "floor_report": report}, indent=2))
    else:
        for result in report["results"]:
            print(f"{result['verdict'].upper().ljust(4)} {result['rule_id']} — {result['message']}")
        print(f"\nResult: {'PASS' if not failures else 'FAIL'}")
    return 0 if not failures else 1


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="cmd", required=True)

    p = sub.add_parser("compile", help="Compile captions/overlays into sidecar text and layers.json")
    p.add_argument("--captions", required=True)
    p.add_argument("--overlays")
    p.add_argument("--kit")
    p.add_argument("--family")
    p.add_argument("--profile", default="shorts")
    p.add_argument("--fps", type=float, default=30)
    p.add_argument("--duration", type=float)
    p.add_argument("--width", type=int)
    p.add_argument("--height", type=int)
    p.add_argument("--out-dir", required=True)
    p.add_argument("--font", default="Inter")
    p.add_argument("--fg", default="#ffffff")
    p.add_argument("--bg", default="#0b0d12")
    p.add_argument("--overlay-chars", type=int, default=28)
    p.add_argument("--allow-fail", action="store_true")
    p.add_argument("--json", action="store_true")
    p.set_defaults(func=cmd_compile)

    p = sub.add_parser("lint", help="Evaluate text-floor rules against a layers.json record")
    p.add_argument("layers")
    p.add_argument("--json", action="store_true")
    p.set_defaults(func=cmd_lint)
    args = parser.parse_args()
    try:
        return args.func(args)
    except (TextLayerError, KeyError, TypeError, ValueError) as error:
        print(f"Error: {error}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
