#!/usr/bin/env python3
"""Export comparable thumbnail concepts from versioned image or video recipes."""

import argparse
from datetime import datetime, timezone
import hashlib
from io import BytesIO
import json
from pathlib import Path
import re
import subprocess
import time

from PIL import Image, ImageDraw, ImageEnhance, ImageFilter, ImageFont, ImageOps, features

PROFILES = {
    "youtube-video": (3840, 2160, 2_000_000),
    "portrait-cover": (2160, 3840, 2_000_000),
}


def source_image(path, time):
    if time is None:
        with Image.open(path) as image:
            return ImageOps.exif_transpose(image).convert("RGB")
    data = subprocess.check_output([
        "ffmpeg", "-nostdin", "-v", "error", "-ss", str(time), "-i", str(path),
        "-frames:v", "1", "-threads", "1", "-f", "image2pipe", "-vcodec", "png", "-",
    ])
    if not data:
        raise ValueError(f"No frame at {time}s in {path}")
    with Image.open(BytesIO(data)) as image:
        return image.convert("RGB")


def scaled(values, size):
    return tuple(round(value * size[i % 2]) for i, value in enumerate(values))


def composite_cutout(canvas, image, plate, base, target, position):
    if "alpha_source" in plate:
        with Image.open(base / plate["alpha_source"]) as source:
            alpha = source.convert("L")
        if alpha.size != image.size:
            raise ValueError("Cutout mask must match source dimensions")
    else:
        alpha = Image.new("L", image.size)
        ImageDraw.Draw(alpha).polygon([scaled(point, image.size) for point in plate["cutout"]], fill=255)
    bounds = alpha.getbbox()
    if bounds is None:
        raise ValueError("Cutout mask is empty")
    subject = image.convert("RGBA")
    subject.putalpha(alpha)
    subject = ImageOps.contain(subject.crop(bounds), target, Image.Resampling.LANCZOS)
    x = position[0] + (target[0] - subject.width) // 2
    y = position[1] + (target[1] - subject.height) // 2
    mask = Image.new("L", canvas.size)
    mask.paste(subject.getchannel("A"), (x, y))
    width = max(1, round(plate.get("rim", .004) * min(canvas.size)))
    # Dilate the outline at quarter scale, then restore smooth edges.
    coarse = mask.resize(tuple(max(1, side // 4) for side in canvas.size), Image.Resampling.BILINEAR)
    radius = max(1, round(width / 4))
    expanded = coarse.filter(ImageFilter.MaxFilter(2 * radius + 1)).resize(canvas.size, Image.Resampling.BILINEAR)
    shade = expanded.filter(ImageFilter.GaussianBlur(width * 2))
    canvas.paste("#080b17", (0, 0, *canvas.size), shade)
    canvas.paste(plate.get("rim_color", "#fff6d1"), (0, 0, *canvas.size), expanded)
    canvas.paste(subject, (x, y), subject)


def compose(recipe, size, base, font_path):
    canvas = Image.new("RGB", size)
    for plate in recipe["plates"]:
        image = source_image(base / plate["source"], plate.get("time"))
        left, top, right, bottom = scaled(plate.get("box", (0, 0, 1, 1)), size)
        target = (right - left, bottom - top)
        for enhancer, key in ((ImageEnhance.Color, "saturation"), (ImageEnhance.Contrast, "contrast"),
                              (ImageEnhance.Brightness, "brightness")):
            image = enhancer(image).enhance(plate.get(key, 1))
        if "cutout" in plate or "alpha_source" in plate:
            composite_cutout(canvas, image, plate, base, target, (left, top))
            continue
        if "crop" in plate:
            image = image.crop(scaled(plate["crop"], image.size))
        image = ImageOps.fit(image, target, Image.Resampling.LANCZOS,
                             centering=tuple(plate.get("center", (.5, .5))))
        if plate.get("blur", 0):
            image = image.filter(ImageFilter.GaussianBlur(min(size) * plate["blur"]))
        mask = None
        if "mask" in plate:
            mask = Image.new("L", image.size)
            ImageDraw.Draw(mask).polygon([scaled(point, image.size) for point in plate["mask"]], fill=255)
        canvas.paste(image, (left, top), mask)
    draw = ImageDraw.Draw(canvas)
    for label in recipe.get("labels", []):
        pixels = round(label["size"] * min(size))
        anchor = tuple(label.get("at", (.5, .1)))
        x, y = scaled(anchor, size)
        for pixels in range(pixels, max(0, pixels // 2 - 1), -1):
            font = ImageFont.truetype(str(font_path), pixels)
            stroke = max(2, round(pixels * label.get("stroke", .07)))
            bounds = draw.textbbox((x, y), label["text"], font=font, anchor="mt", stroke_width=stroke)
            if size[0] * .04 <= bounds[0] and bounds[2] <= size[0] * .96 and 0 <= bounds[1] and bounds[3] <= size[1]:
                break
        else:
            raise ValueError(f"Label outside canvas: {label['text']}")
        if label.get("shadow"):
            offset = max(3, pixels // 13)
            draw.text((x, y + offset), label["text"], font=font, anchor="mt",
                      stroke_width=stroke, stroke_fill="#141127", fill="#141127")
        draw.text((x, y), label["text"], font=font, anchor="mt", stroke_width=stroke,
                  stroke_fill="#15151a", fill=label.get("color", "#fff1a0"))
    return canvas


def encode(image, limit):
    for quality in (94, 88, 80, 70, 55):
        buffer = BytesIO()
        image.save(buffer, format="JPEG", quality=quality, optimize=True)
        if buffer.tell() <= limit:
            return buffer.getvalue()
    raise ValueError(f"JPEG exceeds {limit} bytes")


def utc_now():
    return datetime.now(timezone.utc).isoformat(timespec="milliseconds").replace("+00:00", "Z")


def export(manifest, output, font):
    variants = json.loads(manifest.read_text())["variants"]
    ids = [variant["id"] for variant in variants]
    if len(ids) != len(set(ids)) or any(not re.fullmatch(r"[a-z][a-z0-9-]*", name) for name in ids):
        raise ValueError("Variant IDs must be unique lowercase slugs")
    if any(variant.get("labels") for variant in variants) and not features.check("freetype2"):
        raise ValueError(
            "Thumbnail labels require Pillow with FreeType support. "
            "If a user-installed Pillow shadows a working system copy, retry with PYTHONNOUSERSITE=1."
        )
    output.mkdir(parents=True, exist_ok=True)
    receipts = []
    for variant in variants:
        started_at, clock = utc_now(), time.monotonic()
        width, height, limit = PROFILES[variant["profile"]]
        image = compose(variant, (width, height), manifest.parent, font)
        data = encode(image, limit)
        name = variant["id"] + ".jpg"
        (output / name).write_bytes(data)
        receipts.append(dict(file=name, profile=variant["profile"], hypothesis=variant["hypothesis"],
                             width=width, height=height, bytes=len(data),
                             sha256=hashlib.sha256(data).hexdigest(), plates=variant["plates"],
                             render=dict(tool="media-production/thumbnails.py", started_at=started_at,
                                         finished_at=utc_now(), wall_s=round(time.monotonic() - clock, 3),
                                         outputs=[name])))
    (output / "exports.json").write_text(json.dumps(receipts, indent=2) + "\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("manifest", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--font", type=Path, default=Path("/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf"))
    args = parser.parse_args()
    try:
        export(args.manifest, args.output, args.font)
    except ValueError as error:
        parser.error(str(error))
