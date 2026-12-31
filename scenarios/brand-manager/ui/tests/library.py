"""Catalog refresh and computed display colours must leave a discovery read-only."""
import os
import sys
from playwright.sync_api import expect, sync_playwright

base = sys.argv[1]

with sync_playwright() as automation:
    browser = automation.chromium.launch(executable_path=os.getenv("CHROMIUM_PATH"))
    page = browser.new_page(viewport={"width": 1280, "height": 850})
    page.set_default_timeout(10000)
    errors, writes = [], []
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.on("request", lambda req: writes.append(req.url)
            if req.method != "GET" and "/api/v1/workspace" in req.url else None)
    try:
        page.goto(base)
        page.wait_for_selector("html[data-ready]")
        assert page.evaluate("typeof openLibrary === 'undefined' && typeof brandRequest === 'undefined'")
        card = page.locator('[data-a="open:sample"]').first
        expect(card).to_be_visible()

        page.route("**/api/v1/catalog", lambda r: r.abort(), times=1)
        page.evaluate("window.dispatchEvent(new Event('focus'))")
        notice = page.locator("#libraryChanges")
        expect(notice).to_contain_text("App list may be out of date")
        expect(card).to_be_visible()
        notice.get_by_role("button", name="Retry").click()
        expect(notice).to_be_empty()

        page.reload()
        page.wait_for_selector("html[data-ready]")

        # A refresh can complete while the user has focus in library search.
        search = page.get_by_role("searchbox", name="Search brands and apps")
        search.focus()
        prior = search.element_handle()
        with page.expect_response("**/api/v1/catalog"):
            page.evaluate("window.dispatchEvent(new Event('focus'))")
        page.wait_for_function("field => !field.isConnected", arg=prior)
        expect(search).to_be_focused()
        search.fill("Garden")
        card.click()
        expect(page.locator("h1")).to_have_text("Garden Almanac")
        page.wait_for_function("""() => {
            const band = document.querySelector(".band");
            return band && band.style.getPropertyValue("--k").trim() !== "#20262e";
        }""")
        page.get_by_role("tab", name="Guide").click()
        expect(page.locator(".how")).not_to_have_attribute("aria-busy", "true")
        page.locator('main [data-a="go:library"]').first.click()
        expect(search).to_have_value("Garden")
        assert not writes, writes
        assert not page.request.get(base + "/api/v1/workspace").json()["brands"]
        assert not errors, errors
    except Exception:
        print(page.locator("body").inner_text()[-850:], writes, errors)
        raise
    finally:
        browser.close()
