#!/usr/bin/env python3
"""Offline Wav2Vec2 CTC LoRA training entry point for Model Forge.

The module's manifest and path validation helpers intentionally have no ML
imports, so callers can audit a training input before the governed runtime is
installed. Training accepts pinned, uncompressed PCM WAV files.
"""

from __future__ import annotations

import argparse
import hashlib
import importlib.metadata
import json
import math
import os
import random
import re
import sys
import wave
from dataclasses import dataclass
from datetime import datetime, timezone
from pathlib import Path
from typing import Any, Iterable

os.environ.setdefault("HF_HUB_OFFLINE", "1")
os.environ.setdefault("TRANSFORMERS_OFFLINE", "1")
os.environ.setdefault("TOKENIZERS_PARALLELISM", "false")
os.environ.setdefault("CUBLAS_WORKSPACE_CONFIG", ":4096:8")


class TrainingError(RuntimeError):
    """A fail-closed training input or runtime contract error."""


@dataclass(frozen=True)
class AudioRow:
    audio_path: Path
    text: str
    speaker_id: str
    environment_id: str


def split_dataset_paths(values: Iterable[str]) -> list[Path]:
    """Expand repeatable/comma-separated FilePin paths without duplicates."""
    result: list[Path] = []
    seen: set[Path] = set()
    for value in values:
        for item in value.split(","):
            item = item.strip()
            if not item:
                continue
            try:
                path = Path(item).expanduser().resolve(strict=True)
            except (OSError, RuntimeError) as exc:
                raise TrainingError(f"dataset input is missing or invalid: {item}") from exc
            if not path.is_file():
                raise TrainingError(f"dataset input must be an existing pinned file: {item}")
            if path not in seen:
                result.append(path)
                seen.add(path)
    if not result:
        raise TrainingError("at least one pinned --dataset file is required")
    return result


def _inside(path: Path, roots: Iterable[Path]) -> bool:
    for root in roots:
        try:
            path.relative_to(root)
            return True
        except ValueError:
            pass
    return False


def read_manifest_rows(manifests: Iterable[Path], pinned_paths: Iterable[Any]) -> list[AudioRow]:
    """Read JSONL rows and require audio references to resolve to exact FilePins.

    Relative references are resolved against their manifest. Directory
    containment is insufficient: every resolved audio path must equal one of
    the exact files Model Forge pinned for the dataset.
    """
    manifest_paths = [Path(p).resolve(strict=True) for p in manifests]
    pins_by_path: dict[Path, tuple[str, int]] = {}
    for entry in pinned_paths:
        if isinstance(entry, tuple) and len(entry) == 3:
            raw_path, digest, size = entry
        else:
            raw_path = entry
            resolved = Path(raw_path).resolve(strict=True)
            digest, size = _sha256(resolved), resolved.stat().st_size
        resolved = Path(raw_path).resolve(strict=True)
        pins_by_path[resolved] = (digest, size)
    pinned = set(pins_by_path)
    if not manifest_paths:
        raise TrainingError("dataset inputs contain no JSONL/NDJSON manifests")
    if any(p not in pinned for p in manifest_paths):
        raise TrainingError("every JSONL manifest must be an exact pinned dataset file")
    rows: list[AudioRow] = []
    for manifest in manifest_paths:
        if not manifest.is_file():
            raise TrainingError(f"dataset manifest is not a file: {manifest}")
        expected_digest, expected_size = pins_by_path[manifest]
        if manifest.stat().st_size != expected_size or _sha256(manifest) != expected_digest:
            raise TrainingError(f"dataset JSONL file does not match its exact Model Forge pin: {manifest.name}")
        try:
            handle = manifest.open("r", encoding="utf-8")
        except OSError as exc:
            raise TrainingError(f"cannot read dataset manifest {manifest}: {exc}") from exc
        with handle:
            for line_number, line in enumerate(handle, 1):
                if not line.strip():
                    continue
                try:
                    item = json.loads(line)
                except json.JSONDecodeError as exc:
                    raise TrainingError(f"{manifest}:{line_number}: invalid JSON: {exc}") from exc
                if not isinstance(item, dict):
                    raise TrainingError(f"{manifest}:{line_number}: row must be a JSON object")
                raw_audio = item.get("audio")
                if not isinstance(raw_audio, str) or not raw_audio.strip():
                    raise TrainingError(f"{manifest}:{line_number}: audio must be a non-empty path")
                candidate = Path(raw_audio).expanduser()
                if not candidate.is_absolute():
                    candidate = manifest.parent / candidate
                try:
                    audio_path = candidate.resolve(strict=True)
                except (OSError, RuntimeError) as exc:
                    raise TrainingError(f"{manifest}:{line_number}: audio path is missing or invalid") from exc
                if not audio_path.is_file():
                    raise TrainingError(f"{manifest}:{line_number}: audio path is not a file")
                if audio_path not in pinned:
                    raise TrainingError(f"{manifest}:{line_number}: audio path is not an exact pinned dataset file")
                text = item.get("text")
                if not isinstance(text, str) or not text.strip():
                    raise TrainingError(f"{manifest}:{line_number}: text must be non-empty")
                speaker = item.get("speaker_id")
                environment = item.get("environment_id")
                if not isinstance(speaker, str) or not speaker.strip():
                    raise TrainingError(f"{manifest}:{line_number}: speaker_id must be non-empty")
                if not isinstance(environment, str) or not environment.strip():
                    raise TrainingError(f"{manifest}:{line_number}: environment_id must be non-empty")
                rows.append(AudioRow(audio_path, text, speaker.strip(), environment.strip()))
    if not rows:
        raise TrainingError("dataset manifests contain no rows")
    return rows


def load_dataset_file_pins(path: Path, plan_sha256: str, dataset_id: str,
                           dataset_revision: str, dataset_split: str) -> list[tuple[Path, str, int]]:
    """Load bounded-argv file pins projected from the immutable Model Forge plan."""
    try:
        manifest = Path(path).expanduser().resolve(strict=True)
        data = json.loads(manifest.read_text(encoding="utf-8"))
    except (OSError, RuntimeError, json.JSONDecodeError) as exc:
        raise TrainingError(f"cannot read Model Forge dataset file-pins manifest: {exc}") from exc
    if not isinstance(data, dict) or data.get("schema") != "model-forge.dataset-file-pins/v1":
        raise TrainingError("unsupported Model Forge dataset file-pins manifest schema")
    if data.get("plan_sha256") != plan_sha256:
        raise TrainingError("dataset file-pins manifest plan identity does not match the invocation")
    expected = {
        "dataset_id": dataset_id,
        "dataset_revision": dataset_revision,
        "split": dataset_split,
    }
    for key, value in expected.items():
        if data.get(key) != value:
            raise TrainingError(f"dataset file-pins manifest {key} does not match the invocation")
    if not isinstance(data.get("dataset_manifest_sha256"), str) or not re.fullmatch(
            r"[0-9a-f]{64}", data["dataset_manifest_sha256"]):
        raise TrainingError("dataset file-pins manifest has an invalid dataset manifest digest")
    files = data.get("files")
    if not isinstance(files, list) or not files:
        raise TrainingError("dataset file-pins manifest contains no pinned files")
    pins: list[tuple[Path, str, int]] = []
    seen: set[Path] = set()
    for index, item in enumerate(files):
        if not isinstance(item, dict):
            raise TrainingError(f"dataset file pin {index} must be an object")
        raw_path, digest, size = item.get("path"), item.get("sha256"), item.get("bytes")
        if not isinstance(raw_path, str) or not Path(raw_path).is_absolute():
            raise TrainingError(f"dataset file pin {index} path must be absolute")
        if not isinstance(digest, str) or not re.fullmatch(r"[0-9a-f]{64}", digest):
            raise TrainingError(f"dataset file pin {index} has an invalid SHA-256")
        if isinstance(size, bool) or not isinstance(size, int) or size <= 0:
            raise TrainingError(f"dataset file pin {index} has an invalid byte length")
        try:
            resolved = Path(raw_path).resolve(strict=True)
        except (OSError, RuntimeError) as exc:
            raise TrainingError(f"dataset file pin {index} path is missing or invalid") from exc
        if resolved != Path(raw_path) or not resolved.is_file():
            raise TrainingError(f"dataset file pin {index} must resolve to an exact regular file")
        if resolved in seen:
            raise TrainingError(f"dataset file pin {index} duplicates {resolved}")
        seen.add(resolved)
        pins.append((resolved, digest, size))
    return pins


def speaker_environment_disjoint_split(rows: list[AudioRow], seed: int) -> tuple[list[int], list[int]]:
    """Stable 90/10 split by transitive speaker/environment overlap components."""
    if not rows:
        raise TrainingError("speaker/environment-disjoint split requires rows")
    parent: dict[tuple[str, str], tuple[str, str]] = {}

    def find(node: tuple[str, str]) -> tuple[str, str]:
        parent.setdefault(node, node)
        if parent[node] != node:
            parent[node] = find(parent[node])
        return parent[node]

    def union(left: tuple[str, str], right: tuple[str, str]) -> None:
        lroot, rroot = find(left), find(right)
        if lroot != rroot:
            # Lexical root choice makes component identities independent of row order.
            parent[max(lroot, rroot)] = min(lroot, rroot)

    for row in rows:
        union(("speaker", row.speaker_id), ("environment", row.environment_id))
    components: dict[tuple[str, str], list[int]] = {}
    for index, row in enumerate(rows):
        components.setdefault(find(("speaker", row.speaker_id)), []).append(index)
    if len(components) < 2:
        raise TrainingError("speaker/environment overlap graph has fewer than two disjoint components")
    ranked = sorted(
        components,
        key=lambda root: hashlib.sha256(
            (f"{seed}:" + "\n".join(f"{kind}:{value}" for kind, value in sorted(
                node for node in parent if find(node) == root
            ))).encode("utf-8")
        ).digest(),
    )
    dev_count = max(1, round(len(ranked) * 0.1))
    dev_roots = set(ranked[:dev_count])
    if len(dev_roots) >= len(components):
        raise TrainingError("component split leaves no training component")
    dev_indices = [index for root in dev_roots for index in components[root]]
    dev_set = set(dev_indices)
    train_indices = [index for index in range(len(rows)) if index not in dev_set]
    verify_group_disjoint_split(rows, train_indices, dev_indices)
    return train_indices, dev_indices


def verify_group_disjoint_split(rows: list[AudioRow], train_indices: Iterable[int], dev_indices: Iterable[int]) -> None:
    """Verify exhaustive, disjoint row assignment and both group dimensions."""
    train, dev = set(train_indices), set(dev_indices)
    if train & dev or train | dev != set(range(len(rows))):
        raise TrainingError("train/dev row assignments overlap or omit rows")
    for field in ("speaker_id", "environment_id"):
        train_groups = {getattr(rows[index], field) for index in train}
        dev_groups = {getattr(rows[index], field) for index in dev}
        if train_groups & dev_groups:
            raise TrainingError(f"train/dev split overlaps on {field}")


def validate_vocab(text: str, processor: Any) -> list[int]:
    """Encode a transcript and reject unknown/empty CTC targets."""
    tokenizer = processor.tokenizer
    vocab = tokenizer.get_vocab()
    if not isinstance(vocab, dict) or not vocab:
        raise TrainingError("processor tokenizer has no valid vocabulary")
    if set(vocab.values()) != set(range(len(vocab))):
        raise TrainingError("processor vocabulary IDs must be unique and contiguous")
    encoded = tokenizer(text, add_special_tokens=False)
    ids = list(encoded.get("input_ids", []))
    if not ids:
        raise TrainingError("transcript encoded to an empty CTC target")
    unknown_id = getattr(tokenizer, "unk_token_id", None)
    if unknown_id is not None and unknown_id in ids:
        raise TrainingError("transcript contains symbols outside the processor vocabulary")
    if getattr(tokenizer, "pad_token_id", None) in ids:
        raise TrainingError("transcript encodes to the CTC blank/pad token")
    valid_ids = set(vocab.values())
    if any(not isinstance(token_id, int) or token_id not in valid_ids for token_id in ids):
        raise TrainingError("transcript encoded to an invalid processor vocabulary ID")
    return ids


def parse_args(argv: list[str] | None = None) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Train a local Wav2Vec2 CTC LoRA adapter")
    parser.add_argument("--base", required=True, help="Local Wav2Vec2 model directory or pinned local artifact")
    parser.add_argument("--base-model-id", required=True)
    parser.add_argument("--base-revision", required=True)
    parser.add_argument("--dataset", "--dataset-jsonl", dest="datasets", action="append", required=True,
                        help="Pinned JSONL manifest; repeat or pass comma-separated paths")
    parser.add_argument("--dataset-id", required=True)
    parser.add_argument("--dataset-revision", required=True)
    parser.add_argument("--dataset-split", default="train")
    parser.add_argument("--file-pins", default="", help="Model Forge runtime dataset file-pins manifest")
    parser.add_argument("--plan-sha256", default="", help="Exact plan identity for --file-pins")
    parser.add_argument("--output", required=True)
    parser.add_argument("--rank", type=int, default=8)
    parser.add_argument("--alpha", type=int, default=16)
    parser.add_argument("--dropout", type=float, default=0.05)
    parser.add_argument("--epochs", type=float, default=3.0)
    parser.add_argument("--learning-rate", type=float, default=1e-4)
    parser.add_argument("--batch-size", type=int, default=4)
    parser.add_argument("--gradient-accumulation", type=int, default=1)
    parser.add_argument("--max-audio-seconds", type=int, default=10)
    parser.add_argument("--target-modules", default="q_proj,v_proj")
    parser.add_argument("--seed", type=int, default=42)
    parser.add_argument("--max-steps", type=int, default=-1)
    parser.add_argument("--work-dir", required=True)
    parser.add_argument("--resume-from", default="")
    return parser.parse_args(argv)


def _versions() -> dict[str, str]:
    versions = {"python": sys.version.split()[0]}
    for package in ("torch", "transformers", "peft", "numpy"):
        try:
            versions[package] = importlib.metadata.version(package)
        except importlib.metadata.PackageNotFoundError:
            versions[package] = "missing"
    return versions


def _require_training_runtime() -> tuple[Any, Any, Any, Any, Any]:
    try:
        import numpy as np
        import torch
        from peft import LoraConfig, get_peft_model
        from transformers import Wav2Vec2ForCTC, Wav2Vec2Processor
    except ImportError as exc:
        raise TrainingError(
            "audio CTC training requires installed torch, transformers, peft, and numpy; "
            "install them through the governed Model Forge toolchain (no downloads are attempted here)"
        ) from exc
    return np, torch, (LoraConfig, get_peft_model), (Wav2Vec2ForCTC, Wav2Vec2Processor)


def _audio(row: AudioRow, sample_rate: int, np: Any,
           max_audio_seconds: int | None = None) -> Any:
    if isinstance(sample_rate, bool) or not isinstance(sample_rate, int) or sample_rate <= 0:
        raise TrainingError("processor sample rate must be a positive integer")
    try:
        with wave.open(str(row.audio_path), "rb") as reader:
            rate = reader.getframerate()
            channels = reader.getnchannels()
            width = reader.getsampwidth()
            frames = reader.getnframes()
            if reader.getcomptype() != "NONE":
                raise TrainingError("only uncompressed PCM WAV audio is supported")
            if channels < 1 or frames < 1:
                raise TrainingError("audio must contain at least one sample and one channel")
            if width not in (1, 2, 3, 4):
                raise TrainingError(f"unsupported PCM sample width: {width} bytes")
            raw = reader.readframes(frames)
    except TrainingError:
        raise
    except (OSError, EOFError, wave.Error) as exc:
        raise TrainingError(f"cannot decode PCM WAV file {row.audio_path.name}: {exc}") from exc
    if rate != sample_rate:
        raise TrainingError(f"audio sample rate {rate} does not match processor rate {sample_rate}")
    if max_audio_seconds is not None and frames > rate * max_audio_seconds:
        raise TrainingError("audio duration exceeds max_audio_seconds")
    expected_bytes = frames * channels * width
    if len(raw) != expected_bytes:
        raise TrainingError("WAV audio data is truncated")
    if width == 1:
        audio = (np.frombuffer(raw, dtype=np.uint8).astype(np.float32) - 128.0) / 128.0
    elif width == 2:
        audio = np.frombuffer(raw, dtype="<i2").astype(np.float32) / 32768.0
    elif width == 3:
        packed = np.frombuffer(raw, dtype=np.uint8).reshape(-1, 3).astype(np.int32)
        signed = packed[:, 0] | (packed[:, 1] << 8) | (packed[:, 2] << 16)
        signed = (signed ^ 0x800000) - 0x800000
        audio = signed.astype(np.float32) / 8388608.0
    else:
        audio = np.frombuffer(raw, dtype="<i4").astype(np.float32) / 2147483648.0
    audio = audio.reshape(frames, channels)
    if not np.isfinite(audio).all():
        raise TrainingError("audio contains non-finite samples")
    # Wav2Vec2 CTC expects mono. Downmixing PCM channels is explicit and deterministic.
    return audio.mean(axis=1, dtype=np.float32)


def _sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def train(args: argparse.Namespace) -> dict[str, Any]:
    dataset_paths = split_dataset_paths(args.datasets)
    manifests = [path for path in dataset_paths if path.suffix.lower() in {".jsonl", ".ndjson"}]
    if getattr(args, "file_pins", ""):
        if not getattr(args, "plan_sha256", ""):
            raise TrainingError("--plan-sha256 is required with --file-pins")
        pinned = load_dataset_file_pins(Path(args.file_pins), args.plan_sha256,
                                        args.dataset_id, args.dataset_revision, args.dataset_split)
    else:
        # Direct mechanics invocation remains supported when every exact file
        # is passed explicitly. Model Forge jobs use the bounded pin manifest.
        pinned = [(path, _sha256(path), path.stat().st_size) for path in dataset_paths]
    rows = read_manifest_rows(manifests, pinned)
    train_ids, dev_ids = speaker_environment_disjoint_split(rows, args.seed)
    if args.rank < 1 or args.alpha < 1 or not math.isfinite(args.dropout) or not 0 <= args.dropout < 1:
        raise TrainingError("rank/alpha must be positive and dropout must be in [0, 1)")
    if (not math.isfinite(args.epochs) or not math.isfinite(args.learning_rate)
            or args.epochs <= 0 or args.learning_rate <= 0 or args.batch_size <= 0
            or args.gradient_accumulation <= 0):
        raise TrainingError("epochs, learning rate, batch size, and gradient accumulation must be positive")
    if not args.dataset_id.strip() or not args.dataset_revision.strip() or not args.dataset_split.strip():
        raise TrainingError("dataset ID, revision, and split must be non-empty")
    if not args.base_model_id.strip() or not args.base_revision.strip():
        raise TrainingError("base model ID and revision must be non-empty")
    if args.max_steps == 0 or args.max_steps < -1:
        raise TrainingError("max-steps must be -1 or a positive integer")
    if args.max_audio_seconds < 1 or args.max_audio_seconds > 60:
        raise TrainingError("max-audio-seconds must be in 1..60")
    target_modules = [name.strip() for name in args.target_modules.split(",") if name.strip()]
    if not target_modules or len(target_modules) != len(set(target_modules)):
        raise TrainingError("target-modules must contain unique non-empty module names")
    try:
        base = Path(args.base).expanduser().resolve(strict=True)
    except (OSError, RuntimeError) as exc:
        raise TrainingError("--base must name an existing local model directory") from exc
    if not base.is_dir():
        raise TrainingError("--base must be a local model directory; remote identifiers are not accepted")
    base_identity = _directory_sha256(base)
    output = Path(args.output).expanduser().resolve()
    if output.exists() and (not output.is_dir() or any(output.iterdir())):
        raise TrainingError(f"output path must be a directory that is empty: {output}")
    output.mkdir(parents=True, exist_ok=True)
    work_dir = Path(args.work_dir).expanduser().resolve()
    work_dir.mkdir(parents=True, exist_ok=True)
    checkpoint_root = work_dir / "audio-ctc-lora-checkpoints"
    checkpoint_root.mkdir(parents=True, exist_ok=True)
    np, torch, peft_api, hf_api = _require_training_runtime()
    LoraConfig, get_peft_model = peft_api
    Wav2Vec2ForCTC, Wav2Vec2Processor = hf_api
    random.seed(args.seed)
    np.random.seed(args.seed)
    torch.manual_seed(args.seed)
    if torch.cuda.is_available():
        torch.cuda.manual_seed_all(args.seed)
    torch.use_deterministic_algorithms(True)
    if hasattr(torch.backends, "cudnn"):
        torch.backends.cudnn.deterministic = True
        torch.backends.cudnn.benchmark = False

    try:
        processor = Wav2Vec2Processor.from_pretrained(str(base), local_files_only=True)
    except Exception as exc:
        raise TrainingError(f"cannot load local Wav2Vec2 CTC processor: {exc}") from exc
    sample_rate = processor.feature_extractor.sampling_rate
    if isinstance(sample_rate, bool) or not isinstance(sample_rate, int) or sample_rate <= 0:
        raise TrainingError("processor sample rate must be a positive integer")
    pad_token_id = processor.tokenizer.pad_token_id
    if not isinstance(pad_token_id, int) or pad_token_id not in set(processor.tokenizer.get_vocab().values()):
        raise TrainingError("processor must define a valid CTC blank/pad token")
    target_ids: list[list[int]] = []
    audio_hashes: list[str] = []
    dev_set = set(dev_ids)
    decoded_partition: dict[bytes, bool] = {}
    pins_by_path = {path: (digest, size) for path, digest, size in pinned}
    for index, row in enumerate(rows):
        target_ids.append(validate_vocab(row.text, processor))
        samples = _audio(row, sample_rate, np, args.max_audio_seconds)
        expected_digest, expected_size = pins_by_path[row.audio_path]
        if row.audio_path.stat().st_size != expected_size:
            raise TrainingError(f"audio file does not match its pinned byte length: {row.audio_path.name}")
        actual_digest = _sha256(row.audio_path)
        if actual_digest != expected_digest:
            raise TrainingError(f"audio file does not match its exact Model Forge pin: {row.audio_path.name}")
        audio_hashes.append(actual_digest)
        # Different WAV containers can yield identical mono float32 samples.
        # Compare the actual input across the trainer's internal split.
        pcm_digest = hashlib.sha256(samples).digest()
        is_dev = index in dev_set
        if decoded_partition.setdefault(pcm_digest, is_dev) != is_dev:
            raise TrainingError("train/dev split contains identical decoded audio")
    try:
        model = Wav2Vec2ForCTC.from_pretrained(str(base), local_files_only=True)
    except Exception as exc:
        raise TrainingError(f"cannot load local Wav2Vec2 CTC base: {exc}") from exc
    vocab_size = len(processor.tokenizer.get_vocab())
    if int(model.config.vocab_size) != vocab_size:
        raise TrainingError(f"base CTC head vocab size {model.config.vocab_size} != processor vocab size {vocab_size}")
    if model.config.pad_token_id is None or int(model.config.pad_token_id) != pad_token_id:
        raise TrainingError("base CTC blank/pad token does not match the processor tokenizer")
    model = get_peft_model(model, LoraConfig(
        r=args.rank, lora_alpha=args.alpha, lora_dropout=args.dropout,
        target_modules=target_modules, bias="none",
    ))
    # PEFT's generic wrapper forwards Wav2Vec2-specific inputs and labels to
    # the CTC model. Never route through a causal-LM task wrapper.
    device = torch.device("cuda" if torch.cuda.is_available() else "cpu")
    model.to(device)
    model.train()
    optimizer = torch.optim.AdamW((p for p in model.parameters() if p.requires_grad), lr=args.learning_rate)
    generator = torch.Generator().manual_seed(args.seed)
    batch_size = args.batch_size
    accumulation = args.gradient_accumulation
    train_batches = math.ceil(len(train_ids) / batch_size)
    optimizer_steps_per_epoch = math.ceil(train_batches / accumulation)
    target_steps = args.max_steps if args.max_steps > 0 else math.ceil(args.epochs * optimizer_steps_per_epoch)
    if target_steps < 1:
        raise TrainingError("training schedule contains no optimizer steps")
    optimizer.zero_grad(set_to_none=True)
    step, loss_sum, loss_count = 0, 0.0, 0
    checkpoint_identity = {
        "base_sha256": base_identity,
        "base_model_id": args.base_model_id,
        "base_revision": args.base_revision,
        "dataset_id": args.dataset_id,
        "dataset_revision": args.dataset_revision,
        "dataset_split": args.dataset_split,
        "manifest_sha256": [_sha256(path) for path in manifests],
        "audio_assets_sha256": hashlib.sha256("\n".join(sorted(audio_hashes)).encode()).hexdigest(),
        "rank": args.rank, "alpha": args.alpha, "dropout": args.dropout,
        "epochs": args.epochs, "learning_rate": args.learning_rate,
        "batch_size": args.batch_size, "gradient_accumulation": args.gradient_accumulation,
        "max_audio_seconds": args.max_audio_seconds, "target_modules": target_modules,
        "seed": args.seed, "max_steps": args.max_steps,
    }
    start_epoch, start_batch = 0, 0
    resume_order: list[int] | None = None
    resume_from = str(args.resume_from).strip()
    if resume_from:
        checkpoint = Path(resume_from).expanduser().resolve(strict=True)
        if checkpoint.is_file() and checkpoint.name == "latest":
            checkpoint_name = checkpoint.read_text(encoding="utf-8").strip()
            if not checkpoint_name or Path(checkpoint_name).name != checkpoint_name:
                raise TrainingError("latest checkpoint pointer is malformed")
            checkpoint = (checkpoint.parent / checkpoint_name).resolve(strict=True)
        if not checkpoint.is_dir() or not _inside(checkpoint, [checkpoint_root.resolve(strict=True)]):
            raise TrainingError("resume checkpoint must be inside this job's audio-ctc-lora-checkpoints directory")
        state_path = checkpoint / "training_state.pt"
        if not state_path.is_file():
            raise TrainingError("resume checkpoint has no training_state.pt")
        try:
            state = torch.load(state_path, map_location="cpu", weights_only=False)
        except Exception as exc:
            raise TrainingError(f"cannot read resume checkpoint: {exc}") from exc
        if state.get("identity") != checkpoint_identity:
            raise TrainingError("resume checkpoint identity does not match this base, dataset, or recipe")
        named_parameters = dict(model.named_parameters())
        for name, value in state.get("trainable_state", {}).items():
            parameter = named_parameters.get(name)
            if parameter is None or not parameter.requires_grad:
                raise TrainingError("resume checkpoint contains an unknown trainable parameter")
            parameter.data.copy_(value.to(device=parameter.device, dtype=parameter.dtype))
        optimizer.load_state_dict(state["optimizer_state"])
        generator.set_state(state["generator_state"])
        torch.set_rng_state(state["torch_rng_state"])
        if torch.cuda.is_available() and state.get("cuda_rng_states"):
            if len(state["cuda_rng_states"]) != torch.cuda.device_count():
                raise TrainingError("resume checkpoint CUDA device count does not match this host")
            torch.cuda.set_rng_state_all(state["cuda_rng_states"])
        step = int(state["step"])
        loss_sum = float(state.get("loss_sum", 0.0))
        loss_count = int(state.get("loss_count", 0))
        if not math.isfinite(loss_sum) or loss_count < 0:
            raise TrainingError("resume checkpoint has invalid accumulated loss statistics")
        start_epoch = int(state["next_epoch"])
        start_batch = int(state["next_batch"])
        resume_order = [int(value) for value in state["epoch_order"]]
        if step < 0 or step >= target_steps or not 0 <= start_epoch <= math.ceil(args.epochs):
            raise TrainingError("resume checkpoint has an invalid training position")
        if start_epoch < math.ceil(args.epochs) and not 0 <= start_batch <= train_batches:
            raise TrainingError("resume checkpoint has an invalid batch position")
    elif any(checkpoint_root.iterdir()):
        raise TrainingError("job checkpoint directory already exists; resume from its recorded checkpoint")

    def save_checkpoint(next_epoch: int, next_batch: int, epoch_order: list[int]) -> None:
        checkpoint_number = step
        staging = checkpoint_root / f".step-{checkpoint_number:08d}.tmp"
        final = checkpoint_root / f"step-{checkpoint_number:08d}"
        if staging.exists():
            import shutil
            shutil.rmtree(staging)
        staging.mkdir(mode=0o700)
        trainable_state = {
            name: parameter.detach().cpu().clone()
            for name, parameter in model.named_parameters() if parameter.requires_grad
        }
        torch.save({
            "identity": checkpoint_identity,
            "step": step,
            "next_epoch": next_epoch,
            "next_batch": next_batch,
            "epoch_order": epoch_order,
            "trainable_state": trainable_state,
            "optimizer_state": optimizer.state_dict(),
            "generator_state": generator.get_state(),
            "torch_rng_state": torch.get_rng_state(),
            "cuda_rng_states": torch.cuda.get_rng_state_all() if torch.cuda.is_available() else [],
            "loss_sum": loss_sum,
            "loss_count": loss_count,
        }, staging / "training_state.pt")
        if final.exists():
            import shutil
            shutil.rmtree(final)
        staging.rename(final)
        pointer = checkpoint_root / ".latest.tmp"
        pointer.write_text(final.name + "\n", encoding="utf-8")
        pointer.replace(checkpoint_root / "latest")
        retained = sorted(
            (path for path in checkpoint_root.glob("step-*") if path.is_dir()),
            key=lambda path: path.name,
        )
        for expired in retained[:-2]:
            import shutil
            shutil.rmtree(expired)

    epoch = start_epoch
    while step < target_steps and epoch < math.ceil(args.epochs):
        order = resume_order if resume_order is not None and epoch == start_epoch else torch.randperm(len(train_ids), generator=generator).tolist()
        resume_order = None
        epoch_batches = [order[i:i + batch_size] for i in range(0, len(order), batch_size)]
        first_batch = start_batch if epoch == start_epoch else 0
        for batch_number in range(first_batch, len(epoch_batches)):
            selected = epoch_batches[batch_number]
            selected_rows = [train_ids[i] for i in selected]
            inputs, labels = _collate([rows[i] for i in selected_rows], [target_ids[i] for i in selected_rows],
                                      processor, np, torch)
            inputs = inputs.to(device)
            labels = labels.to(device)
            loss = _ctc_loss(model, inputs, labels, device, torch)
            if not torch.isfinite(loss):
                raise TrainingError("training produced a non-finite CTC loss")
            window_start = (batch_number // accumulation) * accumulation
            window_size = min(accumulation, len(epoch_batches) - window_start)
            (loss / window_size).backward()
            loss_sum += float(loss.detach().cpu())
            loss_count += 1
            if (batch_number + 1) % accumulation == 0 or batch_number + 1 == len(epoch_batches):
                optimizer.step()
                optimizer.zero_grad(set_to_none=True)
                step += 1
                next_epoch, next_batch = epoch, batch_number + 1
                if next_batch >= len(epoch_batches):
                    next_epoch, next_batch = epoch + 1, 0
                save_checkpoint(next_epoch, next_batch, order)
                if step >= target_steps:
                    break
        epoch += 1
        start_batch = 0

    model.eval()
    dev_loss_sum = 0.0
    dev_row_count = 0
    with torch.no_grad():
        for start in range(0, len(dev_ids), batch_size):
            selected_rows = dev_ids[start:start + batch_size]
            inputs, labels = _collate([rows[i] for i in selected_rows], [target_ids[i] for i in selected_rows],
                                      processor, np, torch)
            inputs = inputs.to(device)
            labels = labels.to(device)
            batch_loss = _ctc_loss(model, inputs, labels, device, torch)
            if not torch.isfinite(batch_loss):
                raise TrainingError("dev evaluation produced a non-finite CTC loss")
            dev_loss_sum += float(batch_loss.cpu()) * len(selected_rows)
            dev_row_count += len(selected_rows)
    final_loss = dev_loss_sum / dev_row_count
    model.save_pretrained(str(output), safe_serialization=True)
    processor.save_pretrained(str(output))
    receipt = {
        "schema_version": 1,
        "created_at": datetime.now(timezone.utc).isoformat(),
        "objective": "wav2vec2_ctc",
        "base": {"model_id": args.base_model_id, "revision": args.base_revision,
                 "path": str(base), "identity_sha256": base_identity},
        "dataset": {"id": args.dataset_id, "revision": args.dataset_revision, "split": args.dataset_split,
                    "manifest_sha256": [_sha256(path) for path in manifests],
                    "audio_assets_sha256": hashlib.sha256("\n".join(audio_hashes).encode()).hexdigest(),
                    "row_count": len(rows), "train_rows": len(train_ids), "dev_rows": len(dev_ids),
                    "split_strategy": "speaker_environment_components_hash_rank_v1",
                    "train_rows_sha256": _row_set_hash(audio_hashes, train_ids),
                    "dev_rows_sha256": _row_set_hash(audio_hashes, dev_ids),
                    "train_speaker_set_sha256": _group_set_hash(rows, train_ids, "speaker_id"),
                    "dev_speaker_set_sha256": _group_set_hash(rows, dev_ids, "speaker_id"),
                    "train_environment_set_sha256": _group_set_hash(rows, train_ids, "environment_id"),
                    "dev_environment_set_sha256": _group_set_hash(rows, dev_ids, "environment_id")},
        "hyperparameters": {"rank": args.rank, "alpha": args.alpha, "dropout": args.dropout,
                            "epochs_requested": args.epochs, "epochs_completed": epoch,
                            "learning_rate": args.learning_rate, "batch_size": batch_size,
                            "gradient_accumulation": accumulation, "seed": args.seed,
                            "max_audio_seconds": args.max_audio_seconds,
                            "target_modules": target_modules,
                            "max_steps": args.max_steps, "optimizer_steps": step,
                            "resume_from": resume_from or None,
                            "latest_checkpoint": str(checkpoint_root / "latest")},
        "dependency_versions": _versions(),
        "ctc_loss_device": "cpu" if device.type == "cuda" else device.type,
        "deterministic_algorithms": True,
        "final_dev_ctc_loss": final_loss,
        "mean_train_batch_ctc_loss": loss_sum / max(1, loss_count),
    }
    (output / "training_receipt.json").write_text(json.dumps(receipt, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    return receipt


def _ctc_loss(model: Any, inputs: Any, labels: Any, device: Any, torch: Any) -> Any:
    """Compute Wav2Vec2 CTC loss without CUDA's nondeterministic backward kernel.

    CUDA model/adapter gradients cross the logits CPU copy, so parameters still
    train on the selected accelerator. CPU CTC is used only for the loss op.
    """
    if device.type != "cuda":
        return model(input_values=inputs.input_values,
                     attention_mask=inputs.get("attention_mask"), labels=labels).loss
    outputs = model(input_values=inputs.input_values, attention_mask=inputs.get("attention_mask"))
    logits = outputs.logits.to("cpu")
    cpu_labels = labels.to("cpu")
    label_mask = cpu_labels >= 0
    target_lengths = label_mask.sum(-1)
    targets = cpu_labels.masked_select(label_mask)
    attention_mask = inputs.get("attention_mask")
    if attention_mask is None:
        input_lengths = torch.full((logits.shape[0],), inputs.input_values.shape[-1], dtype=torch.long)
    else:
        input_lengths = attention_mask.sum(-1).to("cpu")
    input_lengths = model._get_feat_extract_output_lengths(input_lengths).to("cpu")
    log_probs = logits.float().log_softmax(-1).transpose(0, 1)
    return torch.nn.functional.ctc_loss(
        log_probs,
        targets,
        input_lengths,
        target_lengths,
        blank=int(model.config.pad_token_id),
        reduction=getattr(model.config, "ctc_loss_reduction", "mean"),
        zero_infinity=bool(getattr(model.config, "ctc_zero_infinity", False)),
    )


def _group_set_hash(rows: list[AudioRow], indices: list[int], field: str) -> str:
    groups = sorted({getattr(rows[i], field) for i in indices})
    return hashlib.sha256("\n".join(groups).encode()).hexdigest()


def _row_set_hash(audio_hashes: list[str], indices: list[int]) -> str:
    value = "\n".join(f"{index}:{audio_hashes[index]}" for index in sorted(indices))
    return hashlib.sha256(value.encode()).hexdigest()


def _collate(rows: list[AudioRow], target_ids: list[list[int]], processor: Any,
             np: Any, torch: Any) -> tuple[Any, Any]:
    sample_rate = processor.feature_extractor.sampling_rate
    signals = [_audio(row, sample_rate, np) for row in rows]
    inputs = processor.feature_extractor(
        signals, sampling_rate=sample_rate, padding=True, return_tensors="pt"
    )
    padded = processor.tokenizer.pad(
        [{"input_ids": ids} for ids in target_ids], padding=True, return_tensors="pt"
    )
    labels = padded["input_ids"].masked_fill(padded["attention_mask"].ne(1), -100)
    return inputs, labels


def _directory_sha256(root: Path) -> str:
    """Fingerprint every regular base artifact by relative path and content."""
    digest = hashlib.sha256()
    files = sorted(path for path in root.rglob("*") if path.is_file())
    if not files:
        raise TrainingError("base model directory contains no files")
    resolved_root = root.resolve(strict=True)
    for path in files:
        resolved = path.resolve(strict=True)
        if not _inside(resolved, [resolved_root]):
            raise TrainingError("base model directory contains a symlink escaping the pinned base")
        digest.update(path.relative_to(root).as_posix().encode("utf-8"))
        digest.update(b"\0")
        digest.update(bytes.fromhex(_sha256(path)))
    return digest.hexdigest()


def main(argv: list[str] | None = None) -> int:
    args = parse_args(argv)
    try:
        receipt = train(args)
    except TrainingError as exc:
        print(f"audio_ctc_lora_train: {exc}", file=sys.stderr)
        return 2
    print(json.dumps(receipt, sort_keys=True))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
