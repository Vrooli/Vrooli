import json
import runpy
import unittest
from collections import Counter
from pathlib import Path

plan = runpy.run_path(str(Path(__file__).with_name("showcase-batch.py")))["plan"]


SCENARIO = Path(__file__).resolve().parents[1]
REPO = SCENARIO.parents[1]


class BatchTests(unittest.TestCase):
    def test_pins_local_examples(self):
        row = {"message": "Draft", "situation": "email"}
        self.assertEqual(plan([row], {"email"}),
                         [dict(row, localOnly=True, showcase=True, count=2)])

    def test_repository_packets_supply_current_sources_for_both_drafts(self):
        for name in ("reader-decisions", "field-observations"):
            rows = json.loads((SCENARIO / "evals/showcase" / f"{name}.json").read_text())
            requests = plan(rows, {"email", "general", "social-post"})
            if name == "reader-decisions":
                formats = Counter(row["situation"] for row in requests)
                for situation in ("email", "general", "social-post"):
                    self.assertGreaterEqual(formats[situation], 2)
            self.assertEqual(len({r["message"] for r in requests}), len(rows))
            for row, request in zip(rows, requests, strict=True):
                self.assertEqual(request, dict(row, localOnly=True, showcase=True, count=2))
                for line in request["context"].splitlines():
                    path, excerpt = line.split("] ", 1)
                    self.assertTrue(path.startswith("["))
                    source = (REPO / path[1:]).resolve()
                    self.assertTrue(source.is_relative_to(REPO))
                    self.assertTrue(excerpt.strip())
                    self.assertIn(excerpt, " ".join(source.read_text().split()), source)

    def test_rejects_invalid_batch_or_overrides_before_submission(self):
        row = {"message": "Draft", "situation": "email"}
        for bad in [[], [row, dict(row, situation="unknown")],
                    [dict(row, localOnly=False)], [dict(row, showcase=False)],
                    [dict(row, context=" ")], [dict(row, context={"url": "remote"})],
                    [dict(row, message=" ")], [dict(row, research=True)]]:
            with self.assertRaises(ValueError):
                plan(bad, {"email"})
