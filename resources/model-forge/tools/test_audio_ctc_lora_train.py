"""Focused input, split-integrity, and objective tests for audio CTC training."""

from __future__ import annotations

import json
import sys
import tempfile
import unittest
from unittest.mock import Mock, patch
import wave
from types import SimpleNamespace
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

import audio_ctc_lora_train as ctc


class DatasetPinTests(unittest.TestCase):
    def setUp(self) -> None:
        self.temp = tempfile.TemporaryDirectory()
        self.root = Path(self.temp.name)
        self.audio = self.root / "clip.wav"
        self.audio.write_bytes(b"pinned audio fixture")
        self.manifest = self.root / "train.jsonl"
        self.manifest.write_text(json.dumps({
            "audio": "clip.wav", "text": "hello", "speaker_id": "speaker-a",
            "environment_id": "room-a",
        }) + "\n", encoding="utf-8")

    def tearDown(self) -> None:
        self.temp.cleanup()

    def test_exact_pinned_audio_accepts_repeated_and_comma_separated_inputs(self) -> None:
        pins = ctc.split_dataset_paths([f"{self.manifest},{self.audio}", str(self.audio)])
        manifests = [path for path in pins if path.suffix == ".jsonl"]
        rows = ctc.read_manifest_rows(manifests, pins)
        self.assertEqual(len(rows), 1)
        self.assertEqual(rows[0].audio_path, self.audio.resolve())

    def test_runtime_file_pins_manifest_is_bound_to_plan_and_dataset(self) -> None:
        pins_path = self.root / "dataset-file-pins.json"
        pins_path.write_text(json.dumps({
            "schema": "model-forge.dataset-file-pins/v1",
            "plan_sha256": "a" * 64,
            "dataset_id": "speech",
            "dataset_revision": "revision-1",
            "dataset_manifest_sha256": "b" * 64,
            "split": "train",
            "files": [
                {"path": str(self.manifest.resolve()), "sha256": ctc._sha256(self.manifest),
                 "bytes": self.manifest.stat().st_size},
                {"path": str(self.audio.resolve()), "sha256": ctc._sha256(self.audio),
                 "bytes": self.audio.stat().st_size},
            ],
        }), encoding="utf-8")
        pins = ctc.load_dataset_file_pins(pins_path, "a" * 64, "speech", "revision-1", "train")
        manifests = [self.manifest.resolve()]
        rows = ctc.read_manifest_rows(manifests, pins)
        self.assertEqual(len(rows), 1)
        with self.assertRaisesRegex(ctc.TrainingError, "plan identity"):
            ctc.load_dataset_file_pins(pins_path, "c" * 64, "speech", "revision-1", "train")
        with self.assertRaisesRegex(ctc.TrainingError, "dataset_revision"):
            ctc.load_dataset_file_pins(pins_path, "a" * 64, "speech", "revision-2", "train")

    def test_runtime_pin_manifest_rejects_dataset_jsonl_drift(self) -> None:
        pins = [
            (self.manifest.resolve(), "0" * 64, self.manifest.stat().st_size),
            (self.audio.resolve(), ctc._sha256(self.audio), self.audio.stat().st_size),
        ]
        with self.assertRaisesRegex(ctc.TrainingError, "exact Model Forge pin"):
            ctc.read_manifest_rows([self.manifest], pins)

    def test_unpinned_sibling_is_rejected_even_inside_manifest_directory(self) -> None:
        unpinned = self.root / "sibling.wav"
        unpinned.write_bytes(b"not in the FilePin set")
        self.manifest.write_text(json.dumps({
            "audio": unpinned.name, "text": "hello", "speaker_id": "s",
            "environment_id": "e",
        }) + "\n", encoding="utf-8")
        with self.assertRaisesRegex(ctc.TrainingError, "exact pinned dataset file"):
            ctc.read_manifest_rows([self.manifest], [self.manifest, self.audio])

    def test_missing_audio_path_fails_closed(self) -> None:
        self.manifest.write_text(json.dumps({
            "audio": "missing.wav", "text": "hello", "speaker_id": "s",
            "environment_id": "e",
        }) + "\n", encoding="utf-8")
        with self.assertRaisesRegex(ctc.TrainingError, "missing or invalid"):
            ctc.read_manifest_rows([self.manifest], [self.manifest, self.audio])

    def test_empty_transcript_is_rejected(self) -> None:
        self.manifest.write_text(json.dumps({
            "audio": self.audio.name, "text": "  ", "speaker_id": "s",
            "environment_id": "e",
        }) + "\n", encoding="utf-8")
        with self.assertRaisesRegex(ctc.TrainingError, "text must be non-empty"):
            ctc.read_manifest_rows([self.manifest], [self.manifest, self.audio])

    def test_traversal_reference_is_rejected_unless_exact_target_is_pinned(self) -> None:
        outside = self.root.parent / f"{self.root.name}-outside.wav"
        outside.write_bytes(b"outside")
        try:
            self.manifest.write_text(json.dumps({
                "audio": f"../{outside.name}", "text": "hello", "speaker_id": "s",
                "environment_id": "e",
            }) + "\n", encoding="utf-8")
            with self.assertRaisesRegex(ctc.TrainingError, "exact pinned dataset file"):
                ctc.read_manifest_rows([self.manifest], [self.manifest, self.audio])
        finally:
            outside.unlink(missing_ok=True)

    def test_symlink_escape_is_rejected_when_resolved_target_is_not_pinned(self) -> None:
        outside = self.root.parent / f"{self.root.name}-outside.wav"
        outside.write_bytes(b"outside")
        link = self.root / "escape.wav"
        try:
            link.symlink_to(outside)
            self.manifest.write_text(json.dumps({
                "audio": link.name, "text": "hello", "speaker_id": "s",
                "environment_id": "e",
            }) + "\n", encoding="utf-8")
            with self.assertRaisesRegex(ctc.TrainingError, "exact pinned dataset file"):
                ctc.read_manifest_rows([self.manifest], [self.manifest, self.audio])
        finally:
            link.unlink(missing_ok=True)
            outside.unlink(missing_ok=True)


class CTCLossTests(unittest.TestCase):
    def test_cuda_path_uses_differentiable_cpu_ctc_loss(self) -> None:
        import torch

        logits = torch.randn(1, 5, 4, requires_grad=True)

        class Model:
            config = SimpleNamespace(pad_token_id=0, ctc_loss_reduction="mean", ctc_zero_infinity=False)

            @staticmethod
            def __call__(**_kwargs):
                return SimpleNamespace(logits=logits)

            @staticmethod
            def _get_feat_extract_output_lengths(lengths):
                return torch.full_like(lengths, 5)

        inputs = SimpleNamespace(
            input_values=torch.zeros(1, 20),
            get=lambda key: torch.ones(1, 20, dtype=torch.long) if key == "attention_mask" else None,
        )
        labels = torch.tensor([[1, 2]], dtype=torch.long)
        loss = ctc._ctc_loss(Model(), inputs, labels, torch.device("cuda"), torch)
        loss.backward()
        self.assertTrue(torch.isfinite(loss).item())
        self.assertIsNotNone(logits.grad)
        self.assertTrue(torch.isfinite(logits.grad).all().item())

class SplitIntegrityTests(unittest.TestCase):
    def test_transitive_speaker_environment_components_stay_whole(self) -> None:
        rows = [
            ctc.AudioRow(Path("a"), "x", "speaker-a", "room-1"),
            ctc.AudioRow(Path("b"), "x", "speaker-b", "room-1"),
            ctc.AudioRow(Path("c"), "x", "speaker-b", "room-2"),
            ctc.AudioRow(Path("d"), "x", "speaker-c", "room-2"),
            ctc.AudioRow(Path("e"), "x", "speaker-d", "room-3"),
            ctc.AudioRow(Path("f"), "x", "speaker-e", "room-4"),
        ]
        train, dev = ctc.speaker_environment_disjoint_split(rows, seed=13)
        ctc.verify_group_disjoint_split(rows, train, dev)
        chain = {0, 1, 2, 3}
        self.assertTrue(chain <= set(train) or chain <= set(dev))
        self.assertFalse(set(train) & set(dev))
        self.assertFalse(
            {rows[i].speaker_id for i in train} & {rows[i].speaker_id for i in dev}
        )
        self.assertFalse(
            {rows[i].environment_id for i in train} & {rows[i].environment_id for i in dev}
        )

    def test_single_transitive_component_fails_closed(self) -> None:
        rows = [
            ctc.AudioRow(Path("a"), "x", "speaker-a", "room-1"),
            ctc.AudioRow(Path("b"), "x", "speaker-b", "room-1"),
            ctc.AudioRow(Path("c"), "x", "speaker-b", "room-2"),
        ]
        with self.assertRaisesRegex(ctc.TrainingError, "fewer than two"):
            ctc.speaker_environment_disjoint_split(rows, seed=1)

    def test_group_hashes_are_recordable_for_both_dimensions(self) -> None:
        rows = [
            ctc.AudioRow(Path("a"), "x", "speaker-a", "room-a"),
            ctc.AudioRow(Path("b"), "x", "speaker-b", "room-b"),
        ]
        self.assertEqual(len(ctc._group_set_hash(rows, [0], "speaker_id")), 64)
        self.assertEqual(len(ctc._group_set_hash(rows, [0], "environment_id")), 64)


class AudioAndVocabularyTests(unittest.TestCase):
    def setUp(self) -> None:
        self.temp = tempfile.TemporaryDirectory()
        self.path = Path(self.temp.name) / "clip.wav"
        with wave.open(str(self.path), "wb") as writer:
            writer.setnchannels(2)
            writer.setsampwidth(2)
            writer.setframerate(16000)
            writer.writeframes(b"\x00\x10\x00\x10" * 8)

    def tearDown(self) -> None:
        self.temp.cleanup()

    def test_training_rejects_cross_split_audio_before_loading_weights(self) -> None:
        import numpy as np
        import torch

        root = self.path.parent
        base = root / "base"
        base.mkdir()
        (base / "config.json").write_text("{}")
        copy = root / "renamed.wav"
        manifest = root / "clips.jsonl"
        manifest.write_text("".join(json.dumps({
            "audio": path.name, "speaker_id": f"speaker-{i}", "environment_id": f"room-{i}",
            "text": text,
        }) + "\n" for i, (path, text) in enumerate([(self.path, "a"), (copy, "b")])))
        args = ctc.parse_args([
            "--base", str(base), "--base-model-id", "local", "--base-revision", "revision",
            "--dataset", f"{manifest},{self.path},{copy}", "--dataset-id", "speech",
            "--dataset-revision", "revision", "--output", str(root / "out"),
            "--work-dir", str(root / "work"),
        ])
        processor = Mock()
        processor.feature_extractor.sampling_rate = 16000
        processor.tokenizer.pad_token_id = 0
        processor.tokenizer.get_vocab.return_value = {"pad": 0, "a": 1, "b": 2}
        processor.tokenizer.return_value = {"input_ids": [1]}
        weights, loader = Mock(), Mock()
        loader.from_pretrained.return_value = processor
        weights.from_pretrained.side_effect = RuntimeError("reached weight loading")
        runtime = (np, torch, (None, None), (weights, loader))
        with patch.object(ctc, "_require_training_runtime", return_value=runtime):
            copy.write_bytes(self.path.read_bytes())
            with self.assertRaisesRegex(ctc.TrainingError, "train/dev.*identical decoded audio"):
                ctc.train(args)
            # Mono PCM decodes to the same input as the original stereo file.
            with wave.open(str(copy), "wb") as out:
                out.setparams((1, 2, 16000, 0, "NONE", ""))
                out.writeframes(b"\x00\x10" * 8)
            with self.assertRaisesRegex(ctc.TrainingError, "train/dev.*identical decoded audio"):
                ctc.train(args)
            weights.from_pretrained.assert_not_called()
            with wave.open(str(copy), "wb") as out:
                out.setparams((1, 2, 16000, 0, "NONE", ""))
                out.writeframes(b"\x01\x10" * 8)
            with self.assertRaisesRegex(ctc.TrainingError, "reached weight loading"):
                ctc.train(args)

    def test_invalid_processor_sample_rates_are_rejected(self) -> None:
        import numpy as np

        row = ctc.AudioRow(self.path, "x", "s", "e")
        for rate in (0, -16000, 16000.5):
            with self.subTest(rate=rate), self.assertRaisesRegex(ctc.TrainingError, "positive integer"):
                ctc._audio(row, rate, np)

    def test_audio_rate_must_match_processor_rate(self) -> None:
        import numpy as np

        row = ctc.AudioRow(self.path, "x", "s", "e")
        with self.assertRaisesRegex(ctc.TrainingError, "does not match"):
            ctc._audio(row, 8000, np)

    def test_pcm_wav_is_downmixed_to_mono(self) -> None:
        import numpy as np

        row = ctc.AudioRow(self.path, "x", "s", "e")
        samples = ctc._audio(row, 16000, np)
        self.assertEqual(samples.shape, (8,))
        self.assertTrue(np.all(samples > 0))

    def test_cli_matches_model_forge_argv_and_rejects_duration_overrun(self) -> None:
        args = ctc.parse_args([
            "--base", "/models/base", "--base-model-id", "org/wav2vec2", "--base-revision", "abc123",
            "--dataset", "/data/train.jsonl,/data/a.wav",
            "--dataset-id", "dataset", "--dataset-revision", "rev-1", "--dataset-split", "train",
            "--output", "/artifacts/adapter", "--work-dir", "/jobs/job-1",
            "--max-audio-seconds", "10", "--target-modules", "q_proj,v_proj",
            "--resume-from", "/jobs/job-1/audio-ctc-lora-checkpoints/step-00000001",
        ])
        self.assertEqual(args.max_audio_seconds, 10)
        self.assertEqual(args.target_modules, "q_proj,v_proj")
        self.assertTrue(args.resume_from.endswith("step-00000001"))

        import numpy as np

        long_path = Path(self.temp.name) / "long.wav"
        with wave.open(str(long_path), "wb") as writer:
            writer.setnchannels(1)
            writer.setsampwidth(2)
            writer.setframerate(16000)
            writer.writeframes(bytes(16000 * 2 * 2))
        row = ctc.AudioRow(long_path, "hello", "speaker", "environment")
        with self.assertRaisesRegex(ctc.TrainingError, "duration exceeds"):
            ctc._audio(row, 16000, np, max_audio_seconds=1)

    def test_unknown_or_invalid_vocab_ids_are_rejected(self) -> None:
        class Tokenizer:
            unk_token_id = 0

            def __init__(self, ids):
                self.ids = ids

            def get_vocab(self):
                return {"a": 0, "b": 1, "c": 2}

            def __call__(self, text, **kwargs):
                return {"input_ids": self.ids}

        class Processor:
            def __init__(self, ids):
                self.tokenizer = Tokenizer(ids)

        with self.assertRaisesRegex(ctc.TrainingError, "outside the processor vocabulary"):
            ctc.validate_vocab("?", Processor([0]))
        with self.assertRaisesRegex(ctc.TrainingError, "invalid processor vocabulary ID"):
            ctc.validate_vocab("?", Processor([9]))
        with self.assertRaisesRegex(ctc.TrainingError, "empty CTC target"):
            ctc.validate_vocab("?", Processor([]))


if __name__ == "__main__":
    unittest.main()
