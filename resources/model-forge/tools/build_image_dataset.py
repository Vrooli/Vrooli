#!/usr/bin/env python3
"""Generate an owned, rights-clean image concept dataset for LoRA training.

The concept images are synthesized locally by a pinned diffusion base. Nothing
is downloaded here and no third-party image is copied. The output is:

* ``train/`` images plus ``train.jsonl`` captions for the training split;
* ``holdout/`` reference images generated with different seeds and never trained
  on;
* ``suite.json`` an image evaluation suite whose cases carry a prompt, a
  held-out reference image, and the concept text used for CLIP scoring;
* ``rights.json`` a rights receipt for the generated dataset.

This is deliberately a reference adapter, not part of the control plane.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import sys
import time
from pathlib import Path

os.environ.setdefault("HF_HUB_OFFLINE", "1")
os.environ.setdefault("TRANSFORMERS_OFFLINE", "1")


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Generate a synthetic image concept dataset")
    parser.add_argument("--base", required=True, help="Diffusers base directory")
    parser.add_argument("--prompt", required=True, help="Rich generation prompt for concept references")
    parser.add_argument("--train-caption", required=True, help="Caption used for every training image")
    parser.add_argument("--concept", required=True, help="Short concept text used by CLIP scoring")
    parser.add_argument("--trigger", default="sks", help="Trigger token used in evaluation prompts")
    parser.add_argument("--count", type=int, default=32)
    parser.add_argument("--holdout", type=int, default=8)
    parser.add_argument("--resolution", type=int, default=512)
    parser.add_argument("--steps", type=int, default=25)
    parser.add_argument("--guidance", type=float, default=7.0)
    parser.add_argument("--seed", type=int, default=20261205)
    parser.add_argument("--out", required=True)
    return parser.parse_args(argv)


def sha256_bytes(body: bytes) -> str:
    return hashlib.sha256(body).hexdigest()


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    import torch
    from diffusers import StableDiffusionPipeline

    if not torch.cuda.is_available():
        raise SystemExit("image dataset generation requires CUDA")
    out = Path(args.out)
    (out / "train").mkdir(parents=True, exist_ok=True)
    (out / "holdout").mkdir(parents=True, exist_ok=True)

    pipe = StableDiffusionPipeline.from_pretrained(
        args.base, torch_dtype=torch.float16, safety_checker=None, requires_safety_checker=False
    )
    pipe.set_progress_bar_config(disable=True)
    pipe.to("cuda")

    started = time.time()
    rows: list[dict[str, str]] = []
    heldout: list[dict[str, str]] = []
    base_seed = args.seed

    def render(prompt: str, seed: int) -> "object":
        generator = torch.Generator(device="cuda").manual_seed(seed)
        return pipe(
            prompt,
            num_inference_steps=args.steps,
            guidance_scale=args.guidance,
            generator=generator,
            height=args.resolution,
            width=args.resolution,
        ).images[0]

    for index in range(args.count):
        seed = base_seed + index
        image = render(args.prompt, seed)
        name = f"train-{index:03d}.png"
        image.save(out / "train" / name)
        rows.append(
            {
                "id": f"train-{index:03d}",
                "split": "train",
                "image": str((out / "train" / name).resolve()),
                "text": args.train_caption,
                "seed": str(seed),
            }
        )

    for index in range(args.holdout):
        seed = base_seed + 10000 + index
        image = render(args.prompt, seed)
        name = f"holdout-{index:03d}.png"
        image.save(out / "holdout" / name)
        heldout.append(
            {
                "id": f"holdout-{index:03d}",
                "split": "heldout",
                "image": str((out / "holdout" / name).resolve()),
                "text": args.train_caption,
                "seed": str(seed),
            }
        )

    (out / "train.jsonl").write_text("".join(json.dumps(row) + "\n" for row in rows), encoding="utf-8")
    (out / "holdout.jsonl").write_text("".join(json.dumps(row) + "\n" for row in heldout), encoding="utf-8")

    cases = []
    for index, row in enumerate(heldout):
        cases.append(
            {
                "id": f"case-{index:03d}",
                "prompt": f"{args.trigger} {args.concept}",
                "concept": args.concept,
                "reference": row["image"],
                "seed": args.seed + 50000 + index,
            }
        )
    case_manifest = sha256_bytes(json.dumps(cases, sort_keys=True, separators=(",", ":")).encode("utf-8"))
    suite = {
        "schema": "model-variant-image-suite/v1",
        "id": "image-concept-fidelity",
        "revision": sha256_bytes(json.dumps(cases, sort_keys=True).encode("utf-8")),
        "split": "heldout",
        "primary_metric": "concept_similarity",
        "min_delta": 0.02,
        "grader_revision": sha256_bytes(b"image_lora_eval.py/clip-concept-v1"),
        "concept": args.concept,
        "case_manifest_sha256": case_manifest,
        "cases": cases,
        "provenance": {
            "source_kind": "operator",
            "source": "locally synthesized concept references",
            "confidence": "high",
            "observed_at": time.strftime("%Y-%m-%d", time.gmtime()),
        },
    }
    (out / "suite.json").write_text(json.dumps(suite, indent=2) + "\n", encoding="utf-8")

    rights = {
        "license": "CreativeML-OpenRAIL-M",
        "classification": "conditional",
        "reviewed": time.strftime("%Y-%m-%d", time.gmtime()),
        "source": "locally synthesized by a pinned diffusion base",
        "notes": [
            "Generated images inherit the base model license and contain no third-party training images.",
            "The dataset depicts a synthetic object; it does not contain a real person's likeness.",
        ],
    }
    (out / "rights.json").write_text(json.dumps(rights, indent=2) + "\n", encoding="utf-8")

    summary = {
        "status": "generated",
        "out": str(out),
        "train_images": len(rows),
        "holdout_images": len(heldout),
        "suite_revision": suite["revision"],
        "case_manifest_sha256": case_manifest,
        "elapsed_seconds": round(time.time() - started, 3),
    }
    print(json.dumps(summary))
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
