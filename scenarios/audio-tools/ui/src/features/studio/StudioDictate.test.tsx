import { strings } from "../../consts/strings";
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { CapturedClip, ReviewHandler } from "../dictation-studio/components/DictationRecorder";
import { extractPcm16FromWav } from "../dictation-studio/audioWav";
import { StudioJobPage } from "./StudioJobPage";
import { DICTATE_NOTES_KEY } from "./studioState";
import { DICTIONARY_KEY } from "../dictation-studio/useDictationDictionary";
import * as store from "./studioFileStore";

let begin: (wake: boolean) => void;
let deliver: (text: string) => void;
let reviewSpeech: ReviewHandler;
let vocabulary: () => string | undefined;
let capture: (clip: CapturedClip) => void;
vi.mock("../dictation-studio/components/DictationRecorder", () => ({
  DictionaryRecorder: ({ onCaptured, onTurnStart, onTranscript, onReview, dictionary }: {
    onCaptured: typeof capture; onTurnStart: typeof begin; onTranscript: typeof deliver; onReview: typeof reviewSpeech;
    dictionary: { prompt: typeof vocabulary };
  }) => {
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
  return render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }} initialEntries={["/dictate"]}>
    <Routes><Route path="/:job" element={<StudioJobPage />} /></Routes>
  </MemoryRouter>);
}

const record = async (sample: number, manualNoSpeech = false) => {
  const pcm = new Int16Array(160).fill(sample);
  await act(() => { capture({ audio: new Uint8Array(pcm.buffer), sampleRateHz: 16000, durationMs: 10, transcript: "", manualNoSpeech }); return Promise.resolve(); });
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
  const mode = screen.getByRole("combobox");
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
  const mode = screen.getByRole("combobox");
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
  fireEvent.change(screen.getByRole("combobox"), { target: { value: "email" } });
  act(() => { begin(false); deliver("Hello Joe. New paragraph. Can we talk today? New paragraph. Thank you, Morgan."); });
  const mail = "Hello Jo,\n\nCan we talk today?\n\nThank you,\nMorgan";
  expect(notes).toHaveValue(mail.replace("Jo,", "Joe,"));
  change(mail.replace("today", "tomorrow"));
  expect(screen.queryByText(save)).toBeNull();
  change(mail);
  expect(screen.getByText("Joe → Jo")).toBeVisible();
  expect(localStorage.getItem(DICTIONARY_KEY)).toBeNull();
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
])("declines ambiguous or existing name corrections for %s to %s with %s", (source, corrected, value) => {
  if (value) localStorage.setItem(DICTIONARY_KEY, JSON.stringify({ enabled: true, value }));
  mount();
  fireEvent.click(screen.getByLabelText(strings.studio.dictate.sessionSpelling));
  fireEvent.change(screen.getByRole("combobox"), { target: { value: "layout" } });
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
  expect(screen.getByText("Sara → Sarah")).toBeVisible();
  fireEvent.click(toggle);
  fireEvent.click(toggle);
  expect(screen.queryByText(strings.studio.dictate.saveSpelling)).toBeNull();
  expect(localStorage.getItem(DICTIONARY_KEY)).toBeNull();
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
