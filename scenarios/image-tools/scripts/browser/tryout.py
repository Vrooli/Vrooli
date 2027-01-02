"""Compare two installed CPU models in a disposable library with scripted picks.

Use IMAGE_TOOLS_TRYOUT_ROOT with a validated LaMa 1024 build. No scores describe
human preferences. The picks check that the next automatic choice changes.
"""
from io import BytesIO
import json
import os
from pathlib import Path
import time
from urllib.parse import urlencode

from PIL import Image, ImageChops, ImageDraw
import requests
from browser import API, CHROME, URL, page_for, ready, sync_playwright

ARTIFACTS = os.environ.get("IMAGE_TOOLS_TEST_SHOTS")
OP = "object_removal"


def example(index, color):
    image = Image.new("RGB", (640, 480), "#e7d7aa")
    pen = ImageDraw.Draw(image)
    x = 220 + index * 45
    pen.rectangle((0, 320, 640, 480), fill="#4a8790")
    pen.ellipse((x-112, 337, x+170, 368), fill="#266271")
    pen.ellipse((x+52, 152, x+166, 270), outline=color, width=16)
    pen.rounded_rectangle((x-108, 135, x+108, 348), radius=35, fill=color)
    pen.ellipse((x-106, 114, x+106, 167), fill="#ffe6cd", outline=color, width=9)
    pen.ellipse((x-87, 131, x+87, 157), fill="#5d412c")
    pen.ellipse((x-54, 202, x+54, 310), fill="#f6e4ad")
    pen.ellipse((x-40, 216, x+40, 296), fill=color)
    data = BytesIO()
    image.save(data, "PNG")
    return {"name": f"Cup-{index}.png", "mimeType": "image/png", "buffer": data.getvalue()}


def shot(page, name):
    if ARTIFACTS:
        page.wait_for_timeout(450)
        page.screenshot(path=Path(ARTIFACTS) / (name + ".png"))


def automatic():
    response = requests.get(API + "/evidence/" + OP, timeout=5)
    response.raise_for_status()
    return response.json()


def compare(page):
    initial = automatic()
    print("before", initial, flush=True)
    providers = {"mask-fill", "big-lama-1024-export"}
    assert initial["model_id"] in providers
    challenger, = providers - {initial["model_id"]}
    submitted = []
    waited = []
    uploads = []
    def observe(response):
        if response.url.endswith("/steps/assets"):
            uploads.append(response.json()["ref"])
        if response.url.endswith("/ai/" + OP):
            submitted.append(response.json())
        if response.url.endswith("/JobsService/WatchJob") or response.url.endswith(".JobsService/WatchJob"):
            waited.append(response.url)
    page.on("response", observe)
    page.goto(URL + "/toolkit?tab=try")
    page.get_by_label("What to compare").select_option(OP)
    page.locator('input[type="file"]').wait_for(timeout=13000)
    page.locator('input[type="file"]').set_input_files(
        [example(i, color) for i, color in enumerate(["#b53030", "#384898", "#127651"])])
    shot(page, "setup")
    page.get_by_role("button", name="Start try-out").click()
    for index in range(3):
        canvas = page.locator(".ht-trial-area canvas")
        canvas.wait_for(timeout=9000)
        rect = canvas.bounding_box()
        assert rect
        page.locator('input[type="range"]').fill("138")
        center = rect["x"] + rect["width"] * (220 + index*45) / 640
        level = rect["y"] + rect["height"] * 256 / 480
        if index == 0:
            # A tap must draw the same round brush as a dragging stroke.
            page.mouse.click(center, level)
        else:
            page.mouse.move(center - 6, level)
            page.mouse.down()
            page.mouse.move(center + 6, level, steps=4)
            page.mouse.up()
        assert canvas.evaluate("canvas => canvas.getContext('2d').getImageData(0,0,canvas.width,canvas.height).data.some((v,i) => i % 4 === 0 && v > 128)")
        shot(page, "mark-" + str(index+1))
        page.get_by_role("button", name="Use this area").click()
        choices = page.locator(".ht-try img")
        page.wait_for_function("document.querySelectorAll('.ht-try img').length===2 || document.querySelector('[role=alert]')",timeout=72000)
        assert choices.count()==2, page.locator(".main").inner_text()
        page.wait_for_function("Array.from(document.querySelectorAll('.ht-try img')).every(x=>x.complete&&x.naturalWidth>0)")
        assert "LaMa" not in page.locator(".main").inner_text()
        assert "Mask fill" not in page.locator(".main").inner_text()
        shot(page, "round-" + str(index+1))
        assert len(submitted) == len(waited) == 2*(index+1), (submitted, waited)
        target = None
        for item in submitted[-2:]:
            assert item["tier"] == "local-cpu", item
            if item.get("modelId", item.get("model_id")) == challenger:
                job_id = item.get("jobId", item.get("job_id"))
                result = requests.post(waited[-1].replace("/WatchJob","/GetJob"), json={"id":job_id}, timeout=5)
                result.raise_for_status()
                target = result.json()["job"]["resultRef"]
        assert target
        winner = None
        images = []
        for i in range(2):
            src = choices.nth(i).get_attribute("src")
            if src.endswith(target):
                winner = i
            buf = requests.get(src if src.startswith("http") else URL+src, timeout=4)
            buf.raise_for_status()
            images.append(Image.open(BytesIO(buf.content)).convert("RGB"))
        delta = ImageChops.difference(*images)
        assert delta.getbbox() and images[0].size == images[1].size == (640, 480)
        assert winner is not None
        original = Image.open(BytesIO(example(index, ["#b53030", "#384898", "#127651"][index])["buffer"]))
        assert all(ImageChops.difference(original, im).getbbox() for im in images)
        print("real pair", index+1, "different repairs", delta.getbbox(), flush=True)
        with page.expect_response("**/evidence/pick") as ballot:
            choices.nth(winner).click()
        assert ballot.value.status == 204
        choices.first.wait_for(state="detached")
    page.get_by_role("heading", name="Your picks").wait_for()
    shot(page, "score")
    if ARTIFACTS:
        page.wait_for_timeout(1050)
    after = automatic()
    print("after", after, flush=True)
    assert after["model_id"] == challenger and after["wins"] == after["picks"] == 3
    assert after["estimated_seconds"] > 0 and len(uploads) == 6
    # The final two uploads are a mask and its cup. Reuse the original
    # source and ask for the next edit without naming a model.
    mask, source = uploads[-2:]
    page.goto(URL + "/studio/new?" + urlencode({"input": source, "tool": OP}))
    why = page.get_by_text("You picked it 3 of 3 times.")
    why.wait_for(timeout=12000)
    why.scroll_into_view_if_needed()
    shot(page, "next-step")
    request = requests.post(API + "/ai/" + OP, files={
        "params": (None, json.dumps({"autoAcquire": False, "allowByok": False,
                                     "forceCpu": True, "fallbackPolicy": "local_only"})),
        "input_ref": (None, source), "mask_ref": (None, mask),
    }, timeout=8)
    request.raise_for_status()
    chosen = request.json()
    assert chosen.get("modelId", chosen.get("model_id")) == challenger and chosen["tier"] == "local-cpu"
    job_id = chosen.get("jobId", chosen.get("job_id"))
    until = time.monotonic() + 30
    while time.monotonic() < until:
        response = requests.post(waited[-1].replace("/WatchJob", "/GetJob"), json={"id": job_id}, timeout=5)
        response.raise_for_status()
        job = response.json()["job"]
        if job.get("resultRef"):
            assert job["state"].endswith("SUCCEEDED") and not job.get("error")
            print("next automatic repair completed with", challenger, flush=True)
            return
        assert not job.get("error"), job.get("error")
        time.sleep(.5)
    raise AssertionError("The next automatic repair did not finish")


ready()
requests.post(API + "/library/libraries", json={"name":"Cups", "timezone":"UTC"}, timeout=5).raise_for_status()
if ARTIFACTS:
    Path(ARTIFACTS).mkdir(parents=True, exist_ok=True)
with sync_playwright() as pw:
    browser = pw.chromium.launch(executable_path=CHROME)
    try:
        recording = {"record_video_dir":ARTIFACTS, "record_video_size":{"width":1440,"height":906}} if ARTIFACTS else {}
        page = page_for(browser,**recording)
        try:
            compare(page)
        except Exception:
            print("Page state:", page.locator(".main").inner_text()[:500], flush=True)
            shot(page, "error")
            raise
        finally:
            video=page.video
            page.context.close()
            if video:
                Path(video.path()).replace(Path(ARTIFACTS)/"comparison.webm")
    finally:
        browser.close()
