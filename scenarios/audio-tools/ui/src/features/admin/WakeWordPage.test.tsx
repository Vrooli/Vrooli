import { act, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { strings } from "../../consts/strings";
import { selectors } from "../../consts/selectors";
import { AudioFormat } from "@vrooli/proto-types/audio-tools/v1/common/common_pb";
import { renderWithProviders as render } from "@vrooli/api-base/testing";

const getWakeWordConfig = vi.fn();
const saveWakeWordTemplate = vi.fn();
const deleteWakeWordTemplate = vi.fn();

vi.mock("../../services/wakeWord", () => ({
  getWakeWordConfig: () => getWakeWordConfig(),
  saveWakeWordTemplate: (tpl: unknown) => saveWakeWordTemplate(tpl),
  deleteWakeWordTemplate: () => deleteWakeWordTemplate(),
}));

const recordWakeWordSample = vi.fn();
vi.mock("./wakeWordRecorder", () => ({
  recordWakeWordSample: () => recordWakeWordSample(),
}));

vi.mock("@vrooli/react-component-library/ToastManager/1", () => ({ useToastActions: () => ({ push: vi.fn() }) }));

import { WakeWordPage } from "./WakeWordPage";

function renderPage() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<WakeWordPage />, { queryClient: qc });
}

// A recorder handle whose `done` resolves immediately with a fixed sample.
function fakeRecorder() {
  return Promise.resolve({
    done: Promise.resolve({
      audio: new Uint8Array([1, 2, 3]),
      format: AudioFormat.WEBM,
      sampleRateHz: 48000,
    }),
    stop: vi.fn(),
  });
}

async function recordN(startCount: number, n: number) {
  for (let i = 0; i < n; i++) {
    await userEvent.click(screen.getByTestId(selectors.wakeWord.record));
    // wait until the machine-readable sample count reflects the new sample
    // (cimode renders the i18n *key*, so we read the data-count attribute).
    const expected = startCount + i + 1;
    await waitFor(() =>
      expect(screen.getByTestId(selectors.wakeWord.sampleCount)).toHaveAttribute(
        "data-count",
        String(expected),
      ),
    );
  }
}

beforeEach(() => {
  vi.clearAllMocks();
  getWakeWordConfig.mockResolvedValue({ configured: false });
  saveWakeWordTemplate.mockResolvedValue({ configured: true });
  deleteWakeWordTemplate.mockResolvedValue({ configured: false });
  recordWakeWordSample.mockImplementation(fakeRecorder);
});

describe("WakeWordPage enrollment", () => {
  it("displays an unsupported-format failure and can record another sample", async () => {
    recordWakeWordSample.mockRejectedValueOnce(new Error("The browser produced an unsupported recording format."));
    renderPage();
    await userEvent.click(await screen.findByTestId(selectors.wakeWord.record));
    expect(await screen.findByRole("alert")).toHaveTextContent("unsupported recording format");
    expect(screen.getByTestId(selectors.wakeWord.sampleCount)).toHaveAttribute("data-count", "0");
    await recordN(0, 1);
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("enforces a minimum of 3 samples before save is enabled", async () => {
    renderPage();
    await waitFor(() => expect(screen.getByTestId(selectors.wakeWord.record)).toBeInTheDocument());

    await userEvent.type(screen.getByTestId(selectors.wakeWord.label), "hey vrooli");

    // 2 samples: save still disabled
    await recordN(0, 2);
    expect(screen.getByTestId(selectors.wakeWord.save)).toBeDisabled();

    // 3rd sample: save enabled
    await recordN(2, 1);
    expect(screen.getByTestId(selectors.wakeWord.save)).toBeEnabled();
  });

  it("caps recording at 5 samples (record disabled at max)", async () => {
    renderPage();
    await waitFor(() => expect(screen.getByTestId(selectors.wakeWord.record)).toBeInTheDocument());

    await recordN(0, 5);
    expect(screen.getByTestId(selectors.wakeWord.record)).toBeDisabled();
    // a 6th attempt is impossible — the button is disabled and the count is capped
    expect(screen.getByTestId(selectors.wakeWord.sampleCount)).toHaveAttribute("data-count", "5");
  });

  it("threshold slider is bounded to 0.1–0.95 with 0.05 steps", async () => {
    renderPage();
    await waitFor(() => expect(screen.getByTestId(selectors.wakeWord.threshold)).toBeInTheDocument());

    const slider = screen.getByTestId(selectors.wakeWord.threshold);
    expect(slider).toHaveAttribute("min", "0.1");
    expect(slider).toHaveAttribute("max", "0.95");
    expect(slider).toHaveAttribute("step", "0.05");
  });

  it("save sends label, threshold, and the recorded samples", async () => {
    renderPage();
    await waitFor(() => expect(screen.getByTestId(selectors.wakeWord.record)).toBeInTheDocument());

    await userEvent.type(screen.getByTestId(selectors.wakeWord.label), "hey vrooli");
    await recordN(0, 3);
    await userEvent.click(screen.getByTestId(selectors.wakeWord.save));

    await waitFor(() => expect(saveWakeWordTemplate).toHaveBeenCalledTimes(1));
    const arg = saveWakeWordTemplate.mock.calls[0]?.[0] as {
      label: string;
      threshold: number;
      samples: unknown[];
    };
    expect(arg.label).toBe("hey vrooli");
    expect(arg.threshold).toBeGreaterThanOrEqual(0.1);
    expect(arg.threshold).toBeLessThanOrEqual(0.95);
    expect(arg.samples).toHaveLength(3);
  });

  it("delete calls deleteWakeWordTemplate when a template is configured", async () => {
    getWakeWordConfig.mockResolvedValue({
      configured: true,
      template: { label: "hey vrooli", threshold: 0.6, samples: [{ audio: new Uint8Array(), format: AudioFormat.WEBM, sampleRateHz: 48000 }] },
    });
    renderPage();
    await waitFor(() => expect(screen.getByTestId(selectors.wakeWord.delete)).toBeEnabled());

    await userEvent.click(screen.getByTestId(selectors.wakeWord.delete));
    await waitFor(() => expect(deleteWakeWordTemplate).toHaveBeenCalledTimes(1));
  });
});

const prepare = vi.fn();
const start = vi.fn();
const dispose = vi.fn();
let options: import("@vrooli/audio-capture-browser").PassiveListenerOpts;
vi.mock("@vrooli/audio-capture-browser", async (load) => ({
  ...await load<typeof import("@vrooli/audio-capture-browser")>(),
  prepareWakeWordTemplate: (...args: unknown[]) => prepare(...args),
  PassiveListener: class {
    constructor(opts: typeof options) { options = opts; }
    start = start;
    dispose = dispose;
  },
}));

describe("testing the Pan wake phrase locally", () => {
  const testButton = () => screen.getByTestId("wake-word-test");
  const state = () => screen.getByTestId("wake-word-test-status").getAttribute("data-state");
  const saved = { label: "Hey Pan", threshold: 0.65, samples: Array.from({ length: 3 }, () => ({ audio: Uint8Array.of(9) })) };
  beforeEach(() => {
    getWakeWordConfig.mockResolvedValue({ configured: true, template: saved });
    prepare.mockResolvedValue({ label: "Hey Pan", threshold: 0.65, samples: [{}, {}, {}] });
    start.mockResolvedValue(undefined);
    dispose.mockImplementation(() => options.onMicReleased?.("manual-stop"));
  });
  afterEach(() => vi.useRealTimers());

  it.each(["triggered", "ignored", "unheard"] as const)("reports a similar phrase as %s without opening a command", async result => {
    renderPage();
    const button = await screen.findByTestId("wake-word-test-similar");
    vi.useFakeTimers();
    await act(async () => { button.click(); await vi.advanceTimersByTimeAsync(0); });
    expect(state()).toBe("listening");
    expect(screen.getByTestId("wake-word-test-status")).toHaveAttribute("data-mode", "similar");
    expect(testButton()).toBeDisabled();
    expect(button).toBeEnabled();
    const handoff = { claim: vi.fn(), cancel: vi.fn() };
    act(() => {
      if (result === "triggered") options.onWakeWordDetected({} as MediaStream, handoff);
      if (result === "ignored") options.onUnmatchedSpeech?.();
      vi.advanceTimersByTime(8_000);
    });
    expect(state()).toBe(result);
    expect(dispose).toHaveBeenCalledOnce();
    expect(testButton()).toBeEnabled();
    expect(handoff.claim).not.toHaveBeenCalled();
    expect(saveWakeWordTemplate).not.toHaveBeenCalled();
  });

  it("can cancel a similar phrase check and ignores its late rejection during another test", async () => {
    renderPage();
    const button = await screen.findByTestId("wake-word-test-similar");
    await userEvent.click(button);
    const old = options;
    await userEvent.click(button);
    expect(state()).toBe("idle");
    await userEvent.click(testButton());
    expect(button).toBeDisabled();
    act(() => { old.onUnmatchedSpeech?.(); options.onUnmatchedSpeech?.(); });
    expect(state()).toBe("listening");
  });

  it("checks the saved phrase with the command listener and discards the handoff", async () => {
    renderPage();
    await userEvent.click(await screen.findByTestId("wake-word-test"));
    await waitFor(() => expect(state()).toBe("listening"));
    expect(prepare.mock.calls[0]![0].samples).toEqual(saved.samples);
    expect(options.captureCommand).toBe(true);
    expect(screen.getByTestId(selectors.wakeWord.record)).toBeDisabled();
    expect(screen.getByTestId(selectors.wakeWord.delete)).toBeDisabled();
    const handoff = { claim: vi.fn(), cancel: vi.fn() };
    act(() => options.onWakeWordDetected({} as MediaStream, handoff));
    expect(handoff.claim).not.toHaveBeenCalled();
    expect(dispose).toHaveBeenCalledOnce();
    expect(state()).toBe("matched");
    expect(screen.getByTestId(selectors.wakeWord.record)).toBeEnabled();
    expect(saveWakeWordTemplate).not.toHaveBeenCalled();
    expect(deleteWakeWordTemplate).not.toHaveBeenCalled();
  });

  it("only checks a complete draft and clears its result when a sample changes", async () => {
    renderPage();
    await screen.findByTestId(selectors.wakeWord.record);
    await recordN(0, 2);
    expect(testButton()).toBeDisabled();
    await recordN(2, 1);
    await userEvent.click(testButton());
    await waitFor(() => expect(state()).toBe("listening"));
    expect(prepare.mock.calls[0]![0].samples[0].audio).toEqual(Uint8Array.of(1, 2, 3));
    expect(screen.getByTestId(selectors.wakeWord.save)).toBeDisabled();
    act(() => options.onWakeWordDetected({} as MediaStream));
    await userEvent.click(screen.getAllByText(strings.wakeWordAdmin.removeSample)[0]!);
    expect(state()).toBe("idle");
    expect(saveWakeWordTemplate).not.toHaveBeenCalled();
  });

  it("can stop a pending decode without ever acquiring the microphone", async () => {
    let finish!: () => void;
    prepare.mockImplementationOnce(() => new Promise(resolve => { finish = () => resolve(saved); }));
    renderPage();
    await userEvent.click(await screen.findByTestId("wake-word-test"));
    expect(state()).toBe("starting");
    await userEvent.click(testButton());
    act(() => { finish(); });
    await Promise.resolve();
    expect(start).not.toHaveBeenCalled();
    expect(state()).toBe("idle");
  });

  it("reports a timeout and ignores stale callbacks even on another test", async () => {
    renderPage();
    await screen.findByTestId("wake-word-test");
    vi.useFakeTimers();
    await act(async () => { testButton().click(); await Promise.resolve(); });
    const old = options;
    act(() => { vi.advanceTimersByTime(8_000); });
    expect(state()).toBe("missed");
    expect(dispose).toHaveBeenCalledOnce();
    await act(async () => { testButton().click(); await Promise.resolve(); });
    act(() => old.onWakeWordDetected({} as MediaStream));
    expect(state()).toBe("listening");
    act(() => options.onMicReleased?.("ended"));
    expect(state()).toBe("error");
  });

  it("reports unreadable samples without acquiring the mic and releases on departure", async () => {
    prepare.mockResolvedValueOnce(null);
    const rendered = renderPage();
    await userEvent.click(await screen.findByTestId("wake-word-test"));
    expect(state()).toBe("error");
    expect(start).not.toHaveBeenCalled();
    await userEvent.click(testButton());
    await waitFor(() => expect(state()).toBe("listening"));
    rendered.unmount();
    expect(dispose).toHaveBeenCalledOnce();
  });

  it("releases a pending microphone request and cannot reopen after navigation", async () => {
    let ready!: () => void;
    start.mockImplementationOnce(() => new Promise<void>(resolve => { ready = resolve; }));
    renderPage();
    await userEvent.click(await screen.findByTestId("wake-word-test"));
    expect(start).toHaveBeenCalledOnce();
    expect(state()).toBe("starting");
    act(() => { window.dispatchEvent(new Event("pagehide")); });
    expect(dispose).toHaveBeenCalledOnce();
    act(() => { ready(); });
    await Promise.resolve();
    expect(state()).toBe("idle");
    expect(start).toHaveBeenCalledOnce();
  });
});
