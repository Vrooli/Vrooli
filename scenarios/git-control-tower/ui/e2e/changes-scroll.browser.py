"""Verify the Changes pane with a workspace URL containing several screens of files."""
import argparse

from playwright.sync_api import sync_playwright

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("url")
parser.add_argument("--chromium", default="/usr/bin/google-chrome")
args = parser.parse_args()

with sync_playwright() as playwright:
    browser = playwright.chromium.launch(executable_path=args.chromium)
    for width, height in [(1280, 720), (390, 844)]:
        page = browser.new_page(viewport={"width": width, "height": height}, has_touch=width < 500)
        page.goto(args.url, wait_until="domcontentloaded")
        region = page.get_by_test_id("changes-scroll-region")
        region.locator("[data-index]").first.wait_for()
        viewport, content = region.evaluate("el => [el.clientHeight, el.scrollHeight]")
        assert 0 < viewport < height and content > viewport, (width, viewport, content)
        if width < 500:
            session = page.context.new_cdp_session(page)
            box = region.bounding_box()
            for step in range(11):
                point = {"x": width / 2, "y": box["y"] + viewport * (0.9 - step * 0.08)}
                session.send("Input.dispatchTouchEvent", {
                    "type": "touchStart" if step == 0 else "touchMove", "touchPoints": [point],
                })
            session.send("Input.dispatchTouchEvent", {"type": "touchEnd", "touchPoints": []})
        else:
            region.hover()
            page.mouse.wheel(0, 1500)
        page.wait_for_function("el => el.scrollTop > el.clientHeight / 2", arg=region.element_handle())
        assert page.evaluate("window.scrollY") == 0
        print(width, viewport, content, region.evaluate("el => el.scrollTop"))
        page.close()
    browser.close()
