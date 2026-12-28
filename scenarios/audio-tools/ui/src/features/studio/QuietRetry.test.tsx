import { StrictMode } from "react";
import { DICTATE_NOTES_KEY } from "./studioState";
import { useDictationNotes } from "./useDictationNotes";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { QuietRetry } from "./QuietRetry";
import { quietReviewSamples } from "./quietAudio";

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
  const { unmount } = render(<QuietRetry pcm={pcm} onReview={review} />);
  expect(transcribe).not.toHaveBeenCalled();
  fireEvent.click(screen.getByTestId("quiet-retry"));
  expect(screen.getByTestId("quiet-retry")).toBeDisabled();
  return { review, unmount, pcm };
}

it("excludes digital silence and peaks outside the safe range", () => {
  expect(quietReviewSamples(new Int16Array(16000))).toBeUndefined();
  expect(quietReviewSamples(Int16Array.of(0, -256))).toBeDefined();
  expect(quietReviewSamples(Int16Array.of(5, 257))).toBeUndefined();
  expect(quietReviewSamples(Int16Array.of(-32768))).toBeUndefined();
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

it.each([
  [Int16Array.of(-40, 8), [-40, 8]],
  [Int16Array.of(500, 8), [-32, 0]],
  [Int16Array.of(-40), [-32, 0]],
])("checks the precision copy against the retained recording before review %#", async (retryPcm, expected) => {
  transcribe.mockResolvedValue({ text: "review me", speakerPolicy: "applied" });
  const review = vi.fn();
  render(<QuietRetry pcm={Int16Array.of(-1, 0)} retryPcm={retryPcm} onReview={review} />);
  fireEvent.click(screen.getByTestId("quiet-retry"));
  await waitFor(() => expect(review).toHaveBeenCalledWith("review me"));
  const bytes = await retryWav();
  expect(Array.from(new Int16Array(bytes, 44))).toEqual(expected);
});

it("keeps edits made during a quiet retry when storage recovers before transcription", async () => {
  const pcm = Int16Array.of(-20, 15);
  function Workspace() {
    const draft = useDictationNotes();
    return <>
      <textarea value={draft.notes} onChange={event => draft.replace(event.target.value)} />
      <QuietRetry pcm={pcm} onReview={text => draft.review(text)} />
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
  const clip = (pcm: Int16Array) => <QuietRetry pcm={pcm} onReview={review} />;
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
  render(<StrictMode><QuietRetry initialPrompt="Vrooli." pcm={pcm} onReview={review} onAutoStart={started} /></StrictMode>);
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
  render(<QuietRetry pcm={new Int16Array(16000).fill(32)} onReview={review} onAutoStart={started} />);
  await screen.findByText(strings.studio.dictate.quietFailed);
  expect(transcribe).toHaveBeenCalledOnce();
  expect(review).not.toHaveBeenCalled();
  fireEvent.click(screen.getByTestId("quiet-retry"));
  await waitFor(() => expect(review).toHaveBeenCalledWith("again", { unverified: true }));
  expect(started).toHaveBeenCalledOnce();
});

it("recovers a low-level recording with a stronger transient without accepting a mismatched precision copy", async () => {
  const pcm = new Int16Array(32000).fill(80);
  pcm[0] = -1036;
  const review = vi.fn();
  transcribe.mockResolvedValue({ text: "quiet", speakerPolicy: "applied" });
  render(<QuietRetry pcm={pcm} retryPcm={new Int16Array(pcm.length).fill(30000)}
    onAutoStart={vi.fn()} onReview={review} />);
  await waitFor(() => expect(review).toHaveBeenCalledWith("quiet"));
  expect([...new Int16Array(await retryWav(), 44, 2)]).toEqual([-7252, 560]);
  expect(pcm[0]).toBe(-1036);
});

it.each([0, 15999])("keeps a tap at sample %i out of the review copy only", index => {
  const pcm = new Int16Array(16000).fill(42);
  pcm[index] = -32768;
  const saved = pcm.slice();
  const body = quietReviewSamples(pcm);
  expect(body).toEqual(new Int16Array(15680).fill(42));
  expect(pcm).toEqual(saved);
  pcm[8000] = 3000;
  expect(quietReviewSamples(pcm)).toBeUndefined();
});

it("does not trim two edges, short taps, or an already eligible recording", () => {
  const pcm = new Int16Array(16000).fill(42);
  expect(quietReviewSamples(pcm)).toBe(pcm);
  pcm[0] = pcm[15999] = 5000;
  expect(quietReviewSamples(pcm)).toBeUndefined();
  expect(quietReviewSamples(pcm.subarray(0, 8000))).toBeUndefined();
  expect(quietReviewSamples(new Int16Array(16000).fill(5000, 0, 50))).toBeUndefined();
});

it.each([635, 15360])("removes one off-grid button tap at %i while preserving both ends", start => {
  const pcm = new Int16Array(16007).fill(40);
  pcm[0] = 60;
  pcm[16006] = 80;
  pcm.fill(9000, start, start + 40);
  const review = quietReviewSamples(pcm);
  expect(review?.length).toBe(pcm.length - 320);
  expect(review?.[0]).toBe(60);
  expect(review?.[pcm.length - 321]).toBe(80);
  expect(review?.includes(9000)).toBe(false);
  expect(pcm[start]).toBe(9000);
});

it("leaves longer bursts and mid-utterance peaks out of local recovery", () => {
  const pcm = new Int16Array(16000).fill(80);
  pcm[1600] = 5000;
  expect(quietReviewSamples(pcm)).toBeUndefined();
  pcm[1600] = 80;
  pcm.fill(5000, 20, 341);
  expect(quietReviewSamples(pcm)).toBeUndefined();
});

it("recovers quiet, varying speech between press and release taps without changing the take", () => {
  const pcm = new Int16Array(24007);
  for (let i = 2400; i < 20000; i++) {
    pcm[i] = Math.round((i < 9000 ? 120 : 24) * Math.sin(i * 0.15));
  }
  pcm.fill(9000, 635, 675);
  pcm.fill(-12000, pcm.length - 675, pcm.length - 635);
  const original = pcm.slice();
  const retry = quietReviewSamples(pcm);
  expect(retry?.length).toBe(pcm.length - 640);
  expect(retry?.subarray(2080, 19680)).toEqual(pcm.subarray(2400, 20000));
  expect(pcm).toEqual(original);

  pcm[12000] = 300;
  expect(quietReviewSamples(pcm)).toBeUndefined();
  pcm[12000] = 0;
  pcm.fill(10000, 1000, 1100);
  expect(quietReviewSamples(pcm)).toBeUndefined();
});

it("cancels model selection when the recording is removed before upload", async () => {
  let finish!: () => void;
  resolve.mockReturnValueOnce(new Promise(done => { finish = () => done({ ok: true, data: { model } }); }));
  const view = render(<QuietRetry pcm={Int16Array.of(32)} onReview={vi.fn()} />);
  fireEvent.click(screen.getByTestId("quiet-retry"));
  const signal = resolve.mock.calls[0]?.[1];
  expect(signal.aborted).toBe(false);
  view.unmount();
  expect(signal.aborted).toBe(true);
  await act(async () => finish());
  expect(transcribe).not.toHaveBeenCalled();
});
