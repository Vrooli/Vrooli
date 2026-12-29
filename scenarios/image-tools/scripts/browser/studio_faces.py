"""Exercise the editor with local weights, invented portraits and a new library."""
from io import BytesIO
import os
import time

from PIL import Image, ImageChops, ImageOps
from playwright.sync_api import expect

from browser import API, CHROME, URL, page_for, ready, requests, sync_playwright
from seed import PICTURES, request, seed
from studio import press, shot


def group(library):
    grid = Image.new("RGB", (1024, 512))
    for index, name in enumerate(("kofi", "mei", "ines", "kofi")):
        portrait = Image.open(PICTURES / (name + ".webp"))
        grid.paste(ImageOps.fit(portrait, (256, 512)), (256 * index, 0))
    data = BytesIO()
    grid.save(data, format="PNG")
    path = "/library/libraries/" + library
    folder = request("POST", path + "/folders", json={"label": "Portraits", "settings": {
        "recursive": True, "preserve_hierarchy": True, "max_depth": 1,
        "suggest_categories_on_import": False, "metadata_policy": "basic"}})
    asset = request("POST", path + "/import", files={"file": ("Four.png", data.getvalue(), "image/png")},
                    data={"source_folder_id": folder["id"], "relative_path": "Four.png",
                          "capture_time_utc": "2026-12-19T12:00:00Z"})["asset"]
    return asset["id"], grid


def run(page, asset, operation):
    button = page.locator(".ts-run")
    expect(button).to_be_enabled(timeout=20000)
    button.click()
    until = time.monotonic() + 150
    while time.monotonic() < until:
        items = request("GET", "/steps", params={"photo_id": asset, "kind": "picture"})["items"]
        if items:
            doc = items[0]
            assert not doc.get("error"), doc["error"]
            if doc["status"] == "completed":
                assert doc["steps"][-1]["tool"] == operation
                expect(page.locator(".ts-job")).to_have_count(0, timeout=12000)
                shot(page, operation + "-result")
                response = requests.get(API + "/blobs/" + doc["result_ref"], timeout=20)
                response.raise_for_status()
                return Image.open(BytesIO(response.content)).convert("RGB")
        time.sleep(.6)
    raise AssertionError(operation + " did not finish")


def search(page, asset, query):
    page.goto(URL + "/studio/" + asset)
    field = page.locator(".ts-command input")
    field.fill(query)
    field.press("Enter")


def main():
    ready()
    library, ids = seed(["mei", "cliff"], albums=False)
    asset, original = group(library)
    with sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=CHROME, headless=True)
        for phone in (False, True):
            options = {}
            if out := os.getenv("IMAGE_TOOLS_FLOW_VIDEO"):
                options["record_video_dir"] = out
                options["record_video_size"] = ({"width": 390, "height": 790} if phone
                                                else {"width": 1440, "height": 906})
            page = page_for(browser, phone, **options)
            page.set_default_timeout(20000)
            try:
                if phone:
                    search(page, ids["cliff"], "unblur")
                    expect(page.locator(".ts-run")).to_be_enabled()
                    shot(page, "unblur")
                    result = run(page, ids["cliff"], "deblur")
                    assert min(result.size) > 0
                else:
                    search(page, asset, "swap faces")
                    press(page, "One of your photos")
                    press(page.get_by_role("dialog"), "Mei, garden")
                    photo = page.locator(".ts-picture")
                    page.locator('.ts-figure[aria-busy="false"]').wait_for()
                    box = photo.bounding_box()
                    photo.click(position={"x": box["width"] * .875, "y": box["height"] * .38})
                    page.locator(".ts-picture .ts-face-marker").wait_for()
                    consent = page.get_by_role("checkbox", name="Everyone shown agreed to this use")
                    expect(consent).to_be_enabled(timeout=30000)
                    expect(page.locator(".ts-run")).to_be_disabled()
                    # These are invented design portraits in a disposable library.
                    consent.check()
                    shot(page, "face-selection")
                    output = run(page, asset, "face_swap")
                    changed = ImageChops.difference(original, output).getbbox()
                    assert changed and changed[0] >= 768, changed
                    print("Changed bounds", changed)
                assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
            except Exception:
                shot(page, "failure")
                print(page.locator("body").inner_text()[:1400])
                raise
            finally:
                page.context.close()
        browser.close()


if __name__ == "__main__":
    main()
