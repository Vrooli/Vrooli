import { expect, it } from "vitest";
import { applyDictationEdit, structureDictation } from "./dictationFormatting";

it.each([
  ["Bulleted list: first, keep iOS. Second, do not send!", "- Keep iOS.\n- Do not send!"],
  ["Numbered list. First, check the logs. Second, retry the build.", "1. Check the logs.\n2. Retry the build."],
  ["Numbered list: first, don't send it. Second, keep $12.50. Third, ask Sam?", "1. Don't send it.\n2. Keep $12.50.\n3. Ask Sam?"],
  ["Numbered list. First, check the API. Second, test iOS!", "1. Check the API.\n2. Test iOS!"],
  ["Do not send. New paragraph, wait for me.", "Do not send.\n\nWait for me."],
  ["Keep the draft new paragraph do not send it", "Keep the draft.\n\nDo not send it."],
])("formats only the requested layout in %s", (source, expected) => {
  const edit = structureDictation(source, "layout")!;
  expect(applyDictationEdit(source, edit)).toBe(expected);
  expect(applyDictationEdit(source, {...edit, after:"changed"})).toBeNull();
  expect(structureDictation(source, "plain")).toBeNull();
});

it.each([
  ["Hi Sam new paragraph the total is twelve dollars new paragraph thanks Alex", "Hi Sam,\n\nThe total is $12.\n\nThanks,\nAlex"],
  ["Hello Kim. New paragraph. Do not cancel! New paragraph. Regards, Liz.", "Hello Kim,\n\nDo not cancel!\n\nRegards,\nLiz"],
  ["Hi Ben new paragraph it might be fifteen or fifty dollars new paragraph thanks Jenny", "Hi Ben,\n\nIt might be fifteen or fifty dollars.\n\nThanks,\nJenny"],
])("formats an explicitly requested email in %s", (source, expected) => {
  const result = structureDictation(source,"email")!;
  expect(result.after).toBe(expected);
  expect(result.before).toBe(source);
});

it.each(["Numbered list. Second, run.", "First, wait. Second, stop.", "Numbered list. First, wait. Second, stop third, leave.",
  "Bullet list. First, run. Third, wait.", "Bullet list. First, run.", "Write a bullet list, first, run, second, wait.",
  "Numbered list. First, wait. Third, stop.", "Numbered list. First, wait. First, stop.",
  "Numbered list. First, stop. Second, wait. Fourth, leave.",
  "She said “new paragraph” and left.", "Do not start a new paragraph here.",
  "Type new paragraph here.", "What does new paragraph mean?",
  "Start a new paragraph now.", "Keep this\nnew paragraph unchanged.",
  "Do not change `new paragraph`.", "The new paragraph is great.",
])("preserves literal or incomplete instructions in %s", source => {
  expect(structureDictation(source, "layout")).toBeNull();
  expect(structureDictation(source, "email")).toBeNull();
});

it("recognizes soft wraps and punctuation from local dictation", () => {
  expect(structureDictation("Numbered list, first lock the gate, second close the window\n. Third turn off the lights.", "layout")?.after)
    .toBe("1. Lock the gate.\n2. Close the window.\n3. Turn off the lights.");
  expect(structureDictation("Hi, Sam New Paragraph. The total is $12 New Paragraph.\n Thanks, Alex.", "email")?.after)
    .toBe("Hi Sam,\n\nThe total is $12.\n\nThanks,\nAlex");
  expect(structureDictation("Hynora New Paragraph, the total is $18 New Paragraph thanks\n Robert.", "email")).toBeNull();
  expect(structureDictation("Hi Sam new paragraph keep\n\nthis new paragraph thanks Kim", "email")).toBeNull();
});

it.each([
  ["Bullet List, milk new item bread new item coffee.", "- Milk.\n- Bread.\n- Coffee."],
  ["Numbered list. Do not send! New item. Keep iOS.", "1. Do not send!\n2. Keep iOS."],
  ["Bullet list. Where is it? New item, Who has it?", "- Where is it?\n- Who has it?"],
])("keeps new item formatting distinct from automatic ordinal lists in %s", (source, expected) => {
  const edit = structureDictation(source, "layout")!;
  expect(edit.rule).toBe("en-item-list");
  expect(applyDictationEdit(source, edit)).toBe(expected);
  expect(applyDictationEdit(source, { ...edit, rule: "en-list" })).toBeNull();
  expect(structureDictation(source, "plain")).toBeNull();
});

it.each([
  "Bullet list. Review the new item, then send it.",
  "Bullet list. New item. Milk. New item. Bread.",
  "Numbered list. First make a copy, new item save it.",
  "Bullet list. Tea new item new item coffee.",
  "Bullet list. Tea new item coffee new item.",
])("declines incomplete or literal list cues in %s", source => {
  expect(structureDictation(source, "layout")).toBeNull();
});

it.each(["best regards", "kind regards", "warm regards"])("preserves the %s sign-off", closing => {
  const source = `Hi Sam, new paragraph can we meet tomorrow? New paragraph ${closing} Alex.`;
  expect(structureDictation(source, "email")?.after)
    .toBe(`Hi Sam,\n\nCan we meet tomorrow?\n\n${closing[0].toUpperCase()}${closing.slice(1)},\nAlex`);
});

it("limits question punctuation to direct questions in explicit layouts", () => {
  expect(structureDictation("Bullet list. Where are we. New item. Could you call Sam.", "layout")?.after)
    .toBe("- Where are we?\n- Could you call Sam?");
  expect(structureDictation("Numbered list. First, where are we. Second, keep it!", "layout")?.after)
    .toBe("1. Where are we.\n2. Keep it!");
  expect(structureDictation("Hi Bea new paragraph I wonder where we are. New paragraph best regards Leo", "email")?.after)
    .toBe("Hi Bea,\n\nI wonder where we are.\n\nBest regards,\nLeo");
  expect(structureDictation("Hi Bea new paragraph Can you call. New paragraph best regards", "email")).toBeNull();
});

it.each([
  ["Thank you, Jo Lee.", "Thank you,\nJo Lee"],
  ["Thanks. Alex.", "Thanks,\nAlex"],
  ["Kind regards. María-José.", "Kind regards,\nMaría-José"],
  ["Best wishes, Pat.", "Best wishes,\nPat"],
  ["Thanks so much, Asha.", "Thanks so much,\nAsha"],
  ["Thank you very much, Zoë.", "Thank you very much,\nZoë"],
])("keeps the full sign-off and separates the signature in %s", (ending, expected) => {
  const source = "Hi Sam. New paragraph. Please wait. New paragraph. " + ending;
  const edit = structureDictation(source, "email")!;
  expect(applyDictationEdit(source, edit)).toBe("Hi Sam,\n\nPlease wait.\n\n" + expected);
  expect(structureDictation(source, "plain")).toBeNull();
});

it.each([
  "Thanks for everything.", "Thanks again.", "Thanks so much.", "Thanks everyone.",
  "Thanks to Sam.", "Best wishes.", "Best regards.", "Best of luck.", "Thank you.",
  "Regards to Kim.", "Thanks in advance.", "Thanks a lot.", "Thank you both.",
])("does not invent a signature from %s", ending => {
  expect(structureDictation("Hi Sam new paragraph please wait new paragraph " + ending, "email")).toBeNull();
});
