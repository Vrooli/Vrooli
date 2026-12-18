"""Check the untouched mobile dashboard before Playwright can scroll a control."""
import re
import sys
from playwright.sync_api import expect
from spoken_fixture import spoken_page


def check(port, profile):
    with spoken_page((), webkit_profile=profile) as page:
        page.goto(f"http://localhost:{int(port)}/", wait_until="domcontentloaded")
        mic = page.get_by_role("button", name="Voice input", exact=True)
        mic.wait_for(timeout=12000)
        page.locator('.companion-chat[data-panel="chat"]').wait_for()
        page.evaluate("document.fonts.ready")
        for field in (page.get_by_test_id("chat-composer-input"), mic):
            box = field.bounding_box()
            print(profile, box, flush=True)
            assert box["y"] >= 0 and box["y"] + box["height"] <= page.viewport_size["height"]
            assert field.evaluate("""el => {
                const r = el.getBoundingClientRect();
                return el.contains(document.elementFromPoint(r.x + r.width/2, r.y + r.height/2));
            }""")
        settings = page.locator(".chat-mobile-switcher button").last
        settings.tap()
        page.get_by_test_id("chat-model-select").wait_for(state="visible")
        settings.tap()
        page.get_by_test_id("chat-model-select").wait_for(state="hidden")
        # A command error must be visible with history and settings collapsed.
        # Keep the check independent of actual owner availability and authority.
        blocked = []
        def reject(route):
            blocked.append(route.request.url.split("/")[-1])
            route.abort()
        page.context.route(re.compile(r"/(SendMessage|Open|Act|Stop)$"), reject)
        def empty_catalog(route):
            content_type = route.request.headers["content-type"]
            route.fulfill(content_type=content_type, body=b"{}" if "json" in content_type else b"")
        page.context.route("**/*.SurfaceCatalogService/List", empty_catalog)
        draft = page.get_by_test_id("chat-composer-input")
        command = "Start desktop control"
        draft.fill(command)
        page.get_by_test_id("chat-send-button").tap()
        alert = page.locator('.chat-draft [role="alert"]')
        expect(alert).to_contain_text("Desktop control requires one desktop")
        expect(alert).to_be_in_viewport()
        expect(draft).to_have_value(command)
        assert not blocked, blocked
        assert page.evaluate("captures === 0")


if __name__ == "__main__":
    for name in ("iPhone SE", "iPhone 13", "iPhone 13 landscape"):
        check(sys.argv[1], name)
