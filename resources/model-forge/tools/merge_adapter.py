#!/usr/bin/env python3
"""Reference merge/export adapter for the model-forge merge-export engine.

It merges a PEFT adapter into its base and can hand the merged weights to a
pinned GGUF converter and the managed llama-quantize tool. It never downloads
weights and writes a receipt beside the output.

The control plane invokes it through MODEL_FORGE_MERGE_TOOL. A production owner
should pin this file, its Python dependencies, the converter revision, and the
llama-quantize build receipt.
"""

from __future__ import annotations

import argparse
import json
import os
import platform
import subprocess
import sys
import time
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

os.environ.setdefault("HF_HUB_OFFLINE", "1")
os.environ.setdefault("TRANSFORMERS_OFFLINE", "1")


class ExportError(RuntimeError):
    """A user-facing export contract failure."""


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Reference merge/export adapter")
    parser.add_argument("--base", required=True, help="Comma-separated base model files or a local directory")
    parser.add_argument("--output", required=True)
    parser.add_argument("--format", required=True, choices=["safetensors", "gguf"])
    parser.add_argument("--kind", required=True)
    parser.add_argument("--adapter", default="", help="Comma-separated adapter directory or files")
    parser.add_argument("--quantization", default="", help="Q4_K_M, Q5_K_M, Q6_K, Q8_0, F16")
    parser.add_argument("--overwrite", action="store_true")
    return parser.parse_args(argv)


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    output = Path(args.output)
    if output.exists() and not args.overwrite:
        if output.is_file():
            raise ExportError(f"output file already exists: {output}; pass --overwrite to replace it")
        if any(output.iterdir()):
            raise ExportError(f"output is not empty: {output}; pass --overwrite to replace it")
    output.parent.mkdir(parents=True, exist_ok=True)
    started = time.time()
    base = args.base.split(",")[0].strip()
    if not base:
        raise ExportError("--base requires one path")

    try:
        import torch
        import transformers
        from peft import PeftModel
    except Exception as exc:  # noqa: BLE001
        raise ExportError("reference merge tool requires torch, transformers, and peft") from exc

    source = base if Path(base).exists() else base
    dtype = torch.bfloat16 if torch.cuda.is_available() and torch.cuda.is_bf16_supported() else torch.float16
    model = transformers.AutoModelForCausalLM.from_pretrained(
        source, local_files_only=True, trust_remote_code=False, torch_dtype=dtype,
        device_map="auto" if torch.cuda.is_available() else None,
    )
    tokenizer = transformers.AutoTokenizer.from_pretrained(source, local_files_only=True, trust_remote_code=False)
    adapter = args.adapter.split(",")[0].strip() if args.adapter else ""
    merged = False
    if adapter:
        if not Path(adapter).exists():
            raise ExportError(f"adapter path does not exist: {adapter}")
        model = PeftModel.from_pretrained(model, adapter, local_files_only=True)
        model = model.merge_and_unload()
        merged = True

    merged_dir = output
    if args.format == "gguf":
        merged_dir = output.with_name(output.name + ".merged")
    if merged_dir.exists() and not args.overwrite:
        if merged_dir.is_file():
            raise ExportError(f"merged output is a file: {merged_dir}")
        if any(merged_dir.iterdir()):
            raise ExportError(f"merged output is not empty: {merged_dir}")
    merged_dir.mkdir(parents=True, exist_ok=True)
    model.save_pretrained(merged_dir)
    tokenizer.save_pretrained(merged_dir)

    final_output = str(merged_dir)
    converter_receipt: dict[str, Any] = {}
    quantizer_receipt: dict[str, Any] = {}
    if args.format == "gguf":
        converter = os.environ.get("MODEL_FORGE_GGUF_CONVERTER", "").strip()
        if not converter:
            raise ExportError("gguf export requires MODEL_FORGE_GGUF_CONVERTER to point at the pinned llama.cpp converter")
        quantization = (args.quantization or "F16").upper()
        if quantization == "F16":
            converter_receipt = run_converter(converter, merged_dir, output)
            final_output = str(output)
        else:
            f16_path = Path(str(output) + ".f16.gguf")
            converter_receipt = run_converter(converter, merged_dir, f16_path)
            final_output = str(f16_path)
            quantizer = os.environ.get("MODEL_FORGE_LLAMA_QUANTIZE", "").strip()
            if not quantizer:
                raise ExportError("quantized gguf export requires MODEL_FORGE_LLAMA_QUANTIZE")
            quantized_path = Path(str(output))
            command = [quantizer, str(f16_path), str(quantized_path), quantization]
            run_checked(command, "llama-quantize")
            quantizer_receipt = {"quantizer": quantizer, "sha256": file_sha256(quantizer), "argv": command, "output": str(quantized_path)}
            final_output = str(quantized_path)

    receipt = {
        "schema": "model-forge.merge-export-receipt/v1",
        "created_at": datetime.now(timezone.utc).isoformat(),
        "kind": args.kind,
        "format": args.format,
        "base": {"source": source, "files": args.base.split(",")},
        "adapter": {"files": args.adapter.split(","), "merged": merged} if args.adapter else None,
        "quantization": args.quantization or "F16",
        "output": final_output,
        "intermediate_merged": str(merged_dir) if args.format == "gguf" else None,
        "converter": converter_receipt,
        "quantizer": quantizer_receipt,
        "environment": {
            "python": platform.python_version(),
            "torch": getattr(torch, "__version__", "unknown"),
            "transformers": getattr(transformers, "__version__", "unknown"),
            "peft": _package_version("peft"),
        },
        "elapsed_seconds": round(time.time() - started, 3),
    }
    receipt_path = output.with_suffix(".receipt.json")
    receipt_path.write_text(json.dumps(receipt, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({"status": "exported", "output": final_output, "receipt": str(receipt_path)}))
    return 0


def run_converter(converter: str, merged_dir: Path, output: Path) -> dict[str, Any]:
    command = [sys.executable, converter, str(merged_dir), "--outfile", str(output), "--outtype", "f16"]
    run_checked(command, "gguf-converter")
    return {"converter": converter, "sha256": file_sha256(converter), "argv": command, "output": str(output)}


def file_sha256(path: str) -> str:
    import hashlib

    digest = hashlib.sha256()
    with open(path, "rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def run_checked(command: list[str], label: str) -> None:
    result = subprocess.run(command, capture_output=True, text=True)
    if result.returncode != 0:
        raise ExportError(f"{label} failed ({result.returncode}): {result.stderr.strip()}")


def _package_version(name: str) -> str:
    try:
        from importlib.metadata import version

        return version(name)
    except Exception:
        return "unknown"


if __name__ == "__main__":
    try:
        raise SystemExit(main(sys.argv[1:]))
    except ExportError as exc:
        print(f"merge_adapter: {exc}", file=sys.stderr)
        raise SystemExit(2)
