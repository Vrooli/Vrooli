"""Thumbnail legibility checks for a rendered front cover."""
from __future__ import annotations

import json
import os
import re
import subprocess
import tempfile
from pathlib import Path

from PIL import Image, ImageFilter

from . import rule


def read_lettering(path: Path) -> dict:
    result = subprocess.run(
        ["image-tools", "analyze", "ocr", str(path), "--json"],
        check=True, capture_output=True, text=True,
        env={**os.environ, "IMAGE_TOOLS_APP": "book-studio"},
    )
    payload = json.loads(result.stdout)
    return payload["ocr"]


def _tokens(text: str) -> list[str]:
    return re.findall(r"[\w']+", text.casefold())


def inspect_cover_thumbnail(image_path: Path, title: str, *, blur_radii_px: list[float] | None = None) -> dict:
    """Require the title at two thumbnail sizes and through normalized blur tests.

    ``blur_radii_px`` lets callers inspect a declared variant set (for example
    clear + 8 px) while the default keeps the complete rule-defined set.
    """
    limits = rule("cover.thumbnail_legibility")["thresholds"]
    radii = limits["blur_radii_px"] if blur_radii_px is None else list(blur_radii_px)
    if not title.strip():
        raise ValueError("cover title must be non-empty")
    source = Image.open(image_path).convert("RGB")
    if source.height < 1 or source.width < 1:
        raise ValueError("cover image must have positive dimensions")
    expected = _tokens(title)
    records = []
    with tempfile.TemporaryDirectory(prefix="book-cover-legibility-") as scratch:
        for height in limits["thumbnail_heights_px"]:
            width = round(source.width * height / source.height)
            thumb = source.resize((width, height), Image.Resampling.LANCZOS)
            variants = [("clear", thumb)]
            for radius in radii:
                normalized_radius = radius * source.height / limits["blur_reference_height_px"]
                blurred = source.filter(ImageFilter.GaussianBlur(normalized_radius))
                variants.append((f"blur_{radius}px", blurred.resize((width, height), Image.Resampling.LANCZOS)))
            for variant, raster in variants:
                path = Path(scratch) / f"{height}-{variant}.png"
                raster.save(path)
                result = read_lettering(path)
                blocks = result.get("blocks", [])
                recognized = " ".join(block.get("text", "") for block in blocks)
                matching = [b for b in blocks if any(token in _tokens(b.get("text", "")) for token in expected)]
                conf = min((float(b.get("confidence", 0)) for b in matching), default=0.0)
                box_heights = [int(b.get("box", {}).get("height", 0)) for b in matching]
                x_height = min(box_heights, default=0) * limits["x_height_fraction_of_ocr_box"]
                found = all(token in _tokens(recognized) for token in expected)
                failures = []
                if not found:
                    failures.append("title_not_recognized")
                if conf < limits["minimum_ocr_confidence"]:
                    failures.append("low_ocr_confidence")
                if x_height < limits["minimum_x_height_px"]:
                    failures.append("x_height_below_minimum")
                records.append({"height_px": height, "variant": variant, "title_found": found,
                                "confidence": conf, "estimated_x_height_px": x_height,
                                "recognized_text": recognized, "failures": failures})
    failed = [record for record in records if record["failures"]]
    return {"image": str(image_path), "title": title, "passed": not failed,
            "checks": records, "failures": len(failed)}
