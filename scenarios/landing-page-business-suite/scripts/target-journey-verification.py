#!/usr/bin/env python3
"""Verify an admitted LPBS HTTPS target without credentials or mutations."""

import hashlib
import json
import os
from pathlib import Path
import re
import sys
from urllib.error import HTTPError, URLError
from urllib.parse import urlencode, urlsplit
from urllib.request import HTTPRedirectHandler, Request, build_opener

HEX64 = re.compile(r"^[0-9a-f]{64}$")
IDENTITY_PATH = "/.well-known/vrooli/release"


def _get(url, method="GET", data=None):
    request = Request(url, data=data, method=method, headers={"User-Agent": "test-genie-lpbs-target-verification/1", "Content-Type": "application/json"})
    class NoRedirect(HTTPRedirectHandler):
        def redirect_request(self, req, fp, code, msg, headers, newurl):
            return None
    try:
        response = build_opener(NoRedirect).open(request, timeout=15)
    except HTTPError as response:
        # Authorization failures are evidence for the negative customer probes.
        pass
    with response:
        return response.status, response.headers, response.read(4 * 1024 * 1024 + 1)


def verify(env=None, fetch=_get):
    env = os.environ if env is None else env
    required = ("TG_DEPLOYMENT_ID", "TG_TARGET_KEY", "TG_HTTPS_ORIGIN",
                "TG_EXPECTED_S2C_RELEASE_DIGEST", "TG_EXPECTED_DEPLOYED_BUNDLE_SHA256")
    missing = [key for key in required if not env.get(key, "").strip()]
    evidence = {"suite": "landing-page-business-suite/target-journey-verification",
                "status": "failed", "checks": [], "target": {}}
    if missing:
        evidence["error"] = "missing required target binding: " + ", ".join(missing)
        return evidence
    origin = env["TG_HTTPS_ORIGIN"].rstrip("/")
    parsed = urlsplit(origin)
    if parsed.scheme != "https" or not parsed.hostname or parsed.username or parsed.password or parsed.path not in ("", "/") or parsed.query or parsed.fragment:
        evidence["error"] = "TG_HTTPS_ORIGIN must be an HTTPS origin without credentials, path, query, or fragment"
        return evidence
    expected_release = env["TG_EXPECTED_S2C_RELEASE_DIGEST"].removeprefix("sha256:")
    expected_bundle = env["TG_EXPECTED_DEPLOYED_BUNDLE_SHA256"].removeprefix("sha256:")
    if not HEX64.fullmatch(expected_release) or not HEX64.fullmatch(expected_bundle):
        evidence["error"] = "expected release and bundle identities must be 64-character SHA-256 digests"
        return evidence
    evidence["target"] = {"deployment_id": env["TG_DEPLOYMENT_ID"], "target_key": env["TG_TARGET_KEY"],
                          "origin": origin, "expected_release_digest": expected_release,
                          "expected_bundle_sha256": expected_bundle}
    try:
        status, headers, body = fetch(origin + IDENTITY_PATH)
        if status != 200 or len(body) > 4 * 1024 * 1024:
            raise ValueError(f"public release identity returned status {status} or exceeded size limit")
        identity = json.loads(body)
        if not isinstance(identity, dict):
            raise ValueError("public release identity is not a JSON object")
        observed = {key: str(identity.get(key, "")) for key in ("deployment_id", "release_digest", "bundle_sha256", "operation_id")}
        mismatches = []
        if observed["deployment_id"] != env["TG_DEPLOYMENT_ID"]:
            mismatches.append("deployment_id")
        if observed["release_digest"].removeprefix("sha256:") != expected_release:
            mismatches.append("release_digest")
        if observed["bundle_sha256"].removeprefix("sha256:") != expected_bundle:
            mismatches.append("bundle_sha256")
        if not observed["operation_id"].strip():
            mismatches.append("operation_id missing")
        if "no-store" not in headers.get("Cache-Control", "").lower():
            mismatches.append("Cache-Control missing no-store")
        if mismatches:
            raise ValueError("public release identity mismatch: " + ", ".join(mismatches))
        evidence["checks"].append({"name": "public_release_identity", "passed": True,
                                   "identity": observed, "response_sha256": hashlib.sha256(body).hexdigest(),
                                   "cache_control": headers.get("Cache-Control", "")})

        # Exercise actual customer-facing routes without credentials or writes.
        # These are deliberately distinct from API health: broken serving fails.
        for name, path, markers in (
            ("public_landing_page", "/", (b"Silent Founder OS", b"<html")),
            ("public_admin_sign_in_entry", "/admin/login", (b"<html", b"/assets/")),
        ):
            route_status, route_headers, route_body = fetch(origin + path)
            passed = route_status == 200 and len(route_body) <= 4 * 1024 * 1024 and all(marker.lower() in route_body.lower() for marker in markers)
            evidence["checks"].append({"name": name, "passed": passed, "path": path,
                                       "status": route_status, "served_bytes": len(route_body),
                                       "served_sha256": hashlib.sha256(route_body).hexdigest(),
                                       "content_type": route_headers.get("Content-Type", "")})
            if not passed:
                raise ValueError(f"customer-facing journey probe failed: {name}")
        # Pricing is the source-defined, anonymous commerce read path. This
        # exercises the public Connect contract without creating an account,
        # order, payment, or subscription.
        status, headers, body = fetch(origin + "/landing_page_business_suite.v1.PricingService/GetPricing", "POST", b"{}")
        try:
            pricing = json.loads(body)
        except (ValueError, json.JSONDecodeError):
            pricing = None
        passed = status == 200 and isinstance(pricing, dict) and bool(pricing.get("pricing"))
        evidence["checks"].append({"name": "public_commerce_catalog", "passed": passed,
                                   "status": status, "served_bytes": len(body),
                                   "served_sha256": hashlib.sha256(body).hexdigest(),
                                   "content_type": headers.get("Content-Type", "")})
        if not passed:
            raise ValueError("public commerce catalog journey probe failed")

        # Read the same anonymous aggregate catalog used by the landing page.
        # It is the source of truth for which private download gates are enabled
        # on this target; never guess app/platform names or fetch artifact URLs.
        status, headers, body = fetch(
            origin + "/landing_page_business_suite.v1.LandingConfigService/GetLandingConfig",
            "POST", b'{"route":"/","locale":"en"}')
        try:
            landing_config = json.loads(body)
        except (ValueError, json.JSONDecodeError):
            landing_config = None
        passed = status == 200 and isinstance(landing_config, dict) and isinstance(landing_config.get("downloads"), list)
        evidence["checks"].append({"name": "public_landing_catalog", "passed": passed,
                                   "status": status, "served_bytes": len(body),
                                   "served_sha256": hashlib.sha256(body).hexdigest(),
                                   "content_type": headers.get("Content-Type", "")})
        if not passed:
            raise ValueError("public landing catalog journey probe failed")

        # Protected account reads prove the anonymous customer boundary without
        # creating an account, session, order, or entitlement.
        status, headers, body = fetch(origin + "/api/v1/entitlements")
        passed = status == 401
        evidence["checks"].append({"name": "anonymous_customer_entitlements_denied", "passed": passed,
                                   "status": status, "served_bytes": len(body),
                                   "served_sha256": hashlib.sha256(body).hexdigest(),
                                   "content_type": headers.get("Content-Type", "")})
        if not passed:
            raise ValueError("anonymous customer entitlement boundary probe failed")

        status, headers, body = fetch(origin + "/api/v1/admin/auth/delivery")
        passed = status == 401
        evidence["checks"].append({"name": "anonymous_admin_delivery_report_denied", "passed": passed,
                                   "status": status, "served_bytes": len(body),
                                   "served_sha256": hashlib.sha256(body).hexdigest(),
                                   "content_type": headers.get("Content-Type", "")})
        if not passed:
            raise ValueError("anonymous admin access boundary probe failed")

        gated_assets = []
        for app in landing_config["downloads"]:
            if not isinstance(app, dict) or not isinstance(app.get("platforms"), list):
                continue
            for asset in app["platforms"]:
                if isinstance(asset, dict) and asset.get("requiresEntitlement") is True:
                    app_key, platform = app.get("appKey"), asset.get("platform")
                    if isinstance(app_key, str) and app_key and isinstance(platform, str) and platform:
                        gated_assets.append((app_key, platform))
        if gated_assets:
            app_key, platform = sorted(gated_assets)[0]
            path = "/api/v1/downloads?" + urlencode({"app": app_key, "platform": platform})
            status, headers, body = fetch(origin + path)
            passed = status == 401
            evidence["checks"].append({"name": "anonymous_entitlement_gated_download_denied", "passed": passed,
                                       "app_key": app_key, "platform": platform, "status": status,
                                       "served_bytes": len(body), "served_sha256": hashlib.sha256(body).hexdigest(),
                                       "content_type": headers.get("Content-Type", "")})
            if not passed:
                raise ValueError("anonymous entitlement-gated download boundary probe failed")
        else:
            evidence["checks"].append({"name": "anonymous_entitlement_gated_download_denied",
                                       "passed": True, "status": "not_configured",
                                       "reason": "public catalog contains no enabled entitlement-gated download"})
        evidence["status"] = "passed"
    except (HTTPError, URLError, TimeoutError, OSError, ValueError, json.JSONDecodeError) as exc:
        evidence["error"] = str(exc)
    return evidence


def main():
    if len(sys.argv) != 2:
        print("usage: target-journey-verification.py <private-output-directory>", file=sys.stderr)
        return 2
    output = Path(sys.argv[1])
    output.mkdir(parents=True, exist_ok=True)
    result = verify()
    (output / "target-journey-verification.json").write_text(json.dumps(result, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({"suite": result["suite"], "status": result["status"], "checks": len(result["checks"]), "error": result.get("error", "")}))
    return 0 if result["status"] == "passed" else 1


if __name__ == "__main__":
    raise SystemExit(main())
