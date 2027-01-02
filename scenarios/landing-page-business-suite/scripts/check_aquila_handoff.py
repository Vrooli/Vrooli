"""Exercise the built app entirely offline. Invoked by TestPlacementBrowser."""
import json
import os
from pathlib import Path
import re
import sys
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright


DIST = Path(os.environ.get("LPBS_BROWSER_DIST") or (Path(__file__).resolve().parents[1] / "ui/dist")).resolve()
ORIGIN = "https://vrooli.com"
BASE = ORIGIN + "/apps/aquila"
QUERY = "?utm_source=youtube&utm_medium=organic_social&utm_campaign=aquila-first-customers&utm_content="


def verify(browser, fixtures, output, key, width, case):
    phone = width == 390
    ctx = browser.new_context(viewport={"width": width, "height": 900}, has_touch=phone,
                              is_mobile=phone, service_workers="block",
                              user_agent="Mozilla/5.0 (iPhone) AppleWebKit/605.1" if phone else "Mozilla/5.0 (X11; Linux x86_64) Chrome/132")
    if case == "refused":
        ctx.add_init_script("Object.defineProperty(navigator, 'globalPrivacyControl', {value: true})")
    page = ctx.new_page()
    page.set_default_timeout(10000)
    capture = dict(internal=case == "internal", events=[])
    errors = []
    page.on("pageerror", lambda e: errors.append(str(e)[:100]))
    page.on("console", lambda msg: errors.append(msg.text[:120]) if msg.type == "error" else None)

    def respond(route):
        req = route.request
        url = urlsplit(req.url)
        if url.hostname != "vrooli.com":
            route.abort()
        elif req.method == "GET" and url.path in ("/apps/aquila", "/download", "/checkout", "/"):
            detail = url.path == "/apps/aquila"
            config = fixtures["detail" if detail else "home"]
            payload = {"request": {"route": url.path if detail else "/", "variant": "", "locale": ""},
                       "config": config, "canonicalBaseUrl": ORIGIN}
            html = (DIST / "index.html").read_text()
            html = html.replace("<head>", '<head><base href="/">')
            html = html.replace("</head>", '<script type="application/json" id="lpbs-presentation-bootstrap">' +
                                json.dumps(payload).replace("<", "\\u003c") + '</script></head>')
            route.fulfill(content_type="text/html", body=html)
        elif url.path.endswith("/RecordPresentationExposure"):
            capture["exposure"] = req.post_data_json
            route.fulfill(json={"recorded": True})
        elif url.path.endswith("/TrackEvent"):
            capture["events"].append(req.post_data_json)
            route.fulfill(json={"success": True})
        elif url.path.endswith("/GetPricing"):
            route.fulfill(json={"pricing": fixtures["detail"]["pricing"]})
        elif url.path.endswith("/CreateCheckoutSession"):
            # Stop here. Replay this exact request through the seller with an
            # isolated local processor. No browser redirect to an outside host.
            capture["checkout"] = req.post_data_json
            route.fulfill(status=503, json={"code":"unavailable", "message":"Isolated checkout"})
        elif url.path.endswith("/GetLandingConfig"):
            detail = req.post_data_json.get("route") == "/apps/aquila"
            route.fulfill(json=fixtures["detail" if detail else "home"])
        elif req.method == "GET" and (file := (DIST / url.path.lstrip("/")).resolve()).is_relative_to(DIST) and file.is_file():
            route.fulfill(path=file)
        else:
            route.fulfill(status=401 if "auth" in url.path else 404, json={})

    ctx.route("**/*", respond)
    suffix = QUERY + key + "#web"
    if case == "stripped":
        suffix = "#web"
    elif case == "duplicate":
        suffix = QUERY + key + "&utm_content=" + key + "#web"
    elif case == "wrong-action":
        suffix = QUERY + key + "#tab"
    page.goto(BASE + suffix)
    receipt = dict(case=case, width=width, key=key, fragment=urlsplit(page.url).fragment)
    try:
        expect(page.locator("html")).to_have_attribute("data-capture-ready", "true")
        assert page.url == BASE + suffix
        if case == "wrong-action":
            tab = page.locator("#tab")
            decline = tab.get_by_role("button", name="Decline")
            expect(decline).to_be_in_viewport()
            decline.click()
            expect(tab.get_by_role("status")).to_contain_text("Nothing is shared")
            tab.get_by_role("button", name="Ask again").click()
            expect(decline).to_be_visible()
            tab.get_by_role("button").filter(has_not_text="Decline").first.click()
            expect(tab.get_by_role("status")).to_contain_text("shares nothing")
        elif case == "positive":
            scope = page.locator("#web")
            take = scope.get_by_role("button", name="Take control", exact=True)
            release = scope.get_by_role("button", name=re.compile("^Release"))
            expect(take).to_be_in_viewport(ratio=1)
            page.wait_for_timeout(450)
            take.tap() if phone else take.click()
            expect(release).to_be_visible()
            expect(release).to_be_enabled()
            expect(release).to_be_in_viewport(ratio=1)
            box = release.bounding_box()
            assert box and box["height"] >= 36 and box["width"] >= 44 and box["y"] >= 72, box
            receipt["release"] = box
            page.screenshot(path=output / f"{key}-{width}.png")
            release.tap() if phone else release.click()
            expect(take).to_be_visible()
            take.focus()
            take.press("Enter")
            expect(release).to_be_focused()
            release.press("Space")
            expect(take).to_be_focused()
            expect(take).to_be_in_viewport(ratio=1)
            receipt["cycles"] = 2
            expect(page.get_by_role("navigation", name="Price", exact=True)).to_contain_text("Sign in with a plan or trial")
            expect(page.locator("body")).not_to_contain_text("No sign-up")
        page.wait_for_timeout(350)
        actions = [e for e in capture["events"] if e.get("eventData", {}).get("element_type") == "sample_action"]
        if case == "positive":
            assert any(e["eventData"]["artifact_id"] == "browser_handoff" and e["utmContent"] == key for e in actions), (len(actions), errors)
            page.get_by_role("navigation", name="Price", exact=True).get_by_role("link", name=re.compile("Sign in with a plan or trial")).click()
            expect(page).to_have_url(ORIGIN + "/download#aquila")
            if phone:
                expect(page.get_by_role("button", name="Send to my computer")).to_be_visible()
                expect(page.locator("body")).to_contain_text("sign in with an active plan or trial")
                receipt["account"] = "phone handoff disclosed"
            else:
                for system in ["Windows", "macOS", "Linux"]:
                    page.get_by_role("radio", name=system).click()
                    expect(page.get_by_role("link", name="Sign in to download")).to_have_attribute("href", "/auth/login?next=%2Fdownload%23aquila")
                receipt["account"] = "three gated platforms return to Aquila"
            assert page.evaluate("JSON.parse(sessionStorage.metrics_campaign).utm_content") == key
        if case == "positive" and not phone and key == fixtures["checkout_key"]:
            page.go_back()
            price = page.get_by_role("navigation", name="Price", exact=True).locator('a[href="/checkout?price_id=price_aquila_fixture"]')
            with page.expect_request("**/CreateCheckoutSession"):
                price.click()
            page.wait_for_timeout(300)
            assert capture["checkout"]["utmContent"] == key
            assert capture["checkout"]["priceId"] == "price_aquila_fixture"
            assert capture["checkout"]["sessionId"] == actions[0]["sessionId"]
            assert capture["checkout"]["visitorId"] == actions[0]["visitorId"]
            receipt["checkout"] = "first visit preserved through installer page and checkout request"
        if case == "refused":
            assert not capture["events"] and "exposure" not in capture
        if case in ("stripped", "duplicate"):
            assert not any(e.get("utmContent") for e in capture["events"])
        if case == "wrong-action":
            assert any(e["eventData"]["artifact_id"] == "tab_decision" for e in actions)
        receipt["sampleEvents"] = len(actions)
        receipt["viewEvents"] = sum(e["eventType"] == "page_view" for e in capture["events"])
        print(json.dumps(receipt), flush=True)
        return capture, receipt
    except Exception:
        print(case, width, errors[:8], page.locator("body").inner_text()[:240], flush=True)
        page.screenshot(path=output / "failed.png")
        raise
    finally:
        ctx.close()


def main(tmp, output, *keys):
    tmp, output = Path(tmp), Path(output)
    fixtures = {name: json.loads((tmp / f"{name}.json").read_text()) for name in ["detail", "home"]}
    fixtures["checkout_key"] = keys[0]
    with sync_playwright() as p:
        browser = p.chromium.launch(channel="chrome")
        try:
            proofs = [verify(browser, fixtures, output, key, width, "positive") for key in keys for width in (390, 1280)]
            proofs += [verify(browser, fixtures, output, keys[0], 1280, case)
                       for case in ("internal", "stripped", "duplicate", "wrong-action", "refused")]
        finally:
            browser.close()
    (tmp / "captures.json").write_text(json.dumps([p[0] for p in proofs]))
    (output / "browser.json").write_text(json.dumps([p[1] for p in proofs], indent=2))


if __name__ == "__main__":
    main(*sys.argv[1:])
