"""Exercise the home controls against an isolated, empty install."""
import os
from pathlib import Path
import requests
from browser import CHROME, URL, API, page_for, ready, sync_playwright

ARTIFACTS = os.environ.get("IMAGE_TOOLS_TEST_SHOTS")


def check(page, layout, name):
    page.wait_for_timeout(180)
    page.evaluate("document.fonts.ready")
    if ARTIFACTS:
        dest = Path(ARTIFACTS)
        dest.mkdir(parents=True, exist_ok=True)
        page.screenshot(path=dest / f"{layout}-{name}.png")
    errors = page.get_by_role("alert").all_text_contents()
    assert not errors, (name, errors)
    overflow = page.evaluate("""[...document.querySelectorAll('body,.main,.scroll,.ht-row,.ht-tool,.ht-actions,.ht-model,.ht-tools .sw3')]
        .filter(e => e.clientWidth && e.scrollWidth > e.clientWidth+2)
        .slice(0,5).map(e => [e.className,e.clientWidth,e.scrollWidth,e.innerText.slice(0,45)])""")
    assert not overflow, (name, overflow)
    print(layout, name, "ok", flush=True)


def localized(page, language):
    page.goto(URL + "/settings")
    page.get_by_role("button", name="Night", exact=True).click()
    page.get_by_role("button", name="Larger", exact=True).click()
    page.get_by_role("button", name="日本語" if language == "ja" else "العربية", exact=True).click()
    page.locator(f"html[lang={language}] .app[data-theme=night]").wait_for()
    assert page.locator("html").get_attribute("dir") == ("rtl" if language == "ar" else "ltr")
    page.set_viewport_size({"width": 320, "height": 700})
    for path, content in [("settings",".ht-settings"), ("rules",".ht-verdict h2"), ("toolkit",".ht-tool")]:
        page.goto(URL + "/" + path)
        page.locator(content).first.wait_for()
        assert page.locator("html").get_attribute("lang") == language
        assert not page.get_by_role("button", name="Add an app", exact=True).count()
        check(page, language, path)


def visit(page, phone):
    layout = "phone" if phone else "wide"
    button = lambda name: page.get_by_role("button", name=name, exact=True)
    heading = lambda name: page.get_by_role("heading", name=name, exact=True)
    group = lambda name: page.get_by_role("group", name=name, exact=True)
    page.goto(URL + "/toolkit")
    search = page.get_by_role("searchbox")
    search.wait_for()
    page.locator(".ht-tool").first.wait_for()
    check(page, layout, "0-kit")
    search.fill("text_to_image")
    page.locator(".ht-tool").first.click()
    button("Start a new picture").wait_for()
    page.keyboard.press("Escape")
    search.fill("")
    button("Models").click()
    page.get_by_role("combobox").first.wait_for()
    page.get_by_role("meter").wait_for()
    check(page, layout, "1-kitmodels")
    warnings = page.get_by_role("switch", name="Tell me when space runs short")
    assert warnings.is_checked()
    warnings.click()
    page.reload()
    warnings.wait_for()
    assert not warnings.is_checked()
    warnings.click()
    search.fill("isnet-general-use")
    button("Get").first.click()
    dialog = page.get_by_role("dialog")
    dialog.get_by_text("Extra space for Python on first use").wait_for(timeout=4000)
    assert "5.3 GB" in dialog.inner_text()
    assert dialog.get_by_role("button", name="Get", exact=True).is_enabled()
    page.keyboard.press("Escape")
    dialog.wait_for(state="hidden")
    search.fill("")
    page.wait_for_function("!new URLSearchParams(location.search).has('q')")
    page.get_by_role("combobox").first.select_option("text_to_image")
    page.wait_for_function("new URLSearchParams(location.search).get('operation') === 'text_to_image'")
    page.locator(".ht-model").first.wait_for()
    page.get_by_role("link", name="Which one is better?").click()
    heading("Two local models are needed").wait_for()
    check(page, layout, "7-tryout")
    page.goto(URL + "/toolkit?tab=learned")
    heading("People and pets").wait_for()
    check(page, layout, "2-learned")
    page.locator(".ht-styles button").first.click()
    page.get_by_label("Folder name").fill("Covers-" + layout)
    button("Move to folder").click()
    page.get_by_role("dialog").wait_for(state="hidden")
    page.reload()
    page.get_by_role("combobox", name="Folders").select_option("Covers-" + layout)
    page.locator(".ht-styles button").first.wait_for()
    button("Your tools").click()
    button("Use it").first.wait_for()
    page.goto(URL + "/computer")
    heading("Spending").wait_for()
    page.get_by_text("CPU cores").wait_for()
    page.get_by_role("meter").wait_for()
    check(page, layout, "3-machine")
    group("Never spend more than").get_by_role("button", name="$10", exact=True).click()
    page.get_by_role("spinbutton").fill("0")
    button("Apply").click()
    page.get_by_role("dialog").wait_for(state="hidden")
    assert button("Nothing").get_attribute("aria-pressed") == "true"
    page.goto(URL + "/activity")
    button("Pause").wait_for()
    check(page, layout, "4-activity")
    button("Pause").click()
    button("Carry on").click()
    button("Pause").wait_for()
    page.goto(URL + "/settings")
    button("Add an app").wait_for()
    check(page, layout, "5-settings")
    button("Add an app").click()
    app = "sample-" + layout
    page.get_by_label("App ID").fill(app)
    page.get_by_role("switch", name="Sell the result").click()
    button("Apply").click()
    page.get_by_text(app).wait_for()
    page.reload()
    page.get_by_text(app).wait_for()
    button("What it may do").last.click()
    page.get_by_role("link", name="Try these rules").click()
    heading("It goes ahead").wait_for()
    check(page, layout, "6-rules")
    group("The model’s maker allows selling").get_by_role("button", name="No", exact=True).click()
    heading("It is not made").wait_for()
    button("Reset example").click()
    heading("It goes ahead").wait_for()
    page.goto(URL + "/settings")
    button("What it may do").last.click()
    button("Remove profile").click()
    page.get_by_role("dialog").wait_for(state="hidden")
    page.get_by_text(app).wait_for(state="hidden")


ready()
library = requests.post(API + "/library/libraries", json={"name": "Teapots", "timezone": "UTC"}, timeout=5)
library.raise_for_status()
with sync_playwright() as playwright:
    browser = playwright.chromium.launch(executable_path=CHROME)
    try:
        for phone in (False, True):
            page = page_for(browser, phone)
            errors = []
            page.on("pageerror", lambda exc: errors.append(str(exc)))
            try:
                visit(page, phone)
                localized(page, "ar" if phone else "ja")
                assert not errors, errors
            except Exception:
                print(page.locator("body").inner_text()[:600])
                raise
            finally:
                page.context.close()
    finally:
        browser.close()
