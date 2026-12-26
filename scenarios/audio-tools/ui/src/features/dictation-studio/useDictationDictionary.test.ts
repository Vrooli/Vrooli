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
  act(() => window.dispatchEvent(new StorageEvent("storage", {key: DICTIONARY_KEY})));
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
  act(() => window.dispatchEvent(new StorageEvent("storage", { key: DICTIONARY_KEY })));
  expect(r.current.value).toBe("Other");
  expect(r.current.enabled).toBe(false);
});
