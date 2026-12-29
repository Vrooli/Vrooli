import { act, cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { strings } from "../../consts/strings";
import { DeviceCapturePage } from "./DeviceCapturePage";

const diag = strings.diagnostics;
const labels = strings.dictationStudio;
const start = () => screen.getByRole("button", { name: diag.liveStart });
const stop = () => screen.findByRole("button", { name: diag.liveStop });
const download = () => document.querySelector('a[download="device-capture.wav"]');
const clock = { close: vi.fn(() => Promise.resolve()), analyser: vi.fn() };
const createURL = vi.fn(() => "blob:synthetic");
const revokeURL = vi.fn();
const cache = {
  keys: vi.fn(), match: vi.fn(), put: vi.fn(),
};
const media = vi.fn(() => Promise.resolve({}));
const archive = vi.hoisted(() => ({
  save: vi.fn(), fail: vi.fn(),
}));
vi.mock("./sourceArchive", () => ({
  archiveSource(save: typeof archive.save, fail: typeof archive.fail) {
    archive.save = save;
    archive.fail = fail;
  },
}));
vi.mock("../../audio-integration/registerVoiceTransport", () => ({ registerVoiceTransport: vi.fn() }));
vi.mock("../diagnostics/useMicPermission", () => ({ useMicPermission: () => "granted" }));
interface Configuration {
  journalFactory: (id: string) => { key: string };
  getUserMedia: () => Promise<unknown>;
}
const { instances, begin } = vi.hoisted(() => ({
  instances: [] as Recorder[],
  begin: vi.fn(() => Promise.resolve()),
}));
class Recorder {
  onResult?: (text: string) => void;
  onPartial?: (text: string) => void;
  onLocalCaptureReady?: (stream: object) => void;
  onError?: (failure: { message: string }) => void;
  audio: { blob: Blob; durationMs: number } | null = null;
  start = vi.fn(async () => {
    await begin();
    this.onLocalCaptureReady?.({});
  });
  stop = vi.fn();
  dispose = vi.fn();
  getLastTurnAudio = () => this.audio;
  constructor(readonly options: Configuration) { instances.push(this); }
}
vi.mock("../../audio-integration", () => ({
  get PcmVoiceStreamProvider() { return Recorder; },
  MicReadinessIndicator: () => null,
}));

function renderRecorder() { return renderWithProviders(<DeviceCapturePage />); }
function active() {
  const provider = instances.at(-1);
  if (!provider) throw new Error("No active device");
  return provider;
}
async function record() {
  fireEvent.click(start());
  await stop();
  return active();
}

beforeEach(() => {
  instances.length = 0;
  vi.clearAllMocks();
  cache.keys.mockResolvedValue([]);
  cache.match.mockResolvedValue(undefined);
  cache.put.mockResolvedValue(undefined);
  vi.stubGlobal("caches", { open: vi.fn().mockResolvedValue(cache) });
  vi.stubGlobal("URL", class extends URL {
    static createObjectURL = createURL;
    static revokeObjectURL = revokeURL;
  });
  vi.stubGlobal("AudioContext", class {
    createAnalyser() {
      return { fftSize: 16, getFloatTimeDomainData(values: Float32Array) {
        clock.analyser();
        values[0] = 0.5;
      } };
    }
    createMediaStreamSource() { return { connect: vi.fn() }; }
    close = clock.close;
  });
  Object.defineProperty(navigator, "mediaDevices", { configurable: true, value: { getUserMedia: media } });
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  Reflect.deleteProperty(navigator, "mediaDevices");
});

describe("Device Capture", () => {
  it("uses an unprocessed microphone, independent journal and live meter", async () => {
    const view = renderRecorder();
    const mic = await record();
    await mic.options.getUserMedia();
    expect(media).toHaveBeenCalledWith({ audio: { echoCancellation: false, noiseSuppression: false, autoGainControl: false } });
    expect(mic.options.journalFactory("device").key).toBe("device:0");
    await waitFor(() => expect(screen.getByRole("meter")).toHaveAttribute("value", "-6"));
    act(() => { mic.onPartial?.("interim"); });
    expect(document.body).toHaveTextContent("interim");
    view.unmount();
    expect(clock.close).toHaveBeenCalledOnce();
    expect(mic.dispose).toHaveBeenCalledOnce();
  });

  it("archives one complete WAV despite stop and late duplicate notifications", async () => {
    const view = renderRecorder();
    const mic = await record();
    mic.audio = { blob: new Blob(["raw"]), durationMs: 1120 };
    act(() => { mic.onPartial?.("interim"); });
    fireEvent.click(await stop());
    await screen.findByText(labels.captureRetained);
    expect(download()).toHaveAttribute("href", "blob:synthetic");
    act(() => { mic.onResult?.("final"); mic.onResult?.("final"); });
    await screen.findByText(diag.finalLabel);
    expect(document.body).not.toHaveTextContent("interim");
    expect(cache.put).toHaveBeenCalledOnce();
    expect(cache.put.mock.calls[0]?.[0]).toMatch(/device-capture\/.*\.wav$/);
    expect(createURL).toHaveBeenCalledWith(mic.audio.blob);
    view.unmount();
    expect(revokeURL).toHaveBeenCalledWith("blob:synthetic");
  });

  it("seals a route departure before disposal and ignores a late result", async () => {
    const view = renderRecorder();
    const mic = await record();
    mic.stop.mockImplementation(() => { mic.audio = { blob: new Blob(["tail"]), durationMs: 770 }; });
    view.unmount();
    act(() => { mic.onResult?.("stale"); mic.onPartial?.("stale"); });
    await waitFor(() => expect(cache.put).toHaveBeenCalledOnce());
    expect(mic.stop).toHaveBeenCalledOnce();
    expect(mic.dispose).toHaveBeenCalledOnce();
    expect(createURL).not.toHaveBeenCalled();
  });

  it("reports a missing retained WAV even when a transcript arrived", async () => {
    renderRecorder();
    const mic = await record();
    act(() => mic.onResult?.("completed"));
    expect(screen.getByRole("alert")).toHaveTextContent(labels.captureMissing);
    expect(document.body).toHaveTextContent("completed");
    expect(download()).toBeNull();
  });

  it("retains the source-rate archive independently and exposes missing segments", async () => {
    renderRecorder();
    await record();
    await act(async () => { await archive.save("take-sample-010.wav", new Blob(["source"])); });
    expect(document.body).toHaveTextContent("take-sample-010.wav");
    act(() => { archive.fail(new Error("internal cache data")); });
    expect(screen.getByRole("alert")).toBeVisible();
    expect(screen.getByRole("alert")).not.toHaveTextContent("internal cache data");
  });

  it("keeps an in-memory download and allows another recording after a failed save", async () => {
    cache.put.mockRejectedValueOnce(new Error("internal quota detail"));
    renderRecorder();
    const mic = await record();
    mic.audio = { blob: new Blob(["interrupted"]), durationMs: 250 };
    act(() => { mic.onError?.({ message: "mic ended" }); });
    await waitFor(() => expect(cache.put).toHaveBeenCalledOnce());
    expect(download()).toHaveAttribute("href", "blob:synthetic");
    expect(document.body).not.toHaveTextContent("internal quota detail");
    await screen.findByText(strings.deviceCapture.saveFailed);
    expect(screen.queryByText(labels.captureRetained)).toBeNull();
    expect(start()).toBeEnabled();
  });

  it("does not allow a pending permission request or finalization to start a second turn", async () => {
    let release = () => {};
    begin.mockImplementationOnce(() => new Promise<void>(resolve => { release = resolve; }));
    renderRecorder();
    fireEvent.click(start());
    expect(start()).toBeDisabled();
    await act(async () => { release(); await Promise.resolve(); });
    const mic = active();
    mic.audio = { blob: new Blob(["clip"]), durationMs: 1000 };
    fireEvent.click(await stop());
    expect(start()).toBeDisabled();
    act(() => mic.onResult?.("first"));
    await waitFor(() => expect(start()).toBeEnabled());
    expect(mic.start).toHaveBeenCalledOnce();
  });

  it("handles a storage-disabled browser without losing microphone access", async () => {
    vi.stubGlobal("caches", undefined);
    renderRecorder();
    await screen.findByRole("alert");
    const mic = await record();
    mic.audio = { blob: new Blob(["temporary"]), durationMs: 800 };
    fireEvent.click(await stop());
    await waitFor(() => expect(download()).toHaveAttribute("href", "blob:synthetic"));
  });

  it("can retry after a denied start and fences terminal errors during startup", async () => {
    begin.mockRejectedValueOnce(new Error("permission denied"));
    renderRecorder();
    fireEvent.click(start());
    await screen.findByText(diag.liveStartFailed);
    begin.mockImplementationOnce(() => {
      active().onError?.({ message: "start interrupted" });
      return Promise.resolve();
    });
    fireEvent.click(start());
    await waitFor(() => expect(document.body).toHaveTextContent("start interrupted"));
    expect(start()).toBeEnabled();
  });

  it("stops and saves once on visibility loss", async () => {
    renderRecorder();
    const mic = await record();
    mic.audio = { blob: new Blob(["tail"]), durationMs: 1500 };
    const visible = vi.spyOn(document, "hidden", "get").mockReturnValue(false);
    try {
      fireEvent(document, new Event("visibilitychange"));
      expect(mic.stop).not.toHaveBeenCalled();
      visible.mockReturnValue(true);
      fireEvent(document, new Event("visibilitychange"));
      await screen.findByText(labels.captureRetained);
      expect(mic.stop).toHaveBeenCalledOnce();
      expect(cache.put).toHaveBeenCalledOnce();
    } finally { visible.mockRestore(); }
  });

  it("exports a cached recording and reports when it has since disappeared", async () => {
    const url = new URL("device-capture/old.wav", location.href).href;
    cache.keys.mockResolvedValueOnce([{ url }]);
    const data = new Blob(["archive"]);
    cache.match.mockResolvedValueOnce({ blob: () => Promise.resolve(data) });
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
    try {
      renderRecorder();
      const file = await screen.findByText(/old\.wav/);
      fireEvent.click(file);
      await waitFor(() => expect(click).toHaveBeenCalledOnce());
      expect(click.mock.contexts[0]).toMatchObject({ download: "old.wav" });
      fireEvent.click(file);
      await screen.findByRole("alert");
      expect(click).toHaveBeenCalledOnce();
    } finally { click.mockRestore(); }
  });
});
