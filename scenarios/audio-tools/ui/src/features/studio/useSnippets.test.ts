import { act, renderHook } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";
import { SNIPPETS_KEY, useSnippets } from "./useSnippets";

const entry = { phrase: "my sign off", text: "Thanks,\nSam" };
afterEach(() => localStorage.removeItem(SNIPPETS_KEY));

function setup() {
  const { result } = renderHook(useSnippets);
  act(() => result.current.save([entry]));
  act(() => result.current.setArmed(true));
  act(() => result.current.begin(false));
  return result;
}

it("consumes an expansion once and never expands passive dictation", () => {
  const r = setup();
  expect(r.current.armed).toBe(false);
  expect(r.current.expand("My sign off.")).toBe(entry.text);
  expect(r.current.expand("My sign off.")).toBeNull();
  act(() => r.current.setArmed(true));
  act(() => r.current.begin(true));
  expect(r.current.expand(entry.phrase)).toBeNull();
});

it("retains literal speech after a review, mismatch, or revocation", () => {
  const r = setup();
  r.current.cancel();
  expect(r.current.expand(entry.phrase)).toBeNull();
  act(() => r.current.setArmed(true));
  act(() => r.current.begin(false));
  expect(r.current.expand("Wrong")).toBeNull();
  expect(r.current.expand(entry.phrase)).toBeNull();
  act(() => r.current.setArmed(true));
  act(() => r.current.begin(false));
  act(() => r.current.save([]));
  expect(r.current.expand(entry.phrase)).toBeNull();
  expect(localStorage.getItem(SNIPPETS_KEY)).toBeNull();
});

it("does not expand or overwrite snippets changed by another tab", () => {
  const r = setup();
  const next = JSON.stringify([{ ...entry, text: "Changed" }]);
  localStorage.setItem(SNIPPETS_KEY, next);
  expect(r.current.expand(entry.phrase)).toBeNull();
  expect(() => r.current.save([])).toThrow("storage");
  expect(localStorage.getItem(SNIPPETS_KEY)).toBe(next);
});

it("keeps unreadable storage intact", () => {
  localStorage.setItem(SNIPPETS_KEY, "{");
  const { result } = renderHook(useSnippets);
  expect(result.current.available).toBe(false);
  expect(() => result.current.save([entry])).toThrow();
  expect(localStorage.getItem(SNIPPETS_KEY)).toBe("{");
});
