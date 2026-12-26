"""Bounded browser checks against bundled Pan AppImages."""

import json
import os
from pathlib import Path
import re
import sys

from playwright.sync_api import expect, sync_playwright

def transcribe(page, fast_capture):
    # Record graph construction times without changing either capture path.
    page.evaluate("""() => {
        const events = [];
        globalThis.panCaptureEvents = events;
        const mark = (kind, state) => events.push({kind, state, atMs: performance.now()});
        const worklet = globalThis.Worklet?.prototype;
        if (worklet?.addModule) {
            const addModule = worklet.addModule;
            worklet.addModule = function (...args) {
                mark('addModule', 'start');
                const load = addModule.apply(this, args);
                void load.then(() => mark('addModule', 'resolved'), () => mark('addModule', 'rejected'));
                return load;
            };
        }
        const create = AudioContext.prototype.createScriptProcessor;
        AudioContext.prototype.createScriptProcessor = function (...args) {
            mark('scriptProcessor', this.state);
            return create.apply(this, args);
        };
    }""")
    record = page.get_by_test_id("dictation-record-start")
    record.click()
    try:
        partial = page.wait_for_function("""() => {
            const stream = globalThis.__VROOLI_AUDIO_STREAM_DIAGNOSTIC__?.latest;
            const text = document.querySelector('[data-testid="dictation-interim-transcript"]')?.textContent?.trim();
            if (stream?.state === 'failed') throw Error(JSON.stringify(stream));
            return text && stream?.providerId && stream.visibleRevisionCount >= 2
                && stream.capturedSamples - stream.firstSignalSample >= 36000
                ? {text, providerId: stream.providerId, modelId: stream.modelId, providerTier: stream.providerTier}
                : false;
        }""", timeout=12000).json_value()
    except Exception as error:
        raise AssertionError(page.locator("body").inner_text()) from error
    expect(page.get_by_test_id("dictation-interim-transcript")).to_be_visible()
    record.click()
    terminal = page.wait_for_function("""() => {
        const stream = globalThis.__VROOLI_AUDIO_STREAM_DIAGNOSTIC__?.latest;
        return ['completed', 'failed', 'cancelled'].includes(stream?.state) && stream;
    }""", timeout=10000).json_value()
    editor = page.get_by_test_id("dictation-transcript-editor")
    expect(editor).to_have_value(re.compile(r"\S"))
    text = editor.input_value()
    capture_events = page.evaluate("globalThis.panCaptureEvents")
    assert re.findall(r"[a-z]+", text.lower()) == ["the", "quick", "brown", "fox", "jumps"], (text, partial, capture_events, terminal)
    assert terminal["state"] == "completed" and terminal["terminalReason"] == "final", terminal
    if fast_capture:
        assert terminal["startToCaptureReadyMs"] < 250, (capture_events, terminal)
    assert terminal["firstSignalSample"] >= 1600, terminal
    assert terminal["capturedSamples"] == terminal["processedEndSample"], terminal
    assert terminal["capturedSequence"] == terminal["sentSequence"] == terminal["processedSequence"], terminal
    assert terminal["doneSent"] and not terminal.get("errorCodes"), terminal
    assert partial["providerId"] == terminal["providerId"] == "sherpa-stt", terminal
    assert partial["providerTier"] == terminal["providerTier"] == "local", terminal
    assert partial["modelId"] == terminal["modelId"] == "sherpa-onnx/streaming-zipformer-en-2023-06-26-int8-composition", terminal
    return {"text": text, "visiblePartial": partial, "captureEvents": capture_events, "stream": terminal}


def preferences(page, phase):
    page.get_by_role("button", name="Open settings").click()
    settings = page.get_by_role("dialog", name="Settings")
    theme = settings.get_by_role("combobox", name="Theme")
    font = settings.get_by_role("combobox", name="Font scale")
    motion = settings.get_by_role("checkbox", name="Reduce non-essential motion")
    if phase == "cold":
        expect(theme).to_have_value("system")
        expect(font).to_have_value("comfortable")
        expect(motion).not_to_be_checked()
        theme.select_option("light")
        font.select_option("large")
        motion.check()
    restored_theme = "dark" if phase == "rolled-back" else "light"
    expect(theme).to_have_value(restored_theme)
    expect(font).to_have_value("large")
    expect(motion).to_be_checked()
    result = {"theme": restored_theme, "fontScale": "large", "reducedMotion": True}
    if phase == "upgraded":
        theme.select_option("dark")
        expect(theme).to_have_value("dark")
        result["themeSavedBeforeRollback"] = "dark"
    settings.get_by_role("button", name="Close settings").click()
    return result


endpoint, renderer, host_canary, mode, cohort, *expected_version = sys.argv[1:]
with sync_playwright() as playwright:
    browser = playwright.chromium.connect_over_cdp(endpoint)
    page = next(page for context in browser.contexts for page in context.pages if page.url.startswith(renderer))
    expect(page.get_by_role("heading", name="Pan", exact=True).first).to_be_visible(timeout=10000)
    observation = page.evaluate("""async ({canary, mode}) => {
      const health = await fetch('/api/v1/health');
      const body = await health.json();
      const file = 'offline-journey-state.txt';
      const storage = window.desktop.storage;
      if (mode === 'cold') await storage.writeFile(file, 'Pan offline state survived');
      const marker = await storage.readTextFile(file);
      let hostReached = false;
      if (canary) {
        try {
          await fetch(canary, {mode: 'no-cors', signal: AbortSignal.timeout(2500)});
          hostReached = true;
        } catch {}
      }
      return {apiHTTP: health.status, apiStatus: body.status, apiDependencies: body.dependencies,
              marker, hostProbeAttempted: Boolean(canary), hostReached};
    }""", {"canary": host_canary, "mode": mode})
    accepted_statuses = {"healthy", "degraded"} if cohort == "model" else {"healthy"}
    assert observation["apiHTTP"] == 200 and observation["apiStatus"] in accepted_statuses, observation
    assert observation["marker"] == "Pan offline state survived", observation
    assert not observation["hostReached"], observation
    page.get_by_role("link", name="Dictation Studio", exact=True).first.click()
    expect(page.get_by_role("heading", name="Dictation Studio", exact=True)).to_be_visible()
    if expected_version:
        info = page.evaluate("window.desktopAPI.system.info()")
        assert info["version"] == expected_version[0], info
        observation.update(version=info["version"], origin=page.evaluate("location.origin"),
                           settings=preferences(page, mode))
    if cohort == "model":
        fast_capture = not expected_version or expected_version[0] == "0.0.3-at6.0"
        dictation = transcribe(page, fast_capture)
        prefix = "at6-pan-upgrade" if expected_version else "at6-pan-model-offline"
        evidence_name = f"{prefix}-{mode}.png"
    else:
        expect(page.get_by_text("no_serviceable_engine", exact=True)).to_be_visible()
        dictation = "no_serviceable_engine"
        evidence_name = f"at6-pan-offline-{mode}.png"
    evidence = os.getenv("AT6_EVIDENCE")
    if evidence:
        page.screenshot(path=str(Path(evidence) / evidence_name), full_page=True)
    print(json.dumps({"mode": mode, "dictation_studio_visible": True, "dictation": dictation, **observation}))
