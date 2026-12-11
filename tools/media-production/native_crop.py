#!/usr/bin/env python3
"""Verify still-image crop receipts against original source pixels and output size."""

import argparse
import json
import math
from pathlib import Path

from PIL import Image


def verify(shots, sources, size):
    sources = sources.resolve(strict=True)
    width, height = size
    if width < 1 or height < 1:
        raise ValueError("Output picture dimensions must be positive")
    checked = []
    for shot in shots:
        if "crop_pixels" not in shot:
            continue
        name = shot["source"]
        source = (sources / name).resolve(strict=True)
        if not source.is_relative_to(sources):
            raise ValueError(f"Source leaves the media directory: {name}")
        with Image.open(source) as original:
            orientation = original.getexif().get(274, 1)
            actual = original.size[::-1] if orientation in (5, 6, 7, 8) else original.size
        x, y, crop_w, crop_h = shot["crop_pixels"]
        zoom = shot["max_zoom"]
        if (tuple(shot["oriented_pixels"]) != actual
                or not all(math.isfinite(value) for value in (x, y, crop_w, crop_h, zoom))
                or min(x, y) < 0
                or x + crop_w > actual[0] or y + crop_h > actual[1]
                or zoom < 1):
            raise ValueError(f"Crop receipt does not match the oriented source: {name}")
        if crop_w / zoom < width or crop_h / zoom < height:
            raise ValueError(f"Crop upscales this source at maximum zoom: {name}")
        checked.append(dict(source=name, original_pixels=list(actual), maximum_zoom=zoom,
                            minimum_crop_pixels=[math.floor(crop_w/zoom), math.floor(crop_h/zoom)]))
    if not checked:
        raise ValueError("No still-image crop receipts")
    return checked


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("resolved_cut", type=Path)
    parser.add_argument("sources", type=Path)
    parser.add_argument("--picture", nargs=2, type=int, metavar=("WIDTH", "HEIGHT"), required=True)
    args = parser.parse_args()
    print(json.dumps(verify(json.loads(args.resolved_cut.read_text()), args.sources,
                            args.picture), indent=2))
