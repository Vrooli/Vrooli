"""Reference-guided, temporally conditioned video appearance edits."""

from __future__ import annotations
from typing import Any

import html
from pathlib import Path
import unicodedata

MAX_FRAMES = 25
MAX_EDGE = 480


def edit_clip(np, Image, ndimage, torch, parse, frames, reference, parts, face_ids, background_ids,
              minimum_iou, model_path, prompt, vram_gb):
    from .clip_appearance import bounds, region_masks
    from .clip_geometry import intersection_over_union

    if not 1 <= len(frames) <= MAX_FRAMES:
        raise ValueError(f"Wan VACE requires 1 to {MAX_FRAMES} frames")
    original_size = frames[0].size
    if any(frame.size != original_size for frame in frames):
        raise ValueError("clip geometry changed during appearance editing")
    size = scaled_size(original_size)
    scaled = [frame.resize(size, Image.Resampling.LANCZOS) for frame in frames]
    masks = []
    previous: dict[int, Any] = {}
    for number, image in enumerate(frames, 1):
        labels = parse(image, size)
        try:
            regions = region_masks(np, ndimage, labels, parts, face_ids)
        except ValueError as exc:
            raise ValueError(f"frame {number}: {exc}") from exc
        protected = ndimage.binary_dilation(np.isin(labels, face_ids), iterations=5)
        allowed = np.zeros(labels.shape, dtype=bool)
        background = np.isin(labels, background_ids)
        for part, mask in regions.items():
            try:
                observed = bounds(np, mask)
            except ValueError as exc:
                raise ValueError(f"frame {number}: {part}: {exc}") from exc
            if part in previous and intersection_over_union(previous[part], observed) < minimum_iou:
                raise ValueError(f"frame {number}: {part} motion is too large to continue the generative edit")
            previous[part] = observed
            radius = 18 if part == "hair" else 9
            growth = ndimage.binary_dilation(mask, iterations=max(1, round(radius * min(size) / MAX_EDGE)))
            allowed |= mask | (growth & background)
        masks.append(Image.fromarray((allowed & ~protected).astype(np.uint8) * 255))

    count = len(scaled)
    padded = (-(count - 1)) % 4
    neutral = Image.new("RGB", size, (127, 127, 127))
    conditioned = [Image.composite(neutral, image, mask) for image, mask in zip(scaled, masks)]
    if padded:
        conditioned.extend([conditioned[-1]] * padded)
    input_masks = masks + [masks[-1]] * padded
    prompt = prompt.strip() or (
        f"Transfer the reference's {' and '.join(part.replace('-', ' ') for part in parts)} "
        "to the same person in this shot, preserving face, motion, lighting and background."
    )
    negative = "different face, painted texture, abrupt cuts, patchwork, text, face blur"
    result = generate(torch, model_path, conditioned, input_masks, size, vram_gb,
                      prompt, negative, seed=1652, reference_images=[reference])
    if len(result) != len(conditioned):
        raise ValueError("Wan VACE changed the clip frame count")
    for original, candidate, mask in zip(frames, result[:count], masks):
        distance = ndimage.distance_transform_edt(np.asarray(mask) > 0)
        opacity = Image.fromarray(np.rint(np.clip(distance / 6, 0, 1) * 255).astype(np.uint8))
        # Nearest-neighbor preserves the zero-valued pixels outside the mask.
        opacity = opacity.resize(original_size, Image.Resampling.NEAREST)
        candidate = candidate.convert("RGB").resize(original_size, Image.Resampling.LANCZOS)
        yield Image.composite(candidate, original, opacity)


def scaled_size(original_size):
    scale = min(1.0, MAX_EDGE / max(original_size))
    size = tuple(max(16, round(edge * scale / 16) * 16) for edge in original_size)
    if min(size) < 128:
        raise ValueError("Wan VACE requires at least 128 pixels on each scaled edge")
    return size


def encode_prompts(torch, model_path, prompt, negative):
    from transformers import AutoTokenizer, UMT5EncoderModel

    tokenizer = AutoTokenizer.from_pretrained(model_path / "tokenizer", local_files_only=True)
    encoder = UMT5EncoderModel.from_pretrained(
        model_path / "text_encoder", dtype=torch.bfloat16,
        low_cpu_mem_usage=True, local_files_only=True,
    )
    prompts = [
        " ".join(unicodedata.normalize("NFC", html.unescape(html.unescape(text))).split())
        for text in (prompt, negative)
    ]
    inputs = tokenizer(prompts, padding="max_length", max_length=192, truncation=True, return_tensors="pt")
    with torch.inference_mode():
        embeddings = encoder(**inputs).last_hidden_state
        return embeddings.masked_fill(~inputs.attention_mask.bool().unsqueeze(-1), 0).split(1, dim=0)


def generate(torch, model_path, conditioned, masks, size, vram_gb, prompt, negative, seed, reference_images=None):
    """Run one CUDA VACE sample with the encoder on CPU under the job's budget."""
    from diffusers import WanVACEPipeline

    if vram_gb < 7 or not torch.cuda.is_available():
        raise ValueError("Wan VACE requires its admitted CUDA memory budget")
    device = torch.device("cuda")
    budget = int((vram_gb - 0.5) * 1024**3)
    total = torch.cuda.get_device_properties(0).total_memory
    torch.cuda.set_per_process_memory_fraction(min(1.0, budget / total))
    model_path = Path(model_path)
    positive, negative = encode_prompts(torch, model_path, prompt, negative)
    # The CPU encoder's weights are out of scope before the denoiser loads.
    pipeline = WanVACEPipeline.from_pretrained(
        model_path, torch_dtype=torch.bfloat16, low_cpu_mem_usage=True,
        local_files_only=True, text_encoder=None, tokenizer=None,
    )
    width, height = size
    with torch.inference_mode():
        pipeline.transformer.to(device)
        pipeline.vae.to(device)
        pipeline.vae.enable_tiling(tile_sample_min_height=160, tile_sample_min_width=160,
                                   tile_sample_stride_height=120, tile_sample_stride_width=120)
        return pipeline(
            video=conditioned, mask=masks, reference_images=reference_images,
            height=height, width=width, num_frames=len(conditioned), num_inference_steps=30, guidance_scale=6.0,
            prompt_embeds=positive.to(device), negative_prompt_embeds=negative.to(device),
            generator=torch.Generator(device).manual_seed(seed), output_type="pil",
        ).frames[0]
