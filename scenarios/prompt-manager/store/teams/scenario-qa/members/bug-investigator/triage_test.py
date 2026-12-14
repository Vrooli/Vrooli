from contextlib import redirect_stderr, redirect_stdout
import io
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

import triage


class Memory:
    def __init__(self):
        self.entries = {}
        self.notices = {}
        self.publications = {}
        self.recall_hits = []
        self.recall_error = None
        self.missing_category = None
        self.lose_receipt = False
        self.publication_denied = False

    def __call__(self, *args):
        if args[:2] == ("journal", "notices"):
            category = args[-1]
            if category == self.missing_category:
                raise ValueError("classifier unavailable")
            after = int(args[args.index("--after") + 1])
            scope = args[args.index("--scope") + 1]
            return {"notices": [
                dict(sequence=str(sequence), observation_id=entry, category_id=category, scope=scope)
                for sequence, entry in self.notices.get(category, []) if sequence > after
            ][:100]}
        if args[:2] == ("recall", "zoom"):
            return {"constituents": [self.entries[args[-1]]]} if args[-1] in self.entries else {}
        if args[0] == "recall":
            if self.recall_error:
                raise ValueError(self.recall_error)
            return {"hits": self.recall_hits}
        if args[0] == "remember":
            if self.publication_denied:
                raise ValueError("publication requires the investigator heartbeat")
            key = args[args.index("--request-key") + 1]
            evidence = json.loads(args[args.index("--evidence") + 1])
            record = self.publications.setdefault(key, dict(id=f"account-{len(self.publications) + 1}", evidence=evidence))
            if record["evidence"] != evidence:
                raise ValueError("request key collision")
            if self.lose_receipt:
                self.lose_receipt = False
                raise ValueError("lost the successful write response")
            return {"entries": [record]}
        raise AssertionError(f"unexpected Memory call {args}")

    def capture(self, observation_id, text):
        self.entries[observation_id] = dict(entry_id=observation_id, text=text)


class DefectTriageTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.path = Path(directory.name) / "triage.sqlite3"
        self.db = triage.connect(self.path)
        self.addCleanup(lambda: self.db.close())
        self.memory = Memory()
        mock = patch.object(triage, "memory", side_effect=self.memory)
        self.calls = mock.start()
        self.addCleanup(mock.stop)

    def test_partial_notice_outage_resumes_each_feed_without_duplicates(self):
        self.memory.notices = {
            "defect-report": [(seq, f"observation-{seq}") for seq in range(1, 103)],
            "resolution-update": [(103, "observation-42"), (104, "resolution")],
        }
        self.memory.missing_category = "resolution-update"
        with self.assertRaisesRegex(ValueError, "classifier unavailable"):
            triage.sync(self.db, triage.DEFAULT_SCOPE, 1)
        self.db.close()
        self.db = triage.connect(self.path)
        self.assertEqual(triage.status(self.db, triage.DEFAULT_SCOPE, False)["checkpoints"], {"defect-report": 100})
        self.memory.missing_category = None
        self.assertEqual(triage.sync(self.db, triage.DEFAULT_SCOPE, 1)["accepted"], 3)
        self.assertEqual(triage.sync(self.db, triage.DEFAULT_SCOPE, 1)["accepted"], 0)
        state = triage.status(self.db, triage.DEFAULT_SCOPE, True)
        self.assertEqual(state["pending_count"], 103)
        self.assertEqual(state["checkpoints"], {"defect-report": 102, "resolution-update": 104})
        self.assertEqual(state["pending"][0]["observation_id"], "observation-1")

    def test_scoped_disposition_and_history_survive_retry_and_outage(self):
        scope = triage.DEFAULT_SCOPE
        self.memory.capture("report", "Browser capture fails")
        initial = dict(action="new", observation_id="report", title="Browser capture timeout",
                       owner="bug-investigator", next_action="Verify both session types",
                       scope="unspecified", status="suspected", summary="Reported without environment",
                       observed_at="2026-11-23T10:00:00Z")
        created = triage.decide(self.db, scope, initial)
        case = created["case_id"]
        self.memory.lose_receipt = True
        with self.assertRaisesRegex(ValueError, "lost the successful write response"):
            triage.publish(self.db, 10)
        self.db.close()
        self.db = triage.connect(self.path)
        self.assertEqual(triage.decide(self.db, scope, initial), created)
        self.assertEqual(triage.publish(self.db, 10)["published"], 1)
        self.assertEqual(len(self.memory.publications), 1)

        self.memory.capture("local-fix", "Capture works locally; remote still fails")
        self.memory.recall_hits = [{"entry_id": "account-1", "node_id": "account:account-1", "summary": True}]
        review = triage.review(self.db, scope, "local-fix", "Browser capture timeout")
        self.assertEqual(review["related_cases"], [case])
        self.assertEqual(review["related"]["hits"][0]["node_id"], "account:account-1")
        observed = "2026-11-25T10:00:00Z"
        update = dict(action="update", observation_id="local-fix", case_id=case, next_action="Fix remote capture",
                      supersedes_scopes=["unspecified"], states=[
                          dict(scope="local", status="fixed", observed_at=observed, summary="Patched build works"),
                          dict(scope="remote", status="open", observed_at=observed, summary="Retest still timed out"),
                      ])
        self.assertEqual(triage.decide(self.db, scope, update)["effect"], "current")

        self.memory.capture("late-report", "Historical log confirms local timeout on old build")
        late = dict(action="update", observation_id="late-report", case_id=case,
                    scope="local", status="open", summary="Old local failure",
                    observed_at="2026-11-24T10:00:00Z", next_action="Reopen local capture")
        self.assertEqual(triage.decide(self.db, scope, late)["effect"], "history")
        self.assertEqual(triage.publish(self.db, 10)["published"], 2)
        account = triage.cases(self.db, scope, "", 1, False, "")["cases"][0]
        self.assertEqual(account["owner"], "bug-investigator")
        self.assertEqual(account["next_action"], "Fix remote capture")
        self.assertEqual(account["created_at"], "2026-11-23T10:00:00.000000+00:00")
        self.assertEqual({state["scope"]: state["status"] for state in account["states"]},
                         {"local": "fixed", "remote": "open"})
        self.assertEqual(account["states"][0]["decision_source_id"], "local-fix")
        self.assertEqual(account["states"][0]["decision_revision"], 2)
        self.assertEqual(account["evidence_ids"], ["late-report", "local-fix", "report"])
        self.assertEqual(account["reconciled_ids"], ["late-report", "local-fix", "report"])

        self.memory.capture("contradiction", "Local patched build still fails in equivalent validation")
        conflict = dict(late, observation_id="contradiction", observed_at=observed, summary="Equivalent test failed")
        triage.decide(self.db, scope, conflict)
        state = triage.lookup(self.db, case)[1]["states"][0]
        self.assertEqual(state["status"], "inconclusive")
        self.assertEqual(state["evidence_ids"], ["contradiction", "local-fix"])

    def test_failed_command_publication_keeps_revision_for_supported_retry(self):
        scope = triage.DEFAULT_SCOPE
        self.memory.capture("source-observation", "The reported capture failure is reproducible")
        decision = self.path.with_name("decision.json")
        decision.write_text(json.dumps(dict(
            action="new", observation_id="source-observation", title="Capture failure",
            owner="bug-investigator", next_action="Verify the fix", scope="test build",
            status="open", summary="Capture fails on the supported test build",
            observed_at="2026-12-10T10:00:00Z",
        )), encoding="utf-8")

        def invoke(*args, exit_code=0):
            output, errors = io.StringIO(), io.StringIO()
            with patch.object(sys, "argv", ["triage.py", "--state", str(self.path), *args]), \
                    redirect_stdout(output), redirect_stderr(errors):
                self.assertEqual(triage.main(), exit_code, errors.getvalue())
            return (json.loads(output.getvalue()) if exit_code == 0 else None), errors.getvalue()

        self.memory.publication_denied = True
        _, errors = invoke("decide", str(decision), exit_code=1)
        self.assertIn("Decision saved locally for source-observation", errors)
        self.assertIn("Retry publish when Memory recovers", errors)
        state, _ = invoke("status")
        self.assertEqual(state["pending_publications"], 1)
        case = invoke("cases")[0]["cases"][0]
        self.assertEqual(case["evidence_ids"], ["source-observation"])
        self.assertEqual(case["states"][0]["decision_source_id"], "source-observation")
        self.assertEqual(case["revision"], 1)
        self.assertEqual(self.memory.entries.keys(), {"source-observation"})

        self.memory.publication_denied = False
        published, _ = invoke("publish")
        self.assertEqual(published, {"published": 1, "pending_publications": 0})
        replayed, _ = invoke("publish")
        self.assertEqual(replayed, {"published": 0, "pending_publications": 0})
        self.assertEqual(len(self.memory.publications), 1)
        account = next(iter(self.memory.publications.values()))["evidence"]
        self.assertEqual(account["evidence_ids"], ["source-observation"])
        self.assertEqual(account["states"][0]["decision_source_id"], "source-observation")
        self.assertEqual(len(self.memory.entries), 1)

    def test_next_review_schedule_is_explicit_normalized_preserved_and_clearable(self):
        scope = triage.DEFAULT_SCOPE
        self.memory.capture("scheduled-report", "The supported build still fails")
        created = triage.decide(self.db, scope, dict(
            action="new", observation_id="scheduled-report", title="Persistent failure",
            owner="bug-investigator", next_action="Reproduce on the supported build",
            next_review_at="2026-12-20T12:00:00-05:00", scope="supported build", status="open",
            summary="Failure is reproducible", observed_at="2026-12-12T10:00:00Z",
        ))
        case_id = created["case_id"]
        account = triage.lookup(self.db, case_id)[1]
        self.assertEqual(account["next_review_at"], "2026-12-20T17:00:00.000000+00:00")

        self.memory.capture("follow-up", "The defect remains reproducible")
        triage.decide(self.db, scope, dict(
            action="update", observation_id="follow-up", case_id=case_id,
            scope="supported build", status="open", summary="Follow-up confirms failure",
            observed_at="2026-12-13T10:00:00Z",
        ))
        self.assertEqual(triage.lookup(self.db, case_id)[1]["next_review_at"],
                         "2026-12-20T17:00:00.000000+00:00")

        self.memory.capture("late-follow-up", "A late observation confirms the original failure")
        late = triage.decide(self.db, scope, dict(
            action="update", observation_id="late-follow-up", case_id=case_id,
            scope="supported build", status="open", summary="Older evidence remains historical",
            observed_at="2026-12-11T10:00:00Z", next_review_at="2026-12-21T10:00:00Z",
        ))
        self.assertEqual(late["effect"], "history")
        self.assertEqual(triage.lookup(self.db, case_id)[1]["next_review_at"],
                         "2026-12-21T10:00:00.000000+00:00")

        self.memory.capture("schedule-cleared", "The review date is no longer agreed")
        triage.decide(self.db, scope, dict(
            action="handoff", observation_id="schedule-cleared", case_id=case_id,
            reason="Review timing needs owner agreement", next_action="Confirm the review cadence",
            next_review_at=None,
        ))
        self.assertNotIn("next_review_at", triage.lookup(self.db, case_id)[1])

    def test_next_review_schedule_rejects_invalid_or_timezone_free_timestamps(self):
        for value in ("not-a-date", "2026-12-20T12:00:00", "2026-12-20 12:00:00-05:00"):
            with self.subTest(value=value), self.assertRaisesRegex(ValueError, "next_review_at"):
                triage.optional_review_at({"next_review_at": value})
        with self.assertRaisesRegex(ValueError, "only supported"):
            triage.decide(self.db, triage.DEFAULT_SCOPE, dict(
                action="history", observation_id="history", case_id="unused",
                reason="Historical observation", next_review_at="2026-12-20T12:00:00Z",
            ))

    def test_multiscope_case_stays_active_until_all_scopes_are_terminal_and_reopens(self):
        scope = triage.DEFAULT_SCOPE
        self.memory.capture("initial-report", "Capture fails on local and remote builds")
        created = triage.decide(self.db, scope, dict(
            action="new", observation_id="initial-report", title="Capture regression",
            owner="bug-investigator", next_action="Check local and remote builds",
            scope="local", status="suspected", summary="Scope not yet reproduced",
            observed_at="2026-12-01T10:00:00Z",
        ))
        case_id = created["case_id"]

        self.memory.capture("partial-fix", "Local passes, remote still times out")
        triage.decide(self.db, scope, dict(
            action="update", observation_id="partial-fix", case_id=case_id,
            next_action="Resolve the remote timeout", states=[
                dict(scope="local", status="fixed", observed_at="2026-12-02T10:00:00Z",
                     summary="Local capture passes", evidence_ids=["initial-report"]),
                dict(scope="remote", status="open", observed_at="2026-12-02T10:00:00Z",
                     summary="Remote capture still times out", evidence_ids=["initial-report"]),
            ],
        ))
        active = triage.cases(self.db, scope, "", 10, False, "")["cases"]
        self.assertEqual([case["case_id"] for case in active], [case_id])
        self.assertEqual({state["scope"]: state["status"] for state in active[0]["states"]},
                         {"local": "fixed", "remote": "open"})

        self.memory.capture("remote-dismissal", "The old remote environment is unsupported")
        triage.decide(self.db, scope, dict(
            action="update", observation_id="remote-dismissal", case_id=case_id,
            next_action="Monitor supported environments", states=[
                dict(scope="remote", status="dismissed", observed_at="2026-12-03T10:00:00Z",
                     summary="Unsupported remote environment; retained as an explicit scoped disposition",
                     evidence_ids=["initial-report"]),
            ],
        ))
        self.assertEqual(triage.cases(self.db, scope, "", 10, False, "")["cases"], [])
        closed = triage.cases(self.db, scope, "", 10, True, "")["cases"]
        self.assertEqual(len(closed), 1)
        self.assertEqual({state["scope"]: state["status"] for state in closed[0]["states"]},
                         {"local": "fixed", "remote": "dismissed"})
        self.assertIn("Unsupported remote environment", closed[0]["states"][1]["summary"])
        self.assertEqual(closed[0]["evidence_ids"], ["initial-report", "partial-fix", "remote-dismissal"])

        self.memory.capture("remote-contradiction", "The supported remote environment also fails")
        triage.decide(self.db, scope, dict(
            action="update", observation_id="remote-contradiction", case_id=case_id,
            next_action="Reproduce and repair the supported remote failure", states=[
                dict(scope="remote", status="inconclusive", observed_at="2026-12-04T10:00:00Z",
                     summary="New supported-environment evidence contradicts the dismissal",
                     evidence_ids=["remote-dismissal"]),
            ],
        ))
        reopened = triage.cases(self.db, scope, "", 10, False, "")["cases"]
        self.assertEqual([case["case_id"] for case in reopened], [case_id])
        self.assertEqual({state["scope"]: state["status"] for state in reopened[0]["states"]},
                         {"local": "fixed", "remote": "inconclusive"})
        self.assertEqual(reopened[0]["next_action"], "Reproduce and repair the supported remote failure")
        self.assertIn("remote-dismissal", reopened[0]["evidence_ids"])
        self.assertIn("remote-contradiction", reopened[0]["evidence_ids"])

    def test_old_case_stays_active_when_source_notice_disappears_or_unrelated_check_passes(self):
        scope = triage.DEFAULT_SCOPE
        self.memory.capture("old-failure", "A durable defect report")
        created = triage.decide(self.db, scope, dict(
            action="new", observation_id="old-failure", title="Persistent defect",
            owner="bug-investigator", next_action="Verify the original failure",
            scope="supported build", status="open", summary="The failure has not been resolved",
            observed_at="2024-01-01T10:00:00Z",
        ))
        case_id = created["case_id"]

        self.assertEqual(triage.sync(self.db, scope, 1)["accepted"], 0)
        self.memory.capture("unrelated-green-check", "A different suite passed")
        self.memory.notices["defect-report"] = [(1, "unrelated-green-check")]
        self.assertEqual(triage.sync(self.db, scope, 1)["accepted"], 1)
        reviewed = triage.review(self.db, scope, "unrelated-green-check", "different suite")
        self.assertEqual(reviewed["related_cases"], [])
        self.memory.recall_error = "semantic retrieval unavailable"
        with self.assertRaisesRegex(ValueError, "semantic retrieval unavailable"):
            triage.review(self.db, scope, "old-failure", "related issue")

        active = triage.cases(self.db, scope, "", 10, False, "")["cases"]
        self.assertEqual([case["case_id"] for case in active], [case_id])
        self.assertEqual(active[0]["owner"], "bug-investigator")
        self.assertEqual(active[0]["next_action"], "Verify the original failure")
        self.assertEqual(active[0]["states"][0]["status"], "open")
        self.assertEqual(active[0]["evidence_ids"], ["old-failure"])

    def test_ambiguous_notice_is_retained_without_case(self):
        scope = triage.DEFAULT_SCOPE
        self.memory.capture("ambiguous", "Something is wrong")
        self.memory.notices["defect-report"] = [(41, "ambiguous")]
        triage.sync(self.db, scope, 1)
        reviewed = triage.review(self.db, scope, None, None)
        self.assertEqual(reviewed["observation_id"], "ambiguous")
        decision = dict(action="dismiss", observation_id="ambiguous", reason="No identifiable failure")
        self.assertEqual(triage.decide(self.db, scope, decision)["action"], "dismiss")
        self.assertEqual(triage.review(self.db, scope, None, None), {"pending": False})
        self.assertEqual(triage.cases(self.db, scope, "", 1, True, "")["cases"], [])
        self.assertEqual(triage.publish(self.db, 10)["published"], 0)

    def test_imported_baseline_waits_for_authorized_publication_and_preserves_owner(self):
        scope = triage.DEFAULT_SCOPE
        baseline = dict(case_id="defect-legacy-knw-1", memory_scope=scope, title="Tool missed events",
                        owner="bug-investigator", next_action="Recheck documented workaround", severity="major",
                        evidence_ids=["legacy"], baseline_entry_id="legacy", states=[
                            dict(scope="unspecified", status="suspected", observed_at="2026-05-23T10:00:00Z",
                                 summary="Imported baseline", evidence_ids=["legacy"])
                        ])
        self.memory.capture("legacy", "Original report")
        self.assertEqual(triage.seed(self.db, [baseline]), {"seeded": 1})
        self.assertEqual(triage.seed(self.db, [baseline]), {"seeded": 0})
        # Reproduce a queue written before imported sources and publication
        # receipts were distinguished.
        self.db.execute("UPDATE accounts SET entry_id='legacy'")
        self.assertEqual(triage.status(self.db, scope, False)["pending_publications"], 1)
        result = triage.cases(self.db, scope, "", 1, False, "major")["cases"][0]
        self.assertIsNone(result["published_entry_id"])
        self.assertEqual(result["owner"], "bug-investigator")
        self.assertEqual(triage.review(self.db, scope, "legacy", None)["related_cases"], [baseline["case_id"]])
        with self.assertRaisesRegex(ValueError, "already linked"):
            triage.decide(self.db, scope, dict(baseline["states"][0], action="new", observation_id="legacy"))

        prior = tuple(self.db.execute("SELECT * FROM accounts").fetchone())
        self.memory.publication_denied = True
        with self.assertRaisesRegex(ValueError, "requires the investigator heartbeat"):
            triage.publish(self.db, 1)
        self.assertEqual(self.memory.publications, {})
        self.assertEqual(tuple(self.db.execute("SELECT * FROM accounts").fetchone()), prior)

        self.memory.publication_denied = False
        self.memory.lose_receipt = True
        with self.assertRaisesRegex(ValueError, "lost the successful write response"):
            triage.publish(self.db, 1)
        self.db.close()
        self.db = triage.connect(self.path)
        self.assertEqual(triage.publish(self.db, 1), {"published": 1, "pending_publications": 0})
        self.assertEqual(triage.publish(self.db, 1), {"published": 0, "pending_publications": 0})
        self.assertEqual(triage.seed(self.db, [baseline]), {"seeded": 0})
        publication = self.memory.publications["scenario-qa/defect-legacy-knw-1/1"]
        result = triage.cases(self.db, scope, "", 1, False, "major")["cases"][0]
        self.assertEqual(result["published_entry_id"], publication["id"])
        self.assertEqual(publication["evidence"]["states"][0]["status"], "suspected")
        self.assertEqual(publication["evidence"]["evidence_ids"], ["legacy"])
        self.assertEqual(publication["evidence"]["owner"], baseline["owner"])
        self.assertEqual(publication["evidence"]["next_action"], baseline["next_action"])
        self.assertEqual(len(self.memory.publications), 1)

    def test_new_case_publication_takes_precedence_over_imported_baseline(self):
        scope = triage.DEFAULT_SCOPE
        historical = dict(
            case_id="defect-legacy-knw-1", revision=1, title="Old report", evidence_ids=["legacy"],
            states=[dict(scope="unspecified", status="suspected", summary="Historical report")],
        )
        current = dict(
            case_id="defect-recent", revision=1, title="New report", evidence_ids=["recent"],
            states=[dict(scope="test build", status="open", summary="Failure reproduced")],
        )
        with triage.write(self.db):
            triage.save_account(self.db, scope, historical)
            self.db.execute("UPDATE accounts SET entry_id='legacy'")
            triage.save_account(self.db, scope, current)

        self.assertEqual(triage.publish(self.db, 1), {"published": 1, "pending_publications": 1})
        self.assertEqual(list(self.memory.publications), ["scenario-qa/defect-recent/1"])

    def test_monitored_run_keeps_its_publication_cap_across_commands(self):
        scope = triage.DEFAULT_SCOPE
        with triage.write(self.db):
            for index in range(triage.PUBLICATION_BATCH_SIZE + 1):
                triage.save_account(self.db, scope, dict(
                    case_id=f"defect-{index}", revision=1, title="Pending report",
                    evidence_ids=[f"source-{index}"],
                    states=[dict(scope="test build", status="open", summary="Failure reproduced")],
                ))

        def invoke(run_id, *args, exit_code=0):
            output, errors = io.StringIO(), io.StringIO()
            with patch.object(triage, "managed_run_id", return_value=run_id), patch.object(
                sys, "argv", ["triage.py", "--state", str(self.path), *args]
            ), redirect_stdout(output), redirect_stderr(errors):
                self.assertEqual(triage.main(), exit_code, errors.getvalue())
            return errors.getvalue() if exit_code else json.loads(output.getvalue())

        self.assertIn("requires a verified Agent Manager run", invoke(None, "monitored-sync", exit_code=1))
        self.memory.lose_receipt = True
        self.assertIn("lost the successful write response", invoke("integrated-run", "monitored-sync", exit_code=1))
        self.assertEqual(len(self.memory.publications), 1)
        resumed = invoke("integrated-run", "sync")
        self.assertEqual(resumed["published"], triage.PUBLICATION_BATCH_SIZE)
        self.assertEqual(resumed["monitored_batch"], {
            "run_id": "integrated-run", "selected": triage.PUBLICATION_BATCH_SIZE, "pending": 0,
        })
        self.assertIn("already monitors a different Memory scope", invoke(
            "integrated-run", "--scope", "fixture-scope", "monitored-sync", exit_code=1,
        ))

        self.memory.capture("new-observation", "A newly reported failure")
        decision = self.path.with_name("decision.json")
        decision.write_text(json.dumps(dict(
            action="new", observation_id="new-observation", title="New error",
            owner="investigator", next_action="Verify build", scope="test build",
            status="suspected", summary="New failure", observed_at="2026-11-27T10:00:00Z",
        )), encoding="utf-8")
        self.assertEqual(invoke("integrated-run", "decide", str(decision))["publication"]["published"], 0)
        self.assertEqual(invoke("integrated-run", "monitored-sync")["published"], 0)
        self.assertEqual(invoke("integrated-run", "publish", "--limit", "500")["published"], 0)
        self.assertEqual(len(self.memory.publications), triage.PUBLICATION_BATCH_SIZE)

        next_run = invoke("ordinary-run", "publish", "--limit", "1")
        self.assertEqual(next_run, {"published": 1, "pending_publications": 1})
        self.assertEqual(list(self.memory.publications)[-1], f"scenario-qa/defect-{triage.PUBLICATION_BATCH_SIZE}/1")


if __name__ == "__main__":
    unittest.main()
