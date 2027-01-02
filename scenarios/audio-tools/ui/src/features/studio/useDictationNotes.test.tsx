import { DICTATE_NOTES_KEY } from "./studioState";
import { suggestTime } from "@vrooli/audio-capture-browser";
import { act, fireEvent, screen } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { expect, it, vi } from "vitest";
import { useDictationNotes } from "./useDictationNotes";

const reviewLabel = "Review text";
const temporaryLabel = "Temporary";

function Editor({ terms, product = "Open git hub.", automatic = false }: { automatic?: boolean; terms?: () => string[]; product?: string }) {
  const draft = useDictationNotes(terms, automatic);
  return <>
    <button onClick={() => draft.spelling.toggle(!draft.spelling.memory)}>Learning</button>
    {draft.spelling.remember && <button onClick={draft.spelling.remember}>Remember</button>}
    <textarea {...draft.fieldProps} value={draft.notes} onChange={e => draft.replace(e.target.value)} />
    <button onClick={() => draft.begin(false, "command")}>Command</button>
    <button onClick={() => draft.deliver("Change old to blue.")}>Command result</button>
    {draft.proposal && <>
      <button onClick={draft.applyProposal}>Apply</button>
      <button onClick={draft.keepOriginal}>Original</button>
      <button onClick={draft.cancelProposal}>Cancel</button>
    </>}
    <button onClick={() => draft.begin(false)}>Start</button>
    <button onClick={() => draft.begin(true)}>Wake</button>
    <button onClick={() => draft.begin(false, "layout")}>Layout</button>
    <button onClick={() => draft.begin(true, "layout")}>Passive</button>
    <button onClick={() => draft.deliver("Keep it new paragraph do not send")}>Layout result</button>
    <button onClick={() => draft.deliver("new")}>Finish</button>
    <button onClick={() => draft.deliver("Use the rest API.", true)}>Phrase</button>
    <button onClick={() => draft.deliver(product, true)}>Product</button>
    <button onClick={() => draft.deliver("Order fifty units. Sorry, fifteen units.", true)}>Repair</button>
    <button onClick={() => draft.deliver("Numbered list. First, run. Second, stop.", true)}>List</button>
    <button onClick={() => draft.deliver("Um, please wait.", true)}>Tidy finish</button>
    <button onClick={() => draft.format(suggestTime(draft.notes)!)}>Format</button>
    <button disabled={!draft.undo} onClick={draft.undo ?? undefined}>Undo</button>
    <button onClick={() => draft.review("Thank you.")}>Review</button>
    <button onClick={draft.discard}>Discard</button>
    <button onClick={draft.recover}>Recover</button>
    {draft.reviewOpen && <textarea aria-label={reviewLabel} value={draft.pending} onChange={e => draft.editPending(e.target.value)} />}
    {draft.temporary && <span>{temporaryLabel}</span>}
    {draft.preview && <div data-testid="preview">{draft.preview.left}<del>{draft.preview.removed}</del><ins>{draft.preview.inserted}</ins>{draft.preview.right}</div>}
    <output>{draft.pending}</output>
  </>;
}

const click = (name: string) => fireEvent.click(screen.getByRole("button", { name }));
function setup() {
  render(<Editor />);
  const input = screen.getByRole<HTMLTextAreaElement>("textbox");
  fireEvent.change(input, { target: { value: "left old right" } });
  fireEvent.focus(input);
  input.setSelectionRange(5, 8);
  return input;
}

it("anchors insertion at activation and restores the exact selected passage on undo", () => {
  const input = setup();
  click("Start");
  input.setSelectionRange(0, 0);
  click("Finish");
  expect(input.value).toBe("left new right");
  expect(input.selectionStart).toBe(8);
  screen.getByRole("button", { name: "Undo" }).focus();
  click("Undo");
  expect(input).toHaveFocus();
  expect(input.value).toBe("left old right");
  expect([input.selectionStart, input.selectionEnd]).toEqual([5, 8]);
});

it("never replaces a selection on hands-free activation", () => {
  const input = setup();
  click("Wake");
  click("Finish");
  expect(input.value).toBe("left old right new");
  fireEvent.change(input, { target: { value: "mine" } });
  expect(screen.getByRole("button", { name: "Undo" })).toBeDisabled();
});

it("retains the transcript for explicit recovery even when an intervening edit was reverted", () => {
  const input = setup();
  click("Start");
  for (const value of ["other", "left old right"]) fireEvent.change(input, { target: { value } });
  click("Finish");
  expect(input.value).toBe("left old right");
  expect(screen.getByRole("status")).toHaveTextContent("new");
  selectNotes(input, 0, 0);
  screen.getByRole("button", { name: "Recover" }).focus();
  click("Recover");
  expect(input).toHaveFocus();
  expect(input.value).toBe("new left old right");
  expect(screen.getByRole("status")).toBeEmptyDOMElement();
});

it("keeps uncertain words out of notes until accepted, with discard and undo", () => {
  const input = setup();
  click("Start");
  click("Review");
  expect(input.value).toBe("left old right");
  expect(screen.getByRole("status").textContent).toBe("Thank you.");
  click("Discard");
  expect(screen.getByRole("status").textContent).toBe("");
  click("Start");
  click("Review");
  input.setSelectionRange(5, 8);
  click("Recover");
  expect(input.value).toBe("left Thank you. right");
  click("Undo");
  expect(input.value).toBe("left old right");
});

it("lets a correction pass through an empty draft before insertion and undo", () => {
  const input = setup();
  click("Start");
  click("Review");
  const review = screen.getByLabelText(reviewLabel);
  fireEvent.change(review, { target: { value: "" } });
  click("Recover");
  expect(review).toBeInTheDocument();
  expect(input.value).toBe("left old right");
  fireEvent.change(review, { target: { value: "Friday" } });
  expect(input.value).toBe("left old right");
  click("Recover");
  expect(input.value).toBe("left Friday right");
  expect(screen.queryByLabelText(reviewLabel)).toBeNull();
  click("Undo");
  expect(input.value).toBe("left old right");
});

it("restores the original hesitation before undoing the dictation itself", () => {
  const input = setup();
  click("Start");
  click("Tidy finish");
  expect(input.value).toBe("left please wait. right");
  click("Undo");
  expect(input.value).toBe("left Um, please wait. right");
  click("Undo");
  expect(input.value).toBe("left old right");
  expect([input.selectionStart, input.selectionEnd]).toEqual([5, 8]);
});

it("restores text and selection after a time suggestion and protects in-flight speech", () => {
  const input = setup();
  const original = "Meet me at 930.\nKeep this.";
  fireEvent.change(input, {target: {value: original}});
  input.setSelectionRange(16, 20);
  click("Start");
  click("Format");
  expect(input.value).toBe("Meet me at 9:30.\nKeep this.");
  expect([input.selectionStart, input.selectionEnd]).toEqual([17, 21]);
  click("Finish");
  expect(screen.getByLabelText(reviewLabel)).toHaveValue("new");
  click("Undo");
  expect(input.value).toBe(original);
  expect([input.selectionStart, input.selectionEnd]).toEqual([16, 20]);
});

it("restores literal layout cues before undoing selection replacement", () => {
  const input = setup();
  click("Layout");
  click("Layout result");
  expect(input.value).toBe("left Keep it.\n\nDo not send. right");
  click("Undo");
  expect(input.value).toBe("left Keep it new paragraph do not send right");
  click("Undo");
  expect(input.value).toBe("left old right");
  expect([input.selectionStart, input.selectionEnd]).toEqual([5, 8]);
});

it("does not apply a layout to passive turns or changes made during recording", () => {
  const input = setup();
  click("Passive");
  click("Layout result");
  expect(input.value).toBe("left old right Keep it new paragraph do not send");
  click("Layout");
  fireEvent.change(input, {target: {value: "edited"}});
  click("Layout result");
  expect(input.value).toBe("edited");
  expect(screen.getByLabelText(reviewLabel)).toHaveValue("Keep it new paragraph do not send");
});

it("requires confirmation, uses the captured range and reverses exactly", () => {
  const input = setup();
  click("Command");
  input.setSelectionRange(0, 4);
  click("Command result");
  expect(input.value).toBe("left old right");
  click("Apply");
  expect(input.value).toBe("left blue right");
  expect(screen.queryByRole("button", { name: "Apply" })).toBeNull();
  click("Undo");
  expect(input.value).toBe("left old right");
  expect([input.selectionStart, input.selectionEnd]).toEqual([5, 8]);
});

it("drops the preview on cancellation or intervening edits", () => {
  const input = setup();
  click("Command");
  click("Command result");
  click("Cancel");
  expect(input.value).toBe("left old right");
  click("Command");
  click("Command result");
  expect(screen.getByRole("button", { name: "Apply" })).toBeVisible();
  fireEvent.change(input, {target: { value: "independent edit" }});
  expect(screen.queryByRole("button", { name: "Apply" })).toBeNull();
  expect(input.value).toBe("independent edit");
});

it("keeps mismatched or unverified speech out of command execution", () => {
  const input = setup();
  input.setSelectionRange(0, 4);
  click("Command");
  click("Command result");
  expect(screen.getByLabelText(reviewLabel)).toHaveValue("Change old to blue.");
  click("Discard");
  click("Command");
  click("Review");
  expect(screen.getByLabelText(reviewLabel)).toHaveValue("Thank you.");
  expect(screen.queryByRole("button", { name: "Apply" })).toBeNull();
  expect(input.value).toBe("left old right");
});

it("holds a quantity correction until approval and restores the starting selection", () => {
  const input = setup();
  click("Start");
  click("Repair");
  expect(input.value).toBe("left old right");
  input.setSelectionRange(0, 0);
  click("Apply");
  expect(input.value).toBe("left Order fifteen units. right");
  click("Undo");
  expect(input.value).toBe("left old right");
  expect([input.selectionStart, input.selectionEnd]).toEqual([5, 8]);
});

it("keeps original words when a list cue was meant literally", () => {
  const input = setup();
  click("Start");
  click("List");
  expect(input.value).toBe("left old right");
  click("Original");
  expect(input.value).toBe("left Numbered list. First, run. Second, stop. right");
});

it("returns an interrupted proposal to review after a manual edit", () => {
  const input = setup();
  click("Start");
  click("Repair");
  fireEvent.change(input, { target: { value: "new draft" } });
  expect(screen.queryByRole("button", { name: "Apply" })).toBeNull();
  expect(screen.getByLabelText(reviewLabel)).toHaveValue("Order fifty units. Sorry, fifteen units.");
  expect(input.value).toBe("new draft");
});

it("rechecks active terms at approval even before the storage event renders", () => {
  let terms = ["REST API"];
  render(<Editor terms={() => terms} />);
  const input = screen.getByRole<HTMLTextAreaElement>("textbox");
  click("Start");
  click("Phrase");
  terms = [];
  click("Apply");
  expect(input.value).toBe("");
  click("Cancel");
  expect(screen.getByLabelText(reviewLabel)).toHaveValue("Use the rest API.");
});

it("does not enter interactive review for hands-free recordings", () => {
  const input = setup();
  click("Wake");
  click("Repair");
  expect(screen.queryByRole("button", { name: "Apply" })).toBeNull();
  expect(input.value).toBe("left old right Order fifty units. Sorry, fifteen units.");
});

function stored(): { notes: string; pending: string } {
  return JSON.parse(localStorage.getItem(DICTATE_NOTES_KEY)!);
}

function peerDraft(text: string) {
  localStorage.setItem(DICTATE_NOTES_KEY, JSON.stringify({ ...stored(), notes: text }));
  fireEvent(window, new StorageEvent("storage", { key: DICTATE_NOTES_KEY, newValue: text }));
}

it("keeps incoming speech for review when another tab edits the recording target", () => {
  const input = setup();
  click("Start");
  peerDraft("Peer text");
  click("Finish");
  expect(input.value).toBe("Peer text");
  expect(stored().notes).toBe("Peer text");
  expect(screen.getByLabelText(reviewLabel)).toHaveValue("new");
});

it("rechecks storage even before the peer notification arrives", () => {
  setup();
  click("Start");
  localStorage.setItem(DICTATE_NOTES_KEY, JSON.stringify({ ...stored(), notes: "Peer text" }));
  click("Finish");
  expect(stored().notes).toBe("Peer text");
  expect(screen.getByLabelText(reviewLabel)).toHaveValue("new");
});

it("invalidates undo after a peer edit", () => {
  const input = setup();
  click("Start");
  click("Finish");
  peerDraft("Peer text");
  expect(screen.getByRole("button", { name: "Undo" })).toBeDisabled();
  expect(input.value).toBe("Peer text");
});

it("appends recovered speech to a newer pending transcript", () => {
  setup();
  localStorage.setItem(DICTATE_NOTES_KEY, JSON.stringify({ ...stored(), pending: "Earlier." }));
  click("Review");
  expect(screen.getByLabelText(reviewLabel)).toHaveValue("Earlier. Thank you.");
});

it("keeps the current draft usable and signals a failed storage write", () => {
  const input = setup();
  const denied = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw new DOMException("full", "QuotaExceededError");
  });
  try {
    click("Start");
    click("Finish");
    expect(input.value).toBe("left new right");
    expect(screen.getByText(temporaryLabel)).toBeVisible();
    expect(stored().notes).toBe("left old right");
    click("Undo");
    expect(input.value).toBe("left old right");
  } finally {
    denied.mockRestore();
  }
});

it.each(["Apply", "Original", "Recover"])("keeps the saved recording retryable when %s exceeds quota", action => {
  const input = setup();
  click("Start");
  click(action === "Recover" ? "Review" : "Repair");
  const spoken = stored().pending;
  expect(spoken).toBeTruthy();
  const denied = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw new DOMException("full", "QuotaExceededError");
  });
  try {
    click(action);
    expect(stored().pending).toBe(spoken);
    expect(input.value).toBe("left old right");
    expect(screen.getByText(temporaryLabel)).toBeVisible();
  } finally {
    denied.mockRestore();
  }
  click(action);
  const expected = action === "Apply" ? "Order fifteen units." : spoken;
  expect(stored().notes).toBe(`left ${expected} right`);
  expect(stored().pending).toBe("");
  expect(screen.queryByText(temporaryLabel)).toBeNull();
  click("Undo");
  expect(input.value).toBe("left old right");
});

it("keeps the saved review when its corrected wording only fits in memory", () => {
  const input = setup();
  click("Review");
  const denied = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw new DOMException("full", "QuotaExceededError");
  });
  try {
    fireEvent.change(screen.getByLabelText(reviewLabel), { target: { value: "Correction" } });
    click("Recover");
    expect(stored().pending).toBe("Thank you.");
    expect(screen.getByLabelText(reviewLabel)).toHaveValue("Correction");
    expect(input.value).toBe("left old right");
  } finally {
    denied.mockRestore();
  }
  click("Recover");
  expect(stored().pending).toBe("");
  expect(stored().notes).toBe("left Correction right");
});

it("does not overwrite a peer draft while retrying a temporary edit", () => {
  const input = setup();
  const denied = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw new DOMException("full", "QuotaExceededError");
  });
  try {
    fireEvent.change(input, { target: { value: "Local" } });
  } finally {
    denied.mockRestore();
  }
  peerDraft("Peer");
  click("Review");
  click("Recover");
  expect(stored().notes).toBe("Peer");
  expect(input.value).toBe("Local");
  expect(screen.getByLabelText(reviewLabel)).toHaveValue("Thank you.");
});

it("allows review and undo in a fully temporary session", () => {
  const input = setup();
  const denied = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw new DOMException("full", "QuotaExceededError");
  });
  try {
    click("Review");
    click("Recover");
    expect(input.value).toBe("left Thank you. right");
    expect(screen.getByText(temporaryLabel)).toBeVisible();
    click("Undo");
    expect(input.value).toBe("left old right");
  } finally {
    denied.mockRestore();
  }
});

it("migrates both legacy fields on one successful insertion even if legacy cleanup fails", () => {
  const key = "audio-tools.studio.dictate.notes.v1";
  localStorage.setItem(key, "Existing.");
  localStorage.setItem(key + ".pending", "Do not delete.");
  const view = render(<Editor />);
  expect(localStorage.getItem(DICTATE_NOTES_KEY)).toBeNull();
  const writes = vi.spyOn(Storage.prototype, "setItem");
  const denied = vi.spyOn(Storage.prototype, "removeItem").mockImplementation(() => {
    throw new DOMException("blocked", "SecurityError");
  });
  try {
    click("Recover");
    expect(writes).toHaveBeenCalledTimes(1);
    expect(stored()).toEqual({ notes: "Existing. Do not delete.", pending: "" });
  } finally {
    writes.mockRestore();
    denied.mockRestore();
  }
  view.unmount();
  render(<Editor />);
  expect(screen.getByRole("textbox")).toHaveValue("Existing. Do not delete.");
  expect(screen.queryByLabelText(reviewLabel)).toBeNull();
  click("Review");
  expect(localStorage.getItem(key)).toBeNull();
  expect(localStorage.getItem(key + ".pending")).toBeNull();
});

it("leaves a new peer review intact if it arrives immediately before approval", () => {
  const input = setup();
  click("Start");
  click("Repair");
  const peer = { ...stored(), pending: "A different transcript." };
  localStorage.setItem(DICTATE_NOTES_KEY, JSON.stringify(peer));
  click("Apply");
  expect(stored()).toEqual(peer);
  expect(input.value).toBe("left old right");
});

it("keeps an unreadable record intact while allowing a temporary session", () => {
  localStorage.setItem(DICTATE_NOTES_KEY, "broken");
  const input = setup();
  click("Review");
  click("Recover");
  expect(input.value).toBe("left Thank you. right");
  expect(screen.getByText(temporaryLabel)).toBeVisible();
  expect(localStorage.getItem(DICTATE_NOTES_KEY)).toBe("broken");
});

it("does not retire legacy speech when storage refuses the first combined write", () => {
  const key = "audio-tools.studio.dictate.notes.v1";
  localStorage.setItem(key, "Old notes.");
  localStorage.setItem(key + ".pending", "Unreviewed.");
  render(<Editor />);
  const denied = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw new DOMException("full", "QuotaExceededError");
  });
  try {
    click("Recover");
    expect(localStorage.getItem(DICTATE_NOTES_KEY)).toBeNull();
    expect(localStorage.getItem(key)).toBe("Old notes.");
    expect(localStorage.getItem(key + ".pending")).toBe("Unreviewed.");
  } finally {
    denied.mockRestore();
  }
  click("Recover");
  expect(stored()).toEqual({ notes: "Old notes. Unreviewed.", pending: "" });
  expect(localStorage.getItem(key + ".pending")).toBeNull();
});

it("keeps pending speech in the same snapshot when undo restores an earlier insertion", () => {
  setup();
  click("Start");
  click("Finish");
  click("Review");
  expect(stored()).toEqual({ notes: "left new right", pending: "Thank you." });
  click("Undo");
  expect(stored()).toEqual({ notes: "left old right", pending: "Thank you." });
});

it("previews a personal spelling and preserves the original recording choice", () => {
  render(<Editor terms={() => ["GitHub"]} />);
  const input = screen.getByRole<HTMLTextAreaElement>("textbox");
  click("Start");
  click("Product");
  expect(input.value).toBe("");
  click("Apply");
  expect(input.value).toBe("Open GitHub.");
  click("Undo");
  expect(input.value).toBe("");
  click("Start");
  click("Product");
  click("Original");
  expect(input.value).toBe("Open git hub.");
});

it("applies only the first approved spelling from a multi-term recording", () => {
  render(<Editor terms={() => ["OpenAI", "GitHub"]} product="Open git hub and ask open ai." />);
  const input = screen.getByRole<HTMLTextAreaElement>("textbox");
  click("Start");
  click("Product");
  expect(input.value).toBe("");
  click("Apply");
  expect(input.value).toBe("Open GitHub and ask open ai.");
  click("Undo");
  expect(input.value).toBe("");
});

it("withdraws a file proposal when a competing saved name appears before approval", () => {
  let terms = ["source/index.js"];
  const original = "open-source-index.js";
  render(<Editor terms={() => terms} product={original} automatic />);
  const input = screen.getByRole<HTMLTextAreaElement>("textbox");
  click("Start");
  click("Product");
  expect(input.value).toBe("");
  terms = ["source/index.js", original];
  click("Apply");
  expect(input.value).toBe("");
});

it("reviews a name before insertion, preserves the original and rejects a stale spelling", () => {
  let terms = ["Ana -> Anna"];
  const original = "Do not send the budget to Ana.";
  render(<Editor terms={() => terms} product={original} />);
  const input = screen.getByRole<HTMLTextAreaElement>("textbox");
  click("Start");
  click("Product");
  expect(input.value).toBe("");
  click("Original");
  expect(input.value).toBe(original);
  click("Undo");
  click("Start");
  click("Product");
  click("Apply");
  expect(input.value).toBe("Do not send the budget to Anna.");
  click("Undo");
  click("Start");
  click("Product");
  terms = ["Ana -> Anne"];
  click("Apply");
  expect(input.value).toBe("");
});

it.each(["Review", "Finish"])("preserves a writer's paragraph break when another turn reaches review via %s", (result) => {
  const input = setup();
  click("Start");
  click("Review");
  const review = screen.getByLabelText(reviewLabel);
  fireEvent.change(review, { target: { value: "  First.\n\n    " } });
  click("Start");
  if (result === "Finish") fireEvent.change(input, { target: { value: "left old changed" } });
  click(result);
  const expected = "  First.\n\n    " + (result === "Review" ? "Thank you." : "new");
  expect(review).toHaveValue(expected);
  expect(stored().pending).toBe(expected);
  const before = input.value;
  selectNotes(input, 5, 8);
  click("Recover");
  expect(input.value).toBe(before.slice(0, 5) + expected + before.slice(8));
  expect(stored().pending).toBe("");
  click("Undo");
  expect(input.value).toBe(before);
  expect([input.selectionStart, input.selectionEnd]).toEqual([5, 8]);
});

it("returns the corrected recording on undo and lets the writer insert it elsewhere", () => {
  const input = setup();
  click("Review");
  const corrected = "First.\n  Second.";
  fireEvent.change(screen.getByLabelText(reviewLabel), { target: { value: corrected } });
  click("Recover");
  const writes = vi.spyOn(Storage.prototype, "setItem");
  try {
    click("Undo");
    expect(writes).toHaveBeenCalledTimes(1);
  } finally {
    writes.mockRestore();
  }
  expect(stored()).toEqual({ notes: "left old right", pending: corrected });
  expect(screen.getByLabelText(reviewLabel)).toHaveValue(corrected);
  selectNotes(input, 0, 0);
  click("Recover");
  expect(stored()).toEqual({ notes: corrected + " left old right", pending: "" });
});

it("keeps both recordings in order when undo follows another review", () => {
  setup();
  click("Review");
  fireEvent.change(screen.getByLabelText(reviewLabel), { target: { value: "Earlier." } });
  click("Recover");
  click("Review");
  click("Undo");
  expect(stored()).toEqual({ notes: "left old right", pending: "Earlier.\nThank you." });
});

it("returns a cancelled suggestion inserted from review without reapplying it", () => {
  setup();
  click("Start");
  click("Repair");
  const source = stored().pending;
  click("Cancel");
  click("Recover");
  click("Undo");
  expect(screen.queryByRole("button", { name: "Apply" })).toBeNull();
  expect(stored()).toEqual({ notes: "left old right", pending: source });
});

it("does not overwrite a peer review that arrived just before undo", () => {
  setup();
  click("Review");
  click("Recover");
  const peer = { ...stored(), pending: "New peer review." };
  localStorage.setItem(DICTATE_NOTES_KEY, JSON.stringify(peer));
  click("Undo");
  expect(stored()).toEqual(peer);
});

it("keeps an inserted recording intact when saving undo fails, then retries once", () => {
  const input = setup();
  click("Review");
  click("Recover");
  const inserted = stored();
  const denied = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw new DOMException("full", "QuotaExceededError");
  });
  try {
    click("Undo");
    expect(stored()).toEqual(inserted);
    expect(input.value).toBe(inserted.notes);
    expect(screen.queryByLabelText(reviewLabel)).toBeNull();
    expect(screen.getByText(temporaryLabel)).toBeVisible();
  } finally {
    denied.mockRestore();
  }
  click("Undo");
  expect(stored()).toEqual({ notes: "left old right", pending: "Thank you." });
  expect(screen.getByRole("button", { name: "Undo" })).toBeDisabled();
});

it.each([false, true])("retries a temporary correction on the next review without overwriting a peer (peer=%s)", peer => {
  setup();
  click("Review");
  const denied = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw new DOMException("full", "QuotaExceededError");
  });
  try {
    fireEvent.change(screen.getByLabelText(reviewLabel), { target: { value: "Corrected.\n" } });
  } finally {
    denied.mockRestore();
  }
  expect(stored().pending).toBe("Thank you.");
  expect(screen.getByText(temporaryLabel)).toBeVisible();
  // A storage event may still be queued when speech arrives.
  if (peer) localStorage.setItem(DICTATE_NOTES_KEY, JSON.stringify({ ...stored(), pending: "Peer." }));
  click("Review");
  const combined = "Corrected.\nThank you.";
  expect(screen.getByLabelText(reviewLabel)).toHaveValue(combined);
  expect(stored().pending).toBe(peer ? "Peer." : combined);
  expect(Boolean(screen.queryByText(temporaryLabel))).toBe(peer);
});

it.each(["timer", "pagehide", "peer"] as const)("retries only the latest unsaved draft against its original snapshot on %s", trigger => {
  vi.useFakeTimers();
  const write = vi.spyOn(Storage.prototype, "setItem");
  try {
    setup();
    click("Review");
    const review = screen.getByLabelText(reviewLabel);
    const fail = () => { throw new DOMException("full", "QuotaExceededError"); };
    write.mockImplementation(fail);
    fireEvent.change(review, { target: { value: "Intermediate" } });
    fireEvent.change(review, { target: { value: "Latest" } });
    act(() => { vi.advanceTimersByTime(1500); });
    expect(stored().pending).toBe("Thank you.");
    write.mockRestore();
    if (trigger === "peer") localStorage.setItem(DICTATE_NOTES_KEY, JSON.stringify({ ...stored(), pending: "Peer" }));
    if (trigger === "timer") act(() => { vi.advanceTimersByTime(6000); });
    else fireEvent(window, new Event("pagehide"));
    expect(stored().pending).toBe(trigger === "peer" ? "Peer" : "Latest");
    expect(review).toHaveValue("Latest");
    expect(Boolean(screen.queryByText(temporaryLabel))).toBe(trigger === "peer");
  } finally {
    write.mockRestore();
    vi.useRealTimers();
  }
});

it("cancels the automatic retry when the writer discards the review", () => {
  vi.useFakeTimers();
  try {
    setup();
    click("Review");
    vi.spyOn(Storage.prototype, "setItem").mockImplementationOnce(() => {
      throw new DOMException("full", "QuotaExceededError");
    });
    fireEvent.change(screen.getByLabelText(reviewLabel), { target: { value: "Unsaved" } });
    click("Discard");
    act(() => { vi.advanceTimersByTime(120000); });
    fireEvent(window, new Event("pagehide"));
    expect(stored().pending).toBe("");
  } finally {
    vi.restoreAllMocks();
    vi.useRealTimers();
  }
});

it("rechecks a multiword spelling before approval and keeps the original on a dictionary change", () => {
  let terms = ["Mary Jane -> Mary-Jane"];
  const original = "Send the notes to Mary Jane tomorrow.";
  render(<Editor terms={() => terms} product={original} />);
  const input = screen.getByRole<HTMLTextAreaElement>("textbox");
  click("Start");
  click("Product");
  expect(input.value).toBe("");
  expect(stored().pending).toBe(original);
  terms = ["Mary Jane -> Mary Jayne"];
  click("Apply");
  expect(input.value).toBe("");
  expect(stored().pending).toBe(original);
});

it("previews the actual review splice as the draft and destination change", () => {
  const input = setup();
  click("Review");
  const preview = screen.getByTestId("preview");
  expect(preview.querySelector("del")).toHaveTextContent("old");
  expect(preview.querySelector("ins")).toHaveTextContent("Thank you.");
  expect(input.value).toBe("left old right");
  fireEvent.change(screen.getByLabelText(reviewLabel), { target: { value: "blue" } });
  selectNotes(input, 9, 14);
  expect(preview.querySelector("del")).toHaveTextContent("right");
  expect(preview.querySelector("ins")).toHaveTextContent("blue");
  const projected = preview.cloneNode(true) as HTMLElement;
  projected.querySelector("del")!.remove();
  click("Recover");
  expect(input.value).toBe("left old blue");
  expect(projected.textContent).toBe(input.value);
  expect(screen.queryByTestId("preview")).toBeNull();
  click("Undo");
  expect(input.value).toBe("left old right");
  expect(screen.getByTestId("preview").querySelector("del")).toHaveTextContent("right");
});

function selectNotes(input: HTMLTextAreaElement, selectionStart: number, selectionEnd: number) {
  act(() => { fireEvent.select(input, { target: { selectionStart, selectionEnd } }); });
}

it("refreshes a stale preview before accepting a different replacement", () => {
  const input = setup();
  click("Review");
  input.setSelectionRange(0, 4); // No selection event reached the editor.
  click("Recover");
  expect(input.value).toBe("left old right");
  expect(screen.getByTestId("preview").querySelector("del")).toHaveTextContent("left");
  click("Recover");
  expect(input.value).toBe("Thank you. old right");
});

it("reviews a decomposed name without normalizing the surrounding recording or notes", () => {
  const original = "Ask Jose\u0301 about the cafe\u0301.";
  render(<Editor terms={() => ["José → Josué"]} product={original} />);
  const input = screen.getByRole<HTMLTextAreaElement>("textbox");
  const prefix = "🌱 Zu\u0308rich ";
  fireEvent.change(input, { target: { value: prefix + "old" } });
  fireEvent.focus(input);
  input.setSelectionRange(prefix.length, prefix.length + 3);
  click("Start");
  click("Product");
  expect(stored()).toEqual({ notes: prefix + "old", pending: original });
  click("Apply");
  expect(stored()).toEqual({ notes: prefix + "Ask Josué about the cafe\u0301.", pending: "" });
  click("Undo");
  expect(input.value).toBe(prefix + "old");
  expect([input.selectionStart, input.selectionEnd]).toEqual([prefix.length, prefix.length + 3]);
});

it.each([
  ["REST API", "See rest api.", "See REST API."],
  ["src/main.ts", "Open src slash main dot ts.", "Open src/main.ts."],
  ["audio-tools/file_ops.test.ts", "Open audio dash tools slash file underscore ops dot test dot T S.", "Open audio-tools/file_ops.test.ts."],
  ["", "Bullet list. First, run. Second, stop.", "- Run.\n- Stop."],
  ["", "Numbered list. First, run. Second, stop.", "1. Run.\n2. Stop."],
])("automatically formats %s with separate formatting and insertion undo", (term, spoken, result) => {
  render(<Editor automatic terms={() => term ? [term] : []} product={spoken} />);
  const input = screen.getByRole("textbox");
  click("Start");
  click("Product");
  expect(input).toHaveValue(result);
  expect(screen.queryByRole("button", { name: "Apply" })).toBeNull();
  click("Undo");
  expect(input).toHaveValue(spoken);
  click("Undo");
  expect(input).toHaveValue("");
});

it.each([
  ["audio-tools/route_ops.test.ts", "Open audio-tools-route-ops.test.ts."],
  ["audio-tools/route_ops.test.ts", "Open audio dash tools slash route underscore ops dot test dot T S."],
  ["data/load_cash.py", "Read data slash load underscore cash.py."],
  ["Ana -> Anna", "Call Ana."],
  ["GitHub", "Open git hub."],
  ["", "Order fifty units. Sorry, fifteen units."],
  ["", "Please book thirty-four rooms, sorry forty-three rooms."],
  ["", "Do not remove twelve folders, make that twenty folders."],
  ["", "Order thirty packets, I mean thirteen packets."],
  ["", "Meet me at nine thirty, sorry, ten fifteen."],
])("still asks before rewriting %s", (term, spoken) => {
  render(<Editor automatic terms={() => term ? [term] : []} product={spoken} />);
  const input = screen.getByRole("textbox");
  click("Start");
  click("Product");
  expect(input).toHaveValue("");
  click("Original");
  expect(input).toHaveValue(spoken);
});

it("only autoformats when enabled throughout manual capture", () => {
  const terms = () => ["REST API"];
  const view = render(<Editor automatic terms={terms} />);
  const input = screen.getByRole("textbox");
  click("Start");
  view.rerender(<Editor terms={terms} />);
  view.rerender(<Editor automatic terms={terms} />);
  click("Phrase");
  expect(input).toHaveValue("");
  click("Original");
  click("Undo");
  click("Wake");
  click("Phrase");
  expect(input).toHaveValue("Use the rest API.");
});

it("does not apply stale automatic spelling after the dictionary changes", () => {
  const terms = ["REST API"];
  render(<Editor automatic terms={() => terms} />);
  click("Start");
  terms.length = 0;
  click("Phrase");
  expect(screen.getByRole("textbox")).toHaveValue("Use the rest API.");
});

it.each([
  "Write the words lib slash view dot ts literally.",
  "Quote lib slash view dot ts end quote.",
  "Open lib slash view.ts, sorry, view.js.",
  "Compare lib slash view.ts with lib slash view.js.",
  "Open lib slash view dot ts. Next, close it.",
  "Read lib slash view dot ts before lunch.",
])("reviews a listed path embedded in a larger utterance: %s", spoken => {
  render(<Editor automatic terms={() => ["lib/view.ts"]} product={spoken} />);
  const field = screen.getByRole("textbox");
  click("Start");
  click("Product");
  expect(field).toHaveValue("");
  click("Original");
  expect(field).toHaveValue(spoken);
});

it.each([
  ["lib slash view dot ts", "lib/view.ts"],
  ["Please open the file lib slash view.ts.", "Please open the file lib/view.ts."],
  ["Read lib slash view dot T S.", "Read lib/view.ts."],
])("keeps direct file references automatic: %s", (spoken, expected) => {
  render(<Editor automatic terms={() => ["lib/view.ts"]} product={spoken} />);
  click("Start");
  click("Product");
  expect(screen.getByRole("textbox")).toHaveValue(expected);
  expect(screen.queryByRole("button", { name: "Apply" })).toBeNull();
});

it.each([
  "Open lib slash view dot ts scratch that.",
  "opensource.jscratch that.",
  "Send the patchscratch that!",
  "Scratch that.",
  "Numbered list. First, run. Second, stop. Scratch that!",
  "Ship it, SCRATCH\nTHAT…",
])("holds the complete turn before formatting and supports review undo: %s", spoken => {
  render(<Editor automatic terms={() => ["lib/view.ts"]} product={spoken} />);
  const field = screen.getByRole("textbox");
  click("Start");
  click("Product");
  expect(field).toHaveValue("");
  expect(screen.queryByRole("button", { name: "Apply" })).toBeNull();
  expect(screen.getByLabelText(reviewLabel)).toHaveValue(spoken);
  click("Recover");
  expect(field).toHaveValue(spoken);
  click("Undo");
  expect(field).toHaveValue("");
  expect(screen.getByLabelText(reviewLabel)).toHaveValue(spoken);
});

it.each(["Scratch at.", "Scratch that itch.", "The backscratch that helped.", "The phrase “scratch that”", "Scratch this.", "I scratched that."])(
  "leaves distinct and explicitly quoted speech alone: %s", spoken => {
    render(<Editor automatic product={spoken} />);
    click("Start");
    click("Product");
    expect(screen.getByRole("textbox")).toHaveValue(spoken);
  },
);

it("retires stale path choices without consuming the spoken request", () => {
  let terms = ["lib/view.ts", "lib/views.ts"];
  const product = "Read lib slash view dot ts.";
  const view = render(<Editor automatic terms={() => terms} product={product} />);
  click("Start");
  click("Product");
  expect(screen.getByRole("button", { name: "Original" })).toBeEnabled();
  terms = ["lib/view.ts"];
  view.rerender(<Editor automatic terms={() => terms} product={product} />);
  expect(screen.queryByRole("button", { name: "Original" })).toBeNull();
  expect(screen.getByLabelText(reviewLabel)).toHaveValue(product);
});

it("reviews spoken letters even with automatic formatting enabled and rechecks the dictionary", () => {
  const terms = ["gRPC"];
  const spoken = "Enable G R P C.";
  render(<Editor automatic terms={() => terms} product={spoken} />);
  const field = screen.getByRole("textbox");
  click("Start");
  click("Product");
  expect(field).toHaveValue("");
  expect(stored().pending).toBe(spoken);
  terms.push("GRPC");
  click("Apply");
  expect(field).toHaveValue("");
  expect(stored().pending).toBe(spoken);
});

it("applies a confirmed spelled term and restores the previous notes with undo", () => {
  const spoken = "Enable G R P C.";
  render(<Editor automatic terms={() => ["gRPC"]} product={spoken} />);
  const field = screen.getByRole("textbox");
  click("Start");
  click("Product");
  click("Apply");
  expect(field).toHaveValue("Enable gRPC.");
  click("Undo");
  expect(field).toHaveValue("");
});

it.each(["Apply", "Learning", "pagehide"])("reviews session spellings without auto-approval, then handles %s", action => {
  render(<Editor product="Install NOVA." automatic />);
  const input = screen.getByRole<HTMLTextAreaElement>("textbox");
  const replace = (value: string) => fireEvent.change(input, { target: { value } });
  const dictate = (start = "Start") => { click(start); click("Product"); };
  dictate();
  replace("Install Nova.");
  expect(screen.queryByRole("button", { name: "Remember" })).toBeNull();
  replace("");
  click("Learning");
  for (const start of ["Wake", "Start", "Start"]) {
    dictate(start);
    expect(input.value).toBe("Install NOVA.");
    replace("Install Nova.");
    if (start === "Start") click("Remember");
    expect(screen.queryByRole("button", { name: "Remember" })).toBeNull();
    replace("");
  }
  dictate("Wake");
  expect(input.value).toBe("Install NOVA.");
  replace("");
  dictate();
  expect(input.value).toBe("");
  expect(stored()).toEqual({ notes: "", pending: "Install NOVA." });
  if (action === "pagehide") fireEvent(window, new PageTransitionEvent("pagehide", { persisted: true }));
  else click(action);
  if (action === "Apply") {
    expect(input.value).toBe("Install Nova.");
    click("Undo");
    expect(input.value).toBe("");
  } else {
    expect(screen.queryByRole("button", { name: "Apply" })).toBeNull();
    expect(stored().pending).toBe("Install NOVA.");
    click("Discard");
    click("Learning");
    dictate();
    expect(input.value).toBe("Install NOVA.");
  }
});

it.each([false, true])("retains notes and review through a storage read outage (peer=%s)", peer => {
  vi.useFakeTimers();
  const input = setup();
  click("Review");
  const original = stored();
  const read = vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
    throw new DOMException("blocked", "SecurityError");
  });
  try {
    fireEvent(window, new StorageEvent("storage", { key: DICTATE_NOTES_KEY }));
    expect(input.value).toBe(original.notes);
    const review = screen.getByLabelText(reviewLabel);
    expect(review).toHaveValue(original.pending);
    fireEvent.change(review, { target: { value: "Corrected during outage." } });
    expect(review).toHaveValue("Corrected during outage.");
    expect(screen.getByText(temporaryLabel)).toBeVisible();
    click("Recover");
    expect(input.value).toBe(original.notes);
    read.mockRestore();
    expect(stored()).toEqual(original);
    if (peer) localStorage.setItem(DICTATE_NOTES_KEY, JSON.stringify({ ...original, notes: "Other tab" }));
    act(() => { vi.advanceTimersByTime(1200); });
    expect(stored()).toEqual(peer
      ? { ...original, notes: "Other tab" }
      : { ...original, pending: "Corrected during outage." });
    expect(review).toHaveValue("Corrected during outage.");
  } finally {
    read.mockRestore();
    vi.useRealTimers();
  }
});

it("keeps the next keystroke if storage stops responding before an edit", () => {
  const input = setup();
  const read = vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
    throw new DOMException("blocked", "SecurityError");
  });
  try {
    fireEvent.change(input, { target: { value: "Still typing" } });
    expect(input.value).toBe("Still typing");
    expect(screen.getByText(temporaryLabel)).toBeVisible();
  } finally {
    read.mockRestore();
  }
  fireEvent.change(input, { target: { value: "Still typing." } });
  expect(stored()).toEqual({ notes: "Still typing.", pending: "" });
  expect(screen.queryByText(temporaryLabel)).toBeNull();
  localStorage.removeItem(DICTATE_NOTES_KEY);
  fireEvent(window, new StorageEvent("storage", { key: DICTATE_NOTES_KEY }));
  expect(input.value).toBe("");
});

it("reserves new item cues for explicit layout and undoes both steps", () => {
  const spoken = "Bullet list milk new item bread new item coffee.";
  render(<Editor automatic product={spoken} />);
  const input = screen.getByRole("textbox");
  click("Start");
  click("Product");
  expect(input).toHaveValue(spoken);
  click("Undo");
  click("Layout");
  click("Product");
  expect(input).toHaveValue("- Milk.\n- Bread.\n- Coffee.");
  click("Undo");
  expect(input).toHaveValue(spoken);
  click("Undo");
  expect(input).toHaveValue("");
});

it("applies a spoken time correction only after review and undoes the insertion", () => {
  const spoken = "Call me at 9:30 am. I mean 5:20 PM!";
  render(<Editor automatic product={spoken} />);
  const input = screen.getByRole("textbox");
  click("Start");
  click("Product");
  expect(input).toHaveValue("");
  click("Apply");
  expect(input).toHaveValue("Call me at 5:20 PM!");
  click("Undo");
  expect(input).toHaveValue("");
});

it.each(["excluded", "unverified", "amplified"])("returns a proposal to review if another tab adds %s to identical words", flag => {
  const input = setup();
  click("Start");
  click("Repair");
  expect(screen.getByRole("button", { name: "Apply" })).toBeEnabled();
  const original = stored();
  const update = (value: object) => {
    const newValue = JSON.stringify(value);
    localStorage.setItem(DICTATE_NOTES_KEY, newValue);
    fireEvent(window, new StorageEvent("storage", { key: DICTATE_NOTES_KEY, newValue }));
  };
  update({ ...original, [flag]: true });
  expect(screen.queryByRole("button", { name: "Apply" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Original" })).toBeNull();
  expect(screen.getByLabelText(reviewLabel)).toHaveValue(original.pending);
  expect(input.value).toBe(original.notes);
  update(original);
  expect(screen.getByLabelText(reviewLabel)).toHaveValue(original.pending);
});
