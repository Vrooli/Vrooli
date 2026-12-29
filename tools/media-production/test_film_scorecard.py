import contextlib
from datetime import datetime
import io
import json
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import types
import unittest
from unittest.mock import patch

import film_scorecard as fs

BENCHMARK_FIXTURE = """# Video quality and production benchmark

| Shared dimension | Evidence an exceptional cut supplies |
|---|---|
| Promise, story and ending | A cold viewer can say why to keep watching. |
| Voice and sound | Clean dialogue and controlled music. |

| Lane | Distinctive tests |
|---|---|
| Animated or mathematical explainer | Show the problem before the machinery. |
| Generated and hybrid | Check identity and motion. |

4. Use calibrated 1–10 anchors only for dimensions supported by the critic configuration. Record unknown where evidence is insufficient.
"""


def segments(*words):
    """Whisper verbose_json segments, one word per segment as narration.transcribe requests them."""
    return [{"text": f" {w}", "words": [{"word": f" {w.rstrip('.')}", "start": s, "end": e, "probability": p},
                                        *([{"word": ".", "start": e, "end": e}] if w.endswith(".") else [])]}
            for w, s, e, p in (word + (0.9,) * (len(word) == 3) for word in words)]


SPOKEN = segments(("Watch", 0.2, 0.5), ("the", 0.5, 0.6), ("square.", 0.6, 1.0),
                  ("Now", 6.2, 6.5), ("it", 6.5, 6.6), ("turns.", 6.6, 7.0, 0.55))


def critic_answer(**changes):
    answer = {
        "brief": fs.CRITIC_BRIEF,
        "critic_id": "test-critic",
        "lane": "Generated and hybrid",
        "cold_viewer": {key: "An answer." for key in fs.COLD_QUESTIONS},
        "dimensions": {"promise-story-and-ending": {"score": 6, "evidence": "Clear rule."},
                       "voice-and-sound": {"score": 4.5, "evidence": "Thin mix."}},
        "overall": 5,
        "defects": [{"at": "0:03.0", "dimension": "voice-and-sound", "severity": "major",
                     "observation": "Silence over the still.", "fix": "Score the still."},
                    {"at": [6.0, 7.0], "dimension": "promise-story-and-ending", "severity": "minor",
                     "observation": "Ending is abrupt.", "fix": "Hold the last frame."}],
        "could_not_take_in": [],
        "ten_has": "A payoff.",
    }
    answer.update(changes)
    return answer


class Parsing(unittest.TestCase):
    def test_unusual_caption_tracks_parse_without_failing(self):
        srt = "﻿1\r\n00:00:01,000 --> 00:00:02,500\r\n<i>Hello</i> there\r\n\r\ngarbage block\r\n\r\n" \
              "3\r\n00:00:03.000 --> 00:00:04.000\r\n{\\an8}Second\r\n"
        cues, skipped = fs.parse_cues(srt, "srt")
        self.assertEqual([(c["start"], c["end"], c["text"]) for c in cues], [(1.0, 2.5, "Hello there"), (3.0, 4.0, "Second")])
        self.assertEqual(skipped, {"no timing line": 1})

        vtt = "WEBVTT\n\nNOTE a comment\n\nintro\n00:01.000 --> 00:02.000 align:start\nShort hours\n"
        self.assertEqual(fs.parse_cues(vtt, "vtt")[0], [{"start": 1.0, "end": 2.0, "text": "Short hours"}])

        ass = ("[Events]\nDialogue: 0,0:00:01.00,0:00:02.00,dialogue,,0,0,0,,{\\p1}m 0 0 l 10 10\n"
               "Dialogue: 2,0:00:02.50,0:00:03.00,emphasis,,0,0,0,,{\\pos(5,5)}Turn, then\\Nstep\n"
               "Dialogue: broken\n")
        cues, skipped = fs.parse_cues(ass, "ass")
        self.assertEqual(cues, [{"start": 2.5, "end": 3.0, "text": "Turn, then step"}])
        self.assertEqual(skipped, {"vector drawing": 1, "malformed dialogue line": 1})

    def test_script_lines_from_each_script_shape(self):
        with tempfile.TemporaryDirectory() as tmp:
            tmp = Path(tmp)
            (tmp / "a.md").write_text("# Title\n\nPremise prose.\n\n| ID | Voice | Line | Play |\n| --- | --- | --- | --- |\n"
                                      "| hook | June | In this town. | urgent |\n| two | Eli | Don't. | whisper |\n")
            (tmp / "b.json").write_text(json.dumps([["hook", "This chicken | can build a road."], ["end", "Done."]]))
            (tmp / "c.json").write_text(json.dumps({"beats": [{"id": 1, "text": "One."}, {"id": 2, "line": "Two."}]}))
            (tmp / "d.txt").write_text("First line.\n\nSecond line.\n")
            self.assertEqual(fs.script_lines(tmp / "a.md"), ["In this town.", "Don't."])
            self.assertEqual(fs.script_lines(tmp / "b.json"), ["This chicken can build a road.", "Done."])
            self.assertEqual(fs.script_lines(tmp / "c.json"), ["One.", "Two."])
            self.assertEqual(fs.script_lines(tmp / "d.txt"), ["First line.", "Second line."])

    def test_speech_against_script_counts_errors_missing_and_extra_lines(self):
        words = [dict(word=w, start=float(i), end=i + 0.5) for i, w in enumerate(
            "the pattern repeats every 104 moves and then some words nobody wrote".split())]
        result = fs.against_script(["The pattern repeats every one hundred and four moves.", "A line never spoken here."], words)
        self.assertEqual(result["missing_lines"], ["A line never spoken here."])
        self.assertEqual(result["extra_lines"], [{"at": 6.0, "text": "and then some words nobody wrote"}])
        # 9 script words match; the 5 unspoken words are substituted by 5 of the 6 extra words, plus 1 insertion.
        self.assertEqual(result["script_words"], 14)
        self.assertEqual(result["word_error_rate"], round(6 / 14, 4))

    def test_frame_set_is_bounded_and_keeps_the_floor(self):
        duration = 600.0
        busy = [dict(shot=n + 1, start=2.0 * n, end=2.0 * n + 2, length_s=2.0) for n in range(300)]
        cues = [dict(start=1.5 * n, end=1.5 * n + 1, text="x") for n in range(400)]
        frames, floor = fs.select_frames(duration, busy, cues)
        times = [f["at"] for f in frames]
        self.assertEqual(len(frames), 120)
        self.assertEqual(floor, 10.0)
        self.assertEqual(times[0], 0.0)
        self.assertGreater(times[-1], 599)
        self.assertLessEqual(max(b - a for a, b in zip(times, times[1:])), 1.5 * floor)
        calm = [dict(shot=1, start=0.0, end=duration, length_s=duration)]
        frames, _ = fs.select_frames(duration, calm, [])
        self.assertTrue(60 <= len(frames) <= 120)
        self.assertEqual(frames[0]["reasons"][0], "first")
        self.assertIn("midpoint", {r for f in frames for r in f["reasons"]})

    def test_caption_timing_is_measured_from_each_cue_first_word(self):
        words = [dict(word=w, start=s, end=s + 0.3) for w, s in
                 (("watch", 1.0), ("the", 1.3), ("square", 1.6), ("now", 5.0), ("it", 5.3), ("turns", 5.6))]
        cues = [dict(start=1.0, end=2.0, text="Watch the square"), dict(start=4.2, end=6.0, text="Now it turns"),
                dict(start=7.0, end=8.0, text="On-screen label")]
        checks = fs.caption_checks(cues, words, 10.0)["speech_timing"]
        self.assertEqual(checks["early_count"], 1)
        self.assertEqual(checks["early"][0]["by_s"], 0.8)
        self.assertEqual(checks["cues_not_heard"], [{"at": 7.0, "text": "On-screen label"}])

    def test_sound_bed_compares_speech_with_real_pauses(self):
        words = [dict(word="one", start=1.0, end=1.5), dict(word="two", start=4.0, end=4.5)]
        momentary = [(t / 10, -18.0 if 1.0 <= t / 10 <= 1.8 or 4.0 <= t / 10 <= 4.8 else -38.0) for t in range(60)]
        bed = fs.sound_bed(momentary, words)
        self.assertEqual((bed["speech_median_lufs"], bed["pause_sound_median_lufs"], bed["speech_over_bed_lu"]),
                         (-18.0, -38.0, 20.0))
        self.assertEqual(bed["pause_with_sound_share"], 1.0)
        silent = [(t, -70.0 if m == -38.0 else m) for t, m in momentary]
        self.assertEqual(fs.sound_bed(silent, words)["pause_with_sound_share"], 0.0)
        self.assertIsNone(fs.sound_bed(momentary, []))

    def test_brief_fields_from_json_and_markdown(self):
        with tempfile.TemporaryDirectory() as tmp:
            md, js = Path(tmp) / "b.md", Path(tmp) / "b.json"
            md.write_text("# Brief\n\nAudience: curious teenagers on phones\n\n## Purpose\nTeach one rule.\n")
            js.write_text(json.dumps({"voice_and_audience": "Adults", "promise": "A twist"}))
            self.assertEqual(fs.brief_fields(md), {"audience": "curious teenagers on phones", "purpose": "Teach one rule."})
            self.assertEqual(fs.brief_fields(js), {"audience": "Adults", "purpose": "A twist"})


@unittest.skipUnless(shutil.which("ffmpeg") and shutil.which("ffprobe"), "needs ffmpeg")
class Build(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.tmp = tempfile.TemporaryDirectory()
        root = Path(cls.tmp.name)
        cls.home = root / "home"
        benchmark = cls.home / fs.BENCHMARK
        benchmark.parent.mkdir(parents=True)
        benchmark.write_text(BENCHMARK_FIXTURE)
        srt = root / "captions.srt"
        srt.write_text("1\n00:00:00,200 --> 00:00:01,000\nWatch the square.\n\n2\n00:00:05,400 --> 00:00:07,000\nNow it turns.\n")
        cls.cut = root / "secret-film-name.mp4"
        # 3 s moving pattern, 3 s still red card, 3 s other moving pattern; tone, 2.5 s silence, tone.
        subprocess.run([
            "ffmpeg", "-v", "error", "-y",
            "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25:duration=3",
            "-f", "lavfi", "-i", "color=c=red:size=320x240:rate=25:duration=3",
            "-f", "lavfi", "-i", "testsrc=size=320x240:rate=25:duration=3",
            "-f", "lavfi", "-i", "sine=frequency=440:duration=9:sample_rate=48000",
            "-i", str(srt),
            "-filter_complex", "[0:v][1:v][2:v]concat=n=3:v=1:a=0,format=yuv420p[v];"
                               "[3:a]volume='if(between(t,3.2,5.7),0,0.5)':eval=frame[a]",
            "-map", "[v]", "-map", "[a]", "-map", "4:s", "-c:v", "libx264", "-c:a", "aac", "-c:s", "mov_text",
            str(cls.cut)], check=True)
        cls.out = root / "card"
        with patch("film_scorecard.transcribe", return_value=SPOKEN):
            cls.card = fs.build(cls.cut, cls.out, runtime_home=cls.home)

    @classmethod
    def tearDownClass(cls):
        cls.tmp.cleanup()

    def test_machine_parts(self):
        m = self.card["machine"]
        self.assertAlmostEqual(m["format"]["duration_s"], 9.0, delta=0.1)
        self.assertEqual((m["format"]["width"], m["format"]["height"], m["format"]["aspect"]), (320, 240, "4:3"))
        self.assertEqual(m["format"]["subtitle_streams"], ["mov_text"])
        starts = [s["start"] for s in m["picture"]["shots"]]
        self.assertEqual(len(starts), 3)
        self.assertAlmostEqual(starts[1], 3.0, delta=0.1)
        self.assertAlmostEqual(starts[2], 6.0, delta=0.1)
        self.assertEqual(m["picture"]["shots"][1]["motion"], "still")
        self.assertTrue(any(2.9 < a < 3.6 for a, _ in m["picture"]["frozen"]))
        self.assertTrue(any(3.0 < a < 3.5 and 5.5 < b < 6.0 for a, b in m["sound"]["silences"]))
        self.assertIsNotNone(m["sound"]["integrated_lufs"])
        self.assertEqual(m["speech"]["state"], "known")
        self.assertEqual(m["captions"]["source"], "embedded")
        self.assertEqual(m["captions"]["cues"], 2)
        self.assertEqual(m["captions"]["speech_timing"]["text_agreement"], 1.0)
        self.assertEqual(self.card["critic"], None)
        self.assertFalse((self.out / "transcript.whisper.json").exists())  # transcribe was mocked

    def test_packet_is_readable_and_anonymous(self):
        packet = self.out / "packet"
        sheets = sorted((packet / "sheets").glob("sheet-*.jpg"))
        self.assertEqual([str(s.relative_to(self.out)) for s in sheets], self.card["frames"]["sheets"])
        motion = self.card["frames"]["motion"]
        self.assertEqual(motion["sheets"], ["packet/sheets/motion-01.jpg"])
        self.assertTrue(motion["windows"])
        for window in motion["windows"]:   # never across the cuts at 3 s and 6 s, never on the still card
            self.assertTrue(window["start"] + 1.0 <= 2.8 or window["start"] >= 6.2, window)
        self.assertIn("motion strips", (packet / "README.md").read_text())
        transcript = (packet / "transcript.md").read_text()
        self.assertRegex(transcript, r"-- 0:03\.0 shot 2 .* motion still")
        self.assertIn("[0:00.2] Watch the square.", transcript)
        self.assertIn("Now it turns.(?)", transcript)
        self.assertIn("picture held still", transcript)
        for path in packet.rglob("*.md"):
            text = path.read_text()
            self.assertNotIn("secret-film-name", text)
            self.assertNotIn(str(self.out.parent), text)
        reasons = {r for f in self.card["frames"]["items"] for r in f["reasons"]}
        self.assertTrue({"first", "last", "cut", "floor"} <= reasons)

    def test_whisper_unavailable_leaves_the_rest_running(self):
        out = Path(self.tmp.name) / "no-whisper"
        with patch("film_scorecard.transcribe", side_effect=subprocess.CalledProcessError(7, "curl")):
            card = fs.build(self.cut, out, runtime_home=self.home)
        self.assertEqual(card["machine"]["speech"]["state"], "unknown")
        self.assertIn("transcript unknown", " ".join(f["finding"] for f in card["machine"]["findings"]))
        self.assertEqual(card["machine"]["captions"]["speech_timing"], "unknown: no transcript")
        self.assertTrue(list((out / "packet/sheets").glob("*.jpg")))
        with self.assertRaises(FileExistsError):
            fs.build(self.cut, out, runtime_home=self.home)

    def test_previous_version_gets_its_own_packet_and_a_required_comparison(self):
        out = Path(self.tmp.name) / "with-previous"
        with patch("film_scorecard.transcribe", return_value=SPOKEN):
            card = fs.build(self.cut, out, previous=self.cut, runtime_home=self.home)
        self.assertEqual([o["role"] for o in card["compared"]], ["previous"])
        self.assertTrue(list((out / "packet/previous/sheets").glob("sheet-*.jpg")))
        self.assertIn("`previous/`", (out / "packet/README.md").read_text())
        self.assertIn("the best kept version", fs.critic_brief(out))
        self.assertIn("previous", fs.critic_template(card))
        with self.assertRaisesRegex(fs.ScorecardError, "previous.result"):
            fs.validate_critic(critic_answer(), card)
        fs.validate_critic(critic_answer(previous={"result": "lose", "why": "Weaker ending."}), card)

    def test_critic_brief_fills_the_shared_critic_brief(self):
        brief = fs.critic_brief(self.out, answer=Path(self.tmp.name) / "answer.json")
        shared = fs.shared_critic_text()
        for sentence in ("You did not make it and owe its maker nothing.", "Name any part you could not take in and score it 1."):
            self.assertIn(sentence, shared)
            self.assertIn(sentence, brief)
        filled_header = brief.split("## Film-packet notes")[0]
        for unresolved in ("<artifact and exact version>", "<tier and paths>", "<rubric path>",
                           "<play it start to finish"):
            self.assertNotIn(unresolved, filled_header)
        self.assertIn("`voice-and-sound`", brief)
        self.assertIn("missing perceptual evidence stays unknown", brief)
        self.assertIn("## 10/10 target", brief)
        self.assertIn(str(Path(self.tmp.name) / "answer.json"), brief)
        self.assertNotIn("secret-film-name", brief)

    def test_critic_brief_reopens_scorecard_with_legacy_anchors(self):
        record = self.out / "scorecard.json"
        scorecard = json.loads(record.read_text())
        rubric = scorecard["rubric"]
        rubric["anchors"] = rubric.pop("score_boundary")
        del rubric["ten_target"]
        record.write_text(json.dumps(scorecard))

        self.assertIn(rubric["anchors"], fs.critic_brief(self.out))

    def record_with(self, answer, scan_sha=None, records=None, references=()):
        folder = Path(self.tmp.name) / f"record-{id(answer)}"
        shutil.copytree(self.out, folder)
        if references:
            card = json.loads((folder / "scorecard.json").read_text())
            card["compared"] = [{"role": "reference", "label": label, "reference": ref} for label, ref in references]
            (folder / "scorecard.json").write_text(json.dumps(card))
        (folder / "critic.json").write_text(json.dumps(answer))
        sha = scan_sha or self.card["cut"]["sha256"]
        scan = {"entries": [{"owner": "/owner/home", "manifest": {"deliverable_id": "film", "version": "v1", "sha256": sha}}]}
        records = records or types.SimpleNamespace(RecordError=ValueError)
        with patch("film_scorecard.load_deliverable_records", return_value=records):
            return folder, fs.record(folder, scan=scan, model="Claude Sonnet 5.5")

    def test_record_validates_and_prints_the_verdict_command(self):
        def refuse(record):
            raise ValueError("source must be one of hub")
        folder, (command, refusal) = self.record_with(
            critic_answer(), records=types.SimpleNamespace(RecordError=ValueError, _verdict=refuse))
        verdict = json.loads((folder / "critic-verdict.json").read_text())
        self.assertEqual(command, f"python3 tools/deliverable-records/deliverable_records.py verdict "
                                  f"--owner /owner/home --record {folder / 'critic-verdict.json'}")
        self.assertEqual(refusal, "source must be one of hub")
        self.assertEqual((verdict["deliverable_id"], verdict["version"], verdict["decision"], verdict["score"]),
                         ("film", "v1", "rate_only", 5))
        self.assertEqual((verdict["source"], verdict["judge"], verdict["ref"]),
                         ("critic-file", f"critic:{fs.CRITIC_BRIEF}.claude-sonnet-5.5", str(folder / "scorecard.json")))
        self.assertNotIn("comparisons", verdict)
        answered = (folder / "critic.json").stat().st_mtime
        self.assertEqual(datetime.fromisoformat(verdict["at"]).timestamp(), int(answered))
        self.assertEqual(json.loads((folder / "scorecard.json").read_text())["critic"]["overall"], 5)

    def test_verdict_meets_the_deliverable_records_contract(self):
        answer = critic_answer(references=[{"label": "ref-1", "result": "lose", "at": ["0:02.0"], "why": "Cleaner."}],
                               defects=[dict(critic_answer()["defects"][0], at="[0:03.0, 0:05.5]")])
        folder, (_, refusal) = self.record_with(answer, records=fs.load_deliverable_records(),
                                                references=[("ref-1", "tier-1.example-short")])
        self.assertIsNone(refusal)
        verdict = json.loads((folder / "critic-verdict.json").read_text())
        self.assertEqual(verdict["comparisons"], [{"reference": "tier-1.example-short", "result": "lose", "critical": 0,
                                                   "cites": ["0:02.0"]}])
        with self.assertRaisesRegex(fs.ScorecardError, "--model"):
            fs.record(folder, scan={"entries": []}, model="")

    def test_record_refuses_an_invalid_critic_section(self):
        cases = {
            "worst first": critic_answer(defects=list(reversed(critic_answer()["defects"]))),
            "dimensions must be exactly": critic_answer(dimensions={"voice-and-sound": {"score": 5, "evidence": "x"}}),
            "does not name the brief": critic_answer(brief=None),
            "outside the film": critic_answer(defects=[dict(critic_answer()["defects"][0], at="9:59")]),
            "cold_viewer.payoff": critic_answer(cold_viewer={k: "x" for k in fs.COLD_QUESTIONS if k != "payoff"}),
            "overall must be": critic_answer(overall=11),
        }
        for message, answer in cases.items():
            with self.subTest(message), self.assertRaisesRegex(fs.ScorecardError, re.escape(message)):
                self.record_with(answer)

    def test_record_needs_a_registered_version_of_the_exact_cut(self):
        with self.assertRaisesRegex(fs.ScorecardError, "register it first"):
            self.record_with(critic_answer(), scan_sha="0" * 64)

    def test_cli_reports_errors_without_a_traceback(self):
        err = io.StringIO()
        with contextlib.redirect_stderr(err):
            self.assertEqual(fs.main(["record", str(self.out), "--model", "claude-sonnet-5-5"]), 1)
        self.assertIn("no critic section", err.getvalue())


class LiveSources(unittest.TestCase):
    def test_shared_critic_brief_has_every_placeholder_the_tool_fills(self):
        shared = fs.shared_critic_text()
        for placeholder in ("<play it start to finish with sound, then muted, from its tools/media-production/film_scorecard.py packet | read every page and do the reader's task>",
                            "<tier and paths>", "<rubric path>"):
            self.assertIn(placeholder, shared)
        self.assertNotIn("<artifact and exact version>", shared)

    @unittest.skipUnless((Path.home() / ".vrooli" / fs.BENCHMARK).exists(), "needs the video quality benchmark")
    def test_real_benchmark_yields_six_dimensions_and_the_lanes(self):
        rub = fs.rubric(Path.home() / ".vrooli")
        self.assertEqual(len(rub["dimensions"]), 6)
        self.assertGreaterEqual(len(rub["lanes"]), 6)
        self.assertIn("awaits the operator's explicit go", rub["score_boundary"])
        self.assertIn("10/10 target", rub["ten_target"])
        self.assertEqual(len(rub["dimensions"]), 6)

    def test_benchmark_parser_preserves_boundary_and_rejects_missing_boundary(self):
        with tempfile.TemporaryDirectory() as temp:
            home = Path(temp)
            path = home / fs.BENCHMARK
            path.parent.mkdir(parents=True)
            path.write_text("# benchmark\n\n## Evidence and score boundary\n\n"
                            "A unified scorecard awaits the operator's explicit go.\n\n"
                            "| Shared dimension | Evidence an exceptional cut supplies |\n|---|---|\n"
                            "| Promise, story and ending | A cold viewer can say why. |\n\n"
                            "## What changes by category\n\n| Lane | Distinctive tests |\n|---|---|\n"
                            "| Animated or mathematical explainer | Show the problem. |\n")
            self.assertEqual(len(fs.rubric(home)["dimensions"]), 1)


if __name__ == "__main__":
    unittest.main()
