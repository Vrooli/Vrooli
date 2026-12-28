import { it, expect } from "vitest";
import { resolveSnippet, validateSnippets } from "./dictationSnippets";
import { insertTranscript } from "./transcriptBuffer";

const entries = validateSnippets([{phrase:"My sign off", text:"Thanks,\r\nSam"}]);
it.each(["my sign off", "MY SIGN OFF.", "My  sign off!"])("requires explicit expansion for %s", spoken => {
  expect(resolveSnippet(spoken, entries, "expand")).toBe("Thanks,\nSam");
  expect(resolveSnippet(spoken, entries, "literal")).toBe(spoken);
});
it.each(["my sign on", "my sign off?", "I said my sign off", "“my sign off”", "my\nsign off", "my sign off now"])("preserves %s", spoken => {
  expect(resolveSnippet(spoken, entries, "expand")).toBe(spoken);
});
it("refuses ambiguous or malformed entries", () => {
  expect(() => validateSnippets([...entries, {phrase:"my sign off.", text:"different"}])).toThrow("duplicate");
  expect(resolveSnippet("my sign off", entries.concat(entries), "expand")).toBe("my sign off");
  for (const rows of [null, {}, [{}], [{phrase:"...",text:"x"}], [{phrase:"test",text:" "}]]){
    expect(()=>validateSnippets(rows)).toThrow("invalid");
  }
});
it("keeps template text literal, including layout and trailing punctuation", () => {
  const body = "  <em>$1</em>\n  my sign off\n";
  const rows = validateSnippets([...entries, {phrase:"Café",text:body}]);
  const text = resolveSnippet("Cafe\u0301", rows, "expand");
  expect(insertTranscript({value:"x.",start:0,end:1},"x.",text,"literal")).toEqual({value:body+".",caret:body.length});
});
