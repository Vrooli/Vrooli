"""A healthy response alone cannot qualify the photo application."""
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest import TestCase

from check_running import check_assets, check_identity


class RunningBuildTest(TestCase):
    def setUp(self):
        self.ui = {"service": "image-tools", "status": "healthy", "readiness": True,
                   "build_identity": "sha256:abc", "start_operation_id": "startop-now"}
        self.api = dict(self.ui, service="image-tools-api")
        temp = TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.bundle = Path(temp.name)
        document = b'<head><script src="./main.js"></script></head><body><div id="root"></div></body>'
        (self.bundle / "index.html").write_bytes(document)
        (self.bundle / "main.js").write_bytes(b'const app = 42')
        self.served = {"/": document, "/main.js": b'const app = 42'}

    def verify(self):
        return check_assets(self.bundle, self.served.__getitem__, self.ui["build_identity"])

    def test_health_at_the_browser_address_is_a_failure(self):
        self.served["/"] = b'{"status":"healthy"}'
        with self.assertRaisesRegex(ValueError, "index.html"):
            self.verify()

    def test_runtime_injections_are_allowed_but_stale_javascript_is_not(self):
        self.served["/"] = self.served["/"].replace(
            b"<head>", b'<head>\n<base data-vrooli-base="injected" href="/">'
        ).replace(b"</head>", b'<script type="module" src="/__vrooli/experience/agent.js" '
                  b'data-vrooli-experience="1" data-build="sha256:abc"></script>\n</head>')
        self.assertEqual(set(self.verify()), {"index.html", "main.js"})
        self.served["/main.js"] = b'const app = 40'
        with self.assertRaisesRegex(ValueError, "main.js"):
            self.verify()

    def test_disagreeing_or_missing_health_receipts_stop_the_check(self):
        self.assertEqual(check_identity(self.ui, self.api), "sha256:abc")
        for change in ({"build_identity": ""}, {"build_identity": "sha256:old"},
                       {"start_operation_id": "other"}, {"readiness": False},
                       {"service": "image-tools"}):
            with self.subTest(change=change), self.assertRaises(ValueError):
                check_identity(self.ui, self.api | change)

    def test_another_runtime_cannot_claim_the_same_page(self):
        self.served["/"] += (b'<script type="module" src="/__vrooli/experience/agent.js" '
                             b'data-vrooli-experience="1" data-build="sha256:old"></script>\n')
        with self.assertRaisesRegex(ValueError, "another build"):
            self.verify()
