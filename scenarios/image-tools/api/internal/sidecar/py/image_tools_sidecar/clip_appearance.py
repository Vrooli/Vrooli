"""Local color or texture transfer into stable hair and upper-clothes masks."""
from typing import Any

import argparse
import os
import sys
from itertools import islice
from dataclasses import dataclass

from . import _common
from .clip_geometry import intersection_over_union
from .clip_packets import read_clip_packets, write_clip_packets
from .semantic_segment import _resident_parser, clean_mask, resolve_labels, semantic_labels

PARTS = ("hair", "upper-clothes")


def bounds(np, mask):
    rows, columns = np.nonzero(mask)
    if len(rows) < 16:
        raise ValueError("visible region is too small")
    return np.array([columns.min(), rows.min(), columns.max() + 1, rows.max() + 1], dtype=np.float32)


@dataclass
class RegionTransfer:
    """Reference pixels are prepared once; only placement changes per frame."""

    texture: Any = None
    color: Any = None
    previous: Any = None
    previous_color: Any = None

    @classmethod
    def prepare(cls, np, ndimage, reference, mask, method):
        x0, y0, x1, y1 = bounds(np, mask).astype(int)
        reference = np.asarray(reference)
        if method == "color":
            return cls(color=np.median(reference[mask], axis=0))
        crop = reference[y0:y1, x0:x1]
        visible = mask[y0:y1, x0:x1]
        # Fill excluded pixels from their nearest visible neighbour to keep
        # background and skin outside the source label from entering the edit.
        nearest = ndimage.distance_transform_edt(~visible, return_distances=False, return_indices=True)
        return cls(crop[nearest[0], nearest[1]])

    def apply(self, np, ndimage, result, mask, minimum_iou):
        observed = bounds(np, mask)
        if self.previous is None:
            placement = observed
        else:
            if intersection_over_union(observed, self.previous) < minimum_iou:
                raise ValueError("region motion is too large to continue the transfer")
            placement = 0.75 * observed + 0.25 * self.previous
        self.previous = placement

        # Work only inside the observed region. A one-pixel pad also makes
        # distance to a crop edge behave like distance to background.
        x0, y0, x1, y1 = observed.astype(int)
        region = mask[y0:y1, x0:x1]
        local_y, local_x = np.nonzero(region)
        rows, cols = local_y + y0, local_x + x0
        original = result[rows, cols].astype(np.float32)
        if self.color is not None:
            luma = np.asarray([0.2126, 0.7152, 0.0722], dtype=np.float32)
            target_luma = original @ luma
            reference_luma = float(self.color @ luma)
            median = float(np.median(target_luma))
            if self.previous_color is not None:
                median = 0.75 * median + 0.25 * self.previous_color
            self.previous_color = median
            # A shared luminance gain preserves dark texture without amplifying
            # low-light red, green and blue noise at different rates.
            gain = min(3.0, reference_luma / max(median, 1.0))
            palette = self.color / max(reference_luma, 1.0)
            pixels = np.clip((target_luma * gain)[:, None] * palette, 0, 255)
        else:
            height, width = self.texture.shape[:2]
            left, top, right, bottom = placement
            x = (cols - left) / max(right - left - 1, 1) * (width - 1)
            y = (rows - top) / max(bottom - top - 1, 1) * (height - 1)
            pixels = np.stack([
                ndimage.map_coordinates(self.texture[..., c], (y, x), order=1, mode="nearest")
                for c in range(3)
            ], axis=1)
        distance = ndimage.distance_transform_edt(np.pad(region, 1))[local_y + 1, local_x + 1]
        feather = max(2, min(8, min(mask.shape) / 64))
        ramp = np.clip(distance / feather, 0, 1)
        alpha = (ramp * ramp * (3 - 2 * ramp))[:, None]
        result[rows, cols] = np.rint(original * (1 - alpha) + pixels * alpha).astype(np.uint8)


def region_masks(np, ndimage, label_map, selected, face_ids):
    face_labels = np.isin(label_map, face_ids)
    face = clean_mask(face_labels)
    _, faces = ndimage.label(face)
    if faces != 1:
        raise ValueError("appearance transfer requires a single visible face")
    # A segmentation boundary can borrow cheek or neck pixels. Keep a
    # short, scale-aware border around the parsed face in both images.
    radius = max(1, min(8, round(min(label_map.shape) / 72)))
    protected = ndimage.distance_transform_edt(~(face | face_labels)) <= radius
    return {
        part: clean_mask(np.isin(label_map, ids), fill_holes=False) & ~protected
        for part, ids in selected.items()
    }


def transform(np, Image, ndimage, parse, reference, frames, selected, face_ids, minimum_iou, method="texture"):
    reference_masks = region_masks(np, ndimage, parse(reference), selected, face_ids)
    prepared = {part: RegionTransfer.prepare(np, ndimage, reference, mask, method) for part, mask in reference_masks.items()}
    count = 0
    for count, frame in enumerate(frames, 1):
        try:
            masks = region_masks(np, ndimage, parse(frame), selected, face_ids)
            result = np.asarray(frame).copy()
            for part, region in prepared.items():
                region.apply(np, ndimage, result, masks[part], minimum_iou)
        except ValueError as exc:
            raise ValueError(f"frame {count}: {exc}") from exc
        yield Image.fromarray(result)
    if count == 0:
        raise ValueError("appearance transfer requires at least one target frame")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--model", required=True)
    parser.add_argument("--device", choices=("cpu", "cuda"), default="cpu")
    parser.add_argument("--reference", required=True)
    parser.add_argument("--part", action="append", choices=PARTS, required=True)
    parser.add_argument("--minimum-iou", type=float, required=True)
    parser.add_argument("--method", choices=("texture", "color", "vace"), default="texture")
    parser.add_argument("--generator-model")
    parser.add_argument("--prompt", default="")
    parser.add_argument("--vram-gb", type=int, default=0)
    args = parser.parse_args()
    if not 0 < args.minimum_iou <= 1:
        parser.error("--minimum-iou must be in (0, 1]")

    if args.method == "vace" and (not args.generator_model or args.device != "cuda"):
        parser.error("vace requires the admitted GPU and generator model")
    if args.method != "vace" and args.prompt:
        parser.error("the appearance prompt requires vace")

    import numpy as np
    import torch
    from PIL import Image
    from scipy import ndimage

    if args.device == "cuda" and not torch.cuda.is_available():
        _common.fail("CUDA was admitted but is unavailable for clip appearance", code=5)
    torch.set_num_threads(max(1, int(os.environ.get("IMAGE_TOOLS_CPU_THREADS", "4"))))
    # Parsing runs before the VACE model loads. Keep both the parser and text
    # encoder on CPU so they share the job's host memory and thread budget.
    device = torch.device("cpu" if args.method == "vace" else args.device)
    (processor, model), _, _ = _resident_parser(args.model, device)
    labels = {int(key): value for key, value in model.config.id2label.items()}
    selected = {part: resolve_labels(part, labels) for part in args.part}
    face_ids = resolve_labels("face", labels)
    reference, _ = _common.load_oriented_image(args.reference, 16_000_000)
    frames = read_clip_packets(Image, sys.stdin.buffer)

    def parse(image, output_size=None):
        return semantic_labels(processor, model, image, device, output_size=output_size)

    try:
        if args.method == "vace":
            from .clip_vace import MAX_FRAMES, edit_clip

            output = edit_clip(
                np, Image, ndimage, torch, parse, list(islice(frames, MAX_FRAMES + 1)), reference,
                selected, face_ids, resolve_labels("background", labels), args.minimum_iou,
                args.generator_model, args.prompt, args.vram_gb,
            )
        else:
            output = transform(np, Image, ndimage, parse, reference, frames, selected, face_ids, args.minimum_iou, args.method)
        write_clip_packets(output, sys.stdout.buffer)
    except (OSError, ValueError) as exc:
        _common.fail(f"clip appearance transfer failed: {exc}", code=9)


if __name__ == "__main__":
    main()
