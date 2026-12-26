#!/usr/bin/env python3
"""Unit tests for the reusable per-job improve mechanism. Run:
python3 -m unittest discover -s scenarios/audio-tools/scripts -p 'test_audio_tools_improve.py'
"""
from __future__ import annotations

import hashlib
import json
import sqlite3
import tempfile
import unittest
from pathlib import Path

import audio_tools_improve as improve


class CriticTests(unittest.TestCase):
    def test_clean_transcript_accepts_case_punctuation_and_line_wrap(self):
        result = improve.critique(
            "The quick brown fox jumps over the lazy dog.",
            " the quick brown fox jumps over the lazy\n dog.\n",
        )
        self.assertTrue(result["ready_to_send"])
        self.assertEqual(result["critical_defects"], 0)
        self.assertEqual(result["zero_edit_rate"], 1.0)

    def test_normalized_match_does_not_certify_finished_writing(self):
        for reference, draft in [
            ("Don't stop.", "Don't. Stop."), ("Pay $150.", "Pay 150."),
            ("No, more tests.", "No more tests."), ("Let's eat, Grandma.", "Let's eat Grandma."),
            ("Run getID().", "Run getid()."), ("Pay 10%.", "Pay 10."),
        ]:
            with self.subTest(draft=draft):
                result = improve.critique(reference, draft)
                self.assertEqual(result["wer"], 0)
                self.assertFalse(result["ready_to_send"])
                self.assertTrue(result["requires_review"])
                self.assertIsNone(improve.craft_score(reference, draft)["score"])
                self.assertTrue(improve.critique(reference, reference)["ready_to_send"])

    def test_no_target_is_separate_from_writing(self):
        for draft in ("", "background", "..."):
            result = improve.critique("", draft)
            self.assertIsNone(result["wer"])
            self.assertIsNone(result["zero_edit_rate"])
            self.assertFalse(result["ready_to_send"])
            self.assertEqual(result["false_insertion"], bool(draft))
            self.assertIsNone(improve.craft_score("", draft)["score"])

    def test_protected_term_and_tail_drop_are_critical(self):
        term = improve.critique("Vrooli runs Kubernetes.", "Rulee runs Kubernetes.")
        self.assertFalse(term["ready_to_send"])
        self.assertIn("protected_term_changed", [d["code"] for d in term["defects"]])
        tail = improve.critique("Enable gRPC streaming and check latency.", "Enable gRPC streaming.")
        self.assertIn("tail_truncated", [d["code"] for d in tail["defects"]])
        empty = improve.critique("Priya sent the invoice.", "")
        self.assertIn("empty_transcript", [d["code"] for d in empty["defects"]])

    def test_planted_fixture_detection_rate_and_negative_controls(self):
        fixture = {
            "lexicon": ["Vrooli", "Kubernetes", "gRPC", "Qdrant"],
            "cases": [
                {"id": "p1", "kind": "planted", "expected_defect": "protected_term_changed",
                 "reference": "Vrooli runs Kubernetes.", "hypothesis": "Rulee runs Kubernetes."},
                {"id": "p2", "kind": "planted", "expected_defect": "protected_term_changed",
                 "reference": "Send it to Qdrant.", "hypothesis": "Send it to grant."},
                {"id": "p3", "kind": "planted", "expected_defect": "tail_truncated",
                 "reference": "Enable gRPC streaming and check latency.", "hypothesis": "Enable gRPC streaming."},
                {"id": "p4", "kind": "planted", "expected_defect": "empty_transcript",
                 "reference": "Priya sent the invoice.", "hypothesis": ""},
                {"id": "c1", "kind": "clean", "reference": "The fox jumps.", "hypothesis": "the fox jumps.\n"},
            ],
        }
        with tempfile.TemporaryDirectory() as d:
            path = Path(d) / "fixtures.json"
            path.write_text(json.dumps(fixture))
            out = Path(d) / "calibration.json"
            code = improve.main(["calibrate", "--fixtures", str(path), "--out", str(out)])
            self.assertEqual(code, 0)
            result = json.loads(out.read_text())
        self.assertTrue(result["passed"])
        self.assertEqual((result["seeded"], result["seeded_found"]), (4, 4))
        self.assertEqual(result["false_positives"], 0)


class MaterializeTests(unittest.TestCase):
    def test_dictionary_and_cleanup_only_change_format_or_known_terms(self):
        dictionary = {"Rulee": "Vrooli", "Whisper Flow": "WhisperFlow"}
        text = " Rulee runs Whisper Flow on version 2.\n4.1.\n"
        out = improve.apply_transform(text, ["cleanup", "dictionary"], dictionary)
        self.assertEqual(out, "Vrooli runs WhisperFlow on version 2.4.1.")
        cut = improve.apply_transform("first line\nbudget.", ["first_line_only"], {})
        self.assertEqual(cut, "first line")


class ClimbTests(unittest.TestCase):
    def make_store(self, root: Path, hypothesis: str) -> Path:
        db = root / "evidence.db"
        con = sqlite3.connect(db)
        con.executescript("""
          CREATE TABLE evidence_cases (id TEXT PRIMARY KEY, job TEXT, case_key TEXT, source_ref TEXT,
            frozen INTEGER, created_at TEXT);
          CREATE TABLE evidence_takes (id TEXT PRIMARY KEY, case_id TEXT, job TEXT, route_id TEXT,
            platform TEXT, condition TEXT, fingerprint TEXT, producer_ref TEXT, latency_ms REAL,
            audio_path TEXT, metadata_json TEXT, created_at TEXT);
          CREATE TABLE evidence_readings (id TEXT PRIMARY KEY, take_id TEXT, sensor_id TEXT, metric TEXT,
            value REAL, passed INTEGER, kind TEXT, detail_json TEXT, observed_at TEXT);
        """)
        con.execute("INSERT INTO evidence_cases VALUES ('c1','dictate','case-1','raw',1,'2026-12-21T00:00:00Z')")
        con.execute("INSERT INTO evidence_takes VALUES ('t1','c1','dictate','cand','linux/amd64','gpu','', 'p', 100, '', ?, '')",
                    (json.dumps({"hypothesis_text": hypothesis}),))
        ref = "Vrooli runs Kubernetes."
        c = improve.critique(ref, hypothesis, lexicon={"Vrooli", "Kubernetes"})
        con.execute("INSERT INTO evidence_readings VALUES ('r1','t1','dictate_accuracy','wer',?,?, 'quality','{}','')",
                    (c["wer"], 1 if c["wer"] <= 0.1 else 0))
        con.execute("INSERT INTO evidence_readings VALUES ('r2','t1','dictate_accuracy','zero_edit_rate',?,?, 'quality','{}','')",
                    (c["zero_edit_rate"], 1 if c["zero_edit_rate"] >= 0.9 else 0))
        con.execute("INSERT INTO evidence_readings VALUES ('r3','t1','defect_floor','clipping_ratio',0,1,'defect_floor','{}','')")
        con.commit()
        con.close()
        return db

    def fixture(self, root: Path, hypothesis: str):
        cases = {"cases": [{"case_key": "case-1", "reference": "Vrooli runs Kubernetes.",
                            "audio_path": "unused.wav"}]}
        tier = {"id": "tier-1", "tier": 1, "items": [{"id": "whisperflow-dictation"}]}
        cases_path = root / "cases.json"
        tier_path = root / "tier.json"
        cases_path.write_text(json.dumps(cases))
        tier_path.write_text(json.dumps(tier))
        db = self.make_store(root, hypothesis)
        lock_path = root / "lock.json"
        lock_path.write_text(json.dumps({"files": [
            {"path": str(cases_path), "sha256": improve.sha256_file(cases_path)},
            {"path": str(tier_path), "sha256": improve.sha256_file(tier_path)},
        ]}))
        return db, cases_path, tier_path, lock_path

    def test_locked_evidence_keeps_clean_control_and_rejects_bad_one(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            db, cases, tier, lock = self.fixture(root, "Vrooli runs Kubernetes.")
            out = root / "good"
            code = improve.main(["climb", "--db", str(db), "--version", "dict@v2", "--route", "cand",
                                 "--tier", str(tier), "--frozen-cases", str(cases), "--lock", str(lock),
                                 "--out-dir", str(out), "--min-comparisons", "1"])
            self.assertEqual(code, 0)
            self.assertEqual(improve.read_json(out / "decision.json")["decision"], "keep")
            result = improve.read_json(out / "result.json")
            self.assertEqual(result["acceptance_rate"], 1)
            self.assertFalse(result["promoted"])
            self.assertNotIn("win_rate", result)
            self.assertNotIn("reference", result["cases"][0])
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            db, cases, tier, lock = self.fixture(root, "Rulee runs Kubernetes.")
            out = root / "bad"
            code = improve.main(["climb", "--db", str(db), "--version", "bad@v3", "--route", "cand",
                                 "--tier", str(tier), "--frozen-cases", str(cases), "--lock", str(lock),
                                 "--out-dir", str(out), "--min-comparisons", "1"])
            self.assertEqual(code, 2)
            result = json.loads((out / "decision.json").read_text())
            self.assertEqual(result["decision"], "reject")
            self.assertGreater(result["critical_defects"], 0)

    def test_missing_or_repeated_take_cannot_win(self):
        for duplicate in (True, False):
            with self.subTest(duplicate=duplicate), tempfile.TemporaryDirectory() as d:
                root = Path(d)
                db, cases, tier, lock = self.fixture(root, "Vrooli runs Kubernetes.")
                if duplicate:
                    with sqlite3.connect(db) as con:
                        con.execute("INSERT INTO evidence_takes SELECT 't2',case_id,job,route_id,platform,condition,fingerprint,producer_ref,latency_ms,audio_path,metadata_json,created_at FROM evidence_takes")
                        con.execute("INSERT INTO evidence_readings SELECT id||'x','t2',sensor_id,metric,value,passed,kind,detail_json,observed_at FROM evidence_readings")
                else:
                    doc = improve.read_json(cases)
                    doc["cases"].append({"case_key": "missing", "reference": "missing"})
                    improve.write_json(cases, doc)
                    pins = improve.read_json(lock)
                    pins["files"][0]["sha256"] = improve.sha256_file(cases)
                    improve.write_json(lock, pins)
                with self.assertRaisesRegex(SystemExit, "cohort"):
                    improve.main(["climb", "--db", str(db), "--version", "v1", "--route", "cand",
                                  "--tier", str(tier), "--frozen-cases", str(cases), "--lock", str(lock),
                                  "--out-dir", str(root / "out"), "--min-comparisons", "1"])

    def test_tampered_lock_refuses_to_judge(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            db, cases, tier, lock = self.fixture(root, "Vrooli runs Kubernetes.")
            cases.write_text(cases.read_text() + " ")
            with self.assertRaises(SystemExit) as err:
                improve.main(["climb", "--db", str(db), "--version", "dict@v2", "--route", "cand",
                              "--tier", str(tier), "--frozen-cases", str(cases), "--lock", str(lock),
                              "--out-dir", str(root / "out"), "--min-comparisons", "1"])
            self.assertIn("lock mismatch", str(err.exception))


if __name__ == "__main__":
    unittest.main()
