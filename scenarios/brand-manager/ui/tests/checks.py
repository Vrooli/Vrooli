"""Check a partial catalog and repair only reviewed metadata in a disposable app."""

import os
import sys

from playwright.sync_api import expect, sync_playwright


with sync_playwright() as automation:
    browser = automation.chromium.launch(executable_path=os.getenv("CHROMIUM_PATH"))
    page = browser.new_page(viewport={"width": 1360, "height": 880})
    page.set_default_timeout(8000)
    errors = []
    page.on("pageerror", lambda error: errors.append(str(error)))
    base = sys.argv[1]

    def click(action):
        page.locator(f'[data-a="{action}"]:visible').first.click()

    def answer():
        return page.request.get(base + "/api/v1/catalog/sample").json()["answers"]["name"]

    try:
        page.goto(base + "/#checks")
        page.wait_for_selector("html[data-ready]")
        expect(page.locator("main")).to_contain_text("Could not check 1 app")
        expect(page.locator("main")).to_contain_text("Release checks incomplete")
        click("askQ:ver")
        expect(page.get_by_role("dialog")).to_contain_text("No approved brand linked")
        page.get_by_role("dialog").locator('[data-a="res:sample"]').click()
        click("fix1:name")
        expect(page.get_by_role("dialog")).to_contain_text("ui/index.html")
        assert answer()["k"] == "w", "preview changed the page"
        click("acceptFix")
        expect(page.get_by_role("dialog")).not_to_be_visible()
        expect(page.locator("main")).to_contain_text("Shows its real name")
        assert answer()["k"] == ""
        click("notP:icon")
        click("muteGo:icon")
        expect(page.locator('[data-a="unmute:icon"]')).to_be_visible()
        page.set_viewport_size({"width": 390, "height": 844})
        page.reload()
        click("unmute:icon")
        expect(page.locator('[data-a="notP:icon"]')).to_be_visible()
        click("go:checks")
        page.route("**/api/v1/catalog", lambda route: route.abort(), times=1)
        click("runAll")
        expect(page.locator("main [role=alert]")).to_contain_text("Showing previous results")
        page.get_by_role("button", name="Retry checks").click()
        expect(page.locator("main [role=alert]")).not_to_be_visible()
        expect(page.locator('[data-a="res:sample"]')).to_be_visible()
        assert not errors, errors
    except Exception:
        print(page.locator("body").inner_text()[-1300:], errors)
        raise
    finally:
        browser.close()
