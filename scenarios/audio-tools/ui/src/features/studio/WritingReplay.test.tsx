import { readFileSync, writeFileSync } from "node:fs";
import { TranscriptBuffer } from "@vrooli/audio-capture-browser";
import { act, fireEvent, screen } from "@testing-library/react";
import { Route, Routes } from "react-router-dom";
import { afterAll, expect, inject, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { renderWithProviders } from "../../test-utils";
import { writingCases } from "../../test-utils/writingPlan";
import { DICTIONARY_KEY } from "../dictation-studio/useDictationDictionary";
import type { ReviewHandler } from "../dictation-studio/components/DictationRecorder";
import { StudioJobPage } from "./StudioJobPage";
import { SNIPPETS_KEY } from "./useSnippets";
import { projectKey } from "./useWritingSettings";

declare module "vitest" {
  interface ProvidedContext {
    panReplay?: { plan: string; report: string; autoFormat: boolean };
  }
}

let begin: (wake: boolean) => void;
let deliver: (text: string) => void;
let reviewSpeech: ReviewHandler;
vi.mock("../dictation-studio/components/DictationRecorder", () => ({
  DictionaryRecorder: ({ onTurnStart, onTranscript, onReview }: {
    onTurnStart: typeof begin; onTranscript: typeof deliver; onReview: ReviewHandler;
  }) => {
    begin = onTurnStart;
    deliver = onTranscript;
    reviewSpeech = onReview;
    return null;
  },
}));

const labels = strings.studio.dictate;

function choose(label: string, value: string) {
  const control = screen.getByLabelText<HTMLSelectElement>(label);
  if (!Array.from(control.options).some(option => option.value === value)) {
    throw new Error(`Unsupported writing setting for ${label}`);
  }
  if (control.value !== value) fireEvent.change(control, { target: { value } });
  if (control.value !== value) throw new Error(`Could not select ${label}`);
}

function click(label: string) {
  const button = screen.queryByText<HTMLButtonElement>(label, { selector: "button" });
  if (!button || button.disabled) return false;
  fireEvent.click(button);
  return true;
}

function observe(row: ReturnType<typeof writingCases>[number], enableAuto = false) {
  const { id, project, dictionary, entries, mode, locale, expand } = row;
  if (dictionary) localStorage.setItem(projectKey(project, DICTIONARY_KEY), JSON.stringify({ enabled: true, value: dictionary }));
  if (entries.length) localStorage.setItem(projectKey(project, SNIPPETS_KEY), JSON.stringify(entries));
  renderWithProviders(<>
    {row.nearby && <aside>{row.nearby}</aside>}
    <Routes><Route path="/:job" element={<StudioJobPage />} /></Routes>
  </>, { initialEntries: ["/dictate"] });
  if (project) {
    fireEvent.change(screen.getByLabelText(labels.project), { target: { value: project } });
    fireEvent.click(screen.getByText(labels.useProject));
  }
  choose(labels.dictationLanguage, locale);
  choose(labels.nextTurn, mode);
  const toggle = screen.queryByLabelText<HTMLInputElement>(labels.autoFormat);
  if (enableAuto) {
    if (!toggle) throw new Error("Automatic formatting unavailable for this language");
    if (!toggle.checked) fireEvent.click(toggle);
    if (!toggle.checked) throw new Error("Automatic formatting was not enabled");
  }
  const autoFormat = toggle?.checked ?? false;
  if (expand) fireEvent.click(screen.getByLabelText(strings.studio.snippets.armed));

  const field = screen.getByTestId<HTMLTextAreaElement>("dictate-notes");
  fireEvent.change(field, { target: { value: row.before } });
  field.focus();
  field.setSelectionRange(row.start, row.end);
  const before = field.value;
  const selection = () => [field.selectionStart, field.selectionEnd];
  if (before !== row.before || field.selectionStart !== row.start || field.selectionEnd !== row.end) {
    throw new Error("Could not reproduce the initial field and selection");
  }
  const initialSelection = selection();
  // Count actual assignments to the controlled notes field only. Setup, preview
  // textareas and subsequent recovery operations are outside this interval.
  const setter = vi.spyOn(field, "value", "set");
  act(() => begin(false));
  act(() => {
    if (!row.segments.length) return deliver(row.spoken);
    const buffer = new TranscriptBuffer();
    row.segments.forEach((text, index) => buffer.segmentFinal(text, index));
    const draft = buffer.finishForReview(row.spoken);
    if (!draft) throw new Error("Duplicate terminal replay");
    if (draft.revision) reviewSpeech(draft.text, draft.revision);
    else deliver(draft.text);
  });
  const first = field.value;
  const firstSelection = selection();
  const proposal = screen.queryByTestId("dictate-proposal");
  const choices = screen.queryAllByTestId("dictate-path-choice").map(button => button.textContent);
  let action = null;
  if (!choices.length && !expand && mode !== "literal" && !screen.queryByTestId("dictate-pending")) {
    // Approve at most one offered edit. Never resolve a choice using the answer key.
    if (proposal?.querySelector("ins") && click(labels.applyEdit)) action = "applyEdit";
    if (!proposal && click(labels.replaceText)) action = "replaceText";
  }
  const reviewField = screen.queryByTestId("dictate-pending");
  const review = choices.length ? proposal?.querySelector("del")?.textContent : reviewField?.querySelector("textarea")?.value;
  const pending = !!(reviewField || screen.queryByTestId("dictate-proposal"));
  const final = field.value;
  const finalSelection = selection();
  const trace = setter.mock.calls.map(([value]) => value);
  setter.mockRestore();

  const undoFormat = click(labels.undoFormat) ? field.value : null;
  const restoredWords = click(labels.restoreWords) ? field.value : null;
  const afterUndo = click(labels.undo) ? field.value : null;
  const undo = afterUndo === before && field.selectionStart === row.start && field.selectionEnd === row.end;
  return {
    id, mode, locale, expand, autoFormat, before, first, final, writes: trace.length, trace,
    approval: action !== null, action, pending, review, undoFormat, restoredWords, afterUndo, undo,
    ...(choices.length ? { choices } : {}),
    selection: { before: initialSelection, first: firstSelection, final: finalSelection, afterUndo: selection() },
  };
}

function example(input: unknown) {
  const [row] = writingCases({ defaults: { before: "" }, cases: [{ stage: "writing", id: "example", input }] });
  if (!row) throw new Error("Missing example");
  return row;
}

it("counts only primary writes and observes explicit selection approval and recovery", () => {
  const before = "Ship red boxes.";
  const row = example({ before, selection: [5, 8], mode: "command", spoken: "Change red to blue." });
  expect(observe(row)).toMatchObject({
    first: before, final: "Ship blue boxes.", approval: true, action: "applyEdit",
    writes: 1, trace: ["Ship blue boxes."], afterUndo: before, undo: true, selection: { afterUndo: [5, 8] },
  });
});

it("records both assignments when a correction follows the initial insertion", () => {
  const row = example({ mode: "layout", project: "Tools", spoken: "C plus plus.", vocabulary: ["C plus plus → C++"] });
  expect(observe(row)).toMatchObject({
    first: "C plus plus.", final: "C++.", action: "replaceText", approval: true, writes: 2,
    trace: ["C plus plus.", "C++."], undoFormat: "C plus plus.", afterUndo: "", undo: true,
  });
});

it.each(["literal", "expand"])("honors %s with a snippet and automatic formatting available", mode => {
  const spoken = "My sign off.";
  const row = example({ spoken, mode, snippets: { "my sign off": "Thanks!" } });
  expect(observe(row, true)).toMatchObject({
    mode: mode === "literal" ? "literal" : "plain", final: mode === "literal" ? spoken : "Thanks!",
    restoredWords: mode === "literal" ? null : spoken, writes: 1, approval: false, autoFormat: true, undo: true,
  });
});

it.each([
  { spoken: "Send that. Scratch that!" },
  { spoken: "Read data slash load underscore cash.py.", allowed_paths: ["data/load_cash.py", "data/load_cache.py"] },
])("holds $spoken without guessing a choice or crediting an insertion or undo", input => {
  expect(observe(example(input))).toMatchObject({ first: "", final: "", pending: true, writes: 0, approval: false, undo: false });
});

it("records the exact review and preserves the initial selection when recognition drops a negation", () => {
  const before = "Move this.";
  const row = example({ before, selection: [5, 9], segment_texts: ["Do not", "send 60."], spoken: "Send 60." });
  expect(observe(row, true)).toMatchObject({
    first: before, final: before, writes: 0, trace: [], pending: true, review: "Send 60.", approval: false, undo: false,
    selection: { first: [5, 9], final: [5, 9] },
  });
});

it("records the exact original and available path spellings without choosing for the writer", () => {
  const spoken = "open-source-cache.js";
  const row = example({ spoken, allowed_paths: ["source/cache.js"] });
  expect(observe(row, true)).toMatchObject({
    first: "", final: "", pending: true, writes: 0, trace: [], review: spoken, approval: false, undo: false,
    choices: ["Open source-cache.js", "Open source/cache.js"],
  });
});

it("allows an equivalent number transcription in a replay with settled segments", () => {
  const row = example({ segment_texts: ["Send eight."], spoken: "Send 8." });
  expect(observe(row)).toMatchObject({ writes: 1, first: "Send 8.", pending: false, undo: true });
});

it("rejects external actions, unsupported controls and invalid selections", () => {
  expect(() => example({ spoken: "Hi", segment_texts: [23] })).toThrow(/segment_texts/);
  expect(() => example({ spoken: "Hi", send: true })).toThrow(/send/);
  expect(() => observe(example({ spoken: "Hi", mode: "unknown" }))).toThrow(/Unsupported writing/);
  expect(() => example({ spoken: "Hi", before: "😀", selection: [0, 1] })).toThrow(/selection/);
});

// Only the programmatic runner supplies paths. Ordinary suites exercise the
// controls above without reading a saved plan or writing private observations.
const replay = inject("panReplay");
if (replay) {
  const rows = writingCases(JSON.parse(readFileSync(replay.plan, "utf8")));
  const results: string[] = [];
  it.each(rows)("observes writing case at plan index $index", row => {
    results.push(JSON.stringify(observe(row, replay.autoFormat)));
  });
  afterAll(() => {
    if (results.length !== rows.length) throw new Error("Incomplete writing observations");
    writeFileSync(replay.report, results.join("\n") + "\n", { flag: "wx", mode: 0o600 });
  });
}
