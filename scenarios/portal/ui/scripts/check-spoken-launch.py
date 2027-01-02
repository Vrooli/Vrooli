"""Exercise the running local Portal with Chrome, ffmpeg and Playwright.

Pass Portal's UI port. Simulates the native shortcut edge and microphone
only. Uses the configured Portal speech services and opens Web Console.
Requires a running Web Console and an English Portal UI. The recorded
fixture is Portal's kale-tts-1-nano saying "Open Web Console." Pass
--synthesize to evaluate a new rendition instead of the fixed regression.
"""
import base64
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import time
from urllib.parse import urlsplit
from urllib.request import Request, urlopen

from playwright.sync_api import sync_playwright


def check(port: int):
    root = f"http://localhost:{port}"
    audio = Path(__file__).with_name("fixtures").joinpath("open-web-console.mp3").read_bytes()
    if "--synthesize" in sys.argv:
        request = Request(
            root + "/api/v1/portal/voice/vrooli.audio_tools.v1.tts.TTSService/Synthesize",
            data=json.dumps({"text": "Open Web Console."}).encode(),
            headers={"Content-Type": "application/json"},
        )
        with urlopen(request, timeout=30) as response:
            audio = base64.b64decode(json.load(response)["audio"])
    with tempfile.TemporaryDirectory() as directory, sync_playwright() as engine:
        wav = Path(directory) / "speech.wav"
        subprocess.run([
            "ffmpeg", "-loglevel", "error", "-i", "pipe:0", "-af",
            "adelay=1000,apad=pad_dur=20", "-ac", "1", "-ar", "48000", str(wav)
        ], input=audio, check=True)
        browser = engine.chromium.launch(channel="chrome", args=[
            "--use-fake-device-for-media-stream", "--use-fake-ui-for-media-stream",
            f"--use-file-for-fake-audio-capture={wav}",
        ])
        page = browser.new_page()
        page.add_init_script("""
          if (window === window.top) window.desktopPresentation = {
            onShortcut(fn) { window.invokeVoice = fn; return () => {}; },
            get: async () => ({version: 1, mode: 'expanded'})
          };
        """)
        page.goto(root)
        page.get_by_role("button", name="Voice input", exact=True).wait_for()
        page.wait_for_function("typeof window.invokeVoice === 'function'")
        started = time.monotonic()
        with page.expect_response(
            lambda r: r.url.endswith("ApplicationCatalogService/ResolveApplication"),
            timeout=15000
        ) as resolution:
            page.evaluate("window.invokeVoice()")
        target = resolution.value.json()
        assert target["application"]["scenario"] == "web-console"
        viewer = page.get_by_test_id("scenario-viewer")
        viewer.get_by_text("App connected", exact=True).wait_for(state="attached", timeout=12000)
        frame = viewer.locator("iframe").element_handle().content_frame()
        assert frame and urlsplit(frame.url).netloc == urlsplit(target["url"]).netloc
        print(f"Web Console connected in {time.monotonic() - started:.2f}s")
        browser.close()


if __name__ == "__main__":
    check(int(sys.argv[1]))
