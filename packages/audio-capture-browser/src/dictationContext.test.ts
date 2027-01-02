import { expect, it } from "vitest";
import { applyDictationEdit, suggestDictationEdit } from "./dictationFormatting";
import { insertTranscript } from "./transcriptBuffer";

function range(left: string, selected = "", right = "") {
  return { value: left + selected + right, start: left.length, end: left.length + selected.length };
}

it.each([
  ["We need", "", " today.", "The results.", "the results", "We need the results today."],
  ["I packed ", "red", " boxes.", "Blue!", "blue", "I packed blue boxes."],
  ["I packed", "  red  ", "boxes.", "Blue.", "  blue  ", "I packed  blue  boxes."],
  ["After lunch. ", "", "", "we leave.", "We leave.", "After lunch. We leave."],
  ["Check this\n  ", "", "", "we leave.", "We leave.", "Check this\n  We leave."],
  ["Try ", "", " now.", "I can help.", "I can help", "Try I can help now."],
  ["Ask Mira. Invite ", "them", " too.", "Mira.", "Mira", "Ask Mira. Invite Mira too."],
  ["Please ask Mira. ", "", "", "Call mira.", "Call Mira.", "Please ask Mira. Call Mira."],
  ["Try ", "", " instead.", "iOS!", "iOS", "Try iOS instead."],
  ["Try ", "", " instead.", "REST!", "REST", "Try REST instead."],
  ["const fetchUserID = 1;\n", "", "", "Call fetch user ID.", "Call fetchUserID.", "const fetchUserID = 1;\nCall fetchUserID."],
  ["", "", "\nconst MAX_RETRIES = 2", "Set max retries.", "Set MAX_RETRIES.", "Set MAX_RETRIES.\nconst MAX_RETRIES = 2"],
  ["Use retry_count. Rename ", "this", " here.", "Retry underscore count.", "retry_count", "Use retry_count. Rename retry_count here."],
  ["Use `AudioBuffer`. ", "", "", "Import audio buffer.", "Import AudioBuffer.", "Use `AudioBuffer`. Import AudioBuffer."],
])("reviews %s[%s]%s + %s before writing", (left, selected, right, spoken, after, result) => {
  const target = range(left, selected, right);
  const edit = suggestDictationEdit(spoken, [], "en", target);
  expect(edit).toMatchObject({ rule: "context", before: spoken, after });
  const approved = applyDictationEdit(spoken, edit!, [], "en", target);
  expect(approved).toBe(after);
  expect(insertTranscript(target, target.value, approved!, "review")?.value).toBe(result);
});

it.each([
  ["Use userID or user_id. ", "Set user id."],
  ["Use getName or GetName. ", "Call get name."],
  ["Use getName. ", "Call get name twice."],
  ["Use getName. ", "Call “get name”."],
  ["Use getName. ", "Write literal get name."],
  ["Use getName. ", "Call get name twice and call get name."],
  ["Use userName. ", "The user name looks good."],
  ["Use realTime. ", "We operate in real time."],
  ["Read https://example.org/getName. ", "Call get name."],
  ["Use getName.ts. ", "Call get name."],
  ["Use getName. " + "x".repeat(600) + ". ", "Call get name."],
  ["Ask Rose. ", "The rose bloomed."],
  ["Rain stopped. ", "Call rain."],
  ["We should ", "I think so."],
  ["We should ", "NASA agrees."],
  ["We should ", "iOS works."],
  ["We should ", "Jane agrees."],
  ["The result is ", "42."],
])("avoids uncertain or literal changes in %s + %s", (left, spoken) => {
  expect(suggestDictationEdit(spoken, [], "en", range(left))).toBeNull();
});

it("validates the target, reviewer changes, vocabulary priority and locale on approval", () => {
  const target = range("Call loadUser. ");
  const source = "Call load user.";
  const edit = suggestDictationEdit(source, [], "en", target);
  expect(edit?.after).toBe("Call loadUser.");
  expect(applyDictationEdit(source, edit!)).toBeNull();
  expect(applyDictationEdit(source, edit!, [], "en", range(""))).toBeNull();
  expect(applyDictationEdit(source, edit!, [], "de", target)).toBeNull();
  expect(applyDictationEdit(source, { ...edit!, after: "Run it." }, [], "en", target)).toBeNull();
  expect(applyDictationEdit(source, edit!, ["Load User"], "en", target)).toBeNull();
  expect(suggestDictationEdit(source, ["Load User"], "en", target)?.rule).toBe("dictionary");
  expect(suggestDictationEdit(source, [], "en", { ...target, start: -1 })).toBeNull();
  expect(suggestDictationEdit(source, [], "en", range("", "loadUser"))).toBeNull();
});

it.each([
  ["今天", "很好", "天气", "今天天气很好"],
  ["天气", "", "Pan", "天气Pan"],
  ["", "Pan", "天氣", "天氣Pan"],
  ["「", "」", "メモリー", "「メモリー」"],
  ["（", "）", "テスト", "（テスト）"],
  ["“", "”", "hello", "“hello”"],
  ["한국어", "", "문장", "한국어 문장"],
  ["Résumé", "", "today", "Résumé today"],
])("fits %s|%s around %s", (left, right, spoken, result) => {
  const target = range(left, "", right);
  expect(insertTranscript(target, target.value, spoken)?.value).toBe(result);
  expect(insertTranscript(target, target.value, spoken, "review")?.value).toBe(result);
});
