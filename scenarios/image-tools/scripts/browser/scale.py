"""Measure first visible photo and the rendered window during sustained scrolling."""
import json
import os
from browser import CHROME, URL, page_for, ready, sync_playwright
from seed import request

ready()
with sync_playwright() as p:
    browser=p.chromium.launch(executable_path=CHROME)
    page=page_for(browser)
    pages=[]
    def record_page(response):
        if '/assets?' in response.url and 'preview=true' in response.url and response.ok:
            assets=response.json()['assets']
            pages.append({'assets':len(assets),'previews':sum(1 for a in assets if a.get('preview'))})
    page.on("response",record_page)
    page.goto(URL,wait_until='commit')
    page.wait_for_selector('.photo-open img.photo-full',timeout=22000)
    stats=page.evaluate("""async () => {
      const box=document.querySelector('.photo-scroll')
      const first=box.querySelector('.photo-full')
      await first.decode()
      const firstMs=Math.round(performance.now())
      const frame=()=>new Promise(resolve=>requestAnimationFrame(resolve))
      const samples=[]
      await frame()
      for(let i=0;i<160;i++){
        box.scrollBy({top:62})
        await frame()
        const rows=[...box.querySelectorAll('.photo-strip')].filter(r=>{const b=r.getBoundingClientRect();return b.top<innerHeight&&b.bottom>box.getBoundingClientRect().top})
        const images=rows.flatMap(r=>[...r.querySelectorAll("img")])
        samples.push({mounted:rows.length, full:images.some(m=>m.matches(".photo-full")&&m.naturalWidth>0),
          decoded:images.some(m=>m.naturalWidth>0), previews:images.filter(m=>m.matches(".photo-mini")).length,
          frame:i, top:box.scrollTop})
      }
      return {firstMs, miniatureOnly:samples.filter(r=>r.decoded&&!r.full).length, blankWindows:samples.filter(r=>!r.mounted).length, undecodedWindows:samples.filter(r=>!r.decoded).length,
        distance:box.scrollTop, mounted:box.querySelectorAll('img').length, frames:samples.length,
        missing:samples.filter(r=>!r.decoded)}
    }""")
    lib=request("GET","/library/libraries")["libraries"][0]["id"]
    stats["library"]=request("GET","/library/libraries/"+lib+"/summary")
    stats["pages"]=pages
    stats["indexed"]=os.getenv("IMAGE_TOOLS_COLD")!="1"
    print(json.dumps(stats),flush=True)
    assert stats["library"]["active"]==200000
    assert pages and pages[0]["assets"]==200
    if stats["indexed"]:
        assert all(p["previews"]==p["assets"] for p in pages), "Indexed photos must arrive with inline previews"
    assert stats["firstMs"]<1000 and stats["blankWindows"]==stats["undecodedWindows"]==0
    assert stats["mounted"]<120 and stats["distance"]>8500
    browser.close()
