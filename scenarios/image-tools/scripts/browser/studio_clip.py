"""Exercise clip tools on a two-second synthetic colour pattern."""
import os
import subprocess
import tempfile

from browser import API, CHROME, Path, URL, page_for, ready, requests, sync_playwright, time
from seed import request
from studio import press, shot, wait_picture


def test_clip():
    base="/library/libraries"
    assert not request("GET",base)["libraries"]
    base+="/"+request("POST",base,json={"name":"Clips","timezone":"UTC"})["id"]
    folder=request("POST",base+"/folders",json={"label":"Clips","settings":{
        "recursive":True,"preserve_hierarchy":True,"metadata_policy":"basic"}})
    with tempfile.TemporaryDirectory() as directory:
        clip=Path(directory)/"Pattern.mp4"
        subprocess.run(["ffmpeg","-nostdin","-v","error","-f","lavfi","-i","testsrc2=size=256x144:rate=12:duration=2",
                        "-pix_fmt","yuv420p","-c:v","libx264","-threads","1","-movflags","+faststart",str(clip)],check=True)
        row=request("POST",base+"/import",files={"file":(clip.name,clip.read_bytes(),"video/mp4")},
                    data={"source_folder_id":folder["id"],"relative_path":clip.name,"source_modified_at":"2026-12-26T12:00:00Z"})
        return row["asset"]["id"]


def finish(page, asset, count, operation):
    page.locator(".ts-run").click()
    # A qualified run decodes and reviews every frame twice on CPU.
    budget = 90 if os.getenv("IMAGE_TOOLS_QUALIFICATION_PYTHON") else 15
    deadline=time.monotonic()+budget
    doc = None
    while time.monotonic()<deadline:
        # The first click can return before the server publishes its revision.
        docs = request("GET","/steps",params={"kind":"picture","photo_id":asset})["items"]
        if not docs:
            time.sleep(.16)
            continue
        doc = docs[0]
        if len(doc["steps"])==count and doc["steps"][-1]["tool"]==operation:
            if doc["status"]=="completed":
                assert doc.get("result_ref") and not doc.get("error")
                return doc
            if doc["status"]=="failed":
                reason=doc["error"]
                if os.getenv("IMAGE_TOOLS_QUALIFICATION_PYTHON"):
                    raise AssertionError(f"Qualified {operation} was held: {reason}")
                assert "needed for safety review" in reason or "reviewer_unavailable" in reason, reason
                alert=page.get_by_role("alert")
                alert.get_by_text("This computer needs the safety checker before it can finish the clip.").wait_for()
                assert alert.get_by_role("button",name="Manage models").is_visible()
                assert not doc.get("result_ref") and not doc["steps"][-1].get("result_ref")
                shot(page,operation+"-held")
                if "selected model is not installed" in reason:
                    previous = page.url
                    press(alert, "Manage models")
                    details = page.get_by_role("dialog")
                    details.get_by_role("button", name="Download", exact=True).wait_for()
                    shot(page, "review-setup")
                    page.keyboard.press("Escape")
                    details.wait_for(state="hidden")
                    assert page.url == previous
                return doc
        time.sleep(.16)
    # A queued frame has not rendered. Report which boundary held this check
    # so a capacity refusal does not get mistaken for an encoder error.
    if doc is None:
        raise AssertionError(f"No revision published for {operation} after {budget}s")
    state = doc.get("active_job") or {"state": doc["status"]}
    raise AssertionError(f"No terminal result for {operation} after {budget}s, latest state {state}")


def run(page,asset):
    page.goto(URL+"/studio/"+asset)
    page.locator("video[controls]").wait_for()
    press(page,"Trim and tidy")
    page.get_by_role("spinbutton",name="Start",exact=True).fill("0.25")
    page.get_by_role("spinbutton",name="End",exact=True).fill("1.25")
    press(page,"A little warmer")
    shot(page,"clip")
    trim=finish(page,asset,1,"video_edit")
    params=trim["steps"][0]["params"]
    assert (params["start_ms"], params["end_ms"])==(250,1250)
    assert params["frame_operations"][0]["params"]["hue"]==-6
    count=1 if trim["status"]=="completed" else 0
    if count:
        press(page,"Close")
    else:
        press(page,"Undo")
        wait_picture(asset,0)
    press(page,"Save frames")
    page.locator("video").first.evaluate("el=>el.currentTime=0.5")
    page.get_by_text("0.50 s",exact=True).wait_for()
    press(page,"Save this frame")
    assert page.get_by_label("Frame times in milliseconds").input_value()=="500"
    still=finish(page,asset,count+1,"video_stills")
    assert still["steps"][-1]["params"]["timestamps_ms"]==[500]
    if still["status"]=="completed":
        png=requests.get(API+"/blobs/"+still["result_ref"],timeout=5)
        assert png.content.startswith(b"\x89PNG")
        shot(page,"still")
    press(page,"Undo")
    wait_picture(asset,count)
    if count:
        press(page,"Close")
    press(page,"Save as a loop")
    loop=finish(page,asset,count+1,"video_export_animation")
    if loop["status"]=="completed":
        gif=requests.get(API+"/blobs/"+loop["result_ref"],timeout=5)
        assert gif.content.startswith(b"GIF")
    for doc in (trim,still,loop):
        print(doc["steps"][-1]["tool"],"completed" if doc["status"]=="completed" else "withheld without reviewer",flush=True)


if __name__=="__main__":
    ready()
    asset=test_clip()
    with sync_playwright() as pw:
        chrome=pw.chromium.launch(executable_path=CHROME)
        page=page_for(chrome)
        try:
            run(page,asset)
        except Exception:
            print(page.locator("body").inner_text()[:700],flush=True)
            shot(page,"error-clip")
            raise
        finally:
            chrome.close()
