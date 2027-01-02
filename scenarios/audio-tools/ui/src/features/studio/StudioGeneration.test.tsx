import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { makeApiError } from "../../api/client";
import { strings } from "../../consts/strings";
import { err, ok } from "../../services/result";
import { synthesize } from "../../services/tts";
import { getConversationAvailability } from "../conversation/api";
import { StudioJobPage } from "./StudioJobPage";
import { DIRECT_SCRIPT_KEY, SPEAK_TEXT_KEY } from "./studioState";

vi.mock("../../services/tts", () => ({ synthesize: vi.fn() }));
vi.mock("../conversation/api", () => ({ getConversationAvailability: vi.fn() }));

function pending<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: Error) => void;
  const promise = new Promise<T>((accept, fail) => { resolve = accept; reject = fail; });
  return { promise, resolve, reject };
}

const copy = strings.studio;
const button = (name: string) => screen.getByRole("button", { name });
const change = (input: HTMLElement, value: string) => fireEvent.change(input, { target: { value } });
const clip = {
  audio: Uint8Array.of(1, 2), contentType: "audio/wav", providerTier: "local",
  providerId: "kokoro-tts", modelId: "fixture", latencyMs: 15.8,
};
function mount(job: string) {
  return render(
    <Routes><Route path="/studio/:job?" element={<StudioJobPage />} /></Routes>, { initialEntries: ["/studio/" + job] },
  );
}

class PreviewURL extends URL {
  static createObjectURL = vi.fn((_blob: Blob) => "blob:preview");
  static revokeObjectURL = vi.fn();
}

beforeEach(() => {
  vi.stubGlobal("URL", PreviewURL);
  vi.mocked(synthesize).mockResolvedValue(ok(clip));
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

describe("Studio speech previews", () => {
  it("persists the script, applies voice presets and releases each preview when replaced or closed", async () => {
    PreviewURL.createObjectURL.mockReturnValueOnce("blob:first").mockReturnValueOnce("blob:second");
    const view = mount("speak");
    const run = button(copy.speak.run);
    expect(run).toBeDisabled();
    change(screen.getByRole("textbox"), "A new beginning");
    expect(localStorage.getItem(SPEAK_TEXT_KEY)).toBe("A new beginning");
    const voice = screen.getByLabelText(copy.speak.voice);
    const speed = screen.getByLabelText(copy.speak.speed);
    for (const [label, id] of [
      [copy.speak.styles.natural, "voice.feminine.neutral"],
      [copy.speak.styles.warm, "voice.feminine.warm"],
      [copy.speak.styles.deep, "voice.masculine.warm"],
    ] as const) {
      fireEvent.click(button(label));
      expect(button(label)).toHaveAttribute("aria-pressed", "true");
      expect(voice).toHaveValue(id);
    }
    fireEvent.click(run);
    expect(await screen.findByLabelText(copy.speak.audioAria)).toHaveAttribute("src", "blob:first");
    expect(synthesize).toHaveBeenCalledWith("A new beginning", "voice.masculine.warm", 0.95, "wav");
    expect(screen.getByTestId("speak-result")).toHaveTextContent("local · kokoro-tts · 16 ms");
    change(voice, "voice.masculine.neutral");
    change(speed, "1.15");
    vi.mocked(synthesize).mockResolvedValueOnce(ok({ ...clip, contentType: "", providerTier: "", providerId: "" }));
    fireEvent.click(run);
    await screen.findByLabelText(copy.speak.audioAria);
    await waitFor(() => expect(screen.getByTestId("speak-result")).toHaveTextContent("local · tts · 16 ms"));
    expect(synthesize).toHaveBeenLastCalledWith("A new beginning", "voice.masculine.neutral", 1.15, "wav");
    expect(PreviewURL.createObjectURL.mock.calls[1]?.[0].type).toBe("audio/wav");
    expect(PreviewURL.revokeObjectURL).toHaveBeenCalledExactlyOnceWith("blob:first");
    view.unmount();
    expect(PreviewURL.revokeObjectURL).toHaveBeenLastCalledWith("blob:second");
    mount("speak");
    expect(screen.getByRole("textbox")).toHaveValue("A new beginning");
    expect(screen.queryByLabelText(copy.speak.audioAria)).toBeNull();
  });

  it("blocks duplicate submissions, gives a useful error and retries with the latest script", async () => {
    const held = pending<Awaited<ReturnType<typeof synthesize>>>();
    vi.mocked(synthesize).mockReturnValueOnce(held.promise);
    mount("speak");
    change(screen.getByRole("textbox"), "Original");
    fireEvent.click(button(copy.speak.run));
    const busy = button(copy.speak.busy);
    expect(busy).toBeDisabled();
    fireEvent.click(busy);
    expect(synthesize).toHaveBeenCalledTimes(1);
    await act(() => {
      held.resolve(err(makeApiError("unavailable", "Engine offline", 503)));
      return held.promise;
    });
    expect(screen.getByRole("alert")).toHaveTextContent("Engine offline");
    expect(PreviewURL.createObjectURL).not.toHaveBeenCalled();
    change(screen.getByRole("textbox"), "   ");
    fireEvent.click(button(copy.common.tryAgain));
    expect(synthesize).toHaveBeenCalledTimes(1);
    change(screen.getByRole("textbox"), "Revised");
    fireEvent.click(button(copy.common.tryAgain));
    await screen.findByLabelText(copy.speak.audioAria);
    expect(synthesize).toHaveBeenLastCalledWith("Revised", "voice.feminine.warm", 1, "wav");
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it.each([
    { pause: "natural", mood: copy.direct.emotions.warm, level: "50", speed: 0.95, words: "Wait,   listen. Now!" },
    { pause: "short", mood: copy.direct.emotions.excited, level: "100", speed: 1.42, words: "Wait, listen. Now!" },
    { pause: "dramatic", mood: copy.direct.emotions.calm, level: "0", speed: 0.63, words: "Wait,… listen.… Now!…" },
  ])("applies $pause pauses and pacing to playback while keeping the editable script intact", async ({ pause, mood, level, speed, words }) => {
    mount("direct");
    const run = button(copy.direct.run);
    expect(run).toBeDisabled();
    const script = "  Wait,   listen. Now!  ";
    change(screen.getByRole("textbox"), script);
    change(screen.getByLabelText(copy.direct.voice), "voice.neutral.default");
    change(screen.getByLabelText(copy.direct.pauses), pause);
    fireEvent.click(button(mood));
    for (const slider of screen.getAllByRole("slider")) change(slider, level);
    fireEvent.click(run);
    await screen.findByLabelText(copy.direct.audioAria);
    expect(synthesize).toHaveBeenCalledExactlyOnceWith(words, "voice.neutral.default", speed, "wav");
    expect(localStorage.getItem(DIRECT_SCRIPT_KEY)).toBe(script);
    expect(localStorage.getItem(SPEAK_TEXT_KEY)).toBeNull();
  });

  it("keeps an opaque provider error out of the direction panel and retries with the updated pauses", async () => {
    vi.mocked(synthesize).mockResolvedValueOnce(err(makeApiError("unknown", "[unknown]", 500)));
    mount("direct");
    change(screen.getByRole("textbox"), "First — second");
    fireEvent.click(button(copy.direct.run));
    expect(await screen.findByRole("alert")).toHaveTextContent(copy.direct.failed);
    expect(screen.getByRole("alert")).not.toHaveTextContent("unknown");
    change(screen.getByLabelText(copy.direct.pauses), "short");
    fireEvent.click(button(copy.common.tryAgain));
    await screen.findByLabelText(copy.direct.audioAria);
    expect(synthesize).toHaveBeenLastCalledWith("First second", "voice.feminine.warm", 0.95, "wav");
  });
});

describe("Studio conversation entry", () => {
  it.each(["unsupported-browser", "unavailable", "sign-in"] as const)("withholds the start link while %s and checks again before linking", async status => {
    vi.mocked(getConversationAvailability).mockResolvedValueOnce({ status }).mockResolvedValueOnce({
      status: "available", provider: "local-duplex", model: "local-chain-v1", kind: "local",
      socketUrl: "ws://localhost", minBudgetMicros: 0, maxBudgetMicros: 0,
    });
    mount("converse");
    expect(screen.getByRole("status")).toHaveTextContent(copy.converse.checking);
    await screen.findByText(status === "unsupported-browser" ? copy.converse.unsupported : copy.converse.unavailable);
    expect(screen.queryByRole("link", { name: copy.converse.start })).toBeNull();
    expect(screen.getByRole("link", { name: copy.converse.reviewRoute })).toHaveAttribute("href", "/");
    fireEvent.click(button(copy.converse.checkAgain));
    expect(await screen.findByRole("link", { name: copy.converse.start })).toHaveAttribute("href", "/conversation");
    expect(getConversationAvailability).toHaveBeenCalledTimes(2);
  });

  it.each(["resolve", "reject"])("aborts pending route discovery and ignores a late %s on departure", async outcome => {
    const held = pending<Awaited<ReturnType<typeof getConversationAvailability>>>();
    vi.mocked(getConversationAvailability).mockRejectedValueOnce(new Error("unknown")).mockReturnValueOnce(held.promise);
    const view = mount("converse");
    expect(await screen.findByRole("alert")).toHaveTextContent(copy.common.unknownError);
    fireEvent.click(button(copy.converse.checkAgain));
    expect(screen.getByRole("status")).toHaveTextContent(copy.converse.checking);
    const signal = vi.mocked(getConversationAvailability).mock.lastCall?.[0];
    view.unmount();
    expect(signal?.aborted).toBe(true);
    await act(() => {
      if (outcome === "resolve") held.resolve({ status: "unavailable" });
      else held.reject(new Error("aborted"));
      return held.promise.catch(() => undefined);
    });
  });

  it.each(["", "retired"])("offers a safe path back from missing or unknown job %s", job => {
    mount(job);
    expect(screen.getByRole("heading")).toHaveTextContent(copy.jobMeta.notFoundHeading);
    expect(screen.getByRole("link", { name: copy.common.allJobs })).toHaveAttribute("href", "/");
    expect(synthesize).not.toHaveBeenCalled();
    expect(getConversationAvailability).not.toHaveBeenCalled();
  });
});

describe("Studio consent record", () => {
  const storageKey = "audio-tools.studio.clone-consent.v1";
  const sample = new File(["synthetic fixture"], "tone.wav", { type: "audio/wav" });

  function fillForm() {
    const save = button(copy.clone.save);
    const picker = screen.getByLabelText(copy.clone.sampleLabel);
    const click = vi.spyOn(picker, "click");
    fireEvent.click(button(copy.clone.chooseRecording));
    expect(click).toHaveBeenCalledOnce();
    click.mockRestore();
    change(screen.getByRole("textbox"), "  Test Voice  ");
    fireEvent.change(picker, { target: { files: [sample] } });
    for (const confirmation of screen.getAllByRole("checkbox")) {
      expect(save).toBeDisabled();
      fireEvent.click(confirmation);
    }
    expect(save).toBeEnabled();
    fireEvent.change(picker, { target: { files: [] } });
    expect(save).toBeDisabled();
    fireEvent.change(picker, { target: { files: [sample] } });
    fireEvent.click(save);
  }

  it("requires each acknowledgment and a sample, exports only the local record and resets consent on deletion", async () => {
    const first = mount("clone");
    fillForm();
    const stored = localStorage.getItem(storageKey);
    expect(stored).not.toContain("synthetic fixture");
    expect(JSON.parse(stored ?? "null")).toMatchObject({
      name: "Test Voice", sampleName: "tone.wav", sampleSize: sample.size,
      permission: true, adult: true, revocable: true, disclosure: true,
    });
    first.unmount();
    mount("clone");
    expect(screen.getByRole("status")).toHaveTextContent(copy.clone.savedName);
    expect(screen.getByRole("link", { name: copy.clone.openProvider })).toHaveAttribute("href", "/configuration");
    const download = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
    try {
      fireEvent.click(button(copy.clone.downloadConsent));
      expect(download.mock.contexts[0]).toMatchObject({ download: "consent-test-voice.json" });
      expect(PreviewURL.revokeObjectURL).toHaveBeenCalledExactlyOnceWith("blob:preview");
      const blob = PreviewURL.createObjectURL.mock.calls[0]?.[0];
      if (!blob) throw new Error("missing consent download");
      const reader = new FileReader();
      const exported = new Promise<string>((resolve, reject) => {
        reader.onload = () => resolve(typeof reader.result === "string" ? reader.result : "");
        reader.onerror = () => reject(new Error("failed to read the consent download"));
      });
      reader.readAsText(blob);
      expect(JSON.parse(await exported)).toEqual({
        voiceName: "Test Voice", referenceRecording: "tone.wav", referenceBytes: sample.size,
        permission: true, adultOnly: true, revocable: true, disclosure: "AI-generated voice", savedAt: expect.any(String),
      });
    } finally {
      download.mockRestore();
    }
    fireEvent.click(button(copy.clone.deleteConsent));
    expect(localStorage.getItem(storageKey)).toBeNull();
    expect(screen.getByRole("textbox")).toHaveValue("");
    for (const box of screen.getAllByRole("checkbox")) expect(box).not.toBeChecked();
    expect(button(copy.clone.save)).toBeDisabled();
    expect(synthesize).not.toHaveBeenCalled();
  });

  it.each(["{", '{"saved":"true","name":5,"sampleName":false,"sampleSize":"1","savedAt":0}'])(
    "does not preapprove a damaged record", raw => {
      localStorage.setItem(storageKey, raw);
      mount("clone");
      expect(screen.getByRole("textbox")).toHaveValue("");
      expect(button(copy.clone.save)).toBeDisabled();
      expect(screen.queryByRole("button", { name: copy.clone.downloadConsent })).toBeNull();
    },
  );

  it("keeps a blocked storage write scoped to the current visit", () => {
    const view = mount("clone");
    const write = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("quota"); });
    try {
      fillForm();
      expect(screen.getByRole("status")).toHaveTextContent(copy.clone.savedName);
    } finally {
      write.mockRestore();
    }
    view.unmount();
    mount("clone");
    expect(button(copy.clone.save)).toBeDisabled();
    for (const box of screen.getAllByRole("checkbox")) expect(box).not.toBeChecked();
  });
});
