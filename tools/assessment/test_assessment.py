import json
import sys
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
for tool in (HERE, HERE.parent / "deliverable-records"):
    if str(tool) not in sys.path:
        sys.path.insert(0, str(tool))

import assessment  # noqa: E402
import checks  # noqa: E402
import deliverable_records as records  # noqa: E402
import review  # noqa: E402

PNG = b"\x89PNG\r\n\x1a\ncanary"


class VectorReplayTests(unittest.TestCase):
    """The engine's core is the model: a rule changed in Lean without the Python (or the reverse) fails here."""

    def test_the_engine_matches_the_proved_model_on_every_vector(self):
        document = json.loads((HERE / "vectors.json").read_text())
        self.assertTrue(document["cases"])
        for case in document["cases"]:
            with self.subTest(observations=case["observations"]):
                self.assertEqual(assessment.assess_observations(case["observations"]), case["outcome"])
        for case in document["reserve"]:
            with self.subTest(reserve=case):
                self.assertEqual(assessment.sensor_reserve(case["slots"], case["share"], case["sensorsOpen"]),
                                 case["reserve"])
        for case in document["seeded"]:
            with self.subTest(seeded=case):
                self.assertEqual(assessment.seeded_trusted(case["planted"], case["found"]), case["trusted"])
        self.assertTrue(document["review"])
        for case in document["review"]:
            with self.subTest(review=case):
                finding = {"scope": case["scope"], "stage": case["stage"], "fixer": "maker", "verifier": "",
                           "owner": "owner" if case["hasOwner"] else None}
                self.assertEqual(review.finding_closeable(finding), case["closed"])
                self.assertEqual(review.verify_finding(review.fix_finding(finding, "maker"), "maker")["stage"],
                                 case["selfVerifyStage"])
                self.assertEqual(review.verify_finding(review.fix_finding(finding, "maker"), "peer")["stage"],
                                 case["indepVerifyStage"])

    def test_a_maker_never_verifies_its_own_fix(self):
        finding = {"scope": "version", "stage": "opened", "fixer": "", "verifier": "", "owner": None}
        fixed = review.fix_finding(finding, "agent-a")
        self.assertFalse(review.is_independent(fixed, "agent-a"))
        self.assertEqual(review.verify_finding(fixed, "agent-a")["stage"], "fixed")
        self.assertEqual(review.verify_finding(fixed, "agent-b")["stage"], "verified")

    def test_a_process_finding_needs_an_owner_to_close(self):
        base = {"scope": "process", "stage": "verified", "fixer": "a", "verifier": "b"}
        self.assertFalse(review.finding_closeable({**base, "owner": None}))
        self.assertTrue(review.finding_closeable({**base, "owner": "web-experience-design"}))

    def test_can_close_only_for_a_confident_number(self):
        self.assertTrue(assessment.can_close({"kind": "number", "n": 8, "basis": "operator", "confident": True}))
        self.assertFalse(assessment.can_close({"kind": "number", "n": 8, "basis": "check", "confident": False}))
        self.assertFalse(assessment.can_close({"kind": "unknown"}))

    def test_a_check_alone_steers_but_cannot_close(self):
        outcome = assessment.assess_observations([{"sensor": "check", "score": 10, "ok": True}])
        self.assertEqual(outcome, {"kind": "number", "n": 10, "basis": "check", "confident": False})
        self.assertFalse(assessment.can_close(outcome))

    def test_an_unfrozen_critic_cannot_close(self):
        late = [{"sensor": "critic", "score": 9, "ok": True, "frozen": False}]
        self.assertEqual(assessment.assess_observations(late),
                         {"kind": "number", "n": 9, "basis": "critic", "confident": False})
        frozen = [{"sensor": "critic", "score": 9, "ok": True, "frozen": True}]
        self.assertTrue(assessment.can_close(assessment.assess_observations(frozen)))


class RegistryTests(unittest.TestCase):
    def test_the_declared_registries_load_and_every_owner_is_named(self):
        config = assessment.Config.load()
        self.assertIn("floor", config.trust)
        self.assertTrue(config.sensors, "at least one sensor must be declared")
        for judge, row in config.sensors.items():
            self.assertIn(row["class"], ("critic", "check"), judge)
            if row.get("owner"):
                self.assertIn(row["owner"], config.owners, judge)
        for kind, owner in config.default_owner.items():
            self.assertIn(owner, config.owners, kind)

    def test_a_kind_with_no_default_falls_to_the_declared_fallback(self):
        config = assessment.Config.load()
        self.assertIn(config.fallback_owner, config.owners, "the fallback owner must be declared")
        self.assertIsNone(config.default_owner.get("review-set"))
        self.assertEqual(config.default_for("review-set"), config.fallback_owner)
        self.assertEqual(config.default_for("copy"), "prose-studio")

    def test_the_owning_studio_beats_a_scenario_kind_default(self):
        config = assessment.Config.load()
        # A video-studio recording registered as `walkthrough` routes to video-studio, not the page studio.
        self.assertIn("video-studio", config.owners)
        studio = config.studio_for("/home/u/.vrooli/data/vrooli/video-studio")
        self.assertEqual(studio, "video-studio")
        self.assertEqual(config.default_for("walkthrough", studio), "video-studio")
        # A skill default is more specific than the studio, so a book edition keeps its design skill.
        self.assertEqual(config.default_for("book", "book-studio"), "book-studio-book-design")
        # A research topic is not a studio, so the kind default stands.
        self.assertIsNone(config.studio_for("/home/u/.vrooli/research/topics/foo"))
        self.assertEqual(config.default_for("copy", None), "prose-studio")
        # A kind with no default in a studio's own home falls to that studio.
        self.assertEqual(config.default_for("review-set", "book-studio"), "book-studio")


class EngineTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.owner = Path(temp.name) / "topic"
        self.owner.mkdir()
        (self.owner / "work.png").write_bytes(PNG)
        self.config = assessment.Config.load()

    def manifest(self, version="v1", **changes):
        return {"deliverable_id": "work", "version": version, "at": "2026-11-24", "path": "work.png",
                "kind": "cover", "title": "Work", "provenance": {"source": "owner", "ref": "RETURN.md"},
                "summary": "The front cover at print size.", "made_with": []} | changes

    def register(self, version="v1", **changes):
        if version != "v1" and "path" not in changes:
            (self.owner / f"{version}.png").write_bytes(PNG + version.encode())
            changes["path"] = f"{version}.png"
        return records.register(self.owner, self.manifest(version, **changes))

    def verdict(self, version="v1", **changes):
        path = self.owner / records.DIRECTORY / "work" / version / "manifest.json"
        recorded = json.loads(path.read_text())
        return {"deliverable_id": "work", "version": version, "sha256": recorded["sha256"], "decision": "rate_only",
                "source": "hub", "ref": f"{version}-answer", "at": "2026-11-25T10:00:00Z",
                "judge": "operator", "score": 8} | changes

    def entry(self, version="v1"):
        result = records.scan([self.owner])
        return next(e for e in result["entries"] if e["manifest"]["version"] == version)

    def test_the_operator_number_outranks_a_critic_and_carries_aspect(self):
        self.register()
        records.record_verdict(self.owner, self.verdict(ref="op", score=9, aspect="overall"))
        records.record_verdict(self.owner, self.verdict(ref="crit", score=2, judge="critic:book-reader-v1",
                                                        source="critic-file", aspect="overall"))
        entry = self.entry()
        result = assessment.assess_entry(entry, self.config, assessment.trust([entry], self.config))
        self.assertEqual(result["aspects"]["overall"], {"kind": "number", "n": 9, "basis": "operator", "confident": True})
        self.assertTrue(result["can_close"])

    def test_a_failed_check_caps_the_critic_and_routes_to_the_check_owner(self):
        self.register()
        records.record_verdict(self.owner, self.verdict(ref="crit", score=9, judge="critic:book-reader-v1",
                                                        source="critic-file"))
        records.record_verdict(self.owner, self.verdict(ref="bleed", score=4, judge="critic:check-bleed",
                                                        source="critic-file"))
        entry = self.entry()
        trust = assessment.trust([entry], self.config)
        result = assessment.assess_entry(entry, self.config, trust)
        self.assertEqual(result["aspects"]["overall"], {"kind": "number", "n": 4, "basis": "check", "confident": False})
        self.assertFalse(result["can_close"])
        rows = assessment.worklist([entry], self.config, trust)
        check = next(row for row in rows if row["finding"] == "mechanical check failed")
        self.assertEqual(check["owner"], "book-studio-book-design")
        self.assertEqual(check["severity"], "high")

    def test_a_critic_must_be_frozen_before_the_attempt_it_scores(self):
        self.register()
        records.record_verdict(self.owner, self.verdict(ref="frozen-ok", judge="critic:book-reader-v1",
                                                        source="critic-file", judge_frozen_at="2026-01-01T00:00:00Z"))
        with self.assertRaises(records.RecordError):
            records.record_verdict(self.owner, self.verdict(ref="frozen-late", judge="critic:book-reader-v1",
                                                            source="critic-file", judge_frozen_at="2099-01-01T00:00:00Z"))

    def test_an_unassessed_candidate_asks_for_a_sensor_and_is_not_waiting_on_the_operator(self):
        self.register()
        entry = self.entry()
        trust = assessment.trust([entry], self.config)
        rows = assessment.worklist([entry], self.config, trust)
        candidate = next(row for row in rows if row["finding"] == "candidate has no sensor number")
        self.assertEqual(candidate["owner"], "book-studio-cover-design")
        self.assertEqual(candidate["severity"], "high")

    def test_trust_is_earned_from_operator_orders(self):
        self.register("v1")
        self.register("v2")
        records.record_verdict(self.owner, self.verdict(version="v1", ref="op1", score=4))
        records.record_verdict(self.owner, self.verdict(version="v2", ref="op2", score=9))
        records.record_verdict(self.owner, self.verdict(version="v1", ref="c1", score=3,
                                                        judge="critic:book-reader-v1", source="critic-file"))
        records.record_verdict(self.owner, self.verdict(version="v2", ref="c2", score=8,
                                                        judge="critic:book-reader-v1", source="critic-file"))
        entries = records.scan([self.owner])["entries"]
        result = assessment.trust(entries, self.config)
        self.assertEqual(result["critics"]["critic:book-reader-v1"]["correct"], 1)
        self.assertEqual(result["critics"]["critic:book-reader-v1"]["seen"], 1)


    def test_a_critic_can_earn_trust_from_planted_defects_without_the_operator(self):
        self.register()
        records.record_verdict(self.owner, self.verdict(ref="crit", score=8, judge="critic:book-reader-v1",
                                                        source="critic-file"))
        entry = self.entry()
        seeded = {"critic:book-reader-v1": {"planted": 4, "found": 4}}
        tr = assessment.trust([entry], self.config, seeded)
        self.assertEqual(tr["critics"]["critic:book-reader-v1"]["basis"], "seeded")
        self.assertTrue(tr["critics"]["critic:book-reader-v1"]["trusted"])
        result = assessment.assess_entry(entry, self.config, tr)
        self.assertEqual(result["overall"]["basis"], "critic")
        self.assertTrue(result["can_close"])


class RunnerTests(unittest.TestCase):
    """The loop actually turns: a declared built-in check runs, records a reading, and moves a version off unassessed."""

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.owner = Path(temp.name) / "topic"
        self.owner.mkdir()
        self.config = assessment.Config.load()

    def deliverable(self, version, text):
        (self.owner / f"{version}.md").write_text(text)
        return records.register(self.owner, {
            "deliverable_id": "draft", "version": version, "at": "2026-12-01", "path": f"{version}.md",
            "kind": "copy", "title": "Draft", "summary": "A draft outreach email.",
            "provenance": {"source": "owner", "ref": "RETURN.md"}})

    def scan(self):
        return records.scan([self.owner])["entries"]

    def test_the_runner_records_a_reading_and_the_version_moves_off_unassessed(self):
        self.deliverable("v1", "Hello there, this draft has plenty of clean words so it passes the substance gate.\n")
        rows = assessment.run_sensors(self.scan(), self.config, apply=True)
        self.assertTrue(any(r["result"] == "recorded" for r in rows))
        entries = self.scan()
        trust = assessment.trust(entries, self.config)
        result = assessment.assess_entry(entries[0], self.config, trust)
        self.assertEqual(result["overall"]["kind"], "number")
        self.assertEqual(result["overall"]["basis"], "check")
        self.assertFalse(result["can_close"])
        second = assessment.run_sensors(entries, self.config, apply=True)
        self.assertTrue(second and all(row["result"] == "already recorded" for row in second))

    def test_a_failing_check_caps_the_number_and_asks_for_the_owner(self):
        self.deliverable("v1", "Hi {{first_name}}, short note.\n")
        assessment.run_sensors(self.scan(), self.config, apply=True)
        entries = self.scan()
        trust = assessment.trust(entries, self.config)
        result = assessment.assess_entry(entries[0], self.config, trust)
        self.assertLess(result["overall"]["n"], 8)
        rows = assessment.worklist(entries, self.config, trust)
        self.assertTrue(any(row["finding"] == "mechanical check failed" for row in rows))

    def test_the_index_groups_the_portfolio_by_owner(self):
        self.deliverable("v1", "A clean draft with enough words to read.\n")
        result = assessment.index(self.scan(), self.config)
        self.assertEqual(result["totals"]["versions"], 1)
        self.assertTrue(any(bucket["owner"] == "prose-studio" for bucket in result["owners"]))


class BytesCheckTests(unittest.TestCase):
    """The bytes floor catches a truncated binary but not a good short email, and a sensor may override it."""

    def entry(self, kind, data):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        path = Path(temp.name) / "artifact"
        path.write_bytes(data)
        return {"path": str(path), "manifest": {"kind": kind}}

    def test_a_short_cold_email_clears_the_text_floor(self):
        body = b"Hi there - a short, specific note that is well under five hundred bytes.\n"
        score, detail = checks._bytes(self.entry("copy", body))
        self.assertEqual(score, 10)
        self.assertIn("text artifact", detail)

    def test_a_truncated_binary_is_still_caught(self):
        score, _ = checks._bytes(self.entry("film", b"\x00\x00\x00\x18ftypmp42"))
        self.assertEqual(score, 3)

    def test_a_declared_floor_overrides_the_default(self):
        body = b"x" * 100
        self.assertEqual(checks.run("bytes", self.entry("copy", body))[0], 10)
        self.assertEqual(checks.run("bytes", self.entry("copy", body), sensor={"floor_bytes": 200})[0], 3)


class DetectorCheckTests(unittest.TestCase):
    """The detect check flips the detector's AI-likelihood into a humanlike score, and abstains honestly."""

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.binary = Path(temp.name) / "prosedetect"
        self.binary.write_text("#!/bin/sh\ncat >/dev/null\necho \"$PROSEDETECT_STUB_JSON\"\n")
        self.binary.chmod(0o755)
        self.entry = {"path": __file__, "manifest": {"kind": "copy"}}

    def reading(self, payload):
        import os
        from unittest import mock
        with mock.patch.dict(os.environ, {"PROSEDETECT_BIN": str(self.binary), "PROSEDETECT_STUB_JSON": json.dumps(payload)}):
            return checks._detect_prose(self.entry)

    def test_a_human_reading_becomes_a_high_score(self):
        score, detail = self.reading({"ai_likelihood": 0.1, "band": "human", "confident": True, "reliability": "fitted"})
        self.assertEqual(score, 9)
        self.assertIn("0.10", detail)

    def test_an_ai_reading_becomes_a_low_score(self):
        score, _ = self.reading({"ai_likelihood": 0.9, "band": "ai", "confident": True})
        self.assertEqual(score, 1)

    def test_an_abstention_is_not_a_passing_grade(self):
        self.assertIsNone(self.reading({"ai_likelihood": 0.5, "band": "unknown", "confident": False}))


class WebCheckTests(unittest.TestCase):
    """The design checks: a slop tell fails, a one-width page fails, style-fidelity reads the proposal config."""

    def page(self, html, proposal=None):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        path = Path(temp.name) / "index.html"
        path.write_text(html)
        if proposal is not None:
            (Path(temp.name) / "proposal.json").write_text(json.dumps(proposal))
        return {"path": str(path), "manifest": {"kind": "ux-preview"}}

    def test_placeholder_copy_fails_slop_and_clean_copy_passes(self):
        bad = self.page("<h1>Lorem ipsum dolor</h1><p>John Doe, Acme</p>")
        good = self.page("<h1>What this machine lets you see</h1><p>A real sentence.</p>")
        self.assertLess(checks.run("slop", bad)[0], 8)
        self.assertEqual(checks.run("slop", good)[0], 10)

    def test_a_single_width_page_fails_breakpoints_and_two_pass(self):
        one = self.page("<style>@media (max-width:900px){.a{display:none}}</style>")
        two = self.page("<style>@media (max-width:900px){.a{display:none}}@media (min-width:600px){.a{display:block}}</style>")
        fluid = self.page("<style>.a{width:clamp(10rem,50vw,40rem)}</style>")
        self.assertEqual(checks.run("breakpoints", one)[0], 6)
        self.assertEqual(checks.run("breakpoints", two)[0], 10)
        self.assertEqual(checks.run("breakpoints", fluid)[0], 8)

    def test_style_fidelity_reads_the_proposal_config_and_skips_without_one(self):
        html = "<style>:root{--a:#5ce9d3;--b:#090f18}</style>"
        no_config = self.page(html)
        self.assertFalse(checks.applicable("style-fidelity", no_config))
        faithful = self.page(html, proposal={"_grounded": {"census_colors": ["#5ce9d3", "#090f18"]}})
        unfaithful = self.page("<style>:root{--a:#111}</style>",
                               proposal={"_grounded": {"census_colors": ["#5ce9d3", "#090f18"]}})
        self.assertEqual(checks.run("style-fidelity", faithful)[0], 10)
        self.assertEqual(checks.run("style-fidelity", unfaithful)[0], 0)

    def test_aesthetic_fit_requires_a_direction_and_bans_avoided_looks(self):
        # A proposal that names no art direction is a mood, so it scores below the bar.
        bare = self.page("<h1>What this machine lets you see</h1>")
        self.assertLess(checks.run("aesthetic-fit", bare)[0], 8)
        # The operator's own banned list (templates/design/avoid.json) is enforced.
        banned = self.page("<h1>x</h1>", proposal={"style": {"aesthetic": "dark-terminal"}})
        self.assertLess(checks.run("aesthetic-fit", banned)[0], 8)
        # A declared direction with no banned look or pill wall passes.
        directed = self.page("<h1>x</h1>", proposal={"style": {"direction": "precise machine ledger"}})
        self.assertEqual(checks.run("aesthetic-fit", directed)[0], 10)
        # A wall of status pills is the 'pill-per-status' tell.
        pills = self.page("<div class='pill'>a</div>" * 9, proposal={"style": {"direction": "ledger"}})
        self.assertLess(checks.run("aesthetic-fit", pills)[0], 10)


class ChoiceTests(unittest.TestCase):
    """A choice keeps every candidate, so styles can be ranked instead of overwritten."""

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.owner = Path(temp.name) / "topic"
        self.owner.mkdir()

    def choice(self, at, chosen, options, **changes):
        return {"deliverable_id": "cover-set", "at": at, "by": "operator", "criterion": "cover-style",
                "options": options, "chosen": chosen, "source": "hub", "ref": at} | changes

    def test_a_choice_keeps_the_losers_and_ranks_styles(self):
        records.record_choice(self.owner, self.choice(
            "2026-12-18T10:00:00Z", "a", [{"id": "a", "style": "risograph-zine"}, {"id": "b", "style": "halftone-dossier"}]))
        records.record_choice(self.owner, self.choice(
            "2026-12-18T11:00:00Z", "c", [{"id": "c", "style": "risograph-zine"}, {"id": "d", "style": "swiss-grid"}]))
        standings = records.style_standings(self.owner)
        by = {row["style"]: row for row in standings}
        self.assertEqual(by["risograph-zine"]["wins"], 2)
        self.assertEqual(by["risograph-zine"]["appearances"], 2)
        self.assertEqual(by["halftone-dossier"]["wins"], 0)
        self.assertEqual(standings[0]["style"], "risograph-zine")
        self.assertEqual(len(records.read_choices(self.owner)), 2)

    def test_a_choice_needs_a_chosen_option_and_at_least_two_candidates(self):
        with self.assertRaises(records.RecordError):
            records.record_choice(self.owner, self.choice(
                "2026-12-18T10:00:00Z", "z", [{"id": "a", "style": "x"}, {"id": "b", "style": "y"}]))
        with self.assertRaises(records.RecordError):
            records.record_choice(self.owner, self.choice("2026-12-18T10:00:00Z", "a", [{"id": "a"}]))


class RatingContextTests(unittest.TestCase):
    """The shared ratings layer: the prior operator score a slider rests on, and the AI marks beside it."""

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.owner = Path(temp.name) / "topic"
        self.owner.mkdir()

    def register(self, version):
        (self.owner / f"{version}.png").write_bytes(PNG + version.encode())
        return records.register(self.owner, {"deliverable_id": "covers", "version": version, "title": "Covers",
                                             "kind": "cover", "at": "2026-12-18", "path": f"{version}.png", "made_with": [],
                                             "summary": "A cover.", "provenance": {"source": "owner", "ref": f"{version}.png"}})

    def verdict(self, version, judge, score, aspect="overall"):
        manifest = json.loads((self.owner / records.DIRECTORY / "covers" / version / "manifest.json").read_text())
        return records.record_verdict(self.owner, {
            "deliverable_id": "covers", "version": version, "sha256": manifest["sha256"], "decision": "rate_only",
            "score": score, "aspect": aspect, "judge": judge, "ref": f"{judge}-{version}",
            "source": "hub" if judge == "operator" else "critic-file", "at": "2026-12-18T10:00:00Z"})

    def test_prior_operator_score_and_ai_marks(self):
        self.register("v1")
        self.register("v2")
        self.verdict("v1", "operator", 4)
        self.verdict("v2", "operator", 9)
        self.verdict("v2", "critic:web-reviewer-v1", 6)
        context = records.rating_context(self.owner, "covers")
        self.assertEqual(context["versions"], ["v1", "v2"])
        rows = {row["version"]: row for row in context["aspects"]["overall"]}
        self.assertEqual((rows["v1"]["operator"], rows["v1"]["prior"]), (4, None))
        self.assertEqual((rows["v2"]["operator"], rows["v2"]["prior"]), (9, {"version": "v1", "score": 4}))
        self.assertEqual(rows["v2"]["ai"], {"critic:web-reviewer-v1": 6})


if __name__ == "__main__":
    unittest.main()
