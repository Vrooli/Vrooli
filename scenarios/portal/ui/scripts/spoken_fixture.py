"""Isolated browser with synthetic speech and no live terminal submissions."""
import base64
from contextlib import contextmanager
import json
import os
from pathlib import Path

from playwright.sync_api import sync_playwright


@contextmanager
def spoken_page(names, mode="default", *, terminal_sink=False, webkit_profile=None):
    fixtures = Path(__file__).with_name("fixtures")
    clips = [base64.b64encode((fixtures / (name + ".mp3")).read_bytes()).decode()
             for name in names]
    with sync_playwright() as engine:
        if webkit_profile:
            device = engine.devices[webkit_profile]
            if not device["is_mobile"] or device["default_browser_type"] != "webkit":
                raise ValueError("Expected a mobile WebKit device profile")
            browser = engine.webkit.launch(executable_path=os.getenv("WEBKIT_EXECUTABLE"))
            page = browser.new_page(service_workers="block", **device)
        else:
            browser = engine.chromium.launch(channel="chrome", args=[
                "--use-fake-device-for-media-stream", "--use-fake-ui-for-media-stream",
                "--autoplay-policy=no-user-gesture-required",
            ])
            page = browser.new_page(service_workers="block")
        if terminal_sink:
            # No session socket ever connects to a real terminal, including on
            # reconnect. Only the embedded Web Console sees the fake transport.
            page.add_init_script("""
              if (window.top !== window) {
                window.terminalFrames = [];
                class TerminalSink extends EventTarget {
                  static OPEN = 1;
                  static CLOSED = 3;
                  readyState = 0;
                  constructor(url) {
                    super();
                    this.url = String(url);
                    setTimeout(() => {
                      if (this.readyState !== 0) return;
                      this.readyState = 1;
                      this.onopen?.(new Event('open'));
                      this.receive({type: 'session_ready', accepted_through: 0});
                    }, 10);
                  }
                  receive(msg) {
                    this.onmessage?.(new MessageEvent('message', {data: JSON.stringify(msg)}));
                  }
                  send(raw) {
                    const frame = JSON.parse(raw);
                    if (frame.type === 'ping') return this.receive({type: 'pong'});
                    if (frame.type !== 'stdin') return;
                    window.terminalFrames.push(frame);
                    const end = frame.offset + new TextEncoder().encode(frame.data).length;
                    setTimeout(() => this.receive({type: 'stdin_ack', accepted_through: end, ok: true}), 35);
                  }
                  close() { this.readyState = 3; }
                }
                Object.defineProperty(window, 'WebSocket', {value: TerminalSink, configurable: false, writable: false});
              }
            """)
        page.add_init_script("""
          if (window.top === window) {
            if (MODE === "stream") localStorage.setItem("portal.voice.input.v1", MODE);
            if (!MOBILE_PROFILE) window.desktopPresentation = {
              onShortcut(fn) { window.invokeVoice = fn; return () => {}; },
              get: async () => ({version: 1, mode: "expanded"})
            };
            const clips = CLIPS;
            window.captures = 0;
            window.receipts = [];
            window.addEventListener("message", event => {
              if (event.data?.channel === "vrooli.composer.result.v1") window.receipts.push(event.data.ok);
            });
            window.testMediaDevices = navigator.mediaDevices;
            window.testMediaDevices.getUserMedia = async () => {
              const raw = clips[window.captures++];
              if (!raw) throw Error("Unexpected microphone restart");
              const ctx = window.testAudio ??= new AudioContext({sampleRate: 48000});
              await ctx.resume();
              const source = ctx.createBufferSource();
              source.buffer = await ctx.decodeAudioData(Uint8Array.from(atob(raw), c => c.charCodeAt(0)).buffer);
              const dest = ctx.createMediaStreamDestination();
              source.connect(dest);
              source.start(ctx.currentTime + 1);
              return dest.stream;
            };
          } else {
            window.addEventListener("message", event => {
              if (event.data?.channel === "vrooli.composer.v1" && event.data.action === "send" && !(SINK && window.terminalFrames)) {
                event.stopImmediatePropagation();
              }
            }, true);
          }
        """.replace("MOBILE_PROFILE", json.dumps(bool(webkit_profile))).replace("SINK", json.dumps(terminal_sink)).replace("CLIPS", json.dumps(clips)).replace("MODE", json.dumps(mode)))
        try:
            yield page
        finally:
            browser.close()
