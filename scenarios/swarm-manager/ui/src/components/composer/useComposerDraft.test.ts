import { act, renderHook } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { useComposerDraft } from "./useComposerDraft";

const key = "draft-ownership-test";
afterEach(() => {
  vi.restoreAllMocks();
  vi.useRealTimers();
  localStorage.removeItem(key);
});

it("ignores a transcript callback retained after the owner unmounts", () => {
  vi.useFakeTimers();
  const first = renderHook(() => useComposerDraft(key));
  const late = first.result.current.change;
  first.unmount();
  localStorage.setItem(key, "Next visit");
  act(() => {
    late("Old recording");
    vi.advanceTimersByTime(500);
  });
  expect(localStorage.getItem(key)).toBe("Next visit");
});

it("keeps a staged draft until acknowledgement and never recreates it on close", () => {
  const view = renderHook(() => useComposerDraft(key));
  act(() => view.result.current.change("  exact words  "));
  let acknowledge!: () => void;
  act(() => { acknowledge = view.result.current.stage(); });
  expect(view.result.current.value).toBe("");
  expect(localStorage.getItem(key)).toBe("  exact words  ");
  window.dispatchEvent(new Event("pagehide"));
  expect(localStorage.getItem(key)).toBe("  exact words  ");
  acknowledge();
  view.unmount();
  expect(localStorage.getItem(key)).toBeNull();
});

it("retries a failed autosave on departure", () => {
  vi.useFakeTimers();
  const view = renderHook(() => useComposerDraft(key));
  vi.spyOn(Storage.prototype, "setItem").mockImplementationOnce(() => { throw new Error("quota"); });
  act(() => {
    view.result.current.change("Unsaved");
    vi.advanceTimersByTime(500);
  });
  expect(localStorage.getItem(key)).toBeNull();
  view.unmount();
  expect(localStorage.getItem(key)).toBe("Unsaved");
});
