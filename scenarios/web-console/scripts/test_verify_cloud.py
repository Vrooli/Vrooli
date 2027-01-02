import json
import unittest
from verify_cloud import verify


class Verification(unittest.TestCase):
    def setUp(self):
        self.env = {"TG_HTTPS_ORIGIN": "https://stage.example", "TG_DEPLOYMENT_ID": "d",
                    "TG_TARGET_KEY": "machine:server", "TG_EXPECTED_S2C_RELEASE_DIGEST": "a"*64,
                    "TG_EXPECTED_DEPLOYED_BUNDLE_SHA256": "b"*64}
        self.routes = {
            "/.well-known/vrooli/release": (200, {"Cache-Control": "no-store"}, json.dumps({
                "operation_id": "op", "deployment_id": "d", "release_digest": "a"*64,
                "bundle_sha256": "b"*64}).encode()),
            "/": (200, {}, b'<div id="root"><div class="wc-launch"></div></div><script type="module" src="./assets/main-eA9.js"></script>'),
            "/assets/main-eA9.js": (200, {"Content-Type": "application/javascript"}, b"mount()"),
            "/api/v1/health": (200, {}, b'{"status":"healthy"}'),
        }

    def fetch(self, url):
        self.assertTrue(url.startswith("https://stage.example/"))
        return self.routes[url.removeprefix("https://stage.example")]

    def test_serving_identity_entrypoint_module_and_health(self):
        self.assertEqual(verify(self.env, self.fetch)["status"], "passed")
        self.assertEqual(verify({**self.env, "TG_TARGET_KEY": ""}, self.fetch)["status"], "failed")
        self.assertEqual(verify({**self.env, "TG_EXPECTED_S2C_RELEASE_DIGEST": "c"*64}, self.fetch)["status"], "failed")
        for route in self.routes:
            original = self.routes[route]
            self.routes[route] = (200, {}, b"<html>")
            self.assertEqual(verify(self.env, self.fetch)["status"], "failed")
            self.routes[route] = original

    def test_no_redirect_or_credentialed_origin(self):
        for origin in ["https://user@stage.example", "https://stage.example/path", "http://stage.example"]:
            self.assertEqual(verify({**self.env, "TG_HTTPS_ORIGIN": origin}, self.fetch)["status"], "failed")
        self.routes["/"] = (302, {}, b"")
        self.assertEqual(verify(self.env, self.fetch)["status"], "failed")
