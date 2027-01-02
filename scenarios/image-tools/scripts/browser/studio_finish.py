"""Trace an edit from tool discovery to the pixels in Downloads."""
import os
from io import BytesIO

from PIL import Image, ImageChops
from playwright.sync_api import expect

from browser import API, CHROME, URL, page_for, ready, requests, sync_playwright
from seed import seed
from studio import press, shot, wait_picture


def finish(page, asset, phone):
    page.goto(f"{URL}/studio/{asset}")
    field = page.locator(".ts-command input")
    field.wait_for()
    if not phone:
        page.keyboard.press("/")
        expect(field).to_be_focused()
    field.fill("resize")
    field.press("Enter")
    press(page, "50%")
    picture = wait_picture(asset, 1, lambda doc: doc["steps"][0]["params"].get("fit") == "stretch")
    page.locator(".ts-job").wait_for(state="hidden")
    shot(page, "resized")
    press(page, "More")
    press(page, "Compare two")
    compare = page.locator(".ts-compare")
    wipe = compare.get_by_role("slider", name="Compare")
    wipe.press("Home")
    expect(wipe).to_have_value("0")
    wipe.press("End")
    expect(wipe).to_have_value("100")
    wipe.press("Home")
    for _ in range(4):
        wipe.press("PageUp")
    press(compare, "Look closer")
    if phone:
        expect(page.locator(".ts-panel")).to_be_hidden()
        assert compare.bounding_box()["height"] > .8 * page.viewport_size["height"]
    shot(page, "compare")
    press(compare, "Close")
    if phone:
        press(page, "More")
    press(page, "Send out")
    shot(page, "export")
    with page.expect_download() as download:
        press(page, "Save" if phone else "Save to Downloads")
    ref = picture["result_ref"]
    response = requests.get(API + "/blobs/" + ref, timeout=10)
    response.raise_for_status()
    with Image.open(BytesIO(response.content)) as saved, Image.open(download.value.path()) as exported:
        assert exported.format == "PNG" and exported.size == saved.size
        assert ImageChops.difference(saved.convert("RGB"), exported.convert("RGB")).getbbox() is None
        print("Studio download matches saved pixels", exported.size, flush=True)


def main():
    ready()
    _, ids = seed(["mei", "cliff"], albums=False)
    with sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=CHROME)
        for phone, asset in enumerate(ids.values()):
            options = {}
            if out := os.getenv("IMAGE_TOOLS_FLOW_VIDEO"):
                options["record_video_dir"] = out
                options["record_video_size"] = ({"width": 390, "height": 790} if phone
                                                else {"width": 1440, "height": 906})
            page = page_for(browser, bool(phone), **options)
            page.set_default_timeout(20000)
            try:
                finish(page, asset, phone)
            except Exception:
                shot(page, "failure")
                print(page.locator("body").inner_text()[:800])
                raise
            finally:
                page.context.close()
        browser.close()


if __name__ == "__main__":
    main()
