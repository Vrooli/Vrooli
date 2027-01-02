import hashlib
import importlib
import sys
from unittest.mock import patch
from pathlib import Path
import unittest


SCRIPT = Path(__file__).with_name("record-feature-disposition.py")
# Match the import path Python gives these command-line entry points.
with patch.object(sys, "path", [str(SCRIPT.parent), *sys.path]):
    MODULE = importlib.import_module(SCRIPT.stem)


def build_id(char):
    return "sha256:" + char * 64


class FeatureDispositionTests(unittest.TestCase):
    def setUp(self):
        self.make_card()

    def make_card(self, state=None):
        feature = {"route": "/settings", "identity": "SettingsNav", "kind": "component"}
        if state:
            feature["state"] = state
        version = MODULE.bind_finding("notification-hub", "nav-settings", build_id("a"), build_id("b"), "390x844", feature)
        self.card = {
            "schema": "research-feature-decision/v2", "id": "LOSS_1", "scenario": "notification-hub",
            "feature_id": "nav-settings", "location": {"screen": "/settings", "source": "ui/src/Nav.tsx"},
            "finding": {"version": version, "viewport": "390x844", "before_build": build_id("a"), "after_build": build_id("b"), "source": "ui/src/Nav.tsx"},
        }
        self.card["finding"]["served_feature"] = feature
        self.row = {**feature, "id": "nav-settings", "screenshot": "nav.png"}
        self.screen = {"route": "/settings", "kind": "route", "identity": "/settings",
                       "id": "settings", "screenshot": "screen.png"}
        self.card["subject_key"] = "feature-loss:" + hashlib.sha256(
            f"LOSS_1\0nav-settings\0{version}".encode()).hexdigest()
        self.resolution = {"payload": {"subject_key": self.card["subject_key"], "answer": "keep"}}
        self.inventory = {
            "schema": "bas-feature-inventory/v1",
            "identity": {"viewport": "390x844", "scenario": "notification-hub", "build": build_id("d")},
            "coverage": {"complete": True, "routes": ["/settings"]},
            "features": [self.screen, self.row],
        }

    def test_keep_closes_only_with_same_feature_in_later_covered_build(self):
        result = MODULE.record_disposition(self.card, self.resolution, self.inventory)
        self.assertEqual("closed", result["state"])
        self.assertEqual(self.card["finding"]["version"], result["finding_version"])

    def test_keep_remains_open_if_feature_is_not_restored(self):
        self.inventory["features"] = [self.screen]
        self.assertEqual("open", MODULE.record_disposition(self.card, self.resolution, self.inventory)["state"])

    def test_uncovered_route_is_not_absence_proof(self):
        self.inventory["features"] = [self.screen]
        self.inventory["coverage"] = {"complete": True, "routes": []}
        with self.assertRaisesRegex(MODULE.InvalidInput, "coverage of the finding route"):
            MODULE.record_disposition(self.card, self.resolution, self.inventory)

    def test_complete_coverage_cannot_replace_restoration_evidence(self):
        for row in ({"id": "nav-settings"}, {**self.row, "screenshot": ""},
                    {**self.row, "state": {"openedBy": ["Other"]}}):
            self.inventory["features"] = [self.screen, row]
            with self.subTest(row=row), self.assertRaises(MODULE.InvalidInput):
                MODULE.record_disposition(self.card, self.resolution, self.inventory)

    def test_drop_requires_observation_of_the_original_state(self):
        self.make_card({"openedBy": ["More"]})
        self.resolution["payload"]["answer"] = "drop"
        self.inventory["features"] = [self.screen]
        with self.assertRaisesRegex(MODULE.InvalidInput, "state"):
            MODULE.record_disposition(self.card, self.resolution, self.inventory)

    def test_answer_cannot_be_reused_for_another_interaction(self):
        self.make_card({"openedBy": ["More"]})
        self.card["finding"]["served_feature"].pop("state")
        with self.assertRaisesRegex(MODULE.InvalidInput, "version"):
            MODULE.record_disposition(self.card, self.resolution, self.inventory)

    def test_resolution_for_another_card_is_rejected(self):
        self.resolution["payload"]["subject_key"] = "feature-loss:other"
        with self.assertRaisesRegex(MODULE.InvalidInput, "does not match this exact finding"):
            MODULE.record_disposition(self.card, self.resolution, self.inventory)

    def test_drop_requires_exact_source_deletion_proof_and_later_absence(self):
        self.resolution["payload"]["answer"] = "drop"
        proof = {
            "schema": "ui-health.feature-deletion-proof/v1", "card_id": "LOSS_1",
            "feature_id": "nav-settings", "finding_version": self.card["finding"]["version"],
            "source": "ui/src/Nav.tsx", "status": "deleted", "commit": "e" * 40,
            "removed_symbols": ["SettingsNav"],
        }
        self.inventory["features"] = [self.screen]
        result = MODULE.record_disposition(self.card, self.resolution, self.inventory, proof)
        self.assertEqual("closed", result["state"])
        self.assertEqual("390x844", result["evidence"]["viewport"])
        self.inventory["identity"]["viewport"] = "1200x900"
        with self.assertRaisesRegex(MODULE.InvalidInput, "viewport"):
            MODULE.record_disposition(self.card, self.resolution, self.inventory, proof)
        self.inventory["identity"]["viewport"] = "390x844"
        self.inventory["features"] = [self.screen, self.row]
        self.assertEqual("open", MODULE.record_disposition(self.card, self.resolution, self.inventory, proof)["state"])

    def test_drop_without_source_proof_stays_open(self):
        self.resolution["payload"]["answer"] = "drop"
        self.inventory["features"] = [self.screen]
        self.assertEqual("open", MODULE.record_disposition(self.card, self.resolution, self.inventory)["state"])


if __name__ == "__main__":
    unittest.main()
