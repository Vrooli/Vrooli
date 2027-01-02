import json
import os
import sys
import tempfile
import unittest
import datetime as dt
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))

import propose  # noqa: E402
import review_payload  # noqa: E402

PAGE = """<!doctype html><html><head><meta charset="utf-8"><style>
:root{--accent:#5ce9d3;--ground:#090f18}
@media (max-width:900px){.a{display:none}}
@media (min-width:600px){.a{display:block}}
</style></head><body><h1>Machine coverage</h1><p>A real sentence with no filler.</p></body></html>"""


def census(**changes):
    base = {"captured_at": dt.datetime.now(tz=dt.timezone.utc).isoformat(),
            "fonts": [["Archivo", 120], ["ui-monospace", 8]],
            "colors": [["rgb(92, 233, 211)", 60], ["rgb(9, 15, 24)", 40]]}
    base.update(changes)
    return base


def proposal(grounded=True):
    return {
        "work": "sysmon-coverage", "kind": "ux-preview", "posture": "adaptive",
        "target": {"type": "file", "framework": "static"},
        "grounding": {"required": grounded, "capture": {"lenses": ["L0-pixels"]},
                      "artifacts": ["grounding/cap.json"], "shell_markers": ["Machine coverage"]},
        "style": {"source": "captured",
                  "constraints": {"typeFamily": "Archivo", "reservedAccent": "#5ce9d3"}},
        "compose": {"rcl": "off"},
        "validators": {"mechanical": {"enabled": True, "checks": ["slop", "breakpoints", "style-fidelity"]}},
        "_grounded": {"census_colors": ["#5ce9d3", "#090f18"]},
    }


class ProposeTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.folder = self.root / "work"
        self.owner = self.root / "topic"
        self.folder.mkdir()
        self.owner.mkdir()
        (self.folder / "index.html").write_text(PAGE)
        (self.folder / "grounding").mkdir()
        (self.folder / "grounding" / "cap.json").write_text(json.dumps(census()))
        (self.folder / "proposal.json").write_text(json.dumps(proposal()))

    def test_a_grounded_proposal_registers_and_its_checks_pass(self):
        result = propose.run(self.folder, "v1")
        self.assertTrue(result["registered"])
        self.assertTrue(result["grounding"]["ok"])
        self.assertEqual(sorted(result["checked"]), ["breakpoints", "slop", "style-fidelity"])
        self.assertTrue(all(row["passed"] for row in result["rows"]))
        self.assertEqual(result["number"], {"kind": "number", "n": 10, "basis": "check", "confident": False})
        self.assertFalse(result["can_close"])  # checks alone can steer, never close
        # The capture grounding is pinned to the exact version: a part per artifact, the census as evidence.
        manifest = json.loads((self.folder / ".deliverables" / "sysmon-coverage" / "v1" / "manifest.json").read_text())
        self.assertEqual([part["role"] for part in manifest["parts"]], ["capture"])
        self.assertEqual(manifest["parts"][0]["path"], "snapshots/v1/grounding/cap.json")
        self.assertEqual(manifest["evidence"]["path"], "snapshots/v1/grounding/cap.json")
        self.assertEqual(manifest["path"], "snapshots/v1/index.html")
        self.assertTrue(manifest["parts"][0]["sha256"])

    def test_capture_first_refuses_an_ungrounded_proposal(self):
        (self.folder / "grounding" / "cap.json").unlink()
        refused = propose.run(self.folder, "v1")
        self.assertFalse(refused["registered"])
        self.assertIn("grounding", refused["reason"])
        self.assertIn("grounding/cap.json", refused["missing"])
        # the escape hatch registers it, but only deliberately
        allowed = propose.run(self.folder, "v1", allow_ungrounded=True)
        self.assertTrue(allowed["registered"])
        self.assertFalse(allowed["grounding"]["ok"])

    def test_a_stale_capture_is_refused(self):
        (self.folder / "grounding" / "cap.json").write_text(json.dumps(census(captured_at="2020-01-01T00:00:00+00:00")))
        refused = propose.run(self.folder, "v1")
        self.assertFalse(refused["registered"])
        self.assertTrue(any("old" in reason for reason in refused["why"]))

    def test_a_substituted_type_family_is_refused(self):
        config = proposal()
        config["style"]["constraints"]["typeFamily"] = "Barlow Condensed"
        (self.folder / "proposal.json").write_text(json.dumps(config))
        refused = propose.run(self.folder, "v1")
        self.assertFalse(refused["registered"])
        self.assertTrue(any("type family" in reason for reason in refused["why"]))

    def test_a_dropped_shell_is_refused(self):
        config = proposal()
        config["grounding"]["shell_markers"] = ["Overview", "This machine"]
        (self.folder / "proposal.json").write_text(json.dumps(config))
        refused = propose.run(self.folder, "v1")
        self.assertFalse(refused["registered"])
        self.assertTrue(any("shell" in reason for reason in refused["why"]))

    def test_capture_runs_the_one_engine_and_dry_runs_cleanly(self):
        config = proposal()
        config["target"] = {"type": "url", "url": "http://localhost:21232/", "framework": "react-vite"}
        (self.folder / "proposal.json").write_text(json.dumps(config))
        dry = propose.capture(self.folder, dry_run=True)
        self.assertTrue(dry["dry_run"])
        self.assertIn("react-component-library page capture", dry["command"])
        self.assertIn("--url http://localhost:21232/", dry["command"])

    def test_the_device_control_knob_runs_the_native_render_sensor(self):
        config = proposal()
        config["validators"]["deviceControl"] = {"enabled": True}
        (self.folder / "proposal.json").write_text(json.dumps(config))
        names = [item["builtin"] for item in propose.mechanical(config, json.loads(
            (propose.ASSESSMENT / "sensors.json").read_text())["sensors"])]
        self.assertIn("native-render", names)

    def set_checks(self, names, url=""):
        config = proposal()
        config["validators"]["mechanical"]["checks"] = names
        config["target"] = {"type": "url", "url": url, "framework": "static"}
        (self.folder / "proposal.json").write_text(json.dumps(config))

    def stub_verifier(self):
        stub = self.root / "dc"
        stub.write_text('#!/bin/sh\necho \'{"ok": true, "id": "r-1"}\'\n')
        stub.chmod(0o755)
        os.environ["DEVICE_CONTROL_BIN"] = str(stub)
        self.addCleanup(os.environ.pop, "DEVICE_CONTROL_BIN", None)

    def test_a_command_check_runs_when_its_verifier_is_available(self):
        self.stub_verifier()
        self.set_checks(["native-render"], url="fixture://healthy")
        result = propose.run(self.folder, "v1")
        row, = [r for r in result["rows"] if r["check"] == "native-render"]
        self.assertFalse(row["skipped"])
        self.assertEqual((row["score"], row["passed"]), (10, True))

    def test_a_command_check_abstains_instead_of_faking_a_pass(self):
        self.stub_verifier()  # available, but there is no url to verify
        self.set_checks(["native-render"], url="")
        result = propose.run(self.folder, "v1")
        row, = [r for r in result["rows"] if r["check"] == "native-render"]
        self.assertTrue(row["skipped"])
        self.assertNotIn("score", row)

    def test_the_review_payload_carries_what_a_studio_renders(self):
        propose.run(self.folder, "v1")
        payload = review_payload.review(self.folder)
        version, = payload["versions"]
        self.assertEqual(version["deliverable_id"], "sysmon-coverage")
        self.assertEqual(version["number"]["basis"], "check")
        self.assertEqual(version["evidence"]["parts"], ["snapshots/v1/grounding/cap.json"])
        self.assertIn("overall", version["ratings"])
        self.assertIsInstance(version["worklist"], list)
        self.assertIn("critic:web-reviewer-v1", payload["critics"])


if __name__ == "__main__":
    unittest.main()
