"""Canaries for supervision decisions with incomplete or misleading evidence."""

import itertools
import sys
import unittest
from datetime import datetime, timedelta
from pathlib import Path

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))
from supervision_policy import assess, authorize_dwell, recommend


class SupervisionPolicyTest(unittest.TestCase):
    def test_mode_dwell_authorization_uses_goal_cap_and_earliest_evidence_deadline(self):
        now = datetime.fromisoformat("2026-12-06T13:00:00+00:00")
        result = authorize_dwell(
            now=now, mode="optimize", allocation_seconds=600, elapsed_seconds=300,
            fallback_used=False, progress=True, pace_on_target=True, renewing=True,
            evidence_deadline=now + timedelta(minutes=3),
            next_observation=now + timedelta(minutes=5),
            goal_deadline=now + timedelta(hours=2),
            parent_allowance=now + timedelta(hours=1),
        )
        self.assertTrue(result["authorized"])
        self.assertEqual(result["remaining_seconds"], 300)
        self.assertEqual(result["review_by"], now + timedelta(minutes=3))
        self.assertFalse(result["fallback_window"])

    def test_parent_allowance_caps_an_allocated_progress_continuation(self):
        now = datetime.fromisoformat("2026-12-06T13:00:00+00:00")
        parent = now + timedelta(minutes=20)
        result = authorize_dwell(
            now=now, mode="optimize", allocation_seconds=3600, elapsed_seconds=10,
            fallback_used=False, progress=True, pace_on_target=True, renewing=True,
            evidence_deadline=now + timedelta(hours=2),
            next_observation=now + timedelta(hours=1),
            goal_deadline=now + timedelta(hours=3), parent_allowance=parent,
        )
        self.assertTrue(result["authorized"])
        self.assertEqual(result["review_by"], parent)

    def test_goal_mode_dwell_refuses_exhaustion_and_cause_independent_counters(self):
        now = datetime.fromisoformat("2026-12-06T13:00:00+00:00")
        result = authorize_dwell(
            now=now, mode="monitor", allocation_seconds=100, elapsed_seconds=100,
            fallback_used=False, progress=True, pace_on_target=True, renewing=True,
            next_observation=now + timedelta(minutes=1), parent_allowance=now + timedelta(hours=1),
        )
        self.assertFalse(result["authorized"])
        self.assertEqual(result["reason"], "mode_allocation_exhausted")

    def test_missing_allocation_or_measurements_get_one_finite_fallback_only(self):
        now = datetime.fromisoformat("2026-12-06T13:00:00+00:00")
        window = now + timedelta(minutes=4)
        first = authorize_dwell(
            now=now, mode="calibrate", allocation_seconds=None, elapsed_seconds=0,
            fallback_used=False, progress=None, pace_on_target=None, renewing=False,
            next_observation=window, parent_allowance=now + timedelta(hours=1),
        )
        self.assertTrue(first["authorized"])
        self.assertTrue(first["fallback_window"])
        self.assertEqual(first["review_by"], window)
        second = authorize_dwell(
            now=now, mode="calibrate", allocation_seconds=None, elapsed_seconds=10,
            fallback_used=first["fallback_used"], progress=True, pace_on_target=True,
            renewing=True, next_observation=window, parent_allowance=now + timedelta(hours=1),
        )
        self.assertFalse(second["authorized"])
        self.assertEqual(second["reason"], "mode_allocation_missing_after_fallback")

    def test_same_mode_reentry_cannot_repeat_an_unmeasured_fallback(self):
        now = datetime.fromisoformat("2026-12-06T13:00:00+00:00")
        result = authorize_dwell(
            now=now, mode="recover", allocation_seconds=1000, elapsed_seconds=10,
            fallback_used=True, progress=None, pace_on_target=None, renewing=False,
            next_observation=now + timedelta(minutes=5),
            parent_allowance=now + timedelta(minutes=10),
        )
        self.assertFalse(result["authorized"])
        self.assertEqual(result["reason"], "fallback_window_already_used")

    def test_missing_observation_and_parent_deadlines_fails_closed(self):
        result = authorize_dwell(
            now=datetime.fromisoformat("2026-12-06T13:00:00+00:00"), mode="recover",
            allocation_seconds=1000, elapsed_seconds=0, fallback_used=False,
            progress=None, pace_on_target=None, renewing=False,
        )
        self.assertFalse(result["authorized"])
        self.assertEqual(result["reason"], "missing_finite_observation_or_parent_deadline")

    def test_known_pace_miss_cannot_be_masked_as_a_fallback(self):
        now = datetime.fromisoformat("2026-12-06T13:00:00+00:00")
        result = authorize_dwell(
            now=now, mode="optimize", allocation_seconds=1000, elapsed_seconds=0,
            fallback_used=False, progress=True, pace_on_target=False, renewing=True,
            next_observation=now + timedelta(minutes=3), parent_allowance=now + timedelta(hours=1),
        )
        self.assertFalse(result["authorized"])
        self.assertEqual(result["reason"], "verified_progress_or_pace_failed")

    def test_unknown_pace_cannot_continue_after_the_evidence_window(self):
        now = datetime.fromisoformat("2026-12-06T13:00:00+00:00")
        result = authorize_dwell(
            now=now, mode="monitor", allocation_seconds=3600, elapsed_seconds=100,
            fallback_used=True, progress=True, pace_on_target=None, renewing=True,
            next_observation=now + timedelta(minutes=4),
            parent_allowance=now + timedelta(minutes=30),
        )
        self.assertFalse(result["authorized"])
        self.assertEqual(result["reason"], "fallback_window_already_used")

    def test_owned_operation_failure_can_require_recovery_while_agent_is_healthy(self):
        now = datetime.fromisoformat("2026-12-06T13:00:00Z")
        reading = {
            "observed_at": "2026-12-06T12:45:00Z", "valid_until": "2026-12-06T13:20:00Z",
        }
        packet = {
            "review_by": "2026-12-06T14:00:00Z", "can_optimize": False, "can_calibrate": True,
            "runtime": {**reading, "value": "healthy", "source": "owner lifecycle"},
            "operation": {**reading, "value": "failed", "source": "owning operation failure receipt"},
        }
        result = assess(packet, now)
        self.assertEqual(result["mode"], "recover")
        self.assertEqual(result["recovery_basis"], "operation")
        self.assertEqual(result["evidence"]["runtime"]["value"], "healthy")
        packet["operation"]["value"] = "held"
        self.assertEqual(assess(packet, now)["mode"], "calibrate")
        packet["operation"].update(value="failed", valid_until=now.isoformat())
        self.assertEqual(assess(packet, now)["mode"], "calibrate")

    def test_packet_expiration_shortens_monitor_window(self):
        now = datetime.fromisoformat("2026-12-06T13:00:00Z")
        reading = {
            "source": "dated process read",
            "observed_at": "2026-12-06T12:45:00Z", "valid_until": "2026-12-06T13:15:00Z",
        }
        packet = {
            "review_by": "2026-12-06T14:00:00Z", "can_optimize": True, "can_calibrate": True,
            "runtime": {**reading, "value": "healthy"},
            "proof": {**reading, "source": "commission gate", "value": "scheduled",
                      "due_at": "2026-12-06T13:25:00Z"},
        }
        result = assess(packet, now)
        self.assertEqual(result["mode"], "monitor")
        self.assertEqual(result["review_by"], "2026-12-06T13:15:00+00:00")
        self.assertEqual(result["evidence"]["ambition"]["state"], "missing")

    def test_recovery_window_ends_at_earliest_confirmed_failure_expiry(self):
        now = datetime.fromisoformat("2026-12-06T13:00:00Z")
        packet = {
            "review_by": "2026-12-06T14:00:00Z", "can_optimize": True, "can_calibrate": True,
            "runtime": {
                "value": "failed", "source": "run report",
                "observed_at": "2026-12-06T12:55:00Z", "valid_until": "2026-12-06T13:40:00Z",
            },
            "operation": {
                "value": "failed", "source": "operation receipt",
                "observed_at": "2026-12-06T12:55:00Z", "valid_until": "2026-12-06T13:15:00Z",
            },
        }
        result = assess(packet, now)
        self.assertEqual(result["mode"], "recover")
        self.assertEqual(result["review_by"], "2026-12-06T13:15:00+00:00")

    def test_runtime_failure_can_be_assessed_without_an_operation_observation(self):
        now = datetime.fromisoformat("2026-12-06T13:00:00Z")
        packet = {
            "review_by": "2026-12-06T14:00:00Z", "can_optimize": True, "can_calibrate": True,
            "runtime": {
                "value": "failed", "source": "run report",
                "observed_at": "2026-12-06T12:55:00Z", "valid_until": "2026-12-06T13:40:00Z",
            },
        }
        result = assess(packet, now)
        self.assertEqual(result["mode"], "recover")
        self.assertEqual(result["recovery_basis"], "runtime")
        self.assertEqual(result["review_by"], "2026-12-06T13:40:00+00:00")

    def test_optimization_ends_when_runtime_evidence_expires(self):
        now = datetime.fromisoformat("2026-12-06T13:00:00Z")
        early = (now + timedelta(minutes=3)).isoformat()
        late = (now + timedelta(hours=1)).isoformat()
        packet = {
            "review_by": late, "can_optimize": True, "can_calibrate": True,
            "runtime": {"value": "healthy", "source": "worker", "observed_at": now.isoformat(),
                        "valid_until": early},
            "objective": {"value": "below", "source": "gate", "observed_at": now.isoformat(),
                          "valid_until": late},
        }
        self.assertEqual(assess(packet, now)["review_by"], early)
        self.assertEqual(assess(packet, datetime.fromisoformat(early))["mode"], "calibrate")

    def test_optimize_window_ends_when_its_gap_evidence_expires(self):
        now = datetime.fromisoformat("2026-12-06T13:00:00Z")
        packet = {
            "review_by": "2026-12-06T14:00:00Z", "can_optimize": True, "can_calibrate": True,
            "runtime": {
                "value": "healthy", "source": "run report",
                "observed_at": "2026-12-06T12:55:00Z", "valid_until": "2026-12-06T13:50:00Z",
            },
            "objective": {
                "value": "below", "source": "research gate",
                "observed_at": "2026-12-06T12:55:00Z", "valid_until": "2026-12-06T13:30:00Z",
            },
            "ambition": {
                "value": "no", "source": "scope review",
                "observed_at": "2026-12-06T12:55:00Z", "valid_until": "2026-12-06T13:20:00Z",
            },
        }
        result = assess(packet, now)
        self.assertEqual(result["mode"], "optimize")
        self.assertEqual(result["review_by"], "2026-12-06T13:20:00+00:00")

    def test_optimize_continuation_accepts_verified_discriminator_only_at_measured_pace(self):
        now = datetime.fromisoformat("2026-12-06T13:00:00Z")
        bounds = {
            "evidence_deadline": None,
            "next_observation": now + timedelta(minutes=30),
            "parent_allowance": now + timedelta(hours=1),
            "goal_deadline": now + timedelta(days=1),
        }
        result = authorize_dwell(
            now=now, mode="optimize", allocation_seconds=3600, elapsed_seconds=10,
            fallback_used=False, progress=None, discriminator=True, pace_on_target=True,
            renewing=True, **bounds,
        )
        self.assertTrue(result["authorized"])
        self.assertEqual(result["reason"], "allocated_discriminating_continuation")
        for pace in (False, None):
            refused = authorize_dwell(
                now=now, mode="optimize", allocation_seconds=3600, elapsed_seconds=10,
                fallback_used=False, progress=None, discriminator=True, pace_on_target=pace,
                renewing=True, **bounds,
            )
            self.assertFalse(refused["authorized"])
        no_discriminator = authorize_dwell(
            now=now, mode="optimize", allocation_seconds=3600, elapsed_seconds=10,
            fallback_used=False, progress=None, pace_on_target=True, renewing=True, **bounds,
        )
        self.assertFalse(no_discriminator["authorized"])

    def test_bounded_probe_window_ends_with_runtime_evidence(self):
        now = datetime.fromisoformat("2026-12-06T13:00:00Z")
        packet = {
            "review_by": "2026-12-06T14:00:00Z", "can_optimize": True, "can_calibrate": True,
            "runtime": {
                "value": "healthy", "source": "run report",
                "observed_at": "2026-12-06T12:55:00Z", "valid_until": "2026-12-06T13:25:00Z",
            },
        }
        result = assess(packet, now)
        self.assertEqual(result["trigger"], "bounded_ambition_probe")
        self.assertEqual(result["review_by"], "2026-12-06T13:25:00+00:00")

    def test_future_or_expired_runtime_does_not_allow_recovery(self):
        now = datetime.fromisoformat("2026-12-06T13:00:00Z")
        packet = {
            "review_by": "2026-12-06T14:00:00Z", "can_optimize": True, "can_calibrate": True,
            "runtime": {
                "source": "runtime receipt", "value": "failed",
                "observed_at": "2026-12-06T12:45:00Z", "valid_until": "2026-12-06T13:00:00Z",
            },
        }
        self.assertEqual(assess(packet, now)["mode"], "calibrate")
        self.assertEqual(assess(packet, now)["evidence"]["runtime"]["state"], "stale")
        packet["runtime"].update(
            observed_at="2026-12-06T13:01:00Z", valid_until="2026-12-06T13:30:00Z",
        )
        self.assertEqual(assess(packet, now)["evidence"]["runtime"]["state"], "future")
        self.assertEqual(assess(packet, now)["mode"], "calibrate")

    def test_mode_invariants_across_input_space(self):
        cases = itertools.product(
            ("failed", "healthy", "unknown"),
            ("met", "below", "unknown"),
            (False, True),
            ("yes", "no", "unknown"),
            (False, True),
            (False, True),
            (False, True),
        )
        for runtime, objective, trust, ambition, due, optimize, calibrate in cases:
            with self.subTest(runtime=runtime, objective=objective, trust=trust, ambition=ambition,
                              due=due, optimize=optimize, calibrate=calibrate):
                mode, trigger, can_act = recommend(
                    runtime=runtime, objective=objective, trustworthy=trust, ambitious=ambition,
                    proof_due=due, can_optimize=optimize, can_calibrate=calibrate,
                )
                self.assertEqual(mode == "recover", runtime == "failed")
                if mode == "monitor":
                    self.assertEqual(runtime, "healthy")
                    self.assertTrue(trust)
                    self.assertNotEqual(ambition, "no")
                    self.assertTrue(due or (objective == "met" and ambition == "yes"))
                if mode == "optimize":
                    self.assertEqual(runtime, "healthy")
                    self.assertEqual(can_act, optimize)
                if mode == "calibrate":
                    self.assertEqual(can_act, calibrate)

    def test_unknown_ambition_can_prompt_one_affordable_experiment(self):
        self.assertEqual(recommend(
            runtime="healthy", objective="unknown", trustworthy=False, ambitious="unknown",
            proof_due=False, can_optimize=True, can_calibrate=True,
        ), ("optimize", "bounded_ambition_probe", True))

    def test_prior_bounded_probe_routes_repeat_to_calibration(self):
        inputs = dict(
            runtime="healthy", objective="unknown", trustworthy=False, ambitious="unknown",
            proof_due=False, can_optimize=True, can_calibrate=False,
        )
        self.assertEqual(recommend(**inputs), ("optimize", "bounded_ambition_probe", True))
        self.assertEqual(recommend(**inputs, prior_bounded_probe=True),
                         ("calibrate", "bounded_probe_already_used", False))

        now = datetime.fromisoformat("2026-12-06T13:00:00Z")
        reading = {
            "observed_at": "2026-12-06T12:45:00Z", "valid_until": "2026-12-06T13:20:00Z",
        }
        packet = {
            "review_by": "2026-12-06T14:00:00Z", "can_optimize": True, "can_calibrate": False,
            "runtime": {**reading, "value": "healthy", "source": "runtime receipt"},
        }
        result = assess(packet, now, prior_bounded_probe="decision-17")
        self.assertEqual((result["mode"], result["trigger"], result["can_act"]),
                         ("calibrate", "bounded_probe_already_used", False))
        self.assertEqual(result["prior_bounded_probe"], "decision-17")

    def test_stale_untrusted_evidence_does_not_establish_success(self):
        self.assertEqual(recommend(
            runtime="unknown", objective="met", trustworthy=False, ambitious="yes",
            proof_due=False, can_optimize=True, can_calibrate=True,
        ), ("calibrate", "resolve_decision_uncertainty", True))


if __name__ == "__main__":
    unittest.main()
