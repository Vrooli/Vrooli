import importlib
import sys
from unittest.mock import patch
import base64
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).with_name("prepare-feature-decision-cards.py")
# Match the import path Python gives these command-line entry points.
with patch.object(sys, "path", [str(SCRIPT.parent), *sys.path]):
    MODULE = importlib.import_module(SCRIPT.stem)
    DISPOSITION = importlib.import_module("record-feature-disposition")


class FeatureDecisionCardTests(unittest.TestCase):
    def diff(self):
        return {
            "schema": "bas-feature-diff/v1",
            "before": {"scenario": "notification-hub", "viewport": "390x844", "build": "sha256:" + "a" * 64},
            "after": {"scenario": "notification-hub", "viewport": "390x844", "build": "sha256:" + "b" * 64},
            "cards": [{
                "schema": "research-feature-decision/v1",
                "id": "FEATURE_LOSS_SETTINGS_NAV",
                "feature_id": "component-abc",
                "title": "Settings in mobile navigation",
                "location": {"screen": "/settings", "taps": ["Open the app", "Tap Settings"]},
                "summary": "Settings disappeared from the served mobile navigation.",
                "evidence": [
                    {"alt": "Settings before redesign", "image": "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="},
                    {"alt": "After the change: current Settings screen", "image": "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="},
                ],
            }],
        }

    def inventories(self):
        before = {"schema": "bas-feature-inventory/v1", "identity": {"scenario": "notification-hub", "viewport": "390x844", "build": "sha256:" + "a" * 64},
                  "features": [{"id": "component-abc", "kind": "component", "identity": "SettingsNav", "label": "Settings navigation", "route": "/settings", "source": "ui/src/Nav.tsx", "screenshot": "nav.png"}]}
        after = {"schema": "bas-feature-inventory/v1", "identity": {"scenario": "notification-hub", "viewport": "390x844", "build": "sha256:" + "b" * 64}, "features": [
            {"id": "route-settings", "kind": "route", "identity": "/settings",
             "route": "/settings", "screenshot": "screen.png"}]}
        return before, after

    def test_missing_after_route_is_unobserved(self):
        before, after = self.inventories()
        screen = after["features"][0]
        for rows in ([], [{**screen, "route": "/other"}], [{**screen, "screenshot": ""}]):
            with self.subTest(rows=rows), self.assertRaisesRegex(MODULE.InvalidInput, "route"):
                MODULE.build_cards(self.diff(), before, {**after, "features": rows})

    def test_state_loss_requires_matching_observation(self):
        for state in ({"openedBy": ["Account", "More"]}, {"control": "Account", "name": "More"}):
            before, after = self.inventories()
            feature = before["features"][0]
            feature["state"] = state
            other = {**feature, "id": "other", "identity": "Other", "state": {"openedBy": ["More"]}}
            after["features"].append(other)
            with self.assertRaisesRegex(MODULE.InvalidInput, "state"):
                MODULE.build_cards(self.diff(), before, after)
            other["state"] = state
            after["coverage"] = {"unobserved": [{"route": "/other", "label": "Account"}]}
            card = MODULE.build_cards(self.diff(), before, after)["cards"][0]
            self.assertEqual(state, card["finding"]["served_feature"]["state"])
            after["coverage"]["unobserved"][0]["route"] = "/settings"
            with self.assertRaisesRegex(MODULE.InvalidInput, "unobserved"):
                MODULE.build_cards(self.diff(), before, after)

    def test_rekeyed_feature_is_not_a_loss(self):
        before, after = self.inventories()
        after["features"].append({**before["features"][0], "id": "new"})
        with self.assertRaisesRegex(MODULE.InvalidInput, "identity"):
            MODULE.build_cards(self.diff(), before, after)

    def test_loss_requires_one_measured_viewport(self):
        for index in range(4):
            for size in (None, "1200x900", "390x0"):
                diff = self.diff()
                before, after = self.inventories()
                identities = [diff["before"], diff["after"], before["identity"], after["identity"]]
                identities[index]["viewport"] = size
                with self.subTest(index=index, size=size), self.assertRaisesRegex(MODULE.InvalidInput, "viewport"):
                    MODULE.build_cards(diff, before, after)

    def test_viewport_binds_answer_and_later_proof(self):
        diff = self.diff()
        before, after = self.inventories()
        phone = MODULE.build_cards(diff, before, after)["cards"][0]
        for identity in (diff["before"], diff["after"], before["identity"], after["identity"]):
            identity["viewport"] = "1200x900"
        desktop = MODULE.build_cards(diff, before, after)["cards"][0]
        self.assertNotEqual(phone["subject_key"], desktop["subject_key"])
        before["identity"]["build"] = "sha256:" + "d" * 64
        answer = {"payload": {"subject_key": phone["subject_key"], "answer": "keep"}}
        with self.assertRaisesRegex(MODULE.InvalidInput, "viewport"):
            DISPOSITION.record_disposition(phone, answer, before)
        phone["finding"]["viewport"] = "1200x900"
        with self.assertRaisesRegex(MODULE.InvalidInput, "version"):
            DISPOSITION.record_disposition(phone, answer, before)

    def test_keep_round_trip_accepts_only_matching_bas_observation(self):
        before, after = self.inventories()
        card = MODULE.build_cards(self.diff(), before, after)["cards"][0]
        answer = {"payload": {"subject_key": card["subject_key"], "answer": "keep"}}
        # Current BAS emits observed rows and gaps, without complete/routes.
        later = self.inventories()[0]
        later["identity"]["build"] = "sha256:" + "d" * 64
        later["coverage"] = {"unobserved": [{"route": "/other", "kind": "menu"}]}
        row = later["features"][0]
        row["screenshot"] = "evidence/restored.png"
        result = DISPOSITION.record_disposition(card, answer, later)
        self.assertEqual("closed", result["state"])
        self.assertEqual("served-observation", result["evidence"]["proof_basis"])
        self.assertEqual(row["screenshot"], result["evidence"]["proof_screenshot"])
        for key, value in (("identity", "DifferentNav"), ("kind", "route"), ("route", "/elsewhere"), ("screenshot", "")):
            with self.subTest(key=key), self.assertRaises(MODULE.InvalidInput):
                DISPOSITION.record_disposition(card, answer, {**later, "features": [{**row, key: value}]})
        later["features"] = []
        for action in ("keep", "drop"):
            answer["payload"]["answer"] = action
            with self.subTest(action=action), self.assertRaisesRegex(MODULE.InvalidInput, "coverage"):
                DISPOSITION.record_disposition(card, answer, later)

    def test_rejects_ambiguous_inventory_rows_and_misdirected_cards(self):
        for which in (0, 1):
            inventories = self.inventories()
            inventories[which]["features"] += [{"id": "duplicate"}, {"id": "duplicate"}]
            with self.assertRaisesRegex(MODULE.InvalidInput, "repeats feature id"):
                MODULE.build_cards(self.diff(), *inventories)
        diff = self.diff()
        diff["cards"][0]["location"]["screen"] = "/elsewhere"
        with self.assertRaisesRegex(MODULE.InvalidInput, "served feature route"):
            MODULE.build_cards(diff, *self.inventories())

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

    def test_rejects_header_only_images_and_missing_captions(self):
        before, after = self.inventories()
        for field, value in (("image", "data:image/png;base64,iVBORw0KGgo="), ("alt", " ")):
            diff = self.diff()
            diff["cards"][0]["evidence"][0][field] = value
            with self.assertRaisesRegex(MODULE.InvalidInput, r"evidence\[0\]"):
                MODULE.build_cards(diff, before, after)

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
