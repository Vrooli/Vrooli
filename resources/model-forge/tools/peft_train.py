#!/usr/bin/env python3
"""Reference PEFT/QLoRA trainer for the model-forge peft-sft engine.

This script is an *adapter*, not a dependency of the control plane. It is
deliberately small, offline-first, and reproducible: it never downloads weights,
records the exact dataset identity it was given, and writes a training receipt
next to the adapter.

The control plane invokes it through MODEL_FORGE_PEFT_TRAINER. A production
owner should pin this file, its Python dependencies, and the base/dataset
artifacts, then measure the result before promoting it.

Required packages: torch, transformers, peft, bitsandbytes (QLoRA only).
"""

from __future__ import annotations

import argparse
import inspect
import json
import math
import os
import platform
import random
import sys
import time
from dataclasses import dataclass
from datetime import datetime, timezone
from pathlib import Path
from typing import Any, Iterable

# The governed install owns acquisition. Training must not silently reach the
# network for a missing file or an unpinned base revision.
os.environ.setdefault("HF_HUB_OFFLINE", "1")
os.environ.setdefault("TRANSFORMERS_OFFLINE", "1")
os.environ.setdefault("TOKENIZERS_PARALLELISM", "false")
# Reduce fragmentation on consumer cards that also host a desktop session.
os.environ.setdefault("PYTORCH_CUDA_ALLOC_CONF", "expandable_segments:True")


class TrainingError(RuntimeError):
    """A user-facing training contract failure."""


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Reference PEFT/QLoRA trainer")
    parser.add_argument("--base", required=True, help="Comma-separated base model files or a local directory")
    parser.add_argument("--dataset", required=True, help="Comma-separated JSONL/JSON training files")
    parser.add_argument("--dataset-id", required=True)
    parser.add_argument("--dataset-revision", required=True)
    parser.add_argument("--dataset-split", default="train")
    parser.add_argument("--output", required=True, help="Adapter output directory")
    parser.add_argument("--recipe", required=True, choices=["lora_sft", "qlora_sft", "distill"])
    parser.add_argument("--rank", type=int, default=16)
    parser.add_argument("--alpha", type=int, default=32)
    parser.add_argument("--dropout", type=float, default=0.05)
    parser.add_argument("--epochs", type=float, default=2.0)
    parser.add_argument("--learning-rate", type=float, default=2e-4)
    parser.add_argument("--batch-size", type=int, default=4)
    parser.add_argument("--gradient-accumulation", type=int, default=4)
    parser.add_argument("--max-seq-len", type=int, default=2048)
    parser.add_argument("--target-modules", required=True)
    parser.add_argument("--seed", type=int, default=42)
    parser.add_argument("--quantization-bits", type=int, choices=[0, 4, 8], default=0)
    parser.add_argument("--teacher", default="", help="Teacher artifact path (distillation provenance only)")
    parser.add_argument("--resume-from", default="", help="Checkpoint directory from an interrupted attempt")
    parser.add_argument("--overwrite", action="store_true")
    parser.add_argument("--max-steps", type=int, default=-1, help="Stop after this many optimizer steps (-1 = use epochs)")
    parser.add_argument("--gradient-checkpointing", action=argparse.BooleanOptionalAction, default=True,
                        help="Trade compute for memory. Disable when the batch fits without it.")
    parser.add_argument("--attn-implementation", choices=["auto", "sdpa", "flash_attention_2", "eager"], default="auto",
                        help="Attention backend. sdpa is usually the fastest available default.")
    parser.add_argument("--tf32", action=argparse.BooleanOptionalAction, default=True,
                        help="Allow TF32 matmuls on Ampere or newer")
    parser.add_argument("--dataloader-workers", type=int, default=0)
    parser.add_argument("--dataloader-pin-memory", action=argparse.BooleanOptionalAction, default=True)
    parser.add_argument("--optim", choices=["adamw_torch", "paged_adamw_8bit", "adamw_8bit"], default="adamw_torch")
    parser.add_argument("--lr-scheduler-type", default="linear")
    parser.add_argument("--warmup-ratio", type=float, default=0.0)
    parser.add_argument("--torch-compile", action=argparse.BooleanOptionalAction, default=False)
    parser.add_argument("--completion-only", action=argparse.BooleanOptionalAction, default=False,
                        help="Mask prompt tokens from the loss; train on the assistant completion only")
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


def read_rows(paths: Iterable[str]) -> list[dict[str, Any]]:
    rows: list[dict[str, Any]] = []
    for raw in paths:
        path = Path(raw.strip())
        if not path.is_file():
            raise TrainingError(f"training file does not exist: {path}")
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
        raise TrainingError("training files produced zero rows")
    return rows


def render_row(row: dict[str, Any], tokenizer: Any) -> str:
    if not isinstance(row, dict):
        raise TrainingError("each training row must be a JSON object")
    if "text" in row and isinstance(row["text"], str) and row["text"].strip():
        return row["text"]
    if "prompt" in row and "response" in row:
        return f"{row['prompt']}\n{row['response']}"
    messages = row.get("messages")
    if isinstance(messages, list) and messages:
        if getattr(tokenizer, "chat_template", None):
            kwargs: dict[str, Any] = {}
            tools = row.get("tools")
            if isinstance(tools, list) and tools:
                kwargs["tools"] = tools
            return tokenizer.apply_chat_template(
                messages, tokenize=False, add_generation_prompt=False, **kwargs
            )
        parts = []
        for message in messages:
            if not isinstance(message, dict):
                raise TrainingError("messages entries must be objects")
            role = str(message.get("role", "user"))
            content = str(message.get("content", ""))
            parts.append(f"<|{role}|>\n{content}")
        return "\n".join(parts)
    raise TrainingError("row must carry text, prompt+response, or messages")


@dataclass
class EncodedRow:
    input_ids: list[int]
    attention_mask: list[int]
    labels: list[int] | None = None


class TokenizedRows:
    def __init__(self, rows: list[dict[str, Any]], tokenizer: Any, max_seq_len: int, completion_only: bool = False):
        self.items: list[EncodedRow] = []
        self.token_count = 0
        self.tool_rows = 0
        for index, row in enumerate(rows):
            if isinstance(row.get("tools"), list) and row["tools"]:
                self.tool_rows += 1
            text = render_row(row, tokenizer)
            encoded = tokenizer(text, truncation=True, max_length=max_seq_len, padding=False, add_special_tokens=True)
            input_ids = list(encoded["input_ids"])
            attention = list(encoded["attention_mask"])
            if not input_ids:
                raise TrainingError(f"row {index} tokenized to zero tokens")
            labels = None
            if completion_only:
                labels = assistant_labels(input_ids, tokenizer)
            self.items.append(EncodedRow(input_ids=input_ids, attention_mask=attention, labels=labels))
            self.token_count += len(input_ids)

    def __len__(self) -> int:
        return len(self.items)

    def __getitem__(self, index: int) -> dict[str, list[int]]:
        item = self.items[index]
        result = {"input_ids": item.input_ids, "attention_mask": item.attention_mask}
        if item.labels is not None:
            result["labels"] = item.labels
        return result


# Assistant role markers for the chat templates this repository trains against.
# Keeping them as data makes the mask a property of the template, not of one
# model family. The tuple is (start marker, end marker).
ASSISTANT_MARKERS: tuple[tuple[str, str], ...] = (
    ("<|start_of_role|>assistant<|end_of_role|>", "<|end_of_text|>"),  # Granite 4.x
    ("<|im_start|>assistant\n", "<|im_end|>"),                         # ChatML
    ("<|start_header_id|>assistant<|end_header_id|>\n\n", "<|eot_id|>"),  # Llama 3.x
)


def assistant_labels(input_ids: list[int], tokenizer: Any) -> list[int]:
    """Label only assistant spans, including tool-call XML inside them.

    Prompt, system and tool-response tokens are masked. Training every token
    would let a long harness prompt dominate the gradient; training only the
    last assistant turn would throw away earlier tool-call decisions in a
    multi-turn trajectory. Labeling every assistant span preserves all of them.
    """
    labels = [-100] * len(input_ids)
    matched = False
    for start_text, end_text in ASSISTANT_MARKERS:
        start_ids = tokenizer.encode(start_text, add_special_tokens=False)
        end_ids = tokenizer.encode(end_text, add_special_tokens=False)
        if not start_ids:
            continue
        cursor = 0
        while True:
            start = find_subsequence(input_ids, start_ids, cursor)
            if start < 0:
                break
            content_start = start + len(start_ids)
            end = find_subsequence(input_ids, end_ids, content_start) if end_ids else -1
            if end < 0:
                end = len(input_ids)
            for position in range(content_start, end):
                labels[position] = input_ids[position]
            matched = True
            cursor = max(end + len(end_ids), content_start)
    if not matched:
        # An unknown template: fall back to the historical behavior, which
        # labels from the final assistant marker to the end. Returning an
        # all-masked row would silently train on nothing.
        start = completion_start(input_ids, tokenizer)
        if start <= 0:
            return list(input_ids)
        return [-100] * start + input_ids[start:]
    return labels


def find_subsequence(haystack: list[int], needle: list[int], start: int = 0) -> int:
    if not needle:
        return -1
    size = len(needle)
    for index in range(max(0, start), len(haystack) - size + 1):
        if haystack[index : index + size] == needle:
            return index
    return -1


def completion_start(input_ids: list[int], tokenizer: Any) -> int:
    """Return the token index where the final assistant completion starts.

    This is the fallback for a template whose assistant marker is not one of
    ASSISTANT_MARKERS. It keeps older models trainable without weakening the
    Granite/ChatML/Llama paths.
    """
    for marker in ("<|im_start|>assistant\n", "<|im_start|>assistant"):
        marker_ids = tokenizer.encode(marker, add_special_tokens=False)
        if not marker_ids:
            continue
        size = len(marker_ids)
        for index in range(len(input_ids) - size, -1, -1):
            if input_ids[index : index + size] == marker_ids:
                return index + size
    return 0


def make_completion_collator(torch: Any, pad_token_id: int):
    def collate(features: list[dict[str, list[int]]]) -> dict[str, Any]:
        width = max(len(feature["input_ids"]) for feature in features)
        input_ids, attention, labels = [], [], []
        for feature in features:
            pad = width - len(feature["input_ids"])
            input_ids.append(feature["input_ids"] + [pad_token_id] * pad)
            attention.append(feature["attention_mask"] + [0] * pad)
            labels.append(feature["labels"] + [-100] * pad)
        return {
            "input_ids": torch.tensor(input_ids, dtype=torch.long),
            "attention_mask": torch.tensor(attention, dtype=torch.long),
            "labels": torch.tensor(labels, dtype=torch.long),
        }
    return collate


def detect_dtype(torch: Any) -> Any:
    if torch.cuda.is_available() and torch.cuda.is_bf16_supported():
        return torch.bfloat16
    if torch.cuda.is_available():
        return torch.float16
    return torch.float32


def load_model(args: argparse.Namespace, torch: Any, transformers: Any):
    base = args.base.split(",")[0].strip()
    if not base:
        raise TrainingError("--base requires at least one path")
    base_path = Path(base)
    source = str(base_path) if base_path.exists() else base
    dtype = detect_dtype(torch)
    kwargs: dict[str, Any] = {
        "local_files_only": True,
        "trust_remote_code": False,
    }
    if args.attn_implementation != "auto":
        kwargs["attn_implementation"] = args.attn_implementation
    if args.quantization_bits in (4, 8):
        kwargs["quantization_config"] = transformers.BitsAndBytesConfig(
            load_in_4bit=args.quantization_bits == 4,
            load_in_8bit=args.quantization_bits == 8,
            bnb_4bit_quant_type="nf4",
            bnb_4bit_compute_dtype=dtype,
            bnb_4bit_use_double_quant=True,
        )
        kwargs["device_map"] = "auto"
    else:
        kwargs["torch_dtype"] = dtype
        kwargs["device_map"] = "auto" if torch.cuda.is_available() else None
    model = transformers.AutoModelForCausalLM.from_pretrained(source, **kwargs)
    tokenizer = transformers.AutoTokenizer.from_pretrained(source, local_files_only=True, trust_remote_code=False)
    if tokenizer.pad_token is None:
        tokenizer.pad_token = tokenizer.eos_token
    if args.quantization_bits in (4, 8):
        from peft import prepare_model_for_kbit_training

        model = prepare_model_for_kbit_training(model)
    if hasattr(model, "gradient_checkpointing_enable"):
        if args.gradient_checkpointing:
            model.gradient_checkpointing_enable()
        elif hasattr(model, "gradient_checkpointing_disable"):
            model.gradient_checkpointing_disable()
    return source, model, tokenizer


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    if args.recipe == "qlora_sft" and args.quantization_bits not in (4, 8):
        raise TrainingError("qlora_sft requires --quantization-bits 4 or 8")
    if args.recipe == "distill" and not args.teacher.strip():
        raise TrainingError("distill requires --teacher so the student lineage is explicit")
    if args.rank <= 0 or args.rank > 256:
        raise TrainingError("--rank must be in 1..256")
    if args.max_seq_len <= 0:
        raise TrainingError("--max-seq-len must be positive")

    output = Path(args.output)
    resume_from = args.resume_from.strip()
    if resume_from and not Path(resume_from).is_dir():
        raise TrainingError(f"--resume-from is not a directory: {resume_from}")
    if output.exists() and not args.overwrite and not resume_from:
        if output.is_file():
            raise TrainingError(f"output file already exists: {output}; pass --overwrite to replace it")
        if any(output.iterdir()):
            raise TrainingError(f"output directory is not empty: {output}; pass --overwrite to replace it")
    output.mkdir(parents=True, exist_ok=True)

    try:
        import torch
        import transformers
        from peft import LoraConfig, get_peft_model
    except Exception as exc:  # noqa: BLE001 - the actionable message is the contract
        raise TrainingError(
            "reference trainer requires torch, transformers, and peft; "
            "install them in the pinned engine environment before running"
        ) from exc

    if torch.cuda.is_available():
        torch.backends.cuda.matmul.allow_tf32 = args.tf32
        torch.backends.cudnn.allow_tf32 = args.tf32
        if args.tf32:
            torch.set_float32_matmul_precision("high")
    set_seed(args.seed)
    rows = read_rows(args.dataset.split(","))
    source, model, tokenizer = load_model(args, torch, transformers)
    dataset = TokenizedRows(rows, tokenizer, args.max_seq_len, completion_only=args.completion_only)
    if torch.cuda.is_available():
        torch.cuda.reset_peak_memory_stats()

    target_modules = [item.strip() for item in args.target_modules.split(",") if item.strip()]
    if not target_modules:
        raise TrainingError("--target-modules must name at least one module")
    lora = LoraConfig(
        r=args.rank,
        lora_alpha=args.alpha,
        lora_dropout=args.dropout,
        target_modules=target_modules,
        bias="none",
        task_type="CAUSAL_LM",
    )
    model = get_peft_model(model, lora)
    model.print_trainable_parameters()
    trainable_parameters = sum(parameter.numel() for parameter in model.parameters() if parameter.requires_grad)
    total_parameters = sum(parameter.numel() for parameter in model.parameters())

    # Transformers 5.x replaced warmup_ratio with warmup_steps. Build the
    # kwargs against the installed signature instead of pinning one version's
    # vocabulary; an operator can still use the same plan on either major.
    training_kwargs: dict[str, Any] = {
        "output_dir": str(output / ".checkpoints"),
        "per_device_train_batch_size": args.batch_size,
        "gradient_accumulation_steps": args.gradient_accumulation,
        "learning_rate": args.learning_rate,
        "num_train_epochs": args.epochs,
        "max_steps": args.max_steps,
        "logging_steps": 10,
        "save_strategy": "epoch",
        "save_total_limit": 2,
        "bf16": torch.cuda.is_available() and torch.cuda.is_bf16_supported(),
        "fp16": torch.cuda.is_available() and not torch.cuda.is_bf16_supported(),
        "seed": args.seed,
        "report_to": [],
        "remove_unused_columns": False,
        "dataloader_num_workers": args.dataloader_workers,
        "dataloader_pin_memory": args.dataloader_pin_memory,
        "optim": args.optim,
        "lr_scheduler_type": args.lr_scheduler_type,
        "torch_compile": args.torch_compile,
    }
    parameters = inspect.signature(transformers.TrainingArguments.__init__).parameters
    if args.warmup_ratio > 0:
        if "warmup_ratio" in parameters:
            training_kwargs["warmup_ratio"] = args.warmup_ratio
        else:
            steps_per_epoch = math.ceil(len(dataset) / max(1, args.batch_size * args.gradient_accumulation))
            total_steps = args.max_steps if args.max_steps > 0 else math.ceil(steps_per_epoch * args.epochs)
            training_kwargs["warmup_steps"] = max(1, int(total_steps * args.warmup_ratio))
    training_kwargs = {key: value for key, value in training_kwargs.items() if key in parameters}
    training_args = transformers.TrainingArguments(**training_kwargs)
    if args.completion_only:
        collator = make_completion_collator(torch, tokenizer.pad_token_id)
    else:
        collator = transformers.DataCollatorForLanguageModeling(tokenizer=tokenizer, mlm=False)
    trainer = transformers.Trainer(model=model, args=training_args, train_dataset=dataset, data_collator=collator)
    started = time.time()
    train_result = trainer.train(resume_from_checkpoint=resume_from or None)
    model.save_pretrained(output)
    tokenizer.save_pretrained(output)
    elapsed = time.time() - started
    resources = {}
    if torch.cuda.is_available():
        resources = {
            "device": torch.cuda.get_device_name(0),
            "peak_vram_allocated_bytes": torch.cuda.max_memory_allocated(),
            "peak_vram_reserved_bytes": torch.cuda.max_memory_reserved(),
        }

    receipt = {
        "schema": "model-forge.peft-training-receipt/v1",
        "created_at": datetime.now(timezone.utc).isoformat(),
        "recipe": args.recipe,
        "base": {"source": source, "files": args.base.split(",")},
        "dataset": {
            "id": args.dataset_id,
            "revision": args.dataset_revision,
            "split": args.dataset_split,
            "files": args.dataset.split(","),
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
            "target_modules": target_modules,
            "quantization_bits": args.quantization_bits,
            "seed": args.seed,
        },
        "teacher": args.teacher or None,
        "resume_from": resume_from or None,
        "data": {"rows": len(dataset), "tokens": dataset.token_count, "tool_rows": dataset.tool_rows},
        "parameters_total": total_parameters,
        "parameters_trainable": trainable_parameters,
        "resources": resources,
        "throughput": {
            "rows_per_second": round(len(dataset) / elapsed, 3) if elapsed > 0 else None,
            "tokens_per_second": round(dataset.token_count / elapsed, 3) if elapsed > 0 else None,
        },
        "train_metrics": train_result.metrics if train_result is not None else {},
        "performance": {
            "max_steps": args.max_steps,
            "gradient_checkpointing": args.gradient_checkpointing,
            "attn_implementation": args.attn_implementation,
            "tf32": args.tf32,
            "optim": args.optim,
            "lr_scheduler_type": args.lr_scheduler_type,
            "warmup_ratio": args.warmup_ratio,
            "dataloader_workers": args.dataloader_workers,
            "torch_compile": args.torch_compile,
            "completion_only": args.completion_only,
            "per_device_batch_size": args.batch_size,
            "gradient_accumulation": args.gradient_accumulation,
        },
        "environment": {
            "python": platform.python_version(),
            "torch": getattr(torch, "__version__", "unknown"),
            "transformers": getattr(transformers, "__version__", "unknown"),
            "peft": _package_version("peft"),
            "cuda": getattr(getattr(torch, "version", None), "cuda", None),
        },
        "elapsed_seconds": round(elapsed, 3),
        "output": str(output),
    }
    (output / "training_receipt.json").write_text(json.dumps(receipt, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({"status": "trained", "output": str(output), "receipt": str(output / "training_receipt.json")}))
    return 0


def _package_version(name: str) -> str:
    try:
        from importlib.metadata import version

        return version(name)
    except Exception:
        return "unknown"


if __name__ == "__main__":
    try:
        raise SystemExit(main(sys.argv[1:]))
    except TrainingError as exc:
        print(f"peft_train: {exc}", file=sys.stderr)
        raise SystemExit(2)
