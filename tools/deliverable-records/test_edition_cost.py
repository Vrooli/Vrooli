import base64
from hashlib import sha256
import json
import os
from pathlib import Path
import stat
import subprocess
import sys
import tempfile
import unittest

from edition_cost import RESULT_SCHEMA

TOOL = Path(__file__).with_name("deliverable_records.py")
MAKER = "77777777-7777-4777-8777-777777777777"
REVIEWER = "88888888-8888-4888-8888-888888888888"


class EditionCostTest(unittest.TestCase):
    def setUp(self):
        self.fixture = tempfile.TemporaryDirectory()
        self.addCleanup(self.fixture.cleanup)
        self.owner = Path(self.fixture.name)
        self.reads = self.owner / "reads"
        self.rows = self.owner / "owner.json"
        self.env = dict(os.environ, PATH=f"{self.owner}:{os.environ['PATH']}",
                        FIXTURE_ROWS=str(self.rows), FIXTURE_READS=str(self.reads))
        cli = self.owner / "agent-manager"
        cli.write_text(f"#!{sys.executable}\n" + """
import json,os,sys
assert sys.argv[1] == 'run' and sys.argv[4:] == ['--json']
action, identifier = sys.argv[2:4]
changed_path = os.environ.get('FIXTURE_CHANGED_ARTIFACT')
if action == 'accounting' and changed_path:
    with open(changed_path, 'wb') as artifact:
        artifact.write(b'updated while accounting was read')
assert action in ('get','accounting')
with open(os.environ['FIXTURE_READS'], 'a') as log:
    log.write(action + '\\n')
print(json.dumps(json.load(open(os.environ['FIXTURE_ROWS']))[action][identifier]))
""")
        cli.chmod(0o700)

    def command(self, operation, payload=None):
        args = ([operation, "--owner", str(self.owner), "--record", "-"]
                if payload is not None else ["scan", "--root", str(self.owner)])
        return subprocess.run([sys.executable, str(TOOL), *args], text=True, capture_output=True,
                              input=json.dumps(payload) if payload is not None else None, env=self.env)

    def registered(self, version, *, route="rebuild"):
        artifact = self.owner / (version + ".epub")
        critic = self.owner / (version + ".md")
        artifact.write_bytes(b"small synthetic exact book " + version.encode())
        critic.write_bytes(b"small synthetic private review " + version.encode())
        manifest = self.command("register", {
            "deliverable_id":"workbook", "version":version, "title":"Workbook fixture",
            "kind":"workbook", "summary":"Synthetic complete workbook for the owner contract.",
            "at":"2026-12-06", "path":artifact.name, "provenance":{"source":"owner-evidence","ref":"fixture"},
            "made_with":[{"name":"fixture","use":"tests"}],
            "parts":[{"role":"independent-critic","path":critic.name}],
        })
        self.assertEqual(manifest.returncode, 0, manifest.stderr)
        folder = self.owner / ".deliverables/workbook" / version
        digest = lambda p: sha256(p.read_bytes()).hexdigest()
        request = {
            "deliverable_id":"workbook", "version":version,
            "manifest_sha256":digest(folder/"manifest.json"), "artifact_sha256":digest(artifact),
            "review_sha256":digest(critic), "experiment":"same-outcome", "route":route,
            "observation_id":"observed", "maker_run_id":MAKER, "reviewer_run_id":REVIEWER,
        }
        outcome = {"accounting":{}, "get":{}}
        for role, identifier in (("maker", MAKER), ("reviewer", REVIEWER)):
            typed = {k:request[k] for k in ("deliverable_id","version","artifact_sha256","experiment","route")}
            typed.update(role=role, scope="edition-increment")
            if role == "reviewer":
                typed["review_sha256"] = request["review_sha256"]
            outcome["get"][identifier] = {"run":{
                "id":identifier,"executionMode":"EXECUTION_MODE_CODEC_PIPE","status":"RUN_STATUS_COMPLETE","endedAt":"2026-12-06T00:00:00Z",
                "result":{"success":True,"finalOutput":"PRIVATE OUTSIDE CONTRACT",
                          "selection":{"status":"FINAL_OUTPUT_SELECTION_STATUS_SELECTED","selectedCandidateId":"one"},
                          "structured":{"status":"STRUCTURED_RESULT_STATUS_SUCCESS","method":"whole_document",
                                        "schemaDigest":RESULT_SCHEMA, "sourceCandidateId":"one",
                                        "value":base64.b64encode(json.dumps(typed).encode()).decode()}},
            }}
            outcome["accounting"][identifier] = {"run_id":identifier,"terminal":True,"wall_seconds":"12",
                "tokens_known":True,"tokens":"678","non_cache_tokens":"123",
                "charge_measured":True,"model":"PRIVATE MODEL"}
        return request, folder, outcome

    def test_exact_both_roles_metered_and_private(self):
        request, folder, replies = self.registered("v1")
        self.rows.write_text(json.dumps(replies))
        before = (folder/"manifest.json").read_bytes()
        cli = self.command("observe-cost",request)
        self.assertEqual(cli.returncode,0,cli.stderr)
        report = json.loads(cli.stdout)
        self.assertEqual(report["state"],"observed")
        self.assertNotIn(MAKER,cli.stdout)
        path = folder/"private-cost/observed.json"
        receipt = json.loads(path.read_bytes())
        self.assertEqual(receipt["contributors"]["maker"]["accounting"]["charge_micro_usd"],0)
        self.assertIsNone(receipt["contributors"]["reviewer"]["accounting"]["premium_calls"])
        self.assertEqual(stat.S_IMODE(path.stat().st_mode),0o600)
        self.assertEqual(stat.S_IMODE(path.parent.stat().st_mode),0o700)
        self.assertEqual((folder/"manifest.json").read_bytes(),before)
        self.assertNotIn("PRIVATE",path.read_text())
        self.assertNotIn(MAKER,self.command("scan").stdout)
        prior = path.read_bytes()
        self.assertEqual(self.command("observe-cost",request).returncode,0)
        self.assertEqual(path.read_bytes(),prior)

    def test_changed_artifact_during_accounting_publishes_no_receipt(self):
        request, folder, replies = self.registered("v3")
        self.rows.write_text(json.dumps(replies))
        self.env["FIXTURE_CHANGED_ARTIFACT"] = str(self.owner / "v3.epub")
        outcome = self.command("observe-cost", request)
        self.assertNotEqual(outcome.returncode, 0)
        self.assertIn("SHA-256", outcome.stderr)
        self.assertFalse((folder / "private-cost").exists())

    def test_unknown_cost_and_refuse_wrong_reviewer_or_paid_extraction(self):
        request, folder, replies = self.registered("v2", route="reuse")
        replies["accounting"][REVIEWER].update(tokens_known=False,charge_measured=False)
        self.rows.write_text(json.dumps(replies))
        cli = self.command("observe-cost",request)
        self.assertEqual(cli.returncode,0,cli.stderr)
        self.assertEqual(json.loads(cli.stdout)["state"],"partial")
        receipt = json.loads((folder/"private-cost/observed.json").read_bytes())
        reviewer = receipt["contributors"]["reviewer"]["accounting"]
        self.assertIsNone(reviewer["tokens"])
        self.assertIsNone(reviewer["charge_micro_usd"])
        request["observation_id"] = "refused"
        for error in ("wrong-edition", "paid-extraction"):
            with self.subTest(error=error):
                entry = replies["get"][REVIEWER]["run"]["result"]["structured"]
                original = dict(entry)
                if error == "wrong-edition":
                    value=json.loads(base64.b64decode(entry["value"]))
                    value["version"]="previous-edition"
                    entry["value"]=base64.b64encode(json.dumps(value).encode()).decode()
                else:
                    entry["method"]="constrained_extractor"
                self.rows.write_text(json.dumps(replies))
                result = self.command("observe-cost",request)
                self.assertEqual(result.returncode,1)
                self.assertFalse((folder/"private-cost/refused.json").exists())
                entry.update(original)
        calls = self.reads.read_text().splitlines()
        self.assertEqual(calls.count("accounting"),2,"refused binding must not read accounting")


if __name__ == "__main__":
    unittest.main()
