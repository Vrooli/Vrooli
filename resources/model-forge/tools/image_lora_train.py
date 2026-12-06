#!/usr/bin/env python3
"""Reference diffusion LoRA trainer for the model-forge diffusers-lora engine.

This is an *adapter*, not a dependency of the control plane. It trains a
low-rank adapter on a pinned diffusion base and an immutable image dataset,
then writes both PEFT and diffusers-format LoRA files beside a training receipt.

Design constraints, matching the text trainer:

* offline-first: the governed acquisition step owns the base weights, so the
  trainer never downloads a model or dataset;
* deterministic: the seed, dataset identity, base digest, and every parameter
  are recorded;
* resumable: checkpoints are written under the job work directory and an
  interrupted attempt can resume from an explicit checkpoint;
* modality-honest: image rows are images plus captions, and the output is a
  diffusers-loadable LoRA that image-tools can import and gate.

Required packages: torch, diffusers, transformers, peft, safetensors, Pillow.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import math
import os
import platform
import random
import re
import sys
import time
from dataclasses import dataclass
from datetime import datetime, timezone
from pathlib import Path
from typing import Any, Iterable

os.environ.setdefault("HF_HUB_OFFLINE", "1")
os.environ.setdefault("TRANSFORMERS_OFFLINE", "1")
os.environ.setdefault("TOKENIZERS_PARALLELISM", "false")
os.environ.setdefault("PYTORCH_CUDA_ALLOC_CONF", "expandable_segments:True")


class TrainingError(RuntimeError):
    """A user-facing training contract failure."""


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Reference diffusion LoRA trainer")
    parser.add_argument("--base", required=True, help="Diffusers directory or single-file checkpoint")
    parser.add_argument("--dataset", required=True, help="Comma-separated JSONL dataset files")
    parser.add_argument("--dataset-id", required=True)
    parser.add_argument("--dataset-revision", required=True)
    parser.add_argument("--dataset-split", default="train")
    parser.add_argument("--output", required=True, help="Adapter output directory")
    parser.add_argument("--recipe", required=True, choices=["lora_sft", "image_lora_sft", "qlora_sft"])
    parser.add_argument("--rank", type=int, default=8)
    parser.add_argument("--alpha", type=int, default=16)
    parser.add_argument("--dropout", type=float, default=0.05)
    parser.add_argument("--epochs", type=float, default=4.0)
    parser.add_argument("--learning-rate", type=float, default=1e-4)
    parser.add_argument("--batch-size", type=int, default=1)
    parser.add_argument("--gradient-accumulation", type=int, default=4)
    parser.add_argument("--max-seq-len", type=int, default=77)
    parser.add_argument("--target-modules", required=True)
    parser.add_argument("--resolution", type=int, default=512)
    parser.add_argument("--architecture", default="sd15")
    parser.add_argument("--seed", type=int, default=42)
    parser.add_argument("--teacher", default="")
    parser.add_argument("--resume-from", default="")
    parser.add_argument("--max-steps", type=int, default=0, help="Optional step cap for a bounded first run")
    parser.add_argument("--checkpoint-every", type=int, default=0, help="Checkpoint interval in optimizer steps (0 = every epoch)")
    parser.add_argument("--overwrite", action="store_true")
    return parser.parse_args(argv)


def set_seed(seed: int) -> None:
    random.seed(seed)
    try:
        import numpy as np

        np.random.seed(seed)
    except Exception:
        pass
    import torch

    torch.manual_seed(seed)
    if torch.cuda.is_available():
        torch.cuda.manual_seed_all(seed)


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def base_candidates(raw: str) -> list[Path]:
    return [Path(item.strip()) for item in raw.split(",") if item.strip()]


def select_base(raw: str) -> Path:
    candidates = base_candidates(raw)
    if not candidates:
        raise TrainingError("no base artifact path was provided")
    for path in candidates:
        if path.is_dir() and (path / "model_index.json").is_file():
            return path
        if path.is_file() and path.suffix.lower() == ".safetensors":
            return path
    raise TrainingError("base must be a diffusers directory (model_index.json) or a .safetensors checkpoint")


def read_rows(paths: Iterable[str]) -> list[dict[str, Any]]:
    rows: list[dict[str, Any]] = []
    for raw in paths:
        path = Path(raw.strip())
        if not path.is_file():
            # Image dataset split files are JSONL manifests. A split may also
            # pin the referenced image files themselves; ignore non-manifests.
            if path.suffix.lower() not in (".jsonl", ".json"):
                continue
            raise TrainingError(f"dataset manifest does not exist: {path}")
        if path.suffix.lower() not in (".jsonl", ".json"):
            continue
        if path.suffix.lower() == ".json":
            payload = json.loads(path.read_text(encoding="utf-8"))
            if not isinstance(payload, list):
                raise TrainingError(f"{path} must contain a JSON array of rows")
            rows.extend(payload)
            continue
        with path.open("r", encoding="utf-8") as handle:
            for line_number, line in enumerate(handle, start=1):
                line = line.strip()
                if not line:
                    continue
                try:
                    rows.append(json.loads(line))
                except json.JSONDecodeError as exc:
                    raise TrainingError(f"{path}:{line_number}: invalid JSON: {exc}") from exc
    if not rows:
        raise TrainingError("dataset produced zero image rows")
    return rows


def image_field(row: dict[str, Any]) -> str:
    for key in ("image", "image_path", "file_name", "path", "image_file", "file"):
        value = row.get(key)
        if isinstance(value, str) and value.strip():
            return value.strip()
    raise TrainingError("each image row must name an image file (image/image_path/file_name/path)")


def caption_field(row: dict[str, Any]) -> str:
    for key in ("text", "caption", "prompt", "description"):
        value = row.get(key)
        if isinstance(value, str) and value.strip():
            return value.strip()
    raise TrainingError("each image row must carry a non-empty caption (text/caption/prompt/description)")


def resolve_images(rows: list[dict[str, Any]], manifests: list[Path]) -> list[tuple[Path, str]]:
    roots = [path.parent for path in manifests]
    pairs: list[tuple[Path, str]] = []
    for row in rows:
        raw = Path(image_field(row)).expanduser()
        candidates = [raw] if raw.is_absolute() else [root / raw for root in roots]
        chosen = next((candidate for candidate in candidates if candidate.is_file()), None)
        if chosen is None:
            raise TrainingError(f"image file does not exist: {raw}")
        pairs.append((chosen, caption_field(row)))
    return pairs


@dataclass
class TokenizedDataset:
    images: list[Path]
    captions: list[str]
    token_ids: Any
    token_mask: Any


def preprocess_images(paths: list[Path], resolution: int) -> Any:
    import torch
    from PIL import Image

    tensors = []
    for path in paths:
        with Image.open(path) as image:
            image = image.convert("RGB")
            # Resize shortest edge then center crop keeps aspect while matching
            # the diffusion training distribution.
            width, height = image.size
            scale = resolution / min(width, height)
            new_size = (max(resolution, int(round(width * scale))), max(resolution, int(round(height * scale))))
            image = image.resize(new_size, Image.LANCZOS)
            left = (new_size[0] - resolution) // 2
            top = (new_size[1] - resolution) // 2
            image = image.crop((left, top, left + resolution, top + resolution))
            array = torch.frombuffer(bytearray(image.tobytes()), dtype=torch.uint8)
            array = array.reshape(resolution, resolution, 3).permute(2, 0, 1).float()
            tensors.append(array / 127.5 - 1.0)
    return torch.stack(tensors)


def tokenize_captions(captions: list[str], tokenizer: Any, max_length: int) -> tuple[Any, Any]:
    encoded = tokenizer(
        captions,
        max_length=max_length,
        padding="max_length",
        truncation=True,
        return_tensors="pt",
    )
    return encoded.input_ids, encoded.attention_mask


def lora_state_dict_from_peft(peft_state: dict[str, Any], scale: float) -> dict[str, Any]:
    """Convert PEFT LoRA keys to the diffusers ``lora.down``/``lora.up`` layout.

    Diffusers' raw LoRA loader does not carry the PEFT alpha/rank scale, so the
    scale is folded into the up-projection. The saved file is therefore correct
    at the loader's default unit scale.
    """
    converted: dict[str, Any] = {}
    for key, value in peft_state.items():
        name = key
        name = re.sub(r"^base_model\.model\.", "", name)
        name = re.sub(r"\.lora_A(?:\.default)?\.weight$", ".lora.down.weight", name)
        name = re.sub(r"\.lora_B(?:\.default)?\.weight$", ".lora.up.weight", name)
        if ".lora.down." not in name and ".lora.up." not in name:
            continue
        if name.endswith(".lora.up.weight"):
            value = value * scale
        converted["unet." + name] = value
    return converted


def save_peft_and_diffusers(output: Path, unet: Any, alpha: int, rank: int) -> tuple[Path, Path]:
    from peft import get_peft_model_state_dict
    from safetensors.torch import save_file

    peft_state = {key: value.detach().cpu() for key, value in get_peft_model_state_dict(unet).items()}
    peft_dir = output / "peft"
    peft_dir.mkdir(parents=True, exist_ok=True)
    peft_path = peft_dir / "adapter_model.safetensors"
    save_file(peft_state, str(peft_path), metadata={"format": "pt"})
    config = unet.peft_config["default"].to_dict()
    if isinstance(config.get("target_modules"), set):
        config["target_modules"] = sorted(config["target_modules"])
    (peft_dir / "adapter_config.json").write_text(
        json.dumps(config, indent=2, default=str) + "\n", encoding="utf-8"
    )

    diffusers_state = lora_state_dict_from_peft(peft_state, alpha / max(rank, 1))
    diffusers_path = output / "pytorch_lora_weights.safetensors"
    save_file(diffusers_state, str(diffusers_path), metadata={"format": "pt", "lora_alpha": str(alpha), "lora_rank": str(rank)})
    return peft_path, diffusers_path


def load_pipeline(base: Path, torch: Any):
    from diffusers import StableDiffusionPipeline

    if base.is_file():
        pipe = StableDiffusionPipeline.from_single_file(
            str(base), torch_dtype=torch.float16, safety_checker=None, requires_safety_checker=False
        )
    else:
        pipe = StableDiffusionPipeline.from_pretrained(
            str(base), torch_dtype=torch.float16, safety_checker=None, requires_safety_checker=False
        )
    pipe.set_progress_bar_config(disable=True)
    return pipe


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    import torch
    from diffusers import DDPMScheduler
    from peft import LoraConfig, get_peft_model, set_peft_model_state_dict
    from transformers import CLIPTokenizer

    if not torch.cuda.is_available():
        raise TrainingError("image adapter training requires a CUDA device on this declared platform")
    if args.rank <= 0 or args.alpha <= 0:
        raise TrainingError("rank and alpha must be positive")
    if args.resolution < 256 or args.resolution > 1024 or args.resolution % 64 != 0:
        raise TrainingError("resolution must be a multiple of 64 in 256..1024")

    output = Path(args.output)
    if output.exists() and any(output.iterdir()) and not args.overwrite and not args.resume_from:
        raise TrainingError(f"output directory is not empty: {output} (use --overwrite or --resume-from)")
    output.mkdir(parents=True, exist_ok=True)

    set_seed(args.seed)
    started = time.time()
    timestamps = [Path(item.strip()) for item in args.dataset.split(",") if item.strip()]
    rows = read_rows(args.dataset.split(","))
    pairs = resolve_images(rows, [path for path in timestamps if path.suffix.lower() in (".jsonl", ".json")])
    if not pairs:
        raise TrainingError("dataset resolved zero image/caption pairs")

    base = select_base(args.base)
    tokenizer = CLIPTokenizer.from_pretrained(str(base), subfolder="tokenizer") if base.is_dir() else None

    pipe = load_pipeline(base, torch)
    if tokenizer is None:
        tokenizer = pipe.tokenizer
    pipe.to("cuda")
    pipe.vae.requires_grad_(False)
    pipe.text_encoder.requires_grad_(False)
    pipe.unet.requires_grad_(False)
    pipe.vae.eval()
    pipe.text_encoder.eval()
    pipe.unet.enable_gradient_checkpointing()

    images = preprocess_images([pair[0] for pair in pairs], args.resolution)
    captions = [pair[1] for pair in pairs]
    token_ids, token_mask = tokenize_captions(captions, tokenizer, args.max_seq_len)
    dataset = TokenizedDataset([pair[0] for pair in pairs], captions, token_ids, token_mask)

    lora_config = LoraConfig(
        r=args.rank,
        lora_alpha=args.alpha,
        lora_dropout=args.dropout,
        init_lora_weights="gaussian",
        target_modules=[module.strip() for module in args.target_modules.split(",") if module.strip()],
    )
    pipe.unet = get_peft_model(pipe.unet, lora_config)
    pipe.unet.to("cuda")
    pipe.unet.train()
    trainable = [parameter for parameter in pipe.unet.parameters() if parameter.requires_grad]
    if not trainable:
        raise TrainingError("LoRA configuration produced no trainable parameters")

    scheduler = DDPMScheduler.from_config(pipe.scheduler.config)
    optimizer = torch.optim.AdamW(trainable, lr=args.learning_rate, betas=(0.9, 0.999), weight_decay=1e-2, eps=1e-8)
    scaler = torch.amp.GradScaler("cuda")
    micro_batches = math.ceil(len(dataset.images) / args.batch_size)
    steps_per_epoch = max(1, math.ceil(micro_batches / args.gradient_accumulation))
    total_steps = max(1, int(round(steps_per_epoch * args.epochs)))
    if args.max_steps > 0:
        total_steps = min(total_steps, args.max_steps)
    warmup = max(1, int(total_steps * 0.05))

    def lr_lambda(step: int) -> float:
        if step < warmup:
            return step / warmup
        progress = (step - warmup) / max(1, total_steps - warmup)
        return max(0.05, 0.5 * (1 + math.cos(math.pi * progress)))

    lr_scheduler = torch.optim.lr_scheduler.LambdaLR(optimizer, lr_lambda)

    start_step = 0
    start_epoch = 0
    if args.resume_from:
        resume = Path(args.resume_from)
        state_path = resume / "training_state.pt"
        if not state_path.is_file():
            raise TrainingError(f"resume checkpoint is missing training_state.pt: {resume}")
        state = torch.load(state_path, map_location="cpu", weights_only=False)
        set_peft_model_state_dict(pipe.unet, state["lora"])
        optimizer.load_state_dict(state["optimizer"])
        start_step = int(state.get("step", 0))
        start_epoch = int(state.get("epoch", 0))

    checkpoint_dir = output / "checkpoints"
    keep_checkpoints = 2

    def write_checkpoint(step: int, epoch: int) -> Path:
        from peft import get_peft_model_state_dict

        checkpoint = checkpoint_dir / f"step-{step:06d}"
        checkpoint.mkdir(parents=True, exist_ok=True)
        state = {
            "step": step,
            "epoch": epoch,
            "lora": {key: value.detach().cpu() for key, value in get_peft_model_state_dict(pipe.unet).items()},
            "optimizer": optimizer.state_dict(),
            "parameters": {key: value for key, value in vars(args).items()},
        }
        torch.save(state, checkpoint / "training_state.pt")
        checkpoints = sorted(checkpoint_dir.glob("step-*"))
        for stale in checkpoints[:-keep_checkpoints]:
            for child in stale.rglob("*"):
                if child.is_file():
                    child.unlink()
            for child in sorted(stale.rglob("*"), reverse=True):
                if child.is_dir():
                    child.rmdir()
            stale.rmdir()
        return checkpoint

    # Cache text embeddings once. Captions are static for the run.
    with torch.no_grad():
        text_input = token_ids.to("cuda")
        prompt_embeds = pipe.text_encoder(text_input)[0].to(dtype=torch.float16)

    vae_scale = getattr(pipe, "vae_scale_factor", 8)
    generator = torch.Generator(device="cuda").manual_seed(args.seed)
    global_step = start_step
    order = list(range(len(dataset.images)))
    epoch = start_epoch
    while global_step < total_steps:
        random.Random(args.seed + epoch).shuffle(order)
        epoch_loss = 0.0
        epoch_batches = 0
        optimizer.zero_grad(set_to_none=True)
        for batch_index in range(0, len(order), args.batch_size):
            if global_step >= total_steps:
                break
            batch = order[batch_index : batch_index + args.batch_size]
            pixel_values = images[batch].to("cuda", dtype=torch.float16)
            with torch.no_grad():
                latents = pipe.vae.encode(pixel_values).latent_dist.sample(generator)
                latents = latents * pipe.vae.config.scaling_factor
            noise = torch.randn(latents.shape, generator=generator, device="cuda", dtype=torch.float16)
            timesteps = torch.randint(0, scheduler.config.num_train_timesteps, (latents.shape[0],), device="cuda").long()
            noisy = scheduler.add_noise(latents, noise, timesteps)
            encoder_hidden = prompt_embeds[batch]
            with torch.autocast("cuda", dtype=torch.float16):
                prediction = pipe.unet(noisy, timesteps, encoder_hidden).sample
                target = noise
                loss = torch.nn.functional.mse_loss(prediction.float(), target.float())
            scaler.scale(loss / args.gradient_accumulation).backward()
            epoch_loss += float(loss.detach())
            epoch_batches += 1
            if (batch_index // args.batch_size + 1) % args.gradient_accumulation == 0:
                scaler.unscale_(optimizer)
                torch.nn.utils.clip_grad_norm_(trainable, 1.0)
                scaler.step(optimizer)
                scaler.update()
                optimizer.zero_grad(set_to_none=True)
                lr_scheduler.step()
                global_step += 1
                if args.checkpoint_every > 0 and global_step % args.checkpoint_every == 0:
                    write_checkpoint(global_step, epoch)
                if global_step >= total_steps:
                    break
        epoch += 1
        if args.checkpoint_every <= 0:
            write_checkpoint(global_step, epoch)
        if epoch - start_epoch > 200:
            raise TrainingError("training exceeded the epoch safety bound")

    peft_path, diffusers_path = save_peft_and_diffusers(output, pipe.unet, args.alpha, args.rank)
    elapsed = time.time() - started

    resources = {
        "cuda_device": torch.cuda.get_device_name(0),
        "vram_allocated_bytes": int(torch.cuda.max_memory_allocated()),
        "vram_reserved_bytes": int(torch.cuda.max_memory_reserved()),
    }
    receipt = {
        "schema": "model-variant-image-training-receipt/v1",
        "created_at": datetime.now(timezone.utc).isoformat(),
        "architecture": args.architecture,
        "base": {
            "path": str(base),
            "sha256": sha256_file(base) if base.is_file() else None,
            "files": [str(path) for path in base_candidates(args.base)],
        },
        "dataset": {
            "id": args.dataset_id,
            "revision": args.dataset_revision,
            "split": args.dataset_split,
            "files": [str(path) for path in timestamps],
            "images": len(dataset.images),
        },
        "parameters": {
            "rank": args.rank,
            "alpha": args.alpha,
            "dropout": args.dropout,
            "epochs": args.epochs,
            "learning_rate": args.learning_rate,
            "batch_size": args.batch_size,
            "gradient_accumulation": args.gradient_accumulation,
            "max_seq_len": args.max_seq_len,
            "resolution": args.resolution,
            "target_modules": [module.strip() for module in args.target_modules.split(",") if module.strip()],
            "seed": args.seed,
            "steps": global_step,
        },
        "outputs": {
            "peft": {"path": str(peft_path), "sha256": sha256_file(peft_path)},
            "diffusers": {"path": str(diffusers_path), "sha256": sha256_file(diffusers_path)},
        },
        "loss": {"last_epoch_mean": epoch_loss / max(epoch_batches, 1)},
        "resources": resources,
        "environment": {
            "python": platform.python_version(),
            "torch": getattr(torch, "__version__", "unknown"),
            "cuda": getattr(getattr(torch, "version", None), "cuda", None),
        },
        "elapsed_seconds": round(elapsed, 3),
    }
    (output / "training_receipt.json").write_text(json.dumps(receipt, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({"status": "trained", "output": str(output), "receipt": str(output / "training_receipt.json")}))
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main(sys.argv[1:]))
    except TrainingError as exc:
        print(f"image_lora_train: {exc}", file=sys.stderr)
        raise SystemExit(2)
