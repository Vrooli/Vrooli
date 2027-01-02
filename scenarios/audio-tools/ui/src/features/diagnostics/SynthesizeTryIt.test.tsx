import { create } from "@bufbuild/protobuf";
import { GetOptionsResponseSchema, HostedSpeechFeature } from "@vrooli/proto-types/audio-tools/v1/hosted/hosted_pb";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { act, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { cleanupTestProviders } from "@vrooli/api-base/testing";
import { renderWithProviders } from "../../test-utils";
import { strings } from "../../consts/strings";
import { makeApiError } from "../../api/client";

vi.mock("../../services/tts", () => ({
  synthesize: vi.fn(),
  listVoices: vi.fn(),
}));

vi.mock("../../services/hostedSpeech", async (importOriginal) => ({
  ...await importOriginal<typeof import("../../services/hostedSpeech")>(),
  getHostedSpeechOptions: vi.fn(),
  cancelHostedSpeech: vi.fn(),
}));

import { SynthesizeTryIt } from "./SynthesizeTryIt";
import { listVoices, synthesize } from "../../services/tts";
import { cancelHostedSpeech, getHostedSpeechOptions, HostedBatchPendingError } from "../../services/hostedSpeech";

class PreviewURL extends URL {
  static createObjectURL = vi.fn(() => "blob:fake");
  static revokeObjectURL = vi.fn();
}

const pause = vi.fn<() => void>();
const synthesis = {
  ok: true,
  data: {
    audio: new Uint8Array([1, 2, 3, 4]),
    contentType: "audio/wav",
    providerTier: "local",
    providerId: "kokoro",
    modelId: "v1",
    latencyMs: 8,
  },
} satisfies Awaited<ReturnType<typeof synthesize>>;

function pending<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((accept) => { resolve = accept; });
  const finish = (value: T) => act(async () => {
    resolve(value);
    await promise;
  });
  return { promise, finish };
}

function delaySynthesis() {
  const request = pending<Awaited<ReturnType<typeof synthesize>>>();
  vi.mocked(synthesize).mockReturnValueOnce(request.promise);
  return () => request.finish(synthesis);
}

beforeEach(() => {
  vi.mocked(listVoices).mockResolvedValue({ ok: true, data: [] });
  vi.mocked(getHostedSpeechOptions).mockResolvedValue({ ok: true, data: create(GetOptionsResponseSchema) });
  vi.mocked(cancelHostedSpeech).mockResolvedValue({ ok: true, data: undefined });
  vi.mocked(synthesize).mockResolvedValue(synthesis);
  vi.stubGlobal("URL", PreviewURL);
  const pauseSpy = vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(pause);
  const loadSpy = vi.spyOn(HTMLMediaElement.prototype, "load").mockImplementation(() => {});
  return () => {
    cleanupTestProviders();
    pauseSpy.mockRestore();
    loadSpy.mockRestore();
    vi.unstubAllGlobals();
    vi.clearAllMocks();
  };
});

describe("SynthesizeTryIt", () => {
  it("disables the synthesize action until text is entered", async () => {
    renderWithProviders(<SynthesizeTryIt onTrace={() => {}} />);
    const btn = await screen.findByRole("button", { name: new RegExp(strings.diagnostics.synthesizeAction, "i") });
    expect(btn).toBeDisabled();
    expect(screen.queryByLabelText(strings.diagnostics.synthesizeDestination)).not.toBeInTheDocument();
  });

  it("on success: invokes synthesize and emits a trace", async () => {
    const onTrace = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<SynthesizeTryIt onTrace={onTrace} />);
    await user.type(screen.getByPlaceholderText(strings.diagnostics.synthesizeTextPlaceholder), "hello");
    await user.click(screen.getByRole("button", { name: new RegExp(strings.diagnostics.synthesizeAction, "i") }));
    await waitFor(() => expect(vi.mocked(synthesize)).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(onTrace).toHaveBeenCalledWith(expect.objectContaining({ providerId: "kokoro" })));
  });

  it("on error: renders the ApiErrorState load-failed copy key", async () => {
    vi.mocked(synthesize).mockResolvedValue({ ok: false, error: makeApiError("internal", "synth-failed", 500) });
    const user = userEvent.setup();
    renderWithProviders(<SynthesizeTryIt onTrace={() => {}} />);
    await user.type(screen.getByPlaceholderText(strings.diagnostics.synthesizeTextPlaceholder), "hello");
    await user.click(screen.getByRole("button", { name: new RegExp(strings.diagnostics.synthesizeAction, "i") }));
    await waitFor(() => expect(screen.getByText(strings.apiError.loadFailedTitle)).toBeInTheDocument());
  });

  it("aborts a pending request on unmount and ignores its late response", async () => {
    const finish = delaySynthesis();
    const onTrace = vi.fn();
    const user = userEvent.setup();
    const view = renderWithProviders(<SynthesizeTryIt onTrace={onTrace} />);
    await user.type(screen.getByPlaceholderText(strings.diagnostics.synthesizeTextPlaceholder), "hello");
    await user.click(screen.getByRole("button", { name: new RegExp(strings.diagnostics.synthesizeAction, "i") }));
    view.unmount();
    await finish();
    expect(vi.mocked(synthesize).mock.calls[0]?.at(4)).toMatchObject({ aborted: true });
    expect(PreviewURL.createObjectURL).not.toHaveBeenCalled();
    expect(onTrace).not.toHaveBeenCalled();
  });

  it("releases the completed preview URL on unmount", async () => {
    const user = userEvent.setup();
    const view = renderWithProviders(<SynthesizeTryIt onTrace={() => {}} />);
    await user.type(screen.getByPlaceholderText(strings.diagnostics.synthesizeTextPlaceholder), "hello");
    await user.click(screen.getByRole("button", { name: new RegExp(strings.diagnostics.synthesizeAction, "i") }));
    await waitFor(() => expect(view.container.querySelector("audio")?.src).toBe("blob:fake"));
    view.unmount();
    expect(PreviewURL.revokeObjectURL).toHaveBeenCalledExactlyOnceWith("blob:fake");
    expect(pause).toHaveBeenCalledOnce();
  });

  it("lets a canceled synthesis be retried before the first response arrives", async () => {
    const finish = delaySynthesis();
    const onTrace = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<SynthesizeTryIt onTrace={onTrace} />);
    await user.type(screen.getByPlaceholderText(strings.diagnostics.synthesizeTextPlaceholder), "hello");
    const synthesizeButton = () => screen.getByRole("button", { name: strings.diagnostics.synthesizeAction });
    await user.click(synthesizeButton());
    await user.click(screen.getByRole("button", { name: strings.diagnostics.synthesizeCancel }));
    expect(vi.mocked(synthesize).mock.calls[0]?.[4]?.aborted).toBe(true);

    await user.click(synthesizeButton());
    await waitFor(() => expect(onTrace).toHaveBeenCalledOnce());
    await finish();
    expect(PreviewURL.createObjectURL).toHaveBeenCalledOnce();
    expect(onTrace).toHaveBeenCalledOnce();
  });

  it("omits hosted processing when discovery fails", async () => {
    vi.mocked(getHostedSpeechOptions).mockResolvedValue({
      ok: false, error: makeApiError("permission_denied", "no hosted access", 403),
    });
    renderWithProviders(<SynthesizeTryIt onTrace={() => {}} />);
    await waitFor(() => expect(getHostedSpeechOptions).toHaveBeenCalledOnce());
    expect(screen.queryByLabelText(strings.diagnostics.synthesizeDestination)).not.toBeInTheDocument();
    expect(screen.queryByText(strings.apiError.loadFailedTitle)).not.toBeInTheDocument();
  });

  it("keeps standard synthesis as the default even when hosted voices are offered", async () => {
    vi.mocked(getHostedSpeechOptions).mockResolvedValue({ ok: true, data: create(GetOptionsResponseSchema, { presetVoiceIds: ["voice.neutral.default"] }) });
    const user = userEvent.setup();
    renderWithProviders(<SynthesizeTryIt onTrace={() => {}} />);
    expect(await screen.findByLabelText(strings.diagnostics.synthesizeDestination)).toHaveValue("standard");
    await user.type(screen.getByPlaceholderText(strings.diagnostics.synthesizeTextPlaceholder), "hello");
    await user.click(screen.getByRole("button", { name: strings.diagnostics.synthesizeAction }));
    expect(synthesize).toHaveBeenCalledExactlyOnceWith("hello", "voice.feminine.warm", 1, "wav", expect.any(AbortSignal));
  });

  it("retries ambiguous failure with the exact hosted voice, text and operation ID", async () => {
    vi.mocked(synthesize).mockResolvedValueOnce({
      ok: false, error: makeApiError("unavailable", "response lost", 503),
    });
    const user = await renderHostedInput();
    const voice = screen.getByLabelText(strings.diagnostics.synthesizeVoiceLabel);
    expect(Array.from((voice as HTMLSelectElement).options, ({ value }) => value)).toEqual([
      "voice.neutral.default", "voice.feminine.clear",
    ]);
    await user.selectOptions(voice, "voice.feminine.clear");
    await user.click(screen.getByRole("button", { name: strings.diagnostics.synthesizeAction }));
    expect(voice).toBeDisabled();
    expect(screen.getByText(strings.apiError.loadFailedTitle)).toBeInTheDocument();
    expect(screen.queryByText(strings.diagnostics.hostedStillProcessing)).not.toBeInTheDocument();
    const initial = vi.mocked(synthesize).mock.calls[0]!;
    expect(initial[5]).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
    await user.click(screen.getByRole("button", { name: strings.diagnostics.synthesizeHostedRetry }));
    expect(synthesize).toHaveBeenLastCalledWith("Café prêt", "voice.feminine.clear", 1, "wav", expect.any(AbortSignal), initial[5]);
    await waitFor(() => expect(voice).toBeEnabled());
    expect(PreviewURL.createObjectURL).toHaveBeenCalledOnce();
  });

  it("reports hosted processing without an error and retains the synthesis settings until it succeeds", async () => {
    vi.mocked(synthesize).mockResolvedValueOnce({ ok: false, error: new HostedBatchPendingError("accepted") });
    const user = await renderHostedInput();
    const text = screen.getByPlaceholderText(strings.diagnostics.synthesizeTextPlaceholder);
    const voice = screen.getByLabelText(strings.diagnostics.synthesizeVoiceLabel);
    await user.selectOptions(voice, "voice.feminine.clear");
    await user.click(screen.getByRole("button", { name: strings.diagnostics.synthesizeAction }));
    expect(await screen.findByText(strings.diagnostics.hostedStillProcessing)).toHaveAttribute("role", "status");
    expect(screen.queryByText(strings.apiError.loadFailedTitle)).not.toBeInTheDocument();
    expect(text).toBeDisabled();
    expect(voice).toBeDisabled();
    expect(synthesize).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("button", { name: strings.diagnostics.synthesizeHostedCancel })).toBeEnabled();
    const key = vi.mocked(synthesize).mock.calls[0]?.[5];
    await user.click(screen.getByRole("button", { name: strings.diagnostics.synthesizeHostedRetry }));
    expect(synthesize).toHaveBeenLastCalledWith("Café prêt", "voice.feminine.clear", 1, "wav", expect.any(AbortSignal), key);
    expect(synthesize).toHaveBeenCalledTimes(2);
    await waitFor(() => expect(text).toBeEnabled());
    expect(screen.queryByText(strings.diagnostics.hostedStillProcessing)).not.toBeInTheDocument();
    expect(PreviewURL.createObjectURL).toHaveBeenCalledOnce();
  });

  it("aborts only after the separate hosted cancellation succeeds", async () => {
    const finishSynthesis = delaySynthesis();
    const cancellation = pending<Awaited<ReturnType<typeof cancelHostedSpeech>>>();
    vi.mocked(cancelHostedSpeech)
      .mockResolvedValueOnce({ ok: false, error: makeApiError("unavailable", "try again", 503) })
      .mockReturnValueOnce(cancellation.promise);
    const user = await renderHostedInput();
    await user.click(screen.getByRole("button", { name: strings.diagnostics.synthesizeAction }));
    const operation = vi.mocked(synthesize).mock.calls[0]!;
    const cancelButton = () => screen.getByRole("button", { name: strings.diagnostics.synthesizeHostedCancel });
    await user.click(cancelButton());
    await screen.findByText(strings.apiError.loadFailedTitle);
    expect(operation[4]?.aborted).toBe(false);
    await user.click(cancelButton());
    expect(cancelHostedSpeech).toHaveBeenCalledTimes(2);
    const [feature, id, signal] = vi.mocked(cancelHostedSpeech).mock.calls[1]!;
    expect(feature).toBe(HostedSpeechFeature.PRESET_SYNTHESIS);
    expect(id).toBe(operation[5]);
    expect(signal).not.toBe(operation[4]);
    expect(operation[4]?.aborted).toBe(false);
    await cancellation.finish({ ok: true, data: undefined });
    expect(operation[4]?.aborted).toBe(true);
    await finishSynthesis();
    expect(PreviewURL.createObjectURL).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: strings.diagnostics.synthesizeAction }));
    expect(vi.mocked(synthesize).mock.calls[1]?.[5]).not.toBe(operation[5]);
  });

  it("aborts hosted waiting on navigation without issuing an explicit cancel", async () => {
    vi.mocked(synthesize).mockImplementationOnce(() => new Promise(() => {}));
    const user = await renderHostedInput();
    await user.click(screen.getByRole("button", { name: strings.diagnostics.synthesizeAction }));
    act(() => { window.dispatchEvent(new Event("pagehide")); });
    expect(vi.mocked(synthesize).mock.calls[0]?.[4]?.aborted).toBe(true);
    expect(cancelHostedSpeech).not.toHaveBeenCalled();
  });

  it("keeps the completed playable result if acknowledgement wins a cancellation race", async () => {
    const finishSynthesis = delaySynthesis();
    const cancellation = pending<Awaited<ReturnType<typeof cancelHostedSpeech>>>();
    vi.mocked(cancelHostedSpeech).mockReturnValueOnce(cancellation.promise);
    const user = await renderHostedInput();
    await user.click(screen.getByRole("button", { name: strings.diagnostics.synthesizeAction }));
    await user.click(screen.getByRole("button", { name: strings.diagnostics.synthesizeHostedCancel }));
    await finishSynthesis();
    await cancellation.finish({
      ok: false, error: makeApiError("failed_precondition", "already acknowledged", 412),
    });
    expect(PreviewURL.createObjectURL).toHaveBeenCalledOnce();
    expect(PreviewURL.revokeObjectURL).not.toHaveBeenCalled();
    expect(screen.queryByText(strings.apiError.loadFailedTitle)).not.toBeInTheDocument();
  });
});

async function renderHostedInput() {
  vi.mocked(getHostedSpeechOptions).mockResolvedValue({ ok: true, data: create(GetOptionsResponseSchema, { presetVoiceIds: ["voice.neutral.default", "voice.feminine.clear"] }) });
  const user = userEvent.setup();
  renderWithProviders(<SynthesizeTryIt onTrace={() => {}} />);
  await user.selectOptions(await screen.findByLabelText(strings.diagnostics.synthesizeDestination), "hosted");
  await user.type(screen.getByPlaceholderText(strings.diagnostics.synthesizeTextPlaceholder), "Café prêt");
  return user;
}
