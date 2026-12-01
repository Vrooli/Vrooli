import hashlib
import importlib.util
from pathlib import Path
import unittest


SCRIPT = Path(__file__).with_name("record-feature-disposition.py")
SPEC = importlib.util.spec_from_file_location("feature_disposition", SCRIPT)
MODULE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MODULE)


def build_id(char):
    return "sha256:" + char * 64


class FeatureDispositionTests(unittest.TestCase):
    def setUp(self):
        self.card = {
            "schema": "research-feature-decision/v2", "id": "LOSS_1", "scenario": "notification-hub",
            "feature_id": "nav-settings", "location": {"screen": "/settings", "source": "ui/src/Nav.tsx"},
            "finding": {"version": build_id("c"), "before_build": build_id("a"), "after_build": build_id("b"), "source": "ui/src/Nav.tsx"},
        }
        self.card["subject_key"] = "feature-loss:" + hashlib.sha256(
            f"LOSS_1\0nav-settings\0{build_id('c')}".encode()).hexdigest()
        self.resolution = {"payload": {"subject_key": self.card["subject_key"], "answer": "keep"}}
        self.inventory = {
            "schema": "bas-feature-inventory/v1",
            "identity": {"scenario": "notification-hub", "build": build_id("d")},
            "coverage": {"complete": True, "routes": ["/settings"]},
            "features": [{"id": "nav-settings"}],
        }

    def test_keep_closes_only_with_same_feature_in_later_covered_build(self):
        result = MODULE.record_disposition(self.card, self.resolution, self.inventory)
        self.assertEqual("closed", result["state"])
        self.assertEqual(self.card["finding"]["version"], result["finding_version"])

    def test_keep_remains_open_if_feature_is_not_restored(self):
        self.inventory["features"] = []
        self.assertEqual("open", MODULE.record_disposition(self.card, self.resolution, self.inventory)["state"])

    def test_uncovered_route_is_not_absence_proof(self):
        self.inventory["coverage"] = {"complete": True, "routes": []}
        with self.assertRaisesRegex(MODULE.InvalidInput, "coverage of the finding route"):
            MODULE.record_disposition(self.card, self.resolution, self.inventory)

    def test_resolution_for_another_card_is_rejected(self):
        self.resolution["payload"]["subject_key"] = "feature-loss:other"
        with self.assertRaisesRegex(MODULE.InvalidInput, "does not match this exact finding"):
            MODULE.record_disposition(self.card, self.resolution, self.inventory)

    def test_drop_requires_exact_source_deletion_proof_and_later_absence(self):
        self.resolution["payload"]["answer"] = "drop"
        proof = {
            "schema": "ui-health.feature-deletion-proof/v1", "card_id": "LOSS_1",
            "feature_id": "nav-settings", "finding_version": build_id("c"),
            "source": "ui/src/Nav.tsx", "status": "deleted", "commit": "e" * 40,
            "removed_symbols": ["SettingsNav"],
        }
        self.inventory["features"] = []
        result = MODULE.record_disposition(self.card, self.resolution, self.inventory, proof)
        self.assertEqual("closed", result["state"])
        self.inventory["features"] = [{"id": "nav-settings"}]
        self.assertEqual("open", MODULE.record_disposition(self.card, self.resolution, self.inventory, proof)["state"])

    def test_drop_without_source_proof_stays_open(self):
        self.resolution["payload"]["answer"] = "drop"
        self.inventory["features"] = []
        self.assertEqual("open", MODULE.record_disposition(self.card, self.resolution, self.inventory)["state"])


if __name__ == "__main__":
    unittest.main()
