"""Forty synthetic test photos, including two too small for the saved crop."""
import re
import struct
import zlib
from concurrent.futures import ThreadPoolExecutor
from browser import CHROME, URL, page_for, ready, sync_playwright
from seed import request
from studio import press, shot, wait_picture


def dark_swatch(index):
    def chunk(kind, data):
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))

    w, h = (30, 20) if index in [8, 24] else (96, 64)
    header = struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0)
    row = b"\x00" + b"".join(bytes((index + 10, x, 52)) for x in range(w))
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", header) + chunk(b"IDAT", zlib.compress(row * h)) + chunk(b"IEND", b"")


def samples():
    base = "/library/libraries"
    assert not request("GET", base)["libraries"]
    base += "/" + request("POST", base, json={"name":"Swatches","timezone":"UTC"})["id"]
    folder = request("POST", base + "/folders", json={"label":"Samples","settings":{
        "recursive":True,"preserve_hierarchy":True,"metadata_policy":"basic"}})

    def upload(index):
        name = f"Swatch {index}.png"
        row = request("POST",base + "/import", files={"file":(name,dark_swatch(index),"image/png")},
                      data={"source_folder_id":folder["id"],"relative_path":name,
                            "source_modified_at":f"2026-12-01T01:00:{index:02}Z"})
        return row["asset"]["id"]

    with ThreadPoolExecutor(max_workers=3) as pool:
        return list(pool.map(upload, range(41)))


def exercise(page, ids):
    page.goto(URL + "/studio/" + ids[0])
    press(page, "Bring back the light")
    assert page.get_by_role("slider",name="Brightness").input_value()=="8"
    assert page.get_by_role("slider",name="Midtones").input_value()=="1.5"
    press(page, "Crop")
    press(page, "1:1")
    wait_picture(ids[0], 2, lambda d: d["steps"][1]["params"]["x"] == 16)
    press(page, "More")
    press(page, "Save as a tool")
    page.get_by_role("textbox", name="Tool name").fill("Square in daylight")
    page.get_by_role("checkbox", name="Brightness").check()
    press(page.get_by_role("dialog"), "Save as a tool")
    page.get_by_role("dialog").wait_for(state="hidden")
    saved = request("GET", "/steps", params={"kind":"tool"})["items"]
    tool = next(t for t in saved if t["title"]=="Square in daylight")
    assert len(tool["asks"])==1 and tool["asks"][0].endswith("/brightness")
    # Reopen from the saved shelf. A successful batch should prove replay,
    # including the one exposed control, without reusing the in-memory strip.
    press(page,"More")
    press(page,"Versions")
    press(page,"Start fresh")
    wait_picture(ids[0],0)
    press(page,"Done")
    page.wait_for_url(URL+"/")
    page.goto(URL+"/make")
    page.get_by_role("button",name=re.compile("Square in daylight")).click()
    press(page.get_by_role("dialog"),"Swatch 0")
    asks=page.get_by_role("dialog",name="Square in daylight")
    knob=asks.get_by_role("slider",name="Brightness")
    assert knob.input_value()=="8" and asks.get_by_role("slider").count()==1
    knob.press("ArrowRight")
    press(asks,"Add these steps")
    wait_picture(ids[0],2,lambda d: d["steps"][0]["params"]["brightness"]==9)
    press(page, "More")
    press(page, "Do this to more")
    picker = page.get_by_role("dialog")
    assert picker.get_by_role("button", name="Try 3 first").is_disabled()
    picker.get_by_role("button", name="Swatch 1", exact=True).wait_for()
    press(picker, "All")
    picker.get_by_text("40 chosen", exact=True).wait_for()
    press(picker, "Try 3 first")
    picker.get_by_role("button", name="Do the rest").wait_for()
    picker.get_by_text("3 / 40 photos done").wait_for()
    shot(page, "batch-three")
    print("First three finished", flush=True)
    press(picker, "Do the rest")
    picker.get_by_role("button",name="Undo all").wait_for(timeout=60000)
    picker.get_by_text("38 / 40 photos done").wait_for()
    picker.get_by_text("2 to look at").wait_for()
    shot(page, "batch-misses")
    docs=request("GET","/steps",params={"kind":"picture"})["items"]
    assert all(d["steps"][0]["params"]["brightness"]==9 for d in docs)
    assert {d["photo_id"] for d in docs if d["status"]=="failed"} == {ids[8],ids[24]}
    print("Remaining 37 finished", flush=True)
    press(picker, "Undo all")
    picker.get_by_role("button",name="Done").wait_for(timeout=30000)
    docs=request("GET","/steps",params={"kind":"picture"})["items"]
    assert len(docs)==41 and all(d["photo_id"]==ids[0] or not d["steps"] for d in docs)
    print("One-tap light, saved tool, three first, 38 successes, two bounds errors, all forty restored",flush=True)


if __name__=="__main__":
    ready()
    ids = samples()
    with sync_playwright() as pw:
        chrome = pw.chromium.launch(executable_path=CHROME)
        page = page_for(chrome)
        page.set_default_timeout(30000)
        try:
            exercise(page, ids)
        except Exception:
            print(page.locator("body").inner_text()[:800], flush=True)
            shot(page, "error-batch")
            raise
        finally:
            chrome.close()
