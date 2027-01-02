#!/usr/bin/env python3
"""Add explicit target-profile safe masks and interface fixtures to a still preview."""
import argparse
import json
from pathlib import Path

from PIL import Image, ImageDraw, ImageFont, ImageOps


def unit_rect(rect, label):
    if isinstance(rect, dict):
        rect = [rect.get("left"), rect.get("top"), rect.get("right"), rect.get("bottom")]
    if (not isinstance(rect, list) or len(rect) != 4
            or any(not isinstance(v, (int, float)) or not 0 <= v <= 1 for v in rect)
            or rect[0] >= rect[2] or rect[1] >= rect[3]):
        raise ValueError(f"{label}: expected normalized [left, top, right, bottom]")
    return rect


def pixels(rect, width, height):
    left, top, right, bottom = rect
    return (round(left * width), round(top * height),
            round(right * width), round(bottom * height))


def preview(image_path, profiles_path, profile_id, output):
    data = json.loads(profiles_path.read_text())
    if data.get("schema") != "vrooli.media.target-profiles/v1":
        raise ValueError("unsupported profile schema")
    profile = next((p for p in data["profiles"] if p["id"] == profile_id), None)
    if profile is None:
        raise ValueError(f"unknown target profile: {profile_id}")
    width, height = profile["output"]["width"], profile["output"]["height"]
    if width <= 0 or height <= 0:
        raise ValueError("profile output dimensions must be positive")
    safe = unit_rect(profile["safe_rect"], "safe_rect")
    image = ImageOps.fit(Image.open(image_path).convert("RGB"), (width, height), method=Image.Resampling.LANCZOS)
    overlay = Image.new("RGBA", image.size, (0, 0, 0, 0))
    draw = ImageDraw.Draw(overlay)
    sl, st, sr, sb = pixels(safe, width, height)
    red = (229, 49, 55, 75)
    # Shade the four disjoint unsafe bands around the normalized safe rectangle.
    draw.rectangle((0, 0, width, st), fill=red)
    draw.rectangle((0, sb, width, height), fill=red)
    draw.rectangle((0, st, sl, sb), fill=red)
    draw.rectangle((sr, st, width, sb), fill=red)
    for zone in profile.get("fixture_ui_rectangles", []):
        rect = pixels(unit_rect(zone["rect"], f"fixture_ui_rectangles.{zone['id']}"), width, height)
        draw.rectangle(rect, fill=(68, 176, 239, 75), outline=(126, 213, 255, 220), width=max(2, width // 540))
    draw.rectangle((sl, st, sr, sb), outline=(100, 240, 160, 255), width=max(3, width // 360))
    image = Image.alpha_composite(image.convert("RGBA"), overlay)
    draw = ImageDraw.Draw(image)
    size = max(16, width // 48)
    font = ImageFont.truetype("DejaVuSans-Bold.ttf", size)
    # Place diagnostic labeling in the bottom control band so it cannot hide
    # the title being inspected near the top of the actual picture.
    label_y = max(12, height - size*2 - 16)
    draw.rounded_rectangle((max(12,width//50), label_y, min(width-12,width-12), label_y+size*2),
                           radius=8, fill=(8,15,23,210))
    draw.text((max(20,width//40), label_y+3), f"{profile_id} · FIXTURE MASK",
              font=font, fill=(255,255,255,255))
    output.parent.mkdir(parents=True, exist_ok=True)
    image.convert("RGB").save(output, optimize=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("image", type=Path)
    parser.add_argument("profiles", type=Path)
    parser.add_argument("profile_id")
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    preview(args.image, args.profiles, args.profile_id, args.output)


if __name__ == "__main__":
    main()
