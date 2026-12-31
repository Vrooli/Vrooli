"""The deliverables collector against real records: the operator's ratings of the chicken film's four cuts and of
The Third Knock, and the topic's model, copied from the video topic into testdata/deliverables/. Home paths use ~ and verdict digests bind
the corresponding portable manifest bytes. Critic verdicts are written
by the records tool's own write verb, since no critic verdict exists in the topic yet."""

import hashlib
import importlib.util
import json
import shutil
import sys
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest import mock

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import model  # noqa: E402
from research_model.schema import validate  # noqa: E402
from research_model.climb import CITATION, kept_now  # noqa: E402
from research_model.explain import cmd_explain  # noqa: E402
from research_model.record import dedupe_key  # noqa: E402
from research_model import record  # noqa: E402
import packet  # noqa: E402

spec = importlib.util.spec_from_file_location("collector_deliverables", HERE / "model_collectors" / "deliverables.py")
collector = importlib.util.module_from_spec(spec)
spec.loader.exec_module(collector)
records = collector.records()

TOPIC = "ai-video-production-and-funnels"
RECORDS = HERE / "testdata" / "deliverables" / TOPIC
MODEL = RECORDS / "model" / "MODEL.json"  # the wave-1 video model, copied as written on 2026-12-04
WORK = "a-chicken-built-a-road"
REVISED = f"{WORK}@cta-and-tile-revision-2026-11-27"
GRAPHICS = f"{WORK}@graphics-2026-11-27"
FIRST = f"{WORK}@2026-11-27"


class DeliverablesCollectorTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.home = Path(temp.name)
        self.topic = self.home / "topics" / TOPIC
        shutil.copytree(RECORDS, self.topic)
        self.model = json.loads(MODEL.read_text(encoding="utf-8"))
        self.chicken = [ws["id"] for ws in self.model["workstreams"] if WORK in ws["judge"].get("deliverable_ids", [])]
        self.assertTrue(self.chicken, "the video model judges the chicken film")

    def collect(self):
        return collector.collect(self.topic, self.model, None)

    def of(self, readings, ws, metric, version=None, judge=None):
        return [r for r in readings if r["ws"] == ws and r["metric"] == metric
                and (version is None or r["version"] == version) and (judge is None or r["judge"] == judge)]

    def critique(self, owner, version, score, **changes):
        manifest_path = owner / ".deliverables" / version.split("@")[0] / version.split("@")[1] / "manifest.json"
        manifest = json.loads(manifest_path.read_text())
        event = {"deliverable_id": manifest["deliverable_id"], "version": manifest["version"], "sha256": manifest["sha256"],
                 "manifest_sha256": hashlib.sha256(manifest_path.read_bytes()).hexdigest(), "decision": "rate_only",
                 "score": score, "judge": "critic:film-v1", "source": "critic-file",
                 "ref": f"runs/film-scorecard/{manifest['version']}/scorecard.json", "at": "2026-12-05T10:00:00Z"}
        return records.record_verdict(owner, event | changes)

    def test_ratings_bind_exact_fixture_bytes_even_when_the_json_is_equivalent(self):
        for manifest in self.topic.rglob("manifest.json"):
            digest = hashlib.sha256(manifest.read_bytes()).hexdigest()
            for event in (manifest.parent / "verdicts").glob("*.json"):
                self.assertEqual(json.loads(event.read_text())["manifest_sha256"], digest, event)
        original = self.topic / "runs" / "village-chicken-20261127" / ".deliverables" / WORK / FIRST.split("@")[1]
        manifest = original / "manifest.json"
        manifest.write_bytes(manifest.read_bytes() + b"\n")
        versions = {r.get("version") for r in self.collect()}
        self.assertNotIn(FIRST, versions)
        self.assertIn(REVISED, versions)

    def test_his_ratings_become_sourced_readings_the_model_accepts(self):
        readings = self.collect()
        ws = self.chicken[0]
        scores = {r["version"]: r for r in self.of(readings, ws, "critic_score", judge="operator") if WORK in r["version"]}
        self.assertEqual({v: (r["value"], r["unit"], r.get("kept")) for v, r in scores.items()},
                         {FIRST: (7, "unstated", True), GRAPHICS: (8.5, "unstated", True), REVISED: (9, "relative", None)})
        # A re-import withdraws the earlier keep even though the ledger still has that line.
        self.assertEqual(kept_now([dict(scores[REVISED], kept=True), *scores.values()]), {FIRST: True, GRAPHICS: True})
        # The text-callout cut had his words but no score: no reading, and its keep state stays undecided.
        self.assertFalse([r for r in readings if "text-callouts" in r["version"]])
        unpublishable, = self.of(readings, ws, "publish_as_is", REVISED)
        self.assertEqual((unpublishable["value"], unpublishable["judge"]), (0, "operator"))
        self.assertTrue(unpublishable["source"]["ref"].endswith("f9b2f3977a08088fd5117f10fbd4dffc6f24197e4d97d6ef86cc4cc006686a65.json"))
        for reading in readings:
            ref = Path(reading["source"]["ref"].split("#")[0])
            self.assertEqual(reading["source"]["kind"], "deliverable-records")
            self.assertTrue(ref.is_file() and ref.is_relative_to(self.topic), ref)
            self.assertIn(reading["version"].split("@")[0], next(w for w in self.model["workstreams"]
                                                                  if w["id"] == reading["ws"])["judge"]["deliverable_ids"])
        topic = model.Topic(self.home, TOPIC)
        rejected = [(r["metric"], r["version"], validate(r, topic.root["$defs"]["readingLine"], topic.root, "reading")
                     or topic.reading_problems(r)) for r in readings]
        self.assertEqual([row for row in rejected if row[2]], [])
        # A second collection finds nothing new under model.py's dedupe key.
        self.assertEqual({dedupe_key(r) for r in self.collect()}, {dedupe_key(r) for r in readings})
        self.assertEqual(len({dedupe_key(r) for r in readings}), len(readings))

    def test_mechanics_never_score_the_film_even_after_an_older_import(self):
        self.critique(self.topic, GRAPHICS, 10, aspect="mechanics")
        rows = self.collect()
        self.assertFalse(any(r.get("judge") == "critic:film-v1" for r in rows))
        event_path = next(p for p in self.topic.rglob("verdicts/*.json")
                          if json.loads(p.read_text()).get("aspect") == "mechanics")
        from research_model.topic import overall_verdict
        row = {"ws": self.chicken[0], "version": GRAPHICS,
               "source": {"kind": "deliverable-records", "ref": str(event_path)}}
        self.assertFalse(overall_verdict(row, {}, self.topic))

    def test_scale_corrections_follow_the_last_score_and_survive_recollection(self):
        manifest = self.topic / ".deliverables" / WORK / GRAPHICS.split("@")[1] / "manifest.json"
        base = {"deliverable_id": WORK, "version": GRAPHICS.split("@")[1],
                "sha256": json.loads(manifest.read_text())["sha256"],
                "manifest_sha256": hashlib.sha256(manifest.read_bytes()).hexdigest(), "source": "operator-chat"}
        keys = set()
        for day, scale in enumerate(("absolute", "relative", "absolute"), 5):
            at = f"2026-12-{day:02d}T00:00:00Z"
            verdict = {"decision": "rate_only", "score": 8.5} if day == 5 else {
                "decision": "feedback_only", "note": "Clarifying the scale used for this rating."}
            records.record_verdict(self.topic, base | verdict | {"scale": scale, "at": at, "ref": f"scale-{day}"})
            row = self.of(self.collect(), self.chicken[0], "critic_score", GRAPHICS, "operator")[-1]
            self.assertEqual((row["value"], row["unit"], row["at"]), (8.5, scale, at))
            keys.add(dedupe_key(row))
        self.assertEqual(len(keys), 3)

    def test_recollecting_an_earlier_correction_can_withdraw_and_restore_a_later_keep(self):
        self.model["references"].pop("current_tier", None)
        (self.topic / "model" / "MODEL.json").write_text(json.dumps(self.model))
        owner = self.topic / "runs" / "village-chicken-20261127"
        manifest = owner / ".deliverables" / WORK / FIRST.split("@")[1] / "manifest.json"
        base = {"deliverable_id": WORK, "version": FIRST.split("@")[1], "sha256": json.loads(manifest.read_text())["sha256"],
                "manifest_sha256": hashlib.sha256(manifest.read_bytes()).hexdigest(), "source": "operator-chat",
                "decision": "feedback_only", "note": "Correcting the scale of the first cut."}
        args = SimpleNamespace(topic=TOPIC)
        with mock.patch.object(record, "collectors", return_value=[("deliverables", collector)]):
            for day, scale in enumerate(("relative", "absolute", "relative"), 5):
                records.record_verdict(owner, base | {"scale": scale, "at": f"2026-12-{day:02d}T00:00:00Z", "ref": str(day)})
                code, report = record.cmd_collect(self.home, args)
                self.assertEqual(code, 0, report)
                rows = self.of(model.Topic(self.home, TOPIC).readings, self.chicken[0], "critic_score")
                self.assertIs(kept_now(rows).get(REVISED), True if scale == "relative" else None)
                self.assertEqual(record.cmd_collect(self.home, args)[1]["results"][0]["appended"], 0)

    def test_component_feedback_survives_reclassification_without_scoring_whole_work(self):
        rows = self.collect()
        ws = self.chicken[0]
        self.assertTrue(self.of(rows, ws, "critic_score", FIRST))
        judge = next(w["judge"] for w in self.model["workstreams"] if w["id"] == ws)
        judge["feedback_only_ids"] = [WORK]
        self.assertFalse(self.of(self.collect(), ws, "critic_score", FIRST))
        judge["deliverable_ids"].remove(WORK)
        self.model["references"].pop("current_tier", None)
        folder = self.topic / "model"
        (folder / "MODEL.json").write_text(json.dumps(self.model))
        (folder / "readings.jsonl").write_text("".join(json.dumps(r) + "\n" for r in rows))
        topic = model.Topic(self.home, TOPIC)
        self.assertFalse(topic.problems, topic.problems)
        self.assertFalse(self.of(topic.readings, ws, "critic_score", FIRST))
        self.assertTrue(any(r["version"] == FIRST for r in topic.readings))
        self.assertTrue(any(ws in r["workstreams"] and r["deliverable_id"] == WORK
                            for r in collector.operator_feedback(self.topic, self.model)))

    def test_a_critic_scores_compares_and_decides_what_is_kept(self):
        review = self.topic / "runs" / "village-chicken-review-20261127"
        graphics_owner = self.topic
        self.critique(graphics_owner, GRAPHICS, 6)
        self.critique(review, REVISED, 7, publish_as_is=False, scale="absolute", comparisons=[
            {"reference": "3blue1brown", "result": "lose", "critical": 2, "cites": ["0:20", "0:35"]},
            {"reference": "kurzgesagt", "result": "tie", "critical": 0, "cites": []},
            {"reference": "mark-rober", "result": "win", "critical": 0, "cites": ["p. 3"]}])
        readings = self.collect()
        ws = self.chicken[0]
        critic = {r["version"]: r for r in self.of(readings, ws, "critic_score", judge="critic:film-v1")}
        self.assertEqual({v: (r["value"], r["unit"]) for v, r in critic.items()}, {GRAPHICS: (6, "unstated"), REVISED: (7, "absolute")})
        wins = {r["target"]: r for r in self.of(readings, ws, "win", REVISED)}
        self.assertEqual({t: (r["value"], r["critical"]) for t, r in wins.items()},
                         {"3blue1brown": (0, 2), "kurzgesagt": (0.5, 0), "mark-rober": (1, 0)})
        self.assertTrue(wins["3blue1brown"]["source"]["ref"].endswith(".json#t=0:20,0:35"))
        self.assertTrue(wins["kurzgesagt"]["source"]["ref"].endswith(".json"))
        self.assertTrue(wins["mark-rober"]["source"]["ref"].endswith(".json#p=p. 3"))
        self.assertTrue(CITATION.search(wins["mark-rober"]["source"]["ref"]))
        critic_unpublishable, = self.of(readings, ws, "publish_as_is", REVISED, "critic:film-v1")
        self.assertEqual(critic_unpublishable["value"], 0)

        # A new cut only the critic has scored is kept when the critic scored it above the cut it must beat.
        run = self.topic / "runs" / "chicken-next"
        run.mkdir()
        (run / "cut.mp4").write_bytes(b"\x00\x00\x00\x18ftypisom" + b"next cut")
        records.register(run, {"deliverable_id": WORK, "version": "next-2026-12-05", "title": "Chicken · Next cut",
                               "kind": "video", "at": "2026-12-05", "path": "cut.mp4", "made_with": [],
                               "summary": "The next cut.", "provenance": {"source": "owner-evidence", "ref": "cut.mp4"}})
        nxt = f"{WORK}@next-2026-12-05"
        self.critique(run, nxt, 8, at="2026-12-05T11:00:00Z")
        latest = self.of(self.collect(), ws, "critic_score", nxt)
        self.assertEqual([(r["judge"], r["kept"]) for r in latest], [("critic:film-v1", True)])
        self.assertEqual(records.anchors(self.topic, WORK)["works"][0]["best_kept"]["decided_by"], "critics")

    def test_explain_follows_exact_operator_verdict_to_replacement(self):
        self.model["references"].pop("current_tier", None)
        (self.topic / "model" / "MODEL.json").write_text(json.dumps(self.model))
        owner = self.topic / "runs" / "village-chicken-20261127"
        version = FIRST.split("@")[1]
        manifest = owner / ".deliverables" / WORK / version / "manifest.json"
        revision = "optional-feedback-revision"
        (owner / "revised.mp4").write_bytes(b"revised cut")
        records.register(owner, {"deliverable_id": WORK, "version": revision, "title": "Revised cut",
                                 "kind": "video", "at": "2026-12-05", "path": "revised.mp4", "made_with": [],
                                 "summary": "Clarifies the takeaway.", "provenance": {
                                     "source": "owner-evidence", "ref": "revised.mp4"}})
        replacement_manifest = owner / ".deliverables" / WORK / revision / "manifest.json"
        recorded_at = json.loads(replacement_manifest.read_text())["recorded_at"]
        records.record_verdict(owner, {
            "deliverable_id": WORK, "version": version, "sha256": json.loads(manifest.read_text())["sha256"],
            "manifest_sha256": hashlib.sha256(manifest.read_bytes()).hexdigest(),
            "decision": "revise", "note": "Clarify the takeaway.", "source": "hub",
            "ref": "optional-feedback", "at": recorded_at,
        })
        args = type("Args", (), {"topic": TOPIC, "focused": False})()
        code, report = cmd_explain(self.home, args)
        self.assertEqual(code, 0, report.get("problems"))
        feedback, = [row for row in report["deliverable_feedback"] if row["ref"] == "optional-feedback"]
        self.assertEqual(feedback["problem"]["state"], "open")
        snapshot = packet.feedback_snapshot(self.home, [TOPIC])
        self.assertIn("optional-feedback", snapshot)
        self.assertIn("Clarify the takeaway.", snapshot)
        records.record_disposition(owner, {
            "deliverable_id": WORK, "version": version, "verdict_ref": "optional-feedback",
            "action": "applied", "applied_version": revision, "owner": "video owner",
            "note": "The revised cut clarifies the takeaway.", "at": recorded_at,
        })
        code, report = cmd_explain(self.home, args)
        self.assertEqual(code, 0, report.get("problems"))
        applied, = [row for row in report["deliverable_feedback"] if row["ref"] == "optional-feedback"]
        self.assertEqual(applied["workstreams"], self.chicken)
        self.assertEqual(applied["problem"], {"state": "applied", "applied_version": revision})
        self.assertEqual(applied["applied_artifact"]["status"], "verified")
        self.assertEqual(applied["disposition"]["note"], "The revised cut clarifies the takeaway.")
        self.assertEqual(applied["disposition"]["at"], recorded_at)
        self.assertNotIn("optional-feedback", packet.feedback_snapshot(self.home, [TOPIC]))

    def test_review_ratings_and_works_outside_the_model_give_no_readings(self):
        review = self.topic / "runs" / "village-chicken-review-20261127"
        manifest_path = review / ".deliverables" / WORK / "cta-and-tile-revision-2026-11-27" / "manifest.json"
        manifest = json.loads(manifest_path.read_text())
        records.record_verdict(review, {"deliverable_id": WORK, "version": manifest["version"], "sha256": manifest["sha256"],
                                        "decision": "rate_only", "score": 3, "review_scope": "review-experience",
                                        "source": "hub", "ref": "review-of-the-review", "at": "2026-12-05T09:00:00Z"})
        self.assertNotIn(3, [r["value"] for r in self.collect() if r["metric"] == "critic_score"])
        unjudged = {"workstreams": [{"id": "AV10", "judge": {"kind": "checks"}},
                                    {"id": "AV5", "judge": {"kind": "critic", "deliverable_ids": ["not-recorded-here"]}}]}
        self.assertEqual(collector.collect(self.topic, unjudged, None), [])

    def test_cites_ride_in_the_source_ref(self):
        self.assertEqual(collector.cited([]), "")
        self.assertEqual(collector.cited(["0:20", "1:02:03"]), "#t=0:20,1:02:03")
        self.assertEqual(collector.cited(["0:20", "p. 4"]), "#p=0:20,p. 4")


if __name__ == "__main__":
    unittest.main()
