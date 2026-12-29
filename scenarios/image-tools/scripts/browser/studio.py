"""Exercise real edits on invented library assets in the browser-test sandbox."""
import re
from playwright.sync_api import expect
from browser import URL, API, CHROME, Path, os, time, ready, page_for, sync_playwright
from seed import seed, request

OUT = os.environ.get('IMAGE_TOOLS_STUDIO_PROOF')


def shot(page, state):
    if not OUT:
        return
    if state=="ideas":
        page.wait_for_function("""() => {
          const portraits = [...document.querySelectorAll(".ts-in .ts-portrait img")]
          const preview = document.querySelector(".ts-ideas img[src^='blob:']")
          return portraits.length===2 && portraits.every(img=>img.naturalWidth) && preview?.naturalWidth
        }""")
    directory = Path(OUT)
    directory.mkdir(parents=True, exist_ok=True)
    device = 'phone' if page.viewport_size['width'] < 600 else 'wide'
    page.wait_for_timeout(220)
    page.screenshot(path=directory / f"served-{device}-{state}.png")


def press(page, name):
    page.get_by_role('button', name=name, exact=True).click()


def wait_picture(asset, count, extra=lambda picture: True):
    deadline = time.monotonic() + 30
    docs = []
    while time.monotonic() < deadline:
        docs = request("GET", "/steps", params={"photo_id": asset, "kind":"picture"})["items"]
        if docs:
            doc = docs[0]
            # Undo can still be publishing the replacement revision. A held
            # result on the previous stack belongs to that earlier action.
            if len(doc["steps"]) == count:
                assert not doc.get("error"), doc["error"]
                if (not count or doc["status"] == "completed") and extra(doc):
                    return doc
        time.sleep(.28)
    raise AssertionError(docs)


def check_pixels(page, asset, picture):
    # Normalize the WebP original to PNG with the editor's own decoder. Browser
    # and Go WebP decoders differ in their conversion of YCbCr to RGB.
    source = page.locator(".ts-frame").first.locator("img").get_attribute("src")
    assert asset in source
    result = API + "/blobs/" + picture["result_ref"]
    mask = API + "/blobs/" + picture["steps"][0]["mask_ref"]
    counts = page.evaluate("""async urls => {
      const body = new FormData()
      body.append("file", await (await fetch(urls[0])).blob(), "source.webp")
      body.append("params", JSON.stringify({convert:{format:"png"}}))
      const png = await fetch("/api/v1/ops/convert?output=bytes", {method:"POST",body})
      if (!png.ok) throw Error(await png.text())
      urls[0] = URL.createObjectURL(await png.blob())
      const bytes = await Promise.all(urls.map(async url => {
        const img = new Image()
        img.src = url
        await img.decode()
        const canvas = document.createElement('canvas')
        canvas.width = img.naturalWidth
        canvas.height = img.naturalHeight
        const context = canvas.getContext('2d')
        context.drawImage(img, 0, 0)
        return context.getImageData(0, 0, canvas.width, canvas.height).data
      }))
      URL.revokeObjectURL(urls[0])
      const [src, out, area] = bytes
      if (src.length !== out.length || src.length !== area.length) throw Error("Mask dimensions changed")
      let inside = 0, outside = 0
      for (let i = 0; i < src.length; i += 4) {
        if (src[i] !== out[i] || src[i+1] !== out[i+1] || src[i+2] !== out[i+2]) {
          if (area[i]) inside++
          else outside++
        }
      }
      return {inside, outside}
    }""", [source,result,mask])
    print("Mask pixel changes", counts, flush=True)
    assert counts["inside"] > 0 and counts["outside"] == 0


def journey(page, ids):
    page.goto(URL + "/studio/" + ids['cliff'])
    page.get_by_role('button', name='A little warmer').wait_for()
    shot(page, 'ideas')
    press(page, "Light")
    shot(page, "light")
    press(page, "A little warmer")
    one = wait_picture(ids["cliff"], 1)
    assert one["steps"][0]["params"]["saturation"] == 16
    page.wait_for_selector(".ts-picture img[src*='/blobs/']")
    shot(page, "adjust")
    press(page, "Test strip · Brightness")
    shot(page, 'strip')
    press(page, "-67")
    press(page, "Whole photo")
    press(page, "Paint an area")
    canvas = page.locator("canvas.ts-draw")
    box = canvas.bounding_box()
    page.mouse.move(box['x']+box['width']*.35, box['y']+box['height']*.5)
    page.mouse.down()
    page.mouse.move(box['x']+box['width']*.65, box['y']+box['height']*.5,steps=8)
    page.mouse.up()
    shot(page, "brush")
    press(page, "Use this area")
    page.get_by_role('button', name="Selected area").wait_for()
    painted=wait_picture(ids["cliff"], 1, lambda p: p["steps"][0].get("mask_ref"))
    assert painted["result_ref"] != one["result_ref"]
    check_pixels(page, ids["cliff"], painted)
    press(page, "Crop")
    uncropped = wait_picture(ids["cliff"], 2, lambda p: p["steps"][1]["params"]["width"] == 1536)
    press(page, "1:1")
    shape=page.locator(".ts-figure").bounding_box()
    assert abs(shape["width"]-shape["height"]) < 1
    shot(page,"crop")
    two = wait_picture(ids["cliff"], 2, lambda p: p["steps"][1]["params"]["width"] == 1024)
    assert two["steps"][0]["mask_ref"]
    assert two["steps"][0]["params"]["brightness"]==-67
    press(page, "Board")
    shot(page, "board")
    press(page, "Strip")
    press(page, "More")
    press(page, "Compare two")
    press(page, "Look closer")
    shot(page, "compare")
    press(page, "Undo")
    wait_picture(ids["cliff"], 2, lambda p: p["revision"] == uncropped["revision"])
    press(page, "Redo")
    wait_picture(ids["cliff"], 2, lambda p: p["revision"] == two["revision"])
    page.reload()
    page.get_by_role('button', name=re.compile("2 · Crop")).wait_for()
    print("Stored two steps and mask, undo/redo and reload passed", flush=True)
    words=page.get_by_role("textbox", name="Say what to change, or find a tool")
    words.fill("A little warmer, then black and white, then more colour")
    words.press("Enter")
    press(page,"Add these steps")
    press(page,"Step options")
    press(page,"Use an earlier step")
    press(page.get_by_role("dialog"),"The original")
    branch=wait_picture(ids["cliff"],5,lambda p:p["steps"][4].get("from")=="original")
    press(page,"Board")
    shot(page,"branch")
    press(page,"Strip")
    page.get_by_role("button",name=re.compile("^1 · Light")).click()
    timings=page.get_by_role("slider",name="Brightness").evaluate("""async node => {
      const assign = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set
      const timings=[]
      for (const level of [100,-100,15]) {
        const start = performance.now()
        assign.call(node, String(level))
        node.dispatchEvent(new Event("input",{bubbles:true}))
        await new Promise(requestAnimationFrame)
        const canvas=document.querySelector(".ts-picture canvas.ts-tone")
        if (!canvas?.width) throw Error("No preview in the next frame")
        const sample=canvas.getContext("2d").getImageData(canvas.width/2,canvas.height/2,1,1).data
        if (sample[3]!==255 || Math.abs(level)===100 && (level>0?sample[0]<225:sample[0]>30)) {
          throw Error("The next frame missed "+level+". Centre pixel was "+sample)
        }
        timings.push((performance.now()-start).toFixed(1))
      }
      return timings
    }""")
    print("Next-frame brightness measured at the actual centre pixel (ms)",timings,flush=True)
    after=wait_picture(ids["cliff"],5,lambda p:p["steps"][0]["params"]["brightness"]==15)
    assert [a["recipe"]!=b["recipe"] for a,b in zip(branch["steps"],after["steps"])]==[True,True,True,True,False]
    assert after["result_ref"]==branch["result_ref"]
    print("Only four dependent recipes changed. Fifth step kept its original output.",flush=True)


def phone_versions(chrome, asset):
    # Keep the full description available even when only the number will fit.
    for language, label, count in (
        ("en", None, "1 version"), ("ja", "日本語", "1 バージョン"), ("ar", "العربية", "نسخة واحدة"),
    ):
        page = page_for(chrome, phone=True, reduced_motion="reduce")
        try:
            if label:
                page.goto(URL + "/settings")
                press(page, "Larger")
                press(page, label)
                page.locator(f"html[lang={language}]").wait_for()
                page.set_viewport_size({"width": 320, "height": 700})
            page.goto(URL + "/studio/" + asset)
            page.locator(".ts-picture img").wait_for()
            title = page.locator(".ts-title")
            expect(title).to_have_accessible_description(count)
            page.evaluate("document.fonts.ready")
            assert title.evaluate("""button => {
                const r = button.getBoundingClientRect()
                const count = button.querySelector("small")
                return r.width >= 44 && r.height >= 44 && r.left >= 0 && r.right <= innerWidth &&
                    count.scrollWidth <= count.clientWidth && button.scrollWidth <= button.clientWidth
            }"""), (language, title.bounding_box(), title.inner_text())
            title.tap()
            expect(page.get_by_role("dialog")).to_be_visible()
            print(language, "phone versions menu fits and opens", flush=True)
        finally:
            page.context.close()


def main():
    ready()
    library, ids = seed(["cliff", "dog-snow", "tree", "beach", "harbour", "ines"], albums=True, portraits=True)
    with sync_playwright() as pw:
        chrome = pw.chromium.launch(executable_path=CHROME)
        page = page_for(chrome)
        page.set_default_timeout(18000)
        try:
            phone_versions(chrome, ids["tree"])
            journey(page, ids)
        except Exception:
            print(page.locator('body').inner_text()[:800], flush=True)
            shot(page, "error")
            raise
        finally:
            chrome.close()


if __name__ == "__main__":
    main()
