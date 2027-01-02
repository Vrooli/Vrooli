"""Tests for scorecard.py. Run: python3 -I -m unittest test_scorecard.py."""

from __future__ import annotations

import hashlib
import io
import json
import sys
import subprocess
import tempfile
import unittest
from contextlib import redirect_stdout
from pathlib import Path

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))
import scorecard as sc  # noqa: E402


class ScorecardTests(unittest.TestCase):
    def setUp(self):
        self.baseline = sc.read_json(sc.DEFAULT_BASELINE, "baseline")
        self.rows = sc.validate_baseline(self.baseline)

    def run_main(self, *args):
        out = io.StringIO()
        with redirect_stdout(out):
            code = sc.main(list(args))
        return code, out.getvalue()

    def make_repo(self, files):
        tmp = tempfile.TemporaryDirectory()
        repo = Path(tmp.name)
        subprocess.run(["git", "init", "-q", str(repo)], check=True)
        subprocess.run(["git", "-C", str(repo), "config", "user.email", "test@example.com"], check=True)
        subprocess.run(["git", "-C", str(repo), "config", "user.name", "Scorecard Test"], check=True)
        for path, content in files.items():
            target = repo / path
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_text(content, encoding="utf-8")
        subprocess.run(["git", "-C", str(repo), "add", "-A"], check=True)
        subprocess.run(["git", "-C", str(repo), "commit", "-qm", "before"], check=True)
        before = subprocess.check_output(["git", "-C", str(repo), "rev-parse", "HEAD"], text=True).strip()
        return tmp, repo, before

    @staticmethod
    def commit(repo):
        subprocess.run(["git", "-C", str(repo), "add", "-A"], check=True)
        subprocess.run(["git", "-C", str(repo), "commit", "-qm", "after"], check=True)
        return subprocess.check_output(["git", "-C", str(repo), "rev-parse", "HEAD"], text=True).strip()

    @staticmethod
    def path_set(*groups):
        return {"schema": "vrooli.sw23.git-path-set/1", "boundaries": [
            {"name": name, "paths": list(paths)} for name, paths in groups]}

    def test_git_diff_derives_added_deleted_and_modified_counts(self):
        tmp, repo, before = self.make_repo({"a.txt": "keep\nold\n", "gone.txt": "remove\n"})
        self.addCleanup(tmp.cleanup)
        (repo / "a.txt").write_text("keep\nnew\nextra\n", encoding="utf-8")
        (repo / "gone.txt").unlink()
        (repo / "new.txt").write_text("born\n", encoding="utf-8")
        after = self.commit(repo)
        receipt = sc.git_changes(repo, before, after, self.path_set(("one", ["a.txt", "gone.txt", "new.txt"])))
        self.assertEqual(receipt["before_revision"], before)
        self.assertEqual(receipt["after_revision"], after)
        self.assertEqual(receipt["project_totals"], {"added": 3, "deleted": 2, "moved": 0, "net_reduction": -1})

    def test_git_diff_cli_composes_verified_receipt_into_shared_report(self):
        tmp, repo, before = self.make_repo({"src/a.txt": "old\n"})
        self.addCleanup(tmp.cleanup)
        (repo / "src/a.txt").write_text("new\nextra\n", encoding="utf-8")
        after = self.commit(repo)
        paths_file = repo / "paths.json"
        paths_file.write_text(json.dumps(self.path_set(("desk", ["src/a.txt"]))), encoding="utf-8")
        code, rendered = self.run_main("--git-diff", before, after, "--git-repo", str(repo),
                                       "--git-paths", str(paths_file))
        report = json.loads(rendered)
        self.assertEqual(code, 0)
        self.assertEqual(len(report["rows"]), 8)
        self.assertEqual(report["line_accounting"]["revision_source"], "git")
        self.assertEqual(report["line_accounting"]["project_totals"],
                         {"added": 2, "deleted": 1, "moved": 0, "net_reduction": -1})

    def test_git_detected_rename_reports_shared_lines_moved_across_boundaries(self):
        tmp, repo, before = self.make_repo({"old.txt": "one\ntwo\nthree\n"})
        self.addCleanup(tmp.cleanup)
        (repo / "old.txt").unlink()
        (repo / "new.txt").write_text("one\ntwo\nthree\nfour\n", encoding="utf-8")
        after = self.commit(repo)
        receipt = sc.git_changes(repo, before, after, self.path_set(("from", ["old.txt"]), ("to", ["new.txt"])))
        self.assertEqual(receipt["project_totals"], {"added": 1, "deleted": 0, "moved": 3, "net_reduction": -1})
        self.assertEqual([(row["from_boundary"], row["to_boundary"], row["lines"])
                          for row in receipt["moves"]], [("from", "to", 3)])
        self.assertEqual([row["moved"] for row in receipt["boundaries"]], [3, 3])

    def test_git_diff_rejects_binary_and_out_of_scope_changes(self):
        tmp, repo, before = self.make_repo({"in.txt": "base\n"})
        self.addCleanup(tmp.cleanup)
        (repo / "in.txt").write_bytes(b"\0\x01")
        after = self.commit(repo)
        with self.assertRaisesRegex(sc.InputError, "binary"):
            sc.git_changes(repo, before, after, self.path_set(("one", ["in.txt"])))
        (repo / "in.txt").write_text("base\n", encoding="utf-8")
        (repo / "outside.txt").write_text("out\n", encoding="utf-8")
        after = self.commit(repo)
        with self.assertRaisesRegex(sc.InputError, "outside declared path set"):
            sc.git_changes(repo, before, after, self.path_set(("one", ["in.txt"])))

    def test_versioned_fixture_copies_all_eight_mission_rows_and_hash(self):
        self.assertEqual(len(self.rows), 8)
        self.assertEqual(self.rows[0]["dimension"], "Team autonomy and output")
        self.assertEqual(self.rows[-1]["dimension"], "Debt and complexity")
        # The original work directory is archived. Keep the exact hashed mission with its portable baseline.
        source = sc.DEFAULT_BASELINE.with_suffix(".md")
        self.assertEqual(hashlib.sha256(source.read_bytes()).hexdigest(), self.baseline["source"]["sha256"])
        lines = source.read_text(encoding="utf-8").splitlines()
        start = lines.index("| Dimension | Today | Target |")
        source_rows = {}
        for line in lines[start + 1:]:
            if not line.startswith("|"):
                break
            cells = [cell.strip() for cell in line.strip().strip("|").split("|")]
            if len(cells) == 3 and not cells[0].startswith("---"):
                source_rows[cells[0]] = (cells[1], cells[2])
        self.assertEqual(len(source_rows), 8)
        for row in self.rows:
            self.assertEqual(source_rows[row["dimension"]], (row["historical_value"], row["target"]))

    def test_historical_reproduction_never_fills_current_values(self):
        code, rendered = self.run_main()
        report = json.loads(rendered)
        self.assertEqual(code, 0)
        self.assertEqual(report["status"], "partial")
        self.assertEqual(report["baseline"]["date"], "2026-11-09")
        self.assertEqual(len(report["rows"]), 8)
        self.assertTrue(all(row["baseline"]["status"] == "historical" for row in report["rows"]))
        self.assertTrue(all(row["current"]["status"] == "unknown" and row["current"]["value"] is None
                            for row in report["rows"]))
        self.assertEqual(report["line_accounting"]["status"], "unknown")

    def test_caller_supplied_observations_are_sourced_and_missing_rows_stay_unknown(self):
        observations = {
            "schema": sc.CURRENT_SCHEMA,
            "observed_at": "2026-12-02T10:00:00Z",
            "rows": [{"id": self.rows[0]["id"], "value": "7/7", "as_of": "2026-12-02",
                      "source": "evidence/current-scorecard.json"}]
        }
        report = sc.make_report(self.baseline, observations, None)
        self.assertEqual(report["rows"][0]["current"]["status"], "measured")
        self.assertEqual(report["rows"][0]["current"]["source"], "evidence/current-scorecard.json")
        self.assertEqual(report["rows"][1]["current"]["status"], "unknown")
        self.assertEqual(report["status"], "partial")

    def test_full_sourced_rows_and_measured_line_receipt_complete_report_coverage(self):
        observations = {
            "schema": sc.CURRENT_SCHEMA,
            "observed_at": "2026-12-02T10:00:00Z",
            "rows": [{"id": row["id"], "value": "fixture reading", "as_of": "2026-12-02",
                      "source": f"evidence/{row['id']}.json"} for row in self.rows]
        }
        changes = {
            "schema": sc.CHANGES_SCHEMA, "evidence_kind": "measured",
            "evidence_note": "Test-only caller receipt; not Vrooli measurement.",
            "before_revision": "before", "after_revision": "after",
            "boundaries": [{"name": "test-boundary", "paths": [
                {"path": "src/a.go", "added": 0, "deleted": 1},
                {"path": "src/b.go", "added": 0, "deleted": 0}
            ]}],
            "moves": [{"from_path": "src/a.go", "to_path": "src/b.go", "lines": 1,
                       "evidence": "test-only"}]
        }
        report = sc.make_report(self.baseline, observations, changes)
        self.assertEqual(report["current_status"], "measured")
        self.assertEqual(report["line_accounting"]["status"], "measured")
        self.assertEqual(report["status"], "measured")

    def test_line_accounting_keeps_moves_separate_from_add_delete_reduction(self):
        data = {
            "schema": sc.CHANGES_SCHEMA,
            "evidence_kind": "synthetic",
            "evidence_note": "Synthetic contract fixture only; no Vrooli changes were measured.",
            "before_revision": "before-sha",
            "after_revision": "after-sha",
            "boundaries": [
                {"name": "prompt-manager", "paths": [
                    {"path": "scenarios/prompt-manager/heartbeat/a.go", "added": 3, "deleted": 8},
                    {"path": "scenarios/prompt-manager/heartbeat/b.go", "added": 1, "deleted": 0}
                ]},
                {"name": "agent-manager", "paths": [
                    {"path": "scenarios/agent-manager/api/c.go", "added": 5, "deleted": 0}
                ]}
            ],
            "moves": [{"from_path": "scenarios/prompt-manager/heartbeat/a.go",
                       "to_path": "scenarios/agent-manager/api/c.go", "lines": 4,
                       "evidence": "reviewed-pairing.json#/moves/0"}]
        }
        result = sc.account_changes(data)
        self.assertEqual(result["status"], "synthetic")
        self.assertEqual(result["project_totals"], {"added": 9, "deleted": 8, "moved": 4, "net_reduction": -1})
        source, target = result["boundaries"]
        self.assertEqual((source["added"], source["deleted"], source["moved"], source["net_reduction"]), (4, 8, 4, 4))
        self.assertEqual((target["added"], target["deleted"], target["moved"], target["net_reduction"]), (5, 0, 4, -5))
        self.assertEqual(source["paths"][0]["moved_out"], 4)
        self.assertEqual(target["paths"][0]["moved_in"], 4)
        self.assertEqual(result["moves"][0]["classification"], "caller_asserted")
        self.assertIn("never count as reduction", result["semantics"]["net_reduction"])

    def test_invalid_or_unproven_move_inputs_are_rejected(self):
        template = {"schema": sc.CHANGES_SCHEMA, "before_revision": "b", "after_revision": "a",
                    "evidence_kind": "measured", "evidence_note": "test fixture",
                    "boundaries": [{"name": "one", "paths": [
                        {"path": "src/a.go", "added": 0, "deleted": 0},
                        {"path": "src/b.go", "added": 0, "deleted": 0}
                    ]}], "moves": []}
        for change, message in (
            ({"from_path": "src/a.go", "to_path": "src/outside.go", "lines": 1, "evidence": "e"}, "endpoints"),
            ({"from_path": "src/a.go", "to_path": "src/b.go", "lines": 1}, "evidence"),
            ({"from_path": "src/a.go", "to_path": "src/b.go", "lines": -1, "evidence": "e"}, "nonnegative"),
        ):
            data = {**template, "moves": [change]}
            with self.subTest(message=message), self.assertRaisesRegex(sc.InputError, message):
                sc.account_changes(data)

        bad_path = {**template, "boundaries": [{"name": "one", "paths": [
            {"path": "../secret", "added": 0, "deleted": 0}
        ]}]}
        with self.assertRaisesRegex(sc.InputError, "unsafe"):
            sc.account_changes(bad_path)

    def test_out_file_is_repeatable_json(self):
        with tempfile.TemporaryDirectory() as tmp:
            outpath = Path(tmp) / "report.json"
            code, stdout = self.run_main("--out", str(outpath))
            self.assertEqual(code, 0)
            self.assertEqual(stdout, "")
            report = json.loads(outpath.read_text())
            self.assertEqual(report["schema"], sc.OUTPUT_SCHEMA)
            self.assertEqual(len(report["rows"]), 8)

    def test_synthetic_example_is_labeled_and_keeps_per_path_move_directions(self):
        example = Path(__file__).resolve().parent / "testdata" / "sw23-line-accounting-example-v1.json"
        data = sc.read_json(example, "changes")
        report = sc.make_report(self.baseline, None, data)
        accounting = report["line_accounting"]
        self.assertEqual(accounting["status"], "synthetic")
        self.assertIn("not a measurement", accounting["evidence_note"])
        self.assertEqual(accounting["project_totals"]["moved"], 4)
        self.assertEqual(accounting["boundaries"][0]["paths"][0]["moved_out"], 4)
        self.assertEqual(accounting["boundaries"][1]["paths"][0]["moved_in"], 4)


if __name__ == "__main__":
    unittest.main()
