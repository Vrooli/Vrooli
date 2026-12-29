"""Run after building ui. All requests use synthetic fixtures in password_layout."""
import os
import shutil
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from password_layout import SITE, serve


def exercise(browser, phone):
    output = Path(os.environ["PLANET_SHOTS"]) if os.getenv("PLANET_SHOTS") else None
    viewport = dict(width=390, height=764) if phone else dict(width=1280, height=800)
    page = browser.new_page(viewport=viewport, has_touch=phone, is_mobile=phone,
                            service_workers="block", record_video_size=viewport,
                            record_video_dir=str(output) if output and phone else None)
    page.route("**/*", serve)
    page.set_default_timeout(10000)
    page.goto(SITE)
    stage = page.locator(".cosmos")
    page.wait_for_function('parseFloat(document.querySelector(".cosmos")?.style.getPropertyValue("--orbit")) > 0')

    def angle():
        return stage.evaluate('s=>parseFloat(s.style.getPropertyValue("--orbit"))')

    def capture(name):
        if output and phone:
            page.wait_for_timeout(1200)
            page.screenshot(path=output / (name + ".png"))

    def center(el):
        box = el.bounding_box()
        return box["x"] + box["width"]/2, box["y"] + box["height"]/2

    session = page.context.new_cdp_session(page)

    def drag():
        before = angle()
        x, y = center(page.locator(".core-hit"))
        if phone:
            for i in range(17):
                session.send("Input.dispatchTouchEvent", dict(type="touchStart" if i == 0 else "touchMove",
                             touchPoints=[dict(x=x+7*i, y=y+3*i)]))
                page.wait_for_timeout(20)
            session.send("Input.dispatchTouchEvent", dict(type="touchEnd", touchPoints=[]))
        else:
            page.mouse.move(x, y)
            page.mouse.down()
            page.mouse.move(x+230, y+30, steps=14)
            page.mouse.up()
        assert angle() > before + .35
        assert stage.get_attribute("data-focused") is None

    capture("solar-system")
    drag()
    page.wait_for_timeout(850)
    point = center(page.get_by_role("button", name="Explore Violet rings"))
    (page.touchscreen.tap if phone else page.mouse.click)(*point)
    expect(stage.get_by_role("status")).to_contain_text("No agent here yet")
    capture("rings")
    page.get_by_text("All planets").click()
    page.wait_for_timeout(900)
    page.get_by_text("Start walkthrough").click()
    capture("walkthrough")
    page.get_by_text("Skip tour").click()
    capture("home")
    page.emulate_media(reduced_motion="reduce")
    page.wait_for_timeout(300)
    before = angle()
    page.wait_for_timeout(350)
    assert before == angle()
    drag()
    page.get_by_role("button", name="Passwords", exact=True).click()
    page.get_by_role("button", name="New item").click()
    control = page.locator("[data-rcl-password]")
    control.locator("input").fill("example-only")
    capture("password")
    control.get_by_role("button").click()
    capture("revealed")
    page.close()
    print(viewport, "passed")


if __name__ == "__main__":
    with sync_playwright() as pw:
        chrome = pw.chromium.launch(executable_path=shutil.which("google-chrome"),
                                    args=["--enable-unsafe-swiftshader"])
        try:
            exercise(chrome, True)
            exercise(chrome, False)
        finally:
            chrome.close()
