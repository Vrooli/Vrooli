import { act, renderHook } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";
import { SNIPPETS_KEY, useSnippets } from "./useSnippets";

const entry = { phrase: "my sign off", text: "Thanks,\nSam" };
afterEach(() => localStorage.removeItem(SNIPPETS_KEY));

async function setup() {
  const { result } = renderHook(useSnippets);
  await act(() => result.current.save([entry]));
  act(() => result.current.setArmed(true));
  act(() => result.current.begin(false));
  return result;
}

it("consumes an expansion once and never expands passive dictation", async () => {
  const r = await setup();
  expect(r.current.armed).toBe(false);
  expect(r.current.expand("My sign off.")).toBe(entry.text);
  expect(r.current.expand("My sign off.")).toBeNull();
  act(() => r.current.setArmed(true));
  act(() => r.current.begin(true));
  expect(r.current.expand(entry.phrase)).toBeNull();
});

it("retains literal speech after a review, mismatch, or revocation", async () => {
  const r = await setup();
  r.current.cancel();
  expect(r.current.expand(entry.phrase)).toBeNull();
  act(() => r.current.setArmed(true));
  act(() => r.current.begin(false));
  expect(r.current.expand("Wrong")).toBeNull();
  expect(r.current.expand(entry.phrase)).toBeNull();
  act(() => r.current.setArmed(true));
  act(() => r.current.begin(false));
  await act(() => r.current.save([], entry));
  expect(r.current.expand(entry.phrase)).toBeNull();
  expect(localStorage.getItem(SNIPPETS_KEY)).toBeNull();
});

it("does not expand or overwrite snippets changed by another tab", async () => {
  const r = await setup();
  const next = JSON.stringify([{ ...entry, text: "Changed" }]);
  localStorage.setItem(SNIPPETS_KEY, next);
  expect(r.current.expand(entry.phrase)).toBeNull();
  await act(async () => {
    await expect(r.current.save([], entry)).rejects.toThrow("storage");
  });
  expect(localStorage.getItem(SNIPPETS_KEY)).toBe(next);
});

it("keeps unreadable storage intact", async () => {
  localStorage.setItem(SNIPPETS_KEY, "{");
  const { result } = renderHook(useSnippets);
  expect(result.current.available).toBe(false);
  await expect(result.current.save([entry])).rejects.toThrow();
  expect(localStorage.getItem(SNIPPETS_KEY)).toBe("{");
});

it("checks the latest library after waiting for another writer", async () => {
  const r = await setup();
  let release!: () => void;
  const pending = new Promise<void>(resolve => { release = resolve; });
  const previous = Object.getOwnPropertyDescriptor(navigator, "locks");
  Object.defineProperty(navigator, "locks", { configurable: true, value: {
    request(key: string, commit: () => void) {
      expect(key).toBe(SNIPPETS_KEY);
      return pending.then(commit);
    },
  } });
  try {
    await act(async () => {
      const canLeave = () => window.dispatchEvent(new Event("beforeunload", { cancelable: true }));
      const saving = r.current.save([], entry);
      expect(canLeave()).toBe(false);
      expect(localStorage.getItem(SNIPPETS_KEY)).toBe(JSON.stringify([entry]));
      const changed = JSON.stringify([{ ...entry, text: "Another writer" }]);
      localStorage.setItem(SNIPPETS_KEY, changed);
      release();
      await expect(saving).rejects.toThrow("storage");
      expect(canLeave()).toBe(true);
      expect(localStorage.getItem(SNIPPETS_KEY)).toBe(changed);
    });
  } finally {
    if (previous) Object.defineProperty(navigator, "locks", previous);
    else Reflect.deleteProperty(navigator, "locks");
  }
});

it("rejects the whole batch if a concurrent addition conflicts", async () => {
  const { result } = renderHook(useSnippets);
  const saved = JSON.stringify([entry]);
  localStorage.setItem(SNIPPETS_KEY, saved);
  await expect(result.current.save([
    { phrase: "new", text: "more" }, { ...entry, text: "replacement" },
  ])).rejects.toThrow("duplicate");
  expect(localStorage.getItem(SNIPPETS_KEY)).toBe(saved);
});
