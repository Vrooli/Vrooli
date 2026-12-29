import runpy
import unittest
from pathlib import Path

plan = runpy.run_path(str(Path(__file__).with_name("showcase-batch.py")))["plan"]


class BatchTests(unittest.TestCase):
    def test_pins_local_examples(self):
        row = {"message": "Draft", "situation": "email"}
        self.assertEqual(plan([row], {"email"}),
                         [dict(row, localOnly=True, showcase=True, count=2)])

    def test_rejects_invalid_batch_or_overrides_before_submission(self):
        row = {"message": "Draft", "situation": "email"}
        for bad in [[], [row, dict(row, situation="unknown")],
                    [dict(row, localOnly=False)], [dict(row, showcase=False)],
                    [dict(row, message=" ")], [dict(row, research=True)]]:
            with self.assertRaises(ValueError):
                plan(bad, {"email"})
