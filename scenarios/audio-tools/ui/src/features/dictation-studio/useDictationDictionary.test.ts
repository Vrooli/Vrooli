import { suggestDictationEdit } from "@vrooli/audio-capture-browser";
import { act, renderHook } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { DICTIONARY_KEY, useDictationDictionary } from "./useDictationDictionary";

afterEach(() => {
  vi.restoreAllMocks();
  localStorage.removeItem(DICTIONARY_KEY);
});

function setup() {
  const { result } = renderHook(useDictationDictionary);
  act(() => result.current.change("Vrooli\nVrooli\nPan  Home"));
  return result;
}

it("only persists on request and shares changes with another mounted recorder", () => {
  const r = setup();
  const peer = renderHook(useDictationDictionary).result;
  expect(localStorage.getItem(DICTIONARY_KEY)).toBeNull();
  expect(peer.current.prompt()).toBeUndefined();
  act(() => r.current.save());
  expect(peer.current.prompt()).toBe("Vrooli, Pan Home.");
  expect(r.current.dirty).toBe(false);
  act(() => r.current.change("Private unsaved terms"));
  act(() => r.current.toggle(false));
  expect(peer.current.prompt()).toBeUndefined();
  expect(r.current.value).toBe("Private unsaved terms");
  expect(localStorage.getItem(DICTIONARY_KEY)).not.toContain("Private");
  const reload = renderHook(useDictationDictionary).result;
  expect(reload.current.enabled).toBe(false);
  act(() => reload.current.toggle(true));
  expect(peer.current.prompt()).toBe("Vrooli, Pan Home.");
  act(() => reload.current.clear());
  expect(localStorage.getItem(DICTIONARY_KEY)).toBeNull();
  expect(peer.current.prompt()).toBeUndefined();
});

it("checks revocation before a delayed storage notification", () => {
  const r = setup();
  act(() => r.current.save());
  localStorage.removeItem(DICTIONARY_KEY);
  expect(r.current.prompt()).toBeUndefined();
  act(() => r.current.save());
  expect(localStorage.getItem(DICTIONARY_KEY)).toBeNull();
  act(() => { window.dispatchEvent(new StorageEvent("storage", { key: DICTIONARY_KEY })); });
  expect(r.current.value).toBe("");
});

it("keeps unsaved terms usable when storage fails", () => {
  const r = setup();
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {throw new Error("quota");});
  act(() => r.current.save());
  expect(r.current.stored).toBe(false);
  expect(r.current.failed).toBe(true);
  expect(r.current.prompt()).toBe("Vrooli, Pan Home.");
});

it.each(["{", "null", JSON.stringify({value:"x".repeat(513),enabled:true}),
  JSON.stringify({value:"secret",enabled:"true"})])("does not use malformed storage", raw => {
  localStorage.setItem(DICTIONARY_KEY, raw);
  const r = renderHook(useDictationDictionary).result;
  expect(r.current.unavailable).toBe(true);
  expect(r.current.prompt()).toBeUndefined();
  expect(localStorage.getItem(DICTIONARY_KEY)).toBe(raw);
});

it("invalidates temporary terms immediately if another tab saves a paused dictionary", () => {
  const r = setup();
  localStorage.setItem(DICTIONARY_KEY, JSON.stringify({ value: "Other", enabled: false }));
  expect(r.current.activeTerms()).toEqual([]);
  expect(r.current.prompt()).toBeUndefined();
  act(() => { window.dispatchEvent(new StorageEvent("storage", { key: DICTIONARY_KEY })); });
  expect(r.current.value).toBe("Other");
  expect(r.current.enabled).toBe(false);
});

it("keeps review-only spellings out of recognition hints across save and reload", () => {
  const r = setup();
  act(() => r.current.change("Ana -> Anna\nMay → Mae"));
  expect(r.current.prompt()).toBeUndefined();
  act(() => r.current.change("Ana -> Anna\nMay → Mae\nGitHub\nUnfinished ->"));
  expect(r.current.prompt()).toBe("GitHub.");
  act(() => r.current.save());
  const peer = renderHook(useDictationDictionary).result;
  expect(peer.current.prompt()).toBe("GitHub.");
  expect(peer.current.activeTerms()).toContain("Ana -> Anna");
  act(() => r.current.toggle(false));
  expect(peer.current.activeTerms()).toEqual([]);
});

it("pauses the current list when deletion fails and lets the user retry", () => {
  const r = setup();
  act(() => r.current.save());
  act(() => r.current.change("Temporary"));
  const remove = vi.spyOn(Storage.prototype, "removeItem").mockImplementationOnce(() => { throw new Error("blocked"); });
  act(() => r.current.clear());
  expect(r.current.failed).toBe(true);
  expect(r.current.value).toBe("Temporary");
  expect(r.current.enabled).toBe(false);
  expect(r.current.activeTerms()).toEqual([]);
  expect(r.current.prompt()).toBeUndefined();
  expect(localStorage.getItem(DICTIONARY_KEY)).toContain("Vrooli");
  remove.mockRestore();
  act(() => r.current.clear());
  expect(localStorage.getItem(DICTIONARY_KEY)).toBeNull();
  expect(r.current.failed).toBe(false);
  expect(r.current.value).toBe("");
});

it("does not delete a replacement written before the storage notification", () => {
  localStorage.setItem(DICTIONARY_KEY, "{");
  const r = renderHook(useDictationDictionary).result;
  const replacement = JSON.stringify({ value: "Updated", enabled: false });
  localStorage.setItem(DICTIONARY_KEY, replacement);
  act(() => r.current.clear());
  expect(localStorage.getItem(DICTIONARY_KEY)).toBe(replacement);
  expect(r.current.value).toBe("Updated");
  expect(r.current.enabled).toBe(false);
  expect(r.current.prompt()).toBeUndefined();
});

it("dismisses a failed temporary save when clearing local edits", () => {
  const r = setup();
  vi.spyOn(Storage.prototype, "setItem").mockImplementationOnce(() => { throw new Error("quota"); });
  act(() => r.current.save());
  act(() => r.current.clear());
  expect(r.current.failed).toBe(false);
  expect(r.current.prompt()).toBeUndefined();
});

const pair = "Install NOVA → Install Nova";
const spelling = suggestDictationEdit("Install NOVA.", [pair])!;

it("adds one spelling to the saved and temporary lists without copying other changes between them", () => {
  const r = setup();
  act(() => r.current.save());
  act(() => r.current.change("Private"));
  act(() => { expect(r.current.spellingSaver(spelling)?.()).toBe(true); });
  expect(r.current.value).toBe("Private\n" + pair);
  expect(r.current.prompt()).toBe("Private.");
  expect(r.current.dirty).toBe(true);
  expect(JSON.parse(localStorage.getItem(DICTIONARY_KEY)!).value).toBe("Vrooli\nVrooli\nPan  Home\n" + pair);
});

it.each(["Install NOVA → Install Other", "X".repeat(512)])("checks both lists for conflicts or overflow", value => {
  const r = setup();
  act(() => r.current.change(value));
  expect(r.current.spellingSaver(spelling)).toBeNull();
  act(() => r.current.save());
  act(() => r.current.change("Private"));
  expect(r.current.spellingSaver(spelling)).toBeNull();
});

it("respects pause and does not activate a failed spelling save", () => {
  const r = setup();
  act(() => r.current.toggle(false));
  expect(r.current.spellingSaver(spelling)).toBeNull();
  act(() => r.current.toggle(true));
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("quota"); });
  act(() => { expect(r.current.spellingSaver(spelling)?.()).toBe(false); });
  expect(r.current.failed).toBe(true);
  expect(r.current.value).not.toContain(pair);
  expect(localStorage.getItem(DICTIONARY_KEY)).toBeNull();
});

it("does not duplicate a temporary spelling when saving only that correction", () => {
  const r = setup();
  act(() => r.current.change("Temporary\n" + pair));
  act(() => { expect(r.current.spellingSaver(spelling)?.()).toBe(true); });
  expect(r.current.value).toBe("Temporary\n" + pair);
  expect(localStorage.getItem(DICTIONARY_KEY)).toBe(JSON.stringify({ value: pair, enabled: true }));
  expect(r.current.dirty).toBe(true);
});

it("rejects a control character without losing the previous saved list", () => {
  const r = setup();
  act(() => r.current.save());
  const previous = localStorage.getItem(DICTIONARY_KEY);
  act(() => r.current.change("Pasted\u0000text"));
  act(() => r.current.save());
  expect(r.current.failed).toBe(true);
  expect(localStorage.getItem(DICTIONARY_KEY)).toBe(previous);
  act(() => r.current.revert());
  expect(r.current.failed).toBe(false);
  expect(r.current.prompt()).toBe("Vrooli, Pan Home.");
});
