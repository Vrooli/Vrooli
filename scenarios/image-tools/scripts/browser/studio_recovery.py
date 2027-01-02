"""Exercise draft recovery and manual cropping in a model-free disposable home."""
from io import BytesIO
import time
from urllib.parse import parse_qs, urlparse

from PIL import Image, ImageDraw
from browser import API, URL, CHROME, page_for, ready, requests, sync_playwright
from seed import request
from studio import press, shot


def cup():
    image = Image.new("RGB", (640, 480), "#e7d7aa")
    pen = ImageDraw.Draw(image)
    color = "#c65143"
    pen.rectangle((0, 320, 640, 480), fill="#4a8790")
    pen.ellipse((153, 337, 435, 368), fill="#266271")
    pen.ellipse((317, 152, 431, 270), outline=color, width=16)
    pen.rounded_rectangle((157, 135, 373, 348), radius=35, fill=color)
    pen.ellipse((159, 114, 371, 167), fill="#ffe6cd", outline=color, width=9)
    pen.ellipse((178, 131, 352, 157), fill="#5d412c")
    pen.ellipse((211, 202, 319, 310), fill="#f6e4ad")
    pen.ellipse((225, 216, 305, 296), fill=color)
    return image


def picture(page, condition):
    ident = parse_qs(urlparse(page.url).query)["picture"][0]
    deadline = time.monotonic() + 12
    while time.monotonic() < deadline:
        value = request("GET", "/steps/" + ident)
        if condition(value):
            return value
        time.sleep(.1)
    raise AssertionError(value)


def pixels(ref):
    response = requests.get(API + "/blobs/" + ref, timeout=8)
    response.raise_for_status()
    return Image.open(BytesIO(response.content)).convert("RGB")


def make(page, phone):
    page.goto(URL + "/make")
    words = "A lighthouse above the rocks, seen from the sea"
    prompt = page.get_by_role("textbox", name="What should it be?")
    prompt.fill(words)
    if phone:
        press(page, "New picture")
    else:
        prompt.press("Enter")
    page.wait_for_url("**/studio/new?picture=*")
    draft = page.url
    page.get_by_role("button", name="Change model", exact=True).wait_for()
    assert not page.locator(".ts-run:enabled").count()
    press(page, "Download")
    page.get_by_role("dialog").wait_for()
    shot(page, "setup")
    page.keyboard.press("Escape")
    assert page.url == draft and prompt.input_value() == words
    shot(page, "blocked")
    before = picture(page, lambda p: len(p["steps"]) == 1)
    press(page, "Change model")
    page.get_by_role("dialog").wait_for()
    shot(page, "models")
    press(page.get_by_role("dialog"), "Manage models")
    page.wait_for_url("**/toolkit?*")
    assert parse_qs(urlparse(page.url).query) == {"tab": ["models"], "operation": ["text_to_image"]}
    # Manage models opens the filtered list. Only an explicit choice opens details.
    assert page.get_by_role("combobox", name="Show models for").input_value() == "text_to_image"
    page.locator(".ht-model .ht-open").first.click()
    page.get_by_role("dialog").wait_for()
    page.keyboard.press("Escape")
    back = page.get_by_role("link", name="Back to Studio")
    assert parse_qs(urlparse(back.get_attribute("href")).query) == {
        "picture": [before["id"]], "step": [before["steps"][0]["id"]], "base": [before["revision"]],
    }
    back.click()
    page.wait_for_url(draft)
    assert prompt.input_value() == words
    after = picture(page, lambda p: len(p["steps"]) == 1)
    assert after["status"] == "draft" and after["revision"] == before["revision"]

    press(page, "Square")
    sketch = page.locator(".ts-sketch")
    sketch.get_by_text("1024 × 1024 px").wait_for()
    sketch.click()
    page.locator("canvas.ts-draw").click()
    page.keyboard.press("Control+z")
    assert page.get_by_role("button", name="Use this sketch").is_disabled()
    page.keyboard.press("Control+Shift+z")
    page.keyboard.press("Escape")
    press(page.get_by_role("dialog"), "Keep working")
    shot(page, "drawing")
    press(page, "Use this sketch")
    page.get_by_role("button", name="Remove Input photo", exact=True).wait_for()
    saved = picture(page, lambda p: p["steps"][0]["tool"] == "image_to_image")
    image = pixels(saved["steps"][0]["input_ref"])
    assert image.size == (1024, 1024) and image.getpixel((512, 512)) == (0, 0, 0)
    assert saved["steps"][0]["params"]["prompt"] == words
    press(page, "Done")
    page.wait_for_url(URL + "/make")
    page.get_by_role("heading", name="Continue in Studio").wait_for()
    shot(page, "drafts")


def edit(page):
    source = cup()
    data = BytesIO()
    source.save(data, "PNG")
    page.locator("input[type=file]").set_input_files(
        {"name": "Cup.png", "mimeType": "image/png", "buffer": data.getvalue()})
    page.wait_for_url("**/studio/new?input=*")
    press(page, "Crop")
    press(page, "Frame the crop")
    modal = page.get_by_role("dialog")
    press(modal, "1:1")
    move = modal.get_by_role("button", name="Move the crop")
    bounds = move.bounding_box()
    x, y = bounds["x"] + bounds["width"] / 2, bounds["y"] + bounds["height"] / 2
    page.mouse.move(x, y)
    page.mouse.down()
    page.mouse.move(x + bounds["width"] / 12, y, steps=8)
    page.mouse.up()
    move.press("ArrowRight")
    modal.get_by_role("button", name="Resize from bottom right").press("Shift+ArrowUp")
    shot(page, "crop")
    press(modal, "Use this crop")
    page.wait_for_url("**/studio/new?picture=*")
    saved = picture(page, lambda p: p["status"] == "completed" and
                    p["steps"][0]["params"].get("height") == 470)
    rect = saved["steps"][0]["params"]
    assert abs(rect["x"] - 121) <= 2 and rect["y"] == 0 and rect["width"] == 480, rect
    target = pixels(saved["result_ref"])
    assert (480, 470) == target.size
    assert source.crop((rect["x"], 0, rect["x"] + 480, 470)).tobytes() == target.tobytes()
    job = saved["steps"][0]["job_id"]
    found = request("GET", "/steps", params={"job_id": job})["items"]
    # Identical input bytes and crop coordinates can share a cached child
    # across the two journeys. The latest picture must still open first.
    assert found[0]["id"] == saved["id"]
    assert [p["id"] for p in found].count(saved["id"]) == 1

    # Store a different head in another session before the next gesture.
    other = request("PUT", "/steps/" + saved["id"],
                    json={"base_revision": saved["revision"], "steps": []})
    press(page, "4:3")
    page.get_by_role("button", name="Keep both versions", exact=True).wait_for()
    shot(page, "conflict")
    press(page, "Keep both versions")
    resolved = picture(page, lambda p: p["status"] == "completed" and p["revision"] != saved["revision"])
    assert other["revision"] in [v["revision"] for v in resolved["versions"]]
    assert resolved["steps"][0]["params"]["width"] == 640
    print(page.viewport_size, "Sketch, crop pixels, Activity link and conflict history checked", rect, flush=True)


if __name__ == "__main__":
    ready()
    with sync_playwright() as pw:
        chrome = pw.chromium.launch(executable_path=CHROME)
        try:
            for phone in (True, False):
                page = page_for(chrome, phone=phone)
                page.set_default_timeout(12000)
                errors = []
                page.on("pageerror", lambda e: errors.append(str(e)))
                try:
                    make(page, phone)
                    edit(page)
                    assert not errors, errors
                    assert page.evaluate("document.body.scrollWidth <= window.innerWidth")
                finally:
                    page.context.close()
        finally:
            chrome.close()
