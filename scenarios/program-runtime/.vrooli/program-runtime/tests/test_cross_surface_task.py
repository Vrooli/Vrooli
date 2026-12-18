from pathlib import Path
from types import SimpleNamespace as NS
import json
import sys
import unittest

sys.path.insert(0, str(Path(__file__).parents[3] / "kernel" / "tests"))
from program_fixture import run  # noqa: E402

REPO = Path(__file__).parents[5]
DEVICE_PREPARE_CONTRACT = json.loads((REPO / "scenarios/device-control/.vrooli/program-runtime/prepare-task.json").read_text())


class Handle:
    def __init__(self, rows=(), meta=None, raw=None):
        self.rows = list(rows)
        self._meta = dict(meta or {})
        self._raw = raw

    def head(self, count):
        return self.rows[:count]

    def count(self):
        return len(self.rows)

    def meta(self):
        return dict(self._meta)

    def raw(self):
        return self._raw


class ChildHandle(Handle):
    def __init__(self, envelope):
        super().__init__([envelope], {"output_contract": DEVICE_PREPARE_CONTRACT["outputs"]})


class CrossSurfaceTask(unittest.TestCase):
    def run_vision_navigation(self, final_url, expected_path):
        calls = []
        steps = [
            {"inferenceAttempted": False, "observationMode": "accessibility-first", "observationSelection": "accessibility", "observationMs": 4},
            {"inferenceAttempted": False, "observationMode": "accessibility-first", "observationSelection": "accessibility", "observationMs": 3},
        ]

        def start(**kwargs):
            calls.append(("browser_start", kwargs))
            return Handle(meta={"navigationId": "navigation-1", "status": "accepted"})

        def status(**kwargs):
            calls.append(("browser_status", kwargs))
            return Handle(rows=steps, meta={"status": "completed", "verifiedSuccess": True, "finalUrl": final_url})

        prepared = ChildHandle({
            "status": "ok", "phase": "report",
            "signals": {"device_id": "device-stable-1", "health": "available", "transport": "usb", "capabilities": [], "flow_count": 0},
            "errors": [], "evidence": [],
        })

        def prepare(**kwargs):
            calls.append(("device_prepare", kwargs))
            return prepared

        def start_device(**kwargs):
            calls.append(("device_start", kwargs))
            return Handle(rows=[{"agent": {
                "id": "agent-run-1", "state": "completed", "goal_verified": True,
                "inference_calls": [], "result": {"disposition": "passed", "evidence": []},
            }}])

        envelope = run(
            "cross-surface-task",
            {
                "browser_mode": "vision-navigation",
                "browser_session_id": "browser-session-1",
                "browser_prompt": "Open the fixture page",
                "browser_postconditions": [{"selector": "main", "mode": "exists"}],
                "browser_expected_path": expected_path,
                "browser_model": "local_first",
                "device_id": "device-stable-1",
                "actor": "fixture-actor",
                "device_goal": "Inspect the current screen",
                "expect_selected": "Fixture",
                "device_dry_run": True,
            },
            browser=NS(vision_navigation=NS(start=start)),
            browser_automation_studio=NS(vision_navigation=NS(status=status)),
            lib=NS(device_control=NS(prepare_task=prepare)),
            device_control=NS(agent=NS(start=start_device)),
        )
        return envelope, calls

    def test_vision_navigation_reads_start_and_status_metadata_separately_from_step_rows(self):
        envelope, calls = self.run_vision_navigation("http://127.0.0.1:41231/spa/next", "/spa/next")

        self.assertEqual("ok", envelope["status"], envelope)
        self.assertTrue(envelope["signals"]["browser_assertion_passed"])
        self.assertTrue(envelope["signals"]["browser_final_path_verified"])
        self.assertEqual(2, envelope["signals"]["browser_instruction_count"])
        self.assertTrue(envelope["signals"]["browser_source_policy_verified"])
        self.assertTrue(envelope["signals"]["device_assertion_passed"])
        self.assertEqual("navigation-1", envelope["signals"]["browser_navigation_id"])
        self.assertEqual(["browser_start", "browser_status", "device_prepare", "device_start"], [name for name, _ in calls])
        self.assertEqual("navigation-1", calls[1][1]["navigation_id"])
        self.assertEqual("device-stable-1", calls[-1][1]["device_id"])

    def test_vision_navigation_path_mismatch_stops_before_device_preparation(self):
        envelope, calls = self.run_vision_navigation("http://127.0.0.1:41231/redirect-target", "/same")

        self.assertFalse(envelope["signals"]["browser_final_path_verified"])
        self.assertFalse(envelope["signals"]["browser_assertion_passed"])
        self.assertNotIn("device_prepare", [name for name, _ in calls])

    def test_vision_navigation_missing_final_url_stops_before_device_preparation(self):
        envelope, calls = self.run_vision_navigation(None, "/spa/next")

        self.assertFalse(envelope["signals"]["browser_final_path_verified"])
        self.assertNotIn("device_prepare", [name for name, _ in calls])

    def test_vision_navigation_expected_path_rejects_full_urls(self):
        invalid_paths = [
            "https://example.test/spa/next",
            "//example.test/spa/next",
            "/spa/next?mode=1",
            "/spa/next#section",
            "/spa\\next",
            "/spa/next\n",
        ]
        for path in invalid_paths:
            with self.subTest(path=repr(path)):
                envelope, calls = self.run_vision_navigation("http://127.0.0.1:41231/spa/next", path)
                self.assertEqual("invalid_input", envelope["errors"][0]["class"])
                self.assertEqual("validate", envelope["errors"][0]["where"])
                self.assertEqual([], calls)

    def test_malformed_final_url_fails_closed_before_device_preparation(self):
        envelope, calls = self.run_vision_navigation("http://[invalid-host]/spa/next", "/spa/next")

        self.assertFalse(envelope["signals"]["browser_final_path_verified"])
        self.assertFalse(envelope["signals"]["browser_assertion_passed"])
        self.assertNotIn("device_prepare", [name for name, _ in calls])


if __name__ == "__main__":
    unittest.main()
