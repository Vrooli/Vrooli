#!/usr/bin/env python3
"""Verify that a GGUF export preserves its source safetensors model.

The style suite is a behavioral smoke test; it is not a fidelity test. A
different runtime can diverge on one greedy token and produce a very different
paragraph even when the weights are identical. This tool checks the artifact
itself: tensor presence, element counts, values, model config, and the chat
template.

Exact types (F32/F16) are compared directly. Quantized tensors are dequantized
with gguf's own kernels and checked with type-aware error budgets. A Q4_K_M
artifact can never be byte-identical to its source, so the receipt records the
dequantized relative L2 and cosine similarity per tensor and refuses a tensor
that exceeds the budget for its quantization family.

Usage:
    verify_gguf_export.py --source DIR --gguf FILE --out receipt.json \
        [--architecture qwen2] [--tolerance 0.001] [--allow-quantized]

Receipt schema: model-forge.gguf-export-fidelity/v1
"""

from __future__ import annotations

import argparse
import hashlib
import json
import math
import os
import sys
from pathlib import Path

os.environ.setdefault("HF_HUB_OFFLINE", "1")
os.environ.setdefault("TRANSFORMERS_OFFLINE", "1")

EXACT_TYPES = {0: "F32", 1: "F16"}

# Per-family dequantized relative-L2 budgets. These are deliberately generous
# for lossy k-quants and tight for 8-bit, so a wrong tensor layout or a dropped
# layer still fails even though the values cannot match exactly.
RELATIVE_L2_BUDGET = {
    "Q2_K": 0.30,
    "Q3_K": 0.22,
    "Q4_0": 0.16,
    "Q4_1": 0.16,
    "Q4_K": 0.12,
    "Q5_0": 0.12,
    "Q5_1": 0.12,
    "Q5_K": 0.07,
    "Q6_K": 0.04,
    "Q8_0": 0.015,
    "Q8_1": 0.015,
    "Q8_K": 0.015,
}
MIN_COSINE = 0.99


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Verify GGUF export fidelity")
    parser.add_argument("--source", required=True, help="Source safetensors model directory")
    parser.add_argument("--gguf", required=True, help="Exported GGUF file")
    parser.add_argument("--out", required=True, help="Receipt output path")
    parser.add_argument("--architecture", default="", help="Expected architecture, e.g. qwen2")
    parser.add_argument("--tolerance", type=float, default=0.001, help="Maximum absolute error for exact F16/F32 tensors")
    parser.add_argument(
        "--allow-quantized",
        action="store_true",
        help="Dequantize lossy tensors and check them against their quantization family budget",
    )
    parser.add_argument(
        "--quantized-relative-tolerance",
        type=float,
        default=0.0,
        help="Override every quantized family's relative-L2 budget",
    )
    parser.add_argument(
        "--min-cosine",
        type=float,
        default=MIN_COSINE,
        help="Minimum cosine similarity for a dequantized tensor",
    )
    parser.add_argument("--json", action="store_true", help="Print the receipt")
    return parser.parse_args(argv)


def file_sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with open(path, "rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def mapping_for(architecture: str, name: str) -> str | None:
    """Map a Hugging Face tensor name to its GGUF name.

    The mapping is intentionally explicit. Unknown names are not ignored: the
    caller reports them so an export cannot silently drop a tensor.
    """
    if architecture not in {"qwen2", "qwen2.5", "qwen3"}:
        return None
    if name == "model.embed_tokens.weight":
        return "token_embd.weight"
    if name == "model.norm.weight":
        return "output_norm.weight"
    if name == "lm_head.weight":
        return "output.weight"
    if not name.startswith("model.layers."):
        return None
    parts = name.split(".")
    if len(parts) < 4:
        return None
    try:
        layer = int(parts[2])
    except ValueError:
        return None
    suffix = ".".join(parts[3:])
    table = {
        "input_layernorm.weight": "attn_norm.weight",
        "post_attention_layernorm.weight": "ffn_norm.weight",
        "self_attn.q_proj.weight": "attn_q.weight",
        "self_attn.q_proj.bias": "attn_q.bias",
        "self_attn.k_proj.weight": "attn_k.weight",
        "self_attn.k_proj.bias": "attn_k.bias",
        "self_attn.v_proj.weight": "attn_v.weight",
        "self_attn.v_proj.bias": "attn_v.bias",
        "self_attn.o_proj.weight": "attn_output.weight",
        "mlp.gate_proj.weight": "ffn_gate.weight",
        "mlp.up_proj.weight": "ffn_up.weight",
        "mlp.down_proj.weight": "ffn_down.weight",
    }
    mapped = table.get(suffix)
    return f"blk.{layer}.{mapped}" if mapped else f"blk.{layer}.{suffix}"


def type_name(tensor) -> str:
    value = int(tensor.tensor_type)
    try:
        import gguf

        return gguf.GGMLQuantizationType(value).name
    except Exception:  # noqa: BLE001 - unknown future type
        return f"TYPE_{value}"


def load_exported(tensor, allow_quantized: bool):
    import numpy as np

    import gguf

    value = int(tensor.tensor_type)
    if value in EXACT_TYPES:
        dtype = np.float32 if value == 0 else np.float16
        return np.frombuffer(tensor.data, dtype=dtype).astype(np.float32)
    if not allow_quantized:
        raise ValueError(
            f"tensor {tensor.name} uses {type_name(tensor)}; pass --allow-quantized to dequantize it"
        )
    return np.asarray(gguf.quants.dequantize(tensor.data, tensor.tensor_type), dtype=np.float32).reshape(-1)


def as_numpy(value):
    import numpy as np

    if hasattr(value, "detach"):
        return value.detach().cpu().to("cpu").float().numpy()
    return np.asarray(value, dtype=np.float32)


def compare_arrays(source, exported, allow_quantized: bool) -> dict:
    import numpy as np

    source_array = as_numpy(source)
    source_flat = source_array.reshape(-1)
    exported_flat = exported.reshape(-1)
    if source_flat.size != exported_flat.size:
        return {
            "elements": int(source_flat.size),
            "max_abs_error": math.inf,
            "mean_abs_error": math.inf,
            "relative_l2": math.inf,
            "cosine": 0.0,
            "layout": "size-mismatch",
            "sum_squared_error": math.inf,
            "sum_squared_source": 0.0,
        }

    candidates = [("c", exported_flat)]
    # A square matrix is ambiguous under flattening; compare both layouts and
    # keep the better one. Non-square tensors are unambiguous once the
    # dequantizer restores the source shape.
    if len(source_array.shape) == 2 and tuple(int(x) for x in exported.shape) != tuple(int(x) for x in source_array.shape):
        try:
            transposed = exported.reshape(tuple(int(x) for x in source.shape)).T.reshape(-1)
            candidates.append(("transposed", transposed))
        except ValueError:
            pass

    best = None
    for label, candidate in candidates:
        diff = candidate - source_flat
        max_abs = float(np.max(np.abs(diff))) if diff.size else 0.0
        mean_abs = float(np.mean(np.abs(diff))) if diff.size else 0.0
        sum_sq_error = float(np.sum(diff * diff))
        sum_sq_source = float(np.sum(source_flat * source_flat))
        denom = float(np.linalg.norm(diff)) * float(np.linalg.norm(source_flat))
        cosine = float(np.dot(candidate, source_flat) / denom) if denom > 0 else 0.0
        relative_l2 = math.sqrt(sum_sq_error / sum_sq_source) if sum_sq_source > 0 else 0.0
        metrics = {
            "elements": int(source_flat.size),
            "max_abs_error": max_abs,
            "mean_abs_error": mean_abs,
            "relative_l2": relative_l2,
            "cosine": cosine,
            "layout": label,
            "sum_squared_error": sum_sq_error,
            "sum_squared_source": sum_sq_source,
        }
        if best is None or metrics["relative_l2"] < best["relative_l2"]:
            best = metrics
    return best or {}


def metadata_value(reader, key: str):
    field = reader.fields.get(key)
    if field is None:
        return None
    try:
        return field.contents()
    except Exception:  # noqa: BLE001 - converter-specific metadata
        return None


def chat_template_source(source: Path) -> tuple[str, str]:
    for name in ("chat_template.jinja", "chat_template.json"):
        path = source / name
        if not path.is_file():
            continue
        if name.endswith(".json"):
            payload = json.loads(path.read_text(encoding="utf-8"))
            template = payload.get("chat_template") if isinstance(payload, dict) else None
        else:
            template = path.read_text(encoding="utf-8")
        if isinstance(template, str) and template.strip():
            return template, str(path)
    config = source / "tokenizer_config.json"
    if config.is_file():
        payload = json.loads(config.read_text(encoding="utf-8"))
        template = payload.get("chat_template")
        if isinstance(template, str) and template.strip():
            return template, str(config)
    return "", ""


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    try:
        import gguf  # noqa: F401
        import torch  # noqa: F401
        from safetensors.torch import load_file  # noqa: F401
    except ImportError as exc:
        print(json.dumps({"ok": False, "reason": f"missing verification dependency: {exc}"}))
        return 2

    source = Path(args.source).resolve()
    gguf_path = Path(args.gguf).resolve()
    if not gguf_path.is_file():
        print(json.dumps({"ok": False, "reason": "candidate GGUF file is missing"}))
        return 2
    if source.is_file() and source.suffix.lower() == ".gguf":
        return verify_gguf_source(args, source, gguf_path)
    if not source.is_dir():
        print(json.dumps({"ok": False, "reason": "source must be a safetensors directory or a GGUF file"}))
        return 2
    return verify_safetensors_source(args, source, gguf_path)


def verify_safetensors_source(args: argparse.Namespace, source: Path, gguf_path: Path) -> int:
    import gguf
    from safetensors.torch import load_file

    config = json.loads((source / "config.json").read_text(encoding="utf-8"))
    architecture = (args.architecture or config.get("model_type") or "").lower()
    reader = gguf.GGUFReader(str(gguf_path))
    tensors = {tensor.name: tensor for tensor in reader.tensors}
    source_tensors = load_file(str(source / "model.safetensors"), device="cpu")

    checked = []
    missing = []
    unexpected = []
    failures = []
    matched = set()
    by_type: dict[str, dict] = {}
    dequantized = 0
    max_error = 0.0
    min_cosine = 1.0
    total_sq_error = 0.0
    total_sq_source = 0.0

    for name, tensor in sorted(source_tensors.items()):
        target = mapping_for(architecture, name)
        if target is None:
            if name == "lm_head.weight" and "output.weight" not in tensors:
                # Tied embeddings legitimately omit a separate output tensor.
                continue
            missing.append({"source": name, "reason": "no GGUF mapping for this tensor"})
            continue
        exported = tensors.get(target)
        if exported is None:
            if name == "lm_head.weight" and "output.weight" not in tensors:
                continue
            missing.append({"source": name, "target": target, "reason": "GGUF tensor is absent"})
            continue
        family = type_name(exported)
        try:
            exported_array = load_exported(exported, args.allow_quantized)
        except ValueError as exc:
            failures.append({"source": name, "target": target, "reason": str(exc)})
            continue
        metrics = compare_arrays(tensor, exported_array, args.allow_quantized)
        max_error = max(max_error, metrics["max_abs_error"])
        total_sq_error += metrics["sum_squared_error"]
        total_sq_source += metrics["sum_squared_source"]
        entry = {
            "source": name,
            "target": target,
            "gguf_type": family,
            "elements": metrics["elements"],
            "layout": metrics["layout"],
            "max_abs_error": metrics["max_abs_error"],
            "mean_abs_error": metrics["mean_abs_error"],
            "relative_l2": metrics["relative_l2"],
            "cosine": metrics["cosine"],
        }
        checked.append(entry)
        matched.add(target)
        exact = family in ("F32", "F16")
        bucket = by_type.setdefault(
            family,
            {"tensors": 0, "elements": 0, "max_relative_l2": 0.0, "min_cosine": 1.0, "quantized": not exact},
        )
        bucket["tensors"] += 1
        bucket["elements"] += metrics["elements"]
        bucket["max_relative_l2"] = max(bucket["max_relative_l2"], metrics["relative_l2"])
        if not exact:
            bucket["min_cosine"] = min(bucket["min_cosine"], metrics["cosine"])
            if metrics["cosine"] < min_cosine:
                min_cosine = metrics["cosine"]
        if exact:
            dequantized += 0
            if metrics["max_abs_error"] > args.tolerance:
                failures.append(
                    {**entry, "reason": f"exact tensor error {metrics['max_abs_error']:.8g} exceeds {args.tolerance:g}"}
                )
            continue
        dequantized += 1
        budget = args.quantized_relative_tolerance or RELATIVE_L2_BUDGET.get(family)
        if budget is None:
            failures.append({**entry, "reason": f"no relative-L2 budget is defined for {family}"})
            continue
        if metrics["relative_l2"] > budget:
            failures.append(
                {**entry, "reason": f"{family} relative L2 {metrics['relative_l2']:.6g} exceeds budget {budget:g}"}
            )
        if metrics["cosine"] < args.min_cosine:
            failures.append(
                {**entry, "reason": f"{family} cosine {metrics['cosine']:.6g} is below {args.min_cosine:g}"}
            )

    for name in sorted(tensors):
        if name not in matched:
            unexpected.append(name)

    source_template, template_path = chat_template_source(source)
    gguf_template = metadata_value(reader, "tokenizer.chat_template") or ""
    template_ok = bool(source_template) and source_template == gguf_template
    template_sha = hashlib.sha256(gguf_template.encode("utf-8")).hexdigest() if gguf_template else ""
    config_ok = True
    config_checks = {}
    for key, field, expected in (
        ("block_count", "block_count", config.get("num_hidden_layers")),
        ("embedding_length", "embedding_length", config.get("hidden_size")),
        ("feed_forward_length", "feed_forward_length", config.get("intermediate_size")),
        ("attention.head_count", "attention.head_count", config.get("num_attention_heads")),
    ):
        actual = metadata_value(reader, f"{architecture}.{key}")
        if actual is None or expected is None:
            continue
        try:
            same = int(actual) == int(expected)
        except (TypeError, ValueError):
            same = actual == expected
        config_checks[key] = {"expected": expected, "actual": actual, "ok": same}
        config_ok = config_ok and same

    global_relative_l2 = math.sqrt(total_sq_error / total_sq_source) if total_sq_source > 0 else 0.0
    quantized = dequantized > 0
    if quantized and not args.allow_quantized:
        failures.append({"reason": "quantized tensors were present but --allow-quantized was not set"})
    ok = (
        not missing
        and not failures
        and not unexpected
        and template_ok
        and config_ok
        and bool(checked)
        and (not quantized or args.allow_quantized)
    )
    receipt = {
        "schema": "model-forge.gguf-export-fidelity/v1",
        "ok": ok,
        "source": str(source),
        "source_sha256": file_sha256(source / "model.safetensors"),
        "gguf": str(gguf_path),
        "gguf_sha256": file_sha256(gguf_path),
        "architecture": architecture,
        "quantized": quantized,
        "dequantized_tensor_count": dequantized,
        "exact_tolerance": args.tolerance,
        "quantized_relative_tolerance": args.quantized_relative_tolerance or None,
        "min_cosine_threshold": args.min_cosine,
        "tensor_count_checked": len(checked),
        "max_abs_error": max_error,
        "min_cosine": min_cosine if checked else 0.0,
        "global_relative_l2": global_relative_l2,
        "tensors_by_type": by_type,
        "template": {
            "ok": template_ok,
            "source": template_path,
            "sha256": template_sha,
        },
        "config": config_checks,
        "missing": missing,
        "unexpected": unexpected,
        "failures": failures,
    }
    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(json.dumps(receipt, indent=2) + "\n", encoding="utf-8")
    if args.json:
        print(json.dumps(receipt, indent=2))
    else:
        print(
            json.dumps(
                {
                    "ok": ok,
                    "checked": len(checked),
                    "quantized": quantized,
                    "dequantized": dequantized,
                    "max_abs_error": max_error,
                    "global_relative_l2": global_relative_l2,
                    "receipt": str(out),
                }
            )
        )
    return 0 if ok else 1


def verify_gguf_source(args: argparse.Namespace, source_path: Path, gguf_path: Path) -> int:
    """Compare a quantized GGUF to its immediate GGUF source.

    This is the correct quantize-step check: both sides are GGUF, so tensor
    names are already aligned and no Hugging Face mapping is involved. The
    source may itself be quantized; it is dequantized as the baseline.
    """
    import gguf

    source_reader = gguf.GGUFReader(str(source_path))
    candidate_reader = gguf.GGUFReader(str(gguf_path))
    source_tensors = {tensor.name: tensor for tensor in source_reader.tensors}
    candidate_tensors = {tensor.name: tensor for tensor in candidate_reader.tensors}

    checked = []
    missing = []
    unexpected = []
    failures = []
    by_type: dict[str, dict] = {}
    dequantized = 0
    max_error = 0.0
    min_cosine = 1.0
    total_sq_error = 0.0
    total_sq_source = 0.0

    for name in sorted(source_tensors):
        source_tensor = source_tensors[name]
        candidate_tensor = candidate_tensors.get(name)
        if candidate_tensor is None:
            missing.append({"source": name, "target": name, "reason": "candidate GGUF tensor is absent"})
            continue
        family = type_name(candidate_tensor)
        try:
            source_array = load_exported(source_tensor, True)
            candidate_array = load_exported(candidate_tensor, args.allow_quantized)
        except ValueError as exc:
            failures.append({"source": name, "target": name, "reason": str(exc)})
            continue
        metrics = compare_arrays(source_array, candidate_array, args.allow_quantized)
        max_error = max(max_error, metrics["max_abs_error"])
        total_sq_error += metrics["sum_squared_error"]
        total_sq_source += metrics["sum_squared_source"]
        exact = family in ("F32", "F16")
        if not exact:
            min_cosine = min(min_cosine, metrics["cosine"])
        entry = {
            "source": name,
            "target": name,
            "source_type": type_name(source_tensor),
            "gguf_type": family,
            "elements": metrics["elements"],
            "layout": metrics["layout"],
            "max_abs_error": metrics["max_abs_error"],
            "mean_abs_error": metrics["mean_abs_error"],
            "relative_l2": metrics["relative_l2"],
            "cosine": metrics["cosine"],
        }
        checked.append(entry)
        bucket = by_type.setdefault(
            family,
            {"tensors": 0, "elements": 0, "max_relative_l2": 0.0, "min_cosine": 1.0, "quantized": not exact},
        )
        bucket["tensors"] += 1
        bucket["elements"] += metrics["elements"]
        bucket["max_relative_l2"] = max(bucket["max_relative_l2"], metrics["relative_l2"])
        if not exact:
            bucket["min_cosine"] = min(bucket["min_cosine"], metrics["cosine"])
        if exact:
            if metrics["max_abs_error"] > args.tolerance:
                failures.append(
                    {**entry, "reason": f"exact tensor error {metrics['max_abs_error']:.8g} exceeds {args.tolerance:g}"}
                )
            continue
        dequantized += 1
        budget = args.quantized_relative_tolerance or RELATIVE_L2_BUDGET.get(family)
        if budget is None:
            failures.append({**entry, "reason": f"no relative-L2 budget is defined for {family}"})
            continue
        if metrics["relative_l2"] > budget:
            failures.append(
                {**entry, "reason": f"{family} relative L2 {metrics['relative_l2']:.6g} exceeds budget {budget:g}"}
            )
        if metrics["cosine"] < args.min_cosine:
            failures.append(
                {**entry, "reason": f"{family} cosine {metrics['cosine']:.6g} is below {args.min_cosine:g}"}
            )

    for name in sorted(candidate_tensors):
        if name not in source_tensors:
            unexpected.append(name)

    source_template = metadata_value(source_reader, "tokenizer.chat_template") or ""
    gguf_template = metadata_value(candidate_reader, "tokenizer.chat_template") or ""
    template_ok = bool(source_template) and source_template == gguf_template
    template_sha = hashlib.sha256(gguf_template.encode("utf-8")).hexdigest() if gguf_template else ""

    architecture = source_reader.get_field("general.architecture")
    if architecture is not None:
        try:
            architecture = architecture.contents()
        except Exception:  # noqa: BLE001
            architecture = ""
    architecture = str(architecture or "").lower()
    config_checks = {}
    config_ok = True
    for key in ("block_count", "embedding_length", "feed_forward_length", "attention.head_count"):
        expected = metadata_value(source_reader, f"{architecture}.{key}")
        actual = metadata_value(candidate_reader, f"{architecture}.{key}")
        if expected is None or actual is None:
            continue
        try:
            same = int(expected) == int(actual)
        except (TypeError, ValueError):
            same = expected == actual
        config_checks[key] = {"expected": expected, "actual": actual, "ok": same}
        config_ok = config_ok and same

    global_relative_l2 = math.sqrt(total_sq_error / total_sq_source) if total_sq_source > 0 else 0.0
    quantized = dequantized > 0
    if quantized and not args.allow_quantized:
        failures.append({"reason": "quantized tensors were present but --allow-quantized was not set"})
    ok = (
        not missing
        and not failures
        and not unexpected
        and template_ok
        and config_ok
        and bool(checked)
        and (not quantized or args.allow_quantized)
    )
    receipt = {
        "schema": "model-forge.gguf-export-fidelity/v1",
        "ok": ok,
        "source": str(source_path),
        "source_format": "gguf",
        "source_sha256": file_sha256(source_path),
        "gguf": str(gguf_path),
        "gguf_sha256": file_sha256(gguf_path),
        "architecture": architecture,
        "quantized": quantized,
        "dequantized_tensor_count": dequantized,
        "exact_tolerance": args.tolerance,
        "quantized_relative_tolerance": args.quantized_relative_tolerance or None,
        "min_cosine_threshold": args.min_cosine,
        "tensor_count_checked": len(checked),
        "max_abs_error": max_error,
        "min_cosine": min_cosine if checked else 0.0,
        "global_relative_l2": global_relative_l2,
        "tensors_by_type": by_type,
        "template": {"ok": template_ok, "source": str(source_path), "sha256": template_sha},
        "config": config_checks,
        "missing": missing,
        "unexpected": unexpected,
        "failures": failures,
    }
    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(json.dumps(receipt, indent=2) + "\n", encoding="utf-8")
    if args.json:
        print(json.dumps(receipt, indent=2))
    else:
        print(json.dumps({"ok": ok, "checked": len(checked), "quantized": quantized, "global_relative_l2": global_relative_l2, "receipt": str(out)}))
    return 0 if ok else 1


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
