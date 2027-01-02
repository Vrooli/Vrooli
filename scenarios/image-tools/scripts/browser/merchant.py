"""Serve the compiled shop's checkout, confirmation and account components.

Commerce responses are serialized by the isolated LPBS integration test.
Only the buyer session, provider redirect and site branding are stand-ins.
"""
import json
import os
import re
import time
from pathlib import Path
from urllib.parse import urlsplit

from browser import URL
from studio import press, shot

ORIGIN = os.environ["IMAGE_TOOLS_TEST_SHOP"]
FILES = Path(os.environ["IMAGE_TOOLS_TEST_LICENSES"])
BUNDLE = Path(os.environ["IMAGE_TOOLS_TEST_SHOP_UI"])


def capture(page, state):
    shot(page, state)
    # The external checkout and desktop record in separate tabs. Keep
    # transitions legible and index the raw clips for comparison.
    if page.video:
        print("Recorded", Path(page.video.path()).name, state, round(time.monotonic(), 3), flush=True)
        page.wait_for_timeout(1250)


class Merchant:
    def __init__(self, page):
        self.checkouts = []
        self.calls = []
        self.third_party = []
        page.context.route(re.compile("^(?!" + re.escape(URL) + "/)https?://"), self.route)

    def route(self, route):
        url = route.request.url
        if url.startswith("https://fonts.googleapis.com/"):
            return route.fulfill(body="", content_type="text/css")
        if url == "https://checkout.stripe.test/cs_house":
            dest = "cancelUrl" if len(self.checkouts) == 1 else "successUrl"
            target = self.checkouts[-1][dest].replace("{CHECKOUT_SESSION_ID}", "cs_house")
            assert target.startswith(ORIGIN + "/")
            return route.fulfill(content_type="text/html", body=f'<a href="{target}">Return from provider</a>')
        if not url.startswith(ORIGIN + "/"):
            self.third_party.append(urlsplit(url).hostname)
            return route.abort()
        path = urlsplit(url).path
        self.calls.append(path)
        if path in ("/checkout", "/thank-you", "/account"):
            return route.fulfill(path=BUNDLE / "index.html")
        static = (BUNDLE / path.lstrip("/")).resolve()
        if static.is_relative_to(BUNDLE) and static.is_file():
            return route.fulfill(path=static)
        if path.endswith("/auth/me"):
            return route.fulfill(json={"user": {"id": "home-account", "email": "house@example.test",
                                                "email_verified": True, "created_at": "2026-01-01T00:00:00Z"}})
        if path.endswith("/GetLandingConfig"):
            return route.fulfill(json={"presentation": {"diagnostics": {"resolvedVariant": "control"}}})
        if path.endswith("/GetPublicBranding"):
            return route.fulfill(json={"siteName": "Vrooli"})
        if path.endswith("/CreateCheckoutSession"):
            payload = route.request.post_data_json
            assert payload["priceId"] == "price_family" and payload["sessionKind"] == "SESSION_KIND_HOUSEHOLD_LICENSE"
            self.checkouts.append(payload)
        receipt = {"GetPricing": "pricing", "CreateCheckoutSession": "checkout", "GetEntitlements": "account",
                   "GetHouseholdLicense": "license"}.get(path.split("/")[-1])
        return route.fulfill(json=json.loads((FILES / receipt).read_text()) if receipt else {})

    def checkout(self, page, touch=False):
        assert not self.calls
        page.context.add_cookies([{"url": ORIGIN, "name": "lpbs_session_hint", "value": "1"}])
        with page.context.expect_page() as opened:
            link = page.get_by_role("link", name="Review purchase")
            link.tap() if touch else link.press("Enter")
        shop = opened.value
        shop.on("pageerror", lambda error: print("Shop error", error, flush=True))
        try:
            shop.get_by_role("heading", name="Review your household license").wait_for(timeout=10000)
            shop.get_by_text("Stripe test mode · Image Tools", exact=True).wait_for()
            assert shop.evaluate("window.opener === null && !document.referrer")
            assert shop.evaluate("document.documentElement.scrollWidth <= innerWidth + 1")
            assert not self.checkouts
            capture(shop, "shop-review")
            press(shop, "Continue to Stripe")
            shop.get_by_text("Return from provider").click()
            shop.get_by_role("heading", name="Checkout cancelled").wait_for(timeout=8000)
            assert len(self.checkouts) == 1
            capture(shop, "shop-cancel")
            press(shop, "Continue to Stripe")
            shop.get_by_text("Return from provider").click()
            shop.get_by_role("heading", name="Collect your household license").wait_for(timeout=8000)
            assert shop.evaluate("document.documentElement.scrollWidth <= innerWidth + 1")
            assert len(self.checkouts) == 2
            capture(shop, "shop-return")
            shop.get_by_role("link", name="Find my license").click()
            shop.get_by_role("button", name="Save license").wait_for(timeout=8000)
            assert shop.evaluate("document.documentElement.scrollWidth <= innerWidth + 1")
            shop.get_by_text("Image Tools does not use Vrooli credits.", exact=True).wait_for()
            assert "every app" not in shop.locator("body").inner_text()
            capture(shop, "shop-account")
            with shop.expect_download() as download:
                press(shop, "Save license")
            assert download.value.suggested_filename == "image-tools.vrooli-license"
            assert download.value.path().read_bytes() == (FILES / "purchase").read_bytes()
            assert not self.third_party, self.third_party
        except Exception:
            print("Shop state", shop.url, shop.locator("body").inner_text()[:800], self.calls[-12:], flush=True)
            shot(shop, "shop-error")
            raise
        finally:
            shop.close()
            page.bring_to_front()
