import { StrictMode } from "react";
import { DICTATE_NOTES_KEY } from "./studioState";
import { useDictationNotes } from "./useDictationNotes";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { beforeEach, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { QuietRetry } from "./QuietRetry";
import { prepareQuietRetry } from "@vrooli/audio-capture-browser";

const { resolve, transcribe } = vi.hoisted(() => ({ resolve: vi.fn(), transcribe: vi.fn() }));
vi.mock("../../services/models", () => ({ resolveModel: resolve }));
vi.mock("../../audio-integration/api/voice", () => ({ transcribeAudioDetailed: transcribe }));

const model = { id: "installed", readiness: "available", engineIds: ["whisper-local"], providerIds: ["whisper-stt"] };
beforeEach(() => {
  resolve.mockReset().mockResolvedValue({ ok: true, data: { model } });
  transcribe.mockReset();
});

function retryWav() {
  return new Promise<ArrayBuffer>((done, fail) => {
    const reader = new FileReader();
    reader.onload = () => reader.result instanceof ArrayBuffer ? done(reader.result) : fail(new Error("Missing WAV bytes"));
    reader.onerror = fail;
    const copy: unknown = transcribe.mock.calls[0]?.[0];
    if (copy instanceof Blob) reader.readAsArrayBuffer(copy);
    else fail(new Error("Missing recording"));
  });
}

function start() {
  const pcm = Int16Array.of(-256, 0, 100);
  const review = vi.fn();
  const { unmount } = render(<QuietRetry amplified={prepareQuietRetry(pcm)!.amplified} onReview={review} />);
  expect(transcribe).not.toHaveBeenCalled();
  fireEvent.click(screen.getByTestId("quiet-retry"));
  expect(screen.getByTestId("quiet-retry")).toBeDisabled();
  return { review, unmount, pcm };
}

it("keeps the verification cause when reviewing an amplified copy", async () => {
  transcribe.mockResolvedValue({ text: "Check.", speakerPolicy: "degraded", speakerPolicyCause: "insufficient_speech" });
  const { review } = start();
  await waitFor(() => expect(review).toHaveBeenCalledWith("Check.", { unverified: true, speakerCause: "insufficient_speech" }));
});

it("explains a speaker mismatch and withholds the rejected copy", async () => {
  const rejectedText = "private";
  transcribe.mockResolvedValue({ text: rejectedText, speakerPolicy: "rejected", speakerPolicyCause: "speaker_mismatch" });
  const { review } = start();
  expect(await screen.findByText(strings.dictationStudio.excludeDifferentSpeaker)).toBeVisible();
  expect(review).not.toHaveBeenCalled();
  expect(document.body).not.toHaveTextContent(rejectedText);
});

it.each(["degraded", "applied", undefined])("reviews %s speech from one amplified local copy", async speakerPolicy => {
  transcribe.mockResolvedValue({ text: " check me ", speakerPolicy });
  const { review, pcm } = start();
  await waitFor(() => expect(review).toHaveBeenCalledOnce());
  if (speakerPolicy === "degraded") expect(review).toHaveBeenCalledWith("check me", { unverified: true });
  else expect(review).toHaveBeenCalledWith("check me");
  expect(transcribe).toHaveBeenCalledTimes(1);
  expect(transcribe).toHaveBeenCalledWith(expect.any(Blob), "en", {
    providerTier: "local", providerId: "whisper-stt", modelId: "installed",
  }, expect.any(AbortSignal));
  const wav = await retryWav();
  expect([...new Int16Array(wav, 44)]).toEqual([-8192, 0, 3200]);
  expect([...pcm]).toEqual([-256, 0, 100]);
});

it.each(["rejected", "unknown", "empty", "offline", "wrong-provider"])("withholds %s results", async kind => {
  if (kind === "wrong-provider") resolve.mockResolvedValue({ ok: true, data: { model: { ...model, providerIds: ["remote"] } } });
  if (kind === "offline") transcribe.mockRejectedValue(new Error());
  else transcribe.mockResolvedValue({ text: kind === "empty" ? " " : "words", speakerPolicy: kind === "empty" ? "applied" : kind });
  const { review } = start();
  const message = kind === "rejected" ? strings.dictationStudio.speakerRejected : strings.studio.dictate.quietFailed;
  expect(await screen.findByText(message)).toBeVisible();
  if (kind === "rejected") expect(screen.queryByTestId("quiet-retry")).toBeNull();
  expect(review).not.toHaveBeenCalled();
  if (kind === "wrong-provider") expect(transcribe).not.toHaveBeenCalled();
});

it("drops late text when another recording starts", async () => {
  let finish!: (value: { text: string }) => void;
  transcribe.mockReturnValue(new Promise(done => { finish = done; }));
  const { review, unmount } = start();
  await waitFor(() => expect(transcribe).toHaveBeenCalledOnce());
  unmount();
  await act(() => { finish({ text: "stale" }); return Promise.resolve(); });
  expect(review).not.toHaveBeenCalled();
});

it("does not send audio after leaving during model selection", async () => {
  const { unmount } = start();
  unmount();
  await act(() => Promise.resolve());
  expect(transcribe).not.toHaveBeenCalled();
});

it("keeps edits made during a quiet retry when storage recovers before transcription", async () => {
  const amplified = prepareQuietRetry(Int16Array.of(-20, 15))!.amplified;
  function Workspace() {
    const draft = useDictationNotes();
    return <>
      <textarea value={draft.notes} onChange={event => draft.replace(event.target.value)} />
      <QuietRetry amplified={amplified} onReview={text => draft.review(text)} />
      <output aria-label="Pending">{draft.pending}</output>
    </>;
  }
  let finish!: (value: { text: string }) => void;
  transcribe.mockReturnValue(new Promise(done => { finish = done; }));
  render(<Workspace />);
  const notes = screen.getByRole("textbox");
  fireEvent.change(notes, { target: { value: "Saved" } });
  fireEvent.click(screen.getByTestId("quiet-retry"));
  await waitFor(() => expect(transcribe).toHaveBeenCalledOnce());
  const write = vi.spyOn(Storage.prototype, "setItem").mockImplementationOnce(() => {
    throw new DOMException("full", "QuotaExceededError");
  });
  try {
    fireEvent.change(notes, { target: { value: "Saved plus new words" } });
    expect(notes).toHaveValue("Saved plus new words");
  } finally {
    write.mockRestore();
  }
  await act(() => { finish({ text: "Quiet speech." }); return Promise.resolve(); });
  expect(screen.getByRole("status", { name: "Pending" })).toHaveTextContent("Quiet speech.");
  expect(JSON.parse(localStorage.getItem(DICTATE_NOTES_KEY)!)).toEqual({
    notes: "Saved plus new words", pending: "Quiet speech.",
  });
  expect(notes).toHaveValue("Saved plus new words");
});

it("gives each replacement recording a fresh attempt and ignores stale results even if PCM returns", async () => {
  const a = Int16Array.of(40);
  const b = Int16Array.of(50);
  const review = vi.fn();
  let finish!: (value: { text: string }) => void;
  transcribe.mockReturnValueOnce(new Promise(done => { finish = done; })).mockResolvedValue({ text: "current" });
  const clip = (pcm: Int16Array) => <QuietRetry amplified={prepareQuietRetry(pcm)!.amplified} onReview={review} />;
  const view = render(clip(a));
  fireEvent.click(screen.getByTestId("quiet-retry"));
  await waitFor(() => expect(transcribe).toHaveBeenCalledOnce());
  const signal = transcribe.mock.calls[0]?.at(-1);
  expect(signal?.aborted).toBe(false);
  view.rerender(clip(b));
  expect(signal.aborted).toBe(true);
  expect(screen.getByTestId("quiet-retry")).toBeEnabled();
  view.rerender(clip(a));
  await act(() => { finish({ text: "earlier attempt" }); return Promise.resolve(); });
  expect(review).not.toHaveBeenCalled();
  fireEvent.click(screen.getByTestId("quiet-retry"));
  await waitFor(() => expect(review).toHaveBeenCalledWith("current"));
});

it("starts one local recovery for a fresh quiet turn and sends mixed words only to review", async () => {
  const review = vi.fn();
  const started = vi.fn();
  const pcm = new Int16Array(32000).fill(32);
  transcribe.mockResolvedValue({ speakerPolicy: "applied", text: "Do not approve. Send the calendar." });
  render(<StrictMode><QuietRetry initialPrompt="Vrooli." amplified={prepareQuietRetry(pcm)!.amplified} onReview={review} onAutoStart={started} /></StrictMode>);
  await waitFor(() => expect(review).toHaveBeenCalledWith("Do not approve. Send the calendar."));
  expect(started).toHaveBeenCalledOnce();
  expect(resolve).toHaveBeenCalledOnce();
  expect(resolve).toHaveBeenCalledWith({ capability: "stt", language: "en", engineId: "whisper-local", requireLocalBatch: true }, expect.any(AbortSignal));
  expect(transcribe).toHaveBeenCalledOnce();
  expect(transcribe).toHaveBeenCalledWith(expect.any(Blob), "en", {
    providerTier: "local", providerId: "whisper-stt", modelId: "installed", initialPrompt: "Vrooli.",
  }, expect.any(AbortSignal));
  expect(pcm[0]).toBe(32);
});

it("keeps a failed automatic attempt manual until explicitly retried", async () => {
  const review = vi.fn();
  const started = vi.fn();
  transcribe.mockRejectedValueOnce(new Error()).mockResolvedValue({ text: "again", speakerPolicy: "degraded" });
  render(<QuietRetry amplified={new Int16Array(16000).fill(1024)} onReview={review} onAutoStart={started} />);
  await screen.findByText(strings.studio.dictate.quietFailed);
  expect(transcribe).toHaveBeenCalledOnce();
  expect(review).not.toHaveBeenCalled();
  fireEvent.click(screen.getByTestId("quiet-retry"));
  await waitFor(() => expect(review).toHaveBeenCalledWith("again", { unverified: true }));
  expect(started).toHaveBeenCalledOnce();
});

it("recovers a low-level recording with a stronger transient from the precomputed review copy", async () => {
  const pcm = new Int16Array(32000).fill(80);
  pcm[0] = -1036;
  const review = vi.fn();
  transcribe.mockResolvedValue({ text: "quiet", speakerPolicy: "applied" });
  render(<QuietRetry amplified={prepareQuietRetry(pcm)!.amplified}
    onAutoStart={vi.fn()} onReview={review} />);
  await waitFor(() => expect(review).toHaveBeenCalledWith("quiet"));
  expect([...new Int16Array(await retryWav(), 44, 2)]).toEqual([-7252, 560]);
  expect(pcm[0]).toBe(-1036);
});

it("cancels model selection when the recording is removed before upload", async () => {
  let finish!: () => void;
  resolve.mockReturnValueOnce(new Promise(done => { finish = () => done({ ok: true, data: { model } }); }));
  const view = render(<QuietRetry amplified={Int16Array.of(1024)} onReview={vi.fn()} />);
  fireEvent.click(screen.getByTestId("quiet-retry"));
  const signal = resolve.mock.calls[0]?.[1];
  expect(signal.aborted).toBe(false);
  view.unmount();
  expect(signal.aborted).toBe(true);
  await act(() => Promise.resolve().then(finish));
  expect(transcribe).not.toHaveBeenCalled();
});

it("pins model resolution and local decoding to the original language", async () => {
  const review = vi.fn();
  transcribe.mockResolvedValue({ text: "Bonjour!" });
  render(<QuietRetry amplified={Int16Array.of(30)} language="fr" onReview={review} />);
  fireEvent.click(screen.getByTestId("quiet-retry"));
  await waitFor(() => expect(review).toHaveBeenCalledWith("Bonjour!"));
  expect(resolve).toHaveBeenCalledWith(expect.objectContaining({ language: "fr", requireLocalBatch: true }), expect.any(AbortSignal));
  expect(transcribe).toHaveBeenCalledWith(expect.any(Blob), "fr", expect.objectContaining({ providerTier: "local" }), expect.any(AbortSignal));
});
