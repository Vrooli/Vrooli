#!/usr/bin/env python3
"""Held-out visual evaluation for a diffusion LoRA.

Generates the same seeded images with the base model and with the adapter, then
scores concept fidelity with CLIP:

* ``concept_similarity``: nearest-neighbour CLIP image similarity to held-out
  concept references (the primary metric);
* ``concept_text_similarity``: CLIP image/text similarity to the concept phrase;
* ``diversity``: one minus the mean pairwise similarity among candidate images.

The output is a ``model-variant-evaluation/v1`` record that the model-forge
gate can verify and promote. It is a reference grader, not part of the control
plane.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import sys
import time
from datetime import datetime, timezone
from pathlib import Path

os.environ.setdefault("HF_HUB_OFFLINE", "1")
os.environ.setdefault("TRANSFORMERS_OFFLINE", "1")


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="CLIP concept-fidelity evaluation for image LoRA")
    parser.add_argument("--base", required=True)
    parser.add_argument("--adapter", required=True, help="Adapter directory or .safetensors file")
    parser.add_argument("--suite", required=True)
    parser.add_argument("--out", required=True, help="Evaluation result JSON path")
    parser.add_argument("--images-dir", default="", help="Directory for generated inspection images")
    parser.add_argument("--job", required=True)
    parser.add_argument("--base-digest", required=True)
    parser.add_argument("--candidate-digest", required=True)
    parser.add_argument("--case-manifest-sha", required=True)
    parser.add_argument("--clip-model", default="openai/clip-vit-base-patch32")
    parser.add_argument("--steps", type=int, default=25)
    parser.add_argument("--guidance", type=float, default=7.0)
    parser.add_argument("--resolution", type=int, default=512)
    parser.add_argument("--seed-offset", type=int, default=0)
    return parser.parse_args(argv)


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def adapter_files(adapter: Path) -> tuple[Path, str]:
    if adapter.is_file():
        return adapter.parent, adapter.name
    for name in ("pytorch_lora_weights.safetensors", "adapter_model.safetensors"):
        candidate = adapter / name
        if candidate.is_file():
            return adapter, name
    peft = adapter / "peft" / "adapter_model.safetensors"
    if peft.is_file():
        return peft.parent, peft.name
    raise SystemExit(f"no LoRA safetensors found under {adapter}")


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    import torch
    from diffusers import StableDiffusionPipeline
    from PIL import Image
    from transformers import CLIPModel, CLIPProcessor

    if not torch.cuda.is_available():
        raise SystemExit("visual evaluation requires CUDA")
    suite = json.loads(Path(args.suite).read_text(encoding="utf-8"))
    cases = suite.get("cases", [])
    if not cases:
        raise SystemExit("suite has no cases")
    concept = suite.get("concept") or cases[0].get("concept") or ""
    images_dir = Path(args.images_dir) if args.images_dir else Path(args.out).with_suffix("")
    base_dir = images_dir / "base"
    candidate_dir = images_dir / "candidate"
    base_dir.mkdir(parents=True, exist_ok=True)
    candidate_dir.mkdir(parents=True, exist_ok=True)

    pipe = StableDiffusionPipeline.from_pretrained(
        args.base, torch_dtype=torch.float16, safety_checker=None, requires_safety_checker=False
    )
    pipe.set_progress_bar_config(disable=True)
    pipe.to("cuda")

    def render(prompt: str, seed: int) -> Image.Image:
        generator = torch.Generator(device="cuda").manual_seed(seed)
        return pipe(
            prompt,
            num_inference_steps=args.steps,
            guidance_scale=args.guidance,
            generator=generator,
            height=args.resolution,
            width=args.resolution,
        ).images[0]

    base_paths: list[Path] = []
    for case in cases:
        seed = int(case.get("seed", 0)) + args.seed_offset
        path = base_dir / f"{case['id']}.png"
        render(case["prompt"], seed).save(path)
        base_paths.append(path)

    lora_dir, lora_name = adapter_files(Path(args.adapter))
    if sha256_file(lora_dir / lora_name) != args.candidate_digest:
        raise SystemExit("adapter weight digest does not match --candidate-digest")
    pipe.load_lora_weights(str(lora_dir), weight_name=lora_name)
    candidate_paths: list[Path] = []
    for case in cases:
        seed = int(case.get("seed", 0)) + args.seed_offset
        path = candidate_dir / f"{case['id']}.png"
        render(case["prompt"], seed).save(path)
        candidate_paths.append(path)
    pipe.unload_lora_weights()

    clip = CLIPModel.from_pretrained(args.clip_model, torch_dtype=torch.float16).to("cuda").eval()
    processor = CLIPProcessor.from_pretrained(args.clip_model)

    def unwrap(output):
        # transformers 5.x returns a model output whose pooler_output carries
        # the projected CLIP embedding; older releases return a tensor.
        if torch.is_tensor(output):
            return output
        pooler = getattr(output, "pooler_output", None)
        if pooler is not None:
            return pooler
        raise SystemExit("CLIP output did not contain a projected embedding")

    def image_embedding(paths: list[Path]):
        tensors = [processor(images=Image.open(path).convert("RGB"), return_tensors="pt")["pixel_values"][0] for path in paths]
        batch = torch.stack(tensors).to("cuda", dtype=torch.float16)
        with torch.no_grad():
            features = unwrap(clip.get_image_features(pixel_values=batch))
        return torch.nn.functional.normalize(features, dim=-1)

    references = [Path(case["reference"]) for case in cases]
    reference_embeddings = image_embedding(references)
    base_embeddings = image_embedding(base_paths)
    candidate_embeddings = image_embedding(candidate_paths)
    text = processor(text=[concept], return_tensors="pt", padding=True, truncation=True)
    with torch.no_grad():
        text_features = unwrap(
            clip.get_text_features(
                input_ids=text["input_ids"].to("cuda"), attention_mask=text["attention_mask"].to("cuda")
            )
        )
    text_features = torch.nn.functional.normalize(text_features, dim=-1)

    def nearest(embeddings) -> list[float]:
        similarity = embeddings @ reference_embeddings.T
        return [float(value) for value in similarity.max(dim=-1).values.tolist()]

    def text_similarity(embeddings) -> list[float]:
        return [float(value) for value in (embeddings @ text_features.T).squeeze(-1).tolist()]

    base_concept = nearest(base_embeddings)
    candidate_concept = nearest(candidate_embeddings)
    base_text = text_similarity(base_embeddings)
    candidate_text = text_similarity(candidate_embeddings)

    def mean(values: list[float]) -> float:
        return sum(values) / len(values) if values else 0.0

    def diversity_of(embeddings) -> float:
        pair = embeddings @ embeddings.T
        count = len(cases)
        return 1.0 - float((pair.sum() - count) / max(1, count * (count - 1)))

    base_diversity = diversity_of(base_embeddings)
    diversity = diversity_of(candidate_embeddings)
    count = len(cases)

    results = []
    improvements = 0
    for index, case in enumerate(cases):
        delta = candidate_concept[index] - base_concept[index]
        if delta > 0:
            improvements += 1
        results.append(
            {
                "case_id": case["id"],
                "passed": delta > 0,
                "base_passed": False,
                "base_output": str(base_paths[index]),
                "candidate_output": str(candidate_paths[index]),
                "metrics": {
                    "concept_similarity": candidate_concept[index],
                    "base_concept_similarity": base_concept[index],
                    "concept_delta": delta,
                    "concept_text_similarity": candidate_text[index],
                    "base_concept_text_similarity": base_text[index],
                },
                "notes": f"prompt={case['prompt']!r} seed={case.get('seed')}",
            }
        )

    base_metrics = {
        "concept_similarity": mean(base_concept),
        "concept_text_similarity": mean(base_text),
        "diversity": base_diversity,
        "pass_rate": 0.0,
    }
    candidate_metrics = {
        "concept_similarity": mean(candidate_concept),
        "concept_text_similarity": mean(candidate_text),
        "diversity": diversity,
        "pass_rate": improvements / count,
    }
    min_delta = float(suite.get("min_delta", 0.02))
    delta = candidate_metrics["concept_similarity"] - base_metrics["concept_similarity"]
    reasons = []
    if delta < min_delta:
        reasons.append(f"concept_similarity improved by {delta:.4f}, below the required {min_delta:.4f}")
    if candidate_metrics["concept_text_similarity"] < base_metrics["concept_text_similarity"] - 0.05:
        reasons.append("concept text similarity regressed by more than 0.05")
    decision = "fail" if reasons else "pass"

    recorded_at = datetime.now(timezone.utc)
    result = {
        "schema": "model-variant-evaluation/v1",
        "job_id": args.job,
        "suite_id": suite["id"],
        "suite_revision": suite["revision"],
        "case_manifest_sha256": args.case_manifest_sha,
        "split": suite.get("split", "heldout"),
        "grader_revision": suite["grader_revision"],
        "base_digest": args.base_digest,
        "candidate_digest": args.candidate_digest,
        "base_metrics": base_metrics,
        "candidate_metrics": candidate_metrics,
        "cases": results,
        "decision": decision,
        "reasons": reasons,
        "recorded_at": recorded_at.isoformat().replace("+00:00", "Z"),
    }
    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(json.dumps(result, indent=2) + "\n", encoding="utf-8")
    print(
        json.dumps(
            {
                "status": "evaluated",
                "decision": decision,
                "base_concept_similarity": round(base_metrics["concept_similarity"], 5),
                "candidate_concept_similarity": round(candidate_metrics["concept_similarity"], 5),
                "delta": round(delta, 5),
                "pass_rate": round(candidate_metrics["pass_rate"], 4),
                "out": str(out),
            }
        )
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
