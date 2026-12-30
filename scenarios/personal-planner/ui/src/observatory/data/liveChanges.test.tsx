import { Code, ConnectError } from "@connectrpc/connect";
import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { act, cleanup, render, renderHook, screen, waitFor } from "@testing-library/react";
import type { WatchLiveChangesOptions } from "@vrooli/api-base";
import { ChangeFeedService } from "@vrooli/proto-types/live-change/v1/change_feed_pb";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { bindWorkspace, hasActiveWrites, plannerFetch, transport } from "../../api/client";
import { requestLiveChanges } from "../../api/live";
import { strings } from "../../consts/strings";
import { healthKey } from "./health";
import { WorkspaceLiveChanges, hasUnsavedDrafts, isLiveBusy, refreshLiveData, useDraftGuard } from "./liveChanges";
import { calendarKeys, inboxKeys } from "./queryKeys";

type Options = WatchLiveChangesOptions;

const connect = vi.hoisted(() => ({
  createClient: vi.fn(),
  watchChanges: vi.fn(),
}));
vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: (...args: unknown[]) => {
    connect.createClient(...args);
    return { watchChanges: connect.watchChanges };
  },
}));

const watchLive = vi.hoisted(() => vi.fn());
vi.mock("@vrooli/api-base", async (importOriginal) => ({
  ...await importOriginal<typeof import("@vrooli/api-base")>(),
  watchLiveChanges: watchLive,
}));

function json(value: unknown, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}

function mountWatch(client = new QueryClient(), onDenied?: () => void) {
  let options: Options | undefined;
  const stop = vi.fn();
  watchLive.mockImplementation((next: Options) => { options = next; return stop; });
  const view = render(
    <QueryClientProvider client={client}>
      <WorkspaceLiveChanges onDenied={onDenied} />
    </QueryClientProvider>,
  );
  if (!options) throw new Error("live watch did not start");
  return { client, options, stop, view };
}

beforeEach(() => {
  connect.watchChanges.mockReset();
  watchLive.mockReset();
  bindWorkspace(null);
});
afterEach(() => {
  cleanup();
  bindWorkspace(null);
  vi.unstubAllGlobals();
});

describe("live change requests", () => {
  it("uses the generated ChangeFeedService client over the app's authenticated transport", async () => {
    expect(connect.createClient).toHaveBeenCalledWith(ChangeFeedService, transport);
    const controller = new AbortController();
    connect.watchChanges.mockResolvedValueOnce({ cursor: "c1" });
    await expect(requestLiveChanges(null, controller.signal)).resolves.toEqual({ cursor: "c1" });
    expect(connect.watchChanges).toHaveBeenNthCalledWith(1, { after: "" }, { signal: controller.signal });

    connect.watchChanges.mockResolvedValueOnce({ cursor: "c2" });
    await requestLiveChanges("opaque cursor", controller.signal);
    expect(connect.watchChanges).toHaveBeenNthCalledWith(2, { after: "opaque cursor" }, { signal: controller.signal });
  });

  it.each([Code.Unauthenticated, Code.PermissionDenied])("propagates Connect auth failure code %s for the watcher to classify", async (code) => {
    const error = new ConnectError("workspace access revoked", code);
    connect.watchChanges.mockRejectedValueOnce(error);
    await expect(requestLiveChanges(null, new AbortController().signal)).rejects.toBe(error);
  });

  it("counts writes in flight so a live refresh can wait for them", async () => {
    let finish: ((response: Response) => void) | undefined;
    vi.stubGlobal("fetch", vi.fn<typeof fetch>(() => new Promise<Response>((resolve) => { finish = resolve; })));
    bindWorkspace("alpha");
    const pending = plannerFetch("/api/v1/work/w1/complete", { method: "POST" });
    expect(hasActiveWrites()).toBe(true);
    finish?.(json({}));
    await pending;
    expect(hasActiveWrites()).toBe(false);
  });
});

describe("live refresh", () => {
  it("cancels stale reads then refreshes calendar and inbox while leaving health alone", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const calls = { calendar: 0, inbox: 0, health: 0 };
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    const { result } = renderHook(() => ({
      calendar: useQuery({ queryKey: calendarKeys.feed("2026-01-01", "2026-01-07"), queryFn: () => Promise.resolve(++calls.calendar) }),
      inbox: useQuery({ queryKey: inboxKeys.list("inbox"), queryFn: () => Promise.resolve(++calls.inbox) }),
      health: useQuery({ queryKey: healthKey, queryFn: () => Promise.resolve(++calls.health) }),
    }), { wrapper });
    await waitFor(() => expect(result.current.calendar.data).toBe(1));
    await waitFor(() => expect(result.current.inbox.data).toBe(1));
    await waitFor(() => expect(result.current.health.data).toBe(1));

    const cancel = vi.spyOn(client, "cancelQueries");
    const invalidate = vi.spyOn(client, "invalidateQueries");
    await act(async () => { await refreshLiveData(client, new AbortController().signal); });

    expect(cancel).toHaveBeenCalledTimes(1);
    expect(invalidate).toHaveBeenCalledWith(expect.any(Object), { throwOnError: true });
    await waitFor(() => expect(result.current.calendar.data).toBe(2));
    await waitFor(() => expect(result.current.inbox.data).toBe(2));
    expect(calls.health).toBe(1);
  });

  it("rejects a failed refetch with its Connect error so the watcher retries the same cursor", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const revoked = new ConnectError("workspace access revoked", Code.PermissionDenied);
    let fail = true;
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    const { result } = renderHook(() => useQuery({
      queryKey: inboxKeys.list("inbox"),
      queryFn: () => (fail ? Promise.reject(revoked) : Promise.resolve("fresh")),
      initialData: "seed",
      staleTime: Infinity,
    }), { wrapper });
    expect(result.current.data).toBe("seed");

    await expect(refreshLiveData(client, new AbortController().signal)).rejects.toBe(revoked);
    fail = false;
    await act(async () => { await refreshLiveData(client, new AbortController().signal); });
    await waitFor(() => expect(result.current.data).toBe("fresh"));
  });

  it("does not cancel or refetch while an edit draft is active", async () => {
    const client = new QueryClient();
    function Draft() {
      useDraftGuard(true);
      return null;
    }
    const view = render(<QueryClientProvider client={client}><Draft /></QueryClientProvider>);
    await waitFor(() => expect(hasUnsavedDrafts()).toBe(true));
    const cancel = vi.spyOn(client, "cancelQueries");
    const invalidate = vi.spyOn(client, "invalidateQueries");
    await refreshLiveData(client, new AbortController().signal);
    expect(cancel).not.toHaveBeenCalled();
    expect(invalidate).not.toHaveBeenCalled();
    view.unmount();
  });

  it("stops after cancellation when its signal aborts, and does nothing when already aborted", async () => {
    const client = new QueryClient();
    const controller = new AbortController();
    vi.spyOn(client, "cancelQueries").mockImplementation(() => { controller.abort(); return Promise.resolve(); });
    const invalidate = vi.spyOn(client, "invalidateQueries");
    await refreshLiveData(client, controller.signal);
    expect(invalidate).not.toHaveBeenCalled();

    const already = new AbortController();
    already.abort();
    await refreshLiveData(client, already.signal);
    expect(invalidate).not.toHaveBeenCalled();
  });
});

describe("live status and scope", () => {
  it("shows only localized disconnected or denied guidance and stops with the workspace", () => {
    const { options, stop, view } = mountWatch();
    expect(screen.queryByRole("status")).not.toBeInTheDocument();

    act(() => options.onState?.("offline"));
    expect(screen.getByRole("status")).toHaveTextContent(strings.workspaceAccess.liveOffline);
    act(() => options.onState?.("denied"));
    expect(screen.getByRole("status")).toHaveTextContent(strings.workspaceAccess.liveDenied);
    act(() => options.onState?.("live"));
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    view.unmount();
    expect(stop).toHaveBeenCalledTimes(1);
  });

  it("notifies the session boundary on denial only, never on transient offline", () => {
    const onDenied = vi.fn();
    const { options } = mountWatch(new QueryClient(), onDenied);
    act(() => options.onState?.("offline"));
    expect(onDenied).not.toHaveBeenCalled();
    expect(screen.getByRole("status")).toHaveTextContent(strings.workspaceAccess.liveOffline);
    act(() => options.onState?.("denied"));
    expect(onDenied).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("status")).toHaveTextContent(strings.workspaceAccess.liveDenied);
  });

  it("stops the old scope and ignores stale state and requests after a workspace switch", async () => {
    bindWorkspace("alpha");
    const calls: Options[] = [];
    const stops: ReturnType<typeof vi.fn>[] = [];
    watchLive.mockImplementation((next: Options) => {
      const stop = vi.fn();
      calls.push(next);
      stops.push(stop);
      return stop;
    });
    const client = new QueryClient();
    const view = render(<QueryClientProvider client={client}><WorkspaceLiveChanges workspace="alpha" /></QueryClientProvider>);
    expect(calls).toHaveLength(1);

    bindWorkspace("bravo");
    view.rerender(<QueryClientProvider client={client}><WorkspaceLiveChanges workspace="bravo" /></QueryClientProvider>);
    await waitFor(() => expect(calls).toHaveLength(2));
    expect(stops[0]).toHaveBeenCalledTimes(1);

    act(() => calls[0]?.onState?.("denied"));
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    connect.watchChanges.mockClear();
    await expect(calls[0]?.request(null, new AbortController().signal)).rejects.toMatchObject({ name: "AbortError" });
    expect(connect.watchChanges).not.toHaveBeenCalled();

    act(() => calls[1]?.onState?.("denied"));
    expect(screen.getByRole("status")).toHaveTextContent(strings.workspaceAccess.liveDenied);
    view.unmount();
    expect(stops[1]).toHaveBeenCalledTimes(1);
  });

  it("defers on drafts and on client mutations until they settle", async () => {
    const client = new QueryClient();
    watchLive.mockImplementation(() => vi.fn());
    function Harness({ dirty }: { dirty: boolean }) {
      useDraftGuard(dirty);
      return <WorkspaceLiveChanges />;
    }
    const view = render(
      <QueryClientProvider client={client}>
        <Harness dirty={false} />
      </QueryClientProvider>,
    );
    // The watch is created from the effect; its busy callback reads the same client and draft registry.
    const call = watchLive.mock.calls[0]?.[0] as Options | undefined;
    expect(call).toBeTruthy();
    expect(hasUnsavedDrafts()).toBe(false);
    expect(isLiveBusy(client)).toBe(false);

    view.rerender(
      <QueryClientProvider client={client}>
        <Harness dirty />
      </QueryClientProvider>,
    );
    await waitFor(() => expect(call?.busy?.()).toBe(true));

    const mutation = client.getMutationCache().build(client, { mutationFn: () => new Promise(() => undefined) });
    void mutation.execute(undefined);
    view.rerender(
      <QueryClientProvider client={client}>
        <Harness dirty={false} />
      </QueryClientProvider>,
    );
    await waitFor(() => expect(hasUnsavedDrafts()).toBe(false));
    expect(call?.busy?.()).toBe(true);
  });
});
