import json
import math
import struct
import subprocess
import sys
import tempfile
import unittest
import wave
from pathlib import Path
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import timed_speech


class TimedSpeechTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.output = Path(tmp.name)
        self.line = {"id": "lead", "voice": "voice.feminine.warm", "text": "synthetic fixture",
                     "target_start": 0, "target_end": 1, "emotion": "excited", "energy": "high"}
        self.script = {"lines": [self.line]}
        self.metadata = {"provider_tier": "PROVIDER_TIER_LOCAL", "model_id": "kokoro-82m-v1.0",
                         "provider_id": "kokoro-tts", "voice_used": "af_bella", "latency_ms": 20}
        self.frames = 16000
        self.amplitude = 5000

    def synthesize(self, line, out, cli, speed, timeout):
        with wave.open(str(out), "wb") as wav:
            wav.setparams((1, 2, 16000, 0, "NONE", ""))
            wav.writeframes(b"".join(struct.pack("<h", int(self.amplitude * math.sin(2*math.pi*220*i/16000)))
                                     for i in range(round(self.frames / speed))))
        return self.metadata

    def render(self, **kwargs):
        with patch.object(timed_speech, "synthesize", self.synthesize):
            return timed_speech.render(self.script, self.output, "audio-tools", 2, .65, .82, 10, **kwargs)

    def test_local_route_carries_direction(self):
        fake = subprocess.CompletedProcess([], 0, json.dumps(self.metadata))
        with patch("subprocess.run", return_value=fake) as run:
            timed_speech.synthesize(self.line, self.output / "test.wav", "audio-tools", 1, 30)
        args = run.call_args.args[0]
        self.assertIn("--local-only", args)
        for key in ("voice", "emotion", "energy"):
            self.assertEqual(args[args.index("--" + key) + 1], self.line[key])

    def test_frame_exact_fit_and_preserve_picture_gap(self):
        # A single sample past the line end cannot round down into "fits".
        self.frames += 1
        self.script["lines"].append(dict(self.line, id="reply", target_start=1.25, target_end=2.25))
        receipt = self.render()
        self.assertTrue(receipt["all_fit"])
        self.assertIsNone(receipt["defect_floor_passed"])
        self.assertEqual(len(receipt["segments"][0]["attempts"]), 2)
        self.assertNotIn(self.line["text"], json.dumps(receipt))
        with wave.open(str(self.output / "timeline.wav"), "rb") as wav:
            self.assertEqual(wav.getnframes(), 36000)
            wav.setpos(16000)
            self.assertEqual(wav.readframes(4000), bytes(8000))

    def test_unreachable_windows_cannot_pass(self):
        root = self.output
        for self.frames, reason in ((1000, "underfill"), (50000, "overrun")):
            self.output = root / reason
            receipt = self.render()
            self.assertFalse(receipt["all_fit"])
            self.assertEqual(receipt["failed"][0]["reason"], reason)
            self.assertFalse((self.output / "timeline.wav").exists())

    def test_silence_and_unexpected_provider_or_voice_fail(self):
        self.amplitude = 0
        with self.assertRaisesRegex(ValueError, "silent"):
            self.render()
        self.output = self.output / "voice"
        self.amplitude = 5000
        self.line["expect"] = {"voice_used": "am_adam"}
        with self.assertRaisesRegex(ValueError, "requested route"):
            self.render()
        self.output = self.output / "tier"
        self.metadata["provider_tier"] = "PROVIDER_TIER_BYOK"
        with self.assertRaisesRegex(ValueError, "local provider"):
            self.render()

    def test_does_not_overwrite_another_run(self):
        self.line.update(target_start=5, target_end=6)
        receipt = self.render()
        timeline = self.output / "timeline.wav"
        with wave.open(str(timeline), "rb") as wav:
            self.assertEqual(wav.getnframes(), 96000)
            self.assertEqual(wav.readframes(80000), bytes(160000))
        with self.assertRaises(FileExistsError):
            self.render()
        self.assertEqual(timed_speech.sha256(timeline), receipt["timeline"]["sha256"])

    def test_attempts_must_use_the_same_voice(self):
        self.frames = 18000
        def synth(*args):
            metadata = self.synthesize(*args)
            return dict(metadata, voice_used="am_adam" if args[3] > 1 else "af_bella")
        with patch.object(timed_speech, "synthesize", synth):
            with self.assertRaisesRegex(ValueError, "switched"):
                timed_speech.render(self.script, self.output, "audio-tools", 2, .65, .82, 10)

    def test_invalid_inputs_fail_before_synthesis(self):
        for overrides in ({"id": "../bad"}, {"voice": " "}, {"speed": math.nan}, {"expect": {"model": "x"}}):
            self.script = {"lines": [dict(self.line, **overrides)]}
            with self.assertRaises(ValueError):
                self.render()
        self.assertFalse((self.output / "lines").exists())

    def test_floor_failure_keeps_measurements_without_publishing_timeline(self):
        def evaluate(args, **_):
            record = json.loads(Path(args[-1]).read_text())
            self.assertEqual(record["audio_sha256"], timed_speech.sha256(Path(record["audio_path"])))
            self.assertEqual(record["route_id"], self.metadata["model_id"])
            record["result"] = {"passed": False, "readings": [{"metric": "rms_dbfs", "passed": False}]}
            return subprocess.CompletedProcess(args, 0, json.dumps(record))

        with patch("subprocess.run", side_effect=evaluate):
            receipt = self.render(evidence="evidence")
        self.assertTrue(receipt["all_fit"])
        self.assertFalse(receipt["defect_floor_passed"])
        self.assertFalse((self.output / "timeline.wav").exists())


if __name__ == "__main__":
    unittest.main()
