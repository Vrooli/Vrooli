#!/usr/bin/env python3
"""Exercise Pan's real capture, storage, retry and Notes path without a mic or recognizer.

python3 scripts/browser-pan-capture.py [--dist ui/dist | --url http://127.0.0.1:23345]
Requires Python Playwright, protobuf, Chrome and the repository descriptor image.
The microphone and recognition service replies are synthetic. With --url, the Lab
also reads the local GetRouteEvidence RPC. No hardware, cloud services or model
are used. This checks delivery and recovery, not recognition accuracy.
"""
import argparse
import base64
import hashlib
import json
import re
from pathlib import Path
from urllib.parse import urlparse

from google.protobuf import descriptor_pb2, message_factory
from playwright.sync_api import expect, sync_playwright

ROOT = Path(__file__).resolve().parents[3]
EXPECTED = "Check the calendar."


def messages():
    image = ROOT / "packages/proto/gen/descriptor/image.binpb"
    files = descriptor_pb2.FileDescriptorSet.FromString(image.read_bytes()).file
    by_name = {f.name: f for f in files}
    selected = {}

    def include(name):
        if name not in selected:
            selected[name] = by_name[name]
            for dependency in selected[name].dependency:
                include(dependency)

    include("audio-tools/v1/stt/stt.proto")
    schema = message_factory.GetMessages(selected.values())
    return {name.rsplit(".", 1)[-1]: cls for name, cls in schema.items()
            if name.startswith("vrooli.audio_tools.v1.stt.")}


# The same 50 Hz cadence, broadband floor and gated upper tone as quietPcm.test.
# Provide a real MediaStream so Pan owns capture, filtering, clock and resampling.
MIC = """
navigator.mediaDevices.getUserMedia = async () => {
  if (window.unplugged) throw new DOMException("Input unavailable", "NotReadableError");
  const ctx = new AudioContext({sampleRate: 16000});
  const destination = ctx.createMediaStreamDestination();
  const source = ctx.createBufferSource();
  const buffer = ctx.createBuffer(1, 32000, 16000);
  const x = buffer.getChannelData(0);
  let seed = 73;
  for (let i = 0; i < x.length; i++) {
    const phase = 2 * Math.PI * i / 16000;
    seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0;
    const motion = (100 + 70 * Math.sin(3 * phase)) * Math.sin(50 * phase);
    const voice = window.addTone && i % 3200 < 1600 ? 18 * Math.sin(i) : 0;
    const noise = (8 + 2.75 * Math.sin(3 * phase)) * (seed / 2 ** 32 - 0.5);
    x[i] = (motion + voice + noise) / 32768;
  }
  source.buffer = buffer;
  source.loop = true;
  source.connect(destination);
  const track = destination.stream.getAudioTracks()[0];
  window.unplug = () => {
    window.unplugged = true;
    track.dispatchEvent(new Event("ended"));
  };
  const stop = track.stop.bind(track);
  track.stop = () => { stop(); source.stop(); ctx.close(); };
  source.start();
  await ctx.resume();
  return destination.stream;
};
"""


class Fixture:
    def __init__(self, args):
        self.origin = args.url.rstrip("/") if args.url else "http://127.0.0.1:23345"
        assert urlparse(self.origin).hostname in ("localhost", "127.0.0.1", "::1")
        self.dist = None if args.url else args.dist.resolve()
        self.proto = messages()
        self.streams = []
        self.resolutions = 0
        self.retries = 0
        self.errors = []
        self.lab = False
        self.device = False
        self.rule = "3" * 64

    def socket(self, ws, transcript=None):
        assert ws.url.endswith("/ws/stt/transcribe-stream-v2")
        turn = dict(samples=0, packets=0, ends=0, raw=bytearray())
        self.streams.append(turn)

        def send(**kwargs):
            ws.send(self.proto["TranscribeStreamEvent"](**kwargs).SerializeToString())

        def frame(data):
            request = self.proto["TranscribeStreamRequest"].FromString(data)
            case = request.WhichOneof("payload")
            if case == "start":
                assert request.start.input_sample_rate_hz == 16000
                assert request.start.dictation == (not self.device)
                turn["id"] = request.start.session_id
                send(session_status=dict(state="accepted", session_id=turn["id"]))
            elif case == "audio_chunk":
                part = request.audio_chunk
                assert part.sequence == turn["packets"] and not turn["ends"]
                assert part.start_sample == turn["samples"]
                assert (part.end_sample - part.start_sample) * 2 == len(part.audio)
                assert hashlib.sha256(part.audio).digest() == part.sha256
                turn["raw"].extend(part.audio)
                turn.update(samples=part.end_sample, packets=part.sequence + 1)
                send(acknowledgement=dict(processed_sequence=part.sequence, processed_end_sample=part.end_sample))
            else:
                assert case == "end" and not turn["ends"]
                turn["ends"] += 1
                # Hold the first terminal so cancellation races a pending result.
                if transcript or turn is not self.streams[0]:
                    text = transcript or ("Check tomorrow." if self.lab else "")
                    send(done=dict(terminal_reason="completed", no_speech_detected=not text,
                                   final_text=text,
                                   processed_sequence=turn["packets"] - 1, processed_end_sample=turn["samples"]))

        ws.on_message(frame)

    def request(self, route):
        req = route.request
        path = urlparse(req.url).path
        if "CorpusService" in path or "ExperimentService" in path:
            self.errors.append("obsolete API")
            return route.fulfill(status=404)
        if path.endswith("/GetRouteEvidence"):
            assert req.method == "POST" and req.post_data_json == {}
            if self.dist:
                return route.fulfill(json=dict(routeId="local-benchmark", platform="linux/amd64",
                    condition="cpu", ruleSha256=self.rule, eligibleRouteIds=["local-benchmark"]))
            assert req.url.startswith(self.origin + "/")
            response = route.fetch(max_redirects=0)
            assert response.ok
            self.rule = response.json()["ruleSha256"]
            assert len(self.rule) == 64
            return route.fulfill(response=response)
        if path.endswith("/ResolveModel"):
            self.resolutions += 1
            assert req.post_data_json["requireLocalBatch"]
            assert req.post_data_json["engineId"] == "whisper-local"
            return route.fulfill(json=dict(model=dict(
                id="capture-fixture", engineIds=["whisper-local"], providerIds=["whisper-stt"],
                readiness="READINESS_AVAILABLE")))
        if path.endswith("/Transcribe"):
            self.retries += 1
            assert req.headers["x-audio-provider-tier"] == "local"
            assert req.headers["x-audio-provider-id"] == "whisper-stt"
            assert req.headers["x-audio-model-id"] == "capture-fixture"
            request = self.proto["TranscribeRequest"].FromString(req.post_data_buffer)
            assert not request.skip_speaker_verification and request.language == "en"
            raw = next(s["raw"] for s in reversed(self.streams) if s["ends"])
            assert request.audio[:4] == b"RIFF" and len(request.audio) == len(raw) + 44
            if self.lab:
                assert request.audio[44:] == raw
            else:
                amplified = memoryview(request.audio)[44:].cast("h")
                assert all(abs(a - 32 * b) <= 16 for a, b in zip(amplified, memoryview(raw).cast("h")))
            response = self.proto["TranscribeResponse"](text=EXPECTED, provider_tier=1,
                provider_id="whisper-stt", model_id="capture-fixture", policy_details={"speaker_policy": "applied"})
            return route.fulfill(body=response.SerializeToString(), content_type="application/proto")
        if req.method == "GET" and req.url.startswith(self.origin + "/"):
            if self.dist is None:
                return route.continue_()
            file = (self.dist / ("index.html" if path in ("/", "/dictation-studio", "/device-capture") else path.lstrip("/"))).resolve()
            if file.is_relative_to(self.dist) and file.is_file():
                return route.fulfill(path=file)
        return route.fulfill(json={})


def run(page, fixture):
    page.set_default_timeout(10000)
    page.on("pageerror", lambda exc: fixture.errors.append(str(exc)))
    page.route("**/*", fixture.request)
    page.route_web_socket("**/*", fixture.socket)
    page.add_init_script(MIC)
    page.goto(fixture.origin + "/")
    page.get_by_test_id("job-card-dictate").click()
    record = page.get_by_test_id("dictate-record")
    notes = page.get_by_test_id("dictate-notes")
    # Two full source periods keep both trimmed deciles representative
    # across real-time browser startup and callback jitter.
    for duration in (400, 4200):
        record.click()
        expect(record).to_have_attribute("aria-pressed", "true")
        page.wait_for_function("n => window.__VROOLI_AUDIO_STREAM_DIAGNOSTIC__.latest.capturedSamples >= n",
                               arg=16 * duration)
        record.click()
        if duration == 400:
            page.wait_for_function("window.__VROOLI_AUDIO_STREAM_DIAGNOSTIC__.latest.doneSent")
            page.get_by_role("button", name="Cancel transcription").click()
            expect(page.locator('[data-recorder-state="cancelled"]')).to_be_visible()
        else:
            retry = page.get_by_test_id("quiet-retry")
            expect(retry).to_be_enabled()
            page.wait_for_timeout(500)
            assert fixture.resolutions == fixture.retries == 0, {
                "motionSamples": fixture.streams[-1]["samples"], "unexpectedRequests": fixture.retries,
            }
            expect(retry).to_be_enabled()
        expect(notes).to_have_value("")
        expect(page.get_by_test_id("dictate-pending")).to_have_count(0)

    page.evaluate("window.addTone = true")
    module = Path(__file__).with_name("browser-pan-delivery.mjs").read_bytes()
    row = page.evaluate("""async ([url, expected]) => {
        const {exercisePan} = await import(url);
        return exercisePan({mode: 'review', expected, captureMs: 2200});
    }""", ["data:text/javascript;base64," + base64.b64encode(module).decode(), EXPECTED])
    assert len(fixture.streams) == len({s["id"] for s in fixture.streams}) == 3
    assert all(s["ends"] == 1 and s["samples"] > 0 for s in fixture.streams)
    assert row["state"] == "completed" and row["sameTurn"] and row["noSpeechDetected"]
    assert row["processedEndSample"] == row["capturedSamples"] == fixture.streams[-1]["samples"]
    assert row["draftMatches"] and row["approved"] and row["matched"] and row["undone"]
    assert row["beforeApproval"] == 0 and row["writeCount"] == 1
    assert fixture.resolutions == fixture.retries == 1 and not fixture.errors, fixture.errors
    print(json.dumps(dict(scope="Pan capture with synthetic Web Audio and scripted protobuf replies",
                          chrome=page.context.browser.version, samples=[s["samples"] for s in fixture.streams],
                          sessions=3, motionRequests=0, reviewRequests=fixture.retries,
                          stopToReviewMs=row["stopToReviewMs"], writesBeforeApproval=row["beforeApproval"],
                          approvedWrites=row["writeCount"], undone=row["undone"])))


def cold_context_check(page, fixture):
    """Stop before admission, then check replay and a local spelling proposal."""
    pending = []
    spoken = "Call get user ID."
    before = "Use getUserID. "

    def admit(ws):
        if not pending:
            ws.on_message(lambda data: pending.append((ws, data)))
        else:
            fixture.socket(ws, spoken)

    page.set_default_timeout(10000)
    page.on("pageerror", lambda exc: fixture.errors.append(str(exc)))
    page.route("**/*", fixture.request)
    page.route_web_socket("**/*", admit)
    page.add_init_script(MIC + "\nwindow.addTone = true;")
    page.goto(fixture.origin + "/")
    page.get_by_test_id("job-card-dictate").click()
    field = page.get_by_test_id("dictate-notes")
    field.fill(before)
    record = page.get_by_test_id("dictate-record")
    record.click()
    page.wait_for_function("window.__VROOLI_AUDIO_STREAM_DIAGNOSTIC__?.latest.capturedSamples >= 24000")
    record.click()
    page.wait_for_function("document.querySelector('[data-testid=dictate-record]').getAttribute('aria-pressed') !== 'true'")
    # Only the start frame may leave the browser before the service is ready.
    (socket, data), = pending
    start = fixture.proto["TranscribeStreamRequest"].FromString(data).start
    assert start.session_id and not start.initial_prompt
    socket.send(fixture.proto["TranscribeStreamEvent"](error=dict(code="stream_deadline_exceeded")).SerializeToString())
    socket.close()
    expect(page.get_by_test_id("dictate-proposal").locator("ins")).to_have_text("Call getUserID.")
    expect(field).to_have_value(before)
    turn, = fixture.streams
    diag = page.evaluate("window.__VROOLI_AUDIO_STREAM_DIAGNOSTIC__.latest")
    assert turn["id"] == start.session_id == diag["sessionId"] and turn["ends"] == 1
    assert turn["samples"] == diag["capturedSamples"] == diag["processedEndSample"]
    assert turn["packets"] == diag["sentSequence"] + 1 == diag["capturedSequence"] + 1
    assert not diag["errorCodes"] and not fixture.errors and not fixture.retries
    page.get_by_role("button", name="Apply edit", exact=True).click()
    expect(field).to_have_value(before + "Call getUserID.")
    page.get_by_role("button", name="Restore spoken words", exact=True).click()
    expect(field).to_have_value(before + spoken)
    page.get_by_role("button", name="Undo dictation", exact=True).click()
    expect(field).to_have_value(before)
    print(json.dumps(dict(scope="Pan scripted admission deadline and local spelling", samples=turn["samples"],
                          packets=turn["packets"], unaryRequests=fixture.retries, restored=True, undone=True)))


def lab_check(page, fixture, artifacts):
    fixture.lab = True
    page.goto(fixture.origin + "/dictation-studio")
    click = lambda name: page.get_by_role("button", name=name, exact=True).click()
    corpus = page.get_by_role("tab", name="Corpus", exact=True)
    recorder = page.get_by_test_id("dictation-record-start")
    recorder.click()
    expect(recorder).to_have_attribute("aria-label", "Stop")
    page.wait_for_function("window.__VROOLI_AUDIO_STREAM_DIAGNOSTIC__.latest.capturedSamples >= 16000")
    recorder.click()
    editor = page.get_by_test_id("dictation-transcript-editor")
    expect(editor).to_have_value("Check tomorrow.")
    corpus.click()
    expect(page.get_by_test_id("dictation-corpus-list")).to_contain_text("No clips yet")
    page.get_by_role("tab", name="Record", exact=True).click()
    page.get_by_test_id("dictation-save-clip").click()
    expect(editor).to_have_value("")
    corpus.click()
    audio = page.get_by_test_id("dictation-review-audio")
    expect(audio).to_be_visible()
    audio.evaluate("async player => { player.muted = true; await player.play() }")
    expect(page.get_by_label("Reference", exact=True)).to_have_value("Check tomorrow.")
    page.get_by_label("Reference", exact=True).fill(EXPECTED)
    tags = page.get_by_test_id("dictation-tag-input")
    tags.fill("synthetic")
    tags.press("Enter")
    click("Save changes")
    expect(page.get_by_test_id("dictation-corpus-list")).to_contain_text("synthetic")
    page.reload()
    corpus.click()
    expect(page.get_by_label("Reference", exact=True)).to_have_value(EXPECTED)
    with page.expect_download() as downloaded:
        click("Export all clips (1)")
    export = json.loads(downloaded.value.path().read_bytes())
    assert set(export) == {"schema", "cases"} and export["schema"] == "audio-tools.local-corpus/v1"
    case, = export["cases"]
    assert set(case) == {"case_key", "reference", "tags", "audio_sha256", "audio_wav_base64"}
    assert case["reference"] == EXPECTED and case["tags"] == ["synthetic"]
    wav = base64.b64decode(case["audio_wav_base64"], validate=True)
    assert hashlib.sha256(wav).hexdigest() == case["audio_sha256"]
    # Mounting another Recorder can open an idle connection. Only a turn
    # that sent audio and an end frame belongs to this comparison.
    recorded, = (s for s in fixture.streams[3:] if s["samples"])
    assert recorded["ends"] == 1 and wav[44:] == recorded["raw"]
    if artifacts:
        artifacts.mkdir(exist_ok=True, parents=True)
        downloaded.value.save_as(artifacts / "synthetic-corpus.json")
        page.screenshot(path=artifacts / "corpus.png", full_page=True)
    click("Compare transcription")
    route = page.get_by_test_id("dictation-route-evidence")
    expect(route).to_be_visible()
    expect(route.locator("code")).to_have_text(fixture.rule)
    assert fixture.resolutions == fixture.retries == 1
    page.get_by_test_id("dictation-start-experiment").click()
    comparison = page.get_by_test_id("dictation-compare-results")
    expect(comparison).to_contain_text("Check tomorrow.")
    expect(comparison).to_contain_text(EXPECTED)
    expect(comparison).to_contain_text("capture-fixture")
    assert fixture.resolutions == fixture.retries == 2 and not fixture.errors, fixture.errors
    for width in (1280, 390):
        page.set_viewport_size({"width": width, "height": 870})
        comparison.scroll_into_view_if_needed()
        expect(comparison).to_be_in_viewport()
        assert page.evaluate("document.documentElement.scrollWidth <= window.innerWidth")
        if artifacts:
            page.screenshot(path=artifacts / f"comparison-{width}.png", full_page=True, animations="disabled")
    corpus.click()
    click("Delete")
    click("Cancel")
    expect(audio).to_be_visible()
    click("Delete")
    click("Delete this recording and its reference")
    expect(page.get_by_test_id("dictation-corpus-list")).to_contain_text("No clips yet")
    page.reload()
    corpus.click()
    expect(page.get_by_test_id("dictation-corpus-list")).to_contain_text("No clips yet")
    assert not fixture.errors, fixture.errors
    print(json.dumps(dict(scope="Pan local corpus with synthetic Web Audio and scripted recognition",
                          routeEvidence="fixture" if fixture.dist else "loopback",
                          exportedWavBytes=len(wav), browserStorage="save, edit, reload, delete, reload",
                          playback=True, replayRequests=1, compared=True, viewportWidths=[1280, 390])))


def unplug_check(page, fixture):
    page.get_by_role("tab", name="Record", exact=True).click()
    record = page.get_by_test_id("dictation-record-start")
    record.click()
    expect(record).to_have_attribute("aria-label", "Stop")
    page.wait_for_function("window.__VROOLI_AUDIO_STREAM_DIAGNOSTIC__.latest.capturedSamples >= 16000")
    page.evaluate("window.unplug()")
    recover = page.get_by_role("button", name="Download interrupted recording", exact=True)
    expect(recover).to_be_visible()
    expect(page.get_by_test_id("dictation-transcript-editor")).to_have_value("")
    with page.expect_download() as fresh:
        recover.click()
    wav = fresh.value.path().read_bytes()
    turn = next(s for s in reversed(fixture.streams) if s["samples"])
    assert turn["ends"] == 0 and wav[:4] == b"RIFF" and wav[44:].startswith(turn["raw"])
    assert len(wav[44:]) >= 32000
    page.reload()
    # The previous cancelled take and this input loss remain two distinct
    # local downloads, newest first. Neither may be replayed or duplicated.
    saved = page.get_by_role("button", name="Download interrupted recording")
    expect(saved).to_have_count(2)
    assert len(set(saved.all_inner_texts())) == 2
    with page.expect_download() as retained:
        saved.first.click()
    assert retained.value.path().read_bytes() == wav
    with page.expect_download() as cancelled:
        saved.last.click()
    assert cancelled.value.path().read_bytes()[44:] == fixture.streams[0]["raw"]
    expect(page.get_by_test_id("dictation-transcript-editor")).to_have_value("")
    assert fixture.resolutions == fixture.retries == 2 and not fixture.errors, fixture.errors
    print(json.dumps(dict(scope="Pan synthetic input loss and reload", bytesRetained=len(wav),
                          identicalAfterReload=True, distinctDownloads=2, automaticReplays=0, terminalRequests=turn["ends"])))


def device_check(page, fixture):
    fixture.device = True
    page.goto(fixture.origin + "/device-capture")
    page.get_by_role("button", name="Start live transcription", exact=True).click()
    stop = page.get_by_role("button", name="Stop", exact=True)
    expect(stop).to_be_visible()
    page.wait_for_function("window.__VROOLI_AUDIO_STREAM_DIAGNOSTIC__.latest.capturedSamples >= 16000")
    stop.click()
    expect(page.get_by_text("Check tomorrow.", exact=True)).to_be_visible()
    summary = page.locator("details summary").filter(has_text="Saved on this browser")
    expect(summary).to_contain_text("(2)")
    with page.expect_download() as saved:
        page.get_by_role("link", name="Download last WAV", exact=True).click()
    wav = saved.value.path().read_bytes()
    turn = next(s for s in reversed(fixture.streams) if s["samples"])
    assert turn["ends"] == 1 and wav[44:] == turn["raw"]
    page.reload()
    expect(summary).to_contain_text("(2)")
    summary.click()
    segment = page.get_by_role("button", name=re.compile(r"-sample-0000000000\.wav$"))
    expect(segment).to_have_count(1)
    with page.expect_download() as archived:
        page.get_by_role("button", name=re.compile(r"(?<!-sample-\d{10})\.wav$")).click()
    assert archived.value.path().read_bytes() == wav and not fixture.errors, fixture.errors
    print(json.dumps(dict(scope="Device Capture synthetic source",
                          fullWavBytes=len(wav), sourceSegments=1, identicalAfterReload=True)))


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("Assertions are required for this qualification")
    parser = argparse.ArgumentParser(description=__doc__)
    target = parser.add_mutually_exclusive_group()
    target.add_argument("--dist", type=Path, default=Path(__file__).resolve().parents[1] / "ui/dist")
    target.add_argument("--url")
    parser.add_argument("--chrome", default="/usr/bin/google-chrome")
    parser.add_argument("--artifacts", type=Path, help="save synthetic Lab export and screenshots")
    args = parser.parse_args()
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=args.chrome, args=["--disable-gpu", "--disable-background-networking"])
        try:
            page = browser.new_page(locale="en-US", service_workers="block", permissions=["microphone"])
            fixture = Fixture(args)
            run(page, fixture)
            lab_check(page, fixture, args.artifacts)
            unplug_check(page, fixture)
            device_check(page, fixture)
            cold_context_check(browser.new_page(locale="en-US", service_workers="block", permissions=["microphone"]), Fixture(args))
        finally:
            browser.close()
