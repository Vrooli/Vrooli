"""Exercise Quality against isolated attribution and verdict data."""
import os
from pathlib import Path
from playwright.sync_api import sync_playwright, expect

dist = Path(os.getenv("WEB_STUDIO_DIST", Path(__file__).resolve().parents[1] / "dist"))
history = dict(agent="Agent", model="Research <model>", outcomes=[
    dict(workId="shop", label="v1", verdict="Promising", executionId="run-52"),
    dict(workId="shop", label="v2"),
])


def serve(route):
    path = route.request.url.split("studio.test/")[-1].split("#")[0]
    if path == "api/v1/overview":
        route.fulfill(json=dict(quality=dict(generators=[history])))
    elif path.startswith("api/v1/"):
        route.fulfill(json={})
    elif (dist / path).is_file():
        route.fulfill(path=dist / path)
    else:
        route.abort()


with sync_playwright() as pw:
    browser = pw.chromium.launch(executable_path=os.getenv("CHROMIUM"))
    page = browser.new_page()
    page.route("**/*", serve)
    page.goto("http://studio.test/library/index.html#quality")
    group = page.locator("details").filter(has_text="Research <model>")
    expect(group.locator("summary")).to_contain_text("1/2 reviewed")
    group.locator("summary").click()
    expect(group).to_contain_text("1 distinct work")
    expect(group).to_contain_text("Promising · run-52")
    expect(group).to_contain_text("Awaiting verdict")
    expect(group.locator("a").first).to_have_attribute("href", "../#/work/shop/v1")
    browser.close()
