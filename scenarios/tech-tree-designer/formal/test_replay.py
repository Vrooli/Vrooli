"""Exercise the snapshot adapter on signed, empty and falsified comparisons."""
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent


def snapshot(mandatory):
    item = dict(id="required", name="Maintenance", market="", pool="", tam=0, paid=None,
                weeks=2, cost=55, win=0, margin=100, reach=100, pressure=0,
                providers=[], deps=[], note="")
    score = -5500 if mandatory else 0
    settings = dict(goal="net", budget=55, horizon=13, delay=0, intensity=95, curve=2, first="",
                    require=item["id"] if mandatory else "", ignore=False)
    return dict(schema="atlas.path/1", settings=settings, items=[item], lost=[],
                path=[item["id"]] if mandatory else [], score=score, cost=55 if mandatory else 0,
                series=[score] * 14)


class ExportChecks(unittest.TestCase):
    def test_agent_reader_rejects_partial_or_mixed_pages(self):
        def run(pages, settings="{}"):
            return subprocess.run(["node", str(HERE / "compare.mjs"), "--settings", settings],
                                  text=True, capture_output=True, input=json.dumps(pages), timeout=30)

        folder = HERE.parent / "api/internal/atlas"
        records = [dict(kind="tile", id=row["id"], data=row) for row in json.loads((folder / "learning.json").read_text())]
        records.extend(json.loads((folder / "portfolio.json").read_text()))
        docs = [dict(kind=d["kind"], id=d["id"], json=json.dumps(d["data"])) for d in records]
        world = dict(id="example", name="Learning systems", revision=1, document_count=len(docs))
        first, last = (dict(world=world, documents=chunk) for chunk in (docs[:100], docs[100:]))
        self.assertIn("Incomplete world", run(first).stderr)
        self.assertIn("Overlapping", run([first, first]).stderr)
        self.assertIn("same revision", run([first, dict(last, world=dict(world, revision=2))]).stderr)
        self.assertIn("Infeasible", run([first, last], '{"require":"instructor-desk","budget":44999}').stderr)
        self.assertEqual(json.loads(run([first, last]).stdout)["score"], 30544789)
        self.assertEqual(json.loads(run([first, last], '{"ignore":true}').stdout)["score"], 23713419)

    def verify(self, data):
        with tempfile.TemporaryDirectory() as folder:
            source = Path(folder) / "comparison.json"
            source.write_text(json.dumps(data))
            return subprocess.run([sys.executable, str(HERE / "verify.py"), "--snapshot", str(source)],
                                  text=True, capture_output=True, timeout=200)

    def test_forced_loss_and_free_hold(self):
        for required in (False, True):
            with self.subTest(required=required):
                example = snapshot(required)
                result = self.verify(example)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(json.loads(result.stdout)["bound"]["optimumCents"], example["score"])

    def test_changed_score_and_trace_rejected_before_lean(self):
        for field in ("score", "series"):
            with self.subTest(field=field):
                example = snapshot(True)
                if field == "series":
                    example[field][5] += 1
                else:
                    example[field] += 1
                result = self.verify(example)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn(field + " disagrees", result.stderr)
                self.assertEqual(result.stdout, "")


if __name__ == "__main__":
    unittest.main()
