"""Independent-home and recovery tests for supervision.py."""

from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timedelta, timezone
import json
import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
from types import SimpleNamespace
from unittest import mock


SCRIPT = Path(__file__).with_name("supervision.py")
DEFAULT_SUPERVISOR_RUN = "123e4567-e89b-12d3-a456-426614174000"
GATE_TOPIC = "device-control-and-ambient-devices"
GATE_CHECK = "dc1-vocabulary"
GATE_TARGET = "emulator"
sys.path.insert(0, str(SCRIPT.parent))
import supervision as supervision_module  # noqa: E402


class IdentityAvailabilityTests(unittest.TestCase):
    def test_restart_and_refusal_both_keep_decision_unattributed(self):
        for detail, expected in (("dial tcp: connection refused", "recorded review deadline"),
                                 ("api error (403)", "could not verify")):
            with mock.patch.dict(os.environ, VROOLI_AGENT_IDENTITY_TOKEN="fixture"), \
                    mock.patch.object(shutil, "which", return_value="/fixture"), \
                    mock.patch.object(subprocess, "run", return_value=SimpleNamespace(
                        returncode=1, stderr=detail+" private-detail")):
                with self.assertRaisesRegex(ValueError, expected) as caught:
                    supervision_module.verified_actor_run_id(None)
                self.assertNotIn("private-detail", str(caught.exception))


def result_contract_for(research_home: Path, topic_name: str, workstream_id: str) -> dict:
    topic = supervision_module.model.Topic(research_home, topic_name)
    status, _ = supervision_module.model.evaluate(topic)
    workstream = next(row for row in topic.model["workstreams"] if row["id"] == workstream_id)
    measured = next(row for row in status["workstreams"] if row["id"] == workstream_id)
    return supervision_module.result_contracts.snapshot(topic, measured, workstream)


class SupervisionTest(unittest.TestCase):
    ROOT_RUN = "123e4567-e89b-12d3-a456-426614174000"
    NESTED_RUN = "d9428888-122b-4e19-a5b0-f98e85b10161"
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.home = Path(temporary.name)
        self.deadline = (datetime.now(timezone.utc) + timedelta(hours=1)).isoformat()
        self.research_home = self.home / "research"
        source = SCRIPT.parent / "testdata" / "model" / "niche-book-production"
        shutil.copytree(source, self.research_home / "topics" / "niche-book-production")
        evidence_path = self.research_home / "evidence" / "mode-dwell.md"
        evidence_path.parent.mkdir(parents=True)
        evidence_path.write_text("commissioned test allocation\n", encoding="utf-8")
        evidence_hash = hashlib.sha256(evidence_path.read_bytes()).hexdigest()
        model_path = self.research_home / "topics" / "niche-book-production" / "model" / "MODEL.json"
        data = json.loads(model_path.read_text())
        for workstream in data["workstreams"]:
            workstream["mode_dwell"] = {
                "seconds": {"optimize": 7200, "monitor": 7200, "recover": 7200, "calibrate": 7200},
                "basis": "commissioned",
                "evidence": [{"path": "evidence/mode-dwell.md", "sha256": evidence_hash}],
                "revision": "test-r1",
            }
        model_path.write_text(json.dumps(data))
        self.set_state()
        self.managed_env_current = None

    def set_state(self, *, next_review=None, allowance_end=None):
        next_review = next_review or self.deadline
        allowance_end = allowance_end or (datetime.fromisoformat(self.deadline) + timedelta(hours=1)).isoformat()
        self.home.mkdir(parents=True, exist_ok=True)
        last_sweep = (datetime.fromisoformat(next_review) - timedelta(hours=1)).isoformat()
        (self.home / "STATE.md").write_text(
            f"Commission: test\nLast sweep: {last_sweep}\nNext review: {next_review}\n"
            f"Allowance end: {allowance_end}\n",
            encoding="utf-8",
        )

    def invoke(self, command, *flags, succeeds=True, env=None, home=None):
        home = home or self.home
        if command in ("query", "close", "renew", "exit") and "--goal-home" not in flags:
            flags = (*flags, "--goal-home", str(self.research_home))
        if env is None:
            env = self.managed_env_current
            if env is None:
                env = os.environ.copy()
                env.pop("VROOLI_AGENT_IDENTITY_TOKEN", None)
        result = subprocess.run(
            [sys.executable, "-I", str(SCRIPT), command, "--home", str(home), *flags],
            text=True, capture_output=True, check=False, env=env,
        )
        if succeeds:
            self.assertEqual(result.returncode, 0, result.stderr)
            return json.loads(result.stdout)
        self.assertNotEqual(result.returncode, 0, result.stdout)
        return result.stderr

    def record(self, *options, **kwargs):
        supervisor_run_id = kwargs.pop("supervisor_run_id", None)
        env = kwargs.get("env")
        if supervisor_run_id is not None and env is None:
            env = self.managed_actor_env(supervisor_run_id)
            kwargs["env"] = env
        elif supervisor_run_id is None:
            self.managed_env_current = env if env and env.get("VROOLI_AGENT_IDENTITY_TOKEN") else None
        actor_flags = ("--actor-run-id", supervisor_run_id) if supervisor_run_id else ()
        return self.invoke(
            "record", "--role", "research-manager", "--subject", "topic:demo",
            "--cause", "stalled-landing", "--reason", "The verifier's result is pending.",
            "--evidence", "cohorts/window/STATE.md#landing", "--mode", "recover",
            "--episode", "landing-episode", "--next-observation", "Read verifier result",
            "--review-by", self.deadline, "--exit-condition", "Verifier result is available",
            "--goal-home", str(self.research_home), "--goal-topic", "niche-book-production",
            "--goal-workstream", "NB1",
            "--action", "wait", *actor_flags, *options, **kwargs,
        )

    def managed_actor_env(self, actor_run_id):
        """Give identity-specific tests a verified fake identity and exact complete launch tree."""
        root_run_id = self.ROOT_RUN
        if self.home.parent.name != "cohorts":
            self.commission_home(managed_run_id=root_run_id, session_id=None, thread_id=None)
        launch = {"schema": "research-desk.launch/v1", "commission_id": self.home.name,
                  "managed_run_id": root_run_id}
        (self.home / "LAUNCH.json").write_text(json.dumps(launch), encoding="utf-8")
        nodes = [] if actor_run_id == root_run_id else [{
            "run_id": actor_run_id, "parent_run_id": root_run_id, "depth": 1, "children": [],
        }]
        tree = {"root": {"run_id": root_run_id, "depth": 0, "children": nodes},
                "node_count": 1 + len(nodes), "truncated": False}
        fake_bin = self.home / "test-bin"
        fake_bin.mkdir(exist_ok=True)
        cli = fake_bin / "agent-manager"
        cli.write_text(
            "#!/usr/bin/env python3\nimport json, sys\n"
            "if sys.argv[1:] == ['run', 'identity', '--json']:\n"
            f" print(json.dumps({{'valid': True, 'claims': {{'run_id': '{actor_run_id}'}}}}))\n"
            f"elif sys.argv[1:] == ['run', 'tree', '{root_run_id}', '--json']:\n"
            f" print(json.dumps(json.loads({json.dumps(json.dumps(tree))})))\n"
            """elif sys.argv[1:3] == ['run', 'park']:
 from pathlib import Path
 root = Path(__file__).parent
 (root / 'attempt').write_text(json.dumps(sys.argv[1:]))
 key = sys.argv[sys.argv.index('--key') + 1]
 h = {'producer': 'review-timer', 'key': key}
 run = {'status': 'RUN_STATUS_PARKED', 'id': sys.argv[3], 'session_id': 'ses_exact', 'await_handle': h}
 if (root / 'wrong').exists():
  run['id'] = 'different'
 print(json.dumps({'success': True, 'run': run}))
"""
            "else:\n print('{}')\n raise SystemExit(2)\n",
            encoding="utf-8",
        )
        cli.chmod(0o755)
        env = os.environ.copy()
        env["PATH"] = str(fake_bin) + os.pathsep + env.get("PATH", "")
        env["VROOLI_AGENT_IDENTITY_TOKEN"] = "opaque-test-token"
        env["VROOLI_RESEARCH_HOME"] = str(self.research_home)
        self.managed_env_current = env
        return env

    def commission_home(self, *, managed_run_id=None, session_id="session-1", thread_id="thread-1"):
        self.home = self.research_home / "cohorts" / "commission-1"
        self.home.mkdir(parents=True)
        topic = supervision_module.model.Topic(self.research_home, "niche-book-production")
        status, _ = supervision_module.model.evaluate(topic)
        plan_rows = []
        for workstream in topic.model["workstreams"]:
            measured = next(row for row in status["workstreams"] if row["id"] == workstream["id"])
            plan_rows.append({
                "topic": topic.name, "ws": workstream["id"],
                "result_contract": supervision_module.result_contracts.snapshot(topic, measured, workstream),
            })
        (self.home / "PACKET.json").write_text(json.dumps({
            "schema": "research-desk.packet/v1", "commission_id": self.home.name,
            "plan": {"rows": plan_rows},
        }))
        launch = {"schema": "research-desk.launch/v1", "commission_id": self.home.name}
        if managed_run_id is not None:
            launch["managed_run_id"] = managed_run_id
        if session_id is not None:
            launch["web_console_session_id"] = session_id
        if thread_id is not None:
            launch["thread_id"] = thread_id
        (self.home / "LAUNCH.json").write_text(json.dumps(launch))
        self.set_state()
        return self.home

    def followup(self, *options, **kwargs):
        kwargs.setdefault("supervisor_run_id", None)
        return self.record("--id", "second-decision", *options, **kwargs)

    def opencode_wait(self, *, elapsed=10, contracted=False):
        self.managed_actor_env(self.ROOT_RUN)
        started = datetime.now(timezone.utc) - timedelta(minutes=elapsed)
        cid = self.home.name
        authority = {"source": "agent_provenance", "operation": "research.launch",
                     "target": "research-desk:commission/" + cid, "checked_at": started.isoformat()}
        launch = {"schema": "research-desk.launch/v1", "commission_id": cid, "launched_by": "desk",
                  "managed_run_id": self.ROOT_RUN, "manager_runtime": "agent-manager", "manager_runner": "opencode",
                  "managed_session_id": "ses_exact", "goal_delivery": "prompt_carried",
                  "authority": authority, "managed_checks": [authority],
                  "steps": [{"step": step, "at": started.isoformat()} for step in ("goal_sent", "goal_verified")]}
        (self.home / "LAUNCH.json").write_text(json.dumps(launch))
        packet = json.loads((self.home / "PACKET.json").read_text())
        packet["spec"] = {"manager_runtime": "agent-manager", "manager_runner": "opencode",
                          "allowance_hours": 2, "closeout": "contracted" if contracted else ""}
        (self.home / "PACKET.json").write_text(json.dumps(packet))
        self.record(supervisor_run_id=None, env=self.managed_env_current)
        cli = self.home / "test-bin" / "agent-manager"
        return started

    def test_wake_brief_retains_action_and_exposes_timer_to_the_live_manager(self):
        self.opencode_wait()
        flags = ["--open-only", "--last-sweep", datetime.now(timezone.utc).isoformat()]
        full = self.invoke("query", *flags)
        short = self.invoke("query", *flags, "--brief")
        self.assertEqual(full["review_schedule"], short["review_schedule"])
        self.assertIn("arm-review --home", full["review_schedule"]["when_idle"]["command"])
        self.assertEqual(short["decisions"][0]["id"], full["decisions"][0]["id"])
        self.assertEqual(short["episodes"][0]["review_by"], full["episodes"][0]["review_by"])
        self.assertEqual(short["episodes"][0]["result_contract_revision_sha256"],
                         full["episodes"][0]["dwell"]["result_contract_revision_sha256"])
        self.assertEqual(short["mode_dwell"][0]["goal"], full["mode_dwell"][0]["goal"])
        self.assertNotIn("result_contract", short["decisions"][0])
        self.assertLess(len(json.dumps(short)), len(json.dumps(full)) / 3)
        read = self.invoke("query", *flags, "--history-actor-run-id", self.ROOT_RUN)
        self.assertNotIn("when_idle", read["review_schedule"])

    def test_opencode_review_uses_earliest_owned_boundary(self):
        start = self.opencode_wait(contracted=True)
        result = self.invoke("arm-review")
        self.assertEqual(result["state"], "park_confirmed")
        when = start + timedelta(hours=1)
        self.assertEqual(datetime.fromisoformat(result["key"]), when)
        args = json.loads((self.home / "test-bin" / "attempt").read_text())
        self.assertEqual(args[:5], ["run", "park", self.ROOT_RUN, "--producer", "review-timer"])
        self.assertEqual(args[args.index("--key") + 1], result["key"])
        self.assertGreater(int(args[args.index("--deadline-unix") + 1]), when.timestamp())

    def test_opencode_review_refuses_overdue_wrong_actor_and_unverified_park(self):
        self.opencode_wait()
        self.set_state(next_review=(datetime.now(timezone.utc) - timedelta(minutes=1)).isoformat())
        self.assertEqual(self.invoke("arm-review")["state"], "review_due")
        self.set_state()
        cli = self.home / "test-bin" / "agent-manager"
        original = cli.read_text()
        cli.write_text(original.replace(self.ROOT_RUN, self.NESTED_RUN))
        self.assertIn("manager", self.invoke("arm-review", succeeds=False))
        self.assertFalse((cli.parent / "attempt").exists())
        cli.write_text(original)
        (cli.parent / "wrong").touch()
        self.assertIn("unconfirmed", self.invoke("arm-review", succeeds=False))

    def test_opencode_review_requires_an_open_launch_and_a_future_review(self):
        self.opencode_wait(contracted=True, elapsed=75)
        self.assertEqual(self.invoke("arm-review")["state"], "review_due")
        (self.home / "SETTLEMENT.json").write_text("{}")
        self.assertIn("open, verified", self.invoke("arm-review", succeeds=False))
        self.assertFalse((self.home / "test-bin" / "attempt").exists())

    def test_opencode_review_never_waits_through_wind_down(self):
        start = self.opencode_wait(elapsed=75)
        result = self.invoke("arm-review")
        self.assertEqual(datetime.fromisoformat(result["key"]), start + timedelta(minutes=90))

    def test_commission_observer_does_not_fall_back_to_native_on_invalid_launch(self):
        self.commission_home()
        path = self.home / "LAUNCH.json"
        launch = json.loads(path.read_text())
        for invalid in (42, " ", "not-an-id"):
            path.write_text(json.dumps(dict(launch, managed_run_id=invalid)))
            self.assertIn("invalid managed root", self.invoke("query", "--commission-history", succeeds=False))
        original = path.rename(self.home / "different-launch.json")
        path.symlink_to(original)
        self.assertIn("symlink", self.invoke("query", "--commission-history", succeeds=False))

    def test_wake_shows_unrecorded_owner_until_decision_on_exact_assignment(self):
        self.commission_home()
        path = self.home / "PACKET.json"
        packet = json.loads(path.read_text())
        next(row for row in packet["plan"]["rows"] if row["ws"] == "NB1")["owner"] = "nb1_owner"
        path.write_text(json.dumps(packet))
        def schedule():
            return self.invoke("query", "--open-only", "--brief", "--last-sweep",
                               datetime.now(timezone.utc).isoformat())["review_schedule"]
        [gap] = schedule()["without_decision"]
        reader = self.invoke("query", "--commission-history")
        self.assertEqual(reader["without_decision"], [{"subject": gap["subject"], "goal": gap["goal"]}])
        self.assertNotIn("review_schedule", reader)
        self.assertEqual(gap["goal"], "topic:niche-book-production/NB1")
        self.record(*gap["record_args"])
        self.assertNotIn("without_decision", schedule())
        self.assertEqual(self.invoke("query", "--commission-history")["without_decision"], [])

    def test_live_header_variants_preserve_finite_hourly_bound(self):
        state = self.home / "STATE.md"
        state.write_text("started_at: 2026-12-22T06:10:19Z; allowance end: 2026-12-22T16:10:19Z.\n"
                         "Last sweep: 2026-12-22T06:10:19Z.\nNext review: 2026-12-22T07:10:19Z.\n")
        with mock.patch.object(supervision_module, "now", return_value=datetime(2026, 12, 22, 7, tzinfo=timezone.utc)):
            bounds = supervision_module.parent_state_bounds(self.home)
            self.assertEqual(bounds["next_observation"] - bounds["last_sweep"], timedelta(hours=1))
            state.write_text(state.read_text().replace("07:10:19", "07:10:20"))
            with self.assertRaisesRegex(ValueError, "one-hour"):
                supervision_module.parent_state_bounds(self.home)

    def test_attached_identity_uses_native_ledger_only_for_matching_session_and_thread(self):
        self.commission_home()
        def reply(**data):
            return SimpleNamespace(stdout=json.dumps(data))
        run = {"id": self.ROOT_RUN, "execution_mode": "EXECUTION_MODE_ATTACHED",
               "web_console_session_id": "session-1"}
        with mock.patch.object(supervision_module, "verified_actor_run_id", return_value=self.ROOT_RUN), \
                mock.patch.dict(os.environ, CODEX_THREAD_ID="thread-1"), \
                mock.patch.object(subprocess, "run") as command:
            command.side_effect = [reply(run=run), reply(threads=[{"thread_id": "thread-1"}])]
            self.assertEqual(supervision_module.operation_history_home(
                self.home, SimpleNamespace(goal_home=self.research_home)), self.home)
            command.side_effect = [reply(run=run), reply(threads=[{"thread_id": "foreign"}])]
            with self.assertRaisesRegex(ValueError, "confirm"):
                supervision_module.ledger_actor(self.home, None)
            command.side_effect = [reply(run={**run, "web_console_session_id": "foreign"})]
            with self.assertRaisesRegex(ValueError, "session"):
                supervision_module.ledger_actor(self.home, None)
            os.environ["CODEX_THREAD_ID"] = "other"
            with self.assertRaisesRegex(ValueError, "active thread"):
                supervision_module.ledger_actor(self.home, None)

    def test_runtime_binding_uses_exact_native_launch_identity_and_is_immutable(self):
        self.commission_home()
        first = self.record("--id", "first-decision")
        self.assertEqual(first["runtime_binding"]["state"], "exact_native_thread")
        self.assertEqual(first["runtime_binding"]["commission_id"], "commission-1")
        self.assertEqual(first["runtime_binding"]["web_console_session_id"], "session-1")
        self.assertEqual(first["runtime_binding"]["thread_id"], "thread-1")
        self.assertEqual(self.record("--id", "first-decision"), first)
        self.assertEqual(self.followup()["runtime_binding"], first["runtime_binding"])
        launch_path = self.home / "LAUNCH.json"
        launch = json.loads(launch_path.read_text())
        launch["thread_id"] = "different-thread"
        launch_path.write_text(json.dumps(launch))
        self.assertEqual(supervision_module.runtime_binding(self.home)["thread_id"], "different-thread")
        self.assertIn("retained runtime binding", self.record("--id", "third-decision", succeeds=False))

    def test_commission_refuses_to_rebind_a_packet_to_a_new_model_revision(self):
        self.commission_home()
        model_path = self.research_home / "topics" / "niche-book-production" / "model" / "MODEL.json"
        data = json.loads(model_path.read_text())
        data["updated"] = "2026-12-08"
        model_path.write_text(json.dumps(data))
        error = self.record("--id", "changed-parent", succeeds=False)
        self.assertIn("commission packet result contract differs from the current Research Model", error)
        self.assertFalse((self.home / "decisions.jsonl").exists())

    def test_renewal_refuses_a_new_parent_revision_without_packet_relation(self):
        self.commission_home()
        decision = self.record("--id", "first-decision")
        self.invoke("close", "--id", decision["id"], "--outcome", "Observation recorded", "--proof", "proof.txt")
        model_path = self.research_home / "topics" / "niche-book-production" / "model" / "MODEL.json"
        data = json.loads(model_path.read_text())
        data["updated"] = "2026-12-08"
        model_path.write_text(json.dumps(data))
        current = self.invoke("query", "--open-only")["episodes"][0]
        renewal_flags = (
            "--episode", decision["episode"], "--reviewed-deadline", current["review_by"],
            "--review-by", (datetime.fromisoformat(current["review_by"]) + timedelta(minutes=30)).isoformat(),
            "--next-observation", "Read the parent revision relation",
            "--reason", "The commission packet is pinned to the prior model revision",
            "--evidence", "proof.txt", "--goal-home", str(self.research_home),
            "--goal-topic", "niche-book-production", "--goal-workstream", "NB1",
        )
        error = self.invoke("renew", *renewal_flags, succeeds=False)
        self.assertIn("commission packet result contract differs from the current Research Model", error)
        after = self.invoke("query")["episodes"][0]
        self.assertEqual(after["renewals"], [])

    def test_runtime_binding_uses_exact_managed_run_id(self):
        self.commission_home(managed_run_id=self.ROOT_RUN, session_id=None, thread_id=None)
        env = self.managed_actor_env(self.ROOT_RUN)
        first = self.record("--id", "managed-decision", supervisor_run_id=self.ROOT_RUN, env=env)
        self.assertEqual(first["runtime_binding"]["state"], "exact_managed_run")
        self.assertEqual(first["runtime_binding"]["managed_run_id"], self.ROOT_RUN)
        self.assertNotIn("subject_run_id", first)
        episode = self.invoke("query", "--episode", "landing-episode", env=env)["episodes"][0]
        self.assertIsNone(episode["subject_run_id"])

    def test_runtime_binding_keeps_missing_launch_selector_unknown(self):
        self.commission_home(session_id=None, thread_id=None)
        first = self.record("--id", "unknown-decision")
        self.assertEqual(first["runtime_binding"]["state"], "unknown")
        self.assertEqual(first["runtime_binding"]["reason"], "launch_selector_missing")

    def test_subject_run_id_is_canonical_immutable_and_visible_on_exact_episode_query(self):
        run_id = "d9428888-122b-4e19-a5b0-f98e85b10161"
        first = self.record("--id", "first-bound", "--subject-run-id", run_id)
        self.assertEqual(first["subject_run_id"], run_id)
        self.assertEqual(self.record("--id", "first-bound", "--subject-run-id", run_id), first)

        # Omitting the optional value on a follow-up or replay retains the first decision's binding.
        followup = self.followup()
        self.assertEqual(followup["subject_run_id"], run_id)
        episode = self.invoke("query", "--episode", "landing-episode")["episodes"][0]
        self.assertEqual(episode["subject_run_id"], run_id)

        self.assertIn("retained subject run ID", self.followup(
            "--subject-run-id", "2f85668d-15ce-4f9b-9e48-e20e1390a24a", succeeds=False,
        ))
        self.assertIn("retained subject run ID", self.record(
            "--id", "first-bound", "--subject-run-id", "2f85668d-15ce-4f9b-9e48-e20e1390a24a",
            succeeds=False,
        ))

    def test_subject_run_id_rejects_noncanonical_uuid_and_does_not_infer(self):
        self.assertIn("canonical Agent Manager UUID", self.record(
            "--subject-run-id", "D9428888-122B-4E19-A5B0-F98E85B10161", succeeds=False,
        ))
        self.assertIn("canonical Agent Manager UUID", self.record(
            "--subject-run-id", "run:agent-17", succeeds=False,
        ))
        first = self.record(supervisor_run_id=None)
        self.assertNotIn("subject_run_id", first)
        episode = self.invoke("query", "--episode", "landing-episode")["episodes"][0]
        self.assertIsNone(episode["subject_run_id"])
        self.assertIn("retained subject run ID", self.followup(
            "--subject-run-id", "d9428888-122b-4e19-a5b0-f98e85b10161", succeeds=False,
        ))

    def test_actor_run_id_is_canonical_immutable_and_visible_on_exact_episode_query(self):
        run_id = "d9428888-122b-4e19-a5b0-f98e85b10161"
        env = self.managed_actor_env(run_id)

        first = self.record("--id", "actor-bound", "--actor-run-id", run_id, env=env)
        self.assertEqual(first["actor_run_id"], run_id)
        self.assertEqual(first["actor_kind"], "managed_run")
        self.assertEqual(self.record("--id", "actor-bound", "--actor-run-id", run_id, env=env), first)
        self.assertIn("verified Agent Manager actor identity", self.followup(succeeds=False))
        self.assertEqual(self.followup(env=env)["actor_run_id"], run_id)
        episode = self.invoke("query", "--episode", "landing-episode", env=env)["episodes"][0]
        self.assertEqual(episode["actor_run_id"], run_id)
        self.assertEqual(episode["actor_kind"], "managed_run")
        self.assertIn("conflicts with the verified active", self.followup(
            "--actor-run-id", "2f85668d-15ce-4f9b-9e48-e20e1390a24a", env=env, succeeds=False,
        ))

    def test_actor_run_id_stays_unknown_when_absent_and_rejects_noncanonical_uuid(self):
        self.assertIn("canonical Agent Manager UUID", self.record(
            "--actor-run-id", "run:agent-17", succeeds=False,
        ))
        self.assertIn("without an ambient Agent Manager identity token", self.record(
            "--actor-run-id", "d9428888-122b-4e19-a5b0-f98e85b10161", succeeds=False,
        ))
        first = self.record(supervisor_run_id=None)
        self.assertNotIn("actor_run_id", first)
        self.assertEqual(first["actor_kind"], "unknown")
        episode = self.invoke("query", "--episode", "landing-episode")["episodes"][0]
        self.assertIsNone(episode["actor_run_id"])
        self.assertEqual(episode["actor_kind"], "unknown")

    def test_actor_run_id_is_derived_from_verified_ambient_identity_and_assertion_must_match(self):
        verified_run_id = "d9428888-122b-4e19-a5b0-f98e85b10161"
        env = self.managed_actor_env(verified_run_id)

        first = self.record(supervisor_run_id=None, env=env)
        self.assertEqual(first["actor_run_id"], verified_run_id)
        self.assertEqual(first["actor_kind"], "managed_run")
        self.assertIn("conflicts with the verified active", self.record(
            "--actor-run-id", "2f85668d-15ce-4f9b-9e48-e20e1390a24a",
            supervisor_run_id=None, env=env, succeeds=False,
        ))

    def test_managed_launch_without_verified_actor_id_refuses_write(self):
        self.commission_home(managed_run_id=self.ROOT_RUN, session_id=None, thread_id=None)
        first = self.record(supervisor_run_id=None, succeeds=False)
        self.assertIn("verified Agent Manager actor identity", first)
        self.assertFalse((self.research_home / "actors" / self.ROOT_RUN / "supervision.jsonl").exists())

    def test_runtime_binding_rejects_mismatched_packet_identity(self):
        self.commission_home()
        (self.home / "PACKET.json").write_text(json.dumps({
            "schema": "research-desk.packet/v1", "commission_id": "another-commission",
        }))
        self.assertIn("PACKET.json identity", self.record("--id", "mismatch", succeeds=False))

    def gate_model(self, *, results=False):
        root = self.home / "research"
        topic = root / "topics" / GATE_TOPIC
        proof_model = topic / "model" / "MODEL.json"
        proof_model.parent.mkdir(parents=True)
        fixture = SCRIPT.parent / "testdata" / "model" / GATE_TOPIC / "model" / "MODEL.json"
        data = json.loads(fixture.read_text())
        route = next(check for check in data["checks"] if check["id"] == GATE_CHECK)
        if results:
            del route["command"]
            route["results"] = {"files": "gate.json", "value": "passed", "equals": True}
        else:
            route["command"] = "test -f gate-pass"
        next(check for check in data["checks"] if check["id"] == "dc7-suite-90")["command"] = "true"
        proof_model.write_text(json.dumps(data))
        return root, topic, proof_model

    def gate_decision(self, root, *flags):
        return self.record("--subject", "run:agent-17", "--gate-topic", GATE_TOPIC,
                           "--gate-check", GATE_CHECK, "--gate-target", GATE_TARGET,
                           "--research-home", str(root), "--goal-topic", GATE_TOPIC,
                           "--goal-workstream", "DC1", *flags)

    def test_continuation_discriminator_is_bound_to_exact_parent_gate_and_target(self):
        root, _, _ = self.gate_model()
        contract = result_contract_for(root, GATE_TOPIC, "DC1")
        goal = {"topic": GATE_TOPIC, "workstream": "DC1", "research_home": str(root),
                "result_contract": contract}
        step = supervision_module.continuation_step(
            goal, GATE_CHECK, GATE_TARGET, "continue", "route", "stop",
        )
        self.assertEqual(step["check"], GATE_CHECK)
        self.assertEqual(step["target"], GATE_TARGET)
        self.assertEqual(set(step["outcomes"].values()), {"continue", "route", "stop"})
        self.assertEqual(step["result_contract_revision_sha256"], contract["revision_sha256"])
        for check, target, outcomes in (
            ("foreign-check", GATE_TARGET, ("continue", "route", "stop")),
            (GATE_CHECK, "unlisted-device", ("continue", "route", "stop")),
            (GATE_CHECK, GATE_TARGET, ("continue", "continue", "stop")),
        ):
            with self.subTest(check=check, target=target, outcomes=outcomes):
                with self.assertRaises(ValueError):
                    supervision_module.continuation_step(goal, check, target, *outcomes)

    def test_receipt_clock_preserves_subsecond_order_and_legacy_receipts(self):
        checks = supervision_module.model_checks
        at = datetime.fromisoformat("2026-12-21T05:40:01.373612Z")
        self.assertEqual(checks.receipt_time(at), "2026-12-21T05:40:01.373612Z")
        for text in ("2026-12-21T05:40:01Z", checks.receipt_time(at)):
            self.assertTrue(checks.receipt_clock_matches({"recorded_at": text}, at))
        self.assertFalse(checks.receipt_clock_matches({"recorded_at": "2026-12-21T05:40:01.373611Z"}, at))

    def test_unknown_run_supersedes_gate_pass_without_a_reading(self):
        root, topic, _ = self.gate_model()
        decision = self.gate_decision(root)
        (topic / "gate-pass").touch()
        receipt = self.check_gate(root)
        owner = supervision_module.model.Topic(root, GATE_TOPIC)
        check = next(row for row in owner.model["checks"] if row["id"] == GATE_CHECK)
        row = supervision_module.model_checks.record(
            owner, check, GATE_TARGET, "command", {"value": None, "detail": {"unknown": "unavailable"}}, None)
        self.assertFalse(row["appended"])
        self.assertIn("superseded", self.close_gate(decision, receipt, succeeds=False))

    def test_gate_rechecks_declared_inputs_before_credit(self):
        root, topic, path = self.gate_model()
        artifact = topic / "review.txt"
        artifact.write_text("passed")
        manifest = {"verified_inputs_sha256": {"review.txt": hashlib.sha256(artifact.read_bytes()).hexdigest()}}
        data = json.loads(path.read_text())
        gate = next(row for row in data["checks"] if row["id"] == GATE_CHECK)
        gate["command"] = "echo '" + json.dumps(manifest) + "'"
        path.write_text(json.dumps(data))
        decision = self.gate_decision(root)
        receipt = self.check_gate(root)
        artifact.write_text("changed after verification")
        self.assertIn("inputs changed", self.close_gate(decision, receipt, succeeds=False))

    def test_renewal_follows_the_previous_gate_outcome(self):
        root, topic, _ = self.gate_model()
        start = datetime.now(timezone.utc)
        def deadline(minutes):
            return start + timedelta(minutes=minutes)

        entry = self.gate_decision(root, "--id", "baseline", "--mode", "optimize",
                                   "--review-by", deadline(5).isoformat())
        # Isolate the renewal rule with a funded, on-pace workstream.
        # Exercise real decisions, gate checks, verification and ledger reads.
        goal = {**entry["dwell"], "goal_deadline": None, "research_home": str(root),
                "allocation_seconds": 3600, "pace": {"basis": "measured", "on_target": True}}
        def renew(old, new, progress=None):
            args = SimpleNamespace(
                command="renew", episode=entry["episode"], reviewed_deadline=deadline(old),
                review_by=deadline(new), reason="Test the gate", evidence=["gate plan"],
                next_observation="Check emulator", observations=None, goal_home=root,
                goal_topic=GATE_TOPIC, goal_workstream="DC1", progress_decision=progress,
                next_step_check=None if progress else GATE_CHECK,
                next_step_target=None if progress else GATE_TARGET,
                next_step_on_pass=None if progress else "continue",
                next_step_on_fail=None if progress else "route",
                next_step_on_unknown=None if progress else "stop",
            )
            with mock.patch.object(supervision_module, "goal_assignment", return_value=goal), \
                    mock.patch.object(supervision_module, "verified_actor_run_id", return_value=None):
                return supervision_module.review_episode(self.home, args)

        renew(5, 10)
        with self.assertRaisesRegex(ValueError, "pending"):
            renew(10, 15)
        failed = self.gate_decision(root, "--id", "failed", "--mode", "optimize")
        def schedule():
            return self.invoke("query", "--open-only", "--last-sweep", start.isoformat())

        waiting = schedule()
        self.assertEqual(waiting["due_subjects"], [])
        episode = waiting["episodes"][0]
        self.assertEqual(episode["step_result"]["action"], "wait")
        step = episode["renewals"][-1]["dwell"]["next_step"]
        step["outcomes"] = {"pass": "stop", "fail": "route", "unknown": "continue"}
        resolve = supervision_module.resolve_step
        self.assertEqual(resolve(episode, {}, root, deadline(9))["action"], "wait")
        self.assertEqual(resolve(episode, {}, root, deadline(10))["action"], "continue")
        self.assertIn("pending (unknown → stop at review)", supervision_module.render_query(waiting))
        closed = self.close_gate(failed, self.check_gate(root))
        urgent = schedule()
        self.assertEqual(urgent["due_subjects"], [failed["subject"]])
        brief = supervision_module.wake_brief(urgent)
        self.assertEqual(brief["episodes"][0]["step_result"]["action"], "route")
        self.assertEqual(brief["review_schedule"], urgent["review_schedule"])
        self.assertEqual(urgent["next_review_by"], closed["recorded_at"])
        self.assertEqual(urgent["review_schedule"]["wake_by"], closed["recorded_at"])
        self.assertEqual(urgent["episodes"][0]["review_by"], deadline(10).isoformat())
        self.assertFalse(urgent["episodes"][0]["overdue"])
        with self.assertRaisesRegex(ValueError, "fail.*route"):
            renew(10, 15)
        passed = self.gate_decision(root, "--id", "passed", "--mode", "optimize")
        (topic / "gate-pass").touch()
        proof = self.check_gate(root)
        self.close_gate(passed, proof)
        view = self.invoke("query", "--open-only")
        self.assertEqual(view["due_subjects"], [])
        result = view["episodes"][0]["step_result"]
        self.assertIn(f"{GATE_CHECK}/{GATE_TARGET} pass → continue", supervision_module.render_query(view))
        self.assertEqual((result["state"], result["action"], result["decision"]),
                         ("pass", "continue", "passed"))
        saved = proof.read_bytes()
        proof.write_bytes(saved + b" ")
        self.assertEqual(schedule()["due_subjects"], [passed["subject"]])
        with self.assertRaisesRegex(ValueError, "unknown.*stop"):
            renew(10, 15)
        proof.write_bytes(saved)
        with self.assertRaisesRegex(ValueError, "already tested"):
            renew(10, 15)
        measured = renew(10, 15, "passed")
        self.assertEqual(measured["step_result"], result)
        self.assertEqual(measured["dwell"]["progress"]["decision"], "passed")
        self.assertEqual(len(self.invoke("query")["episodes"][0]["renewals"]), 2)

    def test_progress_continuation_requires_fresh_independently_rechecked_contract_gate(self):
        root, _, _ = self.gate_model()
        contract = result_contract_for(root, GATE_TOPIC, "DC1")
        goal = {"topic": GATE_TOPIC, "workstream": "DC1", "research_home": str(root),
                "result_contract": contract}
        at = datetime.now(timezone.utc) - timedelta(seconds=5)
        recorded = at.isoformat()
        verification = {"kind": "research-desk-reach", "state": "pass", "measured_at": recorded,
                        "receipt_sha256": "a" * 64, "progress": True}
        row = {
            "recorded_at": (at + timedelta(seconds=1)).isoformat(),
            "review_by": (at + timedelta(minutes=5)).isoformat(),
            "dwell": {"result_contract_revision_sha256": contract["revision_sha256"]},
            "gate": {"topic": GATE_TOPIC, "workstream": "DC1", "research_home": str(root),
                     "check": GATE_CHECK, "target": GATE_TARGET},
            "receipt": {"recorded_at": (at + timedelta(seconds=2)).isoformat(),
                        "proof": [str(root / "receipt.json")], "verification": verification},
        }
        with mock.patch.object(supervision_module, "check_gate_receipt", return_value=verification) as checked:
            progress = supervision_module.progress_receipt({"progress-decision": row}, "progress-decision",
                                                             goal=goal, after=at - timedelta(seconds=1))
        checked.assert_called_once()
        self.assertEqual((progress["check"], progress["target"]), (GATE_CHECK, GATE_TARGET))
        with mock.patch.object(supervision_module, "check_gate_receipt", return_value=verification):
            with self.assertRaisesRegex(ValueError, "new, verified"):
                supervision_module.progress_receipt(
                    {"progress-decision": row}, "progress-decision", goal=goal,
                    after=datetime.fromisoformat(row["receipt"]["recorded_at"]),
                )
        row["gate"]["target"] = "unlisted-device"
        with self.assertRaisesRegex(ValueError, "frozen result contract"):
            supervision_module.progress_receipt(
                {"progress-decision": row}, "progress-decision", goal=goal,
                after=at - timedelta(seconds=1),
            )

    def test_discriminating_next_step_is_retained_and_revalidated_on_history_reload(self):
        root, _, _ = self.gate_model()
        contract = result_contract_for(root, GATE_TOPIC, "DC1")
        start = datetime.now(timezone.utc)
        start_text = start.isoformat()
        deadline = (start + timedelta(minutes=30)).isoformat()
        next_deadline = (start + timedelta(minutes=45)).isoformat()
        next_step = {
            "check": GATE_CHECK, "target": GATE_TARGET,
            "outcomes": {"pass": "continue", "fail": "route", "unknown": "stop"},
            "result_contract_revision_sha256": contract["revision_sha256"],
        }
        base_dwell = {
            "goal": f"topic:{GATE_TOPIC}/DC1", "mode": "optimize", "actor_scope": "manager",
            "allocation_seconds": 7200, "cumulative_seconds": 0,
            "allocation_hash": "a" * 64, "parent_state_sha256": "b" * 64,
            "result_contract": contract, "result_contract_revision_sha256": contract["revision_sha256"],
            "packet_contract_sha256": None, "pace": {"basis": "measured", "on_target": True},
            "progress": None, "next_step": None, "fallback_used": False, "fallback_window": False,
            "review_by": deadline, "parent_state": "STATE.md", "parent_allowance": next_deadline,
            "next_observation": deadline,
        }
        decision = {
            "event": "decision", "id": "decision", "recorded_at": start_text,
            "role": "research-manager", "subject": "topic:test", "cause": "gap",
            "reason": "Observe the named gate", "evidence": [], "mode": "optimize",
            "episode": "episode", "next_observation": "Read gate result", "review_by": deadline,
            "exit_condition": "Gate result arrives", "action": "wait", "dwell": base_dwell,
        }
        renewal_dwell = {**base_dwell, "cumulative_seconds": 10, "next_step": next_step,
                         "review_by": next_deadline, "next_observation": next_deadline}
        renewal = {
            "event": "episode-renewal", "id": "episode", "reviewed_deadline": deadline,
            "recorded_at": (start + timedelta(seconds=10)).isoformat(), "review_by": next_deadline,
            "next_observation": "Evaluate gate result against retained branch", "reason": "The discriminator is useful",
            "evidence": [], "dwell": renewal_dwell, "next_step": next_step,
        }
        history = self.home / "supervision.jsonl"
        history.write_text(json.dumps(decision) + "\n" + json.dumps(renewal) + "\n", encoding="utf-8")
        _, _, episodes = supervision_module.load(self.home)
        retained = episodes[(None, "episode")]
        self.assertEqual(retained["renewals"][0]["next_step"], next_step)
        self.assertEqual(retained["dwell"]["next_step"], next_step)
        # A discriminator has no progress receipt. A later measured pass
        # must still be usable exactly once in this history.
        def measured(after, seconds):
            proof = {"decision": "observed", "check": GATE_CHECK, "target": GATE_TARGET,
                     "receipt_sha256": "c" * 64, "progress": True,
                     "verified_at": (start + timedelta(seconds=seconds - 1)).isoformat()}
            review = (start + timedelta(minutes=45, seconds=seconds)).isoformat()
            return {**renewal, "reviewed_deadline": after["review_by"], "review_by": review,
                    "recorded_at": (start + timedelta(seconds=seconds)).isoformat(), "next_step": None,
                    "dwell": {**base_dwell, "review_by": review, "progress": proof}}

        passed = measured(renewal, 20)
        with history.open("a") as stream:
            stream.write(json.dumps(passed) + "\n")
        _, _, episodes = supervision_module.load(self.home)
        self.assertEqual(len(episodes[(None, "episode")]["renewals"]), 2)
        with history.open("a") as stream:
            stream.write(json.dumps(measured(passed, 30)) + "\n")
        with self.assertRaisesRegex(ValueError, "already used"):
            supervision_module.load(self.home)

        malformed = dict(renewal)
        malformed_step = {**next_step, "outcomes": {**next_step["outcomes"], "unknown": "continue"}}
        malformed["next_step"] = malformed_step
        malformed["dwell"] = {**renewal_dwell, "next_step": malformed_step}
        history.write_text(json.dumps(decision) + "\n" + json.dumps(malformed) + "\n", encoding="utf-8")
        with self.assertRaisesRegex(ValueError, "malformed or outside its frozen result contract"):
            supervision_module.load(self.home)

    def check_gate(self, root, check=GATE_CHECK):
        result = subprocess.run(
            [sys.executable, "-I", str(SCRIPT.with_name("model_checks.py")), "run", "--home", str(root),
             "--topic", GATE_TOPIC, "--check", check, "--target", GATE_TARGET, "--json"],
            capture_output=True, text=True, check=False,
        )
        self.assertEqual(result.returncode, 0, result.stderr + result.stdout)
        [row] = json.loads(result.stdout)["checks"]
        self.assertTrue(row["appended"])
        return Path(row["receipt"])

    def close_gate(self, decision, receipt, **kwargs):
        return self.invoke("close", "--id", decision["id"], "--outcome", "Gate was checked",
                           "--check-receipt", str(receipt), **kwargs)

    def test_managed_gate_requires_the_planned_direct_owner_and_retained_packet(self):
        root, topic, _ = self.gate_model()
        self.home = root / "cohorts" / "managed-window"
        self.home.mkdir(parents=True)
        packet_path = self.home / "PACKET.json"
        packet = {
            "schema": "research-desk.packet/v1", "commission_id": self.home.name,
            "plan": {"rows": [{"owner": "dc1_owner", "topic": GATE_TOPIC, "ws": "DC1",
                                "result_contract": result_contract_for(root, GATE_TOPIC, "DC1")}]},
        }
        source = json.dumps(packet)
        packet_path.write_text(source)
        flags = ("--gate-topic", GATE_TOPIC, "--gate-check", GATE_CHECK, "--gate-target", GATE_TARGET,
                 "--research-home", str(root), "--goal-topic", GATE_TOPIC, "--goal-workstream", "DC1")
        self.set_state()
        self.assertIn("no matching Reach assignment", self.record(*flags, succeeds=False))
        decision = self.record(*flags, "--subject", "dc1_owner")
        self.assertEqual(decision["gate"]["assignment"]["owner"], "dc1_owner")
        self.assertEqual(decision["gate"]["assignment"]["commission_id"], "managed-window")
        self.assertEqual(decision["gate"]["assignment"]["route"], "planned")
        (topic / "gate-pass").touch()
        receipt = self.check_gate(root)
        packet["plan"]["rows"][0]["hours"] = 2
        packet_path.write_text(json.dumps(packet))
        self.assertIn("assignment changed", self.close_gate(decision, receipt, succeeds=False))
        packet_path.write_text(source)
        self.assertTrue(self.close_gate(decision, receipt)["verification"]["progress"])
        next_decision = self.record(*flags, "--subject", "dc1_owner", "--id", "after-pass")
        self.assertEqual(next_decision["gate"]["prior_value"], 1)
        self.assertEqual(next_decision["dwell"]["result_contract"], decision["dwell"]["result_contract"])
        self.assertEqual(packet_path.read_text(), source)
        self.assertEqual(self.record(*flags, "--subject", "dc1_owner", "--id", decision["id"]), decision)
        fresh = result_contract_for(root, GATE_TOPIC, "DC1")
        pinned = decision["dwell"]["result_contract"]
        self.assertNotEqual(fresh["revision_sha256"], pinned["revision_sha256"])
        self.assertTrue(supervision_module.result_contracts.same_assignment(pinned, fresh))
        for field in ("targets", "method", "name"):
            changed = json.loads(json.dumps(fresh))
            changed["quality_gates"]["checks"][0][field] = "edited"
            self.assertFalse(supervision_module.result_contracts.same_assignment(pinned, changed))

    def test_owner_can_bind_gate_for_a_carried_assignment_from_the_same_topic(self):
        root, _, _ = self.gate_model()
        self.home = root / "cohorts" / "managed-window"
        self.home.mkdir(parents=True)
        (self.home / "PACKET.json").write_text(json.dumps({
            "schema": "research-desk.packet/v1", "commission_id": self.home.name,
            "plan": {
                "rows": [{"owner": "dc7_owner", "topic": GATE_TOPIC, "ws": "DC7",
                          "result_contract": result_contract_for(root, GATE_TOPIC, "DC7")}],
                "carried": [{"topic": GATE_TOPIC, "ws": "DC1",
                             "result_contract": result_contract_for(root, GATE_TOPIC, "DC1")}],
            },
        }))
        self.set_state()
        decision = self.gate_decision(root, "--subject", "dc7_owner")
        self.assertEqual(decision["gate"]["assignment"]["route"], "carried")

    def test_bound_gate_closure_retains_hash_and_idempotent_historical_replay(self):
        root, topic, _ = self.gate_model()
        decision = self.gate_decision(root)
        self.assertEqual(decision["subject"], "run:agent-17")
        self.assertEqual(decision["gate"]["workstream"], "DC1")
        (topic / "gate-pass").touch()
        path = self.check_gate(root)
        closed = self.close_gate(decision, path)
        self.assertEqual(closed["verification"]["kind"], "research-desk-reach")
        self.assertTrue(closed["verification"]["progress"])
        self.assertEqual(closed["verification"]["state"], "pass")
        (metrics,) = self.invoke("query")["mode_metrics"]
        self.assertEqual(metrics["outcomes"], {
            "closed": 1, "verified_pass": 1, "verified_fail": 0,
            "verified_progress": 1, "without_verified_gate": 0,
        })
        [reading] = (topic / "model" / "readings.jsonl").read_text().splitlines()
        self.assertEqual(closed["verification"]["receipt_sha256"], json.loads(reading)["source"]["sha256"])
        new_path = path.with_name("moved.json")
        path.rename(new_path)
        self.assertEqual(self.close_gate(decision, path), closed)
        self.assertIn("different outcome", self.close_gate(decision, new_path, succeeds=False))

    def test_bound_gate_refuses_stale_wrong_and_forged_receipts(self):
        root, topic, _ = self.gate_model()
        (topic / "gate-pass").touch()
        stale = self.check_gate(root)
        decision = self.gate_decision(root)
        self.assertIn("outside the decision review window", self.close_gate(decision, stale, succeeds=False))
        wrong_check = self.check_gate(root, "dc7-suite-90")
        self.assertIn("canonical filename", self.close_gate(decision, wrong_check, succeeds=False))
        path = self.check_gate(root)
        original = path.read_bytes()
        outside = self.home / path.name
        outside.write_bytes(original)
        self.assertIn("canonical folder", self.close_gate(decision, outside, succeeds=False))
        receipt = json.loads(original)
        for field, wrong_value in (("topic", "other"), ("workstream", "DC7")):
            path.write_text(json.dumps({**receipt, field: wrong_value}))
            self.assertIn("identity", self.close_gate(decision, path, succeeds=False))
        path.write_bytes(original + b" ")
        self.assertIn("hash or reading", self.close_gate(decision, path, succeeds=False))
        path.write_bytes(original)
        self.assertFalse(self.close_gate(decision, path)["verification"]["progress"])  # already passing

    def test_regressed_gate_requires_the_new_fail_receipt_and_awards_no_progress(self):
        root, topic, _ = self.gate_model()
        decision = self.gate_decision(root)
        marker = topic / "gate-pass"
        marker.touch()
        passed = self.check_gate(root)
        marker.unlink()
        failed = self.check_gate(root)
        self.assertIn("superseded", self.close_gate(decision, passed, succeeds=False))
        closed = self.close_gate(decision, failed)
        self.assertEqual(closed["verification"]["state"], "fail")
        self.assertFalse(closed["verification"]["progress"])
        self.assertEqual(self.invoke("query")["mode_metrics"][0]["outcomes"]["verified_fail"], 1)
        self.assertEqual(self.invoke("query")["mode_metrics"][0]["outcomes"]["verified_progress"], 0)

    def test_bound_route_change_cannot_certify_and_attestation_is_distinct(self):
        root, topic, proof_model = self.gate_model()
        decision = self.gate_decision(root)
        (topic / "gate-pass").touch()
        path = self.check_gate(root)
        data = json.loads(proof_model.read_text())
        next(check for check in data["checks"] if check["id"] == GATE_CHECK)["command"] = "true"
        proof_model.write_text(json.dumps(data))
        self.assertIn("binding changed", self.close_gate(decision, path, succeeds=False))
        receipt = self.invoke("close", "--id", decision["id"], "--outcome", "Route changed",
                              "--proof", str(path))
        self.assertEqual(receipt["verification"], {"kind": "manager-attestation", "progress": False})

    def test_results_gate_rechecks_the_current_evidence_hash(self):
        root, topic, _ = self.gate_model(results=True)
        decision = self.gate_decision(root)
        evidence = topic / "gate.json"
        evidence.write_text('{"passed":true}')
        passed = self.check_gate(root)
        evidence.write_text('{"passed":false}')
        self.assertIn("results proof has changed", self.close_gate(decision, passed, succeeds=False))
        failed = self.check_gate(root)
        collected = subprocess.run(
            [sys.executable, "-I", str(SCRIPT.with_name("model.py")), "collect", "--home", str(root),
             "--topic", GATE_TOPIC], capture_output=True, text=True, check=False,
        )
        self.assertEqual(collected.returncode, 0, collected.stderr + collected.stdout)
        self.assertEqual(self.close_gate(decision, failed)["verification"]["state"], "fail")

    def test_receipts_survive_resume_and_explain_wait(self):
        decision = self.record("--id", "wait-for-landing")
        self.assertEqual(self.record("--id", "wait-for-landing"), decision)
        self.record("--episode", "later-landing", "--action", "rerun the verifier",
                    "--goal-workstream", "NB4")
        view = self.invoke("query", "--subject", "topic:demo")
        self.assertEqual(view["decisions"][0]["action"], "wait")
        self.assertEqual(view["decisions"][0]["exit_condition"], "Verifier result is available")
        self.assertGreater(view["episodes"][0]["elapsed_seconds"], 0)
        self.assertEqual(view["repeated_causes"], {"stalled-landing": 2})
        outcome_args = ("--id", decision["id"], "--outcome", "Verifier returned a pass.",
                        "--proof", "cohorts/window/CLOSEOUT.json#verification", "--active-seconds", "12")
        receipt = self.invoke("close", *outcome_args)
        self.assertEqual(self.invoke("close", *outcome_args), receipt)
        self.assertEqual(receipt["active_seconds"], 12)
        self.assertIsNone(receipt["cost_usd"])
        view = self.invoke("query", "--open-only")
        self.assertEqual([row["episode"] for row in view["decisions"]], ["later-landing"])
        self.assertEqual([row["episode"] for row in view["episodes"]], ["landing-episode", "later-landing"])
        self.assertEqual(view["episodes"][0]["open_decisions"], 0)
        self.assertFalse(view["repeated_causes"])
        self.assertEqual(self.invoke("query")["decisions"][0]["receipt"], receipt)
        self.assertEqual(len((self.home / "supervision.jsonl").read_text().splitlines()), 3)

    def test_query_episode_selects_one_exact_retained_episode_without_binding_legacy_rows(self):
        legacy = self.record("--id", "legacy-decision", "--episode", "manager-root-window")
        self.record("--id", "sibling-decision", "--episode", "child-window",
                    "--subject", "run:child-1", "--goal-workstream", "NB4")

        history = self.home / "supervision.jsonl"
        rows = [json.loads(line) for line in history.read_text().splitlines()]
        rows[0].pop("runtime_binding")
        history.write_text("\n".join(json.dumps(row) for row in rows) + "\n", encoding="utf-8")

        selected = self.invoke("query", "--episode", "manager-root-window")
        self.assertEqual([row["episode"] for row in selected["episodes"]], ["manager-root-window"])
        self.assertEqual([row["id"] for row in selected["decisions"]], [legacy["id"]])
        self.assertIsNone(selected["episodes"][0]["runtime_binding"])
        self.assertEqual(selected["history_state"], "observed")

        absent = self.invoke("query", "--episode", "manager-root-window-extra")
        self.assertEqual(absent["episodes"], [])
        self.assertEqual(absent["decisions"], [])

    def test_history_state_distinguishes_absence_from_filtered_results(self):
        self.assertEqual(self.invoke("query")["history_state"], "unobserved")
        self.record()
        filtered = self.invoke("query", "--subject", "topic:other")
        self.assertEqual(filtered["history_state"], "observed")
        self.assertEqual(filtered["decisions"], [])

    def test_rejects_unbound_or_unproved_follow_up(self):
        first = self.record(supervisor_run_id=None)
        self.assertIn("associated with another", self.record(
            "--subject", "topic:other", supervisor_run_id=None, succeeds=False,
        ))
        self.assertIn("future", self.record("--review-by", "2000-01-01T00:00Z",
                                             supervisor_run_id=None, succeeds=False))
        self.assertIn("--proof", self.invoke("close", "--id", first["id"], "--outcome", "done", succeeds=False))
        self.assertIn("unknown decision", self.invoke("close", "--id", "other", "--outcome", "done",
                                                        "--proof", "test.log", succeeds=False))
        self.assertIn("finite", self.invoke("close", "--id", first["id"], "--outcome", "done",
                                             "--proof", "test.log", "--cost-usd", "nan", succeeds=False))
        self.assertEqual(len((self.home / "supervision.jsonl").read_text().splitlines()), 1)

    def test_followup_can_only_shorten_the_active_review_window(self):
        first = self.record("--id", "original")
        soon = (datetime.now(timezone.utc) + timedelta(minutes=5)).isoformat()
        flags = ("--id", "urgent", "--review-by", soon)
        followup = self.record(*flags)
        self.assertEqual(followup["review_by"], soon)
        self.assertEqual(followup["dwell"]["review_by"], soon)
        self.assertEqual(self.record(*flags), followup)
        self.assertEqual(self.record("--id", "later")["review_by"], soon)
        self.assertEqual(self.record("--id", "original"), first)
        self.invoke("close", "--id", "urgent", "--outcome", "Observed", "--proof", "gate.log")
        view = self.invoke("query", "--last-sweep", datetime.now(timezone.utc).isoformat())
        self.assertEqual(view["episodes"][0]["review_by"], soon)
        self.assertEqual(view["review_schedule"]["wake_by"], soon)
        self.assertEqual(view["episodes"][0]["renewals"], [])

    def test_followup_respects_revised_parent_wake(self):
        self.record("--id", "original")
        soon = (datetime.now(timezone.utc) + timedelta(minutes=5)).isoformat()
        self.set_state(next_review=soon)
        followup = self.record("--id", "earlier")
        self.assertEqual(followup["review_by"], soon)
        self.assertEqual(followup["dwell"]["next_observation"], soon)
        self.set_state(next_review=(datetime.now(timezone.utc) - timedelta(seconds=10)).isoformat())
        self.assertIn("expired", self.record("--id", "expired", succeeds=False))

    def test_follow_up_inside_one_episode_does_not_report_recurrence(self):
        self.record()
        self.record("--action", "change verifier route")
        self.assertEqual(self.invoke("query")["repeated_causes"], {})

    def test_repeated_mode_dwell_does_not_pool_sibling_supervisors(self):
        actor_a = "123e4567-e89b-12d3-a456-426614174000"
        actor_b = "123e4567-e89b-12d3-a456-426614174001"
        first = self.record("--id", "first-decision", "--episode", "first-episode", supervisor_run_id=actor_a)
        self.invoke("close", "--id", first["id"], "--outcome", "Checked", "--proof", "gate.log")
        self.invoke("exit", "--episode", first["episode"], "--reviewed-deadline", first["review_by"],
                    "--outcome", "Completed", "--proof", "closeout.log")
        second = self.record("--id", "second-decision", "--episode", "second-episode", supervisor_run_id=actor_b)
        self.invoke("close", "--id", second["id"], "--outcome", "Checked", "--proof", "gate.log")
        self.invoke("exit", "--episode", second["episode"], "--reviewed-deadline", second["review_by"],
                    "--outcome", "Completed", "--proof", "closeout.log")
        view_a = self.invoke("query", env=self.managed_actor_env(actor_a))
        view_b = self.invoke("query", env=self.managed_actor_env(actor_b))
        self.assertEqual(view_a["repeated_mode_dwell"], [])
        self.assertEqual(view_b["repeated_mode_dwell"], [])
        self.assertEqual({row["actor_scope"] for row in view_a["mode_dwell"]}, {f"managed_run:{actor_a}"})
        self.assertEqual({row["actor_scope"] for row in view_b["mode_dwell"]}, {f"managed_run:{actor_b}"})
        open_view = self.invoke("query", "--open-only", env=self.managed_actor_env(actor_b))
        self.assertEqual(open_view["repeated_mode_dwell"], [])
        rendered = subprocess.run(
            [sys.executable, "-I", str(SCRIPT), "query", "--home", str(self.home),
             "--goal-home", str(self.research_home), "--human"],
            text=True, capture_output=True, check=False, env=self.managed_env_current,
        )
        self.assertEqual(rendered.returncode, 0, rendered.stderr)
        self.assertIn("managed_run:", rendered.stdout)

    def test_goal_mode_total_sums_across_causes_and_episode_reentry(self):
        now_at = datetime.now(timezone.utc)
        def stamp(seconds):
            return (now_at - timedelta(seconds=seconds)).isoformat()
        dwell = {"goal": "topic:demo/RS1", "actor_scope": "managed_run:actor-a", "fallback_window": False}
        episodes = {
            "first": {"episode": "first", "mode": "optimize", "cause": "stalled",
                      "started_at": stamp(8), "exit": {"recorded_at": stamp(4)},
                      "dwell": {**dwell, "fallback_used": True}},
            "reentry": {"episode": "reentry", "mode": "optimize", "cause": "new-cause",
                        "started_at": stamp(3), "exit": None, "dwell": dwell},
            "sibling": {"episode": "sibling", "mode": "optimize", "cause": "stalled",
                        "started_at": stamp(20), "exit": {"recorded_at": stamp(10)},
                        "dwell": {**dwell, "actor_scope": "managed_run:actor-b"}},
        }
        result = supervision_module.goal_mode_history({}, episodes, goal="topic:demo/RS1",
                                                       mode="optimize", actor_scope="managed_run:actor-a",
                                                       now_at=now_at)
        self.assertTrue(result["fallback_used"])
        self.assertEqual(result["elapsed_seconds"], 7)
        self.assertEqual(result["episodes"], 2)
        self.assertEqual(result["active_episodes"], ["reentry"])

    def test_goal_mode_history_fails_closed_for_unidentified_prior_actor(self):
        now_at = datetime.now(timezone.utc)
        episode = {"episode": "legacy", "mode": "optimize", "started_at": now_at.isoformat(),
                   "exit": None, "dwell": {"goal": "topic:demo/RS1", "fallback_window": True}}
        with self.assertRaisesRegex(ValueError, "lack actor/goal bindings"):
            supervision_module.goal_mode_history({}, {"legacy": episode}, goal="topic:demo/RS1",
                                                  mode="optimize", actor_scope="managed_run:actor-a",
                                                  now_at=now_at)

    def test_mode_dwell_is_scoped_to_the_exact_supervisor_run(self):
        actor_a = "123e4567-e89b-12d3-a456-426614174000"
        actor_b = "123e4567-e89b-12d3-a456-426614174001"
        first = self.record("--id", "actor-a-first", "--episode", "actor-a-first-episode",
                            supervisor_run_id=actor_a)
        self.invoke("exit", "--episode", first["episode"], "--reviewed-deadline", first["review_by"],
                    "--outcome", "Window ended", "--proof", "review.md")
        sibling = self.record("--id", "actor-b-first", "--episode", "actor-b-first-episode",
                              supervisor_run_id=actor_b)
        self.invoke("exit", "--episode", sibling["episode"], "--reviewed-deadline", sibling["review_by"],
                    "--outcome", "Window ended", "--proof", "review.md")
        reentry = self.record("--id", "actor-a-reentry", "--episode", "actor-a-reentry-episode",
                              supervisor_run_id=actor_a, succeeds=False)
        self.assertIn("fallback_window_already_used", reentry)

    def test_mode_dwell_query_keeps_sibling_actor_totals_separate(self):
        now_at = datetime.now(timezone.utc)
        start = (now_at - timedelta(seconds=10)).isoformat()
        end = (now_at - timedelta(seconds=5)).isoformat()
        base = {"mode": "optimize", "started_at": start, "exited_at": end,
                "status": "exited", "overdue": False}
        rows = [
            {**base, "dwell": {"goal": "topic:niche-book-production/NB1", "actor_scope": "managed_run:actor-a",
                                "topic": "niche-book-production", "workstream": "NB1", "fallback_used": False}},
            {**base, "dwell": {"goal": "topic:niche-book-production/NB1", "actor_scope": "managed_run:actor-b",
                                "topic": "niche-book-production", "workstream": "NB1", "fallback_used": False}},
        ]
        result = supervision_module.mode_dwell_metrics(rows, now_at, self.research_home)
        self.assertEqual({row["actor_scope"] for row in result}, {"managed_run:actor-a", "managed_run:actor-b"})
        self.assertEqual([row["elapsed_seconds"] for row in result], [5, 5])

    def test_recurrence_inside_episode_does_not_count_as_repeated_episode(self):
        self.record()
        self.record("--action", "try another route", "--cause", "secondary-cause")
        view = self.invoke("query")
        self.assertEqual(view["repeated_mode_dwell"], [])
        self.assertEqual(view["repeated_causes"], {})

    def test_sibling_mode_metrics_keep_measured_zero_distinct_from_missing(self):
        actor_a = "123e4567-e89b-12d3-a456-426614174000"
        actor_b = "123e4567-e89b-12d3-a456-426614174001"
        first = self.record("--id", "zero-effort", "--episode", "zero-episode", supervisor_run_id=actor_a)
        self.invoke("close", "--id", first["id"], "--outcome", "Checked", "--proof", "gate.log",
                    "--active-seconds", "0")
        self.invoke("exit", "--episode", first["episode"], "--reviewed-deadline", first["review_by"],
                    "--outcome", "Completed", "--proof", "closeout.log")
        second = self.record("--id", "unknown-effort", "--episode", "unknown-episode",
                             "--goal-workstream", "NB4", supervisor_run_id=actor_b)
        self.invoke("close", "--id", second["id"], "--outcome", "Checked", "--proof", "gate.log")
        view_a = self.invoke("query", env=self.managed_actor_env(actor_a))
        view_b = self.invoke("query", env=self.managed_actor_env(actor_b))
        self.assertEqual(view_a["repeated_mode_dwell"], [])
        metric_a, = view_a["mode_metrics"]
        metric_b, = view_b["mode_metrics"]
        self.assertEqual(metric_a["active_seconds"], {
            "observed_total": 0, "with_measurement": 1, "closed_decisions": 1,
        })
        self.assertEqual(metric_b["active_seconds"], {
            "observed_total": None, "with_measurement": 0, "closed_decisions": 1,
        })

    def test_unallocated_goal_gets_one_manager_scheduled_window_then_refuses_reentry(self):
        model_path = self.research_home / "topics" / "niche-book-production" / "model" / "MODEL.json"
        data = json.loads(model_path.read_text())
        workstream = next(row for row in data["workstreams"] if row["id"] == "NB1")
        del workstream["mode_dwell"]["seconds"]["recover"]
        model_path.write_text(json.dumps(data))

        actor = "123e4567-e89b-12d3-a456-426614174000"
        first = self.record(supervisor_run_id=actor)
        self.assertTrue(first["dwell"]["fallback_window"])
        self.assertEqual(first["dwell"]["review_by"], self.deadline)
        self.invoke("exit", "--episode", first["episode"], "--reviewed-deadline", first["review_by"],
                    "--outcome", "Evidence window ended", "--proof", "review.md")
        refused = self.record("--cause", "cause-switch", "--episode", "second-episode",
                              supervisor_run_id=actor, succeeds=False)
        self.assertIn("fallback_window_already_used", refused)

    def test_manager_schedule_caps_long_caller_review_deadline(self):
        longer = (datetime.fromisoformat(self.deadline) + timedelta(hours=5)).isoformat()
        decision = self.record("--review-by", longer)
        self.assertEqual(decision["review_by"], self.deadline)
        self.assertEqual(decision["dwell"]["review_by"], self.deadline)

    def test_missing_manager_state_schedule_refuses_action_mode(self):
        (self.home / "STATE.md").unlink()
        refused = self.record(succeeds=False)
        self.assertIn("missing finite parent/observation bound", refused)

    def test_incident_owner_keeps_the_direct_report_identity(self):
        owner = ("--incident-owner", "scenario:research-desk")
        self.assertIn("requires Recover", self.record(*owner, "--mode", "monitor", succeeds=False))
        decision = self.record(*owner)
        self.assertEqual(decision["subject"], "topic:demo")
        self.assertEqual(decision["incident_owner"], "scenario:research-desk")

    def test_mode_metrics_distinguish_zero_from_missing(self):
        first = self.record()
        second = self.record("--episode", "other-landing", "--goal-workstream", "NB4")
        for row, metrics in ((first, ("--cost-usd", "0")), (second, ())):
            self.invoke("close", "--id", row["id"], "--outcome", "Verifier returned",
                        "--proof", "gate.log", *metrics)
        view = self.invoke("query", "--role", first["role"])
        (metric,) = view["mode_metrics"]
        self.assertEqual(metric["episodes"], 2)
        self.assertEqual(metric["active_episodes"], 2)
        self.assertEqual(metric["cost_usd"], {
            "observed_total": 0, "with_measurement": 1, "closed_decisions": 2,
        })
        self.assertIsNone(metric["active_seconds"]["observed_total"])
        self.assertEqual(self.invoke("query", "--role", "other")["mode_metrics"], [])

    def test_unknown_ambition_has_one_bounded_probe_per_scope(self):
        started = datetime.now(timezone.utc)
        packet = {
            "subject": "topic:demo", "review_by": self.deadline,
            "can_optimize": True, "can_calibrate": True,
            "runtime": {
                "value": "healthy", "source": "owner-run-id",
                "observed_at": started.isoformat(), "valid_until": self.deadline,
            },
        }
        source = self.home / "ambition.json"
        source.write_text(json.dumps(packet))
        base = (
            "--role", "research-manager", "--subject", "topic:demo", "--cause", "unknown-ambition",
            "--reason", "Measure the next proof", "--next-observation", "Read the proof",
            "--exit-condition", "The bounded observation arrives", "--action", "Review the next assignment",
            "--goal-home", str(self.research_home), "--goal-topic", "niche-book-production",
            "--goal-workstream", "NB1",
            "--observations", str(source),
        )
        first_flags = (*base, "--episode", "first", "--id", "first-probe")
        first = self.invoke("record", *first_flags)
        self.assertEqual(first["policy"]["trigger"], "bounded_ambition_probe")
        second_flags = (*base, "--episode", "second", "--id", "second-probe")
        self.assertIn("still active", self.invoke("record", *second_flags, succeeds=False))
        self.invoke("exit", "--episode", "first", "--reviewed-deadline", first["review_by"],
                    "--outcome", "Observation did not resolve ambition", "--proof", "review.json")
        second = self.invoke("record", *second_flags)
        self.assertEqual(second["mode"], "calibrate")
        self.assertEqual(second["policy"]["prior_bounded_probe"], "first-probe")
        self.assertEqual(first, self.invoke("record", *first_flags))
        self.assertEqual(second, self.invoke("record", *second_flags))

    def test_record_binds_policy_to_exact_subject_and_deadline(self):
        instant = datetime.now(timezone.utc)
        expires = (instant + timedelta(minutes=15)).isoformat()
        packet = {
            "subject": "topic:demo", "review_by": self.deadline,
            "can_optimize": True, "can_calibrate": True,
            "runtime": {
                "value": "healthy", "source": "owner-run-id",
                "observed_at": instant.isoformat(), "valid_until": expires,
            },
            "proof": {
                "value": "scheduled", "source": "check-receipt",
                "observed_at": instant.isoformat(), "valid_until": self.deadline,
                "due_at": self.deadline,
            },
        }
        path = self.home / "observations.json"
        path.write_text(json.dumps(packet))
        flags = (
            "--id", "bound", "--role", "research-manager", "--subject", "topic:demo",
            "--cause", "pending-proof", "--reason", "Proof is scheduled",
            "--episode", "proof-episode", "--next-observation", "Read verifier result",
            "--exit-condition", "Verifier result becomes available", "--action", "wait",
            "--goal-home", str(self.research_home), "--goal-topic", "niche-book-production",
            "--goal-workstream", "NB1",
            "--observations", str(path),
        )
        refused = self.invoke("record", *flags, "--mode", "recover", succeeds=False)
        self.assertIn("--override-reason", refused)
        refused = self.invoke("record", *flags, "--subject", "topic:other", succeeds=False)
        self.assertIn("exact subject", refused)
        first = self.invoke("record", *flags)
        self.assertEqual(first["mode"], "monitor")
        self.assertEqual(first["review_by"], expires)
        self.assertEqual(first["policy"]["trigger"], "credible_proof_due")
        self.assertEqual(first, self.invoke("record", *flags))
        path.write_text(json.dumps(packet, indent=2))
        self.assertIn("already used", self.invoke("record", *flags, succeeds=False))
        review_flags = ("--episode", "proof-episode", "--reviewed-deadline", expires,
                        "--next-observation", "Check later", "--reason", "A new proof is scheduled",
                        "--goal-home", str(self.research_home), "--goal-topic", "niche-book-production",
                        "--goal-workstream", "NB1")
        self.assertIn("requires --observations", self.invoke(
            "renew", *review_flags, "--review-by", self.deadline, "--evidence", "old-run", succeeds=False))
        packet["runtime"]["valid_until"] = self.deadline
        path.write_text(json.dumps(packet))
        refused = self.invoke("renew", *review_flags, "--observations", str(path), succeeds=False)
        self.assertIn("verified_progress_or_pace_failed", refused)

    def test_overdue_wait_surfaces_on_next_read(self):
        decision = self.record()
        history = self.home / "supervision.jsonl"
        started = datetime.fromisoformat(decision["recorded_at"])
        decision["recorded_at"] = (started - timedelta(minutes=2)).isoformat()
        decision["review_by"] = (started - timedelta(minutes=1)).isoformat()
        decision["dwell"]["review_by"] = decision["review_by"]
        history.write_text(json.dumps(decision) + "\n", encoding="utf-8")
        self.assertTrue(self.invoke("query")["decisions"][0]["overdue"])
        self.assertTrue(self.invoke("query")["episodes"][0]["overdue"])

    def test_review_lag_sums_only_time_past_each_episode_deadline(self):
        first = self.record()
        started = datetime.now(timezone.utc) - timedelta(minutes=5)

        def at(seconds):
            return (started + timedelta(seconds=seconds)).isoformat()

        first.update(recorded_at=at(0), review_by=at(60))
        first["dwell"]["review_by"] = at(60)
        renewed = {
            "event": "episode-renewal", "id": first["episode"], "recorded_at": at(75),
            "reviewed_deadline": at(60), "review_by": at(120), "next_observation": "Read verifier",
        }
        exited = {
            "event": "episode-exit", "id": first["episode"], "recorded_at": at(150),
            "reviewed_deadline": at(120), "outcome": "Proof read",
        }
        history = self.home / "supervision.jsonl"
        history.write_text("\n".join(map(json.dumps, (first, renewed, exited))) + "\n")
        view = self.invoke("query")
        self.assertEqual(view["episodes"][0]["elapsed_seconds"], 150)
        self.assertEqual(view["episodes"][0]["review_lag_seconds"], 45)
        self.assertEqual(view["mode_metrics"][0]["review_lag_seconds_sum"], 45)

    def test_one_due_subject_wakes_without_moving_the_full_sweep(self):
        due = self.record()
        later = self.record("--subject", "topic:later", "--episode", "later", "--goal-workstream", "NB4")
        history = self.home / "supervision.jsonl"
        started = datetime.fromisoformat(due["recorded_at"])
        due["recorded_at"] = (started - timedelta(minutes=2)).isoformat()
        due["review_by"] = (started - timedelta(minutes=1)).isoformat()
        due["dwell"]["review_by"] = due["review_by"]
        history.write_text("\n".join(map(json.dumps, (due, later))) + "\n", encoding="utf-8")
        last = datetime.fromisoformat(due["recorded_at"]) - timedelta(minutes=30)
        schedule = self.invoke("query", "--open-only", "--last-sweep", last.isoformat())["review_schedule"]
        self.assertEqual(schedule["due_subjects"], [due["subject"]])
        self.assertEqual(schedule["wake_by"], due["review_by"])
        self.assertFalse(schedule["sweep_due"])
        self.assertEqual(schedule["next_sweep_by"], (last + timedelta(hours=1)).isoformat())
        old = last - timedelta(hours=1)
        self.assertTrue(self.invoke("query", "--last-sweep", old.isoformat())["review_schedule"]["sweep_due"])

    def test_renewal_checks_the_observed_deadline_and_exit_measures_dwell(self):
        decision = self.record()
        self.invoke("close", "--id", decision["id"], "--outcome", "Verifier restarted", "--proof", "restart.log")
        first_view = self.invoke("query", "--open-only")["episodes"][0]
        self.assertEqual(first_view["status"], "active")
        self.assertEqual(first_view["open_decisions"], 0)
        deadline = (datetime.fromisoformat(self.deadline) + timedelta(hours=1)).isoformat()
        renewal_flags = ("--episode", decision["episode"], "--reviewed-deadline", first_view["review_by"],
                         "--review-by", deadline, "--next-observation", "Read second verifier result",
                         "--reason", "Restart receipt alone does not prove the original gate", "--evidence", "restart.log",
                         "--goal-home", str(self.research_home), "--goal-topic", "niche-book-production",
                         "--goal-workstream", "NB1")
        refusal = self.invoke("renew", *renewal_flags, succeeds=False)
        self.assertIn("verified_progress_or_pace_failed", refusal)
        active = self.invoke("query")["episodes"][0]
        self.assertEqual(active["review_by"], first_view["review_by"])
        self.assertEqual(active["next_observation"], first_view["next_observation"])
        self.assertEqual(active["renewals"], [])
        self.assertEqual(active["renewal_count"], 0)
        mode_metric = self.invoke("query")["mode_metrics"][0]
        self.assertEqual(mode_metric["renewal_count"], 0)
        self.assertEqual(mode_metric["review_extension_seconds_sum"], 0)
        self.assertEqual(active["started_at"], first_view["started_at"])
        exit_flags = ("--episode", decision["episode"], "--outcome", "Original verifier passed", "--proof", "gate.log")
        wrong_deadline = "2001-01-01T00:00:00+00:00"
        self.assertIn("deadline changed", self.invoke("exit", *exit_flags, "--reviewed-deadline",
                                                       wrong_deadline, succeeds=False))
        exit_event = self.invoke("exit", *exit_flags, "--reviewed-deadline", first_view["review_by"])
        self.assertEqual(self.invoke("exit", *exit_flags, "--reviewed-deadline",
                                     first_view["review_by"]), exit_event)
        self.assertEqual(self.invoke("query", "--open-only")["episodes"], [])
        view = self.invoke("query")
        episode = view["episodes"][0]
        self.assertEqual(episode["status"], "exited")
        self.assertEqual(episode["exit"], exit_event)
        self.assertEqual(episode["exited_at"], exit_event["recorded_at"])
        self.assertGreater(episode["elapsed_seconds"], view["decisions"][0]["elapsed_seconds"])
        self.assertFalse(episode["overdue"])
        self.assertIn("episode has exited", self.record(succeeds=False))

    def test_episode_exit_preserves_an_open_decisions_followup(self):
        decision = self.record()
        self.invoke("exit", "--episode", decision["episode"], "--reviewed-deadline", self.deadline,
                    "--outcome", "Manager changed modes", "--proof", "STATE.md")
        self.assertEqual(len(self.invoke("query", "--open-only")["decisions"]), 1)
        self.invoke("close", "--id", decision["id"], "--outcome", "Later observation received", "--proof", "gate.log")
        view = self.invoke("query")
        self.assertLess(view["episodes"][0]["elapsed_seconds"], view["decisions"][0]["elapsed_seconds"])

    def test_concurrent_decisions_are_all_visible_in_the_owning_home(self):
        workstreams = ("NB1", "NB4", "NB7", "NB9", "NB10", "NB11", "NB2", "NB3")
        with ThreadPoolExecutor(max_workers=4) as executor:
            decisions = list(executor.map(
                lambda i: self.record("--episode", f"landing-{i}", "--goal-workstream", workstreams[i]),
                range(len(workstreams)),
            ))
        recorded = self.invoke("query")["decisions"]
        self.assertEqual({event["id"] for event in recorded}, {event["id"] for event in decisions})
        self.home = self.home / "other"
        self.home.mkdir()
        self.assertEqual(self.invoke("query")["decisions"], [])
        self.assertFalse((self.home / "supervision.jsonl").exists())

    def test_nested_managed_writer_uses_run_home_and_stamps_commission_on_events(self):
        self.commission_home(managed_run_id=self.ROOT_RUN, session_id=None, thread_id=None)
        tree = {
            "root": {"run_id": self.ROOT_RUN, "depth": 0, "children": [{
                "run_id": self.NESTED_RUN, "parent_run_id": self.ROOT_RUN, "depth": 1, "children": [],
            }]},
            "node_count": 2,
            "truncated": False,
        }
        fake_bin = self.home / "bin"
        fake_bin.mkdir()
        cli = fake_bin / "agent-manager"
        cli.write_text(
            "#!/usr/bin/env python3\nimport json, sys\n"
            "if sys.argv[1:] == ['run', 'identity', '--json']:\n"
            f" print(json.dumps({{'valid': True, 'claims': {{'run_id': '{self.NESTED_RUN}'}}}}))\n"
            f"elif sys.argv[1:] == ['run', 'tree', '{self.ROOT_RUN}', '--json']:\n"
            f" print(json.dumps(json.loads({json.dumps(json.dumps(tree))})))\n"
            "else:\n print('{}')\n raise SystemExit(2)\n",
            encoding="utf-8",
        )
        cli.chmod(0o755)
        env = os.environ.copy()
        env["PATH"] = str(fake_bin) + os.pathsep + env.get("PATH", "")
        env["VROOLI_AGENT_IDENTITY_TOKEN"] = "opaque-test-token"
        env["VROOLI_RESEARCH_HOME"] = str(self.research_home)

        decision = self.record("--id", "nested-decision", supervisor_run_id=self.NESTED_RUN, env=env)
        actor_home = self.research_home / "actors" / self.NESTED_RUN
        ledger = actor_home / "supervision.jsonl"
        self.assertTrue(ledger.is_file())
        self.assertFalse((self.home / "supervision.jsonl").exists())
        self.assertEqual(decision["actor_run_id"], self.NESTED_RUN)
        self.assertEqual(decision["actor_kind"], "managed_run")
        self.assertEqual(decision["commission_id"], "commission-1")
        rows = [json.loads(line) for line in ledger.read_text().splitlines()]
        self.assertEqual([row["commission_id"] for row in rows], ["commission-1"])

        queried = self.invoke("query", "--episode", decision["episode"], env=env)
        self.assertEqual(queried["decisions"][0]["commission_id"], "commission-1")
        self.invoke("close", "--id", decision["id"], "--outcome", "Observed", "--proof", "proof.md", env=env)
        rows = [json.loads(line) for line in ledger.read_text().splitlines()]
        self.assertEqual([row["commission_id"] for row in rows], ["commission-1", "commission-1"])

    def test_same_episode_label_is_scoped_by_commission_and_dwell_stays_actor_global(self):
        self.deadline = (datetime.now(timezone.utc) + timedelta(minutes=20)).isoformat()
        first_home = self.commission_home(managed_run_id=self.ROOT_RUN, session_id=None, thread_id=None)
        first = self.record("--id", "first-commission-decision", "--episode", "manager-window",
                            supervisor_run_id=self.ROOT_RUN)

        actor_ledger = self.research_home / "actors" / self.ROOT_RUN / "supervision.jsonl"
        rows = [json.loads(line) for line in actor_ledger.read_text().splitlines()]
        old_start = (datetime.now(timezone.utc) - timedelta(seconds=30)).isoformat()
        for row in rows:
            if row["event"] == "decision" and row["id"] == first["id"]:
                row["recorded_at"] = old_start
        actor_ledger.write_text("".join(json.dumps(row) + "\n" for row in rows), encoding="utf-8")

        second_home = self.research_home / "cohorts" / "commission-2"
        second_home.mkdir(parents=True)
        packet = json.loads((first_home / "PACKET.json").read_text())
        packet["commission_id"] = "commission-2"
        (second_home / "PACKET.json").write_text(json.dumps(packet), encoding="utf-8")
        launch = json.loads((first_home / "LAUNCH.json").read_text())
        launch["commission_id"] = "commission-2"
        (second_home / "LAUNCH.json").write_text(json.dumps(launch), encoding="utf-8")
        self.home = second_home
        self.deadline = (datetime.now(timezone.utc) + timedelta(minutes=50)).isoformat()
        self.set_state(next_review=self.deadline,
                       allowance_end=(datetime.fromisoformat(self.deadline) + timedelta(hours=1)).isoformat())
        second = self.record("--id", "second-commission-decision", "--episode", "manager-window",
                             "--mode", "monitor", supervisor_run_id=self.ROOT_RUN)
        self.assertEqual(second["commission_id"], "commission-2")
        self.assertEqual(second["mode"], "monitor")
        self.invoke("close", "--id", first["id"], "--outcome", "Observed", "--proof", "first.md",
                    home=first_home)
        self.invoke("exit", "--episode", "manager-window", "--reviewed-deadline", first["review_by"],
                    "--outcome", "First commission ended", "--proof", "first-closeout.md", home=first_home)
        repeated_recover = self.record("--id", "recover-reentry", "--episode", "other-window",
                                       supervisor_run_id=self.ROOT_RUN, succeeds=False)
        self.assertIn("fallback_window_already_used", repeated_recover)

        wrong_renewal = (
            "renew", "--episode", "manager-window", "--reviewed-deadline", first["review_by"],
            "--review-by", (datetime.fromisoformat(second["review_by"]) + timedelta(minutes=20)).isoformat(),
            "--next-observation", "Read commission two evidence", "--reason", "The episode remains bounded",
            "--evidence", "second.md", "--goal-home", str(self.research_home),
            "--goal-topic", "niche-book-production", "--goal-workstream", "NB1",
        )
        error = self.invoke(*wrong_renewal, succeeds=False)
        self.assertIn(f"review deadline changed; current deadline is {second['review_by']}", error)

        read_env = os.environ.copy()
        read_env.pop("VROOLI_AGENT_IDENTITY_TOKEN", None)
        first_view = self.invoke(
            "query", "--history-actor-run-id", self.ROOT_RUN, "--commission-id", "commission-1",
            "--episode", "manager-window", home=first_home, env=read_env,
        )
        second_view = self.invoke(
            "query", "--history-actor-run-id", self.ROOT_RUN, "--commission-id", "commission-2",
            "--episode", "manager-window", home=second_home, env=read_env,
        )
        self.assertEqual([row["commission_id"] for row in first_view["episodes"]], ["commission-1"])
        self.assertEqual([row["commission_id"] for row in second_view["episodes"]], ["commission-2"])
        self.assertEqual([row["id"] for row in first_view["decisions"]], [first["id"]])
        self.assertEqual([row["id"] for row in second_view["decisions"]], [second["id"]])
        # Existing charters ask for a wake from the commission folder.
        # The other live commission on this actor must not wake a closed one.
        sweep = self.invoke(
            "query", "--history-actor-run-id", self.ROOT_RUN, "--open-only",
            "--last-sweep", datetime.now(timezone.utc).isoformat(), home=first_home, env=read_env,
        )
        self.assertIsNone(sweep["next_review_by"])
        self.assertEqual(sweep["review_schedule"]["wake_by"], sweep["review_schedule"]["next_sweep_by"])
        recover_metric = next(row for row in second_view["mode_dwell"] if row["mode"] == "recover")
        self.assertGreaterEqual(recover_metric["elapsed_seconds"], 20)
        self.assertEqual(recover_metric["episodes"], 1)

        self.assertEqual(self.invoke("query", "--episode", "manager-window")["episodes"][0]["status"], "active")
        self.invoke("exit", "--episode", "manager-window", "--reviewed-deadline", second["review_by"],
                    "--outcome", "Second commission closed", "--proof", "second-final.md", home=second_home)
        final_second = self.invoke(
            "query", "--history-actor-run-id", self.ROOT_RUN, "--commission-id", "commission-2",
            "--episode", "manager-window", home=second_home, env=read_env,
        )
        self.assertEqual(final_second["episodes"][0]["status"], "exited")


class ActorHomeTest(unittest.TestCase):
    ROOT = "123e4567-e89b-12d3-a456-426614174000"
    ACTOR = "d9428888-122b-4e19-a5b0-f98e85b10161"

    def tree(self, *, truncated=False, child_run_id=None, parent_run_id=None):
        result = {
            "root": {
                "run_id": self.ROOT, "children": [{
                    "run_id": child_run_id or self.ACTOR, "parent_run_id": parent_run_id or self.ROOT,
                    "depth": 1, "children": [],
                }],
            },
            "node_count": 2,
        }
        if truncated:
            result["truncated"] = True
        return result

    def verify_tree(self, tree):
        result = subprocess.CompletedProcess([], 0, json.dumps(tree), "")
        with mock.patch.object(supervision_module.shutil, "which", return_value="agent-manager"), \
                mock.patch.object(supervision_module.subprocess, "run", return_value=result):
            supervision_module.verify_nested_actor_membership(self.ROOT, self.ACTOR)

    def test_actor_home_uses_only_canonical_uuid_children_and_refuses_symlinks(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary) / "research"
            resolved = supervision_module.actor_history_home(root, self.ACTOR)
            self.assertEqual(resolved, root / "actors" / self.ACTOR)
            with self.assertRaisesRegex(Exception, "canonical Agent Manager UUID"):
                supervision_module.actor_history_home(root, "../outside")
            (root / "actors" / self.ACTOR).rmdir()
            (root / "actors" / self.ACTOR).symlink_to(Path(temporary), target_is_directory=True)
            with self.assertRaisesRegex(ValueError, "symlink"):
                supervision_module.actor_history_home(root, self.ACTOR)

    def test_actor_ledger_and_lock_slots_reject_symlinks(self):
        with tempfile.TemporaryDirectory() as temporary:
            home = Path(temporary) / "actor"
            home.mkdir()
            for path in (home / supervision_module.HISTORY, home / f".{supervision_module.HISTORY}.lock"):
                path.symlink_to(Path(temporary) / "external")
                with self.assertRaisesRegex(ValueError, "regular file"):
                    supervision_module.validate_history_files(home)
                path.unlink()

    def test_nested_membership_requires_complete_well_formed_unique_tree(self):
        self.verify_tree(self.tree())
        duplicate = self.tree()
        duplicate["root"]["children"].append(dict(duplicate["root"]["children"][0]))
        duplicate["node_count"] = 3
        truncated = self.tree(truncated=True)
        bad_parent = self.tree(parent_run_id=self.ACTOR)
        wrong_count = dict(self.tree(), node_count=1)
        bool_depth = self.tree()
        bool_depth["root"]["children"][0]["depth"] = True
        false_parent = self.tree()
        false_parent["root"]["parent_run_id"] = False
        for invalid in (duplicate, truncated, bad_parent, wrong_count, bool_depth, false_parent):
            with self.assertRaisesRegex(ValueError, "incomplete or does not prove"):
                self.verify_tree(invalid)

    def test_managed_root_and_nested_run_resolve_to_global_actor_homes(self):
        with tempfile.TemporaryDirectory() as temporary:
            research_home = Path(temporary) / "research"
            commission = research_home / "cohorts" / "commission-1"
            commission.mkdir(parents=True)
            binding = {"state": "exact_managed_run", "commission_id": "commission-1", "managed_run_id": self.ROOT}
            with mock.patch.object(supervision_module, "runtime_binding", return_value=binding):
                root_home, root_kind = supervision_module.history_home_for_actor(commission, research_home, self.ROOT)
                self.assertEqual(root_home, research_home / "actors" / self.ROOT)
                self.assertEqual(root_kind, "managed_run")
                with mock.patch.object(supervision_module, "verify_nested_actor_membership") as verify:
                    nested_home, nested_kind = supervision_module.history_home_for_actor(
                        commission, research_home, self.ACTOR,
                    )
                verify.assert_called_once_with(self.ROOT, self.ACTOR)
                self.assertEqual(nested_home, research_home / "actors" / self.ACTOR)
                self.assertEqual(nested_kind, "managed_run")


if __name__ == "__main__":
    unittest.main()
