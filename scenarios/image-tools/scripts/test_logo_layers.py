"""Exercise the browser operation. Optionally supply a directory of real icons."""
import base64
import mimetypes
import os
from pathlib import Path
import sys
from playwright.sync_api import sync_playwright

SOURCE = Path(__file__).resolve().parents[1] / "core/logo-layers.js"

CHECK = """async src=>{
  const {N,getSplit,getSym,layerCv,layersFor,mk}=LogoLayers
  const px=c=>c.getContext("2d").getImageData(0,0,N,N).data
  const fixture=!src
  if(fixture){
    const c=mk(N),g=c.getContext("2d")
    g.fillStyle="#163b59";g.fillRect(0,0,N,N)
    g.fillStyle="#ffffff";g.fillRect(200,200,180,400)
    g.fillStyle="#e89e31";g.fillRect(510,500,300,200)
    src=c.toDataURL()
  }
  const m={src},s=await getSplit(m),y=await getSym(m)
  if(fixture && (s.bg.a!="#163b59"||s.bg.kind!="solid"))throw Error(JSON.stringify(s.bg))
  const expected=px(y.c),results={}
  for(const how of ["c","p"]){
    const layers=await layersFor(m,how)
    if(fixture&&layers?.length!==2)throw Error("missing layers: "+how)
    if(!layers)continue
    const composite=mk(N),g=composite.getContext("2d")
    // Explicitly reassemble the saved masks, bypassing the editor fast path.
    for(const l of JSON.parse(JSON.stringify(layers))){
      const r=await layerCv(m,l,layers.slice(l.o+1))
      g.drawImage(r.c,0,0)
    }
    const actual=px(composite)
    for(let i=0;i<actual.length;i++)if(actual[i]!==expected[i])throw Error("incorrect mask "+how+" at channel "+i)
    results[how]=layers.length
  }
  return {bg:s.bg?.kind||"clear",fitError:+s.fitErr.toFixed(4),...results}
}"""


def install_operation(page):
    def serve(route):
        name = route.request.url.split("/")[-1]
        if name in ("logo-layers.js", "logo-layer-core.js", "logo-layer-worker.js"):
            route.fulfill(path=SOURCE.with_name(name), content_type="application/javascript")
        else:
            route.fulfill(body="<html></html>", content_type="text/html")
    page.route("http://layers.test/**", serve)
    page.goto("http://layers.test/")
    page.add_script_tag(url="/logo-layers.js", type="module")
    page.wait_for_function("!!globalThis.LogoLayers")


def check(directory=None):
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=os.getenv("CHROMIUM"))
        page = browser.new_page()
        install_operation(page)
        print("reference", page.evaluate(CHECK, None), flush=True)
        if directory:
            for path in sorted(Path(directory).iterdir()):
                mime = mimetypes.guess_type(path)[0] or ""
                if not mime.startswith("image/"):
                    continue
                data = base64.b64encode(path.read_bytes()).decode()
                print(path.name, page.evaluate(CHECK, f"data:{mime};base64,{data}"), flush=True)
        browser.close()


if __name__ == "__main__":
    check(*sys.argv[1:])
