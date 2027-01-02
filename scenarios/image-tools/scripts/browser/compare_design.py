"""Collect the ten v4.1 views at both reference sizes from a running app."""
from pathlib import Path
import os
from playwright.sync_api import expect
from browser import CHROME, URL, page_for, ready, sync_playwright
from journeys import button, cliff_ideas, tile
from seed import request, seed


def capture(page, device, key):
    page.evaluate("document.fonts.ready")
    page.wait_for_timeout(300)
    page.evaluate("""async () => {
        const visible = img => {
            const r = img.getBoundingClientRect();
            return r.height > 1 && r.top < innerHeight && r.bottom > 0 &&
                r.width > 1 && r.left < innerWidth && r.right > 0;
        };
        await Promise.all([...document.images].filter(visible).map(img => img.decode()));
    }""")
    page.mouse.move(0, 0)
    page.wait_for_timeout(180)
    assert page.evaluate("document.body.scrollWidth <= innerWidth")
    page.screenshot(path=OUT / f"{device}-{key}.png")
    print(device, key, flush=True)


def compare(page, device):
    page.goto(URL)
    tile(page, "Tree up").wait_for()
    capture(page, device, "0-photos")
    if device == "phone":
        page.locator(".photo-scroll").evaluate("element => element.scrollTop = 1540")
    tile(page, "Cliff walk").click()
    page.locator(".tz-zoom img").wait_for()
    capture(page, device, "1-viewer")
    button(page, "Send out").click()
    expect(button(page, "Save" if device == "phone" else "Save to Downloads")).to_be_enabled()
    capture(page, device, "7-sendout")
    button(page, "Close").click()
    button(page, "Edit").click()
    cliff_ideas(page)
    capture(page, device, "3-ideas")
    page.goto(URL + "/collections")
    page.get_by_role("link", name="Kofi").wait_for()
    capture(page, device, "2-collections")
    page.get_by_role("link", name="Kofi").click()
    button(page, "About Kofi").click()
    button(page, "Correct a match").wait_for()
    capture(page, device, "8-person")
    button(page, "Correct a match").click()
    button(page, "Choose none").wait_for()
    page.goto(URL + "/make")
    page.locator(".main h1").wait_for()
    capture(page, device, "4-make")
    page.goto(URL + "/toolkit")
    button(page, "Models").wait_for()
    capture(page, device, "5-kit")
    page.goto(URL)
    page.get_by_role("searchbox").fill("biscuit beach")
    expect(page.locator(".photo-open")).to_have_count(4)
    capture(page, device, "6-search")


if __name__ == "__main__":
    OUT = Path(os.environ["IMAGE_TOOLS_COMPARISON"]).resolve()
    OUT.mkdir(parents=True, exist_ok=True)
    ready()
    lib, ids = seed(portraits=True)
    base = "/library/libraries/" + lib
    trash = [ids[k] for k in ["waves", "soup", "c05"]]
    errors = []
    with sync_playwright() as p:
        browser = p.chromium.launch(executable_path=CHROME)
        try:
            pages = {}
            for device in ("wide", "phone"):
                page = page_for(browser, device == "phone")
                pages[device] = page
                page.on("pageerror", lambda error: errors.append(str(error)))
                compare(page, device)
            request("POST", base + "/assets/trash/batch", json={"asset_ids": trash})
            for device, page in pages.items():
                page.goto(URL + "/trash")
                expect(page.locator(".photo-restore time")).to_have_count(3)
                capture(page, device, "9-trash")
            button(page, "Put back").first.click()
            expect(page.locator(".photo-restore time")).to_have_count(2)
            assert not errors, errors
        except Exception:
            print(page.url, page.locator("body").inner_text()[:360], flush=True)
            page.screenshot(path=OUT / "failed.png")
            raise
        finally:
            browser.close()
