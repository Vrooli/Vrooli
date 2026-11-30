"""Condition Wan VACE on one still image or the final frames of a clip."""

import argparse
import os
import sys
from itertools import islice

from . import _common
from .clip_packets import read_clip_packets, write_clip_packets
from .clip_vace import generate, scaled_size

TAIL_FRAMES = 9
MODEL_FRAMES = 25


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--model", required=True)
    parser.add_argument("--vram-gb", type=int, required=True)
    parser.add_argument("--prompt", required=True)
    parser.add_argument("--negative-prompt", default="")
    parser.add_argument("--seed", type=int, required=True)
    parser.add_argument("--image")
    args = parser.parse_args()

    import torch
    from PIL import Image

    torch.set_num_threads(max(1, int(os.environ.get("IMAGE_TOOLS_CPU_THREADS", "4"))))
    if args.image:
        tail = [_common.load_oriented_image(args.image, 16_000_000)[0]]
    else:
        tail = list(islice(read_clip_packets(Image, sys.stdin.buffer), TAIL_FRAMES + 1))
        if len(tail) != TAIL_FRAMES or any(frame.size != tail[0].size for frame in tail):
            parser.error("continuation requires nine frames of matching geometry")
    new_frames = MODEL_FRAMES - len(tail)
    source_size = tail[0].size
    size = scaled_size(source_size)
    scaled = [frame.resize(size, Image.Resampling.LANCZOS) for frame in tail]
    placeholder = Image.new("RGB", size, (127, 127, 127))
    frames = scaled + [placeholder] * new_frames
    known = Image.new("L", size, 0)
    unknown = Image.new("L", size, 255)
    masks = [known] * len(tail) + [unknown] * new_frames
    negative = args.negative_prompt or "cut, sudden scenery change, flicker, watermark, lettering"
    result = generate(torch, args.model, frames, masks, size, args.vram_gb, args.prompt, negative, args.seed)
    if len(result) != len(frames):
        raise ValueError("Wan VACE changed the continuation frame count")
    generated = result[len(tail):]
    if args.image:
        write_clip_packets([scaled[0], *generated], sys.stdout.buffer)
    else:
        write_clip_packets(
            (frame.convert("RGB").resize(source_size, Image.Resampling.LANCZOS) for frame in generated),
            sys.stdout.buffer,
        )


if __name__ == "__main__":
    main()
