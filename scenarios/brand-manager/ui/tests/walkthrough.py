"""Record an installed Manual library using only visible controls.

Pass an origin, output directory and the slug of a managed app with ideas.
No artwork edits, approvals, settings changes or delivery operations.
"""
from pathlib import Path
import json
import os
import sys
from playwright.sync_api import sync_playwright

origin, folder, slug = sys.argv[1:4]
out = Path(folder).resolve()
out.mkdir(parents=True, exist_ok=True)


def capture(browser, width, height, label):
    size = {"width":width,"height":height}
    context = browser.new_context(viewport=size, record_video_dir=out,
                                  record_video_size=size, has_touch=width<700)
    page = context.new_page()
    errors, stops, writes = [], [], []
    page.on("pageerror",lambda e: errors.append(str(e)))
    page.on("response",lambda r: errors.append([r.status,r.url]) if r.status>=400 else None)
    page.on("request",lambda r: writes.append([r.method,r.url]) if r.method not in ("GET","HEAD") and "/api/v1/" in r.url else None)
    page.on("console",lambda msg: errors.append(msg.text) if msg.type=="error" else None)
    page.set_default_timeout(12000)

    def stop(name, wait=1400):
        page.wait_for_timeout(wait)
        overflow = page.evaluate("document.documentElement.scrollWidth-innerWidth")
        if overflow > 1:
            errors.append([name,"page overflow",overflow])
        stops.append({"action":name,"url":page.url,"heading":page.locator("main h1,main h2").first.inner_text()})
        page.screenshot(path=out/f"{label}-{len(stops):02d}.png")
        print(label,name,errors[-1:],flush=True)

    def click(action, wait=1400):
        control = page.locator(f'[data-a="{action}"]:visible').first
        control.scroll_into_view_if_needed()
        page.wait_for_timeout(200)
        control.click()
        stop(action,wait)

    try:
        page.goto(origin)
        page.wait_for_selector("html[data-ready]")
        page.evaluate("document.fonts.ready")
        stop("library",2200)
        if width <= 700:
            main = page.locator("main")
            assert main.evaluate("m => m.getBoundingClientRect().bottom <= document.querySelector('.bot').getBoundingClientRect().top")
            assert main.evaluate("m => m.scrollHeight > m.clientHeight")
        assert page.locator("html").get_attribute("data-skin")=="manual"
        assert page.locator("#tour").count()==0
        click("open:"+slug,1800)
        click("apt",2000)
        click("scn:phone")
        click("scn:browser")
        click("night")
        if width>700:
            for scene in ("desktop","shop","print"):
                click("scn:"+scene)
        click("tab:logo",2100)
        click("mode:adjust",1800)
        click("mode:name")
        click("tab:guide")
        click("gm:agent")
        click("files")
        click("aud:designer")
        click("open:"+slug)
        click("tab:places")
        click("res:"+slug,1800)
        click("go:checks")
        click("go:activity")
        click("go:settings")
        click("set:look")
        click("go:library",1900)
    finally:
        context.close()
        page.video.save_as(out/(label+".webm"))
        page.video.delete()
        (out/(label+".json")).write_text(json.dumps(dict(stops=stops,errors=errors,writes=writes),indent=2))
    assert not errors and not writes,(errors,writes)


with sync_playwright() as automation:
    browser=automation.chromium.launch(executable_path=os.getenv("CHROMIUM_PATH"),
      args=["--use-gl=angle","--use-angle=swiftshader","--enable-unsafe-swiftshader","--ignore-gpu-blocklist"])
    try:
        if "phone" not in sys.argv[4:]:
            capture(browser,1440,1000,"desktop")
        if "desktop" not in sys.argv[4:]:
            capture(browser,390,844,"phone")
    finally:
        browser.close()
