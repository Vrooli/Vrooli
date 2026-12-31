import { afterEach, expect, it, vi } from "vitest";
import { loadEditor, openEditor } from "./startup";
import { ManualShell } from "./ManualShell";

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  document.body.replaceChildren();
});

it("keeps loading status accessible when navigation depends on a pending editor", async () => {
  ManualShell(document.body);
  let finish: () => void = () => {};
  const task = openEditor(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
  );
  expect(document.body.inert).not.toBe(true);
  expect(document.querySelector("header")?.inert).toBe(true);
  expect(document.querySelector("main")).toHaveAttribute("aria-busy", "true");
  finish();
  await task;
  expect(document.querySelector("header")?.inert).toBe(false);
  expect(document.querySelector("main")).not.toHaveAttribute("aria-busy");
});

it("recovers from a stalled asset without opening the workspace on late completion", async () => {
  vi.useFakeTimers();
  ManualShell(document.body);
  const open = vi.fn();
  vi.spyOn(console, "error").mockImplementation(() => {});
  let finish: () => void = () => {};
  const asset = new Promise<void>((resolve) => {
    finish = resolve;
  });
  const task = openEditor(() => loadEditor(asset, 3000).then(open));
  await vi.advanceTimersByTimeAsync(3000);
  await task;
  const retry = document.querySelector("main [role=alert] button");
  expect(retry).toHaveFocus();
  finish();
  await vi.runAllTimersAsync();
  expect(open).not.toHaveBeenCalled();
  expect(document.querySelector("header")?.inert).toBe(true);
});
