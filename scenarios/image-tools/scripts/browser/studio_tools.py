"""Open every instant Studio card from the manifest and decode its saved output."""
import json
import os
import time
from pathlib import Path
from browser import API, URL, CHROME, page_for, ready, sync_playwright
from seed import seed, request, WORK
from studio import shot


def run(page, asset, tool):
    operation = tool["id"]
    page.goto(f"{URL}/studio/{asset}?tool={operation}", wait_until="domcontentloaded")
    panel = page.locator(".ts-panel")
    panel.locator(".ts-heading").wait_for()
    if operation == "overlay":
        panel.get_by_role("textbox", name="Words", exact=True).fill("To the coast")
    elif operation == "resize":
        panel.get_by_role("button",name="50%",exact=True).click()
    elif operation == "adjust":
        panel.get_by_role("slider", name="Brightness", exact=True).press("ArrowRight")
    elif operation == "crop":
        panel.get_by_role("button", name="1:1", exact=True).click()
    end = time.monotonic() + (120 if operation=="overlay" else 10)
    while time.monotonic() < end:
        items = request("GET", "/steps", params={"photo_id":asset, "kind":"picture"})["items"]
        doc = items[0] if items else {}
        if doc.get("error"):
            if (operation=="overlay" and not os.getenv("IMAGE_TOOLS_TRYOUT_ROOT") and
                    "reviewer_unavailable" in doc["error"]):
                assert not doc.get("result_ref")
                page.get_by_role("button", name="Manage models", exact=True).wait_for()
                return "held for missing reviewer"
            raise AssertionError(doc["error"])
        if doc.get("status") == "completed":
            assert [s["tool"] for s in doc["steps"]] == [operation]
            ref = doc["result_ref"]
            dims = page.evaluate("""async url => {
              const img = new Image()
              img.src = url
              await img.decode()
              return [img.naturalWidth,img.naturalHeight]
            }""", API + "/blobs/" + ref)
            assert min(dims)>0, dims
            params=doc["steps"][0].get("params",{})
            if operation=="resize" and params.get("fit")!="stretch":
                time.sleep(.15)
                continue
            if operation=="resize":
                assert dims==[params["width"],params["height"]], (dims,params)
            if operation=="crop" and dims[0]!=dims[1]:
                time.sleep(.2)
                continue
            overflow = page.evaluate("""() => [...document.querySelectorAll('.ts-panel, .ts-body, .ts-heading, .ts-bar')]
              .filter(n=>n.clientWidth && n.scrollWidth > n.clientWidth+2).map(n=>[n.className,n.scrollWidth,n.clientWidth])""")
            page.locator(".ts-job").wait_for(state="hidden", timeout=10000)
            shot(page, operation)
            assert not overflow, overflow
            return dims
        time.sleep(.25)
    raise AssertionError((operation,doc.get("status"),panel.inner_text()[:240]))


def main():
    ready()
    manifest = Path(__file__).resolve().parents[2] / "api/internal/capability/manifests.seed.json"
    cards = [m for m in json.loads(manifest.read_text())["manifests"]
             if m["engine"] == "compute" and m["where"] == "card"]
    text = (WORK/"pictures/photos.js").read_text()
    pictures, _ = json.JSONDecoder().raw_decode(text[text.index("{"):])
    _, ids = seed(list(pictures)[:len(cards)], albums=False)
    failures = []
    with sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=CHROME)
        pages = [page_for(browser, mobile) for mobile in (False,True)]
        for page in pages:
            page.on("pageerror",lambda exc: failures.append(str(exc)))
        for i, (tool, asset) in enumerate(zip(cards,ids.values(),strict=True)):
            page = pages[i%2]
            try:
                print(tool["id"],run(page,asset,tool),flush=True)
            except Exception as exc:
                failures.append([tool["id"],str(exc)[:300]])
                print("Card error",failures[-1],flush=True)
                shot(page,tool["id"]+"-error")
        browser.close()
    assert not failures, failures
    print(len(cards),"instant cards checked")


if __name__=="__main__":
    main()
