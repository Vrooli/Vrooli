"""Chrome integration check with synthetic input and live Portal and Web Console.

Run with the local Portal UI port and optionally --stream. Requires an empty
Messages-capable pane in the active Web Console workspace. The four clips
were synthesized by Portal's kale-tts-1-nano. The check blocks submission,
leaves the test draft in an isolated browser context and closes it on exit.
"""
import sys
import time
from spoken_fixture import spoken_page


def check(port: int, mode: str):
    with spoken_page(("open-web-console", "focus-message", "voice-draft", "stop-listening"), mode) as page:
        page.goto(f"http://localhost:{port}/")
        start = page.get_by_role("button", name="Voice input", exact=True)
        start.wait_for()
        page.wait_for_function("typeof window.invokeVoice === 'function'")
        started = time.monotonic()
        page.evaluate("window.invokeVoice()")
        page.wait_for_function("receipts.length >= 2 || receipts.includes(false)", timeout=45000)
        assert page.evaluate("receipts") == [True, True], "Focus and insertion must both succeed"
        page.wait_for_function("captures === 4")
        start.wait_for()
        frame = page.get_by_test_id("scenario-viewer").locator("iframe").element_handle().content_frame()
        assert frame and frame.evaluate("""document.activeElement instanceof HTMLTextAreaElement &&
            /^hello from the desktop[.!]?$/i.test(document.activeElement.value.trim())""")
        assert page.evaluate("captures === 4 && receipts.length === 2")
        print(f"{mode} opened Web Console, focused, dictated and stopped in {time.monotonic()-started:.2f}s")


if __name__ == "__main__":
    check(int(sys.argv[1]), "stream" if "--stream" in sys.argv else "default")
