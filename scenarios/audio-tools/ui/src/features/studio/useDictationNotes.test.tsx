import { DICTATE_NOTES_KEY } from "./studioState";
import { suggestTime } from "@vrooli/audio-capture-browser";
import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { useDictationNotes } from "./useDictationNotes";

function Editor({ terms, product = "Open git hub." }: { terms?: () => string[]; product?: string }) {
  const draft = useDictationNotes(terms);
  return <>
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
    {draft.reviewOpen && <textarea aria-label="Review text" value={draft.pending} onChange={e => draft.editPending(e.target.value)} />}
    {draft.temporary && <span>Temporary</span>}
    <output>{draft.pending}</output>
  </>;
}

const click = (name: string) => fireEvent.click(screen.getByRole("button", { name }));
function setup() {
  render(<Editor />);
  const input = screen.getByRole("textbox") as HTMLTextAreaElement;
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
  screen.getByText("Undo").focus();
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
  expect(screen.getByText("Undo")).toBeDisabled();
});

it("retains the transcript for explicit recovery even when an intervening edit was reverted", () => {
  const input = setup();
  click("Start");
  for (const value of ["other", "left old right"]) fireEvent.change(input, { target: { value } });
  click("Finish");
  expect(input.value).toBe("left old right");
  expect(screen.getByRole("status")).toHaveTextContent("new");
  input.setSelectionRange(0, 0);
  screen.getByText("Recover").focus();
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
  const review = screen.getByLabelText("Review text");
  fireEvent.change(review, { target: { value: "" } });
  click("Recover");
  expect(review).toBeInTheDocument();
  expect(input.value).toBe("left old right");
  fireEvent.change(review, { target: { value: "Friday" } });
  expect(input.value).toBe("left old right");
  click("Recover");
  expect(input.value).toBe("left Friday right");
  expect(screen.queryByLabelText("Review text")).toBeNull();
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
  expect(screen.getByLabelText("Review text")).toHaveValue("new");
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
  expect(screen.getByLabelText("Review text")).toHaveValue("Keep it new paragraph do not send");
});

it("requires confirmation, uses the captured range and reverses exactly", () => {
  const input = setup();
  click("Command");
  input.setSelectionRange(0, 4);
  click("Command result");
  expect(input.value).toBe("left old right");
  click("Apply");
  expect(input.value).toBe("left blue right");
  expect(screen.queryByText("Apply")).toBeNull();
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
  expect(screen.getByText("Apply")).toBeVisible();
  fireEvent.change(input, {target: { value: "independent edit" }});
  expect(screen.queryByText("Apply")).toBeNull();
  expect(input.value).toBe("independent edit");
});

it("keeps mismatched or unverified speech out of command execution", () => {
  const input = setup();
  input.setSelectionRange(0, 4);
  click("Command");
  click("Command result");
  expect(screen.getByLabelText("Review text")).toHaveValue("Change old to blue.");
  click("Discard");
  click("Command");
  click("Review");
  expect(screen.getByLabelText("Review text")).toHaveValue("Thank you.");
  expect(screen.queryByText("Apply")).toBeNull();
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
  expect(screen.queryByText("Apply")).toBeNull();
  expect(screen.getByLabelText("Review text")).toHaveValue("Order fifty units. Sorry, fifteen units.");
  expect(input.value).toBe("new draft");
});

it("rechecks active terms at approval even before the storage event renders", () => {
  let terms = ["REST API"];
  render(<Editor terms={() => terms} />);
  const input = screen.getByRole("textbox") as HTMLTextAreaElement;
  click("Start");
  click("Phrase");
  terms = [];
  click("Apply");
  expect(input.value).toBe("");
  click("Cancel");
  expect(screen.getByLabelText("Review text")).toHaveValue("Use the rest API.");
});

it("does not enter interactive review for hands-free recordings", () => {
  const input = setup();
  click("Wake");
  click("Repair");
  expect(screen.queryByText("Apply")).toBeNull();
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
  expect(screen.getByLabelText("Review text")).toHaveValue("new");
});

it("rechecks storage even before the peer notification arrives", () => {
  setup();
  click("Start");
  localStorage.setItem(DICTATE_NOTES_KEY, JSON.stringify({ ...stored(), notes: "Peer text" }));
  click("Finish");
  expect(stored().notes).toBe("Peer text");
  expect(screen.getByLabelText("Review text")).toHaveValue("new");
});

it("invalidates undo after a peer edit", () => {
  const input = setup();
  click("Start");
  click("Finish");
  peerDraft("Peer text");
  expect(screen.getByText("Undo")).toBeDisabled();
  expect(input.value).toBe("Peer text");
});

it("appends recovered speech to a newer pending transcript", () => {
  setup();
  localStorage.setItem(DICTATE_NOTES_KEY, JSON.stringify({ ...stored(), pending: "Earlier." }));
  click("Review");
  expect(screen.getByLabelText("Review text")).toHaveValue("Earlier. Thank you.");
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
    expect(screen.getByText("Temporary")).toBeVisible();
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
    expect(screen.getByText("Temporary")).toBeVisible();
  } finally {
    denied.mockRestore();
  }
  click(action);
  const expected = action === "Apply" ? "Order fifteen units." : spoken;
  expect(stored().notes).toBe(`left ${expected} right`);
  expect(stored().pending).toBe("");
  expect(screen.queryByText("Temporary")).toBeNull();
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
    fireEvent.change(screen.getByLabelText("Review text"), { target: { value: "Correction" } });
    click("Recover");
    expect(stored().pending).toBe("Thank you.");
    expect(screen.getByLabelText("Review text")).toHaveValue("Correction");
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
  expect(screen.getByLabelText("Review text")).toHaveValue("Thank you.");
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
    expect(screen.getByText("Temporary")).toBeVisible();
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
  expect(screen.queryByLabelText("Review text")).toBeNull();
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
  expect(screen.getByText("Temporary")).toBeVisible();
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
  const input = screen.getByRole("textbox") as HTMLTextAreaElement;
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
  const input = screen.getByRole("textbox") as HTMLTextAreaElement;
  click("Start");
  click("Product");
  expect(input.value).toBe("");
  click("Apply");
  expect(input.value).toBe("Open GitHub and ask open ai.");
  click("Undo");
  expect(input.value).toBe("");
});
