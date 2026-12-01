"""Regression checks for caption alignment and vertical edit timing."""

from pathlib import Path
import tempfile
import unittest

from board_rehearsal import rehearse
from chicken_ca import steps
from short_narration import align
from vertical_edit import compile_captions, scene_caption_placements, shot_frames


class CaptionTests(unittest.TestCase):
    def test_whisper_pieces_do_not_turn_into_extra_words(self):
        segments = [{"words": [
            {"word": " She", "start": .2, "end": .4},
            {"word": "'s", "start": .4, "end": .5},
            {"word": " building", "start": .5, "end": .8},
            {"word": " a", "start": .8, "end": .9},
            {"word": " round", "start": .9, "end": 1.1},
            {"word": "about", "start": 1.1, "end": 1.3},
            {"word": ".", "start": 1.3, "end": 1.4},
        ]}]
        cues = align("She's building a roundabout.", segments, 1.5,
                     [["She's", "building"], ["a", "roundabout."]])
        self.assertEqual([cue["text"] for cue in cues],
                         ["She's building", "a roundabout."])
        self.assertLessEqual(cues[0]["end"], cues[1]["start"])
        self.assertGreater(cues[1]["end"], 1.3)

    def test_number_spelling_preserves_the_script(self):
        cue = align("Every one hundred and four moves.", [{"words": [
            {"word": " Every", "start": .1, "end": .3},
            {"word": " 104", "start": .3, "end": 1.0},
            {"word": " moves", "start": 1.0, "end": 1.2},
        ]}], 1.3)
        self.assertIn("one hundred and four", " ".join(item["text"] for item in cue))

    def test_caption_stays_in_the_vertical_picture(self):
        beat = {"id": "hook", "duration": 1.2,
                "cues": [{"start": .1, "end": 1.1, "text": "A chicken."}]}
        with tempfile.TemporaryDirectory() as directory:
            out = Path(directory)
            compile_captions([(beat, {"at": .2, "style": "emphasis", "caption_y": 350})],
                             out, 2)
            self.assertIn(r"{\pos(510,350)}A chicken.", (out / "captions.ass").read_text())
            self.assertIn("00:00:00,300 --> 00:00:01,300", (out / "captions.srt").read_text())
            with self.assertRaisesRegex(ValueError, "Invalid caption placement"):
                compile_captions([(beat, {"at": 0, "caption_y": 1810})], out, 2)

    def test_scene_audio_renders_authored_caption_styles_without_moving_audio(self):
        beat = {"id": "hook", "at": .2, "duration": 1.2,
                "cues": [{"start": .1, "end": 1.1, "text": "A chicken."}]}
        authored = {"beat": "hook", "at": .2, "style": "emphasis", "caption_y": 355}
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory)
            compile_captions(scene_caption_placements([beat], [authored]), output, 2)
            ass = (output / "captions.ass").read_text()
            self.assertIn(r"emphasis,,0,0,0,,{\pos(510,355)}A chicken.", ass)
            self.assertIn("00:00:00,300 --> 00:00:01,300", (output / "captions.srt").read_text())
            with self.assertRaisesRegex(ValueError, "differs from scene audio timing"):
                list(scene_caption_placements([beat], [dict(authored, at=.35)]))

    def test_callouts_render_over_picture_in_a_separate_layer(self):
        with tempfile.TemporaryDirectory() as directory:
            out = Path(directory)
            cue = {"start": .3, "end": 1.2, "text": "1   TURN"}
            compile_captions([], out, 2, [cue])
            self.assertIn(r"{\pos(510,350)}1   TURN", (out / "captions.ass").read_text())
            self.assertEqual("", (out / "captions.srt").read_text().strip())
            with self.assertRaisesRegex(ValueError, "safe region"):
                compile_captions([], out, 2, [dict(cue, y=1700)])

    def test_projected_graphics_render_below_dialogue(self):
        beat = {"id": "turn", "duration": 1, "cues": [{"start": .1, "end": .8, "text": "Turn."}]}
        cue = {"start": .2, "end": .8, "kind": "arrow", "points": [[100, 100], [150, 100]]}
        with tempfile.TemporaryDirectory() as directory:
            out = Path(directory)
            compile_captions([(beat, {"at": 0})], out, 2, graphics=[cue])
            ass = (out / "captions.ass").read_text()
            self.assertIn(r"{\an7\pos(0,0)\p1", ass)
            self.assertIn("Dialogue: 2,", ass)
            with self.assertRaisesRegex(ValueError, "zero-length"):
                compile_captions([], out, 2, graphics=[dict(cue, points=[[0, 0], [0, 0]])])

    def test_edit_rejects_fractional_frames(self):
        self.assertEqual(shot_frames({"duration": 1.1}), 33)
        with self.assertRaisesRegex(ValueError, "align"):
            shot_frames({"duration": 1.01})


class BoardTests(unittest.TestCase):
    def test_single_actor_keeps_the_original_four_turn_loop(self):
        self.assertEqual(list(steps(4)), [
            ((0, 0), False, -90, (1, 0)),
            ((1, 0), False, 0, (1, 1)),
            ((1, 1), False, 90, (0, 1)),
            ((0, 1), False, 180, (0, 0)),
        ])

    def test_adjacent_hens_share_tiles_and_return_to_initial_state(self):
        result = rehearse(((0, 0, 0), (1, 0, 0)), 56, {56})
        encounter = result["first_cross_read"]
        self.assertEqual((encounter["turn"], encounter["tile"], encounter["destination"]),
                         (3, (1, 0), (1, -1)))
        self.assertTrue(encounter["was_dark"])
        final = result["checkpoints"][0]
        self.assertEqual(final["actors"], [[0, 0, 180], [1, 0, 180]])
        self.assertEqual(final["dark_tiles"], [])


if __name__ == "__main__":
    unittest.main()
