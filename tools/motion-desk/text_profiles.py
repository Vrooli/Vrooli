#!/usr/bin/env python3
"""Validate editable title controls and report target-mask collisions.

Profiles are local preview assumptions unless their source evidence says otherwise.
This module deliberately reports provisional-mask findings without claiming a
platform upload guarantee.
"""
import argparse
import json
from pathlib import Path

from PIL import ImageFont

FONTS = {"serif": "DejaVuSerif-Bold.ttf", "sans": "DejaVuSans.ttf",
         "bold": "DejaVuSans-Bold.ttf", "mono": "DejaVuSansMono.ttf"}


def rect(value, label):
    if isinstance(value, dict):
        value = [value.get("left"), value.get("top"), value.get("right"), value.get("bottom")]
    if (not isinstance(value, list) or len(value) != 4
            or any(not isinstance(x, (float, int)) or not 0 <= x <= 1 for x in value)
            or value[0] >= value[2] or value[1] >= value[3]):
        raise ValueError(f"{label}: expected normalized [left, top, right, bottom]")
    return tuple(value)


def validate_profiles(path):
    data = json.loads(Path(path).read_text())
    if data.get("schema") != "vrooli.media.target-profiles/v1":
        raise ValueError("unsupported profile schema")
    ids = set()
    for profile in data.get("profiles", []):
        pid = profile.get("id")
        if not pid or pid in ids:
            raise ValueError(f"missing or duplicate profile id: {pid!r}")
        ids.add(pid)
        output = profile.get("output", {})
        if not isinstance(output.get("width"), int) or not isinstance(output.get("height"), int):
            raise ValueError(f"{pid}: output width and height are required")
        if output["width"] <= 0 or output["height"] <= 0:
            raise ValueError(f"{pid}: output dimensions must be positive")
        rect(profile.get("safe_rect"), f"{pid}.safe_rect")
        control = profile.get("text", {}).get("heading", {})
        if control:
            rect(control.get("box"), f"{pid}.text.heading.box")
            if control.get("font", "serif") not in FONTS:
                raise ValueError(f"{pid}: font must be one of {', '.join(FONTS)}")
            if not 0 < float(control.get("size", .06)) <= .2:
                raise ValueError(f"{pid}: text size must be relative to short edge and in (0,.2]")
            if control.get("motion", "spring") not in ("none", "spring"):
                raise ValueError(f"{pid}: unsupported text motion")
    if not ids:
        raise ValueError("at least one profile is required")
    return data


def title_box(scene, profile):
    """Return pixel bounds for the heading according to the editable profile."""
    width, height = profile["output"]["width"], profile["output"]["height"]
    control = profile.get("text", {}).get("heading", {})
    left, top, right, bottom = rect(control.get("box", [0.075, 0.08, .82, .24]),
                                    f"{profile['id']}.heading.box")
    size = round(float(control.get("size", .06)) * min(width, height))
    face = ImageFont.truetype(FONTS.get(control.get("font", "serif"), FONTS["serif"]), size)
    text = scene["heading"]
    # Keep this checker conservative and deterministic: line breaks are authored
    # in the scene, while width/height of the resulting block are measured.
    lines = text.splitlines()
    measured_width = max((face.getlength(line) for line in lines), default=0)
    line_height = size * 1.12
    measured_height = line_height * len(lines)
    x0, y0 = round(left * width), round(top * height)
    x1, y1 = x0 + round(measured_width), y0 + round(measured_height)
    box = (x0 / width, y0 / height, x1 / width, y1 / height)
    return box, (measured_width, measured_height)


def overlaps(a, b):
    return a[0] < b[2] and a[2] > b[0] and a[1] < b[3] and a[3] > b[1]


def collisions(scene, profile):
    """One sampled beat per scene. Supply measured boxes in the target crop."""
    safe = rect(profile["safe_rect"], f"{profile['id']}.safe_rect")
    ui = [(z["id"], rect(z["rect"], z["id"])) for z in profile.get("fixture_ui_rectangles", [])]
    focus = [(z["id"], rect(z["rect"], z["id"])) for z in scene.get("focus", [])]
    overlays = [(z["id"], rect(z["rect"], z["id"])) for z in scene.get("overlays", [])]
    title = None
    if scene.get("heading"):
        title, _ = title_box(scene, profile)
        overlays.append((None, title))
    if not overlays and not focus:
        raise ValueError("Supply a heading, overlay or focus area")
    found = []
    for key, box in overlays:
        who = {"overlay": key} if key is not None else {}
        if box[0] < safe[0] or box[1] < safe[1] or box[2] > safe[2] or box[3] > safe[3]:
            found.append(dict(kind="outside_safe_rect", id="safe_rect", **who))
        for zone, other in ui:
            if overlaps(box, other):
                found.append(dict(kind="overlaps_ui", id=zone, **who))
        for subject, other in focus:
            if overlaps(box, other):
                found.append(dict(kind="covers_focus", id=subject, **who))
    for subject, box in focus:
        for zone, other in ui:
            if overlaps(box, other):
                found.append(dict(kind="focus_behind_ui", id=subject, zone=zone))
    return {"profile": profile["id"], "heading_box_normalized": list(title) if title else None,
            "mask_status": profile.get("mask_status", "unqualified"), "collisions": found}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("profiles", type=Path)
    parser.add_argument("scene", type=Path)
    parser.add_argument("--profile", action="append", help="profile id (default: every profile)")
    args = parser.parse_args()
    data = validate_profiles(args.profiles)
    episode = json.loads(args.scene.read_text())
    scenes = episode.get("scenes", [episode])
    selected = set(args.profile or [])
    profiles = [p for p in data["profiles"] if not selected or p["id"] in selected]
    if selected - {p["id"] for p in profiles}:
        raise ValueError("unknown profile: " + ", ".join(sorted(selected - {p["id"] for p in profiles})))
    result = [dict(scene=scene["id"], **collisions(scene, p))
              for p in profiles for scene in scenes]
    print(json.dumps({"schema": "vrooli.media.text-profile-audit/v1", "results": result}, indent=2))
    if any(row["collisions"] for row in result):
        raise SystemExit(1)


if __name__ == "__main__":
    main()
