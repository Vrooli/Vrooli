"""Verify press PDF raster art against its retained, hashed source assets."""
from __future__ import annotations

import hashlib
import io
from pathlib import Path
import shutil
import subprocess
import tempfile

from PIL import Image, ImageChops

from . import rule
from .image_bounds import inspect_pdf_images


def inspect_press_art(pdf_path: Path, sources: list[dict]) -> dict:
    """Fail closed unless each declared source image is embedded unchanged at DPI."""
    thresholds = rule("print.press_art")["thresholds"]
    pdf_path = Path(pdf_path)
    if not sources or not isinstance(sources, list):
        raise ValueError("press-art source inventory must be a non-empty list")
    if shutil.which("pdfimages") is None:
        raise ValueError("pdfimages is required to verify embedded press art")

    records = []
    for index, source in enumerate(sources):
        if not isinstance(source, dict) or set(source) != {"page", "path", "sha256"}:
            raise ValueError(f"press-art sources[{index}] must contain exactly page, path and sha256")
        page = source["page"]
        path = Path(source["path"])
        if not isinstance(page, int) or isinstance(page, bool) or page < 1:
            raise ValueError(f"press-art sources[{index}].page must be a positive integer")
        data = path.read_bytes()
        digest = hashlib.sha256(data).hexdigest()
        if digest != source["sha256"]:
            raise ValueError(f"press-art source hash mismatch: {path}")
        with Image.open(io.BytesIO(data)) as image:
            image.load()
            records.append((page, path.name, data, image.convert("RGB").copy()))

    geometry = inspect_pdf_images(pdf_path)
    try:
        inventory = subprocess.run(["pdfimages", "-list", str(pdf_path)], check=True, capture_output=True, text=True).stdout
    except subprocess.CalledProcessError as error:
        raise ValueError(f"pdfimages could not list press-art placements: {error.stderr.strip()}") from error
    placements = []
    for line in inventory.splitlines()[2:]:
        columns = line.split()
        if columns and len(columns) >= 14 and columns[2] == "image":
            placements.append((int(columns[0]), int(columns[1]), int(columns[3]), int(columns[4])))
    if len(placements) != len(records) or len(geometry["placements"]) != len(records):
        raise ValueError(f"press-art count mismatch: expected {len(records)} images, found {len(placements)}")

    verified = []
    with tempfile.TemporaryDirectory(prefix="book-press-art-") as temp:
        prefix = Path(temp) / "embedded"
        try:
            subprocess.run(["pdfimages", "-png", str(pdf_path), str(prefix)], check=True, capture_output=True, text=True)
        except subprocess.CalledProcessError as error:
            raise ValueError(f"pdfimages could not extract press art: {error.stderr.strip()}") from error
        for (page, name, source_bytes, expected), placement, geometry_row in zip(records, placements, geometry["placements"], strict=True):
            image_page, image_number, width, height = placement
            if image_page != page:
                raise ValueError(f"press-art page mismatch for {name}: expected {page}, found {image_page}")
            dpi = geometry_row["effective_dpi"]
            if dpi < thresholds["minimum_placement_dpi"]:
                raise ValueError(f"press art below {thresholds['minimum_placement_dpi']} DPI on page {page}: {dpi}")
            if [width, height] != list(expected.size):
                raise ValueError(f"press-art pixel dimensions changed on page {page}: expected {expected.size}, found {(width, height)}")
            extracted_path = prefix.with_name(f"{prefix.name}-{image_number:03d}.png")
            with Image.open(extracted_path) as embedded:
                embedded.load()
                actual = embedded.convert("RGB")
                if thresholds["source_pixel_match"] and ImageChops.difference(expected, actual).getbbox() is not None:
                    raise ValueError(f"press-art pixels differ from source on page {page}: {name}")
            verified.append({"page": page, "source_file": name, "source_sha256": hashlib.sha256(source_bytes).hexdigest(), "pixels": [width, height], "effective_dpi": dpi, "source_pixel_match": True})
    return {"pdf": str(pdf_path), "placements_checked": len(verified), "placements": verified}
