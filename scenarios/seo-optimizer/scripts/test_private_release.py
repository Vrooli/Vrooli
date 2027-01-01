"""Exercise the release manifest against two otherwise identical responses."""
from email.message import Message
from pathlib import Path
from runpy import run_path
from unittest import TestCase

check_route = run_path(str(Path(__file__).with_name("check-private-release.py")))["check_route"]


class SectionRoute(TestCase):
    origin = "https://example.invalid"

    def get(self, path):
        headers = Message()
        headers["Content-Type"] = "text/html"
        body = f"""<base target="_self"><base href="{self.base}"><base href="/ignored">
        <title>Documents</title><meta name="robots" content="noindex">
        <meta name="description" content="Your files">
        <meta name="viewport" content="width=device-width">
        <a href="#files">Downloads</a><h2 id="files">Your downloads</h2>"""
        return 200, headers, body.encode()

    def test_first_base_sets_the_real_destination(self):
        page = "/en/download?lang=en"
        entry = {"path": page, "required_actions": [page + "#files"]}
        for self.base in ["/", "/en/download", page]:
            with self.subTest(base=self.base):
                result = check_route(self, entry, "preview", None, None)
                self.assertEqual(
                    result["failures"],
                    [] if self.base == page else ["required_action_link_missing"],
                )

    def test_recheck_rejects_wrong_document_despite_successful_http(self):
        gate = run_path(str(Path(__file__).with_name("audit-recheck.py")))["gate"]
        issue = "fragment_destination_mismatch"
        audit = {
            "status": "success",
            "technical_audit": {"status_code": 200, "viewport_declared": True},
            "issues": [{"code": issue}],
        }
        self.assertEqual(gate(audit, "public"), [issue])
