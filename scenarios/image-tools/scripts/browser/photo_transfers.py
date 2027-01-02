"""Exercise transfers using only generated colour swatches in a disposable home."""
from io import BytesIO
from os import environ
from pathlib import Path
import re
from tempfile import TemporaryDirectory

from PIL import Image
from playwright.sync_api import expect

from browser import API, CHROME, URL, page_for, ready, requests, sync_playwright
from journeys import button, picture, tile


def capture(page, name):
    page.evaluate("document.fonts.ready")
    width = page.evaluate("window.innerWidth")
    if destination := environ.get("IMAGE_TOOLS_PHOTO_PROOF"):
        page.screenshot(path=str(Path(destination) / f"{width}-{name}.png"))
    for selector in ("main.tz-first", "dialog[open]", ".photo-bar"):
        for node in page.locator(selector).all():
            assert node.evaluate("e => e.scrollWidth <= e.clientWidth + 1"), (name, selector, width)


def import_files(page):
    page.goto(URL)
    button(page, "Restore library").wait_for()
    capture(page, "first")
    # Keep this response separate from a real corrupt file. Only the failed
    # name should go back over the wire, without asking for another selection.
    uploads = []

    def connection(route):
        body = route.request.post_data_buffer
        name = re.search(rb'filename="([^"]+)"', body)[1].decode()
        uploads.append(name)
        if name == "Borough.png" and uploads.count(name) == 1:
            route.fulfill(status=503, body="Unavailable")
        else:
            route.continue_()

    page.route("**/import", connection)
    files = [picture(page, "Borough", "#055F71"), picture(page, "Hill", "#C07B4C")]
    page.locator("input[type=file]").set_input_files(files)
    button(page, "Not now").click()
    button(page, "1 to look at").click()
    capture(page, "review")
    button(page, "Retry missed files").click()
    expect(page.locator(".photo-open")).to_have_count(2)
    assert sorted(uploads) == ["Borough.png", "Borough.png", "Hill.png"], uploads
    page.unroute("**/import", connection)
    print("Restored interrupted upload. Only Borough was sent again.", flush=True)


def left_to_right(element, first, second):
    # DOM text remains "720 × 480" even if the bidi algorithm paints "480 × 720".
    boxes = element.evaluate("""(root, labels) => labels.map(label => {
        const nodes = document.createTreeWalker(root, NodeFilter.SHOW_TEXT)
        for (let node; (node = nodes.nextNode());) {
            const i = node.textContent.indexOf(label)
            if (i < 0) continue
            const range = document.createRange()
            range.setStart(node, i)
            range.setEnd(node, i + label.length)
            const rect = range.getBoundingClientRect()
            return [rect.left, rect.top, rect.right]
        }
    })""", [first, second])
    a, b = boxes
    assert a and b and a[2] < b[0] and abs(a[1] - b[1]) < 1, (first, second, boxes)


def filter_photos(page, mobile):
    page.goto(URL)
    # Selection order determines the starting photo. Closing the album
    # sheet without choosing a destination must keep the selection intact.
    button(page, "Choose photos").click()
    for index, name in enumerate(("Hill", "Borough"), start=1):
        target = tile(page, name)
        if mobile:
            target.tap()
        else:
            target.click()
        expect(button(page, "Choose " + name)).to_have_text(str(index))
    button(page, "Add to").click()
    button(page.get_by_role("dialog"), "Close").click()
    for label in ("Swap a face", "Collage", "Edit together"):
        expect(button(page, label)).to_be_in_viewport(ratio=1)
    capture(page, "selection")
    button(page, "Choose none").click()
    filters = button(page, "Filter")
    if mobile:
        filters.tap()
    else:
        filters.click()
    page.get_by_role("checkbox", name="Favourites").check()
    capture(page, "filter")
    button(page, "Apply").click()
    expect(page.locator(".photo-open")).to_have_count(1)
    tile(page, "Borough").wait_for()
    page.get_by_role("searchbox").fill("Borough")
    page.wait_for_url(re.compile(r".*q=Borough.*"))
    assert "favorite=true" in page.url
    tile(page, "Borough").click()
    page.locator(".tz-zoom img").evaluate("img => img.decode()")
    rtl = page.locator("html").get_attribute("dir") == "rtl"
    if rtl:
        button(page, "Details").click()
        dimensions = page.locator(".tz-detail p.soft").filter(has_text="720")
        dimensions.scroll_into_view_if_needed()
        left_to_right(dimensions, "720", "480")
        capture(page, "details")
        button(page, "Close").click()
    button(page, "Send out").click()
    if rtl:
        left_to_right(page.get_by_role("button", name="To share"), "720", "px")
        left_to_right(page.get_by_role("button", name="Full size"), "720", "480")
        left_to_right(page.get_by_role("button", name="To print"), "2.4", "1.6")
        left_to_right(page.locator(".tz-output-preview"), "720", "480")
        print("RTL sizes retain left-to-right pixel, print and file measurements.", flush=True)
    page.get_by_role("button", name="Square post").click()
    save = button(page, "Save" if mobile else "Save to Downloads")
    expect(save).to_be_enabled()
    page.locator(".tz-output-preview img").evaluate("img => img.decode()")
    capture(page, "export")
    frame = page.locator(".tz-output-preview img").bounding_box()
    assert abs(frame["width"] - frame["height"]) < 1, frame
    # A click can silently scroll the dialog to an off-screen footer.
    expect(save).to_be_in_viewport(ratio=1)
    with page.expect_response(lambda response: response.url.endswith("/safety/send")) as sent, page.expect_download() as saved:
        save.click()
    assert sent.value.headers.get("x-decision-id")
    assert saved.value.suggested_filename == "picture.jpg"
    with Image.open(BytesIO(saved.value.path().read_bytes())) as img:
        assert img.size == (1080, 1080) and img.format == "JPEG"
        # The left edge moves into the yellow patch only after a centre crop.
        assert img.getpixel((4, 150))[0] > 230
        assert img.getpixel((900, 150))[0] < 30
        assert not img.getexif()
    button(page, "Send out").click()
    expect(page.get_by_role("button", name="Full size")).to_have_attribute("aria-pressed", "true")
    page.get_by_role("button", name="Custom size").click()
    page.get_by_role("spinbutton").fill("256")
    expect(page.locator(".tz-output-preview")).to_contain_text("256 × 171 · PNG")
    expect(save).to_be_enabled()
    with page.expect_download() as custom:
        save.click()
    with Image.open(BytesIO(custom.value.path().read_bytes())) as img:
        assert img.size == (256, 171) and img.format == "PNG"
    button(page, "Back").click()
    expect(tile(page, "Borough")).to_be_focused()
    expect(page.locator(".photo-open")).to_have_count(1)
    assert "q=Borough" in page.url and "favorite=true" in page.url
    print("Filtered gallery survived export, viewer and return. Verified downloaded crop and receipt.", flush=True)


def review_photo(page, lib):
    tile(page, "Borough").click()
    button(page, "Details").click()
    photo = page.url.split("/")[-1]
    page.get_by_text("Notes, rating and categories").click()
    note = page.get_by_role("textbox", name="Note", exact=True)
    note.fill("River at dusk")
    # The star receives the same click that blurs the note. Neither field
    # may replace the other or a favourite changed while the note is saving.
    button(page, "Rating 5").click()
    button(page, "Favourite").click()
    expect(button(page, "Favourite")).to_have_attribute("aria-pressed", "true")
    expect(button(page, "Rating 5")).to_have_attribute("aria-pressed", "true")
    address = API + "/library/libraries/" + lib + "/assets/" + photo + "/review"
    review = requests.get(address, timeout=5).json()["review"]
    assert review["note"] == "River at dusk" and review["rating"] == 5 and review["favorite"]
    print("One click saved a draft note and applied five stars. The favourite also persisted.", flush=True)


def pair_upload(mobile, lib):
    address = API + "/library/libraries/" + lib + "/pair"
    ticket = requests.post(address, json={}, timeout=5).json()["token"]
    link = URL + "/#pair=" + lib + "&token=" + ticket
    mobile.goto(link)
    picker = mobile.locator("input[type=file]")
    picker.wait_for(state="attached")
    assert "#" not in mobile.url
    photo = picture(mobile, "Stone", "#5E673A")
    picker.set_input_files([photo, dict(photo, name="same.png"),
                            {"name": "torn.png", "mimeType": "image/png", "buffer": b"broken"}])
    mobile.get_by_text("torn.png", exact=True).wait_for()
    expect(mobile.get_by_role("main")).to_contain_text("1 added")
    expect(mobile.get_by_role("main")).to_contain_text("1 already here")
    expect(mobile.get_by_role("main")).to_contain_text("1 missed")
    capture(mobile, "phone")
    replay = requests.post(address + "/import", data={"token": ticket},
                           files={"file": ("again.png", photo["buffer"], "image/png")}, timeout=5)
    assert replay.status_code == 403
    print("One-time phone transfer counted a new file, a duplicate and a failure. Replay was refused.", flush=True)


def restore(page, directory, original):
    page.goto(URL + "/settings?restore=1")
    dialog = page.get_by_role("dialog")
    with page.expect_download() as result:
        dialog.get_by_role("link", name="Download library").click()
    archive = Path(directory) / "photos.zip"
    result.value.save_as(archive)
    dialog.locator("input[type=file]").set_input_files(archive)
    button(page, "Restore library").click()
    expect(dialog.get_by_role("alert")).to_contain_text("empty library")
    dialog.get_by_role("switch", name="Restore to a new library").check()
    dialog.get_by_role("textbox", name="Library name").fill("New home")
    capture(page, "new-library")
    button(page, "Create and restore").click()
    dialog.get_by_text("Library restored").wait_for()
    capture(page, "restored")
    dialog.get_by_role("button", name="Open Photos").click()
    expect(page.locator(".photo-open")).to_have_count(3)
    lib = page.evaluate("localStorage.getItem('tarazed.library')")
    assert lib and lib != original
    summary = requests.get(API + "/library/libraries/" + lib + "/summary", timeout=5).json()
    assert summary["active"] == 3 and summary["favorites"] == 1, summary
    restored = requests.get(API + "/library/libraries/" + lib + "/assets",
                            params={"q": "dusk", "min_rating": "5", "favorite": "true"},timeout=5).json()["assets"]
    assert len(restored) == 1 and restored[0]["relative_path"].endswith("Borough.png"), restored
    page.goto(URL + "/settings")
    select = page.get_by_role("combobox", name="Switch library")
    expect(select).to_have_value(lib)
    select.select_option(value=original)
    button(page, "Open Photos").click()
    expect(page.locator(".photo-open")).to_have_count(3)
    assert page.evaluate("localStorage.getItem('tarazed.library')") == original
    print("Occupied destination refused. Restored 3 files and 1 favourite into a new library, then switched back.", flush=True)


def main():
    ready()
    libraries = API + "/library/libraries"
    assert requests.get(libraries, timeout=5).json()["libraries"] == []
    errors = []
    with sync_playwright() as driver, TemporaryDirectory() as directory:
        browser = driver.chromium.launch(executable_path=CHROME)
        try:
            page, mobile = page_for(browser), page_for(browser, True)
            for device in (page, mobile):
                device.set_default_timeout(15000)
                device.on("pageerror", lambda error: errors.append(str(error)))
            mobile.goto(URL)
            button(mobile, "Restore library").wait_for()
            capture(mobile, "first")
            import_files(page)
            first = requests.get(libraries, timeout=5).json()["libraries"][0]["id"]
            review_photo(page, first)
            for device in (page, mobile):
                filter_photos(device, device is mobile)
            mobile.set_viewport_size({"width": 320, "height": 700})
            mobile.evaluate("""localStorage.setItem("vrooli.display-settings", JSON.stringify({
                fontScale: "xlarge", textDirection: "rtl", reducedMotion: "always"
            }))""")
            filter_photos(mobile, True)
            assert mobile.locator("html").get_attribute("dir") == "rtl"
            mobile.evaluate("localStorage.removeItem('vrooli.display-settings')")
            mobile.set_viewport_size({"width": 390, "height": 790})
            pair_upload(mobile, first)
            restore(page, directory, first)
            assert not errors, errors
        finally:
            browser.close()


if __name__ == "__main__":
    main()
