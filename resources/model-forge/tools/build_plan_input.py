#!/usr/bin/env python3
"""Build a model-forge plan input from local, real artifacts.

This is the bridge between a downloaded base model, a pinned dataset, and a
generated evaluation suite. It hashes every base file, reads the dataset
manifest, and writes the exact `plans create --input` JSON. It does not build
the plan itself; the Go CLI remains the validator and identity owner.

Usage:
    build_plan_input.py --job-id job-lora-1 --recipe-id lora-sft \
        --base-dir /path/to/model --base-rights rights.json \
        --candidate-rights rights.json --dataset dataset.json \
        --eval-suite suite.json --case-manifest-sha HEX \
        --primary-metric pass_rate --out plan-input.json
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import sys
from pathlib import Path

BASE_PATTERNS = (
    "*.safetensors",
    "*.json",
    "*.model",
    "*.txt",
    "tokenizer*",
    "vocab.json",
    "merges.txt",
)


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Build a model-forge plan input")
    parser.add_argument("--job-id", required=True)
    parser.add_argument("--experiment-id", required=True)
    parser.add_argument("--arm-id", required=True)
    parser.add_argument("--role", required=True)
    parser.add_argument("--recipe-id", required=True)
    parser.add_argument("--base-dir", required=True)
    parser.add_argument("--base-model-id", default="")
    parser.add_argument("--base-rights", required=True)
    parser.add_argument("--candidate-rights", required=True)
    parser.add_argument("--dataset", default="")
    parser.add_argument("--dataset-split", default="train")
    parser.add_argument("--eval-suite", required=True)
    parser.add_argument("--case-manifest-sha", required=True)
    parser.add_argument("--primary-metric", default="pass_rate")
    parser.add_argument("--min-delta", type=float, default=0.02)
    parser.add_argument("--min-primary", type=float, default=0.0, help="Absolute production floor for the primary metric")
    parser.add_argument("--guardrails", default="{}", help="JSON object of metric -> allowed regression")
    parser.add_argument("--guardrail-cases", default="{}", help="JSON object of absolute per-metric case budgets")
    parser.add_argument("--tolerance", type=float, default=0.0, help="Allowed non-inferiority regression (preservation recipes)")
    parser.add_argument("--require-fidelity", action="store_true", help="Preservation recipe; require an artifact parity receipt")
    parser.add_argument("--no-gpu", action="store_true", help="The recipe is CPU-only; do not claim VRAM")
    parser.add_argument("--overrides", default="{}", help="JSON recipe parameter overrides")
    parser.add_argument("--output-dir", required=True)
    parser.add_argument("--work-dir", required=True)
    parser.add_argument("--output-kind", required=True)
    parser.add_argument("--output-format", default="safetensors")
    parser.add_argument("--cpu-milli", type=int, default=2000, help="Declared CPU reservation in millicores")
    parser.add_argument("--vram-gb", type=float, default=12.0)
    parser.add_argument("--ram-gb", type=float, default=16.0)
    parser.add_argument("--disk-gb", type=float, default=12.0)
    parser.add_argument("--seed", type=int, default=42)
    parser.add_argument("--out", required=True)
    return parser.parse_args(argv)


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def pin_file(path: Path) -> dict:
    return {"path": str(path), "sha256": sha256_file(path), "bytes": path.stat().st_size}


def rights(path: Path) -> dict:
    return {
        "ref": str(path),
        "sha256": sha256_file(path),
        "license": json.loads(path.read_text(encoding="utf-8")).get("license", ""),
        "classification": json.loads(path.read_text(encoding="utf-8")).get("classification", ""),
        "uses": ["local_inference"],
    }


def collect_base_files(base_dir: Path) -> list[Path]:
    # A diffusers snapshot nests weights under unet/, vae/, text_encoder/, and
    # scheduler/ config. Pin every regular file in the snapshot so a component
    # cannot drift between plan creation and execution.
    seen: dict[Path, None] = {}
    for path in base_dir.rglob("*"):
        if path.is_file() and not path.is_symlink():
            relative = path.relative_to(base_dir)
            if any(part.startswith(".") for part in relative.parts):
                continue
            seen[path.resolve()] = None
    files = sorted(seen)
    if not any(path.suffix == ".safetensors" for path in files):
        raise SystemExit(f"base dir {base_dir} has no .safetensors weights")
    return files


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    base_dir = Path(args.base_dir).resolve()
    base_files = [pin_file(path) for path in collect_base_files(base_dir)]
    revision = hashlib.sha256(
        json.dumps(base_files, sort_keys=True, separators=(",", ":")).encode("utf-8")
    ).hexdigest()
    base_rights = rights(Path(args.base_rights).resolve())
    candidate_rights = rights(Path(args.candidate_rights).resolve())
    suite = json.loads(Path(args.eval_suite).read_text(encoding="utf-8"))
    guardrails = json.loads(args.guardrails)
    guardrail_cases = json.loads(args.guardrail_cases)
    if not isinstance(guardrails, dict):
        raise SystemExit("--guardrails must be a JSON object")
    overrides = json.loads(args.overrides)
    if not isinstance(overrides, dict):
        raise SystemExit("--overrides must be a JSON object")
    dataset = None
    if args.dataset:
        manifest = json.loads(Path(args.dataset).read_text(encoding="utf-8"))
        dataset = manifest
    plan = {
        "job_id": args.job_id,
        "experiment_id": args.experiment_id,
        "arm_id": args.arm_id,
        "role": args.role,
        "recipe_id": args.recipe_id,
        "base": {
            "model_id": args.base_model_id or base_dir.name,
            "source": "file://" + str(base_dir),
            "revision": revision,
            "format": "safetensors",
            "files": base_files,
            "rights": base_rights,
        },
        "dataset_split": args.dataset_split,
        "evaluation": {
            "suite_id": suite["id"],
            "suite_revision": suite["revision"],
            "case_manifest_sha256": args.case_manifest_sha,
            "split": suite["split"],
            "grader_revision": suite["grader_revision"],
            "primary_metric": args.primary_metric,
            "min_delta": args.min_delta,
            "min_primary": args.min_primary,
            "tolerance": args.tolerance,
            "require_fidelity": args.require_fidelity,
            "guardrails": guardrails,
            "guardrail_cases": guardrail_cases,
        },
        "output": {
            "path": str(Path(args.output_dir).resolve()),
            "format": args.output_format,
            "kind": args.output_kind,
        },
        "capacity": {
            "ram_peak_bytes": int(args.ram_gb * 1024**3),
            "cpu_milli": args.cpu_milli,
            "vram_peak_bytes": 0 if args.no_gpu else int(args.vram_gb * 1024**3),
            "gpu_required": not args.no_gpu,
            "disk_paths": [
                {
                    "path": str(Path(args.output_dir).resolve().parent),
                    "role": "candidate-output",
                    "peak_bytes": int(args.disk_gb * 1024**3),
                },
            ],
            "notes": [
                "Initial declared envelope. Replace with the measured peak from the run receipt before promotion.",
            ],
        },
        "rights": candidate_rights,
        "base_rights": base_rights,
        "seed": args.seed,
    }
    if overrides:
        plan["overrides"] = overrides
    if dataset is not None:
        plan["dataset"] = dataset
    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(json.dumps(plan, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    print(
        json.dumps(
            {
                "schema": "model-forge.plan-input-build/v1",
                "out": str(out),
                "recipe": args.recipe_id,
                "base_files": len(base_files),
                "base_revision": revision,
                "dataset": dataset["id"] if dataset else None,
                "suite": suite["id"],
                "next": f"resource-model-forge plans create --input {out} --out plan.json",
            },
            indent=2,
        )
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
