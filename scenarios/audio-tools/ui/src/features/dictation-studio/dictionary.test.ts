import { applyDictationEdit, dictionaryPrompt, suggestDictionaryEdit } from "@vrooli/audio-capture-browser";
import { describe, expect, it, vi } from "vitest";
import { appendPronunciation, dictionaryTerms, mergeDictionary } from "./dictionary";

function file(bytes: Uint8Array | string): File {
  const data = typeof bytes === "string" ? new TextEncoder().encode(bytes) : bytes;
  return { size: data.byteLength, arrayBuffer: vi.fn(() => Promise.resolve(data.buffer)) } as unknown as File;
}

describe("dictionary exchange", () => {
  it("merges canonically equivalent words while preserving case and order", async () => {
    const merged = await mergeDictionary("Café\nREST", file("\ufeffCafe\u0301\r\nrest\r Pan  Home  \n東京"));
    expect(merged).toBe("Café\nREST\nrest\nPan Home\n東京");
    expect(dictionaryTerms(merged).join("\n")).toBe(merged);
  });
  it.each(["\n  ", "prefix\0suffix", new Uint8Array([0xc3]), "x".repeat(512)])("rejects invalid imports atomically", async data => {
    await expect(mergeDictionary("keep", file(data))).rejects.toThrow();
  });
  it("rejects large files before allocating their contents", async () => {
    const oversized = file("x".repeat(2049));
    await expect(mergeDictionary("", oversized)).rejects.toThrow();
    expect(vi.spyOn(oversized, "arrayBuffer")).not.toHaveBeenCalled();
  });
});

it.each([
  ["Vroo Lee", "Vrooli"], ["eye oh ess", "iOS"], ["Joe", "Jo"], ["Mary Jane", "Mary-Jane"], ["ايمان", "إيمان"],
  ["node jay ess", "Node.js"], ["C plus plus", "C++"], ["oh auth two", "OAuth2"],
])("prepares a review-only pronunciation for %s", (heard, preferred) => {
  const changed = appendPronunciation("Pan", heard, preferred)!;
  const terms = dictionaryTerms(changed);
  expect(dictionaryPrompt(terms)).toBe("Pan.");
  const source = "Ask " + heard + ".";
  const edit = suggestDictionaryEdit(source, terms)!;
  expect(applyDictationEdit(source, edit, terms)).toBe("Ask " + preferred + ".");
  expect(applyDictationEdit(source, edit, ["Pan"])).toBeNull();
});

it.each([
  ["Joe", "Joe", "Jo"], ["Joe -> Jo", "Joe", "Jo"], ["Joe -> Jo", "Joe", "Joey"],
  ["", "Joe", "Joe"], ["", "Joe", "15"], ["", "Joe", "a\nb"], ["", "a", "b"], ["", "Joe", "Jo → Joanne"],
  ["x".repeat(509), "Joe", "Jo"],
  ["", "node jay ess", "https://node.js"], ["", "config", "../.env"], ["", "count", "12.5"],
])("rejects conflicting, invalid or oversized pairs in %s", (current, heard, preferred) => {
  expect(appendPronunciation(current, heard, preferred)).toBeNull();
});
