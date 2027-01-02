import { prepareQuietRetry } from "@vrooli/audio-capture-browser";
import { strings } from "../../consts/strings";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { CapturedClip, ReviewHandler } from "../dictation-studio/components/DictationRecorder";
import { extractPcm16FromWav } from "../dictation-studio/audioWav";
import { StudioJobPage } from "./StudioJobPage";
import { DICTATE_NOTES_KEY } from "./studioState";
import { projectKey, SETTINGS_KEY } from "./useWritingSettings";
import { SNIPPETS_KEY } from "./useSnippets";
import { DICTIONARY_KEY } from "../dictation-studio/useDictationDictionary";
import * as store from "./studioFileStore";

let begin: (wake: boolean) => void;
let deliver: (text: string) => void;
let reviewSpeech: ReviewHandler;
let vocabulary: () => string | undefined;
let decoderLanguage: string;
let capture: (clip: CapturedClip) => void;
vi.mock("../dictation-studio/components/DictationRecorder", () => ({
  DictionaryRecorder: ({ language, onCaptured, onTurnStart, onTranscript, onReview, dictionary }: {
    language: string; onCaptured: typeof capture; onTurnStart: typeof begin; onTranscript: typeof deliver; onReview: typeof reviewSpeech;
    dictionary: { prompt: typeof vocabulary };
  }) => {
    decoderLanguage = language;
    begin = onTurnStart;
    deliver = onTranscript;
    reviewSpeech = onReview;
    vocabulary = dictionary.prompt;
    capture = onCaptured;
    return null;
  },
}));

const revoke = vi.fn();
const files: File[] = [];
beforeEach(async () => {
  await store.clearStudioFiles();
  files.length = 0;
  revoke.mockClear();
  vi.stubGlobal("URL", class extends URL {
    static createObjectURL(file: File) { return `blob:${files.push(file)}`; }
    static revokeObjectURL = revoke;
  });
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

function mount() {
  return render(<Routes><Route path="/:job" element={<StudioJobPage />} /></Routes>, { initialEntries: ["/dictate"] });
}

const record = async (sample: number, manualNoSpeech = false) => {
  const pcm = new Int16Array(160).fill(sample);
  await act(() => { capture({ audio: new Uint8Array(pcm.buffer), sampleRateHz: 16000, durationMs: 10, transcript: "", manualNoSpeech, quietRetry: prepareQuietRetry(pcm) }); return Promise.resolve(); });
};
const warning = strings.studio.dictate.temporaryAudio;

it("opens shared speaker settings without navigating away from the draft", () => {
  mount();
  const link = screen.getByRole("link", { name: strings.speakerAdmin.pageTitle });
  expect(link).toHaveAttribute("href", "/admin/speaker-verification");
  expect(link).toHaveAttribute("target", "_blank");
});

it("offers the actual WAV after a failed save and through navigation in this tab", async () => {
  const page = mount();
  await record(811);
  expect(await screen.findByText(warning)).toBeInTheDocument();
  const link = screen.getByRole("link", { name: strings.studio.dictate.downloadAudio });
  expect(link).toHaveAttribute("download", "dictation.wav");
  expect(link).toHaveAttribute("href", "blob:1");
  expect(document.querySelector("audio")).toHaveAttribute("src", "blob:1");
  const bytes = await new Promise<ArrayBuffer>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(reader.result as ArrayBuffer);
    reader.onerror = reject;
    reader.readAsArrayBuffer(files[0]!);
  });
  const { pcm, sampleRateHz } = extractPcm16FromWav(bytes);
  expect(sampleRateHz).toBe(16000);
  expect(new Int16Array(pcm.buffer, pcm.byteOffset, pcm.byteLength / 2)).toEqual(new Int16Array(160).fill(811));
  page.unmount();
  expect(revoke).toHaveBeenCalledWith("blob:1");
  const restored = mount();
  expect(await screen.findByText(warning)).toBeInTheDocument();
  expect(screen.getByRole("link", { name: strings.studio.dictate.downloadPrevious })).toHaveAttribute("href", "blob:2");
  expect(files[1]).toBe(files[0]);
  restored.unmount();
});

it("ignores a late failed save for a replaced take", async () => {
  let finish!: (saved: boolean) => void;
  vi.spyOn(store, "recordingSaved").mockReturnValueOnce(new Promise(resolve => { finish = resolve; })).mockResolvedValue(true);
  const page = mount();
  await record(1234);
  await record(5678);
  await act(() => { finish(false); return Promise.resolve(); });
  expect(screen.queryByText(warning)).toBeNull();
  expect(revoke).toHaveBeenCalledWith("blob:1");
  expect(document.querySelector("audio")).toHaveAttribute("src", "blob:2");
  page.unmount();
});

it("holds a possible cancellation across reload and preserves the original selection", () => {
  const page = mount();
  const notes = screen.getByTestId<HTMLTextAreaElement>("dictate-notes");
  fireEvent.change(notes, { target: { value: "Do not send." } });
  fireEvent.focus(notes);
  notes.setSelectionRange(0, notes.value.length);
  act(() => begin(false));
  act(() => deliver("Um, send the invoice. Scratch that!"));
  expect(notes).toHaveValue("Do not send.");
  expect(screen.getByText(strings.studio.dictate.cancellationReview)).toBeInTheDocument();
  page.unmount();
  mount();
  expect(screen.getByTestId("dictate-notes")).toHaveValue("Do not send.");
  const review = within(screen.getByTestId("dictate-pending"));
  expect(review.getByRole("textbox")).toHaveValue("Um, send the invoice. Scratch that!");
  fireEvent.click(review.getByText(strings.studio.dictate.discard));
  expect(screen.getByTestId("dictate-notes")).toHaveValue("Do not send.");
});

it("captures literal mode once, with no vocabulary or automatic edits", () => {
  localStorage.setItem(DICTIONARY_KEY, JSON.stringify({ enabled: true, value: "REST API" }));
  mount();
  fireEvent.click(screen.getByText(strings.studio.dictate.autoFormat));
  const mode = screen.getByLabelText(strings.studio.dictate.nextTurn);
  expect(vocabulary()).toBe("REST API.");
  fireEvent.change(mode, { target: { value: "literal" } });
  expect(vocabulary()).toBeUndefined();
  act(() => begin(false));
  expect(mode).toHaveValue("plain");
  expect(vocabulary()).toBe("REST API.");
  const text = "Um, use the rest API. Scratch that.";
  act(() => deliver(text));
  const field = screen.getByTestId("dictate-notes");
  expect(field).toHaveValue(text);
  expect(screen.queryByTestId("dictate-pending")).toBeNull();
  fireEvent.click(screen.getByText(strings.studio.dictate.undo));
  expect(field).toHaveValue("");
  act(() => begin(false));
  act(() => deliver(text));
  expect(field).toHaveValue("");
  expect(screen.getByTestId("dictate-pending")).toBeInTheDocument();
});

it.each(["folder", "file", "keepOriginal"] as const)("requires %s for a fused file request even with automatic formatting", action => {
  localStorage.setItem(DICTIONARY_KEY, JSON.stringify({ enabled: true, value: "source/index.js" }));
  mount();
  const labels = strings.studio.dictate;
  fireEvent.click(screen.getByLabelText(labels.autoFormat));
  const notes = screen.getByTestId<HTMLTextAreaElement>("dictate-notes");
  const original = "Check this. Replace me. Next.";
  fireEvent.change(notes, { target: { value: original } });
  notes.focus();
  notes.setSelectionRange(12, 23);
  act(() => { begin(false); deliver("open-source-index.js."); });
  expect(notes).toHaveValue(original);
  const proposal = within(screen.getByTestId("dictate-proposal"));
  const choices = { folder: "Open source/index.js.", file: "Open source-index.js.", keepOriginal: labels.keepOriginal };
  expect(screen.getByTestId("dictate-proposal").querySelector("del")).toHaveTextContent("open-source-index.js.");
  expect(proposal.queryByText(labels.applyEdit)).toBeNull();
  for (const name of Object.values(choices)) expect(proposal.getByRole("button", { name })).toBeEnabled();
  fireEvent.click(proposal.getByRole("button", { name: choices[action] }));
  const inserted = action === "keepOriginal" ? "open-source-index.js." : choices[action];
  expect(notes).toHaveValue("Check this. " + inserted + " Next.");
  if (action !== "keepOriginal") {
    fireEvent.click(screen.getByText(labels.restoreWords));
    expect(notes).toHaveValue("Check this. open-source-index.js. Next.");
  }
  fireEvent.click(screen.getByText(labels.undo));
  expect(notes).toHaveValue(original);
  expect([notes.selectionStart, notes.selectionEnd]).toEqual([12, 23]);
});

it.each(["literal", "untidy", "wake"])("leaves a joined request verbatim in %s mode", mode => {
  localStorage.setItem(DICTIONARY_KEY, JSON.stringify({ enabled: true, value: "src/pan.ts" }));
  mount();
  const labels = strings.studio.dictate;
  if (mode === "literal") fireEvent.change(screen.getByLabelText(labels.nextTurn), { target: { value: mode } });
  if (mode === "untidy") fireEvent.click(screen.getByLabelText(labels.keepTidy));
  act(() => { begin(mode === "wake"); deliver("OpenSRC slash pan dot ts."); });
  expect(screen.queryByTestId("dictate-proposal")).toBeNull();
  expect(screen.getByTestId("dictate-notes")).toHaveValue("OpenSRC slash pan dot ts.");
});

it("offers both similar paths without inserting the decoder's guess", () => {
  localStorage.setItem(DICTIONARY_KEY, JSON.stringify({ enabled: true, value: "data/load_cash.py\ndata/load_cache.py\ndata/save_cash.py" }));
  mount();
  fireEvent.click(screen.getByText(strings.studio.dictate.autoFormat));
  act(() => begin(false));
  act(() => deliver("Read data slash load underscore cash.py."));
  const notes = screen.getByTestId("dictate-notes");
  expect(notes).toHaveValue("");
  const options = within(screen.getByTestId("dictate-proposal"));
  expect(options.getByRole("button", { name: "Read data/load_cash.py." })).toBeEnabled();
  expect(options.queryByRole("button", { name: "Read data/save_cash.py." })).toBeNull();
  fireEvent.click(options.getByRole("button", { name: "Read data/load_cache.py." }));
  expect(notes).toHaveValue("Read data/load_cache.py.");
  fireEvent.click(screen.getByText(strings.studio.dictate.undo));
  expect(notes).toHaveValue("");
});

it("prompts for spoken alternatives only when plain dictation can offer a choice", () => {
  const paths = "docs/note.md\ndocs/notes.md";
  localStorage.setItem(DICTIONARY_KEY, JSON.stringify({ enabled: true, value: paths }));
  mount();
  const mode = screen.getByLabelText(strings.studio.dictate.nextTurn);
  expect(vocabulary()).toBe("docs slash note dot md, docs slash notes dot md.");
  fireEvent.click(screen.getByText(strings.studio.dictate.keepTidy));
  expect(vocabulary()).toBe("docs/note.md, docs/notes.md.");
  fireEvent.click(screen.getByText(strings.studio.dictate.keepTidy));
  fireEvent.change(mode, { target: { value: "command" } });
  expect(vocabulary()).toBe("docs/note.md, docs/notes.md.");
  fireEvent.change(mode, { target: { value: "literal" } });
  expect(vocabulary()).toBeUndefined();
  fireEvent.change(mode, { target: { value: "plain" } });
  act(() => begin(false));
  act(() => deliver("Open docs slash note dot md."));
  const proposal = within(screen.getByTestId("dictate-proposal"));
  fireEvent.click(proposal.getByRole("button", { name: "Open docs/notes.md." }));
  expect(screen.getByTestId("dictate-notes")).toHaveValue("Open docs/notes.md.");
});

it("removes a temporary take after confirmation without clearing the draft", async () => {
  const page = mount();
  await record(123);
  const notes = screen.getByTestId("dictate-notes");
  fireEvent.change(notes, { target: { value: "Keep these words." } });
  fireEvent.click(screen.getByText(strings.studio.dictate.removeAudio));
  fireEvent.click(screen.getByText(strings.studio.dictate.keepAudio));
  expect(document.querySelector("audio")).toBeInTheDocument();
  fireEvent.click(screen.getByText(strings.studio.dictate.removeAudio));
  fireEvent.click(screen.getByText(strings.studio.dictate.confirmRemoveAudio));
  expect(await screen.findByText(strings.studio.dictate.removedTemporary)).toBeInTheDocument();
  expect(notes).toHaveValue("Keep these words.");
  expect(revoke).toHaveBeenCalledWith("blob:1");
  expect(document.querySelector("audio")).toBeNull();
  page.unmount();
  const next = mount();
  await act(async () => {});
  expect(document.querySelector("audio")).toBeNull();
  expect(screen.getByTestId("dictate-notes")).toHaveValue("Keep these words.");
  next.unmount();
});

it("does not carry a removal confirmation over to the next take", async () => {
  const page = mount();
  await record(10);
  fireEvent.click(screen.getByText(strings.studio.dictate.removeAudio));
  await record(20);
  expect(screen.queryByText(strings.studio.dictate.confirmRemoveAudio)).toBeNull();
  expect(document.querySelector("audio")).toHaveAttribute("src", "blob:2");
  page.unmount();
});

it("keeps a replacement when an earlier deletion finishes", async () => {
  let finish!: (status: "removed") => void;
  vi.spyOn(store, "removeDictationAudio").mockReturnValueOnce(new Promise(resolve => { finish = resolve; }));
  const page = mount();
  await record(11);
  fireEvent.click(screen.getByText(strings.studio.dictate.removeAudio));
  fireEvent.click(screen.getByText(strings.studio.dictate.confirmRemoveAudio));
  await record(22);
  await act(() => { finish("removed"); return Promise.resolve(); });
  expect(document.querySelector("audio")).toHaveAttribute("src", "blob:2");
  expect(screen.getByText(strings.studio.dictate.removeAudio)).toBeEnabled();
  page.unmount();
});

it("does not resurrect a delayed restore after removing a newer take", async () => {
  let finish!: (take: store.StudioRecording) => void;
  vi.spyOn(store, "getStudioRecording").mockReturnValueOnce(new Promise(resolve => { finish = resolve; }));
  const page = mount();
  await record(11);
  fireEvent.click(screen.getByText(strings.studio.dictate.removeAudio));
  fireEvent.click(screen.getByText(strings.studio.dictate.confirmRemoveAudio));
  await screen.findByText(strings.studio.dictate.removedTemporary);
  await act(() => { finish({ file: new File(["old"], "dictation.wav") }); return Promise.resolve(); });
  expect(document.querySelector("audio")).toBeNull();
  page.unmount();
});

it("uses saved spelling in the prompt and offers a reversible letter-run correction", () => {
  localStorage.setItem(DICTIONARY_KEY, JSON.stringify({ enabled: true, value: "gRPC" }));
  mount();
  expect(vocabulary()).toBe("gRPC.");
  fireEvent.click(screen.getByText(strings.studio.dictate.autoFormat));
  const notes = screen.getByTestId("dictate-notes");
  act(() => begin(false));
  act(() => deliver("Enable G R P C."));
  expect(notes).toHaveValue("");
  fireEvent.click(screen.getByText(strings.studio.dictate.applyEdit));
  expect(notes).toHaveValue("Enable gRPC.");
});

it("reviews only confirmed session examples and forgets them on leaving the workspace", () => {
  const page = mount();
  const enabled = () => screen.getByLabelText(strings.studio.dictate.sessionSpelling);
  expect(enabled()).not.toBeChecked();
  fireEvent.click(enabled());
  const notes = screen.getByTestId("dictate-notes");
  const dictate = () => act(() => { begin(false); deliver("Install NOVA."); });
  for (let i = 0; i < 2; i++) {
    dictate();
    expect(notes).toHaveValue("Install NOVA.");
    fireEvent.change(notes, { target: { value: "Install Nova." } });
    fireEvent.click(screen.getByText(strings.studio.dictate.rememberSpelling));
    fireEvent.change(notes, { target: { value: "" } });
  }
  expect(vocabulary()).toBeUndefined();
  dictate();
  expect(screen.getByTestId("dictate-proposal")).toHaveTextContent("Install Nova.");
  fireEvent.click(screen.getByText(strings.studio.dictate.applyEdit));
  expect(notes).toHaveValue("Install Nova.");
  fireEvent.change(notes, { target: { value: "" } });
  page.unmount();
  mount();
  expect(enabled()).not.toBeChecked();
  fireEvent.click(enabled());
  dictate();
  expect(screen.getByTestId("dictate-notes")).toHaveValue("Install NOVA.");
});

vi.mock("./QuietRetry", () => ({
  QuietRetry: ({ onReview }: { onReview: (text: string) => void }) => (
    <button onClick={() => onReview("Quiet recording.")}>Retry</button>
  ),
}));

it.each(["reload", "record", "undo", "append", "clear"])("keeps the amplification warning with pending words through %s", async action => {
  const page = mount();
  await record(32, true);
  fireEvent.click(screen.getByRole("button", { name: "Retry" }));
  const pending = () => within(screen.getByTestId("dictate-pending"));
  const caution = strings.studio.dictate.quietWarning;
  expect(pending().getByText(caution)).toBeVisible();
  fireEvent.change(pending().getByRole("textbox"), { target: { value: "Edited recording." } });
  if (action === "clear") {
    fireEvent.change(pending().getByRole("textbox"), { target: { value: "" } });
    page.unmount();
    mount();
    await screen.findByText(warning);
  } else if (action === "append") {
    act(() => deliver("Another recording."));
    expect(pending().getByRole("textbox")).toHaveValue("Edited recording. Another recording.");
    expect(pending().getByText(caution)).toBeVisible();
    return;
  } else if (action === "reload") {
    page.unmount();
    mount();
    await screen.findByText(warning);
  } else if (action === "record") {
    act(() => begin(false));
    await record(1234);
    act(() => deliver(""));
  } else {
    fireEvent.click(pending().getByRole("button", { name: strings.studio.dictate.insert }));
    expect(screen.queryByTestId("dictate-pending")).toBeNull();
    act(() => begin(false));
    fireEvent.click(screen.getByRole("button", { name: strings.studio.dictate.undo }));
  }
  if (action !== "clear") {
    expect(pending().getByRole("textbox")).toHaveValue("Edited recording.");
    expect(pending().getByText(caution)).toBeVisible();
    fireEvent.click(pending().getByRole("button", { name: strings.studio.dictate.discard }));
  }
  act(() => deliver("Ordinary recording."));
  expect(pending().queryByText(caution)).toBeNull();
});

it("keeps the speaker review reason across reload, and clears a misleading reason after mixed undo", () => {
  const page = mount();
  const pending = () => within(screen.getByTestId("dictate-pending"));
  const labels = strings.dictationStudio;
  act(() => reviewSpeech("First.", { unverified: true, speakerCause: "separation_unavailable" }));
  expect(pending().getByText(labels.reviewSeparationUnavailable)).toBeVisible();
  expect(pending().queryByText(labels.unverifiedSpeech)).toBeNull();
  page.unmount();
  mount();
  expect(pending().getByText(labels.reviewSeparationUnavailable)).toBeVisible();
  fireEvent.click(pending().getByRole("button", { name: strings.studio.dictate.insert }));
  act(() => reviewSpeech("Later.", { unverified: true, speakerCause: "insufficient_speech" }));
  expect(pending().getByText(labels.reviewShortSpeech)).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: strings.studio.dictate.undo }));
  expect(pending().getByText(labels.unverifiedSpeech)).toBeVisible();
  expect(pending().queryByText(labels.reviewSeparationUnavailable)).toBeNull();
  expect(pending().getByRole("textbox")).toHaveValue("First.\nLater.");
});

it("a later precise reason cannot overwrite a previous unknown warning", () => {
  mount();
  act(() => reviewSpeech("First.", { unverified: true }));
  act(() => reviewSpeech("Later.", { unverified: true, speakerCause: "separation_unavailable" }));
  const pending = within(screen.getByTestId("dictate-pending"));
  expect(pending.getByText(strings.dictationStudio.unverifiedSpeech)).toBeVisible();
  expect(pending.queryByText(strings.dictationStudio.reviewSeparationUnavailable)).toBeNull();
});

it("keeps both speaker and amplification warnings on a combined review across reload and undo", async () => {
  const page = mount();
  await record(32, true);
  fireEvent.click(screen.getByRole("button", { name: "Retry" }));
  const pending = () => within(screen.getByTestId("dictate-pending"));
  const speaker = strings.dictationStudio.unverifiedSpeech;
  expect(pending().queryByText(speaker)).toBeNull();
  expect(pending().queryByText(strings.dictationStudio.speakerRejected)).toBeNull();
  act(() => reviewSpeech("Check the speaker.", { unverified: true, excluded: true }));
  expect(pending().getByText(speaker)).toBeVisible();
  expect(pending().getByText(strings.dictationStudio.speakerRejected)).toBeVisible();
  page.unmount();
  mount();
  await screen.findByText(warning);
  expect(pending().getByText(speaker)).toBeVisible();
  expect(pending().getByText(strings.dictationStudio.speakerRejected)).toBeVisible();
  expect(pending().getByText(strings.studio.dictate.quietWarning)).toBeVisible();
  fireEvent.click(pending().getByRole("button", { name: strings.studio.dictate.insert }));
  act(() => reviewSpeech("Later."));
  expect(pending().queryByText(speaker)).toBeNull();
  expect(pending().queryByText(strings.dictationStudio.speakerRejected)).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: strings.studio.dictate.undo }));
  expect(pending().getByRole("textbox")).toHaveValue("Quiet recording. Check the speaker.\nLater.");
  expect(pending().getByText(speaker)).toBeVisible();
  expect(pending().getByText(strings.dictationStudio.speakerRejected)).toBeVisible();
  expect(pending().getByText(strings.studio.dictate.quietWarning)).toBeVisible();
  fireEvent.click(pending().getByRole("button", { name: strings.studio.dictate.discard }));
  act(() => reviewSpeech("New."));
  expect(pending().queryByText(speaker)).toBeNull();
  expect(pending().queryByText(strings.dictationStudio.speakerRejected)).toBeNull();
});

it.each([
  ["Enable G R P C.", "Enable gRPC."],
  ["Please reschedule the meeting for nine thirty.", "Please reschedule the meeting for 9:30."],
  ["We need forty copies. Make that fourteen copies.", "We need fourteen copies."],
])("previews and reverses a review edit without changing Notes for %s", (spoken, corrected) => {
  localStorage.setItem(DICTIONARY_KEY, JSON.stringify({ enabled: true, value: "gRPC" }));
  mount();
  const notes = screen.getByTestId("dictate-notes");
  fireEvent.change(notes, { target: { value: "Before OLD after" } });
  fireEvent.select(notes, { target: { selectionStart: 7, selectionEnd: 10 } });
  act(() => reviewSpeech(spoken, { unverified: true }));
  const review = within(screen.getByTestId("dictate-pending"));
  const replace = () => fireEvent.click(review.getByText(strings.studio.dictate.replaceText));
  expect(review.getByRole("textbox")).toHaveValue(spoken);
  replace();
  expect(review.getByRole("textbox")).toHaveValue(corrected);
  expect(review.getByText(strings.dictationStudio.unverifiedSpeech)).toBeVisible();
  expect(notes).toHaveValue("Before OLD after");
  fireEvent.click(review.getByText(strings.studio.dictate.undoFormat));
  expect(review.getByRole("textbox")).toHaveValue(spoken);
  replace();
  fireEvent.change(review.getByRole("textbox"), { target: { value: "Manual correction." } });
  expect(review.queryByText(strings.studio.dictate.undoFormat)).toBeNull();
  expect(notes).toHaveValue("Before OLD after");
});

it("learns only the inserted phrase inside Notes and offers it during review until disabled", () => {
  mount();
  const toggle = screen.getByLabelText(strings.studio.dictate.sessionSpelling);
  fireEvent.click(toggle);
  const notes = screen.getByTestId("dictate-notes");
  const remember = strings.studio.dictate.rememberSpelling;
  const change = (value: string) => fireEvent.change(notes, { target: { value } });
  for (let i = 0; i < 2; i++) {
    change("Before OLD After");
    fireEvent.focus(notes);
    fireEvent.select(notes, { target: { selectionStart: 7, selectionEnd: 10 } });
    act(() => { begin(false); deliver("Install NOVA."); });
    expect(notes).toHaveValue("Before Install NOVA. After");
    change("Earlier Install Nova. After");
    expect(screen.queryByText(remember)).toBeNull();
    change("Before Install Nova. Later");
    expect(screen.queryByText(remember)).toBeNull();
    change("Before Install Nova. After");
    fireEvent.click(screen.getByText(remember));
    expect(screen.queryByText(remember)).toBeNull();
  }
  expect(vocabulary()).toBeUndefined();
  act(() => reviewSpeech("Install NOVA.", { unverified: true }));
  const pending = within(screen.getByTestId("dictate-pending"));
  const replace = strings.studio.dictate.replaceText;
  fireEvent.click(pending.getByText(replace));
  expect(pending.getByRole("textbox")).toHaveValue("Install Nova.");
  expect(pending.getByText(strings.dictationStudio.unverifiedSpeech)).toBeVisible();
  fireEvent.click(pending.getByText(strings.studio.dictate.undoFormat));
  expect(pending.getByRole("textbox")).toHaveValue("Install NOVA.");
  fireEvent.click(toggle);
  expect(pending.queryByText(replace)).toBeNull();
  expect(notes).toHaveValue("Before Install Nova. After");
});

it("saves just the confirmed pair, keeps the recording pending and reviews it on another visit", () => {
  localStorage.setItem(DICTIONARY_KEY, JSON.stringify({ enabled: true, value: "Vrooli" }));
  const page = mount();
  fireEvent.click(screen.getByLabelText(strings.studio.dictate.sessionSpelling));
  const notes = screen.getByTestId("dictate-notes");
  const dictate = () => act(() => { begin(false); deliver("Install NOVA."); });
  for (let i = 0; i < 2; i++) {
    dictate();
    fireEvent.change(notes, { target: { value: "Install Nova." } });
    fireEvent.click(screen.getByText(strings.studio.dictate.rememberSpelling));
    fireEvent.change(notes, { target: { value: "" } });
  }
  dictate();
  expect(JSON.parse(localStorage.getItem(DICTIONARY_KEY)!)).toEqual({ enabled: true, value: "Vrooli" });
  vi.spyOn(Storage.prototype, "setItem").mockImplementationOnce(() => { throw new Error("quota"); });
  fireEvent.click(screen.getByText(strings.studio.dictate.saveSpelling));
  expect(screen.getByText(strings.dictationStudio.dictionaryStorage)).toBeInTheDocument();
  expect(screen.getByTestId("dictate-proposal")).toHaveTextContent("Install Nova.");
  expect(notes).toHaveValue("");
  expect(JSON.parse(localStorage.getItem(DICTIONARY_KEY)!)).toEqual({ enabled: true, value: "Vrooli" });
  fireEvent.click(screen.getByText(strings.studio.dictate.saveSpelling));
  expect(JSON.parse(localStorage.getItem(DICTIONARY_KEY)!)).toEqual({
    enabled: true, value: "Vrooli\nInstall NOVA → Install Nova",
  });
  expect(notes).toHaveValue("");
  expect(screen.getByTestId("dictate-proposal")).toHaveTextContent("Install Nova.");
  fireEvent.click(screen.getByText(strings.studio.dictate.keepOriginal));
  expect(notes).toHaveValue("Install NOVA.");
  page.unmount();
  mount();
  expect(screen.getByLabelText(strings.studio.dictate.sessionSpelling)).not.toBeChecked();
  expect(vocabulary()).toBe("Vrooli.");
  fireEvent.click(screen.getByLabelText(strings.studio.dictate.autoFormat));
  dictate();
  expect(screen.getByTestId("dictate-proposal")).toHaveTextContent("Install Nova.");
  expect(screen.queryByText(strings.studio.dictate.saveSpelling)).toBeNull();
});

it("saves only an explicitly corrected name from formatted mail and reviews it on a later recording", () => {
  const page = mount();
  const notes = screen.getByTestId("dictate-notes");
  const change = (value: string) => fireEvent.change(notes, { target: { value } });
  const save = strings.studio.dictate.saveSpelling;
  fireEvent.click(screen.getByLabelText(strings.studio.dictate.sessionSpelling));
  fireEvent.change(screen.getByLabelText(strings.studio.dictate.nextTurn), { target: { value: "email" } });
  act(() => { begin(false); deliver("Hello Joe. New paragraph. Can we talk today? New paragraph. Thank you, Morgan."); });
  const mail = "Hello Jo,\n\nCan we talk today?\n\nThank you,\nMorgan";
  expect(notes).toHaveValue(mail.replace("Jo,", "Joe,"));
  change(mail.replace("today", "tomorrow"));
  expect(screen.queryByText(save)).toBeNull();
  change(mail);
  expect(screen.getByText(save).parentElement).toHaveTextContent("Joe → Jo");
  expect(localStorage.getItem(DICTIONARY_KEY)).toBeNull();
  vi.spyOn(Storage.prototype, "setItem").mockImplementationOnce(() => { throw new Error("quota"); });
  fireEvent.click(screen.getByText(save));
  expect(screen.getByText(strings.dictationStudio.dictionaryStorage)).toBeInTheDocument();
  expect(localStorage.getItem(DICTIONARY_KEY)).toBeNull();
  expect(notes).toHaveValue(mail);
  fireEvent.click(screen.getByText(save));
  expect(JSON.parse(localStorage.getItem(DICTIONARY_KEY)!)).toEqual({ enabled: true, value: "Joe → Jo" });
  expect(notes).toHaveValue(mail);
  expect(screen.queryByText(save)).toBeNull();
  change("");
  page.unmount();
  mount();
  expect(vocabulary()).toBeUndefined();
  act(() => { begin(false); deliver("Call Joe tomorrow."); });
  expect(screen.getByTestId("dictate-proposal")).toHaveTextContent("Call Jo tomorrow.");
  expect(screen.getByTestId("dictate-notes")).toHaveValue("");
  fireEvent.click(screen.getByText(strings.studio.dictate.keepOriginal));
  expect(screen.getByTestId("dictate-notes")).toHaveValue("Call Joe tomorrow.");
});

it.each([
  ["Ask Joe and Joe.", "Ask Jo and Joe.", ""],
  ["Ask Joe.", "Ask Jo.", "Joe -> Joseph"],
  ["Ask Joe.", "Ask Jo.", "Joe -> Jo"],
  ["Ask Joe.", "Ask Jo tomorrow.", ""],
  ["Ask Joe.", "Ask jo.", ""],
  ["Ask Joe.", "Ask #42.", ""],
])("declines ambiguous or existing name corrections for %s to %s with %s", (source, corrected, value) => {
  if (value) localStorage.setItem(DICTIONARY_KEY, JSON.stringify({ enabled: true, value }));
  mount();
  fireEvent.click(screen.getByLabelText(strings.studio.dictate.sessionSpelling));
  fireEvent.change(screen.getByLabelText(strings.studio.dictate.nextTurn), { target: { value: "layout" } });
  act(() => { begin(false); deliver(source); });
  fireEvent.change(screen.getByTestId("dictate-notes"), { target: { value: corrected } });
  expect(screen.queryByText(strings.studio.dictate.saveSpelling)).toBeNull();
});

it("drops a name correction when session spelling is disabled", () => {
  mount();
  const toggle = screen.getByLabelText(strings.studio.dictate.sessionSpelling);
  fireEvent.click(toggle);
  act(() => { begin(false); deliver("Call Sara after lunch."); });
  fireEvent.change(screen.getByTestId("dictate-notes"), { target: { value: "Call Sarah after lunch." } });
  expect(screen.getByText(strings.studio.dictate.saveSpelling).parentElement).toHaveTextContent("Sara → Sarah");
  fireEvent.click(toggle);
  fireEvent.click(toggle);
  expect(screen.queryByText(strings.studio.dictate.saveSpelling)).toBeNull();
  expect(localStorage.getItem(DICTIONARY_KEY)).toBeNull();
});

it("keeps technical pronunciations local and requires approval for each change", () => {
  localStorage.setItem(DICTIONARY_KEY, JSON.stringify({
    enabled: true, value: "C plus plus → C++\nnode jay ess → Node.js",
  }));
  mount();
  expect(vocabulary()).toBeUndefined();
  fireEvent.click(screen.getByLabelText(strings.studio.dictate.autoFormat));
  const notes = screen.getByTestId("dictate-notes");
  act(() => { begin(false); deliver("Do not replace C plus plus with node jay ess."); });
  expect(notes).toHaveValue("");
  expect(screen.getByTestId("dictate-proposal")).toHaveTextContent("Do not replace C++ with node jay ess.");
  fireEvent.click(screen.getByText(strings.studio.dictate.applyEdit));
  expect(notes).toHaveValue("Do not replace C++ with node jay ess.");
  fireEvent.click(screen.getByText(strings.studio.dictate.replaceText));
  expect(notes).toHaveValue("Do not replace C++ with Node.js.");
  fireEvent.click(screen.getByText(strings.studio.dictate.undoFormat));
  expect(notes).toHaveValue("Do not replace C++ with node jay ess.");
});

it("reviews each missing double letter in a technical list even with automatic layout enabled", () => {
  localStorage.setItem(DICTIONARY_KEY, JSON.stringify({
    enabled: true, value: "Ollama\nNumPy\nPyTorch\nffmpeg",
  }));
  mount();
  fireEvent.click(screen.getByLabelText(strings.studio.dictate.autoFormat));
  const notes = screen.getByTestId("dictate-notes");
  const spoken = "Olama, NumPy, PyTorch, and fmpeg all appear in the runbook.";
  act(() => { begin(false); deliver(spoken); });
  expect(notes).toHaveValue("");
  expect(screen.getByTestId("dictate-proposal")).toHaveTextContent("Ollama, NumPy, PyTorch, and fmpeg");
  fireEvent.click(screen.getByText(strings.studio.dictate.applyEdit));
  expect(notes).toHaveValue(spoken.replace("Olama", "Ollama"));
  fireEvent.click(screen.getByText(strings.studio.dictate.replaceText));
  expect(notes).toHaveValue("Ollama, NumPy, PyTorch, and ffmpeg all appear in the runbook.");
  fireEvent.click(screen.getByText(strings.studio.dictate.undoFormat));
  expect(notes).toHaveValue(spoken.replace("Olama", "Ollama"));
  fireEvent.click(screen.getByText(strings.studio.dictate.undo));
  expect(notes).toHaveValue("");
});

it.each([
  ["layout", "Numbered list. First, check the API. Second, test iOS!", "1. Check the API.\n2. Test iOS!"],
  ["layout", "Keep the draft new paragraph do not send it", "Keep the draft.\n\nDo not send it."],
  ["emailLayout", "Hi Sam new paragraph the total is twelve dollars new paragraph thanks Alex", "Hi Sam,\n\nThe total is $12.\n\nThanks,\nAlex"],
] as const)("formats %s in a recovered recording only on request", async (label, spoken, expected) => {
  mount();
  await record(32, true);
  fireEvent.click(screen.getByRole("button", { name: "Retry" }));
  const review = within(screen.getByTestId("dictate-pending"));
  const text = review.getByRole("textbox");
  fireEvent.change(text, { target: { value: spoken } });
  expect(text).toHaveValue(spoken);
  const apply = () => fireEvent.click(review.getByRole("button", { name: strings.studio.dictate[label] }));
  apply();
  expect(text).toHaveValue(expected);
  expect(review.getByText(strings.studio.dictate.quietWarning)).toBeVisible();
  expect(screen.getByTestId("dictate-notes")).toHaveValue("");
  fireEvent.click(review.getByText(strings.studio.dictate.undoFormat));
  expect(text).toHaveValue(spoken);
  apply();
  fireEvent.click(review.getByText(strings.studio.dictate.insert));
  expect(screen.getByTestId("dictate-notes")).toHaveValue(expected);
});

it("keeps speaker warnings and dictionary edits through review layout and undo", () => {
  localStorage.setItem(DICTIONARY_KEY, JSON.stringify({ enabled: true, value: "GitHub" }));
  mount();
  const spoken = "Open git hub new paragraph do not merge";
  act(() => reviewSpeech(spoken, { unverified: true }));
  const review = within(screen.getByTestId("dictate-pending"));
  fireEvent.click(review.getByText(strings.studio.dictate.replaceText));
  fireEvent.click(review.getByRole("button", { name: strings.studio.dictate.layout }));
  expect(review.getByRole("textbox")).toHaveValue("Open GitHub.\n\nDo not merge.");
  expect(review.getByText(strings.dictationStudio.unverifiedSpeech)).toBeVisible();
  fireEvent.click(review.getByText(strings.studio.dictate.undoFormat));
  expect(review.getByRole("textbox")).toHaveValue(spoken);
  expect(review.getByText(strings.dictationStudio.unverifiedSpeech)).toBeVisible();
});

it("retains revision warnings through reload, correction and undo of reviewed insertion", () => {
  const page = mount();
  const labels = strings.studio.dictate;
  act(() => reviewSpeech("Approve 60.", { changedNumber: true, changedNegation: true }));
  page.unmount();
  mount();
  const review = () => within(screen.getByTestId("dictate-pending"));
  expect(review().getByText(labels.changedNumber)).toBeVisible();
  expect(review().getByText(labels.changedNegation)).toBeVisible();
  expect(screen.getByTestId("dictate-notes")).toHaveValue("");
  fireEvent.change(review().getByRole("textbox"), { target: { value: "Do not approve 16." } });
  fireEvent.click(review().getByText(labels.insert));
  expect(screen.getByTestId("dictate-notes")).toHaveValue("Do not approve 16.");
  expect(screen.queryByTestId("dictate-pending")).toBeNull();
  fireEvent.click(screen.getByText(labels.undo));
  expect(screen.getByTestId("dictate-notes")).toHaveValue("");
  expect(review().getByRole("textbox")).toHaveValue("Do not approve 16.");
  expect(review().getByText(labels.changedNumber)).toBeVisible();
  expect(review().getByText(labels.changedNegation)).toBeVisible();
});

it("shows late speaker warnings instead of approving a correction on the same words", () => {
  mount();
  const pending = "Call me at nine thirty, sorry, ten fifteen.";
  act(() => begin(false));
  act(() => deliver(pending));
  expect(screen.getByText(strings.studio.dictate.applyEdit)).toBeVisible();
  const newValue = JSON.stringify({ notes: "", pending, unverified: true, excluded: true });
  localStorage.setItem(DICTATE_NOTES_KEY, newValue);
  fireEvent(window, new StorageEvent("storage", { key: DICTATE_NOTES_KEY, newValue }));
  const review = within(screen.getByTestId("dictate-pending"));
  expect(review.getByText(strings.dictationStudio.speakerRejected)).toBeVisible();
  expect(review.getByText(strings.dictationStudio.unverifiedSpeech)).toBeVisible();
  expect(review.getByRole("textbox")).toHaveValue(pending);
  expect(screen.queryByText(strings.studio.dictate.applyEdit)).toBeNull();
  expect(screen.getByTestId("dictate-notes")).toHaveValue("");
});

it.each([
  ["git hub", "GitHub"],
  ["open ai", "OpenAI"],
  ["pytorch", "PyTorch"],
  ["i os", "iOS"],
])("saves only the corrected technical name %s and reviews it in a new sentence", (heard, preferred) => {
  const page = mount();
  fireEvent.click(screen.getByLabelText(strings.studio.dictate.sessionSpelling));
  const sentence = (name: string) => "Can you check " + name + " before the team meets tomorrow?";
  act(() => { begin(false); deliver(sentence(heard)); });
  fireEvent.change(screen.getByTestId("dictate-notes"), { target: { value: sentence(preferred) } });
  const pair = heard + " → " + preferred;
  expect(screen.getByText(pair)).toBeVisible();
  expect(localStorage.getItem(DICTIONARY_KEY)).toBeNull();
  fireEvent.click(screen.getByText(strings.studio.dictate.saveSpelling));
  expect(JSON.parse(localStorage.getItem(DICTIONARY_KEY)!)).toEqual({ enabled: true, value: pair });
  page.unmount();
  mount();
  expect(vocabulary()).toBeUndefined();
  fireEvent.click(screen.getByLabelText(strings.studio.dictate.autoFormat));
  act(() => { begin(false); deliver("Please open " + heard + "."); });
  expect(screen.getByTestId("dictate-proposal")).toHaveTextContent("Please open " + preferred + ".");
  expect(screen.getByTestId("dictate-notes")).toHaveValue(sentence(preferred));
});

it.each([
  ["Use git hub.", "Use GitLab."],
  ["Use git hub now.", "Use GitHub later."],
  ["Use git hub and git hub.", "Use GitHub and git hub."],
  ["Use git hub.", "Use GITHUB."],
  ["Spell git hub.", "Spell GitHub."],
])("does not save ambiguous technical corrections from %s to %s", (source, corrected) => {
  mount();
  fireEvent.click(screen.getByLabelText(strings.studio.dictate.sessionSpelling));
  act(() => { begin(false); deliver(source); });
  fireEvent.change(screen.getByTestId("dictate-notes"), { target: { value: corrected } });
  expect(screen.queryByText(strings.studio.dictate.saveSpelling)).toBeNull();
});

it("restores a discarded correction to review with its warnings and leaves Notes untouched", () => {
  const page = mount();
  const labels = strings.studio.dictate;
  act(() => { begin(false); deliver("Existing notes."); });
  act(() => reviewSpeech("Wrong draft.", { unverified: true, excluded: true }));
  const review = () => within(screen.getByTestId("dictate-pending"));
  fireEvent.change(review().getByRole("textbox"), { target: { value: "My correction." } });
  fireEvent.click(review().getByText(labels.discard));
  expect(screen.queryByTestId("dictate-pending")).toBeNull();
  expect(localStorage.getItem(DICTATE_NOTES_KEY)).not.toContain("My correction.");
  fireEvent.click(screen.getByText(labels.undoDiscard));
  expect(review().getByRole("textbox")).toHaveValue("My correction.");
  expect(review().getByText(strings.dictationStudio.unverifiedSpeech)).toBeVisible();
  expect(review().getByText(strings.dictationStudio.speakerRejected)).toBeVisible();
  expect(screen.getByTestId("dictate-notes")).toHaveValue("Existing notes.");
  expect(screen.queryByText(labels.undoDiscard)).toBeNull();
  fireEvent.click(review().getByText(labels.discard));
  page.unmount();
  mount();
  expect(screen.queryByText(labels.undoDiscard)).toBeNull();
  expect(screen.queryByTestId("dictate-pending")).toBeNull();
});

it("expires discard recovery when another take starts or a newer review arrives", () => {
  mount();
  const labels = strings.studio.dictate;
  for (const action of ["start", "review"]) {
    act(() => reviewSpeech("Discard me."));
    fireEvent.click(screen.getByText(labels.discard));
    expect(screen.getByText(labels.undoDiscard)).toBeVisible();
    act(() => action === "start" ? begin(false) : reviewSpeech("New words."));
    expect(screen.queryByText(labels.undoDiscard)).toBeNull();
  }
  expect(within(screen.getByTestId("dictate-pending")).getByRole("textbox")).toHaveValue("New words.");
});

it("requires approval before changing a weekday even with automatic formatting", () => {
  mount();
  fireEvent.click(screen.getByLabelText(strings.studio.dictate.autoFormat));
  const notes = screen.getByTestId("dictate-notes");
  act(() => { begin(false); deliver("Meet me on Tuesday, sorry, Thursday."); });
  expect(notes).toHaveValue("");
  expect(screen.getByTestId("dictate-proposal")).toHaveTextContent("Meet me on Thursday.");
  fireEvent.click(screen.getByText(strings.studio.dictate.applyEdit));
  expect(notes).toHaveValue("Meet me on Thursday.");
  fireEvent.click(screen.getByText(strings.studio.dictate.undo));
  expect(notes).toHaveValue("");
});

const writing = strings.studio.dictate;
const setMode = (value: string) => fireEvent.change(screen.getByLabelText(writing.nextTurn), { target: { value } });
const recordText = (text: string) => act(() => { begin(false); deliver(text); });
function useProject(name: string) {
  fireEvent.change(screen.getByLabelText(writing.project), { target: { value: name } });
  fireEvent.click(screen.getByText(writing.useProject));
}

it("holds spoken punctuation for review, restores the original words and undoes only the insertion", () => {
  mount();
  const field = screen.getByTestId<HTMLTextAreaElement>("dictate-notes");
  fireEvent.change(field, { target: { value: "🌿 before after" } });
  fireEvent.focus(field);
  field.setSelectionRange(10, 10);
  fireEvent.click(screen.getByLabelText(writing.autoFormat));
  setMode("message");
  const spoken = "no comma more tests period";
  recordText(spoken);
  expect(field).toHaveValue("🌿 before after");
  expect(screen.getByTestId("dictate-proposal")).toHaveTextContent("No, more tests.");
  fireEvent.click(screen.getByText(writing.applyEdit));
  expect(field).toHaveValue("🌿 before No, more tests. after");
  fireEvent.click(screen.getByText(writing.restoreWords));
  expect(field).toHaveValue("🌿 before " + spoken + " after");
  fireEvent.click(screen.getByText(writing.undo));
  expect(field).toHaveValue("🌿 before after");
  expect(field.selectionStart).toBe(10);
});

it("persists only an explicit manual style, never a command gesture or spelling consent", () => {
  const page = mount();
  setMode("message");
  fireEvent.click(screen.getByLabelText(writing.autoFormat));
  fireEvent.click(screen.getByLabelText(writing.sessionSpelling));
  fireEvent.click(screen.getByText(writing.saveSettings));
  setMode("command");
  expect(screen.getByText(writing.saveSettings)).toBeDisabled();
  page.unmount();
  mount();
  expect(screen.getByLabelText(writing.nextTurn)).toHaveValue("message");
  expect(screen.getByLabelText(writing.autoFormat)).toBeChecked();
  expect(screen.getByLabelText(writing.sessionSpelling)).not.toBeChecked();
  setMode("literal");
  const spoken = "wait comma do not send period";
  recordText(spoken);
  expect(screen.getByTestId("dictate-notes")).toHaveValue(spoken);
  expect(screen.getByLabelText(writing.nextTurn)).toHaveValue("message");
  act(() => { begin(true); deliver(spoken); });
  expect(screen.queryByTestId("dictate-proposal")).toBeNull();
  recordText(spoken);
  expect(screen.getByTestId("dictate-proposal")).toHaveTextContent("Wait, do not send.");
  fireEvent.click(screen.getByText(writing.resetSettings));
  expect(screen.getByLabelText(writing.nextTurn)).toHaveValue("plain");
  expect(screen.getByLabelText(writing.autoFormat)).not.toBeChecked();
});

it("keeps each project's vocabulary, manual style and snippets separate while protecting an in-flight take", async () => {
  const s = strings.studio.snippets;
  localStorage.setItem(DICTIONARY_KEY, JSON.stringify({ enabled: true, value: "Vrooli\nErin → Ayrin" }));
  const page = mount();
  expect(vocabulary()).toBe("Vrooli.");
  fireEvent.click(screen.getByLabelText(writing.sessionSpelling));
  act(() => begin(false));
  useProject("Design");
  expect(vocabulary()).toBeUndefined();
  expect(screen.getByLabelText(writing.sessionSpelling)).not.toBeChecked();
  act(() => deliver("Call Erin."));
  expect(screen.getByTestId("dictate-notes")).toHaveValue("");
  expect(screen.getByTestId("dictate-pending")).toBeInTheDocument();
  expect(screen.queryByText(writing.replaceText)).toBeNull();
  fireEvent.click(screen.getByText(writing.discard));
  setMode("email");
  fireEvent.click(screen.getByText(writing.saveSettings));
  fireEvent.change(screen.getByLabelText(s.phrase), { target: { value: "my sign off" } });
  expect(screen.getByText(writing.personal).closest("button")).toBeDisabled();
  fireEvent.change(screen.getByLabelText(s.body), { target: { value: "Thanks,\nSam" } });
  fireEvent.click(screen.getByText(s.save));
  await waitFor(() => expect(screen.getByLabelText(s.phrase)).toHaveValue(""));
  fireEvent.click(screen.getByText(writing.personal));
  expect(screen.getByLabelText(writing.nextTurn)).toHaveValue("plain");
  expect(screen.getByTestId("dictate-snippets")).not.toHaveTextContent("my sign off");
  expect(vocabulary()).toBe("Vrooli.");
  recordText("Call Erin.");
  expect(screen.getByTestId("dictate-proposal")).toHaveTextContent("Call Ayrin.");
  useProject("Design");
  expect(screen.queryByTestId("dictate-proposal")).toBeNull();
  expect(screen.getByTestId("dictate-pending")).toBeInTheDocument();
  fireEvent.click(screen.getByText(writing.discard));
  page.unmount();
  mount();
  expect(vocabulary()).toBe("Vrooli.");
  useProject("Design");
  expect(screen.getByLabelText(writing.nextTurn)).toHaveValue("email");
  fireEvent.click(screen.getByLabelText(s.armed));
  expect(screen.getByText(writing.saveSettings)).toBeDisabled();
  recordText("My sign off.");
  expect(screen.getByTestId("dictate-notes")).toHaveValue("Thanks,\nSam");
  fireEvent.click(screen.getByText(writing.restoreWords));
  expect(screen.getByTestId("dictate-notes")).toHaveValue("My sign off.");
  fireEvent.click(screen.getByText(writing.undo));
  expect(screen.getByTestId("dictate-notes")).toHaveValue("");
});

it("never authorizes cleanup by switching it on after the manual recording starts", () => {
  mount();
  fireEvent.click(screen.getByLabelText(writing.keepTidy));
  act(() => begin(false));
  fireEvent.click(screen.getByLabelText(writing.keepTidy));
  act(() => deliver("Um, wait."));
  expect(screen.getByTestId("dictate-notes")).toHaveValue("Um, wait.");
});

it("restores a sensitive correction to the whole recognized draft without losing the surrounding text", () => {
  mount();
  const spoken = "Don't ship fifty units. Sorry, fifteen units.";
  recordText(spoken);
  fireEvent.click(screen.getByText(writing.applyEdit));
  expect(screen.getByTestId("dictate-notes")).toHaveValue("Don't ship fifteen units.");
  fireEvent.click(screen.getByText(writing.restoreWords));
  expect(screen.getByTestId("dictate-notes")).toHaveValue(spoken);
  fireEvent.change(screen.getByTestId("dictate-notes"), { target: { value: "My correction." } });
  expect(screen.queryByText(writing.undo)).toBeNull();
  expect(screen.queryByText(writing.restoreWords)).toBeNull();
});

it("requires an explicit selection and approval to turn separate lines into a list", () => {
  mount();
  const field = screen.getByTestId<HTMLTextAreaElement>("dictate-notes");
  const source = "Pay $15.50\nDo not send";
  fireEvent.change(field, { target: { value: source } });
  fireEvent.focus(field);
  field.setSelectionRange(0, source.length);
  setMode("command");
  recordText("Format selection as a numbered list.");
  expect(field).toHaveValue(source);
  fireEvent.click(screen.getByText(writing.applyEdit));
  expect(field).toHaveValue("1. Pay $15.50\n2. Do not send");
  fireEvent.click(screen.getByText(writing.undo));
  expect(field).toHaveValue(source);
});

it("reviews a twice-confirmed name in new sentences without storing it or biasing recognition", () => {
  mount();
  const field = screen.getByTestId("dictate-notes");
  fireEvent.click(screen.getByLabelText(writing.sessionSpelling));
  for (const text of ["Please ask Erin.", "Send the brief to Erin today."]) {
    recordText(text);
    expect(field).toHaveValue(text);
    fireEvent.change(field, { target: { value: text.replace("Erin", "Ayrin") } });
    fireEvent.click(screen.getByText(writing.rememberSpelling));
    fireEvent.change(field, { target: { value: "" } });
  }
  expect(vocabulary()).toBeUndefined();
  expect(localStorage.getItem(DICTIONARY_KEY)).toBeNull();
  fireEvent.click(screen.getByText(writing.autoFormat));
  recordText("Call Erin.");
  expect(field).toHaveValue("");
  expect(screen.getByTestId("dictate-proposal")).toHaveTextContent("Call Ayrin.");
  fireEvent.click(screen.getByText(writing.applyEdit));
  expect(field).toHaveValue("Call Ayrin.");
  fireEvent.click(screen.getByText(writing.undo));
  useProject("Another");
  fireEvent.click(screen.getByLabelText(writing.sessionSpelling));
  recordText("Call Erin.");
  expect(field).toHaveValue("Call Erin.");
});

it.each(["{", "{}", JSON.stringify({ mode: "command", tidy: true, autoFormat: true }),
  JSON.stringify({ mode: "plain", tidy: true, autoFormat: false, locale: "not-a-language" }),
  JSON.stringify({ mode: "message", tidy: true, autoFormat: true, locale: "fr" })])(
  "resets invalid saved preferences %s only on explicit request", invalid => {
    localStorage.setItem(SETTINGS_KEY, invalid);
    mount();
    expect(screen.getByLabelText(writing.nextTurn)).toHaveValue("plain");
    expect(screen.getByText(writing.settingsFailed)).toBeInTheDocument();
    expect(screen.getByText(writing.saveSettings)).toBeDisabled();
    recordText("Uppercase selection.");
    expect(screen.getByTestId("dictate-notes")).toHaveValue("Uppercase selection.");
    expect(localStorage.getItem(SETTINGS_KEY)).toBe(invalid);
    fireEvent.click(screen.getByText(writing.resetSettings));
    expect(localStorage.getItem(SETTINGS_KEY)).toBeNull();
  },
);

it("checks automatic formatting permission against storage before receiving peer notifications", () => {
  localStorage.setItem(SETTINGS_KEY, JSON.stringify({ mode: "plain", tidy: true, autoFormat: true }));
  localStorage.setItem(DICTIONARY_KEY, JSON.stringify({ enabled: true, value: "REST API" }));
  mount();
  act(() => begin(false));
  localStorage.removeItem(SETTINGS_KEY);
  act(() => deliver("Use the rest API."));
  expect(screen.getByTestId("dictate-notes")).toHaveValue("");
  expect(screen.getByTestId("dictate-proposal")).toHaveTextContent("Use the REST API.");
  fireEvent.click(screen.getByText(writing.keepOriginal));
  expect(screen.getByTestId("dictate-notes")).toHaveValue("Use the rest API.");
});

it("offers one reviewed insertion from Home and undoes it without changing the local notes", async () => {
  const request = vi.fn().mockResolvedValue("inserted");
  const undo = vi.fn().mockResolvedValue("undone");
  vi.stubGlobal("panInsertion", { available: () => Promise.resolve(true), maxBytes: () => Promise.resolve(16384), request, undo });
  mount();
  const notes = screen.getByTestId("dictate-notes");
  const text = "手首🌱\n".repeat(180);
  fireEvent.change(notes, { target: { value: text } });
  const insert = await screen.findByRole("button", { name: strings.dictationStudio.insertTranscript });
  fireEvent.click(insert);
  const revert = await screen.findByRole("button", { name: strings.dictationStudio.undoInsertion });
  expect(request).toHaveBeenCalledExactlyOnceWith(text);
  expect(insert).toBeDisabled();
  fireEvent.click(revert);
  await waitFor(() => expect(insert).toBeEnabled());
  expect(undo).toHaveBeenCalledTimes(1);
  expect(notes).toHaveValue(text);
});

it.each([
  ["We should meet tomorrow. Scratch that. We should meet Friday.", "We should meet Friday."],
  ["We should meet tomorrow.\n Actually, we should meet Friday.", "We should meet Friday."],
  ["Do not send 60 boxes.\n Make that 16 boxes.", "Do not send 16 boxes."],
])("requires approval and keeps original and literal versions of %s", (source, expected) => {
  mount();
  fireEvent.click(screen.getByLabelText(writing.autoFormat));
  const field = screen.getByTestId("dictate-notes");
  recordText(source);
  expect(field).toHaveValue("");
  expect(screen.getByTestId("dictate-proposal")).toHaveTextContent(expected);
  fireEvent.click(screen.getByText(writing.applyEdit));
  expect(field).toHaveValue(expected);
  fireEvent.click(screen.getByText(writing.restoreWords));
  expect(field).toHaveValue(source);
  fireEvent.click(screen.getByText(writing.undo));
  expect(field).toHaveValue("");
  setMode("literal");
  recordText(source);
  expect(field).toHaveValue(source);
  expect(screen.queryByTestId("dictate-proposal")).toBeNull();
});

it("refreshes saved projects when preferences open and retries a failed local write", async () => {
  mount();
  const project = "Manual";
  const key = projectKey(project, SETTINGS_KEY);
  const previous = JSON.stringify({ mode: "layout", tidy: true, autoFormat: false });
  localStorage.setItem(key, previous);
  fireEvent.click(screen.getByText(writing.settings, { exact: false, selector: "summary" }));
  fireEvent.click(await screen.findByRole("button", { name: project }));
  expect(screen.getByLabelText(writing.nextTurn)).toHaveValue("layout");
  setMode("email");
  vi.spyOn(Storage.prototype, "setItem").mockImplementationOnce(() => { throw new Error("quota"); });
  fireEvent.click(screen.getByText(writing.saveSettings));
  expect(screen.getByText(writing.settingsFailed)).toBeVisible();
  expect(localStorage.getItem(key)).toBe(previous);
  expect(screen.getByLabelText(writing.nextTurn)).toHaveValue("email");
  fireEvent.click(screen.getByText(writing.saveSettings));
  expect(screen.getByText(writing.settingsSaved)).toBeVisible();
  expect(localStorage.getItem(key)).toContain('"mode":"email"');
  expect(localStorage.getItem(SETTINGS_KEY)).toBeNull();
});

it("turns off session learning when the writer disables cleanup", () => {
  mount();
  fireEvent.click(screen.getByLabelText(writing.sessionSpelling));
  recordText("Call Erin.");
  fireEvent.change(screen.getByTestId("dictate-notes"), { target: { value: "Call Ayrin." } });
  expect(screen.getByText(writing.rememberSpelling)).toBeInTheDocument();
  fireEvent.click(screen.getByLabelText(writing.keepTidy));
  expect(screen.queryByText(writing.rememberSpelling)).toBeNull();
  expect(screen.getByText(writing.tidy)).toBeDisabled();
  fireEvent.click(screen.getByLabelText(writing.keepTidy));
  expect(screen.getByLabelText(writing.sessionSpelling)).not.toBeChecked();
  expect(screen.queryByText(writing.rememberSpelling)).toBeNull();
});

it("tidies only a leading hesitation and preserves the selection and exact original on undo", () => {
  mount();
  const field = screen.getByTestId<HTMLTextAreaElement>("dictate-notes");
  const source = "Um, please keep $1.20 exactly.";
  const tidy = screen.getByText(writing.tidy);
  expect(tidy).toBeDisabled();
  fireEvent.change(field, { target: { value: source } });
  fireEvent.focus(field);
  field.setSelectionRange(2, 10);
  fireEvent.click(tidy);
  expect(field).toHaveValue("please keep $1.20 exactly.");
  expect([field.selectionStart, field.selectionEnd]).toEqual([0, 6]);
  expect(screen.getByText(writing.tidied)).toBeInTheDocument();
  fireEvent.click(tidy);
  expect(screen.getByText(writing.noHesitation)).toBeInTheDocument();
  fireEvent.click(screen.getByText(writing.undoFormat));
  expect(field).toHaveValue(source);
  expect([field.selectionStart, field.selectionEnd]).toEqual([2, 10]);
});

it("copies only approved notes and keeps both drafts if the clipboard rejects access", async () => {
  const writeText = vi.fn().mockRejectedValueOnce(new Error("blocked")).mockResolvedValueOnce(undefined);
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  mount();
  const copy = screen.getByText(writing.copy);
  expect(copy).toBeDisabled();
  const notes = "Sam,\nPlease retain $15.00.";
  fireEvent.change(screen.getByTestId("dictate-notes"), { target: { value: notes } });
  act(() => reviewSpeech("Unreviewed words.", { unverified: true }));
  fireEvent.click(copy);
  await screen.findByText(writing.clipFail);
  expect(screen.getByTestId("dictate-notes")).toHaveValue(notes);
  expect(within(screen.getByTestId("dictate-pending")).getByRole("textbox")).toHaveValue("Unreviewed words.");
  fireEvent.click(copy);
  await screen.findByText(writing.copied);
  expect(writeText.mock.calls).toEqual([[notes], [notes]]);
});

it("inserts a multiline snippet literally and restores the original selection on undo", () => {
  const text = "Um, keep this.\nnext item";
  localStorage.setItem(SNIPPETS_KEY, JSON.stringify([{ phrase: "line sample", text }]));
  mount();
  const field = screen.getByTestId<HTMLTextAreaElement>("dictate-notes");
  fireEvent.change(field, { target: { value: "Before old after" } });
  fireEvent.focus(field);
  field.setSelectionRange(7, 10);
  fireEvent.click(screen.getByText(strings.studio.snippets.insert));
  expect(field).toHaveValue("Before " + text + " after");
  expect(field).toHaveFocus();
  expect(field.selectionStart).toBe(7 + text.length);
  fireEvent.click(screen.getByText(writing.undo));
  expect(field).toHaveValue("Before old after");
  expect([field.selectionStart, field.selectionEnd]).toEqual([7, 10]);
});

it("keeps an additional message turn in a flagged open review and limits the surrounding preview", () => {
  mount();
  const field = screen.getByTestId<HTMLTextAreaElement>("dictate-notes");
  const source = "x".repeat(80) + " old " + "z".repeat(80);
  fireEvent.change(field, { target: { value: source } });
  fireEvent.focus(field);
  field.setSelectionRange(81, 84);
  act(() => reviewSpeech("Uncertain.", { unverified: true }));
  setMode("message");
  recordText("Keep comma please.");
  expect(field).toHaveValue(source);
  const review = within(screen.getByTestId("dictate-pending"));
  expect(review.getByRole("textbox")).toHaveValue("Uncertain. Keep comma please.");
  expect(review.getByText(strings.dictationStudio.unverifiedSpeech)).toBeInTheDocument();
  const preview = screen.getByTestId("dictate-preview");
  expect(preview.textContent).toMatch(/^…x+ oldUncertain\. Keep comma please\. z+…$/);
  expect(preview.querySelector("del")?.textContent).toBe("old");
  expect(preview.querySelector("ins")?.textContent).toBe("Uncertain. Keep comma please.");
});

it.each(["", "{}", '{"notes":1,"pending":""}', '{"notes":"A","pending":"B","excluded":false}'])(
  "does not overwrite a damaged local draft (%s)", raw => {
    localStorage.setItem(DICTATE_NOTES_KEY, raw);
    mount();
    const field = screen.getByTestId("dictate-notes");
    expect(field).toHaveValue("");
    fireEvent.change(field, { target: { value: "Temporary edit" } });
    expect(field).toHaveValue("Temporary edit");
    expect(screen.getByText(writing.temporaryDraft)).toBeInTheDocument();
    expect(localStorage.getItem(DICTATE_NOTES_KEY)).toBe(raw);
  },
);

it("blocks duplicate delivery after a failed native handoff until the writer edits", async () => {
  const labels = strings.dictationStudio;
  const request = vi.fn().mockRejectedValueOnce(new Error("lost acknowledgment")).mockResolvedValueOnce("inserted");
  const undo = vi.fn();
  vi.stubGlobal("panInsertion", { available: () => Promise.resolve(true), maxBytes: () => Promise.resolve(16384), request, undo });
  mount();
  const field = screen.getByTestId("dictate-notes");
  fireEvent.change(field, { target: { value: "Original" } });
  const insert = await screen.findByRole("button", { name: labels.insertTranscript });
  fireEvent.click(insert);
  await screen.findByText(labels.insertTranscriptUnconfirmed);
  expect(insert).toBeDisabled();
  expect(screen.queryByText(labels.undoInsertion)).toBeNull();
  fireEvent.click(insert);
  expect(request).toHaveBeenCalledOnce();
  fireEvent.change(field, { target: { value: "Corrected" } });
  expect(screen.queryByText(labels.insertTranscriptUnconfirmed)).toBeNull();
  fireEvent.click(insert);
  await screen.findByText(labels.insertTranscriptSuccess);
  expect(request.mock.calls).toEqual([["Original"], ["Corrected"]]);
  expect(undo).not.toHaveBeenCalled();
});

it("limits native delivery by encoded bytes when capability negotiation fails", async () => {
  const labels = strings.dictationStudio;
  const request = vi.fn().mockResolvedValue("cancelled");
  vi.stubGlobal("panInsertion", { available: () => Promise.resolve(true), maxBytes: () => Promise.reject(new Error("unknown")), request });
  mount();
  const field = screen.getByTestId("dictate-notes");
  const insert = await screen.findByRole("button", { name: labels.insertTranscript });
  const boundary = "🌱".repeat(256);
  fireEvent.change(field, { target: { value: boundary + "." } });
  expect(insert).toBeDisabled();
  expect(screen.getByText(labels.insertionTooLong)).toBeInTheDocument();
  fireEvent.change(field, { target: { value: boundary } });
  fireEvent.click(insert);
  await screen.findByText(labels.insertTranscriptCancelled);
  expect(request).toHaveBeenCalledExactlyOnceWith(boundary);
  expect(insert).toBeEnabled();
  expect(field).toHaveValue(boundary);
});

it("keeps dictation and copy available if the insertion service cannot be reached", async () => {
  const available = vi.fn().mockRejectedValue(new Error("offline"));
  const request = vi.fn();
  vi.stubGlobal("panInsertion", { available, request });
  mount();
  await waitFor(() => expect(available).toHaveBeenCalledOnce());
  recordText("Still here.");
  expect(screen.queryByText(strings.dictationStudio.insertTranscript)).toBeNull();
  expect(screen.getByText(writing.copy)).toBeEnabled();
  expect(screen.getByTestId("dictate-notes")).toHaveValue("Still here.");
  expect(request).not.toHaveBeenCalled();
});

it("does not claim undo when an insertion destination loses its undo capability", async () => {
  const labels = strings.dictationStudio;
  const request = vi.fn().mockResolvedValue("inserted");
  const undo = vi.fn();
  vi.stubGlobal("panInsertion", { available: () => Promise.resolve(true), maxBytes: () => Promise.resolve(4096), request, undo });
  mount();
  recordText("Only once.");
  const insert = await screen.findByRole("button", { name: labels.insertTranscript });
  fireEvent.click(insert);
  const revert = await screen.findByRole("button", { name: labels.undoInsertion });
  vi.stubGlobal("panInsertion", { available: () => Promise.resolve(true), request });
  fireEvent.click(revert);
  await screen.findByText(labels.insertTranscriptRefused);
  expect(insert).toBeDisabled();
  expect(undo).not.toHaveBeenCalled();
  expect(request).toHaveBeenCalledOnce();
  expect(screen.getByTestId("dictate-notes")).toHaveValue("Only once.");
});

it("keeps fresh work from another tab if an old review is discarded before notification", () => {
  mount();
  act(() => reviewSpeech("Earlier.", { unverified: true }));
  const peer = JSON.stringify({ notes: "Other tab", pending: "Latest.", amplified: true });
  localStorage.setItem(DICTATE_NOTES_KEY, peer);
  fireEvent.click(screen.getByText(writing.discard));
  fireEvent(window, new StorageEvent("storage", { key: DICTATE_NOTES_KEY }));
  expect(localStorage.getItem(DICTATE_NOTES_KEY)).toBe(peer);
  expect(screen.getByTestId("dictate-notes")).toHaveValue("Other tab");
  const review = within(screen.getByTestId("dictate-pending"));
  expect(review.getByRole("textbox")).toHaveValue("Latest.");
  expect(review.getByText(writing.quietWarning)).toBeInTheDocument();
  expect(screen.queryByText(writing.undoDiscard)).toBeNull();
});

it("does not apply a stale review suggestion to a peer's correction", () => {
  mount();
  act(() => reviewSpeech("meet comma please", { unverified: true }));
  const review = within(screen.getByTestId("dictate-pending"));
  const edit = review.getByRole("button", { name: writing.message });
  const peer = JSON.stringify({ notes: "", pending: "Different wording.", excluded: true });
  localStorage.setItem(DICTATE_NOTES_KEY, peer);
  fireEvent.click(edit);
  fireEvent(window, new StorageEvent("storage", { key: DICTATE_NOTES_KEY }));
  expect(localStorage.getItem(DICTATE_NOTES_KEY)).toBe(peer);
  expect(review.getByRole("textbox")).toHaveValue("Different wording.");
  expect(review.getByText(strings.dictationStudio.speakerRejected)).toBeInTheDocument();
  expect(screen.queryByText(writing.undoFormat)).toBeNull();
});

it("keeps Notes if a recording is replaced or fails to delete", async () => {
  vi.spyOn(store, "removeDictationAudio").mockResolvedValueOnce("failed").mockResolvedValueOnce("changed");
  mount();
  recordText("Keep my words.");
  await record(132);
  const remove = () => {
    fireEvent.click(screen.getByText(writing.removeAudio));
    fireEvent.click(screen.getByText(writing.confirmRemoveAudio));
  };
  remove();
  await screen.findByText(writing.removeFailed);
  expect(screen.getByText(writing.downloadAudio)).toBeInTheDocument();
  remove();
  await screen.findByText(writing.recordingChanged);
  expect(screen.queryByText(writing.downloadAudio)).toBeNull();
  expect(screen.getByTestId("dictate-notes")).toHaveValue("Keep my words.");
});

const chooseLanguage = (value: string) => fireEvent.change(screen.getByLabelText(writing.dictationLanguage), { target: { value } });

it.each([
  ["en-GB", "en", "The color changed.", "The colour changed."],
  ["en-CA", "en", "The center opened.", "The centre opened."],
  ["de-CH", "de", "Die Straße ist groß.", "Die Strasse ist gross."],
  ["fr", "fr", "Bonjour! À 10:30?", "Bonjour ! À 10:30 ?"],
  ["zh-Hant", "zh", "他說“你好”。", "他說「你好」。"],
])("routes %s speech and requires approval even with automatic formatting enabled", (locale, language, spoken, expected) => {
  mount();
  const field = screen.getByTestId("dictate-notes");
  fireEvent.click(screen.getByLabelText(writing.autoFormat));
  chooseLanguage(locale);
  expect(decoderLanguage).toBe(language);
  recordText(spoken);
  expect(field).toHaveValue("");
  expect(screen.getByTestId("dictate-proposal").querySelector("ins")?.textContent).toBe(expected);
  fireEvent.click(screen.getByText(writing.applyEdit));
  expect(field).toHaveValue(expected);
  fireEvent.click(screen.getByText(writing.restoreWords));
  expect(field).toHaveValue(spoken);
  fireEvent.click(screen.getByText(writing.undo));
  expect(field).toHaveValue("");
  setMode("literal");
  recordText(spoken);
  expect(field).toHaveValue(spoken);
  expect(screen.queryByTestId("dictate-proposal")).toBeNull();
});

it("keeps language separate from the interface and scopes it to a saved project", () => {
  const page = mount();
  setMode("message");
  chooseLanguage("fr");
  expect(screen.getByLabelText(writing.nextTurn)).toHaveValue("plain");
  expect(screen.queryByText(writing.message)).toBeNull();
  fireEvent.click(screen.getByText(writing.saveSettings));
  useProject("Design");
  expect(decoderLanguage).toBe("en");
  chooseLanguage("zh-Hant");
  fireEvent.click(screen.getByText(writing.saveSettings));
  page.unmount();
  mount();
  expect(decoderLanguage).toBe("fr");
  expect(screen.getByLabelText(writing.dictationLanguage)).toHaveValue("fr");
  useProject("Design");
  expect(decoderLanguage).toBe("zh");
  expect(screen.getByLabelText(writing.dictationLanguage)).toHaveValue("zh-Hant");
  fireEvent.click(screen.getByText(writing.resetSettings));
  expect(decoderLanguage).toBe("en");
});

it("keeps mixed speech intact without English list, hesitation or time edits", () => {
  mount();
  fireEvent.click(screen.getByLabelText(writing.autoFormat));
  chooseLanguage("es");
  const spoken = "Um, hola. Meet me at five thirty.";
  recordText(spoken);
  expect(screen.getByTestId("dictate-notes")).toHaveValue(spoken);
  fireEvent.click(screen.getByText(writing.undo));
  recordText("numbered list first uno second dos");
  expect(screen.getByTestId("dictate-notes")).toHaveValue("numbered list first uno second dos");
  expect(screen.queryByTestId("dictate-proposal")).toBeNull();
  expect(screen.queryByText(writing.replaceText)).toBeNull();
});

it("requires fresh review after a language change during recording or approval", () => {
  mount();
  chooseLanguage("fr");
  act(() => begin(false));
  chooseLanguage("en");
  act(() => deliver("Bonjour!"));
  const field = screen.getByTestId("dictate-notes");
  expect(field).toHaveValue("");
  expect(screen.queryByText(writing.replaceText)).toBeNull();
  chooseLanguage("fr");
  fireEvent.click(screen.getByText(writing.replaceText));
  expect(within(screen.getByTestId("dictate-pending")).getByRole("textbox")).toHaveValue("Bonjour !");
  fireEvent.click(screen.getByText(writing.undoFormat));
  expect(within(screen.getByTestId("dictate-pending")).getByRole("textbox")).toHaveValue("Bonjour!");
  fireEvent.click(screen.getByText(writing.discard));
  recordText("Salut!");
  expect(screen.getByTestId("dictate-proposal")).toBeInTheDocument();
  chooseLanguage("es");
  expect(screen.queryByTestId("dictate-proposal")).toBeNull();
  expect(within(screen.getByTestId("dictate-pending")).getByRole("textbox")).toHaveValue("Salut!");
  expect(field).toHaveValue("");
});

it.each([
  ["We need", "", " today.", "The results.", "the results", "We need the results today."],
  ["We chose ", "red", " boxes.", "Blue!", "blue", "We chose blue boxes."],
  ["Use getUserID. ", "", "", "Call get user ID.", "Call getUserID.", "Use getUserID. Call getUserID."],
  ["Ask Mira. ", "", "", "Email mira.", "Email Mira.", "Ask Mira. Email Mira."],
])("reviews local context for %s[%s]%s + %s without changing the recognition prompt", (left, selected, right, spoken, suggested, expected) => {
  mount();
  const field = screen.getByTestId<HTMLTextAreaElement>("dictate-notes");
  const before = left + selected + right;
  fireEvent.change(field, { target: { value: before } });
  fireEvent.focus(field);
  field.setSelectionRange(left.length, left.length + selected.length);
  fireEvent.click(screen.getByLabelText(writing.autoFormat));
  expect(vocabulary()).toBeUndefined();
  act(() => begin(false));
  field.setSelectionRange(0, 0);
  act(() => deliver(spoken));
  expect(field).toHaveValue(before);
  expect(screen.getByTestId("dictate-proposal").querySelector("ins")?.textContent).toBe(suggested);
  expect(JSON.parse(localStorage.getItem(DICTATE_NOTES_KEY) ?? "{}")).toEqual({ notes: before, pending: spoken });
  fireEvent.click(screen.getByText(writing.applyEdit));
  expect(field).toHaveValue(expected);
  fireEvent.click(screen.getByText(writing.restoreWords));
  expect(field).toHaveValue(left.trimEnd() + " " + spoken + right);
  fireEvent.click(screen.getByText(writing.undo));
  expect(field).toHaveValue(before);
  expect([field.selectionStart, field.selectionEnd]).toEqual([left.length, left.length + selected.length]);
  expect(localStorage.getItem(DICTIONARY_KEY)).toBeNull();
});

it.each(["literal", "wake", "disabled", "cancellation", "stale", "cancel", "original"])(
  "preserves contextual speech for %s", action => {
    mount();
    const field = screen.getByTestId<HTMLTextAreaElement>("dictate-notes");
    const before = "Use loadUser.";
    const spoken = "Call load user." + (action === "cancellation" ? " Scratch that!" : "");
    fireEvent.change(field, { target: { value: before } });
    if (action === "literal") setMode("literal");
    if (action === "disabled") fireEvent.click(screen.getByLabelText(writing.keepTidy));
    act(() => { begin(action === "wake"); deliver(spoken); });
    if (action === "cancel" || action === "stale" || action === "original") {
      expect(screen.getByTestId("dictate-proposal")).toHaveTextContent("Call loadUser.");
      if (action === "stale") fireEvent.change(field, { target: { value: "Revised." } });
      else fireEvent.click(screen.getByText(action === "cancel" ? writing.cancelEdit : writing.keepOriginal));
    }
    expect(screen.queryByTestId("dictate-proposal")).toBeNull();
    if (["cancel", "cancellation", "stale"].includes(action)) {
      expect(field).toHaveValue(action === "stale" ? "Revised." : before);
      expect(within(screen.getByTestId("dictate-pending")).getByRole("textbox")).toHaveValue(spoken);
    } else expect(field).toHaveValue(before + " " + spoken);
  },
);
