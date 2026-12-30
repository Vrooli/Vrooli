import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook } from "@testing-library/react";

import { fetchWithOfflineReads } from "./offlineReads";
import { isOnline, useOnline } from "./connectivity";

const api = "/vrooli.nutrition_planner.v1.planning.PlanningService/GetPlan";
const request = { method: "POST", body: "{}" };
const live = () => Response.json({ hasPlan: true });

describe("Connection to the packaged planner", () => {
  const network = vi.fn<typeof fetch>();
  beforeEach(() => {
    network.mockReset();
    vi.stubGlobal("fetch", network);
    vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
  });
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("reports the loopback API while offline and returns to queuing after a lost connection", async () => {
    const { result } = renderHook(() => useOnline());
    expect(result.current).toBe(false);
    network.mockResolvedValueOnce(live());
    await act(async () => { await fetchWithOfflineReads(api, request); });
    expect(result.current).toBe(true);
    const cancelled = new AbortController();
    cancelled.abort();
    network.mockRejectedValueOnce(cancelled.signal.reason);
    await expect(fetchWithOfflineReads(api, { ...request, signal: cancelled.signal })).rejects.toBe(cancelled.signal.reason);
    expect(isOnline()).toBe(true);
    network.mockRejectedValueOnce(new TypeError("closed"));
    await act(async () => { await expect(fetchWithOfflineReads(api, request)).rejects.toThrow("closed"); });
    expect(result.current).toBe(false);
  });

  it("keeps the outbox queued for other origins, login pages and private window refusals", async () => {
    network.mockResolvedValueOnce(live());
    await fetchWithOfflineReads("https://example.test" + api, request);
    expect(isOnline()).toBe(false);
    network.mockResolvedValueOnce(new Response("<html>Sign in</html>"));
    await fetchWithOfflineReads(api, request);
    expect(isOnline()).toBe(false);
    network.mockResolvedValueOnce(live());
    await fetchWithOfflineReads(api, request);
    expect(isOnline()).toBe(true);
    network.mockResolvedValueOnce(new Response("", { status: 403 }));
    await fetchWithOfflineReads(api, request);
    expect(isOnline()).toBe(false);
  });

  it("ignores a stale success after loss and still allows a fresh local API contact while offline", async () => {
    const { result } = renderHook(() => useOnline());
    expect(result.current).toBe(false);
    let resolveOld!: (response: Response) => void;
    network.mockReturnValueOnce(new Promise<Response>((resolve) => { resolveOld = resolve; }));
    const pending = fetchWithOfflineReads(api, request);
    act(() => { window.dispatchEvent(new Event("offline")); });
    await act(async () => {
      resolveOld(live());
      await pending;
    });
    expect(result.current).toBe(false);

    network.mockResolvedValueOnce(live());
    await act(async () => { await fetchWithOfflineReads(api, request); });
    expect(result.current).toBe(true);
    act(() => { window.dispatchEvent(new Event("offline")); });
    expect(result.current).toBe(false);
  });

  it("does not accept a response started online as a local contact after navigator goes offline", async () => {
    const state = { online: true };
    vi.spyOn(navigator, "onLine", "get").mockImplementation(() => state.online);
    renderHook(() => useOnline());
    expect(navigator.onLine).toBe(true);
    expect(isOnline()).toBe(true);
    let resolveOld!: (response: Response) => void;
    network.mockReturnValueOnce(new Promise<Response>((resolve) => { resolveOld = resolve; }));
    const pending = fetchWithOfflineReads(api, request);
    state.online = false;
    await act(async () => {
      resolveOld(live());
      await pending;
    });
    expect(isOnline()).toBe(false);

    network.mockResolvedValueOnce(live());
    await act(async () => { await fetchWithOfflineReads(api, request); });
    expect(isOnline()).toBe(true);
    act(() => { window.dispatchEvent(new Event("offline")); });
  });

  it("recognizes the private desktop protocol without trusting other opaque origins", async () => {
    vi.stubGlobal("window", { location: new URL("vrooli-desktop://local/") });
    network.mockResolvedValueOnce(live());
    await fetchWithOfflineReads("vrooli-desktop://other" + api, request);
    expect(isOnline()).toBe(false);
    network.mockResolvedValueOnce(live());
    await fetchWithOfflineReads(api, request);
    expect(isOnline()).toBe(true);
    network.mockRejectedValueOnce(new TypeError("closed"));
    await expect(fetchWithOfflineReads(api, request)).rejects.toThrow("closed");
    expect(isOnline()).toBe(false);
  });
});
