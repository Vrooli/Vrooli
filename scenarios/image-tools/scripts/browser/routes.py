"""Replay the observer contracts and inspect real, populated screens with axe."""
import json
from pathlib import Path
from browser import URL, CHROME, ready, page_for, sync_playwright
from seed import seed, request

BASE = Path(__file__).resolve().parents[2]
AXE = BASE / "ui/node_modules/axe-core/axe.min.js"
selectors = json.loads((BASE / "ui/src/consts/selectors.manifest.json").read_text())["selectors"]
cases = [json.loads(f.read_text()) for f in sorted((BASE / "bas/cases").rglob("*.json"))]


def inspect(page, path, selector):
    page.goto(URL + path)
    page.locator(selector).first.wait_for()
    page.evaluate("document.fonts.ready")
    page.wait_for_timeout(240)
    page.add_script_tag(path=str(AXE))
    problems = page.evaluate("""async () => {
      const {violations} = await axe.run({runOnly:{type:"tag",values:["wcag2a","wcag2aa","wcag21a","wcag21aa","wcag22aa"]}})
      return violations.map(v=>[v.id,v.impact,v.nodes.length,v.nodes[0].target,v.nodes[0].failureSummary.slice(-180)])
    }""")
    width=page.evaluate("document.documentElement.scrollWidth-innerWidth")
    if width>1: problems.append(["overflow",width])
    print(path, json.dumps(problems,ensure_ascii=False), flush=True)
    return len(problems)


if __name__ == "__main__":
    ready()
    lib,ids=seed(["cliff","dog-snow","ines","kofi","kofi-beach","tree","snow","mei"])
    subject=request("GET","/library/libraries/"+lib+"/subjects")["subjects"][0]["id"]
    violations=0
    with sync_playwright() as p:
        browser=p.chromium.launch(executable_path=CHROME)
        for phone in [False,True]:
            print("phone" if phone else "desktop",flush=True)
            page=page_for(browser,phone)
            for case in cases:
                nav,check=[n["action"] for n in case["nodes"]]
                path=nav["navigate"]["scenario_path"]
                key=check["assert"]["selector"].removeprefix("@selector/")
                violations+=inspect(page,path,selectors[key]["selector"])
            for path,target in [
                ("/",".photo-open img.photo-full"),("/photo/"+ids["cliff"],".tz-zoom img"),
                ("/person/"+subject,".photo-open"),("/studio/"+ids["cliff"],".ts-picture img")
            ]:
                violations+=inspect(page,path,target)
            page.context.close()
        browser.close()
    assert not violations, f"{violations} accessibility findings"
