"""Board behavior with governed bindings replaced, not audio qualification."""
import contextlib
import io
import sys
import json
import re
from pathlib import Path
from types import SimpleNamespace
import unittest


SOURCE = Path(__file__).resolve().parents[1] / ".vrooli/program-runtime/setpoint-read.py"
HELPER_SOURCE = SOURCE.parents[3] / "program-runtime/kernel/host/program_helper.py"
EXPECTED_TARGET_BY_ROW = {
    "dictation-trust": "OT-P0-001",
    "provider-parity": "OT-P0-002",
    "speaker-policy": "OT-P0-003",
    "explicit-routing": "OT-P0-004",
    "interactive-latency": "OT-P0-005",
    "corpus-quality": "OT-P0-006",
    "owned-settlement": "OT-P0-007",
    "host-portability": "OT-P0-008",
    "private-lifecycle": "OT-P0-009",
    "acceptance-integrity": "OT-P0-010",
    "desktop-dictation-parity": "OT-P0-011",
    "provider-evidence": "OT-P1-001",
    "mobile-recovery": "OT-P1-002",
    "adapter-maintainability": "OT-P1-003",
    "shared-voice-capabilities": "OT-P1-004",
    "efficient-model-selection": "OT-P1-005",
    "advanced-voice-workflows": "OT-P1-006",
    "standalone-offer-upgrade": "OT-P1-007",
    "offline-install-lifecycle": "OT-P1-008",
    "device-qualification": "OT-P2-001",
}

ROUTE = {"job": "dictate", "platform": "linux/amd64", "condition": "gpu", "ruleSha256": "a"*64,
         "routeId": "whisper-small", "eligibleRouteIds": ["whisper-small", "whisper-medium"]}
DEFAULTS = [{"id": capability + "-v1", "capability": capability, "commercialUse": "COMMERCIAL_USE_ALLOWED",
             "languages": [language], "readiness": "READINESS_AVAILABLE", "isDefault": True, "defaultEligible": True,
             "qualificationStatus": "unqualified", "notes": "private notes"}
            for capability, language in zip(("stt", "tts", "summarize", "speaker"), ("en", "en-GB", "mul", "und"))]
EXCLUSIONS = [dict(DEFAULTS[0], id="watch", readiness="READINESS_WATCH"),
              dict(DEFAULTS[0], id="unknown", commercialUse="COMMERCIAL_USE_UNKNOWN"),
              dict(DEFAULTS[0], id="restricted", commercialUse="COMMERCIAL_USE_DISALLOWED"),
              dict(DEFAULTS[0], id="other", languages=["fr"])]
FRESHNESS = {"scenario": "audio-tools", "success": True, "stale": True,
             "checks": [{"target": "api/audio-tools-api-live", "stale": True, "file": "/private/changed"},
                        {"target": "ui/dist-live/index.html"}]}
RUNNING = {"status": "running", "buildIdentity": "sha256:" + "b"*64}
STATUS = {"success": True, "scenario": dict(RUNNING, name="audio-tools"), "runtime": RUNNING}
sys.path.insert(0, str(HELPER_SOURCE.parent.parent))
try:
    from host import program_helper
finally:
    sys.path.pop(0)


class Handle:
    def __init__(self, value):
        self.value = value

    def head(self, limit):
        return self.value[:limit]

    def raw(self):
        return self.value


def run_board(inputs=None, engines=None, health=None, route=ROUTE, errors=None, catalog=DEFAULTS + EXCLUSIONS,
              ready=DEFAULTS, resolved=DEFAULTS, freshness=FRESHNESS, status=STATUS):
    calls = []
    errors = errors or {}

    def binding(name, value):
        def invoke(**kwargs):
            calls.append((name, kwargs))
            if name in errors:
                raise errors[name]
            return Handle(value)
        return invoke

    api = SimpleNamespace(
        stt=SimpleNamespace(route_evidence=binding("route", route),
                            engines=binding("engines", engines if engines is not None else [{"id": "local", "available": True}])),
        health=SimpleNamespace(show=binding("health", health if health is not None else [{"capability": "CAPABILITY_STT", "effectiveState": "PROVIDER_STATE_AVAILABLE"}])),
        model=SimpleNamespace(
            list=lambda **kw: binding("catalog", ready if kw else catalog)(**kw),
            resolve=lambda capability, **kw: binding(capability, {"model": next(
                (model for model in resolved if model["capability"] == capability), None)})(**kw)),
    )
    lifecycle = SimpleNamespace(freshness=binding("freshness", freshness), status=binding("status", status))
    output = io.StringIO()
    with contextlib.redirect_stdout(output):
        exec(compile(SOURCE.read_text(), str(SOURCE), "exec"), {
            # Inject the declared runtime interface. Keep malformed values for
            # domain validation tests; this fixture does not certify the
            # kernel's separate input-schema gate or session lifecycle.
            "program": SimpleNamespace(
                inputs=lambda: {} if inputs is None else inputs,
                classify=program_helper.ProgramHelper().classify,
                report=lambda envelope: print(json.dumps(envelope)),
            ),
            "audio_tools": api,
            "vrooli": SimpleNamespace(scenario=lifecycle),
            "gather": lambda *jobs: [job() for job in jobs],
        })
    lines = output.getvalue().splitlines()
    if len(lines) != 1:
        raise AssertionError("The board must print exactly one envelope")
    return json.loads(lines[0]), calls


class EvidenceBoardTests(unittest.TestCase):
    def test_every_published_target_remains_visible_in_the_board(self):
        # Structural traceability only; this does not validate product behavior.
        prd = (SOURCE.parents[2] / "PRD.md").read_text()
        testing = (SOURCE.parents[2] / "docs/internal/TESTING.md").read_text()
        target_ids = set(re.findall(r"^- \[[ x]\] (OT-P\d-\d+)", prd, re.MULTILINE))
        board, _ = run_board()
        exposed = set()
        actual_mapping = {}
        for row in board["signals"]["rows"]:
            matches = re.findall(r"OT-P\d-\d+", row["target"] or "")
            exposed.update(matches)
            self.assertEqual(len(matches), 1, row)
            actual_mapping[row["row"]] = matches[0]
        self.assertTrue(target_ids)
        self.assertEqual(exposed, target_ids)
        self.assertEqual(actual_mapping, EXPECTED_TARGET_BY_ROW)
        inventory = testing.split("| Row | Outcome | Band | Validity |", 1)[1].split("Evidence audit:", 1)[0]
        inventoried_targets = set(re.findall(r"^\| `[^`]+` \| (OT-P\d-\d+) \|", inventory, re.MULTILINE))
        self.assertEqual(inventoried_targets, target_ids)

    def test_successful_inventory_keeps_every_outcome_unknown(self):
        board, calls = run_board()
        self.assertEqual(board["status"], "ok")
        self.assertEqual(board["signals"]["acceptance"], "unknown")
        self.assertEqual({c[0] for c in calls}, {"engines", "health", "route", "freshness", "status", "catalog",
                                                 "stt", "tts", "summarize", "speaker"})
        self.assertEqual(board["signals"]["target_revision"], "portable-voice-v2")
        self.assertEqual(len(board["signals"]["rows"]), 20)
        for row in board["signals"]["rows"]:
            if row["row"] in {"shared-voice-capabilities", "device-qualification"}:
                self.assertEqual(row["reason"], "excluded:mandate_scope")
                self.assertFalse(row["unavailable"])
            else:
                self.assertTrue(row["unavailable"])
                self.assertIsNone(row["reading"])
                self.assertIsNone(row["in_band"])
        self.assertIsNotNone(board["signals"]["rows"][0]["target"])
        self.assertTrue(all(row["target"] for row in board["signals"]["rows"]))

    def test_board_reports_adopted_bands_without_implying_acceptance(self):
        board, _ = run_board()
        targets = {item["row"]: item["target"] for item in board["signals"]["rows"]}
        self.assertIn("p95 ≤ 500 ms", targets["interactive-latency"])
        self.assertIn("p95 ≤ 1,000 ms", targets["interactive-latency"])
        self.assertIn("WER ≤ 10% clean", targets["corpus-quality"])
        self.assertIn("≤ 20% at 20 dB and 10 dB SNR", targets["corpus-quality"])
        self.assertIn("voice-stt-delivery-v1", targets["owned-settlement"])
        self.assertIn("D1–D6 simulation matrix", targets["host-portability"])
        self.assertEqual(board["signals"]["acceptance"], "unknown")
        self.assertTrue(all(item["in_band"] is None for item in board["signals"]["rows"]
                            if item["row"] not in {"shared-voice-capabilities", "device-qualification"}))

    def test_preserves_all_eligible_identities_without_exposing_extra_fields(self):
        board, _ = run_board(route=dict(ROUTE, transcript="private"))
        self.assertEqual(board["signals"]["route_evidence"]["eligible_route_ids"], ROUTE["eligibleRouteIds"])
        self.assertNotIn("private", json.dumps(board["signals"]["route_evidence"]))

    def test_omitted_repeated_field_on_fallback_means_no_eligible_routes(self):
        raw = dict(ROUTE, degraded=True, fallback=True)
        del raw["eligibleRouteIds"]
        board, _ = run_board(route=raw)
        self.assertEqual(board["status"], "ok")
        self.assertEqual(board["signals"]["route_evidence"]["eligible_route_ids"], [])
        self.assertEqual(board["signals"]["acceptance"], "unknown")

    def test_inconsistent_or_missing_evidence_is_unknown(self):
        for raw in (None, {}, dict(ROUTE, routeId="other"), dict(ROUTE, fallback=True),
                    dict(ROUTE, eligibleRouteIds="broken"), dict(ROUTE, eligibleRouteIds=["a"]*129)):
            board, _ = run_board(route=raw)
            self.assertEqual(board["status"], "partial")
            self.assertIsNone(board["signals"]["route_evidence"])

    def test_invalid_input_never_invokes_bindings(self):
        for values in ({"experiment_id": "../secret"}, {"experiment_id": 4}, {"experiment_id": "x" * 129}, {"unknown": True}, []):
            with self.subTest(values=values):
                board, calls = run_board(inputs=values)
                self.assertEqual(board["status"], "failed")
                self.assertEqual(board["errors"][0]["class"], "invalid_input")
                self.assertEqual(calls, [])

    def test_partial_failure_preserves_other_measurements_and_redacts_error(self):
        board, _ = run_board(errors={"engines": RuntimeError("connection refused secret-transcript")})
        self.assertEqual(board["status"], "partial")
        self.assertEqual(board["errors"][0]["class"], "scenario_unreachable")
        self.assertEqual(board["signals"]["diagnostics"][-1]["reading"], 1)
        self.assertNotIn("secret-transcript", json.dumps(board))

    def test_all_failed_reads_are_unavailable_not_zero(self):
        _, calls = run_board()
        board, _ = run_board(errors={key: RuntimeError("connection refused") for key, _ in calls})
        self.assertEqual(board["status"], "unavailable")
        self.assertEqual(board["signals"]["readable"], 0)
        self.assertTrue(all(d["reading"] is None for d in board["signals"]["diagnostics"]))

    def test_registry_checks_live_filter_and_each_scope_without_qualifying_a_route(self):
        board, calls = run_board()
        self.assertIn(("catalog", {"language": "en-US", "commercial_only": True, "only_ready": True}), calls)
        result = board["signals"]["software_checks"]["model_registry"]
        self.assertTrue(result["filter_matches"])
        self.assertEqual((result["catalog_count"], result["expected_ready"], result["expected_excluded"]), (8, 4, 4))
        for model in DEFAULTS:
            self.assertIn((model["capability"], {"language": "en-US", "commercial": True}), calls)
            self.assertEqual(result["defaults"][model["capability"]], {"model_id": model["id"], "matches": True})
        self.assertEqual(board["signals"]["unavailable"], 18)
        self.assertNotIn("private notes", json.dumps(board))

    def test_policy_drift_is_a_failed_probe_and_never_product_acceptance(self):
        for excluded in EXCLUSIONS:
            with self.subTest(excluded=excluded["id"]):
                board, _ = run_board(ready=[excluded] + DEFAULTS[1:], resolved=[excluded] + DEFAULTS[1:])
                self.assertEqual(board["status"], "failed")
                self.assertEqual(board["errors"][0]["class"], "model_policy_mismatch")
                result = board["signals"]["software_checks"]["model_registry"]
                self.assertFalse(result["filter_matches"])
                self.assertFalse(result["defaults"]["stt"]["matches"])
                self.assertEqual(board["signals"]["acceptance"], "unknown")
        for change in ({"id": "elsewhere"}, {"isDefault": False}, {"defaultEligible": False},
                       {"qualificationStatus": "qualified"}, {"commercialUse": "COMMERCIAL_USE_UNKNOWN"}):
            board, _ = run_board(resolved=[dict(DEFAULTS[0], **change)] + DEFAULTS[1:])
            self.assertEqual(board["status"], "failed", change)

    def test_ambiguous_and_unbounded_controls_cannot_claim_exact_counts(self):
        for cases in ([], DEFAULTS, DEFAULTS + EXCLUSIONS * 2, [dict(DEFAULTS[0], id=str(i)) for i in range(129)],
                      [dict(DEFAULTS[0], languages="en")], [None]):
            board, _ = run_board(catalog=cases)
            self.assertEqual(board["status"], "partial")
            self.assertIsNone(board["signals"]["software_checks"]["model_registry"])
            self.assertIsNotNone(board["signals"]["route_evidence"])

    def test_missing_resolution_retains_other_capabilities(self):
        board, _ = run_board(errors={"speaker": RuntimeError("connection refused private")})
        self.assertEqual(board["status"], "partial")
        defaults = board["signals"]["software_checks"]["model_registry"]["defaults"]
        self.assertIsNone(defaults["speaker"])
        self.assertTrue(defaults["summarize"]["matches"])
        self.assertNotIn("private notes", json.dumps(board))

    def test_live_build_and_artifact_checks_stay_independent(self):
        board, _ = run_board()
        checks = board["signals"]["software_checks"]
        self.assertEqual(checks["running_build"], RUNNING["buildIdentity"])
        self.assertEqual(checks["artifacts"], {"api/audio-tools-api-live": "stale", "ui/dist-live/index.html": "fresh"})
        self.assertNotIn("/private", json.dumps(board))
        board, _ = run_board(freshness={"scenario": "audio-tools", "success": True,
                                        "checks": [{"target": "api/audio-tools-api-live"}]})
        self.assertEqual(board["signals"]["software_checks"]["artifacts"], {"api/audio-tools-api-live": "fresh"})
        self.assertEqual(board["signals"]["acceptance"], "unknown")

    def test_stale_inputs_are_bounded_and_do_not_change_product_eligibility(self):
        api = "api/audio-tools-api-live"
        for key in ("go_compiler_authority", "go_compiler_closure", "go_invocation", "embedded_source_identity",
                    "/private/path", "private notes", None, ["untrusted"]):
            check = {"target": api, "stale": True, "cause": "build input changed", "file": key}
            board, _ = run_board(freshness=dict(FRESHNESS, checks=[check]))
            checks = board["signals"]["software_checks"]
            expected = key if isinstance(key, str) and key.startswith(("go_", "embedded_")) else "other"
            self.assertEqual(checks["artifact_stale_inputs"], {api: expected})
            self.assertNotIn("private", json.dumps(checks))
            self.assertEqual(board["signals"]["acceptance"], "unknown")
        board, _ = run_board(freshness=dict(FRESHNESS, stale=False, checks=[{"target": api}]))
        self.assertEqual(board["signals"]["software_checks"]["artifact_stale_inputs"], {})
        board, _ = run_board(freshness=None)
        self.assertIsNone(board["signals"]["software_checks"]["artifact_stale_inputs"])

    def test_failed_or_inconsistent_build_check_cannot_certify_current_code(self):
        for freshness in (None, dict(FRESHNESS, scenario="other"), dict(FRESHNESS, stale=False),
                          dict(FRESHNESS, checks=[]), dict(FRESHNESS, checks=FRESHNESS["checks"]*2),
                          dict(FRESHNESS, checks=[{"target": "../private", "stale": True}])):
            board, _ = run_board(freshness=freshness)
            self.assertEqual(board["status"], "partial")
            self.assertIsNone(board["signals"]["software_checks"]["artifacts"])
            self.assertIsNotNone(board["signals"]["route_evidence"])
        for runtime in (None, dict(RUNNING, status="stopped"), dict(RUNNING, buildIdentity="sha256:" + "c"*64)):
            board, _ = run_board(status=dict(STATUS, runtime=runtime))
            self.assertIsNone(board["signals"]["software_checks"]["running_build"])
            self.assertIsNotNone(board["signals"]["software_checks"]["artifacts"])

    def test_empty_inventory_is_a_measured_zero_not_acceptance(self):
        board, _ = run_board(engines=[], health=[])
        self.assertEqual(board["signals"]["diagnostics"][0]["reading"], 0)
        self.assertIsNone(board["signals"]["diagnostics"][0]["in_band"])

    def test_oversized_inventory_does_not_claim_exact_count(self):
        board, _ = run_board(engines=[{"id": str(i), "available": True} for i in range(17)])
        self.assertIsNone(board["signals"]["diagnostics"][0]["reading"])
        self.assertIn("bound", board["signals"]["diagnostics"][0]["reason"])

    def test_programming_error_is_not_reported_as_down_scenario(self):
        board, _ = run_board(errors={"engines": AttributeError("wrong binding")})
        self.assertEqual(board["status"], "failed")
        self.assertEqual(board["errors"][0]["class"], "kernel_runtime")


if __name__ == "__main__":
    unittest.main()
