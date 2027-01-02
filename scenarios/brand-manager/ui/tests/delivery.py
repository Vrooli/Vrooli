"""Browser delivery regression. Run through TestManualBrowser with a temporary repository."""
import os
import sys
from playwright.sync_api import sync_playwright, expect


def read_json(page, path):
    response = page.request.get(sys.argv[1] + "/api/v1/" + path)
    assert response.ok, (path, response.status)
    return response.json()


def save_brand(page, click, action, matches, expected_id=None):
    # Wait for the write that carries this edit, independent of unrelated
    # settings saves, then verify the server's persisted representation.
    def expected(response):
        request = response.request
        return (request.method == "PUT"
                and "/api/v1/workspace/brands/" in request.url
                and matches(request.post_data_json))

    with page.expect_response(expected) as pending:
        click(action)
    saved = pending.value
    assert saved.ok and saved.json()["saved"], (saved.url, saved.status)
    brand_id = saved.request.post_data_json["id"]
    if expected_id is not None:
        assert brand_id == expected_id, f"Wrong brand saved after {action}"
    document = read_json(page, "workspace/brands/" + brand_id)
    assert matches(document), f"Missing saved edit after {action}"
    return brand_id


def linked(document):
    return "sample" in document["apps"] and (document.get("applied") or {}).get("sample") == 1


def has_star(document):
    layers = (document.get("m") or {}).get("layers") or []
    return any(layer.get("shape") == "star" for layer in layers)


def draft_pixels(page, click):
    # The delivery preview shows the flat artwork at its full resolution.
    # Compare the decoded pixels in a common canvas format.
    click("tab:places")
    click("useIn")
    click("usel:sample")
    icon = page.get_by_alt_text("Light app icon")
    expect(icon).to_be_visible()
    png = icon.evaluate("""async img => {
        await img.decode();
        if (img.naturalWidth !== 1024 || img.naturalHeight !== 1024)
            throw Error("Expected a 1024px release preview");
        const canvas = document.createElement("canvas");
        canvas.width = canvas.height = 1024;
        canvas.getContext("2d").drawImage(img, 0, 0);
        return canvas.toDataURL("image/png");
    }""")
    page.get_by_role("button", name="Cancel", exact=True).click()
    return png


def exercise_recovery(page, click, brand_id):
    # Drop the save after the app accepted the release. Reopening the
    # library must show the missing link without repeating the install.
    installs = []
    failed_saves = []
    page.on("request", lambda req: installs.append(req.url)
            if req.url.endswith("/api/v1/delivery") else None)

    def interrupt_link(route):
        request = route.request
        if request.method == "PUT" and linked(request.post_data_json):
            failed_saves.append(request.url)
            route.abort()
        else:
            route.continue_()

    page.route("**/api/v1/workspace/brands/*", interrupt_link)
    click("useGo")
    page.get_by_role("heading", name="Delivery needs attention").wait_for()
    assert len(failed_saves) == 1, failed_saves
    page.unroute("**/api/v1/workspace/brands/*", interrupt_link)
    page.reload()
    page.wait_for_selector("html[data-ready]")
    catalog = read_json(page, "catalog/sample")
    assert catalog["verifiedLock"] and catalog["brand"] == brand_id and catalog["version"] == 1
    assert "sample" not in read_json(page, "workspace/brands/" + brand_id)["apps"]
    click("tab:places")
    click("reviewLink:sample")
    save_brand(page, click, "repairLink:sample", linked, brand_id)
    expect(page.get_by_role("dialog")).not_to_be_visible()
    page.reload()
    page.wait_for_selector("html[data-ready]")
    assert linked(read_json(page, "workspace/brands/" + brand_id))
    assert len(installs) == 1, installs
    click("tab:places")


with sync_playwright() as automation:
    browser = automation.chromium.launch(executable_path=os.getenv("CHROMIUM_PATH"))
    page = browser.new_page(viewport={"width": 1360, "height": 880},
                            record_video_size={"width": 1360, "height": 880} if os.getenv("BRAND_VIDEO_DIR") else None,
                            record_video_dir=os.getenv("BRAND_VIDEO_DIR"))
    page.set_default_timeout(12000)
    errors = []
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.on("response", lambda response: errors.append(response.url) if response.status >= 400 else None)
    page.goto(sys.argv[1])
    page.wait_for_selector("html[data-ready]")

    def click(action):
        if page.video:
            page.wait_for_timeout(950)
        page.locator(f'[data-a="{action}"]:visible').first.click()

    try:
        click("go:new")
        click("door:idea")
        page.locator("#nn").fill("Northbound")
        page.locator("#nw").fill("Field notes for walkers")
        brand_id = save_brand(page, click, "mkBlank",
                              lambda doc: doc["name"] == "Northbound" and doc["ver"] == 0)
        expect(page.locator("h1")).to_contain_text("Northbound")
        page.reload()
        page.wait_for_selector("html[data-ready]")
        expect(page.locator("h1")).to_contain_text("Northbound")
        click("approve")
        save_brand(page, click, "approveGo", lambda doc: doc["ver"] == 1, brand_id)
        approval = read_json(page, f"workspace/brands/{brand_id}/versions/1")
        assert approval["ver"] == 1 and approval["name"] == "Northbound"
        expect(page.locator('[data-a="history"]')).to_contain_text("Version 1")
        click("useIn")
        click("usel:sample")
        page.wait_for_selector('[data-a="useGo"]')
        assert not read_json(page, "catalog/sample").get("version")
        for theme in ("Light", "Dark"):
            icon = page.get_by_alt_text(theme + " app icon")
            expect(icon).to_be_visible()
            assert icon.evaluate("async img => { await img.decode(); return img.naturalWidth }") == 1024
        if os.getenv("BRAND_INTERRUPT_LINK") == "1":
            exercise_recovery(page, click, brand_id)
        else:
            save_brand(page, click, "useGo", linked, brand_id)
            expect(page.get_by_role("dialog")).not_to_be_visible()
            page.reload()
            page.wait_for_selector("html[data-ready]")
            click("tab:places")
        click("res:sample")
        result = read_json(page, "catalog/sample")
        assert result["verifiedLock"] and result["brand"] == brand_id and result["version"] == 1
        assert linked(read_json(page, "workspace/brands/" + brand_id))
        assert len(result["answers"]) == 5
        assert all(not answer["k"] for answer in result["answers"].values()), result
        assert not errors, errors
        if page.video:
            page.wait_for_timeout(1600)
    except Exception:
        print(page.locator("body").inner_text()[-900:], errors)
        raise
    finally:
        page.context.close()
    # A fresh context must rebuild a user-edited layer from disk.
    page = browser.new_page(viewport={"width": 1360, "height": 880})
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.on("response", lambda response: errors.append(response.url) if response.status >= 400 else None)
    page.set_default_timeout(12000)
    page.goto(sys.argv[1])
    page.wait_for_selector("html[data-ready]")
    click("go:new")
    click("door:file")
    page.locator("#fi").set_input_files({
        "name": "Summit.svg",
        "mimeType": "image/svg+xml",
        "buffer": b'<svg xmlns="http://www.w3.org/2000/svg" width="512" height="512"><rect width="512" height="512" fill="#103639"/><path d="M90 382L256 96L422 382Z" fill="#f6ad58"/></svg>',
    })
    try:
        page.wait_for_selector('[data-a="splitIt"],[data-a="ladd"]')
        if page.locator('[data-a="splitIt"]').is_visible():
            click("splitIt")
        click("ladd")
        draft_id = save_brand(page, click, "laddS:star", has_star)
        before = draft_pixels(page, click)
        page.reload()
        page.wait_for_selector("html[data-ready]")
        draft = read_json(page, "workspace/brands/" + draft_id)
        assert has_star(draft) and draft["ver"] == 0
        after = draft_pixels(page, click)
        assert before == after, "Layered artwork changed after reload"
        assert read_json(page, "catalog/sample")["brand"] == brand_id
        assert not errors, errors
    except Exception:
        print(page.locator("body").inner_text()[-900:], errors)
        raise
    finally:
        browser.close()
