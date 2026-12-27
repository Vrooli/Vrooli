import json
from pathlib import Path
from types import SimpleNamespace as NS
import unittest

ROOT = Path(__file__).parents[1]

class PrepareTests(unittest.TestCase):
    def invoke(self, content="owning instructions", validation_error="", digest="a" * 64, missing=False, owner="fixture", inputs=("target",)):
        calls = []
        def get(**kw):
            calls.append(("program", kw))
            return NS(head=lambda n: [{"name": "fixture.run", "ownerSkill": owner, "declaredInputs": list(inputs), "contentDigest": digest, "validationError": validation_error}])
        def read(**kw):
            calls.append(("skill", kw))
            self.assertEqual(kw["output"], "combined")
            if content is None:
                raise RuntimeError("offline")
            return NS(meta=lambda: {"combined": content, "missing": ["fixture"] if missing else [], "combinedHash": "skill-digest"})
        reports = []
        exec(compile((ROOT / "prepare-operation.py").read_text(), "prepare-operation", "exec"), {
            "program": NS(inputs=lambda: {"name": "fixture.run"}, report=reports.append),
            "program_runtime": NS(library=NS(get=get)), "prompt_manager": NS(skill=NS(read=read))})
        self.assertEqual(len(reports), 1)
        result = reports[0]
        if result["status"] != "ok":
            self.assertNotIn("run_command", result["signals"])
        return result, calls

    def test_incomplete_inspection_retains_program_without_invocation(self):
        for options in (dict(digest=""), dict(digest="x" * 64), dict(missing=True),
                        dict(content=None), dict(owner=""), dict(owner="fixture;exit"), dict(content="   ")):
            with self.subTest(options=options):
                result, _ = self.invoke(**options)
                self.assertEqual(result["status"], "partial")
                self.assertEqual(result["signals"]["program"]["name"], "fixture.run")

    def test_no_inputs(self):
        result, _ = self.invoke(inputs=())
        self.assertEqual(result["signals"]["run_command"], "program-runtime library run fixture.run --expected-digest " + "a" * 64)

    def test_one_program_one_owner_skill_with_input_names_and_identity(self):
        result, calls = self.invoke()
        self.assertEqual(result["status"], "ok")
        self.assertEqual(len(calls), 2)
        self.assertEqual(result["signals"]["run_command"],
                         "program-runtime library run fixture.run --expected-digest " + "a" * 64 + " --input '<key=value,...>'")
        self.assertEqual(result["signals"]["program"]["declaredInputs"], ["target"])
        self.assertEqual(result["signals"]["skill"]["content"], "owning instructions")

    def test_missing_or_truncated_skill_cannot_claim_complete_preparation(self):
        for content in ("", "x" * 40001):
            result, _ = self.invoke(content)
            self.assertEqual(result["status"], "partial")
            self.assertEqual(result["errors"][0]["class"], "skill_incomplete")

    def test_invalid_contract_is_not_ready(self):
        result, _ = self.invoke(validation_error="unknown binding")
        self.assertEqual(result["status"], "partial")

    def test_contract(self):
        import jsonschema
        schema = json.loads((ROOT.parents[1] / "schemas/program-contract.schema.json").read_text())
        jsonschema.validate(json.loads((ROOT / "prepare-operation.json").read_text()), schema)

if __name__ == "__main__":
    unittest.main()
