"""Track a point-prompted object with SAM2 and composite its selected region."""

import argparse
import json
import os
import sys

from ._color import lab_to_rgb, rgb_to_lab
from .clip_packets import read_clip_packets, write_clip_packets
from .sam2 import _processor, _prompts


class TrackedColor:
    """Use the selected region's midtones as a stable reference for recoloring."""

    def __init__(self, np, color, tone):
        self.np = np
        text = color.lstrip("#")
        rgb = tuple(int(text[i:i+2], 16) for i in (0, 2, 4))
        self.target = rgb_to_lab(np, np.array([[rgb]], dtype=np.uint8))[0, 0]
        self.match_midtone = tone == "match_midtone"
        self.anchor = None

    def apply(self, frame, mask):
        from PIL import Image
        from scipy.ndimage import distance_transform_edt

        np = self.np
        result = np.asarray(frame).copy()
        rows, cols = np.nonzero(mask)
        originals = result[rows, cols]
        lab = rgb_to_lab(np, originals[np.newaxis, ...])
        observed = np.quantile(lab, 0.65, axis=1)[0].astype(np.float32)
        self.anchor = observed if self.anchor is None else 0.75 * observed + 0.25 * self.anchor
        mapped = self.target + (lab - self.anchor) * np.array([1.0, 0.30, 0.30], dtype=np.float32)
        if not self.match_midtone:
            light = lab[..., 0]
            midpoint = np.clip(self.anchor[0], 4.0, 96.0)
            target = self.target[0]
            mapped[..., 0] = np.where(light <= midpoint,
                target * np.clip(light / midpoint, 0, 1),
                target + (100 - target) * np.clip((light - midpoint) / (100 - midpoint), 0, 1))
            mapped[..., 1:] *= np.clip(mapped[..., 0:1] / 18.0, 0, 1)
        colors = lab_to_rgb(np, mapped)[0]
        opacity = np.clip(distance_transform_edt(mask)[rows, cols] / 2, 0, 1)[:, None]
        result[rows, cols] = np.rint(opacity * colors + (1 - opacity) * originals).astype(np.uint8)
        return Image.fromarray(result)


def background_plate(Image, ImageOps, size, options, path=None):
    if path is None:
        color = options.get("background", "#000000").lstrip("#")
        return Image.new("RGB", size, "#" + color)
    with Image.open(path) as source:
        fitted = ImageOps.fit(source.convert("RGBA"), size, Image.Resampling.LANCZOS)
    plate = Image.new("RGB", size)
    plate.paste(fitted, mask=fitted.getchannel("A"))
    return plate


def foreground_matte(np, Image, mask, values, feather):
    if not feather:
        return Image.fromarray(np.where(mask, 255, 0).astype(np.uint8))
    # Mark the pixels on both sides of each horizontal or vertical transition.
    # The confidence only changes those pixels near the contour.
    boundary = np.zeros_like(mask)
    horizontal = mask[:, 1:] != mask[:, :-1]
    boundary[:, 1:] |= horizontal
    boundary[:, :-1] |= horizontal
    vertical = mask[1:] != mask[:-1]
    boundary[1:] |= vertical
    boundary[:-1] |= vertical
    alpha = np.where(mask, 255, 0).astype(np.uint8)
    alpha[boundary] = np.rint(np.clip(0.5 + values[boundary] / 4, 0, 1) * 255).astype(np.uint8)
    return Image.fromarray(alpha)


def track_masks(model_path, device_name, points, frames):
    """Yield each original frame with its binary mask and SAM2 logits."""
    import numpy as np
    import torch
    from transformers import Sam2VideoModel, Sam2VideoProcessor, Sam2VideoVideoProcessor

    torch.set_num_threads(max(1, int(os.environ.get("IMAGE_TOOLS_CPU_THREADS", "4"))))
    device = torch.device(device_name)
    dtype = torch.float32
    if device_name == "cuda":
        if not torch.cuda.is_available():
            raise ValueError("CUDA was admitted but is unavailable for SAM2")
        if torch.cuda.is_bf16_supported():
            dtype = torch.bfloat16
    model = Sam2VideoModel.from_pretrained(model_path, local_files_only=True, dtype=dtype).to(device).eval()
    still_processor = _processor()
    processor = Sam2VideoProcessor(
        still_processor.image_processor, Sam2VideoVideoProcessor(), target_size=still_processor.target_size,
    )
    session = processor.init_video_session(
        inference_device=device, video_storage_device="cpu", inference_state_device="cpu", dtype=dtype,
    )
    prompt = json.dumps({"points": points})
    size = None
    with torch.inference_mode():
        for index, frame in enumerate(frames):
            if index >= 96:
                raise ValueError("SAM2 clip exceeds the 96 frame tracking limit")
            if size is None:
                size = frame.size
            if frame.size != size:
                raise ValueError("SAM2 tracking requires constant frame geometry")
            inputs = processor(images=frame, device=device, return_tensors="pt").to(device)
            if index == 0:
                processor.add_inputs_to_inference_session(
                    inference_session=session, frame_idx=0, obj_ids=1,
                    original_size=inputs.original_sizes[0], **_prompts(prompt, size),
                )
            outputs = model(inference_session=session, frame=inputs.pixel_values[0].to(dtype=dtype))
            logits = processor.post_process_masks(
                [outputs.pred_masks], original_sizes=inputs.original_sizes, binarize=False,
            )[0]
            values = logits.float().cpu().numpy().squeeze()
            mask = values > 0
            if not np.isfinite(values).all() or not mask.any():
                raise ValueError(f"the tracked object is missing at frame {index + 1}")
            yield frame, mask, values
    if size is None:
        raise ValueError("SAM2 needs at least one input frame")


def track(model_path, device_name, options, frames, background=None):
    import numpy as np
    from PIL import Image, ImageOps

    mode = options.get("mode")
    recolor = TrackedColor(np, options["color"], options.get("tone")) if mode == "recolor" else None
    plate = None
    for frame, mask, values in track_masks(model_path, device_name, options["points"], frames):
        if recolor is not None:
            yield recolor.apply(frame, mask)
            continue
        if mode == "cutout" and plate is None:
            plate = background_plate(Image, ImageOps, frame.size, options, background)
        matte = foreground_matte(np, Image, mask, values, feather=background is not None)
        yield matte.convert("RGB") if plate is None else Image.composite(frame, plate, matte)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--model", required=True)
    parser.add_argument("--device", choices=("cpu", "cuda"), required=True)
    parser.add_argument("--params", required=True)
    parser.add_argument("--background-image")
    args = parser.parse_args()
    options = json.loads(args.params)
    if bool(options.get("use_background_image")) != bool(args.background_image) or (
        args.background_image and options.get("mode") != "cutout"
    ):
        parser.error("the cutout background path must match the request")

    from PIL import Image

    frames = read_clip_packets(Image, sys.stdin.buffer)
    write_clip_packets(track(args.model, args.device, options, frames, args.background_image), sys.stdout.buffer)


if __name__ == "__main__":
    main()
