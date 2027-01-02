"""Offline setup must never ask for credentials or an operator ID."""
import sys
from playwright.sync_api import sync_playwright, expect


def check(port):
    calls = []

    def intercept(route):
        request = route.request
        method = request.url.split("?")[0].rsplit("/", 1)[-1]
        if "SurfaceCatalogService/List" in request.url:
            return route.fulfill(json={"sources": [{"ownerScenario": "device-control", "state": "unavailable"}]})
        if "OperatorSessionService/" in request.url or "DesktopSessionService/" in request.url:
            assert "x-portal-voice-session" not in request.headers
            calls.append(method)
            return route.abort()
        if request.method != "GET" or "authorization" in request.headers:
            return route.abort()
        return route.continue_()

    with sync_playwright() as engine:
        browser = engine.chromium.launch(channel="chrome")
        page = browser.new_page(service_workers="block", viewport={"width": 1440, "height": 960})
        page.set_default_timeout(8000)
        page.route("**/*", intercept)
        page.goto(f"http://localhost:{int(port)}/", wait_until="domcontentloaded")
        page.get_by_text("Set up desktop access", exact=True).click()
        expect(page.get_by_text("This desktop is offline.", exact=False)).to_be_visible()
        expect(page.locator("details").filter(has_text="Set up desktop access").locator('input[type=password]')).to_have_count(0)
        assert not calls, calls
        browser.close()
        print("Offline setup requests no account ID or credentials.")


if __name__ == "__main__":
    check(sys.argv[1])
