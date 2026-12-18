"""Exercise account permission setup without contacting an account or a desktop."""
from datetime import datetime, timedelta, timezone
import sys
from playwright.sync_api import sync_playwright, expect


def check(port):
    calls = []
    expiry = (datetime.now(timezone.utc) + timedelta(minutes=10)).isoformat()
    account = {"email": "fixture@example.test", "id": "fixture-user", "realm": "default"}
    tokens = {"accessToken": "initial", "refreshToken": "fixture-refresh", "accessTokenExpiresAt": expiry}
    desktop = {
        "ref": {"ownerScenario": "device-control", "surfaceId": "desktop", "target": {
            "ownerScenario": "vrooli-bridge", "resourceId": "fixture", "hostNodeId": "fixture"}},
        "kind": "SURFACE_KIND_DESKTOP", "displayLabel": "Fixture desktop", "desktopSessionId": "86",
    }

    def intercept(route):
        request = route.request
        method = request.url.split("?")[0].rsplit("/", 1)[-1]
        if "SurfaceCatalogService/List" in request.url:
            return route.fulfill(json={"surfaces": [desktop], "sources": [
                {"ownerScenario": "device-control", "state": "ready"}]})
        if "OperatorSessionService/" in request.url or "DesktopSessionService/" in request.url:
            calls.append(method)
            if method == "Login":
                return route.fulfill(json={"account": account, "tokens": tokens})
            if method == "EnableDeviceControl":
                assert request.post_data_json == {"accessToken": "initial"}
                return route.fulfill(json={"principalId": account["id"],
                    "scopes": ["device-control:read", "device-control:write"]})
            if method == "Refresh":
                return route.fulfill(json={"tokens": {**tokens, "accessToken": "renewed"}})
            if method == "ListAdmissions":
                assert request.headers["authorization"] == "Bearer renewed"
                return route.fulfill(content_type="application/json",body="{}")
            return route.abort()
        if request.method != "GET" or "authorization" in request.headers:
            return route.abort()
        return route.continue_()

    with sync_playwright() as engine:
        browser = engine.chromium.launch(channel="chrome")
        page = browser.new_page(service_workers="block", viewport={"width": 1440, "height": 960})
        page.set_default_timeout(6000)
        page.route("**/*", intercept)
        page.goto(f"http://localhost:{int(port)}/", wait_until="domcontentloaded")
        select = page.locator("#surface-selection")
        select.select_option(value=select.locator("option").filter(has_text="Fixture desktop").get_attribute("value"))
        panel = page.get_by_role("region", name="Desktop session")
        panel.locator('input[type=email]').fill(account["email"])
        panel.locator('input[type=password]').fill("fixture-password")
        panel.get_by_role("button", name="Sign in", exact=True).click()
        enable = panel.get_by_role("button", name="Enable Device Control", exact=True)
        expect(enable).to_be_visible()
        assert calls == ["Login"], calls
        enable.click()
        expect(panel.get_by_role("button", name="Request control")).to_be_enabled()
        assert calls == ["Login", "EnableDeviceControl", "Refresh", "ListAdmissions"], calls
        assert "fixture-user" not in panel.inner_text()
        browser.close()
        print("Explicit permission action refreshed account and checked admission without opening the desktop.")


if __name__ == "__main__":
    check(sys.argv[1])
