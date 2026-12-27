"""Desktop edition and browser handoff with isolated, signed shop fixtures."""
import os
import time

from browser import CHROME, URL, page_for, ready, sync_playwright
from merchant import Merchant, FILES, ORIGIN, capture
from seed import request
from studio import press, shot, wait_picture
from studio_batch import samples


def choose(page, which):
    with page.expect_file_chooser() as picker:
        press(page, "Choose license file")
    picker.value.set_files({"name": "image-tools.vrooli-license", "mimeType": "application/octet-stream",
                            "buffer": (FILES / which).read_bytes() if which else b"invalid"})


def blocked(page):
    press(page, "More")
    press(page, "Do this to more")
    page.get_by_role("button", name="Choose license file").wait_for()
    assert not page.get_by_role("button", name="Try 3 first").count()


def fits(page):
    assert page.get_by_role("dialog").evaluate("""dialog => {
        const rect = dialog.getBoundingClientRect();
        return rect.left >= -1 && rect.right <= innerWidth+1 && dialog.scrollWidth <= dialog.clientWidth + 1 &&
          [...dialog.querySelectorAll('button,a')].every(x => x.offsetHeight >= 44);
    }""")


def settled(page, state):
    if os.environ.get("IMAGE_TOOLS_STUDIO_PROOF"):
        page.locator(".hh-prints").evaluate(
            "svg => Promise.all(svg.getAnimations({subtree:true}).map(animation=>animation.finished))")
        capture(page, state)


def offer(page, origin, phone):
    blocked(page)
    fits(page)
    if phone:
        assert page.locator(".hh-prints").evaluate("svg => svg.getAnimations({subtree:true}).length === 0")
    else:
        assert page.locator(".hh-prints").evaluate("svg => svg.getAnimations({subtree:true}).length === 3")
    settled(page, "before-license")
    press(page, "Keep editing this photo for free")
    assert page.url == origin
    blocked(page)
    button = page.get_by_role("button", name="Check price online")
    button.tap() if phone else button.press("Enter")
    page.get_by_role("link", name="Review purchase").wait_for(timeout=12000)
    assert "79.00" in page.locator(".hh-price").inner_text()
    page.get_by_text("Test checkout only").wait_for()
    fits(page)
    settled(page, "price")


def localized(page):
    page.goto(URL + "/settings#household")
    press(page, "Larger")
    for locale, label in (("ja", "日本語"), ("ar", "العربية")):
        press(page, label)
        panel = page.locator(f"html[lang={locale}] #household")
        panel.wait_for()
        panel.evaluate("item=>item.scrollIntoView({block:'start'})")
        assert "Choose license file" not in panel.inner_text()
        assert panel.evaluate("""item=>item.scrollWidth<=item.clientWidth+1 &&
            [...item.querySelectorAll('button,a')].every(x=>x.offsetHeight>=44)""")
        settled(page, locale + "-file")


def exercise(page, chrome, ids, second):
    shop = Merchant(page)
    assert request("GET", "/license") == {"enabled": True, "status": "free", "batch": False, "shop_origin": ORIGIN}
    origin = URL + "/studio/" + ids[0]
    page.goto(origin)
    press(page, "Bring back the light")
    current = wait_picture(ids[0], 1)
    origin += "?picture=" + current["id"]
    page.wait_for_url(origin)
    if second:
        page.goto(URL + "/settings#household")
        page.get_by_text("One photo at a time", exact=True).wait_for()
        press(page, "Check price online")
        page.get_by_text("Could not confirm the price. Try again later.").wait_for()
        settled(page, "offline")
    else:
        out = os.environ.get("IMAGE_TOOLS_STUDIO_PROOF")
        video = {"record_video_dir": out, "record_video_size": {"width":390,"height":790}} if out else {}
        phone = page_for(chrome, phone=True, reduced_motion="reduce", **video)
        try:
            phone_shop = Merchant(phone)
            phone.goto(origin)
            offer(phone, origin, True)
            phone_shop.checkout(phone, touch=True)
            phone.get_by_text("Bring your license back here").wait_for()
            fits(phone)
            settled(phone, "return")
            press(phone, "Back to options")
            press(phone, "Keep editing this photo for free")
            assert phone.url == origin and not request("GET", "/license")["batch"]
            localized(phone)
        finally:
            phone.context.close()
        offer(page, origin, False)
        shop.checkout(page)
        page.get_by_text("Bring your license back here").wait_for()
        assert not request("GET", "/license")["batch"] and page.url == origin
        capture(page, "return")
        choose(page, None)
        page.get_by_role("dialog").get_by_role("alert").wait_for()
        capture(page, "wrong-file")
    start = time.monotonic()
    choose(page, "purchase")
    if second:
        page.get_by_text("Active on this computer", exact=True).first.wait_for()
        page.reload()
        page.get_by_text("Active on this computer", exact=True).first.wait_for()
        settled(page, "restored")
        page.goto(origin)
        press(page, "More")
        press(page, "Do this to more")
    dialog = page.get_by_role("dialog")
    dialog.get_by_role("button", name="Try 3 first").wait_for()
    assert request("GET", "/license")["batch"] and page.url == origin
    assert dialog.get_by_role("button", name="Try 3 first").is_disabled()
    print("Local activation with selection empty, seconds", round(time.monotonic()-start, 1), flush=True)
    for i in (1, 2, 3, 4):
        press(dialog, f"Swatch {i}")
    press(dialog, "Try 3 first")
    dialog.get_by_text("3 / 4 photos done").wait_for(timeout=30000)
    capture(page, "desktop-batch")
    if second:
        assert not shop.calls
        start = time.monotonic()
        refund = page.context.new_page()
        refund.goto(URL + "/settings#household")
        choose(refund, "refund")
        refund.get_by_text("This purchase was refunded.", exact=True).first.wait_for()
        settled(refund, "desktop-refund")
        choose(refund, "purchase")
        refund.get_by_role("alert").wait_for()
        assert request("GET", "/license")["status"] == "refunded"
        refund.close()
        page.bring_to_front()
        press(dialog, "Do the rest")
        dialog.get_by_text("Batch paused. You can still undo the edits already made.").wait_for()
        assert not request("GET", "/steps", params={"photo_id": ids[4], "kind": "picture"})["items"]
        settled(page, "refund-paused")
        press(dialog, "Undo all")
        dialog.get_by_text("3 changes undone").wait_for(timeout=30000)
        for photo in ids[1:4]:
            wait_picture(photo, 0)
        press(dialog, "Done")
        blocked(page)
        assert wait_picture(ids[0], 1)["revision"] == current["revision"]
        assert not shop.calls
        print("Offline signed refund, replay refused, no fourth edit, undo verified, seconds",
              round(time.monotonic()-start, 1), flush=True)
    else:
        press(dialog, "Do the rest")
        dialog.get_by_text("4 / 4 photos done").wait_for(timeout=30000)
        press(dialog, "Done")
        page.goto(URL + "/settings#household")
        page.get_by_text("Active on this computer", exact=True).first.wait_for()
        settled(page, "activated")
    assert not shop.third_party, shop.third_party


if __name__ == "__main__":
    ready()
    ids = samples()
    with sync_playwright() as pw:
        chrome = pw.chromium.launch(executable_path=CHROME, args=[
            "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE localhost, EXCLUDE 127.0.0.1",
        ])
        out = os.environ.get("IMAGE_TOOLS_STUDIO_PROOF")
        record = {"record_video_dir": out, "record_video_size": {"width":1440,"height":906}} if out else {}
        page = page_for(chrome, **record)
        page.set_default_timeout(14000)
        try:
            exercise(page, chrome, ids, os.environ.get("IMAGE_TOOLS_TEST_MOVED") == "1")
        except Exception:
            print(page.locator("body").inner_text()[:900], flush=True)
            shot(page, "license-error")
            raise
        finally:
            page.context.close()
            chrome.close()
