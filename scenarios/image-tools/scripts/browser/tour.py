"""Record genuine browser input on the disposable app. Requires Web Studio v4.1 fixtures."""
from io import BytesIO
import json
import os
from pathlib import Path
import time
from PIL import Image
from playwright.sync_api import expect
from browser import API, CHROME, URL, page_for, ready, sync_playwright
from journeys import button, cliff_ideas, tile
from seed import seed, request

OUT=Path(os.environ["IMAGE_TOOLS_RECORDING"]).resolve()
PHONE=os.environ.get("IMAGE_TOOLS_PHONE")=="1"
WIDTH,HEIGHT=(390,790) if PHONE else (1440,906)
DEVICE="phone" if PHONE else "desktop"


def shot(page, name, wait=920):
    page.evaluate("document.fonts.ready")
    page.wait_for_timeout(wait)
    page.screenshot(path=OUT/(DEVICE+"-"+name+".png"))
    print(DEVICE,name,round(time.monotonic()-started,1),flush=True)


def pictures(page):
    page.wait_for_function("""()=>{
      const visible=[...document.querySelectorAll("img")].filter(i=>{
        const r=i.getBoundingClientRect()
        return r.width>1 && r.height>1 && r.top<innerHeight && r.bottom>0 && r.left<innerWidth && r.right>0
      })
      return visible.length && visible.every(i=>i.naturalWidth>0)
    }""")


def tap(el):
    if PHONE: el.tap()
    else:
        el.hover()
        el.page.wait_for_timeout(170)
        el.click(delay=90)


def press(page, name):
    tap(button(page,name))


def visit(page, name):
    tap(page.get_by_role("link",name=name,exact=True))


def quick(page, text):
    page.keyboard.press("Control+k")
    field = page.get_by_role("combobox", name="Find a tool or setting")
    field.wait_for()
    field.press_sequentially(text, delay=103)
    shot(page, "find-" + text.lower(), 860)
    tap(page.get_by_role("dialog", name="Quick actions").get_by_role("option").first)


def tools_and_spending(page):
    """Use the same public catalog and quote as setup, without fetching weights."""
    if PHONE:
        press(page, "Models")
    else:
        quick(page, "Models")
    page.get_by_role("meter").wait_for()
    search = page.get_by_role("searchbox")
    page.locator(".ht-model").first.wait_for()
    shot(page, "models")
    search.press_sequentially("klein", delay=135)
    row = page.locator(".ht-model").filter(has_text="FLUX.2 [klein] 4B")
    tap(row.locator(".ht-open"))
    page.get_by_role("dialog").wait_for()
    shot(page, "storage", 1850)
    press(page, "Close")
    page.get_by_role("dialog").wait_for(state="hidden")
    if PHONE:
        visit(page, "Computer")
        page.locator("#spending").scroll_into_view_if_needed()
    else:
        quick(page, "Spending")
    page.locator(".tz-usage").wait_for()
    tap(page.get_by_text("How these amounts work", exact=True))
    shot(page, "spending", 1730)
    press(page, "Nothing")
    expect(page.get_by_role("spinbutton")).to_have_value("0")
    shot(page, "confirm", 1220)
    press(page, "Apply")
    page.get_by_text("Paid work is off", exact=True).wait_for()
    assert request("GET", "/safety/settings")["monthly_usd"] == 0
    shot(page, "limit", 1350)


def desktop(page, ids):
    search=page.get_by_role("searchbox")
    search.click()
    search.press_sequentially("Kofi at the beach", delay=92)
    tile(page,"Stick").wait_for()
    expect(page.locator(".photo-open")).to_have_count(1)
    pictures(page)
    shot(page,"search")
    search.press("Escape")
    tile(page,"Tree up").wait_for()
    pictures(page)
    page.mouse.move(980,690)
    for _ in range(17):
        page.mouse.wheel(0,95)
        page.wait_for_timeout(59)
    tile(page,"Cliff walk").wait_for()
    pictures(page)
    shot(page,"coast")
    tap(tile(page,"Cliff walk"))
    page.locator(".tz-zoom img").wait_for()
    pictures(page)
    shot(page,"viewer",1450)
    press(page,"Details")
    page.get_by_text("Check before selling",exact=True).wait_for()
    shot(page,"details",1250)
    press(page,"Close")
    page.wait_for_timeout(500)
    press(page,"Edit")
    cliff_ideas(page)
    pictures(page)
    shot(page,"studio",1700)
    press(page,"A little warmer")
    stage=page.locator(".ts-picture img[src*='/blobs/']")
    stage.wait_for()
    shot(page,"light")
    slider=page.get_by_role("slider",name="Brightness")
    box=slider.bounding_box()
    y=box["y"]+box["height"]/2
    x=box["x"]+box["width"]/2
    page.mouse.move(x,y)
    page.mouse.down()
    page.mouse.move(x-0.12*box["width"],y,steps=14)
    page.mouse.move(x+0.04*box["width"],y,steps=17)
    page.mouse.up()
    page.wait_for_timeout(580)
    stage.wait_for()
    press(page,"Crop")
    press(page,"1:1")
    stage.wait_for()
    page.wait_for_function("""()=>document.querySelector(".ts-picture img")?.naturalWidth===1024""")
    shot(page,"crop",1400)
    press(page,"Board")
    shot(page,"board",1150)
    press(page,"Strip")
    press(page,"Send out")
    page.get_by_role("dialog").wait_for()
    page.get_by_role("button",name="Full size").click()
    expect(button(page,"Save to Downloads")).to_be_enabled(timeout=12000)
    shot(page,"send",1400)
    with page.expect_response(lambda r:r.url.endswith("/safety/send")) as result,page.expect_download() as delivery:
        press(page,"Save to Downloads")
    assert result.value.status==200
    receipt=result.value.headers["x-decision-id"]
    path=OUT/delivery.value.suggested_filename
    delivery.value.save_as(path)
    with Image.open(BytesIO(path.read_bytes())) as image:
        assert image.size==(1024,1024) and image.format=="PNG"
    press(page,"Done")
    search.wait_for()
    pictures(page)
    shot(page,"kept",1100)
    if button(page,"Dismiss").is_visible(): press(page,"Dismiss")
    visit(page,"Collections")
    page.locator(".tz-people img").first.wait_for()
    pictures(page)
    shot(page,"collections")
    visit(page,"Make")
    page.locator(".main h1").wait_for()
    pictures(page)
    shot(page,"make")
    visit(page,"Toolkit")
    button(page,"Models").wait_for()
    shot(page,"toolkit",1350)
    tools_and_spending(page)
    visit(page,"Photos")
    pictures(page)
    shot(page,"finish",1300)
    history=request("GET","/steps",params={"photo_id":ids["cliff"],"kind":"picture"})["items"][0]
    assert history["status"]=="completed" and len(history["steps"])==2
    return {"decision":receipt,"download":path.name,"bytes":path.stat().st_size,
        "steps":[step["tool"] for step in history["steps"]],"revision":history["revision"]}


def phone(page, ids):
    visit(page,"Collections")
    page.locator(".tz-people img").first.wait_for()
    pictures(page)
    shot(page,"collections",1210)
    visit(page,"Biscuit")
    tile(page,"Cliff walk").wait_for()
    pictures(page)
    shot(page,"pet")
    tap(tile(page,"Cliff walk"))
    page.locator(".tz-zoom img").wait_for()
    pictures(page)
    shot(page,"viewer",1200)
    page.touchscreen.tap(194,388)
    page.wait_for_timeout(95)
    page.touchscreen.tap(194,388)
    button(page,"Fit photo").wait_for()
    shot(page,"zoom")
    press(page,"Fit photo")
    press(page,"Edit")
    cliff_ideas(page)
    pictures(page)
    shot(page,"studio",1300)
    press(page,"A little warmer")
    page.locator(".ts-picture img[src*='/blobs/']").wait_for()
    shot(page,"edit")
    press(page,"Done")
    tile(page,"Tree up").wait_for()
    pictures(page)
    shot(page,"kept")
    if button(page,"Dismiss").is_visible(): press(page,"Dismiss")
    tap(tile(page,"Tree up"))
    page.locator(".tz-zoom img").wait_for()
    pictures(page)
    press(page,"Favourite")
    expect(button(page,"Favourite")).to_have_attribute("aria-pressed","true")
    shot(page,"favourite",1000)
    press(page,"Send out")
    tap(page.get_by_role("button",name="Square post"))
    expect(button(page,"Save")).to_be_enabled(timeout=12000)
    shot(page,"send",1150)
    with page.expect_download() as delivery:
        press(page,"Save")
    path=OUT/delivery.value.suggested_filename
    delivery.value.save_as(path)
    with Image.open(path) as image:assert image.size==(1080,1080)
    page.wait_for_timeout(610)
    press(page,"Back")
    visit(page,"Make")
    page.locator(".main h1").wait_for()
    pictures(page)
    shot(page,"make")
    visit(page,"Toolkit")
    button(page,"Models").wait_for()
    shot(page,"toolkit",1200)
    tools_and_spending(page)
    visit(page,"Photos")
    pictures(page)
    shot(page,"finish",1200)
    history=request("GET","/steps",params={"photo_id":ids["cliff"],"kind":"picture"})["items"][0]
    assert history["status"]=="completed" and len(history["steps"])==1
    return {"revision":history["revision"],"download":path.name,"bytes":path.stat().st_size}


if __name__=="__main__":
    ready()
    OUT.mkdir(parents=True,exist_ok=True)
    lib,ids=seed(portraits=True)
    with sync_playwright() as p:
        browser=p.chromium.launch(executable_path=CHROME)
        started=time.monotonic()
        page=page_for(browser,PHONE,record_video_dir=OUT,record_video_size={"width":WIDTH,"height":HEIGHT})
        errors=[]
        page.on("pageerror",lambda e:errors.append(str(e)))
        page.set_default_timeout(10500)
        try:
            page.goto(URL)
            tile(page,"Tree up").wait_for()
            pictures(page)
            shot(page,"photos",1400)
            report=(phone if PHONE else desktop)(page,ids)
            assert not errors,errors
            (OUT/(DEVICE+".json")).write_text(json.dumps(report,indent=2))
        except Exception:
            print(page.url,page.locator("body").inner_text()[:500],flush=True)
            page.screenshot(path=OUT/(DEVICE+"-failure.png"))
            raise
        finally:
            video=page.video
            page.context.close()
            Path(video.path()).replace(OUT/(DEVICE+".webm"))
            browser.close()
