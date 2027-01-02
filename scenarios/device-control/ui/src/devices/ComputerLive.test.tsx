import { isRosterWatch, requestPath } from "../test-utils/mocks/roster";
import { TextDecoder, transferableAbortController } from "node:util";
import { QueryClient, onlineManager } from "@tanstack/react-query";
import { act, cleanup, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { AppRouter } from "../app/routes";
import { setOperatorScope } from "../app/operator";
import { selectors } from "../consts/selectors";
import { setLocale } from "../i18n";
import { renderWithProviders } from "../test-utils";

const laptop = { id: "windows-laptop", name: "Windows Laptop", os: "windows", online: true };
const host = (overrides: Record<string, unknown> = {}) => ({
  ...laptop,
  readiness: "ready",
  screen: { available: true, state: "ready" },
  can_view: true,
  can_control: true,
  ...overrides,
});


interface Call {
  method: string;
  path: string;
  headers: Headers;
  init: RequestInit;
}

interface WatchCall {
  after: string;
  method: string;
  headers: Headers;
  init: RequestInit;
  aborted: boolean;
  respond(cursor: string): void;
  fail(status: number): void;
  reject(error: Error): void;
}

function watchResponse(cursor: string) {
  return Response.json({ cursor });
}

function requestAfter(body: RequestInit["body"]): string {
  let text: string;
  if (typeof body === "string") {
    text = body;
  } else if (ArrayBuffer.isView(body)) {
    text = new TextDecoder().decode(new Uint8Array(body.buffer, body.byteOffset, body.byteLength));
  } else if (body instanceof ArrayBuffer) {
    text = new TextDecoder().decode(new Uint8Array(body));
  } else {
    throw new Error("Expected a JSON Connect request");
  }
  const parsed = JSON.parse(text) as { after?: string };
  return parsed.after ?? "";
}

function liveVisit(initial: unknown[] = [], options: { url?: string; queryClient?: QueryClient } = {}) {
  let computers = initial;
  let rosterStatus = 200;
  const calls: Call[] = [];
  const watchCalls: WatchCall[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((target: string, init: RequestInit = {}) => {
      const path = requestPath(target);
      const headers = new Headers(init.headers);
      if (isRosterWatch(target, init.method)) {
        const after = requestAfter(init.body);
        return new Promise<Response>((resolve, reject) => {
          let settled = false;
          const call: WatchCall = {
            after,
            method: init.method ?? "POST",
            headers,
            init,
            aborted: false,
            respond(cursor) {
              if (settled) return;
              settled = true;
              resolve(watchResponse(cursor));
            },
            fail(status) {
              if (settled) return;
              settled = true;
              resolve(new Response(null, { status }));
            },
            reject(error) {
              if (settled) return;
              settled = true;
              reject(error);
            },
          };
          const signal = init.signal;
          if (signal) {
            const abort = () => {
              call.aborted = true;
              if (!settled) {
                settled = true;
                reject(new DOMException("Aborted", "AbortError"));
              }
            };
            if (signal.aborted) abort();
            else signal.addEventListener("abort", abort, { once: true });
          }
          watchCalls.push(call);
        });
      }
      const method = init.method ?? "GET";
      calls.push({ method, path, headers, init });
      if (path === "/surfaces") {
        return Promise.resolve(Response.json({ surfaces: [] }, { headers: { "X-Surface-Scope": "fixture" } }));
      }
      if (path === "/surfaces/desktop/computers") {
        if (rosterStatus !== 200) {
          return Promise.resolve(Response.json({ code: "owner_required" }, { status: rosterStatus }));
        }
        return Promise.resolve(
          Response.json({ computers, origin: "http://localhost:31007" }, { headers: { "X-Surface-Scope": "fixture" } }),
        );
      }
      throw new Error("Unexpected route " + path);
    }),
  );
  const view = renderWithProviders(<AppRouter initialEntries={[options.url ?? "/devices"]} />, {
    withoutRouter: true,
    queryClient: options.queryClient,
  });
  return {
    ...view,
    calls,
    watchCalls,
    setComputers(next: unknown[]) {
      computers = next;
    },
    setRosterStatus(status: number) {
      rosterStatus = status;
    },
    rosterCalls: () => calls.filter((call) => call.path === "/surfaces/desktop/computers").length,
    surfaceCalls: () => calls.filter((call) => call.path === "/surfaces").length,
  };
}

async function nextWatch(before: number) {
  await waitFor(() => expect(view.watchCalls.length).toBeGreaterThan(before));
  return view.watchCalls[before]!;
}

// Shared by each test's liveVisit result without threading a second return.
let view: ReturnType<typeof liveVisit>;

describe("linked computer live change feed", () => {
  beforeEach(async () => {
    vi.stubGlobal("AbortController", transferableAbortController().constructor);
    await setLocale("en");
  });
  afterEach(() => {
    vi.useRealTimers();
    cleanup();
    onlineManager.setOnline(true);
    window.dispatchEvent(new Event("online"));
    act(() => setOperatorScope(null));
    vi.unstubAllGlobals();
  });

  it("uses Device Control's authenticated ChangeFeedService and updates an already-mounted late enrollment before the poll", async () => {
    view = liveVisit([]);
    expect(await screen.findByTestId(selectors.pages.welcome)).toBeVisible();
    const initialRoster = view.rosterCalls();
    const initialSurfaces = view.surfaceCalls();

    const baseline = await nextWatch(0);
    expect(baseline.after).toBe("");
    expect(baseline.method).toBe("POST");
    expect(baseline.headers.get("X-Surface-Client")).toBe("studio");
    expect(baseline.headers.get("X-Surface-Lease")).toBeNull();
    expect(baseline.init).toMatchObject({
      cache: "no-store",
      credentials: "same-origin",
      redirect: "error",
    });
    baseline.respond("c1");
    await waitFor(() => expect(view.rosterCalls()).toBeGreaterThan(initialRoster));

    const changed = await nextWatch(1);
    expect(changed.after).toBe("c1");
    view.setComputers([host()]);
    changed.respond("c2");

    expect(await screen.findByRole("link", { name: laptop.name })).toBeVisible();
    expect(view.rosterCalls()).toBeGreaterThan(initialRoster + 1);
    expect(view.surfaceCalls()).toBe(initialSurfaces);
    expect((await nextWatch(2)).after).toBe("c2");
    expect(view.calls.every((call) => call.method === "GET" || call.method === "HEAD")).toBe(true);
    expect(view.calls.some((call) => /claim|take-control|input|frame|session|dispatch|desktop\/setup/.test(call.path))).toBe(false);
  });

  it("removes a revoked computer and closes its open control surface on a live change", async () => {
    view = liveVisit([host()], { url: "/devices?computer=windows-laptop" });
    expect(await screen.findByRole("dialog", { name: new RegExp(laptop.name) })).toBeVisible();
    const baseline = await nextWatch(0);
    baseline.respond("c1");
    await waitFor(() => expect(view.rosterCalls()).toBeGreaterThan(1));
    const settledRoster = view.rosterCalls();
    const settledSurfaces = view.surfaceCalls();

    const changed = await nextWatch(1);
    view.setComputers([]);
    changed.respond("c2");

    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(screen.queryByText(laptop.name)).toBeNull();
    expect(view.rosterCalls()).toBeGreaterThan(settledRoster);
    expect(view.surfaceCalls()).toBe(settledSurfaces);
    expect(view.calls.every((call) => call.method === "GET" || call.method === "HEAD")).toBe(true);
    expect(view.calls.some((call) => /claim|take-control|input|frame|session|dispatch|desktop\/setup/.test(call.path))).toBe(false);
  });

  it("does not reread the roster when the long poll returns the same cursor after its timeout", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    view = liveVisit([host()]);
    expect(await screen.findByRole("link", { name: laptop.name })).toBeVisible();
    const baseline = await nextWatch(0);
    baseline.respond("c1");
    await waitFor(() => expect(view.rosterCalls()).toBeGreaterThan(1));
    const settledRoster = view.rosterCalls();

    const unchanged = await nextWatch(1);
    expect(unchanged.after).toBe("c1");
    await act(async () => {
      await vi.advanceTimersByTimeAsync(8000);
    });
    unchanged.respond("c1");

    const next = await nextWatch(2);
    expect(next.after).toBe("c1");
    expect(view.rosterCalls()).toBe(settledRoster);
  });

  it("does not poll the roster while the live feed is healthy", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    view = liveVisit([host()]);
    expect(await screen.findByRole("link", { name: laptop.name })).toBeVisible();
    const baseline = await nextWatch(0);
    baseline.respond("c1");
    await waitFor(() => expect(view.rosterCalls()).toBeGreaterThan(1));
    const settledRoster = view.rosterCalls();

    for (let index = 1; index <= 3; index += 1) {
      const unchanged = await nextWatch(index);
      expect(unchanged.after).toBe("c1");
      await act(async () => {
        await vi.advanceTimersByTimeAsync(8000);
      });
      unchanged.respond("c1");
    }
    expect(view.rosterCalls()).toBe(settledRoster);
    expect(view.watchCalls).toHaveLength(4);
    expect(screen.getByRole("link", { name: laptop.name })).toBeVisible();
  });

  it("keeps the roster visible while offline, uses the poll fallback, and refreshes on recovery", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    view = liveVisit([host()]);
    expect(await screen.findByRole("link", { name: laptop.name })).toBeVisible();
    const baseline = await nextWatch(0);
    baseline.respond("c1");
    await waitFor(() => expect(view.rosterCalls()).toBeGreaterThan(1));

    const failed = await nextWatch(1);
    failed.fail(503);
    await waitFor(() => expect(screen.getByRole("link", { name: laptop.name })).toBeVisible());
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1000);
    });
    const retry = await nextWatch(2);
    const beforeFallback = view.rosterCalls();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(15000);
    });
    await waitFor(() => expect(view.rosterCalls()).toBeGreaterThan(beforeFallback));
    expect(screen.getByRole("link", { name: laptop.name })).toBeVisible();

    const updated = { ...laptop, name: "Windows Laptop Updated" };
    view.setComputers([host(updated)]);
    const beforeRecovery = view.rosterCalls();
    retry.respond("c2");
    expect(await screen.findByRole("link", { name: updated.name })).toBeVisible();
    await waitFor(() => expect(view.rosterCalls()).toBeGreaterThan(beforeRecovery));
    const settled = view.rosterCalls();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(15000);
    });
    expect(view.rosterCalls()).toBe(settled);
  });

  it("cancels the hidden tab watch and resumes with one fresh roster read", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let hidden = false;
    const visibility = vi.spyOn(document, "hidden", "get").mockImplementation(() => hidden);
    try {
      view = liveVisit([host()]);
      expect(await screen.findByRole("link", { name: laptop.name })).toBeVisible();
      const baseline = await nextWatch(0);
      baseline.respond("c1");
      await waitFor(() => expect(view.rosterCalls()).toBeGreaterThan(1));
      const settledRoster = view.rosterCalls();
      const pending = await nextWatch(1);
      const pendingCount = view.watchCalls.length;

      hidden = true;
      act(() => {
        document.dispatchEvent(new Event("visibilitychange"));
      });
      await waitFor(() => expect(pending.aborted).toBe(true));
      await act(async () => {
        await vi.advanceTimersByTimeAsync(45000);
      });
      expect(view.watchCalls).toHaveLength(pendingCount);
      expect(view.rosterCalls()).toBe(settledRoster);

      hidden = false;
      act(() => {
        document.dispatchEvent(new Event("visibilitychange"));
      });
      const resumed = await nextWatch(pendingCount);
      expect(resumed.after).toBe("");
      resumed.respond("c1");
      await waitFor(() => expect(view.rosterCalls()).toBe(settledRoster + 1));
      await act(async () => {
        await Promise.resolve();
      });
      expect(view.rosterCalls()).toBe(settledRoster + 1);
      expect((await nextWatch(pendingCount + 1)).after).toBe("c1");
    } finally {
      visibility.mockRestore();
    }
  });

  it("aborts the watch on offline and backs off instead of spinning, then cleans up on unmount", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    view = liveVisit([host()]);
    expect(await screen.findByRole("link", { name: laptop.name })).toBeVisible();
    const first = await nextWatch(0);

    act(() => {
      window.dispatchEvent(new Event("offline"));
    });
    await waitFor(() => expect(first.aborted).toBe(true));
    const retry = await nextWatch(1);
    expect(retry.after).toBe("");
    retry.reject(new TypeError("network offline"));

    await act(async () => {
      await vi.advanceTimersByTimeAsync(100);
    });
    expect(view.watchCalls).toHaveLength(2);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1000);
    });
    const backedOff = await nextWatch(2);
    expect(backedOff.after).toBe("");

    const rosterBeforeUnmount = view.rosterCalls();
    view.unmount();
    await waitFor(() => expect(backedOff.aborted).toBe(true));
    act(() => {
      window.dispatchEvent(new Event("offline"));
      window.dispatchEvent(new Event("online"));
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(60000);
    });
    expect(view.watchCalls).toHaveLength(3);
    expect(view.rosterCalls()).toBe(rosterBeforeUnmount);
  });

  it("stops on permission denial without retrying while keeping the slower poll fallback", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    view = liveVisit([host()]);
    expect(await screen.findByRole("link", { name: laptop.name })).toBeVisible();
    const denied = await nextWatch(0);
    denied.fail(403);
    await waitFor(() => expect(denied.headers.get("X-Surface-Client")).toBe("studio"));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(60000);
    });
    expect(view.watchCalls).toHaveLength(1);
    expect(view.rosterCalls()).toBeGreaterThan(1);
  });

  it("falls back to the existing 15s poll when an older controller has no change feed", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    view = liveVisit([host()]);
    expect(await screen.findByRole("link", { name: laptop.name })).toBeVisible();
    const initialRoster = view.rosterCalls();
    const unsupported = await nextWatch(0);
    unsupported.fail(404);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(14000);
    });
    expect(view.watchCalls).toHaveLength(1);
    expect(view.rosterCalls()).toBe(initialRoster);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1000);
    });
    await waitFor(() => expect(view.rosterCalls()).toBe(initialRoster + 1));
    expect(view.watchCalls).toHaveLength(1);
  });
});
