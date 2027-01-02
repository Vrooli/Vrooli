import importlib.util
import json
from pathlib import Path
import unittest
from io import BytesIO
from unittest.mock import patch
from urllib.error import HTTPError

SCRIPT = Path(__file__).with_name("target-journey-verification.py")
spec = importlib.util.spec_from_file_location("target_verification", SCRIPT)
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


class Headers(dict):
    pass


class TargetVerificationTests(unittest.TestCase):
    def setUp(self):
        self.env = {"TG_DEPLOYMENT_ID": "dep-test", "TG_TARGET_KEY": "linux-x64",
                    "TG_HTTPS_ORIGIN": "https://example.invalid",
                    "TG_EXPECTED_S2C_RELEASE_DIGEST": "a" * 64,
                    "TG_EXPECTED_DEPLOYED_BUNDLE_SHA256": "b" * 64}

    def fake_fetch(self, routes):
        def fetch(url, method="GET", data=None):
            if url.endswith("PricingService/GetPricing"):
                return routes.get("pricing", (200, Headers({"Content-Type": "application/json"}), b'{"pricing":{"plans":[]}}'))
            if url.endswith("LandingConfigService/GetLandingConfig"):
                return routes.get("landing_config", (200, Headers({"Content-Type": "application/json"}), b'{"downloads":[]}'))
            path = "/" + url.split("/", 3)[3] if url.count("/") >= 3 else "/"
            result = routes.get(path)
            if result is None and path in ("/api/v1/entitlements", "/api/v1/admin/auth/delivery"):
                result = (401, Headers({"Content-Type": "application/json"}), b'{"error":"unauthorized"}')
            if result is None and path.startswith("/api/v1/downloads?"):
                result = routes.get("gated_download")
            if result is None:
                raise OSError("target unavailable")
            return result
        return fetch

    def routes(self):
        identity = json.dumps({"deployment_id": "dep-test", "release_digest": "a" * 64,
                               "bundle_sha256": "b" * 64, "operation_id": "op-1"}).encode()
        return {module.IDENTITY_PATH: (200, Headers({"Cache-Control": "no-store"}), identity),
                "/": (200, Headers({"Content-Type": "text/html"}), (SCRIPT.parent.parent / "ui/index.html").read_bytes()),
                "/admin/login": (200, Headers({"Content-Type": "text/html"}), b'<html><script src="/assets/app.js"></script></html>')}

    def test_anonymous_denial_is_a_real_probe_result(self):
        url = "https://example.invalid/api/v1/entitlements"
        with patch.object(module, "build_opener") as opener:
            opener.return_value.open.side_effect = HTTPError(url, 401, "Unauthorized", {}, BytesIO(b"denied"))
            status, _, body = module._get(url)
        self.assertEqual((401, b"denied"), (status, body))

    def test_target_identity_and_public_journeys_pass(self):
        evidence = module.verify(self.env, self.fake_fetch(self.routes()))
        self.assertEqual("passed", evidence["status"])
        self.assertEqual(8, len(evidence["checks"]))
        self.assertTrue(evidence["checks"][1]["served_sha256"])
        self.assertEqual("not_configured", evidence["checks"][-1]["status"])

    def test_enabled_entitlement_gated_download_is_probed_anonymously(self):
        routes = self.routes()
        routes["landing_config"] = (200, Headers({"Content-Type": "application/json"}),
                                     b'{"downloads":[{"appKey":"desktop","platforms":[{"platform":"linux","requiresEntitlement":true}]}]}')
        routes["gated_download"] = (401, Headers({"Content-Type": "application/json"}), b'{"error":"unauthorized"}')
        evidence = module.verify(self.env, self.fake_fetch(routes))
        self.assertEqual("passed", evidence["status"])
        probe = evidence["checks"][-1]
        self.assertTrue(probe["passed"])
        self.assertEqual("desktop", probe["app_key"])
        self.assertEqual("linux", probe["platform"])

    def test_gated_download_must_reject_anonymous_request(self):
        routes = self.routes()
        routes["landing_config"] = (200, Headers({"Content-Type": "application/json"}),
                                     b'{"downloads":[{"appKey":"desktop","platforms":[{"platform":"linux","requiresEntitlement":true}]}]}')
        routes["gated_download"] = (200, Headers({"Content-Type": "application/json"}), b'{"url":"private"}')
        evidence = module.verify(self.env, self.fake_fetch(routes))
        self.assertEqual("failed", evidence["status"])
        self.assertIn("download boundary", evidence["error"])

    def test_identity_mismatch_fails(self):
        routes = self.routes()
        routes[module.IDENTITY_PATH] = (200, Headers(), json.dumps({"deployment_id": "other", "release_digest": "a" * 64, "bundle_sha256": "b" * 64, "operation_id": "op-1"}).encode())
        result = module.verify(self.env, self.fake_fetch(routes))
        self.assertEqual("failed", result["status"])
        self.assertIn("deployment_id", result["error"])

    def test_broken_journey_fails_after_healthy_identity(self):
        routes = self.routes()
        routes["/"] = (200, Headers(), b"healthy API; broken product page")
        result = module.verify(self.env, self.fake_fetch(routes))
        self.assertEqual("failed", result["status"])
        self.assertTrue(result["checks"][0]["passed"])
        self.assertFalse(result["checks"][1]["passed"])

    def test_broken_public_commerce_fails(self):
        routes = self.routes()
        routes["pricing"] = (503, Headers(), b"unavailable")
        result = module.verify(self.env, self.fake_fetch(routes))
        self.assertEqual("failed", result["status"])
        self.assertFalse(result["checks"][-1]["passed"])

    def test_unavailable_target_and_missing_or_malformed_env_fail(self):
        self.assertEqual("failed", module.verify(self.env, lambda url: (_ for _ in ()).throw(OSError("offline")))["status"])
        self.assertIn("TG_DEPLOYMENT_ID", module.verify({}, lambda url: self.fail("must not fetch"))["error"])
        malformed = dict(self.env, TG_HTTPS_ORIGIN="http://example.invalid")
        self.assertIn("HTTPS origin", module.verify(malformed, lambda url: self.fail("must not fetch"))["error"])


if __name__ == "__main__":
    unittest.main()
