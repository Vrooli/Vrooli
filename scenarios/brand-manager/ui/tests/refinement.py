"""Run via TestMigratedRefinement with an isolated archive and local Image Tools."""
import os
import sys
from urllib.parse import quote

from playwright.sync_api import expect, sync_playwright


def fixture(brands):
    """Find an existing editable raster with a visible lineage in the archive."""
    for brand in brands:
        if not brand.get("m"):
            continue
        ideas = brand.get("att") or []
        keys = {idea["k"] for idea in ideas}
        for idea in ideas:
            if (
                idea.get("parent")
                and idea["parent"] in keys
                and not idea.get("v")
                and idea.get("s") != "R"
            ):
                return brand["id"], idea["k"]
    raise AssertionError("The rehearsal archive needs a raster idea with its parent")


def local_only(route):
    body = route.request.post_data_json
    if body.get("allowByok") or body.get("fallbackPolicy") != "local_only":
        route.abort()
        raise AssertionError("Expected local-only generation")
    route.continue_()


def json_response(response):
    assert response.ok, (response.url, response.status, response.text())
    return response.json()


def exercise(page, base):
    workspace = base.rstrip("/") + "/api/v1/workspace"
    library = json_response(page.request.get(workspace))
    brand_id, parent = fixture(library["brands"])
    completed = len(library["settings"].get("activity", {}).get("done", []))
    identifier = quote(brand_id, safe="")
    brand_url = workspace + "/brands/" + identifier
    logo_url = base.rstrip("/") + "/#brand/" + identifier + "/logo"

    def button(action):
        return page.locator(f'[data-a="{action}"]:visible').first

    def click(action):
        button(action).click()

    def selected(key, timeout=15000):
        expect(button("pickA:" + key)).to_have_attribute(
            "aria-pressed", "true", timeout=timeout
        )

    def stored(key):
        brand = json_response(page.request.get(brand_url))
        matches = [idea for idea in brand["att"] if idea["k"] == key]
        assert len(matches) == 1, f"Expected one saved idea for {key}"
        return matches[0]

    def saved_response(response):
        assert json_response(response)["saved"] is True
        assert response.headers.get("etag"), "Missing saved revision"

    def reload_ideas():
        page.reload()
        page.wait_for_selector("html[data-ready]")
        expect(button("mode:explore")).to_have_attribute("aria-pressed", "true")

    def open_editor():
        click("refineCandidate")
        # The fieldset stays disabled until the image and brush are ready.
        expect(page.locator("#cutout")).to_be_enabled(timeout=15000)
        return page.locator("#refinement canvas")

    def complete_job(selector, procedure, timeout):
        # The brand is saved first. Wait for the later Activity receipt too,
        # so an immediate reload cannot discard the completion record.
        nonlocal completed

        def new_activity(response):
            request = response.request
            if response.url != workspace + "/settings" or request.method != "PUT":
                return False
            rows = request.post_data_json["activity"]["done"]
            return len(rows) > completed and rows[0][2] == brand_id

        with page.expect_response(new_activity, timeout=timeout + 90000) as activity:
            with page.expect_response(
                lambda r: r.url.endswith("/" + procedure), timeout=timeout
            ) as rpc:
                page.locator(selector).click()
            result = json_response(rpc.value)
            if procedure == "ExploreCandidates":
                assert result.get("candidates"), result
                candidate = result["candidates"][0]
            else:
                candidate = result["candidate"]
            selected(candidate["id"], timeout=90000)
            expect(page.locator("#drawingStatus")).to_be_hidden(timeout=90000)
        saved_response(activity.value)
        settings = json_response(page.request.get(workspace))["settings"]
        rows = settings["activity"]["done"]
        assert len(rows) > completed and rows[0][2] == brand_id, rows[:1]
        assert rows[0][3] == "round", rows[0]
        completed = len(rows)
        return candidate

    def refine(selector):
        result = complete_job(selector, "RefineCandidate", 480000)
        key = result["id"]
        original = stored(parent)
        assert result["parentId"] == (original.get("candidateId") or parent)
        child = stored(key)
        assert child["parent"] == parent, (key, child["parent"], parent)
        assert child["assetId"] == result["assetId"], key
        print("Saved", result["origin"], key, "from", parent, flush=True)
        return key

    def back_to_original():
        page.locator(f'[data-a="relativeIdea"][data-v="{parent}"]:visible').click()
        selected(parent)

    def verify_lineage(*keys):
        reload_ideas()
        for key in keys:
            assert stored(key)["parent"] == parent
            click("pickA:" + key)
            selected(key)
            expect(button("relativeIdea")).to_have_attribute("data-v", parent)

    def change_state(action, key, state):
        def writing_state(response):
            if response.url != brand_url or response.request.method != "PUT":
                return False
            return any(
                idea["k"] == key and idea["s"] == state
                for idea in response.request.post_data_json["att"]
            )

        with page.expect_response(writing_state) as write:
            click(action + ":" + key)
        saved_response(write.value)
        assert stored(key)["s"] == state

    page.route("**/ExploreCandidates", local_only)
    generate = os.getenv("BRAND_MANAGER_TEST_GENERATION") == "1"
    if generate:
        page.goto(base.rstrip("/") + "/#settings/making")
        page.wait_for_selector("html[data-ready]")
        maker = page.locator('select[data-sv="maker"]')
        if maker.input_value() != "only":
            with page.expect_response(
                lambda r: r.url == workspace + "/settings"
                and r.request.method == "PUT"
                and r.request.post_data_json.get("maker") == "only"
            ) as write:
                maker.select_option("only")
            saved_response(write.value)
        expect(maker).to_have_value("only")
        assert json_response(page.request.get(workspace))["settings"]["maker"] == "only"

    page.goto(logo_url)
    page.wait_for_selector("html[data-ready]")
    click("pickA:" + parent)
    selected(parent)
    expect(button("relativeIdea")).to_be_visible()
    if generate:
        click("more6")
        page.locator("#mb").fill(
            "Orange four-point star framed by a simple dark compass ring, flat geometric icon"
        )
        page.locator("#mn").select_option("1")
        generated = complete_job('[data-a="mGo"]', "ExploreCandidates", 540000)
        key = generated["id"]
        reload_ideas()
        item = stored(key)
        assert item["assetId"] == generated["assetId"]
        assert item["model"] == generated["model"]
        click("pickA:" + key)
        selected(key)
        # Sample the pixels actually shown in the saved thumbnail.
        image = button("pickA:" + key).locator("img")
        pixels = image.evaluate("""async image => {
            await image.decode();
            const sample = document.createElement("canvas");
            sample.width = sample.height = 64;
            const g = sample.getContext("2d");
            g.drawImage(image, 0, 0, 64, 64);
            const colors = new Set(new Uint32Array(g.getImageData(0,0,64,64).data.buffer));
            return [image.naturalWidth, image.naturalHeight, colors.size];
        }""")
        assert min(pixels[:2]) >= 256 and pixels[2] > 8, pixels
        print("Generated locally and reloaded", key, pixels, item["model"], flush=True)
        image.scroll_into_view_if_needed()
        if os.getenv("BRAND_REFINEMENT_PROOF"):
            page.screenshot(path=os.environ["BRAND_REFINEMENT_PROOF"])
        return

    if os.getenv("BRAND_MANAGER_TEST_EDITS") == "1":
        open_editor()
        removed = refine("#cutout")
        back_to_original()
        open_editor()
        page.locator("#refinement textarea").fill(
            "Keep the bear. Change the blue stars to orange."
        )
        edited = refine("#editIdea")
        verify_lineage(removed, edited)
        return

    canvas = open_editor()
    box = canvas.bounding_box()
    assert box, "The brush canvas must be visible"
    page.mouse.move(box["x"] + 20, box["y"] + 20)
    page.mouse.down()
    page.mouse.move(box["x"] + 65, box["y"] + 45, steps=8)
    page.mouse.up()
    expect(page.locator("#removeArea")).to_be_enabled()
    page.locator("#clearBrush").click()
    expect(page.locator("#removeArea")).to_be_disabled()
    canvas.click(position={"x": 36, "y": 38})
    expect(page.locator("#removeArea")).to_be_enabled()
    if os.getenv("BRAND_REFINEMENT_PROOF"):
        page.screenshot(path=os.environ["BRAND_REFINEMENT_PROOF"])
    vector = refine("#traceIdea")
    back_to_original()
    open_editor().click(position={"x": 32, "y": 32})
    masked = refine("#removeArea")
    verify_lineage(vector, masked)
    click("mode:adjust")
    if button("splitIt").is_visible():
        click("splitIt")
    click("targetSheet")
    expect(page.locator("#sharedPreview canvas")).to_be_visible()
    assert page.locator("#targetGrid canvas").evaluate_all(
        "list=>list.map(c=>c.width)"
    ) == [16, 16, 32, 32, 64, 64, 180, 180, 192, 192, 512, 512]
    assert page.locator("#maskPreview").evaluate("c=>c.width") == 512
    click("closeD")
    click("mode:explore")
    click("cmpM")
    click("pickA:" + vector)
    click("pickA:" + masked)
    click("cmpGo")
    columns = page.locator(".cmp > div")
    expect(columns).to_have_count(2)
    for index, key in enumerate((vector, masked)):
        column = columns.nth(index)
        expect(column.locator("button")).to_have_attribute("data-a", "useA:" + key)
        thumbnail = button("pickA:" + key).locator("img").get_attribute("src")
        expect(column.locator("img").first).to_have_attribute("src", thumbnail)
        column.locator("img").evaluate_all(
            "images => Promise.all(images.map(image => image.decode()))"
        )
    click("closeD")
    click("cmpM")
    page.set_viewport_size({"width": 390, "height": 844})
    click("pickA:" + vector)
    change_state("asideA", vector, "R")
    click("aside2")
    click("pickA:" + vector)
    change_state("asideA", vector, "N")
    click("pickA:" + vector)
    open_editor()
    expect(page.get_by_text("This idea is already a vector.")).to_be_visible()
    assert page.locator("#d").evaluate("el=>el.scrollWidth<=el.clientWidth+1")
    click("closeD")
    click("pickA:" + vector)
    change_state("useA", vector, "P")
    expect(button("mode:adjust")).to_have_attribute("aria-pressed", "true")


with sync_playwright() as pw:
    browser = pw.chromium.launch(executable_path=os.getenv("CHROMIUM_PATH"))
    page = browser.new_page(viewport={"width": 1440, "height": 980})
    errors = []
    page.on("pageerror", lambda err: errors.append(str(err)))
    page.set_default_timeout(15000)
    try:
        exercise(page, sys.argv[1])
        assert not errors, errors
    except Exception:
        print(errors, page.locator("body").inner_text()[-1000:])
        raise
    finally:
        browser.close()
