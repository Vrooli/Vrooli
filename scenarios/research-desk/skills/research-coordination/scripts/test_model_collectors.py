"""The tool-reading collectors (agent_time, failures, media_jobs, checks, renders) and model_checks.py, against real
records copied into testdata/collectors/ (provenance in its SOURCES.json):

- a settled device-control commission's PACKET, LAUNCH and SETTLEMENT, with five of its Codex rollouts (DC4 and DC5
  owners, an owner that names no workstream, the supervisor), outputs trimmed and tool inputs kept whole;
- the wave-1 MODEL.json files for device control, books and video;
- DC7's v0.4 route-matrix scorecard CSV;
- two NB9 book records and one NB4 record that cite Image Tools jobs, with those jobs as Image Tools lists them;
- a Motion Desk narration clip and its provider receipt, and a Motion Desk timing.json before and after the render
  stamp.
"""

import copy
import csv
import datetime as dt
import hashlib
import importlib.util
import json
import os
import shutil
import sys
import tempfile
import unittest
import unittest.mock
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
sys.path.insert(0, str(HERE / "model_collectors"))
import model  # noqa: E402
from research_model.schema import validate  # noqa: E402
from research_model.record import dedupe_key  # noqa: E402
import model_checks  # noqa: E402
import _rollouts  # noqa: E402
import _shared  # noqa: E402


def load(name):
    spec = importlib.util.spec_from_file_location(f"collector_{name}", HERE / "model_collectors" / f"{name}.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


agent_time, failures, media_jobs, checks, renders = (load(n) for n in
                                                     ("agent_time", "failures", "media_jobs", "checks", "renders"))

FIXTURES = HERE / "testdata" / "collectors"
RESEARCH = FIXTURES / "vrooli" / "research"
DEVICE, BOOKS, VIDEO = "device-control-and-ambient-devices", "niche-book-production", "ai-video-production-and-funnels"
COMMISSION = "device-fast-control-20261201"
JOBS = {j["id"]: j for j in json.loads((FIXTURES / "image-tools-jobs.json").read_text())["jobs"]}


def topic_dir(name, research=RESEARCH):
    return research / "topics" / name


def model_of(name, research=RESEARCH):
    return json.loads((topic_dir(name, research) / "model" / "MODEL.json").read_text())


def by(rows, *keys):
    return {tuple(r.get(k) for k in keys): r for r in rows}


MATRIX = "runs/device-fast-control-20261201/evidence/DC7-v04-api36-route-matrix-*.csv"


class FixtureHome(unittest.TestCase):
    """A writable copy of the fixture Vrooli home, for tests that settle, collect or write receipts."""

    def copy_home(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        shutil.copytree(FIXTURES / "vrooli", Path(temp.name) / "vrooli", copy_function=shutil.copy2)
        return Path(temp.name) / "vrooli" / "research"

    def assertValid(self, readings, topic, research=RESEARCH):
        t = model.Topic(research, topic)
        for r in readings:
            errors = validate(r, t.root["$defs"]["readingLine"], t.root, "reading") or t.reading_problems(r)
            self.assertEqual(errors, [], r)

    def results(self, research, check, target, rule, topic=DEVICE, files=None):
        """Record `rule` as the check's results rule in MODEL.json, then run the check for the one target."""
        path = topic_dir(topic, research) / "model" / "MODEL.json"
        data = json.loads(path.read_text())
        next(c for c in data["checks"] if c["id"] == check)["results"] = {"files": files or MATRIX, **rule}
        path.write_text(json.dumps(data))
        return model_checks.main(["run", "--home", str(research), "--topic", topic, "--check", check, "--target", target])

    def row_rule(self, **rule):
        return {"where": {"target": "<target>"}, "version_column": "suite_version", **rule}


class AttributionTest(unittest.TestCase):
    def setUp(self):
        self.m = _shared.Matcher(["NB1", "NB4", "NB9", "NB10", "NB2-LTC-CONTACT-APPROVAL"], ["AV8", "AV10"])

    def test_agent_paths_name_workstreams_by_whole_tokens(self):
        cases = {
            "/root/nb4_owner/nb4_reader_a": "NB4",
            "/root/book_nb10_r2": "NB10",          # the ID may follow a prefix
            "/root/nb1_owner/nb10_gap_audit": "NB10",  # the nearest naming segment decides
            "/root/nb4_owner/roblox_cut": "NB4",    # a segment naming nothing defers to its parent
            "/root/nb2_ltc_contact_approval_x": "NB2-LTC-CONTACT-APPROVAL",  # longest ID wins
            "/root/nb10x_owner": None,              # not a whole token
            "/root/nb1_nb4_compare": None,          # two workstreams
            "/root/av8_owner": None,                # another topic's workstream
            "/root/av8_owner/nb9_check": "NB9",
            "/root/book_architect": None,
            None: None,
        }
        for path, ws in cases.items():
            with self.subTest(path=path):
                self.assertEqual(self.m.agent_path(path), ws)

    def test_a_workstream_id_two_topics_share_needs_the_topic_key(self):
        ids = {"scryr-engine": ["SE1", "SE4"], "scenario-excellence": ["SE1", "SE2"]}
        engine, excellence = (_shared.Matcher.in_commission(ids, t) for t in ids)
        cases = {  # path: (scryr-engine, scenario-excellence)
            "/root/se1_owner": (None, None),                                     # shared ID, no key: nobody's
            "/root/scryr_engine_se1_owner": ("SE1", None),
            "/root/scenario_excellence_se1_owner/scenario_excellence_se1_reader_a": (None, "SE1"),
            "/root/scryr_engine_se1_owner/scryr_engine_helper": ("SE1", None),   # a key alone defers to the parent
            "/root/scryr_engine_se1_owner/se1_reader_a": (None, None),           # the unkeyed leaf decides: nobody's
            "/root/scryr_engine_se2_owner": (None, None),                        # SE2 is not scryr-engine's
            "/root/se4_owner": ("SE4", None),                                    # unshared IDs need no key
            "/root/se2_owner": (None, "SE2"),
        }
        for path, want in cases.items():
            with self.subTest(path=path):
                self.assertEqual((engine.agent_path(path), excellence.agent_path(path)), want)
        alone = _shared.Matcher.in_commission({"scryr-engine": ["SE1"]}, "scryr-engine")
        self.assertEqual((alone.name("se1_owner"), alone.name("scryr_engine_se1_owner")), ("SE1", "SE1"))

    def test_files_need_a_whole_folder_named_by_one_workstream(self):
        root = Path("/t")
        self.assertEqual(self.m.file_path(root / "runs/c/evidence/NB9/art/x.json", root), "NB9")
        self.assertEqual(self.m.file_path(root / "runs/c/nb4/x.json", root), "NB4")
        self.assertIsNone(self.m.file_path(root / "runs/c/NB9-art/x.json", root))
        self.assertIsNone(self.m.file_path(root / "runs/c/NB4/NB9/x.json", root))
        self.assertIsNone(self.m.file_path(root / "runs/c/AV8/x.json", root))
        self.assertIsNone(self.m.file_path(Path("/elsewhere/NB9/x.json"), root))


class ClassificationTest(unittest.TestCase):
    def test_family_is_the_last_simple_command(self):
        cases = {
            "date -u; stat -c '%y' /a /b": "stat",
            "cd /x && timeout 60 vrooli capacity claim --gpu": "vrooli capacity",
            "python3 - <<'PY'\nimport os\nPY\npython3 -I /s/needs_you.py write --file d": "python3 needs_you.py",
            "cat > /tmp/a.json <<EOF\n{\"x\": 1}\nEOF": "cat",
            "A=1 make -C api test; echo done": "make test",
            "rg -n foo /x | head -20": "head",
            "go test ./... -run TestX": "go test",
            "for f in a b; do\n  wc -l $f\ndone": "wc",
        }
        for command, family in cases.items():
            with self.subTest(command=command):
                self.assertEqual(_rollouts.family(command), family)

    def test_probes_are_answers_not_failures(self):
        self.assertTrue(_rollouts.is_probe("rg missing /x", 1, set()))
        self.assertTrue(_rollouts.is_probe("python3 -I /s/footprint.py diff --baseline b", 1, set()))
        self.assertTrue(_rollouts.is_probe("git status --short", 128, set()))
        self.assertTrue(_rollouts.is_probe("sed -n 1,5p /x", 2, {"read"}))
        self.assertFalse(_rollouts.is_probe("rg --bad-flag x", 2, set()))
        self.assertFalse(_rollouts.is_probe("go test ./...", 1, set()))
        self.assertFalse(_rollouts.is_probe("python3 -I /s/footprint.py diff", 2, set()))

    def test_record_writes_are_classified_by_path_and_tool(self):
        self.assertTrue(_rollouts.writes_record("cat > /r/cohorts/c/STATE.md <<'EOF'"))
        self.assertTrue(_rollouts.writes_record("*** Update File: /r/topics/t/LEDGER.md\n@@"))
        self.assertTrue(_rollouts.writes_record("tee -a /r/topics/t/runs/x/receipts/gpu.json"))
        self.assertTrue(_rollouts.writes_record("python3 -I /s/needs_you.py write --file d.json"))
        self.assertTrue(_rollouts.writes_record("python3 -I /s/model.py move --topic t --ws NB4 --did measure"))
        self.assertTrue(_rollouts.writes_record("python3 /s/model.py reading --topic t --ws NB4 --file r.json"))
        self.assertFalse(_rollouts.writes_record("python3 -I /s/model.py explain --topic t"))  # reading the model is work
        self.assertFalse(_rollouts.writes_record("cat /r/cohorts/c/STATE.md"))
        self.assertFalse(_rollouts.writes_record("*** Update File: /repo/api/main.go"))


class AgentTimeTest(FixtureHome):
    def test_settled_commission_gives_agent_hours_per_workstream(self):
        rows = agent_time.collect(topic_dir(DEVICE), model_of(DEVICE), None)
        self.assertEqual([(r["ws"], r["value"]) for r in rows], [("DC4", 0.022), ("DC5", 0.204), ("_supervision", 0.009)])
        self.assertEqual({r["source"]["kind"] for r in rows}, {"transcripts"})
        self.assertTrue(rows[2]["source"]["ref"].endswith("#agents=01a2330b-5887-7121-b5cc-63f54a15a4fd"))  # LAUNCH thread_id
        dc5 = rows[1]
        self.assertEqual((dc5["reading"], dc5["metric"], dc5["per"], dc5["run"]), ("fast", "agent_h", "window", COMMISSION))
        self.assertEqual(dc5["at"], "2026-12-03T17:44:41Z")
        sessions, agents = dc5["source"]["ref"].split("#agents=")
        self.assertTrue(Path(sessions).is_dir())
        self.assertEqual(agents, "/root/dc5_final,/root/dc5_fresh_2")  # the supervisor and plan_architect are absent
        self.assertValid(rows, DEVICE)

    def test_supervision_of_a_shared_commission_is_split_by_owner_hours(self):
        research = self.copy_home()
        packet = research / "cohorts" / COMMISSION / "PACKET.json"
        data = json.loads(packet.read_text())
        data["spec"]["topics"].append("planning")
        packet.write_text(json.dumps(data))
        planning = topic_dir("planning", research) / "model"
        planning.mkdir(parents=True)
        (planning / "MODEL.json").write_text(json.dumps({"workstreams": [{"id": "PLAN"}]}))  # names /root/plan_architect
        whole = agent_time.collect(topic_dir(DEVICE), model_of(DEVICE), None)[-1]["value"]
        parts = [next(r for r in agent_time.collect(topic_dir(t, research), model_of(t, research), None)
                      if r["ws"] == "_supervision") for t in (DEVICE, "planning")]
        self.assertAlmostEqual(sum(r["value"] for r in parts), whole, places=2)
        self.assertGreater(parts[0]["value"], parts[1]["value"])
        self.assertIn("serving 2 topics", parts[0]["unit"])
        self.assertEqual([r["ws"] for r in agent_time.collect(topic_dir("planning", research), model_of("planning", research), None)],
                         ["PLAN", "_supervision"])

    def test_shared_workstream_ids_are_attributed_by_topic_key(self):
        """DC5 in a second topic of the commission: unkeyed DC5 threads count for neither topic; keyed ones for
        the topic their key names, so the hours are never counted twice."""
        research = self.copy_home()
        packet = research / "cohorts" / COMMISSION / "PACKET.json"
        data = json.loads(packet.read_text())
        data["spec"]["topics"].append("smart-home")
        packet.write_text(json.dumps(data))
        smart = topic_dir("smart-home", research) / "model"
        smart.mkdir(parents=True)
        (smart / "MODEL.json").write_text(json.dumps({"workstreams": [{"id": "DC5"}]}))

        def hours(topic):
            return {r["ws"]: r["value"] for r in agent_time.collect(topic_dir(topic, research), model_of(topic, research), None)}

        self.assertNotIn("DC5", hours(DEVICE))
        self.assertNotIn("DC5", hours("smart-home"))
        self.assertIn("DC4", hours(DEVICE))  # unshared IDs are unaffected
        sessions = research.parent / "state"
        for rollout in sessions.rglob("rollout-*.jsonl"):
            text = rollout.read_text()
            text = text.replace('/root/dc5_final', '/root/device_control_and_ambient_devices_dc5_final')
            rollout.write_text(text.replace('/root/dc5_fresh_2', '/root/smart_home_dc5_fresh_2'))
        device, home = hours(DEVICE), hours("smart-home")
        self.assertGreater(device["DC5"], 0)
        self.assertGreater(home["DC5"], 0)
        self.assertAlmostEqual(device["DC5"] + home["DC5"], 0.204, places=2)  # the single-topic total, split

    def test_running_commission_is_unknown_not_zero(self):
        research = self.copy_home()
        (research / "cohorts" / COMMISSION / "SETTLEMENT.json").unlink()
        self.assertEqual(agent_time.collect(topic_dir(DEVICE, research), model_of(DEVICE), None), [])
        self.assertEqual(failures.collect(topic_dir(DEVICE, research), model_of(DEVICE), None), [])

    def test_status_measures_open_retry_time_without_finalizing_the_window(self):
        from research_model.status import evaluate
        research = self.copy_home()
        settlement = research / "cohorts" / COMMISSION / "SETTLEMENT.json"
        settlement.unlink()
        topic = model.Topic(research, DEVICE)
        now = dt.datetime(2026, 12, 3, 18, tzinfo=dt.timezone.utc)
        status, _ = evaluate(topic, now)
        row = next(w for w in status["workstreams"] if w["id"] == "DC5")
        self.assertEqual(row["readings"]["sound"]["state"], "known")
        self.assertIn("open commission", row["readings"]["sound"]["unit"])
        self.assertAlmostEqual(row["debt"]["hours"], 0.204, places=3)
        self.assertAlmostEqual(row["debt"]["interest_h"], 0.004, places=3)
        self.assertEqual(model.Topic(research, DEVICE).readings, topic.readings)
        with unittest.mock.patch.object(_rollouts, "threads", side_effect=FileNotFoundError):
            unavailable, _ = evaluate(topic, now)
            row = next(w for w in unavailable["workstreams"] if w["id"] == "DC5")
            self.assertIsNone(row["debt"]["interest_h"])
        settlement.write_text("{}")
        self.assertEqual(failures.open_windows(topic.dir.parent, topic.model, set()), {})
        self.assertTrue(failures.collect(topic.dir.parent, topic.model, None))

    def test_no_tool_results_do_not_establish_zero_retry_time(self):
        with unittest.mock.patch.object(_rollouts, "threads") as read:
            thread = _rollouts.Thread("owner", None, 1, "/root/dc5_owner")
            thread.times = [dt.datetime(2026, 12, 3, 18), dt.datetime(2026, 12, 3, 18, 1)]
            read.return_value = {"owner": thread}
            self.assertEqual(failures.collect(topic_dir(DEVICE), model_of(DEVICE), None), [])

    def test_contracted_closeout_and_resolution_commission_is_collectable(self):
        research = self.copy_home()
        commission = research / "cohorts" / COMMISSION
        (commission / "SETTLEMENT.json").unlink()
        (commission / "CLOSEOUT.json").write_text(json.dumps({"disposition": "contracted"}))
        (commission / "RESOLUTION.device-control-and-ambient-devices.json").write_text(json.dumps({"disposition": "continue"}))

        rows = failures.collect(topic_dir(DEVICE, research), model_of(DEVICE, research), None)

        self.assertTrue(rows)
        self.assertTrue(all(row["source"]["kind"] == "transcripts" for row in rows))
        self.assertTrue(any(row["metric"] == "interest_h" for row in rows))
        self.assertValid(rows, DEVICE, research)

    def test_collected_commission_is_not_read_again(self):
        research = self.copy_home()
        target = topic_dir(DEVICE, research)
        first = agent_time.collect(target, model_of(DEVICE), None)
        with (target / "model" / "readings.jsonl").open("a") as fh:
            fh.write(json.dumps(first[0]) + "\n")
        self.assertEqual(agent_time.collect(target, model_of(DEVICE), None), [])
        self.assertNotEqual(failures.collect(target, model_of(DEVICE), None), [])  # each collector tracks its own metrics


class FailuresTest(FixtureHome):
    def test_runs_interest_and_record_share_from_real_rollouts(self):
        rows = failures.collect(topic_dir(DEVICE), model_of(DEVICE), None)
        runs = [(r["ws"], r["source"]["ref"].split("#agent=")[1], r["value"]) for r in rows if r["metric"] == "failure"]
        self.assertEqual(runs, [("DC4", "/root/dc4_fresh_2", 0), ("DC5", "/root/dc5_fresh_2", 0), ("DC5", "/root/dc5_final", 1)])
        window = by([r for r in rows if r["metric"] != "failure"], "ws", "metric")
        self.assertEqual(window[("DC4", "interest_h")]["value"], 0.001)
        self.assertEqual(window[("DC5", "interest_h")]["value"], 0.004)
        self.assertEqual(window[("DC4", "record_share")]["value"], 0)
        self.assertEqual(window[("DC5", "record_share")]["value"], 0.1021)
        self.assertEqual(window[("_supervision", "record_share")]["value"], 0)  # its first 40 lines write no record
        for r in rows:
            self.assertEqual((r["reading"], r["run"], r["source"]["kind"]), ("sound", COMMISSION, "transcripts"))
            self.assertEqual(r["per"], "run" if r["metric"] == "failure" else "window")
        self.assertTrue(Path(runs and rows[0]["source"]["ref"].split("#")[0]).is_file())
        self.assertValid(rows, DEVICE)

    def test_dc5_final_stops_on_an_unrecovered_command(self):
        thread = next(t for t in _rollouts.threads(_rollouts.codex_sessions(RESEARCH) / "39c1e6dd-b21f-4981-888c-1711d067a7e8").values()
                      if t.path == "/root/dc5_final")
        interest, stopped = failures.recovery(thread)
        self.assertTrue(stopped)
        self.assertAlmostEqual(interest, 15.644, places=2)

    def test_retry_loops_count_once_and_end_when_set_aside(self):
        t0 = dt.datetime(2026, 12, 3, tzinfo=dt.timezone.utc)
        at = lambda s: t0 + dt.timedelta(seconds=s)  # noqa: E731
        steps = [("go test", False, 0), ("go build", False, 30), ("go test", True, 60), ("go build", True, 90),
                 ("vrooli capacity", False, 100), ("rg", True, 900), ("vrooli capacity", True, 1600),
                 ("apply_patch /x/a.go", False, 1700)]
        thread = _rollouts.Thread("t", None, 1, "/root/dc1_owner", [], [at(s) for s in range(0, 1701, 100)] + [at(30), at(60), at(90)],
                                  [_rollouts.Step(at(s), f, ok) for f, ok, s in steps], [])
        thread.times.sort()
        interest, stopped = failures.recovery(thread)
        self.assertEqual(interest, 90)  # 0..90 once; the capacity loop was set aside after 800 idle-free seconds
        self.assertFalse(stopped)  # the failed patch is an edit, redone another way


class MediaJobsTest(FixtureHome):
    def setUp(self):
        self.original = media_jobs.image_jobs
        media_jobs.image_jobs = lambda: copy.deepcopy(JOBS)
        self.addCleanup(setattr, media_jobs, "image_jobs", self.original)

    def test_cited_jobs_give_cost_and_time_per_picture_by_route(self):
        rows = media_jobs.collect(topic_dir(BOOKS), model_of(BOOKS), None)
        self.assertEqual([(r["ws"], r["capability"], r["route"], r["metric"]) for r in rows],
                         [("NB9", "pictures", "local-flux-klein-4b", "wall_s"), ("NB9", "pictures", "local-flux-klein-4b", "gpu_s")])
        wall, gpu = rows
        self.assertEqual((wall["value"], wall["reading"], wall["per"], wall["drivers"]), (98.27, "fast", "picture", {"jobs": 4}))
        self.assertEqual((gpu["value"], gpu["reading"]), (98.27, "cheap"))
        cited = wall["source"]["ref"].removeprefix("image-tools jobs get ").split()
        self.assertEqual(len(cited), 4)
        for job_id in cited:
            job = JOBS[job_id]
            self.assertEqual((job["operation"], job["request"]["model_id"], job["result_meta"]["execution_device"]),
                             ("text_to_image", "flux-2-klein-4b", "gpu"))
        self.assertValid(rows, BOOKS)

    def test_left_out_shared_untimed_and_repair_jobs(self):
        cites = media_jobs.citations(topic_dir(BOOKS))
        operations = {}
        for job_id in cites:
            job = JOBS.get(job_id)
            if job:
                operations.setdefault(job["operation"], set()).add(job_id)
        self.assertEqual({k: len(v) for k, v in operations.items()}, {"text_to_image": 12, "print_prep": 6, "inpaint": 2})
        matcher = _shared.Matcher(_shared.workstream_ids(model_of(BOOKS)))
        shared = [j for j in operations["text_to_image"] if media_jobs.owner(cites[j], matcher, topic_dir(BOOKS)) is None]
        self.assertEqual(len(shared), 8)  # cited by NB4 and NB9 records: unattributed
        self.assertTrue(all(media_jobs.seconds(JOBS[j]) is None for j in operations["print_prep"]))  # one instant

    def test_paid_cost_is_kept_and_unreadable_image_tools_gives_nothing(self):
        jobs = copy.deepcopy(JOBS)
        for job in jobs.values():
            job["result_meta"] = {k: v for k, v in (job.get("result_meta") or {}).items() if k not in ("execution_device", "gpu_uuid")}
            job["result_meta"]["cost_usd"] = "0.04"
        media_jobs.image_jobs = lambda: jobs
        metrics = {r["metric"]: r["value"] for r in media_jobs.collect(topic_dir(BOOKS), model_of(BOOKS), None)}
        self.assertEqual(metrics, {"wall_s": 98.27, "cash_usd": 0.04})  # no GPU proof, no gpu_s
        media_jobs.image_jobs = lambda: None
        self.assertEqual(media_jobs.collect(topic_dir(BOOKS), model_of(BOOKS), None), [])

    def test_voice_receipts_give_synthesis_time_per_narrated_minute(self):
        [row] = media_jobs.collect(topic_dir(VIDEO), model_of(VIDEO), None)
        self.assertEqual((row["ws"], row["capability"], row["route"], row["per"], row["metric"]),
                         ("AV1", "voices", "kale", "narrated minute", "wall_s"))
        receipt = json.loads(Path(row["source"]["ref"]).read_text())
        seconds = media_jobs.clip_seconds(Path(row["source"]["ref"].replace(".provider.json", ".wav")))
        self.assertAlmostEqual(row["value"], receipt["latency_ms"] / 1000 / (seconds / 60), places=1)
        self.assertValid([row], VIDEO)


class ModelChecksTest(FixtureHome):

    def readings(self, research):
        path = topic_dir(DEVICE, research) / "model" / "readings.jsonl"
        return [json.loads(line) for line in path.read_text().splitlines()]

    def test_dc7_results_reproduce_the_recorded_verdicts(self):
        research = self.copy_home()
        before = len(self.readings(research))
        faster = {"lower": {"route": "decide_accurate_controller"}, "than": {"route": "direct_agent_baseline"}}
        self.assertEqual(self.results(research, "dc7-suite-success", "api36-emulator",
                                      self.row_rule(rate="success", min=0.9, each="route")), 0)
        self.assertEqual(self.results(research, "dc7-controller-faster", "api36-emulator", self.row_rule(column="wall_ms", **faster)), 0)
        self.assertEqual(self.results(research, "dc7-controller-cheaper", "api36-emulator", self.row_rule(column="cost_usd", **faster)), 0)
        added = self.readings(research)[before:]
        self.assertEqual([(r["check"], r["target"], r["value"], r["version"]) for r in added],
                         [("dc7-suite-success", "api36-emulator", 1, "0.4.0"), ("dc7-controller-faster", "api36-emulator", 0, "0.4.0"),
                          ("dc7-controller-cheaper", "api36-emulator", 0, "0.4.0")])
        manual = by([r for r in self.readings(research)[:before] if r["metric"] == "check"], "check", "target")
        for r in added[:2]:  # the owner's hand-typed readings for the same file agree
            self.assertEqual(manual[(r["check"], r["target"])]["value"], r["value"])
        receipt = json.loads(Path(added[1]["source"]["ref"]).read_text())
        self.assertEqual(receipt["detail"]["groups"]["all"]["lower"]["value"], 8411.5)
        self.assertEqual(receipt["detail"]["groups"]["all"]["than"]["value"], 8273.0)
        self.assertEqual(receipt["files"][0]["modified_at"], added[1]["at"])
        self.assertValid(added, DEVICE, research)
        # the collector re-reads the receipts, and model.py's dedupe key drops them
        again = checks.receipt_readings(topic_dir(DEVICE, research))
        self.assertEqual({dedupe_key(r) for r in again}, {dedupe_key(r) for r in added})

    def test_unmeasured_target_is_unknown_and_appends_nothing(self):
        research = self.copy_home()
        before = len(self.readings(research))
        self.assertEqual(self.results(research, "dc7-suite-success", "moto-g7", self.row_rule(rate="success", min=0.9)), 1)
        self.assertEqual(len(self.readings(research)), before)
        [receipt] = (topic_dir(DEVICE, research) / "model" / "receipts").glob("check-dc7-suite-success-moto-g7-*.json")
        self.assertEqual(json.loads(receipt.read_text())["state"], "unknown")

    def test_wave1_commands_with_prose_placeholders_are_refused_before_running(self):
        research = self.copy_home()
        code, result = model_checks.cmd_run(research, type("A", (), {"topic": DEVICE, "check": "dc7-suite-success",
                                                                       "target": None, "timeout": 5})())
        self.assertEqual(code, 1)
        self.assertEqual({r["target"] for r in result["checks"]}, {"hisense-google-tv", "moto-g7", "api36-emulator"})
        self.assertTrue(all("<scorecard.csv>" in r["refused"] for r in result["checks"]))
        self.assertFalse((topic_dir(DEVICE, research) / "model" / "receipts").exists())

    def test_runnable_command_runs_per_target_with_a_receipt(self):
        research = self.copy_home()
        path = topic_dir(DEVICE, research) / "model" / "MODEL.json"
        data = json.loads(path.read_text())
        check = next(c for c in data["checks"] if c["id"] == "dc1-install-readback")
        check["command"] = 'case <target> in api36-emulator) exit 0;; moto-g7) exit 75;; *) echo "no readback" >&2; exit 3;; esac'
        path.write_text(json.dumps(data))
        before = len(self.readings(research))
        code, result = model_checks.cmd_run(research, type("A", (), {"topic": DEVICE, "check": "dc1-install-readback",
                                                                       "target": None, "timeout": 30})())
        self.assertEqual(code, 1)  # moto-g7 could not run
        self.assertEqual({r["target"]: r["value"] for r in result["checks"]},
                         {"hisense-google-tv": 0, "moto-g7": None, "api36-emulator": 1})
        added = self.readings(research)[before:]
        self.assertEqual(sorted((r["target"], r["value"]) for r in added), [("api36-emulator", 1), ("hisense-google-tv", 0)])
        receipt = json.loads(Path(next(r for r in added if r["value"] == 0)["source"]["ref"]).read_text())
        self.assertEqual((receipt["exit_code"], receipt["state"], receipt["stderr_tail"]), (3, "fail", "no readback\n"))
        self.assertGreaterEqual(receipt["wall_s"], 0)
        self.assertLessEqual(receipt["started_at"], receipt["finished_at"])
        self.assertEqual(receipt["command"].split(")")[0], "case hisense-google-tv in api36-emulator")
        self.assertValid(added, DEVICE, research)

    def test_exit_75_preserves_a_structured_unknown_reason(self):
        result = model_checks.run_command(
            Path("."), "printf '%s\\n' '{\"unknown\":\"managed windows are not verified\"}'; exit 75", "T01", 5,
        )
        self.assertIsNone(result["value"])
        self.assertEqual(result["exit_code"], 75)
        self.assertEqual(result["detail"]["unknown"], "managed windows are not verified")

    def test_exit_75_without_a_structured_reason_keeps_the_generic_unknown(self):
        result = model_checks.run_command(Path("."), "printf 'temporarily unavailable\\n'; exit 75", "T01", 5)
        self.assertIsNone(result["value"])
        self.assertEqual(result["detail"]["unknown"], "exit 75: the check could not run here")

    def test_isolated_command_gets_a_private_output_folder_and_cannot_write_topic_files(self):
        with tempfile.TemporaryDirectory() as temporary:
            topic = Path(temporary) / "research" / "topics" / "sample"
            evidence = topic / "evidence"
            evidence.mkdir(parents=True)
            protected = evidence / "source.txt"
            protected.write_text("owner evidence")
            result = model_checks.run_command(
                topic.parent, f"printf 'check output' > \"$VROOLI_CHECK_OUTPUT_DIR/result.txt\"; "
                f"printf 'changed' > '{protected}' 2>/dev/null || true; "
                "test -s \"$VROOLI_CHECK_OUTPUT_DIR/result.txt\"",
                "T01", 10, sandbox_topic=topic,
            )
            self.assertEqual(result["value"], 1)
            self.assertEqual(result["detail"]["isolation"]["state"], "enforced")
            self.assertEqual(protected.read_text(), "owner evidence")
            output, = result["isolated_output"]
            self.assertEqual(output["path"], "result.txt")
            self.assertEqual(output["bytes"], len("check output"))
            self.assertEqual(output["sha256"], hashlib.sha256(b"check output").hexdigest())

    def test_isolated_command_refuses_to_run_without_the_sandbox(self):
        with tempfile.TemporaryDirectory() as temporary:
            topic = Path(temporary) / "topic"
            topic.mkdir()
            with unittest.mock.patch.object(model_checks.subprocess, "run", side_effect=FileNotFoundError("bwrap")):
                result = model_checks.run_command(topic.parent, "touch outside.txt", "T01", 5, sandbox_topic=topic)
        self.assertIsNone(result["value"])
        self.assertEqual(result["detail"]["isolation"]["state"], "unavailable")
        self.assertIn("not run", result["detail"]["unknown"])

    def test_command_waits_for_test_genie_terminal_verdict_before_passing(self):
        accepted = unittest.mock.Mock(returncode=0, stdout=(
            "Queued Test Genie run.\n"
            "test-genie runs wait --json --timeout=3600 personal-planner run-123\n"), stderr="")
        failed = unittest.mock.Mock(returncode=1, stdout='{"status":"failed"}\n', stderr="Error: run failed\n")
        with unittest.mock.patch.object(model_checks.subprocess, "run", side_effect=[accepted, failed]) as run:
            result = model_checks.run_command(Path("."), "make test", "T01", 60)
        self.assertEqual(run.call_count, 2)
        self.assertEqual(run.call_args_list[1].args[0], [
            "test-genie", "runs", "wait", "--json", "--timeout=3600", "personal-planner", "run-123"])
        self.assertEqual(result["value"], 0)
        self.assertEqual(result["detail"]["wait_exit_code"], 1)
        self.assertIn("wait_command", result["detail"])

    def test_test_genie_admission_without_wait_handle_is_unknown(self):
        accepted = unittest.mock.Mock(returncode=0, stdout="test-genie\n▶ run run-123 started; no wait handle printed.\n", stderr="")
        with unittest.mock.patch.object(model_checks.subprocess, "run", return_value=accepted) as run:
            result = model_checks.run_command(Path("."), "make test", "T01", 60)
        self.assertEqual(run.call_count, 1)
        self.assertIsNone(result["value"])
        self.assertIn("did not print a wait command", result["detail"]["unknown"])

    def test_results_rule_in_the_model_is_evaluated_by_the_collector(self):
        data = model_of(DEVICE)
        check = next(c for c in data["checks"] if c["id"] == "dc7-suite-success")
        check["results"] = {"files": MATRIX, "where": {"target": "<target>"}, "rate": "success", "min": 0.9,
                            "each": "route", "version_column": "suite_version"}
        rows = checks.collect(topic_dir(DEVICE), data, None)
        self.assertEqual([(r["check"], r["target"], r["value"], r["version"]) for r in rows],
                         [("dc7-suite-success", "api36-emulator", 1, "0.4.0")])  # the TV and the phone have no rows
        self.assertIn("#sha256=", rows[0]["source"]["ref"])
        self.assertValid(rows, DEVICE)
        self.assertEqual(model_checks.check_rule({"files": "x.csv", "rate": "success"}), ["a rate rule needs min (a number)"])


class ResultsRuleTest(FixtureHome):
    # the live model's rule
    SUITE = {"files": "runs/device-fast-control-20261201/evidence/DC7-v*-route-matrix-*.csv",
             "where": {"target": "<target>"}, "rate": "success", "min": 0.9, "each": "route", "version_column": "suite_version"}
    SEARCH = "search-hub-retrieval"

    def test_each_target_reads_the_newest_file_with_its_rows(self):
        research = self.copy_home()
        evidence = topic_dir(DEVICE, research) / "runs" / COMMISSION / "evidence"
        old = evidence / "DC7-v04-api36-route-matrix-20261202.csv"
        # a later scorecard for the phone only, made from the real rows with half the controller runs failed
        with old.open(newline="") as fh:
            rows = list(csv.DictReader(fh))
        failed = 0
        for row in rows:
            row["target"] = "moto-g7"
            if row["route"] == "decide_accurate_controller" and failed < 5:
                row["success"], failed = "false", failed + 1
        newer = evidence / "DC7-v05-moto-route-matrix-20261210.csv"
        with newer.open("w", newline="") as fh:
            writer = csv.DictWriter(fh, fieldnames=list(rows[0]))
            writer.writeheader()
            writer.writerows(rows)
        later = old.stat().st_mtime + 86400
        os.utime(newer, (later, later))
        topic = topic_dir(DEVICE, research)
        phone, emulator, tv = (model_checks.evaluate(topic, self.SUITE, t) for t in ("moto-g7", "api36-emulator", "hisense-google-tv"))
        self.assertEqual((phone["value"], Path(phone["files"][0]["path"]).name), (0, newer.name), phone["detail"])
        self.assertEqual(phone["detail"]["groups"]["decide_accurate_controller"]["rate"], 0.5)
        self.assertEqual((emulator["value"], Path(emulator["files"][0]["path"]).name), (1, old.name))  # not blanked
        self.assertIsNone(tv["value"])
        self.assertIn("has rows for", tv["detail"]["unknown"])

    def test_summary_value_rule_reads_the_real_search_hub_scorecard(self):
        data = model_of(self.SEARCH)
        check = next(c for c in data["checks"] if c["id"] == "sh2-actionable-recall")
        self.assertEqual(model_checks.check_rule(check["results"]), [])
        t = model.Topic(RESEARCH, self.SEARCH)
        self.assertEqual(validate(data, t.root, t.root), [])
        rows = checks.collect(topic_dir(self.SEARCH), data, None)
        self.assertEqual([(r["check"], r["target"], r["value"]) for r in rows],
                         [("sh2-actionable-recall", "provider-direct tier", 0), ("sh2-actionable-recall", "federated tier", 0)])
        self.assertValid(rows, self.SEARCH)
        result = model_checks.evaluate(topic_dir(self.SEARCH), check["results"], "provider-direct tier")
        self.assertEqual(result["detail"]["values"]["tiers.provider_direct.part_recall.rate"],
                         {"value": 0.6667, "min": 0.9, "pass": False})

    def test_summary_value_paths_bounds_and_fallback(self):
        research = self.copy_home()
        topic = topic_dir(self.SEARCH, research)
        rule = lambda **k: {"files": "runs/*/SH1/evidence/*scorecard.json", **k}  # noqa: E731
        check = lambda spec, target="any": model_checks.evaluate(topic, spec, target)  # noqa: E731
        self.assertEqual(check(rule(value="tiers.provider_direct.part_recall.n", equals=27))["value"], 1)
        self.assertEqual(check(rule(value='by_group["G5"].task_direct.n', max=8))["value"], 1)
        self.assertEqual(check(rule(value="by_family.compound-multi-owner.part_direct.rate", min=0.7))["value"], 0)
        self.assertEqual(check(rule(value="limitations[4]", equals="No candidate comparison or tuning has occurred."))["value"], 1)
        self.assertEqual(check(rule(value="tiers.<target>.task_complete_usefulness.rate", min=0.6), "provider_direct")["value"], 1)
        self.assertIsNone(check(rule(value={"federated tier": "tiers.federated.degraded_parts"}, max=0))["value"])  # unnamed target
        missing = check(rule(value="tiers.candidate.part_recall.rate", min=0.9))
        self.assertIsNone(missing["value"])
        self.assertIn("no matching file holds", missing["detail"]["unknown"])
        # a newer scorecard without the path does not hide the older one that has it
        newer = topic / "runs" / "search-hub-retrieval-20261119" / "SH1" / "evidence" / "candidate-scorecard.json"
        newer.write_text(json.dumps({"tiers": {}}))
        found = check(rule(value="tiers.provider_direct.part_recall.success", min=18))
        self.assertEqual((found["value"], Path(found["files"][0]["path"]).name), (1, "baseline-v2-scorecard.json"))
        newer.write_text(json.dumps({"tiers": {"provider_direct": {"part_recall": {"success": 12}}}}))
        found = check(rule(value="tiers.provider_direct.part_recall.success", min=18))
        self.assertEqual((found["value"], Path(found["files"][0]["path"]).name), (0, "candidate-scorecard.json"))

    def test_rule_shapes_are_checked(self):
        cases = {
            "x": {"files": "f.json", "value": "a.b"},
            "y": {"files": "f.json", "value": "a.b", "min": 1, "max": 2},
            "z": {"files": "f.json", "value": "a.b", "min": "high"},
            "w": {"files": "f.json", "value": {"t": []}, "min": 1},
            "v": {"files": "f.json", "value": "a", "rate": "success", "min": 1},
            "u": {"files": "f.json", "value": "a", "min": 1, "where": {"target": "<target>"}},
        }
        expected = {"x": "a value rule needs exactly one of min, max or equals",
                    "y": "a value rule needs exactly one of min, max or equals", "z": "min must be a number",
                    "w": "value must be a path, or an object mapping each target to a path or a list of paths",
                    "v": "results needs exactly one of rate, column or value",
                    "u": "a value rule takes no row options (where, each, min_rows, version_column, stat, ...)"}
        for name, spec in cases.items():
            with self.subTest(name=name):
                self.assertIn(expected[name], model_checks.check_rule(spec))
        self.assertEqual(model_checks.check_rule({"files": "f.json", "value": {"t": ["a", "b"]}, "equals": True}), [])

    def test_value_rule_recorded_in_the_model_is_run(self):
        research = self.copy_home()
        code = self.results(research, "sh2-actionable-recall", "federated tier",
                            {"value": "tiers.federated.owner_attributed_part_recall.rate", "min": 0.9},
                            topic=self.SEARCH, files="runs/*/SH1/evidence/*scorecard.json")
        self.assertEqual(code, 0)
        [receipt] = (topic_dir(self.SEARCH, research) / "model" / "receipts").glob("check-*.json")
        data = json.loads(receipt.read_text())
        self.assertEqual((data["value"], data["results"]["value"], data["detail"]["values"]
                          ["tiers.federated.owner_attributed_part_recall.rate"]["value"]),
                         (0, "tiers.federated.owner_attributed_part_recall.rate", 0.037))


class RendersTest(FixtureHome):
    def test_stamped_receipts_give_render_wall_time(self):
        [row] = renders.collect(topic_dir(VIDEO), model_of(VIDEO), None)
        self.assertEqual((row["ws"], row["metric"], row["value"], row["per"], row["run"]),
                         ("AV1", "wall_s", 42.5, "run", "riemann-feature-20261128"))
        self.assertEqual(row["drivers"], {"tool": "motion-desk/render.py", "output_seconds": 58.6})
        self.assertTrue(row["source"]["ref"].endswith("AV1/opening-stamped/timing.json"))  # the unstamped copy gives nothing
        self.assertValid([row], VIDEO)

    def test_list_receipts_give_one_reading_per_file(self):
        research = self.copy_home()
        folder = topic_dir(VIDEO, research) / "runs" / "thumbs-20261204" / "AV9"
        folder.mkdir(parents=True)
        stamp = {"tool": "media-production/thumbnails.py", "started_at": "2026-12-04T10:00:00.000Z",
                 "finished_at": "2026-12-04T10:00:02.250Z", "wall_s": 2.25}
        (folder / "exports.json").write_text(json.dumps([{"file": "a.jpg", "render": stamp | {"outputs": ["a.jpg"]}},
                                                         {"file": "b.jpg", "sha256": "x"}]))
        rows = [r for r in renders.collect(topic_dir(VIDEO, research), model_of(VIDEO), None) if r["ws"] == "AV9"]
        self.assertEqual([(r["value"], r["at"], r["source"]["ref"].rsplit("/", 1)[1]) for r in rows],
                         [(2.25, "2026-12-04T10:00:02Z", "exports.json#a.jpg")])


if __name__ == "__main__":
    unittest.main()
