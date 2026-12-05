import importlib.util
import base64
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).with_name("prepare-feature-decision-cards.py")
SPEC = importlib.util.spec_from_file_location("prepare_feature_decision_cards", SCRIPT)
MODULE = importlib.util.module_from_spec(SPEC)
assert SPEC and SPEC.loader
SPEC.loader.exec_module(MODULE)


class FeatureDecisionCardTests(unittest.TestCase):
    def diff(self):
        return {
            "schema": "bas-feature-diff/v1",
            "before": {"scenario": "notification-hub", "build": "sha256:" + "a" * 64},
            "after": {"scenario": "notification-hub", "build": "sha256:" + "b" * 64},
            "cards": [{
                "schema": "research-feature-decision/v1",
                "id": "FEATURE_LOSS_SETTINGS_NAV",
                "feature_id": "component-abc",
                "title": "Settings in mobile navigation",
                "location": {"screen": "/settings", "taps": ["Open the app", "Tap Settings"]},
                "summary": "Settings disappeared from the served mobile navigation.",
                "evidence": [
                    {"alt": "Settings before redesign", "image": "data:image/png;base64,iVBORw0KGgo="},
                    {"alt": "After the change: current Settings screen", "image": "data:image/png;base64,iVBORw0KGgo="},
                ],
            }],
        }

    def inventories(self):
        before = {"schema": "bas-feature-inventory/v1", "identity": {"scenario": "notification-hub", "build": "sha256:" + "a" * 64},
                  "features": [{"id": "component-abc", "kind": "component", "identity": "SettingsNav", "label": "Settings navigation", "route": "/settings", "source": "ui/src/Nav.tsx"}]}
        after = {"schema": "bas-feature-inventory/v1", "identity": {"scenario": "notification-hub", "build": "sha256:" + "b" * 64}, "features": []}
        return before, after

    def test_builds_v2_card_bound_to_exact_builds_with_renderable_evidence(self):
        before, after = self.inventories()
        result = MODULE.build_cards(self.diff(), before, after)
        card = result["cards"][0]
        self.assertEqual("research-feature-decision/v2", card["schema"])
        self.assertEqual("sha256:" + "a" * 64, card["finding"]["before_build"])
        self.assertEqual("sha256:" + "b" * 64, card["finding"]["after_build"])
        self.assertEqual("pending", card["status"])
        self.assertEqual("Settings navigation", card["location"]["component"])
        self.assertEqual("ui/src/Nav.tsx", card["location"]["source"])
        page = MODULE.render_card(card)
        for required in ("data-research-feature-card=\"v2\"", "data-finding-version=", "data-od-answer=\"keep\"", "data-od-answer=\"drop\"", "data:image/png;base64"):
            self.assertIn(required, page)
        brief = MODULE.render_brief(card)
        self.assertIn("**Keep:**", brief)
        self.assertIn("Knip results", brief)
        self.assertIn("subject_key", brief)

    def test_adds_knip_source_as_corroboration_and_not_auto_drop(self):
        knip = {"schema": MODULE.KNIP_SCHEMA, "findings": [{
            "feature_id": "component-abc", "symbol": "SettingsNav", "file": "ui/src/Nav.tsx",
            "line": 18, "reason": "unused export",
        }]}
        before, after = self.inventories()
        card = MODULE.build_cards(self.diff(), before, after, knip)["cards"][0]
        self.assertEqual("SettingsNav", card["location"]["component"])
        self.assertEqual("ui/src/Nav.tsx", card["location"]["source"])
        self.assertEqual("keep", card["recommendation"])
        self.assertIn("not proof", card["terms"][0]["meaning"])
        self.assertEqual("knip", card["finding"]["knip"][0]["tool"])

    def test_maps_raw_knip_unused_file_by_exact_source_path(self):
        before, after = self.inventories()
        knip = {"files": ["src/Nav.tsx"], "issues": []}
        card = MODULE.build_cards(self.diff(), before, after, knip)["cards"][0]
        self.assertIn("knip also reports Settings navigation as unused", card["recommendation_reason"])
        self.assertEqual("Knip reports this source file as unused.", card["finding"]["knip"][0]["reason"])

    def test_raw_knip_does_not_match_same_basename_from_another_folder(self):
        before, after = self.inventories()
        knip = {"files": ["other/Nav.tsx"], "issues": []}
        card = MODULE.build_cards(self.diff(), before, after, knip)["cards"][0]
        self.assertEqual([], card["finding"]["knip"])

    def test_rejects_images_that_overflow_the_hub_phone_page_budget(self):
        diff = self.diff()
        large_png = "data:image/png;base64," + base64.b64encode(b"\x89PNG\r\n\x1a\n" + bytes(700_000)).decode()
        diff["cards"][0]["evidence"] = [
            {"alt": "Before", "image": large_png},
            {"alt": "After the change", "image": large_png},
        ]
        before, after = self.inventories()
        with self.assertRaisesRegex(MODULE.InvalidInput, "1.35 MB image budget"):
            MODULE.build_cards(diff, before, after)

    def test_rejects_unmeasured_or_mismatched_build_pair(self):
        diff = self.diff()
        before, after = self.inventories()
        diff["after"]["build"] = "sha256:" + "a" * 64
        with self.assertRaises(MODULE.InvalidInput):
            MODULE.build_cards(diff, before, after)
        diff = self.diff()
        diff["after"]["scenario"] = "other"
        with self.assertRaises(MODULE.InvalidInput):
            MODULE.build_cards(diff, before, after)


if __name__ == "__main__":
    unittest.main()
