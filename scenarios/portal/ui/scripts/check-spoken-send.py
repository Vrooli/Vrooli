"""Exercise Web Console through Enter and focus retention with isolated sockets."""
import re
import sys
from spoken_fixture import spoken_page


def check(port, profile=None):
    clips = ("open-web-console", "focus-message", "voice-draft", "send-message", "stop-listening")
    with spoken_page(clips, terminal_sink=True, webkit_profile=profile) as page:
        # Independent transport guard for every terminal socket.
        page.context.route_web_socket(re.compile(r"/sessions/[^/]+/ws"), lambda ws: ws.close())
        page.goto(f"http://localhost:{int(port)}/")
        start = page.get_by_role("button", name="Voice input", exact=True)
        start.wait_for()
        if profile:
            start.tap()
        else:
            page.wait_for_function("typeof window.invokeVoice === 'function'")
            page.evaluate("window.invokeVoice()")
        page.wait_for_function("receipts.length >= 3 || receipts.includes(false)", timeout=65000)
        frame = page.get_by_test_id("scenario-viewer").locator("iframe").element_handle().content_frame()
        frames = frame.evaluate("terminalFrames")
        receipts = page.evaluate("receipts")
        assert receipts == [True, True, True], (receipts, [f["intent"] for f in frames])
        page.wait_for_function("captures === 5")
        start.wait_for()
        assert frame.evaluate("""() => {
          const editor = document.querySelector('[data-testid="mobile-command-input"]');
          return editor && !editor.value && (document.activeElement === editor ||
            (document.activeElement === document.body && editor.dataset.portalVoice === "selected"));
        }""")
        frames = frame.evaluate("terminalFrames")
        assert len(frames) == 2
        text, enter = frames
        assert text["intent"] == "bulk_text" and re.fullmatch(r"hello from the desktop[.!]?", text["data"], re.I)
        assert enter["intent"] == "typing" and enter["data"] == "\r"
        assert text["offset"] == 0 and enter["offset"] == len(text["data"].encode())
        print("Web Console received one draft and Enter, cleared the acknowledged draft and kept the editor selected. Terminal sockets isolated.")


if __name__ == "__main__":
    check(sys.argv[1], sys.argv[2] if len(sys.argv) > 2 else None)
