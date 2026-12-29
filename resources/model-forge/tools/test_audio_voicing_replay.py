import hashlib
import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import audio_voicing_replay as trial


class TestReplay(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.path = Path(tmp.name) / "observations.jsonl"
        self.sha = "a" * 64
        self.captures = [dict(sha=self.sha, path="voice.wav", text="Call next week.")]
        self.enterContext(patch.object(trial, "audio"))
        self.enterContext(patch.object(trial, "pitch_periodicity", return_value=.25))

    def replay(self, *rows):
        data = "".join(json.dumps(row) + "\n" for row in rows).encode()
        self.path.write_bytes(data)
        recipe = dict(threshold=.45, files={str(self.path): hashlib.sha256(data).hexdigest()})
        return trial.replay(self.captures, {"strong": recipe}, lambda texts: texts)

    def test_only_requested_observations_are_required(self):
        self.captures.append(dict(sha="b" * 64, path="quiet.wav", filtered=True, text="blocked"))
        result = self.replay(dict(sha=self.sha, text="Meet me tomorrow."))
        self.assertEqual(result["primary"], ["Call next week.", ""])
        self.assertEqual(result["routes"]["strong"], [
            dict(text="Meet me tomorrow.", requested=True, switched=True),
            dict(text="", requested=False, switched=False)])
        filtered = self.replay(dict(sha=self.sha, text="Meet me tomorrow.", filtered=True))
        self.assertEqual(filtered["routes"]["strong"][0]["text"], "Call next week.")

    def test_missing_or_ambiguous_secondary_observations_stop_scoring(self):
        row = dict(sha=self.sha, text="Meet me tomorrow.")
        with self.assertRaisesRegex(ValueError, "missing secondary"):
            self.replay(dict(row, sha="b" * 64))
        with self.assertRaisesRegex(ValueError, "duplicate secondary"):
            self.replay(row, row)
        with self.assertRaisesRegex(ValueError, "without labels"):
            self.replay(dict(row, reference="answer"))
        self.captures[0]["condition"] = "whispered"
        with self.assertRaisesRegex(ValueError, "without labels"):
            self.replay(row)
