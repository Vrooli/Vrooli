"""Check model setup in an isolated, empty installation from make browser-test."""
import os
from pathlib import Path

import requests

from browser import API, CHROME, URL, page_for, ready, sync_playwright

SHOTS = os.environ.get("IMAGE_TOOLS_TEST_SHOTS")
MODELS = URL + "/toolkit?tab=models"
BUILTIN = MODELS + "&operation=object_removal&model=mask-fill"


def has_override():
    endpoint = URL + "/vrooli.image_tools.v1.models.ModelsService/ListDefaults"
    response = requests.post(endpoint, json={}, timeout=5)
    response.raise_for_status()
    return any(
        entry["operation"] == "object_removal"
        and entry.get("source") != "seed"
        and entry.get("modelId") == "mask-fill"
        for entry in response.json().get("defaults", [])
    )


def capture(page, name):
    if SHOTS:
        dest = Path(SHOTS)
        dest.mkdir(parents=True, exist_ok=True)
        page.screenshot(path=dest / f"{name}.png")


def check(page, layout, name, *, expect_error=False):
    page.wait_for_timeout(325)
    page.evaluate("document.fonts.ready")
    capture(page, f"{layout}-{name}")
    overflow = page.evaluate("""[...document.querySelectorAll(
        'body,.main,.scroll,.ht-model,.ht-tools .sw3,.ht-row,.ht-tools,.ht-actions,.ht-preparation,.ht-stat,.ht-receipt,.ht-readiness')]
        .filter(e=>e.clientWidth && e.scrollWidth > e.clientWidth + 2)
        .slice(0,5).map(e=>[e.className,e.clientWidth,e.scrollWidth,e.innerText.slice(0,58)])""")
    problems = page.get_by_role("alert").all_text_contents()
    assert bool(problems) == expect_error, (name, problems)
    assert not overflow, (name, overflow)
    print(layout, name, "ok", problems if problems else "", flush=True)


def visit(page, layout):
    dialog = page.get_by_role("dialog")

    def click(name):
        dialog.get_by_role("button", name=name, exact=True).click()

    def dismiss():
        page.keyboard.press("Escape")
        dialog.wait_for(state="hidden")

    # Keep the read path and estimates real. Reject the actual acquisition
    # before the request ever reaches the service.
    attempts = []

    def reject(route):
        attempts.append(route.request.url)
        route.fulfill(
            status=400,
            content_type="application/json",
            body='{"code":"failed_precondition","message":"Insufficient disk space"}',
        )

    page.route("**/InstallModel", reject)
    page.route("**/ProvisionModels", reject)
    page.goto(URL + "/toolkit?q=resize&tool=text_to_image")
    dialog.get_by_role("button", name="Start a new picture").wait_for()
    dismiss()
    search = page.get_by_role("searchbox")
    assert search.input_value() == "resize" and "tool=" not in page.url

    page.goto(MODELS)
    page.get_by_role("meter").wait_for()
    page.locator(".ht-model").first.wait_for()
    check(page, layout, "models")
    search.fill("flux-2-klein-4b")
    row = page.locator(".ht-model").filter(has_text="FLUX.2 [klein] 4B")
    can_install = row.get_by_role("button", name="Get", exact=True).count()
    row.locator(".ht-open").click()
    assert "16 GB" in row.inner_text()
    # Smaller hosts correctly show a hardware requirement instead of setup.
    if can_install:
        dialog.locator(".ht-total").wait_for()
        assert "16 GB" in dialog.locator(".ht-stat").first.inner_text()
    check(page, layout, "pinned")
    dismiss()

    search.fill("isnet-general-use")
    page.get_by_role("button", name="Get", exact=True).first.click()
    dialog.get_by_text("Extra space for Python on first use").wait_for()
    dialog.get_by_role("button", name="Get", exact=True).wait_for()
    check(page, layout, "review")
    text = dialog.inner_text()
    assert "Download and setup needed" in text
    assert "5.3 GB" in text and "Including temporary files" in text
    assert not attempts
    click("Get")
    dialog.get_by_role("alert").wait_for()
    check(page, layout, "failure", expect_error=True)
    alert = dialog.get_by_role("alert").bounding_box()
    assert alert and 0 <= alert["y"] and alert["y"] + alert["height"] <= page.viewport_size["height"]
    assert len(attempts) == 1
    dismiss()

    page.goto(MODELS + "&operation=background_removal&model=birefnet-general")
    dialog.get_by_text("Manual setup needed", exact=False).wait_for()
    check(page, layout, "manual")
    assert not dialog.get_by_role("button", name="Get", exact=True).count()

    # Exercise actual durable preferences and read them back after navigation.
    page.goto(BUILTIN)
    dialog.get_by_role("button", name="Always use for this tool").wait_for()
    check(page, layout, "builtin")
    assert not has_override()
    click("Always use for this tool")
    dialog.wait_for(state="hidden")
    assert has_override()
    page.goto(BUILTIN)
    click("Choose automatically")
    dialog.wait_for(state="hidden")
    assert not has_override()

    page.goto(BUILTIN)
    switch = dialog.get_by_role("switch", name="Available for work")
    switch.wait_for()
    assert switch.is_checked()
    switch.click()
    dialog.wait_for(state="hidden")
    page.goto(BUILTIN)
    dialog.get_by_role("button", name="Follow catalog settings").wait_for()
    assert not switch.is_checked()
    check(page, layout, "disabled")
    click("Follow catalog settings")
    dialog.wait_for(state="hidden")
    page.goto(BUILTIN)
    dialog.get_by_role("button", name="Always use for this tool").wait_for()
    assert switch.is_checked()
    dismiss()
    check(page, layout, "matches")
    assert len(attempts) == 1


def localize(page, language):
    page.goto(URL + "/settings")
    page.get_by_role("button", name="Night", exact=True).click()
    page.get_by_role("button", name="Larger", exact=True).click()
    page.get_by_role("button", name="日本語" if language == "ja" else "العربية", exact=True).click()
    page.locator(f"html[lang={language}] .app[data-theme=night]").wait_for()
    assert page.locator("html").get_attribute("dir") == ("rtl" if language == "ar" else "ltr")
    page.set_viewport_size({"width": 320, "height": 700})
    page.goto(MODELS)
    page.locator(".ht-model").first.wait_for()
    check(page, language, "models")
    page.goto(MODELS + "&model=isnet-general-use")
    page.locator(".ht-total").wait_for()
    check(page, language, "review")
    assert page.locator(".ht-total b").get_attribute("dir") == "ltr"
    assert "Extra space for Python" not in page.get_by_role("dialog").inner_text()
    page.goto(BUILTIN)
    page.locator(".ht-preparation .solid").wait_for()
    check(page, language, "builtin")
    page.goto(MODELS + "&model=sd-1.5")
    page.locator(".ht-preparation details:last-of-type summary").click()
    dimensions = page.get_by_text("512 × 512", exact=True)
    dimensions.scroll_into_view_if_needed()
    assert dimensions.get_attribute("dir") == "ltr"
    # Even square dimensions must be drawn in source order.
    assert dimensions.evaluate("""element => {
        const first = new Range(), last = new Range();
        first.selectNodeContents(element.firstChild);
        last.selectNodeContents(element.lastChild);
        return first.getBoundingClientRect().left < last.getBoundingClientRect().left;
    }""")
    check(page, language, "dimensions")


ready()
requests.post(API + "/library/libraries", json={"name": "Studio", "timezone": "UTC"}, timeout=5).raise_for_status()
with sync_playwright() as playwright:
    with playwright.chromium.launch(executable_path=CHROME) as browser:
        for layout in ["wide", "phone", "ja", "ar"]:
            page = page_for(browser, layout != "wide")
            errors = []
            page.on("pageerror", lambda error: errors.append(str(error)))
            try:
                if layout in ("ja", "ar"):
                    localize(page, layout)
                else:
                    visit(page, layout)
                assert not errors, errors
            except Exception:
                print(page.url, page.locator("body").inner_text()[-950:])
                capture(page, f"{layout}-debug")
                raise
            finally:
                page.context.close()
