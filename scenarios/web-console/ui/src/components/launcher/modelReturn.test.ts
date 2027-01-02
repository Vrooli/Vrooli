import { renderHook, waitFor } from "@testing-library/react";
import { useModelReturn } from "./useModelReturn";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createElement } from "react";
import { webcrypto } from "node:crypto";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { clearReturn, loadReturn, saveReturn } from "./modelReturn";

const draft = { choice: JSON.stringify(["local", "atlas"]), tuning: { effort: "high", contextLimit: null } };

beforeEach(() => {
  localStorage.clear();
  vi.stubGlobal("crypto", webcrypto);
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
  localStorage.clear();
});

it("binds drafts to a workspace without saving its session ID, directory or command", async () => {
  const record = await saveReturn("terminal-owner", "/private/project my-command", "local", draft, true);
  expect(record).not.toMatch(/terminal-owner|private|my-command/);
  expect(await loadReturn("other-workspace")).toBeUndefined();
  expect((await loadReturn("terminal-owner"))?.saved).toMatchObject({ draft, options: true });
  clearReturn(record);
  expect(localStorage.length).toBe(0);
});

it("discards expired records and does not clear a newer visit from another tab", async () => {
  vi.useFakeTimers();
  const older = await saveReturn("one", "context", "local", draft, false);
  await saveReturn("two", "context", "remote", draft, true);
  clearReturn(older);
  expect(await loadReturn("two")).toBeDefined();
  vi.advanceTimersByTime(300_000);
  expect(await loadReturn("two")).toBeUndefined();
  expect(localStorage.length).toBe(0);
});

it("ignores corrupted data, invalid effort and unavailable storage", async () => {
  const record = await saveReturn("one", "context", "local", draft, false);
  const key = localStorage.key(0) ?? "";
  for (const bad of ["{", record.replace('"high"', '["high"]'), record.replace('atlas', 'a'.repeat(5000))]) {
    localStorage.setItem(key, bad);
    expect(await loadReturn("one")).toBeUndefined();
    expect(localStorage.length).toBe(0);
  }
  vi.stubGlobal("localStorage", { getItem: () => { throw new Error("disabled"); } });
  expect(await loadReturn("one")).toBeUndefined();
});

it.each(["project", "workspace", "target", "none"])("checks the original launch context before restoring (%s changed)", async changed => {
  const client = new QueryClient();
  const reopen = vi.fn();
  const restore = vi.fn();
  const reload = vi.fn();
  const targets = [{ id: "local", kind: "local" as const, label: "This machine", available: true, state: "dispatchable" as const }];
  await saveReturn("one", "project", changed === "target" ? "remote" : "local", draft, true);
  const options = { workspace: changed === "workspace" ? "two" : "one", context: changed === "project" ? "new" : "project",
    targets, reopen, restore, reload, ready: true };
  const view = renderHook(({open, settingsOpen}) => useModelReturn({...options, open, settingsOpen}), {
    initialProps: {open: false, settingsOpen: false},
    wrapper: ({children}) => createElement(QueryClientProvider, {client}, children),
  });
  if (changed === "workspace" || changed === "target") {
    await loadReturn("one");
    expect(reopen).not.toHaveBeenCalled();
  } else {
    await waitFor(() => expect(reopen).toHaveBeenCalledOnce());
    view.rerender({ open: true, settingsOpen: true });
    expect(restore).not.toHaveBeenCalled();
    view.rerender({ open: true, settingsOpen: false });
    await waitFor(() => expect(view.result.current.recovering).toBe(false));
    expect(reload).toHaveBeenCalledOnce();
    expect(await loadReturn("one")).toBeUndefined();
  }
  if (changed === "none") expect(restore).toHaveBeenCalledWith(draft, true);
  else expect(restore).not.toHaveBeenCalled();
  view.unmount();
});
