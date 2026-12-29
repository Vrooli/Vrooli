"""Run python3 test/password_layout.py after building ui. All data is synthetic."""

import os
import shutil
from pathlib import Path
from urllib.parse import urlparse

from playwright.sync_api import expect, sync_playwright

DIST = Path(os.getenv("UI_DIST", Path(__file__).resolve().parents[1] / "ui" / "dist")).resolve()
SITE = "http://localhost:4173/"


def serve(route):
    if not route.request.url.startswith(SITE):
        return route.abort()
    path = urlparse(route.request.url).path
    if path.startswith("/api/"):
        return route.fulfill(json=dict(status="unlocked", passphrase_configured=True, items=[],
                                       requests=[], pending_asks=0, active_grants=0, open_sessions=0))
    target = (DIST / path.lstrip("/")).resolve()
    if not target.is_relative_to(DIST):
        return route.abort()
    return route.fulfill(path=target if target.is_file() else DIST / "index.html")


def check_control(control):
    field = control.locator("input")
    toggle = control.get_by_role("button")
    field.fill("example-only")
    for step, kind in enumerate(("password", "text", "password")):
        expect(field).to_have_attribute("type", kind)
        expect(field).to_have_value("example-only")
        row = control.bounding_box()
        button = toggle.bounding_box()
        assert 44 <= button["width"] <= 48 and 44 <= button["height"] <= 48, button
        assert field.bounding_box()["width"] >= row["width"] - 52, row
        assert row["height"] <= 52, row
        if step < 2:
            toggle.click()


def journey(browser, width):
    page = browser.new_page(viewport=dict(width=width, height=740), has_touch=width < 600,
                            service_workers="block")
    page.route("**/*", serve)
    page.goto(SITE)
    page.get_by_text("Skip tour").click()
    page.get_by_role("button", name="Passwords", exact=True).click()
    page.get_by_role("button", name="New item").click()
    controls = page.locator("[data-rcl-password]")
    check_control(controls)
    page.get_by_role("dialog").get_by_role("combobox").select_option("card")
    expect(controls).to_have_count(2)
    for control in controls.all():
        check_control(control)
    page.close()
    print(width, "login and card controls passed")


if __name__ == "__main__":
    with sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=shutil.which("google-chrome"))
        try:
            for width in (320, 420, 1280):
                journey(browser, width)
        finally:
            browser.close()
