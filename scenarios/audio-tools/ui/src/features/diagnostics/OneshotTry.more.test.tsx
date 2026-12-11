/**
 * Additional OneshotTry coverage — loading/result/error states (~41% → ~95%).
 *
 * We stub navigator.mediaDevices so the real MediaRecorder pipeline can be
 * controlled in tests. The component calls getUserMedia, constructs a
 * MediaRecorder, starts it, and uploads on stop.
 */
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { cleanup, screen, fireEvent, act, waitFor } from "@testing-library/react";

import { renderWithProviders } from "../../test-utils";
import { makeApiError } from "../../api/client";
import { strings } from "../../consts/strings";

vi.mock("../../audio-integration", () => ({
  MicReadinessIndicator: ({ state }: { state: string }) => (
    <span data-testid="mic-readiness" data-state={state} />
  ),
}));

vi.mock("./useMicPermission", () => ({
  useMicPermission: () => "granted",
}));

const transcribeMock = vi.fn();
vi.mock("../../services/diagnostics", () => ({
  transcribe: (file: unknown) => transcribeMock(file),
}));

import { OneshotTry } from "./OneshotTry";

// ---------------------------------------------------------------------------
// Fake MediaRecorder + MediaStream
// ---------------------------------------------------------------------------
class FakeMediaRecorder {
  state: "inactive" | "recording" = "inactive";
  mimeType = "audio/webm";
  ondataavailable: ((ev: { data: Blob }) => void) | null = null;
  onstop: (() => void) | null = null;
  onerror: (() => void) | null = null;

  constructor() { recorders.push(this); }
  start() { this.state = "recording"; }
  stop() {
    this.state = "inactive";
    const notify = this.onstop;
    if (!deferStop) {
      void Promise.resolve().then(() => {
        this.ondataavailable?.({ data: new Blob(["fixture"]) });
        notify?.();
      });
    }
  }
}

const recorders: FakeMediaRecorder[] = [];
let deferStop = false;
const fakeTrack = Object.assign(new EventTarget(), {
  readyState: "live",
  stop: vi.fn(() => { fakeTrack.readyState = "ended"; }),
});
const fakeStream = { getTracks: () => [fakeTrack] };

beforeEach(() => {
  vi.clearAllMocks();
  fakeTrack.readyState = "live";
  recorders.length = 0;
  deferStop = false;

  vi.stubGlobal("MediaRecorder", FakeMediaRecorder);

  Object.defineProperty(navigator, "mediaDevices", {
    value: { getUserMedia: vi.fn().mockResolvedValue(fakeStream) },
    configurable: true,
    writable: true,
  });
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("OneshotTry — recording flow", () => {
  it("opens one permission request and stops a late grant after unmount", async () => {
    let grant!: (stream: typeof fakeStream) => void;
    const getUserMedia = vi.mocked(navigator.mediaDevices.getUserMedia);
    getUserMedia.mockReturnValue(new Promise((resolve) => {
      grant = (stream) => resolve(stream as unknown as MediaStream);
    }));
    const { unmount } = renderWithProviders(<OneshotTry onTrace={() => {}} />);
    const button = screen.getByRole("button");
    act(() => {
      fireEvent.click(button);
      fireEvent.click(button);
    });
    expect(getUserMedia).toHaveBeenCalledOnce();
    expect(button).toBeDisabled();

    unmount();
    await act(async () => { grant(fakeStream); });

    expect(fakeTrack.stop).toHaveBeenCalledOnce();
    expect(recorders).toHaveLength(0);
    expect(transcribeMock).not.toHaveBeenCalled();
  });

  it.each(["constructor", "start"])("releases the microphone and can retry after a recorder %s failure", async (failure) => {
    const fault = new Error(`injected recorder ${failure} failure`);
    class FailingRecorder extends FakeMediaRecorder {
      constructor() {
        if (failure === "constructor") throw fault;
        super();
      }
      start() {
        super.start();
        throw fault;
      }
    }
    vi.stubGlobal("MediaRecorder", FailingRecorder);
    renderWithProviders(<OneshotTry onTrace={() => {}} />);
    fireEvent.click(screen.getByRole("button"));

    expect(await screen.findByText(fault.message)).toBeInTheDocument();
    expect(fakeTrack.stop).toHaveBeenCalledOnce();
    expect(transcribeMock).not.toHaveBeenCalled();

    vi.stubGlobal("MediaRecorder", FakeMediaRecorder);
    fakeTrack.readyState = "live";
    const record = screen.getByRole("button", { name: strings.diagnostics.oneshotRecord });
    fireEvent.click(record);
    await waitFor(() => expect(record).toHaveAttribute("aria-pressed", "true"));
  });

  it("drops even a queued explicit stop callback when the panel has been left", async () => {
    deferStop = true;
    const { unmount } = renderWithProviders(<OneshotTry onTrace={() => {}} />);
    fireEvent.click(screen.getByRole("button"));
    const stop = await screen.findByRole("button", { name: strings.diagnostics.oneshotStopUpload });
    const queuedStop = recorders[0]!.onstop;
    fireEvent.click(stop);
    unmount();

    await act(async () => { queuedStop?.(); });

    expect(fakeTrack.stop).toHaveBeenCalledOnce();
    expect(transcribeMock).not.toHaveBeenCalled();
  });

  it.each(["track-ended", "recorder-stop", "pagehide"])("discards audio on %s until a user starts again", async (reason) => {
    renderWithProviders(<OneshotTry onTrace={() => {}} />);
    fireEvent.click(screen.getByRole("button"));
    await screen.findByRole("button", { name: strings.diagnostics.oneshotStopUpload });

    await act(async () => {
      if (reason === "track-ended") fakeTrack.dispatchEvent(new Event("ended"));
      if (reason === "recorder-stop") recorders[0]!.stop();
      if (reason === "pagehide") window.dispatchEvent(new Event("pagehide"));
    });

    if (reason === "track-ended") {
      expect(console.warn).toHaveBeenCalledExactlyOnceWith(
        "[mic] track ended owner=%s id=%s", "diagnostics-oneshot", expect.stringMatching(/^mic-diagnostics-oneshot-/),
      );
      vi.mocked(console.warn).mockClear();
    }
    expect(fakeTrack.stop).toHaveBeenCalledOnce();
    expect(transcribeMock).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: strings.diagnostics.oneshotRecord })).toBeEnabled();
  });

  it("transitions to recording state (aria-pressed=true) when Start is clicked", async () => {
    renderWithProviders(<OneshotTry onTrace={() => {}} />);
    const btn = screen.getByRole("button");
    await act(async () => { fireEvent.click(btn); await Promise.resolve(); });
    // After getUserMedia resolves, button should show "stop" copy (recording=true)
    expect(btn).toHaveAttribute("aria-pressed", "true");
  });

  it("shows the uploading copy (busy state) while transcribe is in-flight", async () => {
    let resolveTranscribe!: (v: unknown) => void;
    transcribeMock.mockReturnValue(new Promise((res) => { resolveTranscribe = res; }));

    renderWithProviders(<OneshotTry onTrace={() => {}} />);
    // Start recording
    await act(async () => {
      fireEvent.click(screen.getByRole("button"));
      await Promise.resolve();
    });
    // Stop recording → triggers onstop → upload starts
    await act(async () => {
      fireEvent.click(screen.getByRole("button"));
      await Promise.resolve();
    });
    // The busy state shows the uploading copy
    expect(screen.getByText(strings.diagnostics.oneshotUploading)).toBeInTheDocument();

    // Resolve inside act so the resulting state updates are flushed cleanly.
    await act(async () => {
      resolveTranscribe({ ok: true, data: { text: "hello", trace: {} } });
      await Promise.resolve();
    });
  });

  it("shows result text after successful transcription", async () => {
    const onTrace = vi.fn();
    transcribeMock.mockResolvedValue({
      ok: true,
      data: { text: "hello world", trace: { providerTier: "local", providerId: "whisper", modelId: "v3", latencyMs: 100 } },
    });

    renderWithProviders(<OneshotTry onTrace={onTrace} />);
    await act(async () => { fireEvent.click(screen.getByRole("button")); await Promise.resolve(); });
    await act(async () => {
      fireEvent.click(screen.getByRole("button"));
      await Promise.resolve();
    });
    // Drain all microtasks
    await act(async () => { await new Promise((r) => setTimeout(r, 0)); });
    expect(screen.getByText(/hello world/)).toBeInTheDocument();
    expect(transcribeMock).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
      name: "oneshot.webm", type: "audio/webm", size: 7,
    }));
    expect(screen.getByRole("button", { name: strings.diagnostics.downloadTranscript })).toBeEnabled();
    expect(onTrace).toHaveBeenCalledWith(
      expect.objectContaining({ providerTier: "local", providerId: "whisper" }),
    );
  });

  it("explains a speaker-policy refusal without offering a download", async () => {
    transcribeMock.mockResolvedValue({
      ok: true,
      data: { text: "", speakerExtraction: "rejected", trace: { providerTier: "", providerId: "", modelId: "", latencyMs: 0 } },
    });
    renderWithProviders(<OneshotTry onTrace={() => {}} />);
    await act(async () => { fireEvent.click(screen.getByRole("button")); });
    await act(async () => { fireEvent.click(screen.getByRole("button")); });
    expect(await screen.findByText(strings.diagnostics.speakerExtractionRejected)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: strings.diagnostics.downloadTranscript })).not.toBeInTheDocument();
  });

  it("shows an ApiError via ApiErrorState when transcribe returns ok:false", async () => {
    const apiErr = makeApiError("internal", "server exploded", 500);
    transcribeMock.mockResolvedValue({ ok: false, error: apiErr });

    renderWithProviders(<OneshotTry onTrace={() => {}} />);
    await act(async () => { fireEvent.click(screen.getByRole("button")); await Promise.resolve(); });
    await act(async () => {
      fireEvent.click(screen.getByRole("button"));
      await Promise.resolve();
    });
    await act(async () => { await new Promise((r) => setTimeout(r, 0)); });
    // ApiErrorState renders the error message
    expect(screen.getByText(/server exploded/i)).toBeInTheDocument();
  });

  it("shows a string error message when getUserMedia is denied", async () => {
    (navigator.mediaDevices.getUserMedia as ReturnType<typeof vi.fn>).mockRejectedValue(
      new Error("Permission denied"),
    );
    renderWithProviders(<OneshotTry onTrace={() => {}} />);
    await act(async () => { fireEvent.click(screen.getByRole("button")); await Promise.resolve(); });
    await act(async () => { await Promise.resolve(); });
    expect(screen.getByText(/Permission denied/i)).toBeInTheDocument();
  });
});
