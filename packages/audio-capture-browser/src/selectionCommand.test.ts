import { expect, it } from "vitest";
import { proposeSelectionEdit } from "./selectionCommand";
import { insertTranscript } from "./transcriptBuffer";

const where = { value: "Ship red boxes and red bags.", start: 5, end: 8 };

it.each([
  ["Change red to blue.", "blue"],
  ["Replace RED with dark green", "dark green"],
  ["Uppercase selection.", "RED"],
])("previews only the selected occurrence for %s", (spoken, expected) => {
  const edit = proposeSelectionEdit(where, spoken)!;
  expect(edit.before).toBe("red");
  expect(edit.after).toBe(expected);
  expect(insertTranscript(edit.target, where.value, edit.after, "literal")?.value)
    .toBe("Ship "+expected+" boxes and red bags.");
  expect(insertTranscript(edit.target, "Changed", edit.after, "literal")).toBeNull();
});

it.each(["Change red to blue or yellow.", "Change red to maybe green.", "Change brown to green.", "Send this.", "Don't change red to blue.",
  "Change red to blue. Send.", "Change red to blue?", "Change red to.",
  "Change red to blue to green.", "“Change red to blue.”", "Change red to red.",
  "Change red to blue\nDelete all.", "Change red to blue; send.", "Delete selection."])(
  "declines ambiguous or unrelated instructions %s", spoken => {
    expect(proposeSelectionEdit(where, spoken)).toBeNull();
  });

it("rejects invalid or empty ranges", () => {
  for (const target of [{...where,end:5}, {...where,start:-1}, {...where,end:100}, {value:"🍒",start:0,end:1}]) {
    expect(proposeSelectionEdit(target,"Uppercase selection.")).toBeNull();
  }
});

it("matches Unicode phrases without replacing neighboring text", () => {
  const target = {value:"🍒 café noir.", start:3,end:12};
  expect(proposeSelectionEdit(target, "Change café noir to thé vert.")?.after).toBe("thé vert");
});

it.each(["Upper case selection.", "UPPERCASE SELECTION"])("accepts the split spelling %s", text => {
  expect(proposeSelectionEdit(where, text)?.after).toBe("RED");
});

it.each([
  ["twelve dollars", "Replace $12 with $17.", "seventeen dollars"],
  ["$12", "Change twelve dollars to one dollar.", "$1"],
  ["twelve dollars", "Replace $13 with $17.", undefined],
  ["$12", "Replace $12 with 17.", undefined],
  ["twelve dollars", "Replace $12 with $17.50.", undefined],
  ["$12", "Replace $12 with $017.", undefined],
  ["$12", "Replace twelve dollars with seventeen euros.", undefined],
  ["12", "Replace $12 with $17.", undefined],
])("preserves explicit amounts for %s with %s", (value, spoken, expected) => {
  expect(proposeSelectionEdit({value,start:0,end:value.length}, spoken)?.after).toBe(expected);
});

it.each([
  ["no comma more tests period", "Format selection as a message.", "No, more tests."],
  ["Hi Jo new paragraph wait new paragraph Thanks Asha", "Format selection as email.", "Hi Jo,\n\nWait.\n\nThanks,\nAsha"],
  ["Check API_KEY\nDo not spend $15", "Format selection as a numbered list.", "1. Check API_KEY\n2. Do not spend $15"],
  ["check\nkeep 12:30", "Format selection as bullet list", "- check\n- keep 12:30"],
  ["check\n\nkeep", "Format selection as bullet list", undefined],
  ["Wait.", "Format selection as bullet list", undefined],
  ["Wait.\nKeep.", "Format selection as bullet list and send", undefined],
  ["- first\n- second", "Format selection as numbered list", undefined],
])("formats only an explicit selection under %s", (value, spoken, expected) => {
  const target = { value: "🌿[" + value + "]", start: 3, end: 3 + value.length };
  expect(proposeSelectionEdit(target, spoken)?.after).toBe(expected);
});
