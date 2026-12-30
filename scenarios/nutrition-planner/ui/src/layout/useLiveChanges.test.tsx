import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, screen, waitFor } from "@testing-library/react";
import { QueryClient } from "@tanstack/react-query";
import type { WatchLiveChangesOptions } from "@vrooli/api-base";
import { MemoryRouter, Route, Routes } from "react-router-dom";

import { renderWithProviders } from "../test-utils";
import { strings } from "../consts/strings";
import { i18n, setLocale } from "../i18n";
import { queryKeys } from "../api/queryKeys";
import { subscribeLiveRefresh } from "../api/live";
import { useLiveBusy } from "../lib/useLiveBusy";
import { AppShell } from "./AppShell";
import { useWorkspaceAccess } from "./useLiveChanges";

const watch = vi.hoisted(() => vi.fn());
vi.mock("@vrooli/api-base", async (importOriginal) => ({ ...await importOriginal<typeof import("@vrooli/api-base")>(), watchLiveChanges: watch }));
vi.mock("../api/workspace", () => ({ ensureWorkspace: vi.fn().mockResolvedValue({ id: "w1" }) }));
vi.mock("./useShellSummary", () => ({ useShellSummary: () => ({ demoActive: false, groceryCount: 0, fasting: null }) }));

type WatchOptions = WatchLiveChangesOptions;

function Probe({ busy = false }: { busy?: boolean }) {
  const { state } = useWorkspaceAccess();
  useLiveBusy(busy);
  return <output data-testid="live-state">{state}</output>;
}

function optionsAt(index: number): WatchOptions {
  const call = watch.mock.calls[index];
  if (!call) throw new Error(`Missing watch call ${index}`);
  return call[0] as WatchOptions;
}

function renderProbe(busy = false) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0, staleTime: 0 } } });
  queryClient.setQueryData(queryKeys.workspace, "w1");
  return renderWithProviders(<Probe busy={busy} />, { queryClient });
}

beforeEach(async () => {
  await setLocale("en");
  vi.clearAllMocks();
  watch.mockImplementation(() => vi.fn());
});

afterEach(() => cleanup());

describe("live changes scope", () => {
  it("starts in the active workspace, reports state, and exposes mutation busy", () => {
    const view = renderProbe(true);
    expect(screen.getByTestId("live-state")).toHaveTextContent("connecting");
    expect(watch).toHaveBeenCalledTimes(1);
    const options = optionsAt(0);
    expect(typeof options.request).toBe("function");
    expect(options.busy?.()).toBe(true);

    act(() => { options.onState?.("live"); });
    expect(screen.getByTestId("live-state")).toHaveTextContent("live");
    act(() => { options.onState?.("offline"); });
    expect(screen.getByTestId("live-state")).toHaveTextContent("offline");
    view.unmount();
  });

  it("cancels and invalidates query caches and aborts an older in-flight refresh", async () => {
    const view = renderProbe();
    expect(watch).toHaveBeenCalledTimes(1);
    const options = optionsAt(0);
    const cancel = vi.spyOn(view.queryClient, "cancelQueries");
    const invalidate = vi.spyOn(view.queryClient, "invalidateQueries");

    let firstSignal: AbortSignal | undefined;
    const releases: (() => void)[] = [];
    const off = subscribeLiveRefresh((signal) => {
      firstSignal ??= signal;
      return new Promise<void>((resolve) => { releases.push(resolve); });
    });
    try {
      const first = options.refresh(new AbortController().signal);
      await waitFor(() => expect(firstSignal).toBeDefined());
      const second = options.refresh(new AbortController().signal);
      await waitFor(() => expect(firstSignal?.aborted).toBe(true));
      for (const release of releases) release();
      await Promise.all([first, second]);
      expect(cancel).toHaveBeenCalled();
      expect(invalidate).toHaveBeenCalled();
    } finally {
      off();
    }
  });

  it("rejects a failed refresh so the watcher retries instead of advancing its cursor", async () => {
    const view = renderProbe();
    const options = optionsAt(0);
    const invalidate = vi.spyOn(view.queryClient, "invalidateQueries");
    const off = subscribeLiveRefresh(() => Promise.reject(new Error("read failed")));
    try {
      await expect(options.refresh(new AbortController().signal)).rejects.toThrow("read failed");
      expect(invalidate).not.toHaveBeenCalled();
    } finally {
      off();
    }
  });

  it("stops the old watch and ignores stale scope updates when the workspace switches", async () => {
    const firstStop = vi.fn();
    const secondStop = vi.fn();
    watch.mockReturnValueOnce(firstStop).mockReturnValueOnce(secondStop);
    const view = renderProbe();
    expect(watch).toHaveBeenCalledTimes(1);
    const first = optionsAt(0);
    act(() => { view.queryClient.setQueryData(queryKeys.workspace, "w2"); });
    await waitFor(() => expect(watch).toHaveBeenCalledTimes(2));
    expect(firstStop).toHaveBeenCalled();
    const second = optionsAt(1);
    act(() => { first.onState?.("denied"); });
    expect(screen.getByTestId("live-state")).not.toHaveTextContent("denied");
    act(() => { second.onState?.("denied"); });
    expect(screen.getByTestId("live-state")).toHaveTextContent("denied");
    view.unmount();
    expect(secondStop).toHaveBeenCalled();
  });

  it("resets a revoked scope to connecting when the active workspace changes", async () => {
    const firstStop = vi.fn();
    const secondStop = vi.fn();
    watch.mockReturnValueOnce(firstStop).mockReturnValueOnce(secondStop);
    const view = renderProbe();
    const first = optionsAt(0);
    act(() => { first.onState?.("denied"); });
    expect(screen.getByTestId("live-state")).toHaveTextContent("denied");
    act(() => { view.queryClient.setQueryData(queryKeys.workspace, "w2"); });
    await waitFor(() => expect(watch).toHaveBeenCalledTimes(2));
    expect(firstStop).toHaveBeenCalled();
    expect(screen.getByTestId("live-state")).toHaveTextContent("connecting");
  });

  it("shows localized reconnect guidance for disconnected and permission-lost states", async () => {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0, staleTime: 0 } } });
    queryClient.setQueryData(queryKeys.workspace, "w1");
    renderWithProviders(
      <MemoryRouter>
        <Routes>
          <Route path="/" element={<AppShell />}>
            <Route index element={<div />} />
          </Route>
        </Routes>
      </MemoryRouter>,
      { withoutRouter: true, queryClient },
    );
    expect(watch).toHaveBeenCalledTimes(1);
    const options = optionsAt(0);
    act(() => { options.onState?.("offline"); });
    expect(await screen.findByTestId("live-update-notice")).toHaveTextContent(i18n.t(strings.layout.liveDisconnected));
    act(() => { options.onState?.("denied"); });
    expect(screen.getByTestId("live-update-notice")).toHaveTextContent(i18n.t(strings.layout.livePermissionLost));
  });
});
