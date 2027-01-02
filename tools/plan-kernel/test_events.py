"""Tests for events.py: one row of each history log's shapes becomes an Event; a row that does not fit is a Finding.

Run: python3 -m unittest discover -s tools/plan-kernel
"""
import hashlib
import json
from pathlib import Path
import tempfile
import unittest

import events
from plan_kernel import Ref

ROWS = {
    "milestone_dates": [
        {"at": "2026-11-13T17:40:17+00:00", "line": "O1", "milestone": "M2", "target": None, "undated": "dated once M1 is done"},
        {"at": "2026-11-20T09:00:00+00:00", "line": "O3", "target": "2026-12-20", "target_id": "T1", "undated": None},
        {"kind": "recovered", "line": "O7", "milestone": "M1", "at": "2026-12-04T05:55:54+00:00", "why": None,
         "who": "plan-O7", "source": "delegations/plan-O7/RETURN.md:8", "basis": "recovered", "recorded_at": "2026-12-04"},
    ],
    "goal_dates": [{"at": "2026-10-13", "goal": "monthly-income", "kind": "target", "by": "2026-11-30",
                    "amount_cents": 100000, "source": "drive:doc#purpose", "who": None, "why": None}],
    "forecasts": [{"id": "o1-milestone-20261112", "objective": "O1", "claim": "First replies sent", "by": "2026-11-17",
                   "range": "2026-11-17", "basis": "model gate", "made_at": "2026-11-12T21:32:00Z", "pass": 5}],
    "outcomes": [
        {"at": "2026-11-12T20:01:28Z", "kind": "return", "packet": "channel-hub-decisions-20261112T1401",
         "line": "channel-hub-decisions", "verdict": "shortfall", "note": "unmet"},
        {"at": "2026-11-20T10:00:00Z", "kind": "progress", "objective": "O2", "text": "facts in", "evidence": "LEDGER.md"},
    ],
    "worklog": [{"id": "work-2026-12-01-90b214", "at": "2026-12-01", "text": "Rechecked the packets.", "objectives": ["O1"],
                 "hours": None, "lane": "delivery", "actor": "research", "source": "runs/x/ACCEPTANCE.md", "kind": "work"}],
    "readings": [
        {"at": "2026-12-03T10:00:00Z", "ws": "NB1", "reading": "fast", "metric": "agent_h", "value": 2, "unit": "h",
         "per": "window", "run": "r1", "source": {"kind": "deliverable-records", "ref": "deliverable-records:nb1"}},
        {"at": "2026-12-03T10:00:00Z", "ws": "_supervision", "reading": "cheap", "metric": "tokens", "value": 9, "unit": "t",
         "source": "SUPERVISION.md"},
    ],
    "moves": [{"at": "2026-12-03T11:00:00Z", "ws": "NB1", "said": "measure", "did": "push", "by": "owner-1",
               "reason": "the measure is current"}],
}


class Read(unittest.TestCase):
    def write(self, log, rows, extra=()):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        path = Path(temp.name) / "topics" / "niche-book-production" / "model" / f"{log}.jsonl"
        path.parent.mkdir(parents=True)
        path.write_text("".join(json.dumps(r) + "\n" for r in rows) + "".join(extra), encoding="utf-8")
        return path

    def test_each_log_kind_becomes_events_with_typed_subjects(self):
        subjects = {log: [str(e.subject) if e.subject else None for e in events.read(log, self.write(log, rows))]
                    for log, rows in ROWS.items()}
        self.assertEqual(subjects, {
            "milestone_dates": ["step:O1:M2", "line:O3", "step:O7:M1"],
            "goal_dates": ["goal:monthly-income"],
            "forecasts": ["line:O1"],
            "outcomes": [None, "line:O2"],   # a packet's own line name is not a plan line
            "worklog": ["line:O1"],
            "readings": ["work:niche-book-production:NB1", "topic:niche-book-production"],
            "moves": ["work:niche-book-production:NB1"],
        })
        self.assertEqual(set(events.LOGS), set(ROWS))

    def test_an_event_keeps_the_rest_of_the_row_untouched_and_names_its_kind_time_and_source(self):
        (event,) = events.read("forecasts", self.write("forecasts", ROWS["forecasts"]))
        self.assertEqual((event.at, event.kind, event.source), ("2026-11-12T21:32:00Z", "forecast",
                                                                "FORECASTS.jsonl#o1-milestone-20261112"))
        self.assertEqual(event.subject, Ref("line", ("O1",)))
        self.assertEqual(event.value, {k: v for k, v in ROWS["forecasts"][0].items() if k != "made_at"})
        early = {**ROWS["forecasts"][0], "id": None}
        self.assertEqual(next(events.read("forecasts", self.write("forecasts", [early]))).source, "FORECASTS.jsonl")
        kinds = [e.kind for e in events.read("milestone_dates", self.write("milestone_dates", ROWS["milestone_dates"]))]
        self.assertEqual(kinds, ["wanted-date", "wanted-date", "recovered"])
        reading = next(events.read("readings", self.write("readings", ROWS["readings"])))
        self.assertEqual((reading.kind, json.loads(reading.source)["kind"]), ("reading:fast", "deliverable-records"))

    def test_a_row_that_does_not_fit_is_a_finding_never_dropped_and_the_file_is_never_written(self):
        path = self.write("worklog", [{"id": "w1", "at": "yesterday", "kind": "work", "text": "x"},
                                      {"id": "w2", "kind": "work", "text": "x"}, ROWS["worklog"][0]],
                          extra=["{not json\n", "\n"])
        before = hashlib.sha256(path.read_bytes()).hexdigest()
        items = list(events.read("worklog", path))
        self.assertEqual([type(i).__name__ for i in items], ["Finding", "Finding", "Event", "Finding"])
        self.assertEqual(items[2].line, 3)  # an event names its line too
        self.assertEqual([(i.line, i.problems) for i in items if isinstance(i, events.Finding)],
                         [(1, ("at 'yesterday' is not an ISO date or time",)), (2, ("missing at",)),
                          (4, ("not JSON (Expecting property name enclosed in double quotes)",))])
        self.assertEqual(hashlib.sha256(path.read_bytes()).hexdigest(), before)

    def test_validate(self):
        self.assertEqual(events.validate("moves", ROWS["moves"][0]), [])
        self.assertEqual(events.validate("moves", {"at": "2026-12-03", "ws": "NB1"}), ["missing said", "missing did"])
        self.assertEqual(events.validate("goal_dates", []), ["a row is a JSON object"])
        with self.assertRaises(ValueError):
            events.validate("diary", {})
        with self.assertRaises(ValueError):
            list(events.read("diary", "/nonexistent"))


if __name__ == "__main__":
    unittest.main()
