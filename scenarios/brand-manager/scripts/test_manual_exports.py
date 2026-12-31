"""Run the production art scripts without mutating the operator's library.

Requires Python playwright, pillow and psd-tools plus Chromium and WebKit.
CHROMIUM may point to an existing Chrome binary.
"""

import base64
import io
import json
import os
import re
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
from zipfile import ZipFile
import xml.etree.ElementTree as ET

from PIL import Image
from playwright.sync_api import sync_playwright
from psd_tools import PSDImage

ROOT = Path(__file__).resolve().parents[1]
MANUAL = ROOT / "ui/src/features"
sys.path.insert(0, str(ROOT.parent / "image-tools/scripts"))
from test_logo_layers import install_operation

EXERCISE = """async()=>{
  const tile=Engine.mk(120),ctx=tile.getContext("2d")
  for(const ink of ["#ffffff","#101010"]){
    ctx.fillStyle=ink;ctx.fillRect(10,10,80,80)
    document.body.insertAdjacentHTML("beforeend",aimg({src:tile.toDataURL(),v:true}))
  }
  const thumbs=[...document.querySelectorAll("img[data-idea]")]
  await Promise.all(thumbs.map(i=>new Promise((resolve,reject)=>{
    i.addEventListener("load",resolve,{once:true})
    i.addEventListener("error",reject,{once:true})
  })))
  if(thumbs.length!==2||thumbs[0].style.background===thumbs[1].style.background)throw Error("Missing idea contrast")
  const canvas=Engine.mk(1024),g=canvas.getContext('2d')
  g.fillStyle="#102030";g.fillRect(0,0,1024,1024)
  // These single-pixel bars disappear if the source is downsized.
  for(let i=100;i<240;i+=2){g.fillStyle="#ffffff";g.fillRect(i,150,1,240)}
  g.fillStyle="#ffffff";g.fillRect(200,500,210,250)
  g.fillStyle="#35bc98";g.fillRect(550,300,200,280)
  const src=canvas.toDataURL()
  const b=discovered({s:"art",n:"Museum",k:"own",i:true,icon:src,d:"Our collection"})
  const original=await shotC(b,1024,{round:0})
  if(original.toDataURL()!==src)throw Error("Lost original detail")
  b.m=await wholeModel(b.m)
  const before=serialize(b)
  await findLayers(b)
  if(serialize(b)!==before)throw Error("Viewing the bench wrote to the brand")
  const m=b.m
  if(m.layers.length<2)throw Error("At least two layers expected")
  const render=async model=>(await shotC({...b,m:model},512)).toDataURL()
  const joined=await render(m)
  if(joined!==await render({...m,layers:null}))throw Error("Untouched layers changed the icon")
  if(joined===await render({...m,layers:m.layers.slice(0,-1)}))throw Error("Deleted top layer is still visible")
  m.layers[0].name="Café"
  m.layers[1].name="Green"
  m.layers.push({id:"extra",shape:"star",name:"Star",ink:"#ee5500",size:.4,x:.2,rot:10})
  const edited=await render(m)
  const saved=JSON.parse(serialize(b))
  if(saved.m._autoLayers||edited===joined||edited!==await render(saved.m))throw Error("Layer round trip")
  b.sh={extra:{mat:"metal",lift:2}}
  SV.fin="enamel"
  const lit=await showCanvas(b,512,{ap:1})
  if(!Engine.seenOn(lit,'#ffffff'))throw Error("Missing display")
  if(edited!==await render(m))throw Error("Display finish leaked into production files")
  R={p:"files",aud:"all",id:b.id}
  cur=b
  document.body.innerHTML='<main id="m"></main><div id="toast"></div>'
  V.files(document.querySelector("main"))
  await A.fsel("show/logo-measured.svg")
  const drawing=document.querySelector("#fv img")
  if(!drawing || !drawing.naturalWidth || drawing.style.width==="0px")throw Error("Missing SVG preview")
  await A.fsel("README.md")
  if(!document.querySelector("#ft")?.textContent.includes("tokens.json"))throw Error("Missing README preview")
  const listed=document.querySelectorAll(".fl").length
  await A.saveZip()
  if(!document.getElementById("toast").textContent.includes("made"))throw Error(document.getElementById("toast").textContent)
  return {listed,gpu:Scene.ok,layers:m.layers.map(l=>l.name),lit:lit.toDataURL(),flat:edited}
}"""


def check_index(files):
    readme = files.read("README.md").decode()
    indexed = re.findall(r"^- `([^`]+)`", readme, re.MULTILINE)
    assert sorted(indexed) == sorted(set(files.namelist()) - {"README.md"}), readme
    assert "version 0" not in files.read("guide.md").decode().lower()
    assert "draft" in json.loads(files.read("tokens.json"))["$description"]


def inspect(archive, layer_names, listed):
    with ZipFile(archive) as files:
        assert files.testzip() is None
        assert len(files.namelist()) == len(set(files.namelist()))
        assert len(files.namelist()) == listed
        assert listed >= 42
        check_index(files)
        paths = set(files.namelist())
        assert {"logo/icon.png", "logo/symbol.png", "design/logo-layers.psd"} <= paths
        manifest = json.loads(files.read("web/site.webmanifest"))
        for icon in manifest["icons"]:
            picture = Image.open(io.BytesIO(files.read("web/" + icon["src"])))
            assert picture.size == tuple(map(int, icon["sizes"].split("x")))
        head = files.read("web/head.html").decode()
        for path in re.findall(r'href="/([^"]+)"', head):
            assert "web/" + path in paths, path
        assert "plugin/" + json.loads(files.read("plugin/plugin-brand.json"))["icon"] in paths
        for name in files.namelist():
            data = files.read(name)
            assert data, name
            if name.endswith((".png", ".ico", ".icns")):
                picture = Image.open(io.BytesIO(data))
                picture.load()
                if name == "ios/icon-1024.png":
                    assert picture.size == (1024, 1024)
                    assert picture.convert("RGBA").getchannel("A").getextrema() == (
                        255,
                        255,
                    )
                if name.endswith(".ico"):
                    assert (16, 16) in picture.ico.sizes()
            elif name.endswith((".json", ".webmanifest")):
                json.loads(data)
            elif name.endswith(".svg"):
                ET.fromstring(data)
            elif name.endswith(".psd"):
                psd = PSDImage.open(io.BytesIO(data))
                assert psd.size == (1024, 1024)
                assert [layer.name for layer in psd] == ["Background", *layer_names]
                assert psd.composite().getbbox() is not None
        print(
            f"{len(files.namelist())} files verified with {len(layer_names) + 1} PSD layers"
        )


def load_editor(page, fallback=False):
    install_operation(page)
    if fallback:
        page.evaluate("location.hash='no3d'")
    # Exercise all shipped scripts in production order, with no persistence.
    page.evaluate("""() => {
        globalThis.services = {createSaveQueue: () => ({
            schedule() {},
            flush() { throw Error("Unexpected workspace write") }
        })};
    }""")
    for name in json.loads((MANUAL.parent / "manual.json").read_text()):
        page.add_script_tag(path=MANUAL / f"{name}.js")


def run(directory):
    with sync_playwright() as playwright:
        for engine in (playwright.chromium, playwright.webkit):
            executable = (
                os.getenv("CHROMIUM")
                if engine == playwright.chromium
                else os.getenv("WEBKIT")
            )
            browser = engine.launch(executable_path=executable)
            page = browser.new_page()
            errors = []
            page.on("pageerror", lambda error: errors.append(str(error)))
            load_editor(page)
            assert not errors, errors
            with page.expect_download(timeout=90000) as pending:
                result = page.evaluate(EXERCISE)
            archive = directory / (engine.name + ".zip")
            pending.value.save_as(archive)
            print(engine.name, "WebGL" if result["gpu"] else "2D")
            for kind in ("flat", "lit"):
                (directory / f"{engine.name}-{kind}.png").write_bytes(
                    base64.b64decode(result[kind].split(",")[1])
                )
            inspect(archive, result["layers"], result["listed"])
            assert not errors, errors
            if engine == playwright.chromium and result["gpu"]:
                with page.expect_download(timeout=90000) as clip:
                    page.evaluate("A.clip()")
                output = directory / clip.value.suggested_filename
                clip.value.save_as(output)
                assert output.stat().st_size > 4096
                print(f"Clip {output.name} ({output.stat().st_size} bytes)")
            assert not errors, errors
            if engine == playwright.chromium:
                fallback = browser.new_page()
                fallback.on("pageerror", lambda error: errors.append(str(error)))
                load_editor(fallback, fallback=True)
                with fallback.expect_download(timeout=90000) as pending:
                    result = fallback.evaluate(EXERCISE)
                archive = directory / "chromium-fallback.zip"
                pending.value.save_as(archive)
                inspect(archive, result["layers"], result["listed"])
                assert not result["gpu"]
                assert not errors, errors
                assert result["flat"] == page.evaluate(
                    "shotC(cur,512).then(c=>c.toDataURL())"
                )
                print("2D fallback preserved the production icon")
            with page.expect_download() as text:
                page.evaluate("""async () => {
                    cur=discovered({s:"name",n:"Name only",d:"No logo",k:"na"})
                    R={p:"files",aud:"dev",id:cur.id}
                    V.files(document.querySelector("main"))
                    await A.saveZip()
                }""")
            archive = directory / (engine.name + "-text.zip")
            text.value.save_as(archive)
            with ZipFile(archive) as files:
                assert files.testzip() is None
                assert sorted(files.namelist()) == ["README.md", "cli/brand.txt", "guide.md", "tokens.json"]
                check_index(files)
                assert "logo/" not in files.read("guide.md").decode()
            assert not errors, errors
            page.evaluate("""() => {
                Object.keys(TYPE).forEach(kind=>offT.add(kind))
                V.files(document.querySelector("main"))
                if(!document.querySelector("#sv").disabled || document.querySelector(".fl"))
                    throw Error("Empty folder offered for download")
            }""")
            print("Text-only guide, disabled outputs and file references verified")
            browser.close()


if __name__ == "__main__":
    with TemporaryDirectory() as temporary:
        directory = Path(sys.argv[1] if len(sys.argv) > 1 else temporary)
        directory.mkdir(exist_ok=True, parents=True)
        run(directory)
