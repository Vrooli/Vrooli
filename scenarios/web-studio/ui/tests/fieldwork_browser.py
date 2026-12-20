"""Exercise the built guide and actual CLI handoff against a running Studio."""
import argparse
import json
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright, expect


def exercise(browser, url, width):
    page = browser.new_page(viewport={"width": width, "height": 960}, has_touch=width < 500)
    errors = []
    page.set_default_timeout(4500)
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.goto(url.rstrip("/") + "/#/system")
    guide = page.frame_locator("#fieldwork")
    find = guide.locator
    expect(find(".scene")).to_be_visible()
    assert find("body").evaluate("() => document.documentElement.scrollWidth <= innerWidth")

    find(".route button").nth(1).click()
    expect(find(".title")).to_have_text("Mirror Lake")
    find(".run").click()
    expect(find(".track input")).not_to_have_value("0")
    find(".run").click()
    find(".track input").press("End")
    expect(find(".track input")).to_have_value("100")
    find(".mast button").click()
    # The interactive explanation should expose a single live specimen.
    expect(find(".controls")).to_have_count(0)
    find("#nextLeaf").click()
    find("input[value=old]").check()
    find(".mast button").click()
    find("input[value=new]").check()
    find("#nextLeaf").click()
    find(".mast button").click()
    expect(find("#observation")).to_contain_text("stayed in place")
    find("#nextLeaf").click()
    find("#keep").check()
    find("#roll").click()
    expect(find("#number")).to_have_value("732")
    find("#restore").click()
    expect(find("#number")).to_have_value("731")
    find("#number").fill("732")
    find("#number").press("Enter")
    find("#number").blur()
    expected = find(".spec").evaluate("() => active().inputs.fields")
    find("#leaf [data-action=receipt]").click()
    find('#modal [data-action="edit 0"]').click()
    expect(find(".bottom input")).to_have_value("732")
    seed = find(".bottom input")
    for value in ("0", "732"):
        seed.fill(value)
        seed.blur()
        expect(seed).to_have_value(value)
    assert find(".spec").evaluate("() => active().inputs.fields") == expected
    find('[data-action=guide]').click()
    expect(find("#number")).to_have_value("732")
    find("#continue").focus()
    find("#continue").press("Enter")
    expect(find(".bottom input")).to_have_value("732")
    expect(find(".fields")).to_have_count(0)
    find('[data-action="more"]').click()
    find('a[href$="/system/evidence"]').click()
    page.get_by_text("Back to Fieldwork").click()
    expect(find(".mast button")).to_have_attribute("aria-pressed", "true")
    if find(".run").count():
        find(".run").click()
    page.emulate_media(reduced_motion="reduce")
    expect(find(".run")).to_have_count(0)
    find(".track input").press("Home")
    expect(find(".track input")).to_have_value("0")

    find('[data-action="more"]').click()
    find('[data-action="growth"]').first.click()
    find('#modal [data-action="sources"]').first.click()
    expect(find("#modal a").first).to_be_visible()
    find("#close").click()
    find('[data-change="identity"]').select_option("match")
    find('[data-action="section 5"]').click()
    find('[data-key="speed"][data-change="setChoice"]').select_option(index=0)
    speed = find("#fspeed").input_value()
    find('[data-action="shuffle"]').click()
    expect(find("#fspeed")).to_have_value(speed)
    find('[data-action="more"]').click()
    find('[data-action="feedback"]').click()
    find("#note").fill("Check <map> continuity")
    find('[data-action="queueIssue"]').click()
    find("#close").click()
    find('[data-action="more"]').click()
    find('[data-action="history"]').click()
    find('[data-action="receipt 0"]').click()

    with TemporaryDirectory() as folder:
        work = Path(folder)
        with page.expect_download() as download:
            find('[data-action="downloadDecisions"]').click()
        download.value.save_as(work / "decisions.json")
        (work / "brief.md").write_text("Compare three walks and save one.")
        subprocess.run(["web-studio", "inputs", "compose", ".", "fieldwork",
                        "--brief", "brief.md", "--decisions", "decisions.json"],
                       check=True, cwd=work, stdout=subprocess.DEVNULL)
        trace = json.loads((work / ".studio/inputs/fieldwork.json").read_text())
        assert "Check <map> continuity" in trace["prompt"]
        assert trace["motion"] == "auto"
        assert trace["research"] == "online"
    find("#close").click()
    find('[data-action="returnToDesk"]').click()
    find('[data-change="identity"]').select_option("evolve")
    page.evaluate("location.hash = '/library'")
    library = page.frame_locator("#library")
    library.locator("input").fill("Risograph")
    library.locator("#results button").first.click()
    library.locator("article a").click()
    expect(find("#modal h2")).to_have_text("Risograph")
    find('#modal [data-action^="applyRef"]').click()
    expect(find("#fstyle")).to_have_value("print")
    expect(find(".bottom input")).to_have_value("733")
    assert not errors, errors
    page.close()
    print(f"Fieldwork and brief handoff passed at {width}px")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("url")
    parser.add_argument("--chromium")
    args = parser.parse_args()
    with sync_playwright() as runner:
        chromium = runner.chromium.launch(executable_path=args.chromium)
        for size in (1440, 390, 320):
            exercise(chromium, args.url, size)
        chromium.close()
