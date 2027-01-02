"""Exercise alternate-take alignment, retry isolation and the remix contract."""

import json
from pathlib import Path
import shutil
from struct import pack
import subprocess
import tempfile
import unittest
from unittest.mock import patch
import wave

from episode import file_hash
from narration import align_take, measure_line_signal
from scene_audio import load_master, make_stem, rebuild_master, render


WORDS = [{"words": [{"word": " Watch", "start": .03, "end": .12},
                    {"word": " closely", "start": .13, "end": .23}]}]


def write_audio(path, samples):
    with wave.open(str(path), "wb") as audio:
        audio.setparams((1, 2, 24000, 0, "NONE", "not compressed"))
        audio.writeframes(pack("<h", 2000) * samples)


def make_inputs(root):
    variants = []
    for take, spoken_ms in (("base", 300), ("fast", 250)):
        name = take + ".wav"
        write_audio(root / name, 24000)
        controls = {"speed": 1} if take == "base" else {"direction": "Brisk and clear", "seed": 17}
        variants.append(dict(file=name, segments=[
            dict(line="first", text="Watch closely", start=0, end=spoken_ms / 1000,
                 pause_ms=150 if take == "base" else 20, provider={}, **controls),
            dict(line="second", text="Watch closely", start=.6, end=.9,
                 speed=1, pause_ms=0, provider={}),
        ]))
    path = root / "takes.json"
    path.write_text(json.dumps(variants))
    return path


class NarrationTests(unittest.TestCase):
    def test_signal_keeps_integer_pcm_widths_and_channels(self):
        for width in (1, 2, 3, 4):
            with self.subTest(width=width):
                full_scale = 1 << (8 * width - 1)
                bias = full_scale if width == 1 else 0

                def pcm_frame(values):
                    return b"".join((value + bias).to_bytes(width, "little", signed=width != 1)
                                    for value in values)

                # Preserve a sounding stereo channel and an isolated peak.
                pcm = pcm_frame((0, full_scale - 1)) + pcm_frame((0, -(full_scale // 4))) * 99
                measured = measure_line_signal(pcm, width, 2, 1000, 100)
                self.assertEqual(measured["longest_rail_run_frames"], 1)
                self.assertGreater(measured["loudest_50ms_rms_dbfs"], -13)
                with self.assertRaisesRegex(ValueError, "silent"):
                    measure_line_signal(pcm_frame((0, 0)) * 100, width, 2, 1000, 100)
                with self.assertRaisesRegex(ValueError, "clipping"):
                    measure_line_signal(pcm_frame((0, -full_scale)) * 4, width, 2, 1000, 4)

    def test_selected_signal_faults_refuse_before_transcription(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            takes = make_inputs(root)
            for fault, samples, error in (
                ("silent", [0] * 24000, "silent"),
                ("quiet", [25, -25] * 12000, "too quiet"),
                ("clipped", [32767] * 12 + [2000, -2000] * 11994, "clipping"),
                ("negative-rail", [-32768] * 12 + [2000, -2000] * 11994, "clipping"),
            ):
                with self.subTest(fault=fault):
                    with wave.open(str(root / "fast.wav"), "wb") as audio:
                        audio.setparams((1, 2, 24000, 0, "NONE", "not compressed"))
                        audio.writeframes(pack(f"<{len(samples)}h", *samples))
                    output = root / fault
                    with patch("narration.transcribe", return_value=WORDS) as transcribe:
                        with self.assertRaisesRegex(ValueError, error):
                            align_take(takes, "base.wav", output=output, alternates={"first": "fast.wav"})
                        transcribe.assert_not_called()
                    self.assertFalse(output.exists())

    def test_picture_locked_take_rejects_overrun_before_alignment(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            takes = make_inputs(root)
            placement = {"first": {"at": 1.0, "until": 1.26},
                         "second": {"at": 2.0, "until": 2.35}}
            with patch("narration.transcribe") as transcribe:
                with self.assertRaisesRegex(ValueError, "exceeds the picture window"):
                    align_take(takes, "base.wav", output=root / "overrun", timeline=placement)
                transcribe.assert_not_called()
            self.assertFalse((root / "overrun").exists())
            with patch("narration.transcribe", return_value=WORDS):
                beats = align_take(takes, "base.wav", output=root / "edit", timeline=placement,
                                   alternates={"first": "fast.wav"})
            self.assertEqual([beat["at"] for beat in beats], [1, 2])
            self.assertEqual(beats[0]["until"], 1.26)

    def test_external_direction_take_retains_picture_line_identity(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            base = make_inputs(root)
            external = root / "direction.json"
            external.write_text(json.dumps([dict(file="fast.wav", segments=[
                dict(line="other-source-id", text="Watch closely", start=0, end=.25,
                     direction="Speak softly", spoken_text="Watch close-lee",
                     pronunciations={"closely": "close-lee"}, provider=dict(provider_id="directed-trial")),
            ])]))
            selected = {"first": (external, "fast.wav", "other-source-id")}
            with patch("narration.transcribe", return_value=WORDS):
                beats = align_take(base, "base.wav", output=root / "edit",
                                   external_alternates=selected)
            self.assertEqual(beats[0]["id"], "first")
            self.assertEqual(beats[0]["direction"], "Speak softly")
            self.assertEqual(beats[0]["spoken_text"], "Watch close-lee")
            self.assertEqual(beats[0]["pronunciations"], {"closely": "close-lee"})
            self.assertEqual(beats[0]["text"], "Watch closely")
            self.assertEqual([cue["text"] for cue in beats[0]["cues"]], ["Watch closely"])
            self.assertEqual(beats[0]["alternate_source"], {
                "line": "other-source-id", "receipt_sha256": file_hash(external),
                "take_sha256": file_hash(root / "fast.wav"),
            })
            self.assertAlmostEqual(beats[1]["at"], .4)
            with patch("narration.transcribe") as transcribe:
                with self.assertRaisesRegex(ValueError, "same approved text"):
                    align_take(base, "base.wav", output=root / "rejected", external_alternates={
                        "first": (external, "fast.wav", "missing"),
                    })
                transcribe.assert_not_called()
            self.assertFalse((root / "rejected").exists())

    def test_failed_alignment_can_retry_without_replacing_another_edit(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            receipts = make_inputs(root)
            baseline = root / "baseline"
            alternate = root / "alternate"
            with patch("narration.transcribe", return_value=WORDS):
                align_take(receipts, "base.wav", output=baseline)
            original = file_hash(baseline / "beats.json")
            with patch("narration.transcribe", side_effect=[WORDS, subprocess.CalledProcessError(1, "curl")]):
                with self.assertRaises(subprocess.CalledProcessError):
                    align_take(receipts, "base.wav", output=alternate)
            self.assertFalse(alternate.exists())
            self.assertEqual(file_hash(baseline / "beats.json"), original)
            with patch("narration.transcribe", return_value=WORDS):
                revised = align_take(receipts, "base.wav", output=alternate,
                                     alternates={"first": "fast.wav"})
            self.assertEqual(revised[0]["take"], "fast.wav")
            self.assertEqual(revised[0]["direction"], "Brisk and clear")
            self.assertEqual(revised[0]["seed"], 17)
            self.assertNotIn("speed", revised[0])
            self.assertAlmostEqual(revised[1]["at"], .4)
            with self.assertRaises(FileExistsError):
                align_take(receipts, "base.wav", output=alternate)
            self.assertEqual(file_hash(baseline / "beats.json"), original)


@unittest.skipUnless(shutil.which("ffmpeg"), "FFmpeg is required to mix audio")
class SceneAudioTests(unittest.TestCase):
    def test_scene_checks_physical_wave_clock_even_when_hash_matches(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            takes = make_inputs(root)
            with patch("narration.transcribe", return_value=WORDS):
                align_take(takes, "base.wav", output=root / "edit")
            recipe = root / "scene.json"
            recipe.write_text(json.dumps(dict(schema="vrooli.media.scene-audio/v1", duration=1.2,
                                               beats="edit/beats.json")))
            bundle = root / "bundle"
            original = render(recipe, bundle)
            mix = bundle / "mix.json"
            candidate = bundle / "replacement.wav"
            for name, sample_rate, channels, count in (
                ("short", 48000, 2, 57599),
                ("wrong sample rate", 24000, 2, 57600),
                ("mono", 48000, 1, 57600),
                ("truncated data", 48000, 2, 57600),
            ):
                with self.subTest(name=name):
                    with wave.open(str(candidate), "wb") as audio:
                        audio.setparams((channels, 2, sample_rate, 0, "NONE", "not compressed"))
                        audio.writeframes(bytes(count * channels * 2))
                    if name == "truncated data":
                        with candidate.open("r+b") as data:
                            data.truncate(candidate.stat().st_size - 1)
                    entry = dict(file=candidate.name, sha256=file_hash(candidate))
                    mix.write_text(json.dumps(original | {"master": entry}))
                    with self.assertRaisesRegex(ValueError, "Scene audio master waveform"):
                        load_master(mix, 1.2)
                    mix.write_text(json.dumps(original | {"stems": {"dialogue": entry}}))
                    with self.assertRaisesRegex(ValueError, "Scene audio dialogue waveform"):
                        rebuild_master(mix, root / "rejected.wav")
                    self.assertFalse((root / "rejected.wav").exists())

    def test_scene_receipt_records_render_wall_time(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            takes = make_inputs(root)
            with patch("narration.transcribe", return_value=WORDS):
                align_take(takes, "base.wav", output=root / "edit")
            recipe = root / "scene.json"
            recipe.write_text(json.dumps(dict(schema="vrooli.media.scene-audio/v1", duration=1.2,
                                               beats="edit/beats.json")))
            render(recipe, root / "bundle")
            stamp = json.loads((root / "bundle/mix.json").read_text())["render"]
            self.assertEqual(stamp["tool"], "media-production/scene_audio.py")
            self.assertEqual(stamp["output_seconds"], 1.2)
            self.assertEqual(stamp["outputs"], ["mix.wav"])
            self.assertGreater(stamp["wall_s"], 0)
            self.assertLessEqual(stamp["started_at"], stamp["finished_at"])
            self.assertTrue(stamp["started_at"].endswith("Z"))

    def test_scene_refuses_caption_escapes_and_copy_drift(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            takes = make_inputs(root)
            with patch("narration.transcribe", return_value=WORDS):
                align_take(takes, "base.wav", output=root / "edit")
            beats_path = root / "edit/beats.json"
            recipe = root / "scene.json"
            recipe.write_text(json.dumps(dict(schema="vrooli.media.scene-audio/v1", duration=1.2,
                                               beats="edit/beats.json")))
            valid = root / "valid"
            render(recipe, valid)
            receipt_path = valid / "mix.json"
            original_receipt = receipt_path.read_text()
            for name, make_invalid, error in (
                ("crosses line end", lambda cue: cue.update(end=.4), "Caption timing"),
                ("starts before line", lambda cue: cue.update(start=-.1), "Caption timing"),
                ("zero length", lambda cue: cue.update(end=cue["start"]), "Caption timing"),
                ("loses approved punctuation", lambda cue: cue.update(text="Watch closely!"), "approved narration"),
            ):
                with self.subTest(name=name):
                    receipt = json.loads(original_receipt)
                    make_invalid(receipt["dialogue"][0]["cues"][0])
                    receipt_path.write_text(json.dumps(receipt))
                    beats_path.write_text(json.dumps(receipt["dialogue"]))
                    with self.assertRaisesRegex(ValueError, error):
                        load_master(receipt_path, 1.2)
                    with self.assertRaisesRegex(ValueError, error):
                        render(recipe, root / "rejected")
                    self.assertFalse((root / "rejected").exists())

    def test_seeded_edit_preserves_dry_dialogue_and_checks_master_identity(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            receipts = make_inputs(root)
            with patch("narration.transcribe", return_value=WORDS):
                align_take(receipts, "base.wav", output=root / "edit")
            recipe = root / "scene.json"
            recipe.write_text(json.dumps(dict(
                schema="vrooli.media.scene-audio/v1", duration=1.2, beats="edit/beats.json",
                tracks={"ambience": dict(procedural="wind", seed=3, gain_db=-28, fade_out=.1,
                                         stereo_width=.55, movement=.3,
                                         provenance="Synthetic fixture.")}
            )))
            first = render(recipe, root / "first")
            second = render(recipe, root / "second")
            # The render block is an observation of this run; everything else is the mix's identity.
            self.assertEqual({k: v for k, v in first.items() if k != "render"},
                             {k: v for k, v in second.items() if k != "render"})
            self.assertEqual(first["frames"], 57600)
            for item in [*first["stems"].values(), first["master"]]:
                path = root / "first" / item["file"]
                self.assertEqual(file_hash(path), item["sha256"])
            path, dialogue = load_master(root / "first/mix.json", 1.2)
            self.assertEqual(len(dialogue), 2)
            rebuilt = root / "rebuilt.wav"
            rebuild_master(root / "first/mix.json", rebuilt)
            self.assertEqual(file_hash(rebuilt), first["master"]["sha256"])
            with (root / "second/ambience.wav").open("ab") as ambience:
                ambience.write(b"tampered")
            with self.assertRaisesRegex(ValueError, "stem differs from its receipt: ambience"):
                rebuild_master(root / "second/mix.json", root / "invalid.wav")
            self.assertFalse((root / "invalid.wav").exists())
            with self.assertRaisesRegex(ValueError, "picture duration"):
                load_master(root / "first/mix.json", 1)
            with path.open("ab") as master:
                master.write(b"tampered")
            with self.assertRaisesRegex(ValueError, "differs from its receipt"):
                load_master(root / "first/mix.json", 1.2)
            write_audio(root / "edit/line-01.wav", 100)
            with self.assertRaisesRegex(ValueError, "Aligned audio differs"):
                render(recipe, root / "rejected")
            self.assertFalse((root / "rejected").exists())

    def test_stereo_and_movement_controls_are_bounded_and_seeded(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            controls = dict(procedural="fan", seed=7, gain_db=-24, stereo_width=.65,
                            movement=.3, provenance="Synthetic fixture.")
            first = make_stem("ambience", controls, root, 24000, root / "first.wav")
            second = make_stem("ambience", controls | {"seed": 8}, root, 24000, root / "second.wav")
            self.assertNotEqual(first["sha256"], second["sha256"])
            with wave.open(str(root / "first.wav"), "rb") as track:
                audio = track.readframes(track.getnframes())
                self.assertEqual(track.getnframes(), 24000)
            self.assertTrue(any(audio[i:i+3] != audio[i+3:i+6] for i in range(0, len(audio), 6)))
            with self.assertRaisesRegex(ValueError, "movement must be between zero and one"):
                make_stem("ambience", controls | {"movement": 1.1}, root, 24000, root / "invalid.wav")


if __name__ == "__main__":
    unittest.main()
