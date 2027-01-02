"""Run with Python Playwright and Chromium. No server or live data needed."""
import os
from pathlib import Path
from playwright.sync_api import sync_playwright, expect

studio = Path(__file__).resolve().parents[2]
html = (studio / "cli/templates/review-shell.html").read_text().replace("__WORK_TITLE__", "Print queue")
with sync_playwright() as playwright:
    browser = playwright.chromium.launch(executable_path=os.getenv("CHROMIUM"))
    page = browser.new_page()
    page.set_default_timeout(3500)
    errors = []
    page.on("pageerror", lambda error: (print(error), errors.append(str(error))))
    version = dict(label="v1", media="html", preview="/sample.html", regions=["topbar","sidebar","stage"],
                   findings=[], checks=[], metrics=None, feedback={}, status="in_review")
    work = dict(id="print", title="Print queue", versions=[version], primaryLabel="v1")
    def serve(route):
        path = route.request.url.split("studio.test/")[-1]
        if path == "api/v1/overview":
            route.fulfill(json={"works":{"print":work},"workOrder":["print"]})
        elif path == "sample.html":
            route.fulfill(content_type="text/html", body=html)
        else:
            file = Path(os.getenv("WEB_STUDIO_DIST", studio / "ui/dist")) / (path or "index.html")
            if file.is_file():
                route.fulfill(path=file)
            else:
                route.abort()
    page.route("**/*", serve)
    page.goto("http://studio.test/#/work/print/v1")
    preview = page.frame_locator("#previewFrame")
    bar = page.frame_locator("[data-shell-region=topbar]")
    notes = page.frame_locator("[data-shell-region=sidebar]")
    expect(page.locator('button[data-tab=shell]')).to_have_attribute("aria-selected", "true")
    expect(preview.locator(".topbar")).to_be_hidden()
    expect(preview.locator(".sidebar")).to_be_hidden()
    expect(bar.locator(".topbar")).to_be_visible()
    expect(page.locator("[data-shell-region=topbar].measured")).to_be_visible()
    bar.locator("[data-state=v1]").click(timeout=4000)
    expect(preview.locator("h1:visible")).to_have_text("Today")
    expect(preview.locator(".sidebar")).to_be_hidden()
    expect(notes.locator("b:visible")).to_have_text("One chronological list")
    preview.locator("input:visible").first.check()
    expect(notes.locator("small")).to_have_text("1 of 3 complete")
    page.locator('button[data-tab=feedback]').click()
    expect(preview.locator(".sidebar")).to_be_hidden()
    expect(preview.locator(".topbar")).to_be_hidden()
    page.locator('button[data-tab=shell]').click()
    expect(notes.locator("small")).to_have_text("1 of 3 complete")
    bar.locator("[data-state=v2]").click()
    expect(bar.locator("[aria-pressed=true]")).to_have_text("Focus")
    expect(notes.locator("b:visible")).to_have_text("Next deadline first")
    page.set_viewport_size({"width":390,"height":844})
    expect(notes.locator("b:visible")).to_have_text("Next deadline first")
    page.locator("button[data-pane=preview]").click()
    bar.locator("[data-state=v1]").click()
    expect(preview.locator("h1:visible")).to_have_text("Today")
    expect(preview.locator("input:visible").first).to_be_checked()
    page.goto("http://studio.test/sample.html")
    expect(page.locator(".sidebar")).to_be_visible()
    page.locator("[data-state=v1]").click()
    expect(page.locator("h1:visible")).to_have_text("Today")
    assert not errors, errors
    browser.close()
