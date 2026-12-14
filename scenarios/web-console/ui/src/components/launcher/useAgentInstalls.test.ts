import { act, renderHook } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import type { InstallOutcome } from "../../api/capabilities";
import { useAgentInstalls } from "./useAgentInstalls";

afterEach(() => { vi.useRealTimers(); });

it("keeps concurrent installs of the same agent separate across machines and deduplicates repeated clicks", async () => {
  const finish: Array<(value: InstallOutcome) => void> = [];
  const install = () => new Promise<InstallOutcome>((resolve) => finish.push(resolve));
  const { result, rerender } = renderHook((target) => useAgentInstalls(target, install, ""), { initialProps: "local" });
  const start = () => act(() => { void result.current.startInstall("codex"); });
  start();
  rerender("remote");
  expect(result.current.installing).toEqual([]);
  start();
  rerender("local");
  expect(result.current.installing).toEqual(["codex"]);
  start();
  expect(finish).toHaveLength(2);
  rerender("remote");
  await act(async () => finish[0]!({ status: "failed", message: "local only" }));
  expect(result.current.installing).toEqual(["codex"]);
  expect(result.current.outcomes).toEqual({});
  await act(async () => finish[1]!({ status: "installed" }));
  expect(result.current.outcomes.codex?.status).toBe("installed");
  rerender("local");
  expect(result.current.outcomes.codex?.message).toBe("local only");
});

it("retains a retry confirmation for its own full interval", async () => {
  vi.useFakeTimers();
  const success = { status: "installed" } as const;
  const { result } = renderHook(() => useAgentInstalls("local", async () => success, ""));
  await act(() => result.current.startInstall("codex"));
  act(() => { vi.advanceTimersByTime(3000); });
  await act(() => result.current.startInstall("codex"));
  act(() => { vi.advanceTimersByTime(3000); });
  expect(result.current.outcomes.codex).toEqual(success);
  act(() => { vi.advanceTimersByTime(3000); });
  expect(result.current.outcomes).toEqual({});
});

it("discards a late unconfirmed verdict when the probe already verified installation", async () => {
  const { result } = renderHook(() => useAgentInstalls("local", async () => ({ status: "unconfirmed" }), "codex"));
  await act(() => result.current.startInstall("codex"));
  expect(result.current.outcomes).toEqual({});
});
