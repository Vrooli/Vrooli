"""Drive an opt-in desktop build against disposable shop exports."""
from pathlib import Path
import os
import time
import re

from browser import CHROME, URL, page_for, ready, sync_playwright
from seed import request
from studio import press, shot, wait_picture
from studio_batch import samples


def choose(page, which, expected):
    button = page.get_by_role("button", name="Choose license file")
    button.scroll_into_view_if_needed()
    with page.expect_file_chooser() as picker:
        button.click()
    picker.value.set_files({
        "name": "image-tools.vrooli-license",
        "mimeType": "application/octet-stream",
        "buffer": (Path(os.environ["IMAGE_TOOLS_TEST_LICENSES"]) / which).read_bytes(),
    })
    page.locator(".ht-settings [role=status]").filter(has_text=expected).wait_for()


def blocked(page, first):
    page.goto(URL + "/studio/" + first)
    press(page, "More")
    press(page, "Do this to more")
    page.get_by_role("button", name="Open Settings").wait_for()
    assert not page.get_by_role("button", name="Try 3 first").count()


def exercise(page, ids, second):
    # All browser traffic must stay inside the disposable home installation.
    page.context.route(re.compile(r"^https?://(?!127\.0\.0\.1:)"), lambda route: route.abort())
    assert request("GET", "/license") == {"enabled": True, "status": "free", "batch": False}
    page.goto(URL + "/studio/" + ids[0])
    press(page, "Bring back the light")
    current = wait_picture(ids[0], 1)
    blocked(page, ids[0])
    shot(page, "before-license")
    press(page, "Open Settings")
    page.wait_for_url(URL + "/settings#household")
    page.get_by_text("One photo at a time", exact=True).wait_for()
    page.wait_for_function("""() => {
        const rect = document.querySelector('#household').getBoundingClientRect();
        return rect.top >= 0 && rect.bottom <= window.innerHeight;
    }""")
    shot(page, "desktop-free")
    start = time.monotonic()
    choose(page, "purchase", "Household license on this computer")
    page.reload()
    page.locator(".ht-settings [role=status]").filter(has_text="Household license on this computer").scroll_into_view_if_needed()
    assert request("GET", "/license")["batch"]
    shot(page, "desktop-restored" if second else "desktop-activated")
    print("Offline restore after file selection, seconds", round(time.monotonic()-start, 1), flush=True)
    page.goto(URL + "/studio/" + ids[0])
    press(page, "More")
    press(page, "Do this to more")
    dialog = page.get_by_role("dialog")
    for i in (1, 2, 3):
        press(dialog, f"Swatch {i}")
    press(dialog, "Try 3 first")
    dialog.get_by_text("3 / 3 photos done").wait_for(timeout=30000)
    shot(page, "desktop-batch")
    if second:
        start = time.monotonic()
        page.goto(URL + "/settings")
        choose(page, "refund", "This purchase was refunded.")
        shot(page, "desktop-refund")
        choose(page, "purchase", "This purchase was refunded.")
        page.get_by_role("alert").wait_for()
        assert request("GET", "/license")["status"] == "refunded"
        blocked(page, ids[0])
        assert wait_picture(ids[0], 1)["revision"] == current["revision"]
        print("Signed refund applied, old grant refused, previous edits intact, seconds",
              round(time.monotonic()-start, 1), flush=True)


if __name__ == "__main__":
    ready()
    ids = samples()
    with sync_playwright() as pw:
        chrome = pw.chromium.launch(executable_path=CHROME)
        out = os.environ.get("IMAGE_TOOLS_STUDIO_PROOF")
        capture = {"record_video_dir": out, "record_video_size": {"width":1440,"height":906}} if out else {}
        page = page_for(chrome, **capture)
        page.set_default_timeout(20000)
        try:
            exercise(page, ids, os.environ.get("IMAGE_TOOLS_TEST_MOVED") == "1")
        except Exception:
            print(page.locator("body").inner_text()[:900], flush=True)
            shot(page, "license-error")
            raise
        finally:
            page.context.close()
            chrome.close()
