"""Synthetic contract tests for EX12 local correction routing and EX1 rule linkage."""
import unittest

from region_feedback_contract import (ContractError, accept_receipt, complete_fix,
                                      link_tested_rule, validate_feedback)


def feedback():
    return {"schema": "ux-region-feedback/v1", "kind": "correction", "correction_id": "c-1",
            "origin": {"kind": "served-page", "id": "cap-1"},
            "owner_scenario": "nutrition-planner", "corpus": "ex1",
            "storage": "local", "private": True,
            "text": "Increase the spacing.",
            "capture": {"id": "cap-1", "build_id": f"sha256:{'a' * 64}", "viewport": {"width": 390, "height": 844},
                        "route": "/home", "state_id": "state-1", "data_id": "data-1", "fidelity": "captured",
                        "image": {"path": "images/page.png", "sha256": "c" * 64}},
            "region": {"id": "region-1", "node_id": "node-1", "label": "Primary action", "component": "Button",
                       "evidence_id": "evidence-1", "crop": {"path": "crops/one.png", "sha256": "b" * 64},
                       "bounds": {"x": 0.1, "y": 0.2, "width": 0.5, "height": 0.2}}}


class RegionFeedbackContractTests(unittest.TestCase):
    def test_valid_feedback_routes_exact_owner_and_preserves_binding(self):
        normalized = validate_feedback(feedback())
        self.assertEqual(normalized["owner_scenario"], "nutrition-planner")
        self.assertEqual(normalized["region"]["id"], "region-1")
        self.assertEqual(accept_receipt(feedback())["correction_id"], "c-1")

    def test_rejects_missing_binding_conflicts_and_nonlocal_destination(self):
        for mutate in (
            lambda e: e["region"].pop("crop"),
            lambda e: e.update(storage="remote"),
            lambda e: e.update(private=False),
            lambda e: e.update(owner_scenario="../other"),
            lambda e: e.update(text="two\nlines"),
            lambda e: e["region"].update(bounds={"x": 0.8, "y": 0.1, "width": 0.4, "height": 0.1}),
            lambda e: e["origin"].update(id="stale-capture"),
            lambda e: e["capture"]["image"].update(path="captures/../settings.png"),
            lambda e: e["region"]["crop"].update(path="drive:private.png"),
        ):
            candidate = feedback()
            mutate(candidate)
            with self.assertRaises(ContractError):
                validate_feedback(candidate)

    def test_correction_closes_only_after_exact_fix_and_linked_tested_rule(self):
        receipt = accept_receipt(feedback())
        with self.assertRaises(ContractError):
            link_tested_rule(receipt, correction_id="c-1", owner_scenario="nutrition-planner",
                             rule_id="rule-1", regression_assertion_id="test-1", source_revision="rev-3")
        fixed = complete_fix(receipt, correction_id="c-1", owner_scenario="nutrition-planner",
                             source_revision="rev-3", evidence_id="diff-77")
        with self.assertRaises(ContractError):
            link_tested_rule(fixed, correction_id="corr-other", owner_scenario="nutrition-planner",
                             rule_id="rule-1", regression_assertion_id="test-1", source_revision="rev-3")
        closed = link_tested_rule(fixed, correction_id="c-1", owner_scenario="nutrition-planner",
                                  rule_id="rule-1", regression_assertion_id="test-1", source_revision="rev-3")
        self.assertEqual(closed["status"], "closed")
        self.assertEqual(closed["rule"]["correction_id"], "c-1")
        self.assertEqual(closed["rule"]["regression_assertion_id"], "test-1")
        with self.assertRaises(ContractError):
            complete_fix(closed, correction_id="c-1", owner_scenario="nutrition-planner",
                         source_revision="rev-4", evidence_id="diff-88")


if __name__ == "__main__":
    unittest.main()
