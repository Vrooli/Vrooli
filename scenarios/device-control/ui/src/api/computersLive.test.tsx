import { isRosterWatch, requestPath } from "../test-utils/mocks/roster";
import { transferableAbortController } from "node:util";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { setOperatorScope } from "../app/operator";
import { computerRefreshInterval, computersKey, useComputers, windowsSharingIssue } from "./surfaces";

const laptop = { id: "windows-laptop", name: "Windows Laptop", os: "windows", online: true };
const host = (overrides: Record<string, unknown> = {}) => ({
  ...laptop,
  readiness: "ready",
  screen: { available: true, state: "ready" },
  can_view: true,
  can_control: true,
  ...overrides,
});

interface WatchCall {
  fail(status: number): void;
  succeed(): void;
}

function queryClient() {
  return new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  });
}

function wrapper(client: QueryClient) {
  return function Providers({ children }: { children: ReactNode }) {
    return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  };
}

function installFixture() {
  let roster: "ok" | "denied" | "pending" = "ok";
  let pendingResolve: ((response: Response) => void) | undefined;
  let rosterCalls = 0;
  const watchCalls: WatchCall[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((target: string, init: RequestInit = {}) => {
      const path = requestPath(target);
      if (isRosterWatch(target, init.method)) {
        return new Promise<Response>((resolve, reject) => {
          let settled = false;
          const signal = init.signal;
          const abort = () => {
            if (settled) return;
            settled = true;
            reject(new DOMException("Aborted", "AbortError"));
          };
          if (signal?.aborted) abort();
          else signal?.addEventListener("abort", abort, { once: true });
          watchCalls.push({
            fail(status) {
              if (settled) return;
              settled = true;
              resolve(new Response(null, { status }));
            },
            succeed() {
              if (settled) return;
              settled = true;
              resolve(Response.json({ cursor: "c1" }));
            },
          });
        });
      }
      if (path !== "/surfaces/desktop/computers") throw new Error("Unexpected route " + path);
      rosterCalls += 1;
      if (roster === "pending") {
        return new Promise<Response>((resolve) => {
          pendingResolve = resolve;
        });
      }
      if (roster === "denied") {
        return Promise.resolve(Response.json({ code: "owner_required" }, { status: 403 }));
      }
      return Promise.resolve(
        Response.json({ computers: [host()], origin: "http://localhost:31007" }),
      );
    }),
  );
  return {
    get rosterCalls() {
      return rosterCalls;
    },
    watchCalls,
    setRoster(next: "ok" | "denied" | "pending") {
      roster = next;
    },
    resolvePending(response: Response) {
      pendingResolve?.(response);
    },
  };
}

async function nextWatch(fixture: ReturnType<typeof installFixture>, index: number) {
  await waitFor(() => expect(fixture.watchCalls).toHaveLength(index + 1));
  const call = fixture.watchCalls[index];
  if (!call) throw new Error("Missing watch call");
  return call;
}

describe("live desktop readiness", () => {
  it("checks an open Windows prompt without polling stable, unavailable or hidden screens", () => {
    const check = host({
      readiness: "setup_needed",
      screen: { available: false, state: "setup_needed" },
      can_view: false,
      can_control: false,
      reason: "companion_probe_failed",
      recovery: "open_companion_in_windows_login",
    });
    const roster = { computers: [check] };
    expect(computerRefreshInterval(true, true, roster)).toBe(16000);
    const localFailure = { ...check, reason: "windows_companion_listener_failed" };
    expect(windowsSharingIssue(localFailure)).toBe("windowsSharingConnection");
    expect(windowsSharingIssue({ ...check, reason: "windows_sharing_not_approved" })).toBe("windowsSharingOff");
    expect(windowsSharingIssue({ ...check, reason: "windows_companion_stopped" })).toBe("windowsSharingStopped");
    expect(windowsSharingIssue({ ...check, recovery: "approve_on_windows_then_refresh" })).toBe("windowsSharingCheck");
    expect(computerRefreshInterval(true, true, { computers: [localFailure] })).toBe(false);
    expect(computerRefreshInterval(false, true, roster)).toBe(false);
    expect(computerRefreshInterval(true, true, { ...roster, unavailable: true })).toBe(false);
    expect(computerRefreshInterval(true, true, { computers: [host()] })).toBe(false);
    expect(computerRefreshInterval(true, true, { computers: [{ ...check, online: false }] })).toBe(false);
    expect(computerRefreshInterval(true, true, { computers: [{ ...check, reason: "probe_pending" }] })).toBe(1500);
    expect(computerRefreshInterval(true, false, { computers: [host()] })).toBe(15000);
  });
});

describe("useComputers live denial", () => {
  beforeEach(() => {
    vi.stubGlobal("AbortController", transferableAbortController().constructor);
  });
  afterEach(() => {
    vi.useRealTimers();
    cleanup();
    act(() => setOperatorScope(null));
    vi.unstubAllGlobals();
  });

  it.each([401, 403])(
    "discards cached computers immediately on watch %i even while the list re-read is pending",
    async (status) => {
      const fixture = installFixture();
      const client = queryClient();
      const view = renderHook(() => useComputers(), { wrapper: wrapper(client) });
      await waitFor(() => expect(view.result.current.data?.computers).toHaveLength(1));
      const watch = await nextWatch(fixture, 0);

      fixture.setRoster("pending");
      await act(async () => {
        watch.fail(status);
        await Promise.resolve();
      });

      await waitFor(() => expect(fixture.rosterCalls).toBe(2));
      await waitFor(() => expect(view.result.current.data).toBeUndefined());
      expect(client.getQueryData(computersKey)).toBeUndefined();
      expect(view.result.current.isPending).toBe(true);

      await act(async () => {
        fixture.resolvePending(
          Response.json({ computers: [host()], origin: "http://localhost:31007" }),
        );
        await Promise.resolve();
      });
      await waitFor(() => expect(view.result.current.data?.computers).toHaveLength(1));
      expect(fixture.watchCalls).toHaveLength(1);
      view.unmount();
    },
  );

  it("removes stale computers when the watch and list both deny without a rejection loop", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const fixture = installFixture();
    const client = queryClient();
    const view = renderHook(() => useComputers(), { wrapper: wrapper(client) });
    await waitFor(() => expect(view.result.current.data?.computers).toHaveLength(1));
    const watch = await nextWatch(fixture, 0);

    fixture.setRoster("denied");
    await act(async () => {
      watch.fail(403);
      await Promise.resolve();
    });

    await waitFor(() => expect(fixture.rosterCalls).toBe(2));
    await waitFor(() => expect(view.result.current.data).toBeUndefined());
    expect(client.getQueryData(computersKey)).toBeUndefined();
    expect(view.result.current.isError).toBe(true);

    await act(async () => {
      await vi.advanceTimersByTimeAsync(1000);
    });
    expect(fixture.watchCalls).toHaveLength(1);
    expect(fixture.rosterCalls).toBe(2);
    view.unmount();
  });

  it("keeps an authorized list usable when only the watch is denied and preserves ordinary polling", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const fixture = installFixture();
    const client = queryClient();
    const view = renderHook(() => useComputers(), { wrapper: wrapper(client) });
    await waitFor(() => expect(view.result.current.data?.computers).toHaveLength(1));
    const watch = await nextWatch(fixture, 0);

    await act(async () => {
      watch.fail(403);
      await Promise.resolve();
    });

    await waitFor(() => expect(fixture.rosterCalls).toBe(2));
    await waitFor(() => expect(view.result.current.data?.computers).toHaveLength(1));
    expect(view.result.current.data?.computers[0]?.name).toBe(laptop.name);
    expect(fixture.watchCalls).toHaveLength(1);

    await act(async () => {
      await vi.advanceTimersByTimeAsync(15000);
    });
    await waitFor(() => expect(fixture.rosterCalls).toBe(3));
    expect(fixture.watchCalls).toHaveLength(1);
    expect(client.getQueryData<{ computers: unknown[] }>(computersKey)?.computers).toHaveLength(1);
    view.unmount();
  });

  it("suppresses polling while live and falls back after the watch is denied", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const fixture = installFixture();
    const client = queryClient();
    const view = renderHook(() => useComputers(), { wrapper: wrapper(client) });
    await waitFor(() => expect(view.result.current.data?.computers).toHaveLength(1));
    const first = await nextWatch(fixture, 0);

    await act(async () => {
      first.succeed();
      await Promise.resolve();
    });
    await waitFor(() => expect(fixture.rosterCalls).toBe(2));
    const liveWatch = await nextWatch(fixture, 1);

    await act(async () => {
      await vi.advanceTimersByTimeAsync(15000);
    });
    expect(fixture.rosterCalls).toBe(2);

    await act(async () => {
      liveWatch.fail(403);
      await Promise.resolve();
    });
    await waitFor(() => expect(fixture.rosterCalls).toBe(3));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(15000);
    });
    await waitFor(() => expect(fixture.rosterCalls).toBe(4));
    expect(fixture.watchCalls).toHaveLength(2);
    view.unmount();
  });
});
