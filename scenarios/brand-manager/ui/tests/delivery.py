"""Browser delivery regression. Run through TestManualBrowser with a temporary repository."""
import os
import sys
from playwright.sync_api import sync_playwright, expect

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
        click("mkBlank")
        expect(page.locator("h1")).to_contain_text("Northbound")
        page.wait_for_function("!dirty")
        page.reload()
        expect(page.locator("h1")).to_contain_text("Northbound")
        click("approve")
        click("approveGo")
        page.wait_for_function("cur.ver === 1 && !dirty")
        click("useIn")
        click("usel:sample")
        page.wait_for_selector('[data-a="useGo"]')
        assert not page.request.get(sys.argv[1] + '/api/v1/catalog/sample').json().get("version")
        for theme in ("Light", "Dark"):
            icon = page.get_by_alt_text(theme + " app icon")
            expect(icon).to_be_visible()
            assert icon.evaluate("async img => { await img.decode(); return img.naturalWidth }") == 1024
        click("useGo")
        page.wait_for_function("APP.sample.version === 1 && !dirty")
        page.reload()
        click("tab:places")
        click("res:sample")
        result = page.request.get(sys.argv[1] + '/api/v1/catalog/sample').json()
        assert len(result["answers"]) == 5
        assert all(not answer["k"] for answer in result["answers"].values()), result
        assert not errors, errors
        page.wait_for_timeout(1600 if page.video else 100)
    except Exception:
        print(page.locator("body").inner_text()[-900:], errors)
        raise
    finally:
        page.context.close()
    # A fresh context must rebuild a user-edited layer from disk.
    page = browser.new_page(viewport={"width": 1360, "height": 880})
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.set_default_timeout(9000)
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
        click("laddS:star")
        page.wait_for_function("cur.m.layers.some(l => l.shape === 'star') && !dirty")
        pixels = "async () => (await approvedArtwork(cur)).approvedIcon"
        before = page.evaluate(pixels)
        page.reload()
        page.wait_for_function("cur?.m?.layers?.some(l => l.shape === 'star')")
        assert before == page.evaluate(pixels)
        assert not errors, errors
    except Exception:
        print(page.locator("body").inner_text()[-900:], errors)
        raise
    finally:
        browser.close()
