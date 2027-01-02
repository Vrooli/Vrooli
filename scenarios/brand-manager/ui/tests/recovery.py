"""Recovery contract against a disposable workspace, in two independent tabs."""
import json
import os
from pathlib import Path
import sys
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

base = sys.argv[1]
errors = []


def editor(browser, width):
    page = browser.new_page(viewport={"width": width, "height": 780})
    page.on("pageerror", lambda e: errors.append(str(e)))
    page.set_default_timeout(9000)
    return page


def click(page, name):
    page.locator(f'[data-a="{name}"]:visible').first.click()


def save_image(page, name):
    if directory := os.getenv("BRAND_RECOVERY_IMAGES"):
        page.screenshot(path=Path(directory) / f"{name}.png")


def receipt(page):
    with page.expect_download() as result:
        click(page, "downloadEdits")
    return json.loads(result.value.path().read_text())


def expect_usable(page):
    expect(page.locator("#save-notice [role=alert]")).to_be_visible()
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
    assert page.locator("main").bounding_box()["height"] > 200
    for control in page.locator("#save-notice button").all():
        expect(control).to_be_in_viewport()


with sync_playwright() as automation:
    browser = automation.chromium.launch(executable_path=os.getenv("CHROMIUM_PATH"))
    desktop = editor(browser, 1320)
    desktop.route("**/api/v1/workspace", lambda r: r.fulfill(
        status=200, content_type="text/html", body="<html>proxy diagnostics</html>"
    ), times=1)
    desktop.goto(base)
    expect(desktop.locator("main")).to_contain_text("unreadable response")
    expect(desktop.locator("main")).not_to_contain_text("proxy diagnostics")
    save_image(desktop, "load-error")
    desktop.locator("main button").click()
    desktop.wait_for_selector("html[data-ready]")

    # The first draft fails to write. The user must be able to keep working,
    # export a copy and retry without recreating the brand.
    desktop.route("**/api/v1/workspace/brands/*", lambda r: r.fulfill(
        status=507, json={"code":"storage_full","message":"Free up library space."}
    ), times=1)
    click(desktop, "go:new")
    click(desktop, "door:idea")
    desktop.locator("#nn").fill("Pine Row")
    desktop.locator("#nw").fill("An independent press")
    click(desktop, "mkBlank")
    expect_usable(desktop)
    save_image(desktop, "save-error")
    assert desktop.request.get(base + "/api/v1/workspace").json()["brands"] == []
    click(desktop, "tab:guide")
    click(desktop, "gm:edit")
    desktop.locator('[data-v="say"]').fill("Use short headings.")
    copy = receipt(desktop)
    assert len(copy["brands"]) == 1
    assert copy["brands"][0]["voice"]["say"] == "Use short headings."
    click(desktop, "retrySave")
    expect(desktop.locator("#save-notice")).to_have_text("Saved")
    desktop.reload()
    click(desktop, "gm:edit")
    expect(desktop.locator('[data-v="say"]')).to_have_value("Use short headings.")
    click(desktop, "shareG")
    click(desktop, "guideLink")
    desktop.wait_for_selector("#guide-url, #d [role=alert]")
    assert desktop.locator("#guide-url").count(), desktop.locator("#d").inner_text()
    link = desktop.locator("#guide-url").inner_text()
    assert urlsplit(link).netloc == urlsplit(base).netloc
    response = desktop.request.get(link)
    assert response.status == 200 and "Use short headings." in response.text()
    click(desktop, "closeD")

    # The mobile editor opens the same revision. A concurrent edit must be
    # preserved on disk and the rejected local change must remain exportable.
    phone = editor(browser, 390)
    phone.goto(desktop.url)
    click(phone, "gm:edit")
    desktop.locator('[data-v="say"]').fill("Desktop revision")
    expect(desktop.locator("#save-notice")).to_have_text("Saved")
    phone.locator('[data-v="say"]').fill("Phone revision")
    expect_usable(phone)
    expect(phone.locator("[data-a=retrySave]")).to_have_count(0)
    save_image(phone, "conflict")
    assert receipt(phone)["brands"][0]["voice"]["say"] == "Phone revision"
    assert desktop.request.get(base + "/api/v1/workspace").json()["brands"][0]["voice"]["say"] == "Desktop revision"
    phone.close()

    # Exercise the real theme preference and persisted document.
    desktop.goto(base + "/#settings/look")
    click(desktop, "thm:dark")
    expect(desktop.locator("html")).to_have_attribute("data-theme","dark")
    expect(desktop.locator("#save-notice")).to_have_text("Saved")
    desktop.reload()
    expect(desktop.locator("html")).to_have_attribute("data-theme","dark")
    click(desktop,"thm:light")
    expect(desktop.locator("html")).to_have_attribute("data-theme","light")
    expect(desktop.locator("#save-notice")).to_have_text("Saved")

    # The server commits, but an intermediary loses the response. Do not
    # classify this as unsaved or immediately submit the same operation again.
    writes = []
    def lose_receipt(route):
        writes.append(route.request.method)
        result = route.fetch()
        assert result.status == 200 and result.json()["saved"]
        route.abort("connectionreset")

    desktop.route("**/api/v1/workspace/settings", lose_receipt)
    click(desktop, "thm:dark")
    expect(desktop.locator("#save-notice")).to_contain_text("Save unconfirmed")
    expect(desktop.locator("[data-a=retrySave]")).to_have_count(0)
    save_image(desktop, "unconfirmed")
    with desktop.expect_popup() as saved:
        desktop.get_by_role("link", name="Open saved copy").click()
    expect(saved.value.locator("html")).to_have_attribute("data-theme","dark")
    saved.value.close()
    assert receipt(desktop)["settings"]["theme"] == "dark"
    assert writes == ["PUT"]
    assert not errors, errors
    browser.close()
