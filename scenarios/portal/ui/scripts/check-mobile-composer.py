"""Portal and Web Console on mobile WebKit. No live session input."""
import re
import sys
from playwright.sync_api import expect
from spoken_fixture import spoken_page


def check(port, profile):
    with spoken_page((), terminal_sink=True, webkit_profile=profile) as page:
        page.context.route_web_socket(re.compile(r"/sessions/[^/]+/ws"), lambda ws: ws.close())
        blocked = []

        def reject_chat(route):
            blocked.append(route.request.url)
            route.abort()

        page.context.route("**/SendMessage", reject_chat)
        page.set_default_timeout(16000)
        page.goto(f"http://localhost:{int(port)}/", wait_until="domcontentloaded")
        draft = page.get_by_test_id("chat-composer-input")
        submit = page.locator("button[type=submit]").last

        def command(text):
            draft.tap()
            page.keyboard.insert_text(text)
            expect(draft).to_have_value(text)
            submit.tap()
            expect(draft).to_have_value("", timeout=10000)

        command("Open Web Console")
        iframe = page.get_by_test_id("scenario-viewer").locator("iframe")
        expect(iframe).to_be_visible()
        frame = iframe.element_handle().content_frame()
        frame.wait_for_function("Array.isArray(window.terminalFrames) && document.readyState === 'complete'")
        command("Focus message input")
        command("Dictate Hello from mobile")
        command("Send message")
        assert page.evaluate("receipts") == [True, True, True]
        assert frame.evaluate("document.activeElement instanceof HTMLTextAreaElement && !document.activeElement.value")
        assert frame.evaluate("terminalFrames.map(frame => frame.data)") == ["Hello from mobile", "\r"]
        assert not blocked
        print(profile, "opened Web Console, focused, inserted, acknowledged Enter and retained focus in mobile WebKit")


if __name__ == "__main__":
    check(sys.argv[1], sys.argv[2] if len(sys.argv) > 2 else "iPhone 13")
