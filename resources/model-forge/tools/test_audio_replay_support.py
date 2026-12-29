import json
import unittest
from copy import deepcopy

import test_audio_replay
from audio_replay_support import assess


class SupportTests(unittest.TestCase):
    def setUp(self):
        fixture = test_audio_replay.SpeakerReplay()
        fixture.setUp()
        self.plan, self.rows = fixture.plan, fixture.rows
        self.plan["aliases"] = {"wait": ["wait"], "go": ["go"]}
        self.obs = [dict(mix_sha256=c["mix_sha256"], enrollment={"v": "e"*64},
                         gain=1, duration=1, score={"v": .4}) for c in self.plan["cases"]]
        self.rows[3]["channels"][0].update(text="Wrong speaker", score={"v": .42})
        self.obs[1]["score"]["v"] = .39
        self.obs[2]["duration"] = .99

    def test_veto_and_lost_exact(self):
        r, = assess(self.plan, self.rows, reversed(self.obs))
        d = r["groups"]["candidate"]["dev"]
        self.assertEqual(d["absent"]["blocked_absent_release"], 1)
        self.assertEqual(d["overlap"]["lost_exact"], 1)
        self.assertEqual(d["clean"]["lost_exact"], 0)
        self.assertNotIn("Wrong speaker", json.dumps(r))

    def test_fallback_needs_verification_only(self):
        self.rows[4]["channels"][0]["text"] = ""
        r, = assess(self.plan, self.rows, self.obs, baseline_fallback=True)
        self.assertNotIn("baseline", r["groups"])
        self.assertEqual([v["id"] for v in r["vetoes"]], ["absent"])

    def test_invalid_observations(self):
        for change in (dict(gain=True), dict(score={"v": float("nan")}),
                       dict(enrollment={"v": "a"*64}), dict(duration=-1), dict(gain=.5)):
            obs = deepcopy(self.obs)
            obs[0].update(change)
            with self.assertRaises(ValueError):
                assess(self.plan, self.rows, obs)
        for obs in ([], self.obs[:-1], self.obs*2):
            with self.assertRaises(ValueError):
                assess(self.plan, self.rows, obs)
