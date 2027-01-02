"""Exercise shortcuts, the spending ledger and recovery in a disposable home."""
import os
from pathlib import Path
import requests
from browser import API, URL, CHROME, page_for, ready, sync_playwright

shots = os.environ.get("IMAGE_TOOLS_TEST_SHOTS")


def capture(page, layout, name):
    page.evaluate("document.fonts.ready")
    page.wait_for_timeout(320)
    if shots:
        page.screenshot(path=Path(shots) / f"{layout}-{name}.png")
    clipped = page.evaluate("""[...document.querySelectorAll('body,.main,.scroll,.tz-usage,.tz-actions,.tz-sheet,.tz-welcome,[role=option]')]
        .filter(el => el.clientWidth && el.scrollWidth > el.clientWidth + 2)
        .map(el => [el.className,el.clientWidth,el.scrollWidth])""")
    assert not clipped, (name, clipped)


def check(browser, phone):
    layout = "phone" if phone else "wide"
    options = {}
    if shots:
        options = {"record_video_dir": shots,
                   "record_video_size": dict(width=390, height=790) if phone else dict(width=1440, height=906)}
    page = page_for(browser, phone, **options)
    errors = []
    page.on("pageerror", lambda e: errors.append(str(e)))
    button = lambda name: page.get_by_role("button", name=name, exact=True)
    if not phone:
        # A persistent failure gets one automatic retry, then a useful screen.
        # Chromium may preload and import the same file. Count navigations.
        visits = []

        def visit(request):
            if request.is_navigation_request() and request.frame == page.main_frame:
                visits.append(request.url)

        page.on("request", visit)
        page.route("**/assets/App-*.js", lambda route: route.abort())
        page.goto(URL + "/settings", wait_until="commit")
        page.wait_for_function("performance.getEntriesByType('navigation')[0]?.type === 'reload'")
        page.get_by_role("alert").wait_for()
        page.remove_listener("request", visit)
        assert visits == [URL + "/settings"] * 2, visits
        assert not page.locator(".ht-settings").count()
        page.unroute("**/assets/App-*.js")
        button("Try again").click()
    else:
        page.goto(URL + "/settings")
    page.locator(".ht-settings").wait_for()
    capture(page, layout, "settings")
    button("Quick actions").wait_for()
    if phone:
        button("Quick actions").click()
    else:
        page.keyboard.press("Control+k")
    search = page.get_by_role("combobox", name="Find a tool or setting")
    search.wait_for()
    assert search.evaluate("el=>el===document.activeElement")
    search.fill("spending")
    capture(page, layout, "quick")
    search.press("Enter")
    page.wait_for_url("**/computer#spending")
    page.get_by_text("Recorded", exact=False).first.wait_for()
    page.get_by_text("How these amounts work", exact=True).click()
    capture(page, layout, "usage")
    settings = requests.get(API + "/safety/settings", timeout=5).json()
    button("Set another limit").click()
    field = page.get_by_role("spinbutton")
    field.fill("")
    assert button("Apply").is_disabled()
    field.fill("0.25")
    capture(page, layout, "confirm")
    # A dropped background access check must cover even an open native
    # dialog. Recovery must return to the same unsubmitted amount.
    page.route("**/api/v1/access", lambda route: route.fulfill(status=502, body="gateway"))
    page.evaluate("document.dispatchEvent(new Event('visibilitychange'))")
    page.get_by_role("alert").wait_for(timeout=19000)
    assert not field.is_visible()
    page.unroute("**/api/v1/access")
    button("Try again").click(timeout=4000)
    field.wait_for()
    assert field.input_value() == "0.25"
    button("Close").click()
    assert requests.get(API + "/safety/settings", timeout=5).json() == settings
    # An independent tab changes settings while this form is open. The
    # older browser must refetch, preserve the draft and require a choice.
    button("Set another limit").click()
    field.fill("1.50")
    settings["away"] = "ask" if settings["away"] == "no" else "no"
    if not phone:
        settings["monthly_usd"] = 12
    write = requests.put(API + "/safety/settings", json=settings, timeout=5)
    assert write.ok and write.headers.get("ETag"), write.status_code
    button("Apply").click()
    page.get_by_role("dialog").get_by_text("Settings changed on another device.", exact=False).wait_for()
    assert float(field.input_value()) == 1.5
    assert requests.get(API + "/safety/settings", timeout=5).json() == settings
    page.get_by_role("dialog").get_by_text(f"USD {settings['monthly_usd']}", exact=True).wait_for()
    capture(page, layout, "conflict")
    button("Keep current limit").click()
    button("Nothing" if settings["monthly_usd"] else "$5").click()
    button("Apply").click()
    page.get_by_role("dialog").wait_for(state="hidden")
    limit = 0 if settings["monthly_usd"] else 5
    assert requests.get(API + "/safety/settings", timeout=5).json() == {**settings, "monthly_usd": limit}
    if not limit:
        page.get_by_text("Paid work is off").wait_for()
    page.goto(URL + "/settings")
    button("Quick actions").click()
    search.fill("change by words")
    capture(page, layout, "tool")
    page.get_by_role("option").first.click()
    page.get_by_role("dialog", name="Change by words").wait_for()
    capture(page, layout, "detail")
    button("Close").last.click()
    page.route("**/api/v1/access", lambda route: route.fulfill(status=502, body="<html>gateway</html>"))
    page.reload()
    page.get_by_role("alert").wait_for()
    assert "gateway" not in page.locator("body").inner_text()
    capture(page, layout, "retry")
    page.unroute("**/api/v1/access")
    button("Try again").click()
    page.locator(".ht-tool").first.wait_for()
    if not phone:
        # A late import failure must leave the underlying form mounted.
        page.route("**/assets/QuickActions-*.js", lambda route: route.abort())
        page.goto(URL + "/make")
        prompt = page.get_by_role("textbox", name="What should it be?")
        text = "A sunflower in the rain"
        prompt.fill(text)
        page.keyboard.press("Control+k")
        failure = page.get_by_role("dialog", name="Quick actions")
        failure.get_by_role("alert").wait_for()
        assert failure.get_by_role("button", name="Reload").is_visible()
        capture(page, layout, "actions-unavailable")
        failure.get_by_role("button", name="Close").click()
        assert prompt.input_value() == text
        page.unroute("**/assets/QuickActions-*.js")
        page.keyboard.press("Control+k")
        failure.get_by_role("button", name="Reload").click()
        page.wait_for_function("performance.getEntriesByType('navigation')[0]?.type === 'reload'")
        button("Quick actions").click()
        search.wait_for()
        print("One startup retry. Late failure preserved prompt until explicit reload.", flush=True)
    assert not errors, errors
    video = page.video
    page.context.close()
    if video:
        video.save_as(Path(shots) / f"{layout}-continuity.webm")
        video.delete()
    print(layout, "shortcuts, provider spending, canceled change, applied limit and reconnection passed", flush=True)


ready()
spending = requests.get(API + "/ai/spending", timeout=5)
assert spending.ok and "no-store" in spending.headers["Cache-Control"], spending.status_code
summary = spending.json()
assert summary["recorded_usd"] == summary["pending_usd"] == 0 and summary["resets_at"].endswith("Z")
print("clean home", summary, flush=True)
with sync_playwright() as p:
    browser = p.chromium.launch(executable_path=CHROME, args=["--no-sandbox", "--disable-dev-shm-usage"])
    for small in (False, True):
        check(browser, small)
    browser.close()
