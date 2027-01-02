"""Check the experience contract and its executable browser-check links."""

import json
import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
EXPERIENCE = ROOT / "experience"
LINK = re.compile(r"(scripts/[\w./-]+\.py)::([A-Za-z_]\w*)")
ALLOWED_VIEWPORTS = {"mobile", "desktop", "wide"}


def load_pages():
    index = json.loads((EXPERIENCE / "index.json").read_text())
    return [json.loads((ROOT / "experience" / ref["path"]).read_text())
            for ref in index["pages"]]


def called_functions(path):
    source = (ROOT / path).read_text()
    return set(re.findall(r"^def ([A-Za-z_]\w*)\(", source, re.MULTILINE))


class ExperienceContractTest(unittest.TestCase):
    def setUp(self):
        self.pages = load_pages()

    def test_no_private_fixture_routes_or_queries(self):
        for page in self.pages:
            for state in page["states"]:
                setup = state.get("setup", {})
                route = setup.get("route", "")
                self.assertNotIn("fixture", route, f"{page['page']['id']}/{state['id']}")
                self.assertNotIn("fixture", setup.get("query", {}),
                                 f"{page['page']['id']}/{state['id']}")

    def test_machine_claims_have_deterministic_targets_and_supported_viewports(self):
        for page in self.pages:
            page_id = page["page"]["id"]
            states = {state["id"]: state for state in page["states"]}
            elements = {element["id"] for element in page["elements"]}
            bindings = page.get("bindings", {}).get("elements", {})
            for claim in page["claims"]:
                if claim["tier"] != "machine":
                    continue
                for state_id in claim.get("states", []):
                    self.assertIn(state_id, states, f"{page_id}/{claim['id']}")
                    if state_id != "default":
                        self.assertTrue(
                            states[state_id].get("setup"),
                            f"machine claim {page_id}/{claim['id']} needs setup for {state_id}",
                        )
                for viewport in claim.get("viewports", []):
                    self.assertIn(viewport, ALLOWED_VIEWPORTS,
                                  f"{page_id}/{claim['id']} uses {viewport}")
                for element_id in claim.get("elements", []):
                    self.assertIn(element_id, elements, f"{page_id}/{claim['id']}")
                    self.assertIn(element_id, bindings, f"{page_id}/{claim['id']}")

    def test_workflow_claims_link_executable_browser_checks(self):
        for page in self.pages:
            page_id = page["page"]["id"]
            for claim in page["claims"]:
                rationale = claim.get("rationale", "")
                links = LINK.findall(rationale)
                if claim["tier"] == "manual":
                    self.assertTrue(
                        links, f"manual claim {page_id}/{claim['id']} has no executable link"
                    )
                    for script, function in links:
                        self.assertTrue((ROOT / script).is_file(),
                                        f"{page_id}/{claim['id']} missing {script}")
                        self.assertIn(function, called_functions(script),
                                      f"{page_id}/{claim['id']} missing {script}::{function}")
                else:
                    for script, function in links:
                        self.assertTrue((ROOT / script).is_file(),
                                        f"{page_id}/{claim['id']} missing {script}")
                        self.assertIn(function, called_functions(script),
                                      f"{page_id}/{claim['id']} missing {script}::{function}")

    def test_bindings_use_registered_selector_ids(self):
        manifest = json.loads(
            (ROOT / "ui/src/consts/selectors.manifest.json").read_text()
        )
        registered = {entry["testId"] for entry in manifest["selectors"].values()}
        for page in self.pages:
            for element, binding in page.get("bindings", {}).get("elements", {}).items():
                if "testid" in binding:
                    self.assertIn(binding["testid"], registered,
                                  f"{page['page']['id']}/{element}")
                else:
                    self.assertTrue(binding.get("selector"),
                                    f"{page['page']['id']}/{element} has no binding")


if __name__ == "__main__":
    unittest.main()
