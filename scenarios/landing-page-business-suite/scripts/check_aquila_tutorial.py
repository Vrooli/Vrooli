"""Exercise the built file viewer in Chrome without network access or real telemetry."""
import json
from pathlib import Path
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright


UI = Path(__file__).resolve().parents[1] / "ui"
PUBLIC = UI / "public"
MANIFEST = UI / "src/surfaces/public-landing/night/pieces.json"
FOLDER = json.loads(MANIFEST.read_text())["products"]["aquila"]["folder"]


def local_only(route):
    url = urlsplit(route.request.url)
    path = (PUBLIC / url.path.lstrip("/")).resolve()
    if url.hostname != "example.invalid":
        route.abort()
    elif url.path == "/":
        route.fulfill(content_type="text/html", body='<div id="sample"></div>')
    elif path.is_relative_to(PUBLIC) and path.is_file():
        route.fulfill(path=path)
    else:
        route.abort()


def check(page):
    page.route("**/*", local_only)
    page.goto("https://example.invalid/")
    page.add_script_tag(url=f"/pieces/{FOLDER}/aquila.js")
    page.evaluate("""async () => {
        window.selections = 0;
        const component = window.Pieces.aquila.mount(document.querySelector('#sample'),
          'files', {onCodeSelect: () => window.selections++}, {class: 'dark', 'data-theme': 'dark'});
        await component.ready;
    }""")
    button = page.get_by_role("button", name="retry.diff")
    expect(button).to_have_attribute("aria-pressed", "false")
    assert page.evaluate("window.selections") == 0
    button.click()
    expect(page.get_by_role("region", name="Change review")).to_contain_text("order.requestKey")
    assert page.evaluate("window.selections") == 1
    button.click()
    page.get_by_role("button", name="release-notes.md").click()
    assert page.evaluate("window.selections") == 1
    button.press("Enter")
    assert page.evaluate("window.selections") == 2


if __name__ == "__main__":
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(channel="chrome")
        for width in (1200, 390):
            with browser.new_context(viewport={"width": width, "height": 900}) as context:
                check(context.new_page())
                print(FOLDER, width, "passed")
        browser.close()
