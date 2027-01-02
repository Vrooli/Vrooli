import io
import json
import unittest
from contextlib import redirect_stdout
from pathlib import Path

from journey_evidence import collect


class JourneyEvidenceTest(unittest.TestCase):
    def collect(self, events):
        raw = io.StringIO()
        with redirect_stdout(io.StringIO()):
            return collect((json.dumps(event) + "\n" for event in events), raw, {
                "required": ["TestCheckout"],
                "subprocessEntrypoints": ["TestChildServer"],
                "separateEnvironments": ["TestDedicatedWorker"],
            })

    def test_recognizes_only_declared_skips(self):
        success = [{"Action": "pass", "Test": "TestCheckout"}, {"Action": "pass"}]
        for test in ("TestChildServer", "TestDedicatedWorker", "TestOther", "TestCheckout/device"):
            with self.subTest(test=test):
                report = self.collect([{"Test": test, "Action": "skip"}, *success])
                self.assertEqual(report["complete"], test in ("TestChildServer", "TestDedicatedWorker"))

    def test_cannot_pass_missing_failed_or_incomplete_inputs(self):
        good = {"Action": "pass", "Test": "TestCheckout"}
        done = {"Action": "pass"}
        for events in ([done], [good], [good, {"Action": "fail"}],
                       [good, {"Action": "run", "Test": "TestAborted"}, done],
                       [good, {"Action": "fail", "Test": "TestOther"}, done]):
            with self.subTest(events=events):
                self.assertFalse(self.collect(events)["complete"])

    def test_contract_names_real_journeys(self):
        scripts = Path(__file__).resolve().parent
        suite = json.loads((scripts / "qualify-journeys.sh").read_text().split("<<'JSON'\n")[1].split("\nJSON")[0])
        rules = suite["journeytest"]
        sources = "\n".join(f.read_text() for f in (scripts.parent / "api/journeytest").glob("*_test.go"))
        managed = rules["managedRestartRequiredForHostClaims"]
        self.assertNotIn(managed, rules["required"])
        self.assertIn("TestAC3_IsolatedGatewayProcessRestartRecoversPendingReceiptThroughFundedDoor", rules["required"])
        for test in [managed] + rules["required"] + rules["subprocessEntrypoints"] + rules["separateEnvironments"]:
            self.assertIn("func " + test + "(", sources)


if __name__ == "__main__":
    unittest.main()
