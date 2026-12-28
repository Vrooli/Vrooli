import { expect, it } from "vitest";
import { createDraftSpellingMemory, createSpellingMemory, type SpellingCorrection } from "./spellingMemory";

const scope = {profile:"reader", project:"editor"};
const event: SpellingCorrection = {
  ...scope, turn:"a", source:"explicit-spelling", sensitive:false, permitted:true,
  before:"Shawn", after:"Sean",
};
function trained() {
  const m = createSpellingMemory(scope);
  expect(m.record(event)).toBe(true);
  expect(m.record(event)).toBe(false);
  expect(m.terms(scope)).toEqual([]);
  expect(m.record({...event,turn:"b"})).toBe(true);
  expect(m.terms(scope)).toEqual(["Sean"]);
  return m;
}

it.each([{profile:"other"}, {project:"other"}])("isolates %j", change => {
  const m = trained();
  const other = {...scope,...change};
  expect(m.terms(other)).toEqual([]);
  expect(m.record({...event,...change,turn:"c"})).toBe(false);
  m.forget(other,"Sean");
  expect(m.undo(other,"a")).toBe(false);
  expect(m.terms(scope)).toEqual(["Sean"]);
});

it("withholds a disputed spelling until the incorrect approval is undone", () => {
  const m = trained();
  m.record({...event,turn:"c",after:"Shaun"});
  expect(m.terms(scope)).toEqual([]);
  m.undo(scope,"c");
  expect(m.terms(scope)).toEqual(["Sean"]);
  m.undo(scope,"a");
  expect(m.terms(scope)).toEqual([]);
});

it("forgets source and target associations and rejects late events after close", () => {
  for (const word of ["shawn","SEAN"]) {
    const m = trained();
    m.forget(scope,word);
    expect(m.terms(scope)).toEqual([]);
    m.close();
    expect(m.record(event)).toBe(false);
  }
  const m = trained();
  m.close();
  expect(m.terms(scope)).toEqual([]);
});

it.each([
  {source:"rewrite"}, {source:"context"}, {sensitive:true}, {permitted:false},
  {after:"send email"}, {before:"50"}, {after:" "}, {after:"Shawn"}, {after:"Sean\n"},
] as const)("rejects unsafe or non-correction event %j", change => {
  expect(createSpellingMemory(scope).record({...event,...change})).toBe(false);
});

it("abstains on conflicting cycles across names", () => {
  const m = trained();
  for (const turn of ["x","y"]) m.record({...event,turn,before:"Sean",after:"Shawn"});
  expect(m.terms(scope)).toEqual([]);
});

const draft = { ...event, before: "Use the Atlas.", after: "Use the atlas." };
function trainedDraft() {
  const memory = createDraftSpellingMemory(scope);
  expect(memory.record(draft)).toBe(true);
  expect(memory.record(draft)).toBe(false);
  expect(memory.preview(scope, draft.before, [])).toBeNull();
  expect(memory.record({ ...draft, turn: "b" })).toBe(true);
  const edit = memory.preview(scope, draft.before, [])!;
  expect(memory.approve(scope, draft.before, edit, [])).toBe(draft.after);
  return { memory, edit };
}

it.each([draft.before, "Use the ATLAS."])("withdraws disputed drafts on approval of %s", after => {
  const { memory, edit } = trainedDraft();
  expect(memory.record({ ...draft, turn: "c", after })).toBe(true);
  expect(memory.preview(scope, draft.before, [])).toBeNull();
  expect(memory.approve(scope, draft.before, edit, [])).toBeNull();
  memory.undo(scope, "c");
  expect(memory.preview(scope, draft.before, [])).toEqual(edit);
  memory.undo(scope, "a");
  expect(memory.approve(scope, draft.before, edit, [])).toBeNull();
});

it("rechecks the whole draft, explicit dictionary, scope and deletion at approval", () => {
  const { memory, edit } = trainedDraft();
  expect("terms" in memory).toBe(false);
  for (const text of ["Use the Atlas Mountains.", "Use the Atlas!", "use the Atlas."]) {
    expect(memory.preview(scope, text, [])).toBeNull();
  }
  expect(memory.approve(scope, draft.before, { ...edit, after: "other" }, [])).toBeNull();
  expect(memory.approve(scope, draft.before, edit, ["Atlas → Atlantis"])).toBeNull();
  expect(memory.approve({ ...scope, profile: "other" }, draft.before, edit, [])).toBeNull();
  memory.forget(scope, draft.after);
  expect(memory.approve(scope, draft.before, edit, [])).toBeNull();
  memory.close();
  expect(memory.record(draft)).toBe(false);
});

it.each([
  { sensitive: true }, { permitted: false }, { source: "rewrite" }, { project: "other" },
  { after: "Use the Atlantis." }, { after: "Use the atlas!" }, { after: "Use the atlas.\n" },
] as const)("rejects ineligible whole drafts %j", change => {
  expect(createDraftSpellingMemory(scope).record({ ...draft, ...change })).toBe(false);
});

it.each(["Use the Atlantis.", "Use the Atlas!", "Use a map instead."])(
  "retires a draft preference without learning a changed request %s", after => {
    const { memory, edit } = trainedDraft();
    expect(memory.record({ ...draft, turn: "changed", after })).toBe(false);
    expect(memory.approve(scope, draft.before, edit, [])).toBeNull();
    expect(memory.record(draft)).toBe(false);
    for (const turn of ["new1", "new2"]) {
      expect(memory.preview(scope, draft.before, [])).toBeNull();
      expect(memory.record({ ...draft, turn })).toBe(true);
    }
    expect(memory.record({ ...draft, turn: "changed", after })).toBe(false);
    expect(memory.preview(scope, draft.before, [])).toEqual(edit);
  });

it("never resurrects removed approvals through delayed delivery", () => {
  const { memory, edit } = trainedDraft();
  expect(memory.undo(scope, "a")).toBe(true);
  expect(memory.undo(scope, "a")).toBe(false);
  expect(memory.record(draft)).toBe(false);
  memory.forget(scope, draft.before);
  expect(memory.record({ ...draft, turn: "b" })).toBe(false);
  expect(memory.approve(scope, draft.before, edit, [])).toBeNull();
});

it("ignores unrelated events and invalidates pending review when permission ends", () => {
  const { memory, edit } = trainedDraft();
  for (const change of [{ project: "other" }, { sensitive: true }, { permitted: false }, { source: "rewrite" }] as const) {
    expect(memory.record({ ...draft, ...change, after: "Read the map.", turn: "foreign" })).toBe(false);
  }
  expect(memory.preview(scope, draft.before, [])).toEqual(edit);
  memory.close();
  expect(memory.approve(scope, draft.before, edit, [])).toBeNull();
  expect(memory.record({ ...draft, turn: "late" })).toBe(false);
});

it("withdraws pending review when the session cannot track another conflict", () => {
  const { memory, edit } = trainedDraft();
  for (let i = 2; i < 256; i++) expect(memory.record({ ...draft, turn: String(i) })).toBe(true);
  expect(memory.record({ ...draft, turn: "overflow", after: draft.before })).toBe(false);
  expect(memory.approve(scope, draft.before, edit, [])).toBeNull();
});
