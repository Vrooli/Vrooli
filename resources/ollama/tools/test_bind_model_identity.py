"""Tests for the model identity binding tool.

These run without a daemon: the live digest is supplied with --digest and the
owning CLI validator is stubbed. The tests cover the properties that make the
tool safe to use on a shared policy file: order preservation, no write on
--dry-run, rollback when validation fails, and refusal to bind an undeclared
model.
"""

from __future__ import annotations

import json
import pathlib
import tempfile
import unittest

import bind_model_identity as bmi


class HexishTest(unittest.TestCase):
    def test_accepts_immutable_revisions(self):
        self.assertTrue(bmi.hexish("a" * 40, (40, 64)))
        self.assertTrue(bmi.hexish("sha256:" + "b" * 64, (40, 64)))

    def test_rejects_short_or_non_hex(self):
        self.assertFalse(bmi.hexish("abc", (40, 64)))
        self.assertFalse(bmi.hexish("z" * 40, (40, 64)))


class LineageTest(unittest.TestCase):
    def test_parses_kind_identity_revision(self):
        self.assertEqual(
            bmi.parse_lineage(["upstream_model:ibm-granite/granite-4.1-8b:" + "a" * 40]),
            [{"kind": "upstream_model", "identity": "ibm-granite/granite-4.1-8b", "revision": "a" * 40}],
        )

    def test_rejects_malformed(self):
        with self.assertRaises(SystemExit):
            bmi.parse_lineage(["only-two:parts"])


class BindWriteTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.policy = pathlib.Path(self.tmp.name) / "model-policy.json"
        self.policy.write_text(
            json.dumps(
                {
                    "schema_version": "test",
                    "roles": {"chat.default": {"model": "m:latest"}},
                    "models": {
                        "m:latest": {
                            "family": "test",
                            "capabilities": ["chat"],
                            "modalities": {"input": ["text"], "output": ["text"]},
                        }
                    },
                },
                indent=2,
            )
            + "\n",
            encoding="utf-8",
        )

    def tearDown(self):
        self.tmp.cleanup()

    def _run(self, *extra: str, validate: bool = True) -> int:
        original = bmi.validate_with_cli
        bmi.validate_with_cli = lambda _path: (validate, "ok" if validate else "stub failure")
        try:
            return bmi.main(
                [
                    "--model", "m:latest",
                    "--license", "Apache-2.0",
                    "--license-url", "https://example.invalid/README",
                    "--license-revision", "a" * 40,
                    "--digest", "b" * 64,
                    "--policy", str(self.policy),
                    *extra,
                ]
            )
        finally:
            bmi.validate_with_cli = original

    def test_writes_binding_and_preserves_top_level_order(self):
        self.assertEqual(self._run(), 0)
        data = json.loads(self.policy.read_text(encoding="utf-8"))
        self.assertEqual(list(data.keys()), ["schema_version", "roles", "models"])
        entry = data["models"]["m:latest"]
        self.assertEqual(entry["rights"]["license_id"], "Apache-2.0")
        self.assertEqual(entry["rights"]["classification"], "unrestricted")
        self.assertEqual(entry["runtime_identity"]["digest"], "b" * 64)
        self.assertEqual(entry["runtime_identity"]["artifact_revision"], "ollama-manifest:sha256:" + "b" * 64)

    def test_dry_run_does_not_write(self):
        before = self.policy.read_bytes()
        self.assertEqual(self._run("--dry-run"), 0)
        self.assertEqual(self.policy.read_bytes(), before)

    def test_rolls_back_when_validation_fails(self):
        before = self.policy.read_bytes()
        with self.assertRaises(SystemExit):
            self._run(validate=False)
        self.assertEqual(self.policy.read_bytes(), before)

    def test_refuses_undeclared_model(self):
        with self.assertRaises(SystemExit):
            bmi.main(
                [
                    "--model", "absent:latest",
                    "--license", "Apache-2.0",
                    "--license-url", "https://example.invalid/README",
                    "--license-revision", "a" * 40,
                    "--digest", "b" * 64,
                    "--policy", str(self.policy),
                ]
            )


if __name__ == "__main__":
    unittest.main()
