import { webcrypto } from "node:crypto";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { waitFor } from "@testing-library/react";
import { createClient } from "@connectrpc/connect";
import { createScenarioConnectTransport } from "@vrooli/api-base";
import { CookingService } from "@vrooli/proto-types/nutrition-planner/v1/cooking/cooking_pb";

import { fetchWithFreshReads, fetchWithOfflineReads, hasCachedReads, subscribeCachedReads } from "./offlineReads";

const endpoint = (procedure: string) => new URL(`/vrooli.nutrition_planner.v1.${procedure}`, window.location.href).href;
const plan = endpoint("planning.PlanningService/GetPlan");
const apply = endpoint("planning.PlanningService/ApplyPlan");
const request = (workspaceId: string) => ({
  method: "POST",
  body: Uint8Array.from(new TextEncoder().encode(JSON.stringify({ workspaceId }))),
});
const saved = () => new Response('{"revision":"8"}', { headers: { "content-type": "application/json" } });
async function snapshotCacheKey(url: string, body: Uint8Array) {
  const digest = await webcrypto.subtle.digest("SHA-256", new Uint8Array(body));
  const key = new URL(url);
  key.searchParams.set("nooch-snapshot", Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join(""));
  return key.href;
}
function browserAt(location: string) {
  const url = new URL(location);
  vi.stubGlobal("window", { location: url });
  return {
    location: url,
    endpoint: (procedure: string) => new URL(`/vrooli.nutrition_planner.v1.${procedure}`, url.href).href,
  };
}
const cooking = createClient(CookingService, createScenarioConnectTransport({ baseUrl: new URL("/proxy/nooch", window.location.href).href, fetch: fetchWithOfflineReads }));
const session = { workspaceId: "work-a", sessionId: "cook-a" };
const saveInput = { ...session, eventId: "pause-1", expectedVersion: 1n };
const sessionResponse = (version: number, pausedAt = "", workspaceId = session.workspaceId, expiredAt?: string) => new Response(JSON.stringify({
  session: {
    id: session.sessionId, workspaceId, version: String(version), startedAt: "2026-10-03T10:00:00Z",
    timers: [{ id: "timer-a", durationSeconds: "600", startedAt: "2026-10-03T10:00:00Z", pausedAt, ...(expiredAt ? { expiredAt } : {}) }],
  },
}), { headers: { "content-type": "application/json" } });

function delayedResponse() {
  let resolve: (response: Response) => void = () => undefined;
  const promise = new Promise<Response>((accept) => { resolve = accept; });
  return { promise, resolve };
}

describe("Nooch offline snapshots", () => {
  const network = vi.fn<typeof fetch>();
  const stored = new Map<string, Response>();

  beforeEach(() => {
    stored.clear();
    network.mockReset();
    vi.stubGlobal("fetch", network);
    vi.stubGlobal("crypto", webcrypto);
    vi.stubGlobal("caches", {
      open: () => Promise.resolve({
        put: (key: string, response: Response) => stored.set(key, response),
        match: (key: string) => stored.get(key)?.clone(),
        keys: () => [...stored.keys()],
        delete: (key: string) => stored.delete(key),
      }),
    });
    vi.spyOn(navigator, "onLine", "get").mockReturnValue(true);
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("reuses only the matching workspace snapshot when offline", async () => {
    network.mockResolvedValueOnce(saved());
    await fetchWithOfflineReads(plan, request("work-a"));
    await waitFor(() => expect(stored.size).toBe(1));
    network.mockRejectedValue(new TypeError("disconnected"));
    vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);

    expect(await (await fetchWithOfflineReads(plan, request("work-a"))).text()).toBe('{"revision":"8"}');
    await expect(fetchWithOfflineReads(plan, request("work-b"))).rejects.toThrow("disconnected");
    network.mockResolvedValueOnce(saved());
    await fetchWithOfflineReads(plan, request("work-a"));
  });

  it("[REQ:SYS-006] requires a live response for draft review even with a retained snapshot", async () => {
    network.mockResolvedValueOnce(saved());
    await fetchWithOfflineReads(plan, request("work-a"));
    await waitFor(() => expect(stored.size).toBe(1));
    network.mockRejectedValue(new TypeError("API unreachable"));
    await expect(fetchWithFreshReads(plan, request("work-a"))).rejects.toThrow("API unreachable");
  });

  it("labels a cache hit even if the browser reports connectivity and clears only that request", async () => {
    const receipt = vi.fn();
    const unsubscribe = subscribeCachedReads(receipt);
    try {
      network.mockResolvedValueOnce(saved());
      await fetchWithOfflineReads(plan, request("work-a"));
      await waitFor(() => expect(stored.size).toBe(1));
      network.mockRejectedValueOnce(new TypeError("network unreachable"));
      expect((await fetchWithOfflineReads(plan, request("work-a"))).ok).toBe(true);
      expect(hasCachedReads()).toBe(true);
      expect(receipt).toHaveBeenCalledTimes(1);

      network.mockResolvedValueOnce(saved());
      await fetchWithOfflineReads(plan, request("work-b"));
      expect(hasCachedReads()).toBe(true);
      network.mockResolvedValueOnce(saved());
      await fetchWithOfflineReads(plan, request("work-a"));
      expect(hasCachedReads()).toBe(false);
      expect(receipt).toHaveBeenCalledTimes(2);
    } finally {
      unsubscribe();
    }
  });

  it("keeps HTTP errors and aborts intact and never retains mutation responses", async () => {
    network.mockResolvedValueOnce(saved());
    await fetchWithOfflineReads(plan, request("work-a"));
    await waitFor(() => expect(stored.size).toBe(1));
    const httpFailure = new Response("Forbidden", { status: 403 });
    network.mockResolvedValueOnce(httpFailure);
    expect(await fetchWithOfflineReads(plan, request("work-a"))).toBe(httpFailure);

    const requestAbort = new AbortController();
    requestAbort.abort();
    network.mockRejectedValueOnce(new DOMException("aborted", "AbortError"));
    await expect(fetchWithOfflineReads(plan, { ...request("work-a"), signal: requestAbort.signal })).rejects.toThrow("aborted");
    expect(hasCachedReads()).toBe(false);

    network.mockResolvedValueOnce(saved());
    await fetchWithOfflineReads(apply, request("work-a"));
    network.mockRejectedValueOnce(new TypeError("disconnected"));
    vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
    await expect(fetchWithOfflineReads(apply, request("work-a"))).rejects.toThrow("disconnected");
    expect(stored.size).toBe(0);
  });

  it("[REQ:SYS-006] retains a confirmed timer save under the exact canonical session read key", async () => {
    network.mockResolvedValueOnce(sessionResponse(1));
    await cooking.getSession(session);
    await waitFor(() => expect(stored.size).toBe(1));
    network.mockResolvedValueOnce(sessionResponse(2, "2026-10-03T10:00:25Z"));
    await cooking.saveSession(saveInput);
    network.mockRejectedValue(new TypeError("disconnected"));

    const restored = await cooking.getSession(session);
    expect(restored.session?.version).toBe(2n);
    expect(restored.session?.timers[0]?.pausedAt).toBe("2026-10-03T10:00:25Z");
    await expect(cooking.getSession({ ...session, workspaceId: "work-b" })).rejects.toThrow("disconnected");
    await expect(cooking.getSession({ ...session, sessionId: "cook-b" })).rejects.toThrow("disconnected");
    await expect(cooking.saveSession(saveInput)).rejects.toThrow("disconnected");
    expect(stored.size).toBe(1);
  });

  it("retains server-confirmed expiry under the read key without treating SyncTimers as an offline read", async () => {
    const expiredAt = "2026-10-03T10:01:00Z";
    network.mockResolvedValueOnce(sessionResponse(1)).mockResolvedValueOnce(sessionResponse(2, "", session.workspaceId, expiredAt));
    await cooking.getSession(session);
    await cooking.syncTimers(session);
    network.mockRejectedValue(new TypeError("disconnected"));

    const restored = await cooking.getSession(session);
    expect(restored.session?.version).toBe(2n);
    expect(restored.session?.timers[0]?.expiredAt).toBe(expiredAt);
    await expect(cooking.syncTimers(session)).rejects.toThrow("disconnected");
    expect(stored.size).toBe(1);
  });

  it("keeps newer session facts when an earlier read or save responds late", async () => {
    network.mockResolvedValueOnce(sessionResponse(1));
    await cooking.getSession(session);
    const olderRead = delayedResponse();
    network.mockReturnValueOnce(olderRead.promise).mockResolvedValueOnce(sessionResponse(2, "2026-10-03T10:00:25Z"));
    const delayedRead = cooking.getSession(session);
    await cooking.saveSession(saveInput);
    olderRead.resolve(sessionResponse(1));
    await delayedRead;
    network.mockRejectedValueOnce(new TypeError("disconnected"));
    expect((await cooking.getSession(session)).session?.version).toBe(2n);

    const olderSave = delayedResponse();
    network.mockReturnValueOnce(olderSave.promise).mockResolvedValueOnce(sessionResponse(3));
    const delayedSave = cooking.saveSession(saveInput);
    await cooking.getSession(session);
    olderSave.resolve(sessionResponse(2, "2026-10-03T10:00:25Z"));
    await delayedSave;
    network.mockRejectedValueOnce(new TypeError("disconnected"));
    expect((await cooking.getSession(session)).session?.version).toBe(3n);
  });

  it("retains a later live restore and discards receipts from before that restore", async () => {
    network.mockResolvedValueOnce(sessionResponse(3));
    await cooking.getSession(session);
    const olderSave = delayedResponse();
    network.mockReturnValueOnce(olderSave.promise).mockResolvedValueOnce(sessionResponse(1));
    const delayedSave = cooking.saveSession({ ...saveInput, expectedVersion: 3n });
    await cooking.getSession(session);
    olderSave.resolve(sessionResponse(4));
    await delayedSave;
    network.mockRejectedValueOnce(new TypeError("disconnected"));
    expect((await cooking.getSession(session)).session?.version).toBe(1n);
  });

  it("does not retain a failed or mismatched save as a session read", async () => {
    network.mockResolvedValueOnce(sessionResponse(1)).mockResolvedValueOnce(sessionResponse(9, "", "wrong-workspace"));
    await cooking.getSession(session);
    await cooking.saveSession(saveInput);
    network.mockResolvedValueOnce(new Response('{"code":"aborted","message":"stale version"}', { status: 409, headers: { "Content-Type": "application/json" } }));
    await expect(cooking.saveSession(saveInput)).rejects.toThrow("stale version");
    network.mockRejectedValueOnce(new TypeError("disconnected"));
    expect((await cooking.getSession(session)).session?.version).toBe(1n);
  });

  it("keeps packaged local snapshots but never persists or reuses them on a published origin", async () => {
    const desktop = browserAt("vrooli-desktop://local/");
    const desktopPlan = desktop.endpoint("planning.PlanningService/GetPlan");
    network.mockResolvedValueOnce(saved());
    await fetchWithOfflineReads(desktopPlan, request("work-a"));
    await vi.waitFor(() => expect(stored.size).toBe(1));
    network.mockRejectedValueOnce(new TypeError("closed"));
    expect(await (await fetchWithOfflineReads(desktopPlan, request("work-a"))).text()).toBe('{"revision":"8"}');
    network.mockResolvedValueOnce(saved());
    await fetchWithOfflineReads(desktop.endpoint("planning.PlanningService/GetPlan").replace("vrooli-desktop://local/", "vrooli-desktop://other/"), request("work-a"));
    expect(stored.size).toBe(1);

    stored.clear();
    const published = browserAt("https://localhost.example.test/");
    const publishedPlan = published.endpoint("planning.PlanningService/GetPlan");
    network.mockResolvedValueOnce(saved());
    await fetchWithOfflineReads(publishedPlan, request("work-a"));
    expect(stored.size).toBe(0);

    const body = request("work-a");
    stored.set(await snapshotCacheKey(publishedPlan, body.body as Uint8Array), saved());
    network.mockRejectedValueOnce(new TypeError("unreachable"));
    await expect(fetchWithOfflineReads(publishedPlan, body)).rejects.toThrow("unreachable");
  });

  it.each([401, 403])("purges retained snapshots and blocks fallback after an explicit %i", async (status) => {
    network.mockResolvedValueOnce(saved());
    await fetchWithOfflineReads(plan, request("work-a"));
    await waitFor(() => expect(stored.size).toBe(1));
    network.mockRejectedValueOnce(new TypeError("offline"));
    expect((await fetchWithOfflineReads(plan, request("work-a"))).ok).toBe(true);
    expect(hasCachedReads()).toBe(true);

    network.mockResolvedValueOnce(new Response(null, { status }));
    expect((await fetchWithOfflineReads(plan, request("work-a"))).status).toBe(status);
    expect(stored.size).toBe(0);
    expect(hasCachedReads()).toBe(false);
    network.mockRejectedValueOnce(new TypeError("offline"));
    await expect(fetchWithOfflineReads(plan, request("work-a"))).rejects.toThrow("offline");
  });

  it("does not retain a read that started before an explicit access denial", async () => {
    const delayed = delayedResponse();
    network.mockReturnValueOnce(delayed.promise);
    const olderRead = fetchWithOfflineReads(plan, request("work-a"));
    await waitFor(() => expect(network).toHaveBeenCalledTimes(1));
    network.mockResolvedValueOnce(new Response(null, { status: 403 }));
    await fetchWithOfflineReads(plan, request("work-b"));
    delayed.resolve(saved());
    await olderRead;
    expect(stored.size).toBe(0);
    network.mockRejectedValueOnce(new TypeError("unreachable"));
    await expect(fetchWithOfflineReads(plan, request("work-a"))).rejects.toThrow("unreachable");
  });

  it("rejects an in-flight snapshot fallback when an access denial lands during lookup", async () => {
    network.mockResolvedValueOnce(saved());
    await fetchWithOfflineReads(plan, request("work-a"));
    await waitFor(() => expect(stored.size).toBe(1));
    let releaseMatch!: () => void;
    let matchStarted!: () => void;
    const started = new Promise<void>((resolve) => { matchStarted = resolve; });
    const gate = new Promise<void>((resolve) => { releaseMatch = resolve; });
    vi.stubGlobal("caches", {
      open: () => Promise.resolve({
        put: (key: string, response: Response) => stored.set(key, response),
        match: async (key: string) => {
          const response = stored.get(key)?.clone();
          matchStarted();
          await gate;
          return response;
        },
        keys: () => [...stored.keys()],
        delete: (key: string) => stored.delete(key),
      }),
    });
    network.mockRejectedValueOnce(new TypeError("unreachable"));
    const fallback = fetchWithOfflineReads(plan, request("work-a"));
    await started;
    network.mockResolvedValueOnce(new Response(null, { status: 403 }));
    await fetchWithOfflineReads(plan, request("work-b"));
    const rejected = expect(fallback).rejects.toThrow("unreachable");
    releaseMatch();
    await rejected;
    expect(stored.size).toBe(0);
    expect(hasCachedReads()).toBe(false);
  });

  it("does not serve a snapshot when the request aborts during lookup", async () => {
    network.mockResolvedValueOnce(saved());
    await fetchWithOfflineReads(plan, request("work-a"));
    await waitFor(() => expect(stored.size).toBe(1));
    let releaseMatch!: () => void;
    let matchStarted!: () => void;
    const started = new Promise<void>((resolve) => { matchStarted = resolve; });
    const gate = new Promise<void>((resolve) => { releaseMatch = resolve; });
    vi.stubGlobal("caches", {
      open: () => Promise.resolve({
        put: (key: string, response: Response) => stored.set(key, response),
        match: async (key: string) => {
          const response = stored.get(key)?.clone();
          matchStarted();
          await gate;
          return response;
        },
        keys: () => [...stored.keys()],
        delete: (key: string) => stored.delete(key),
      }),
    });
    const controller = new AbortController();
    network.mockRejectedValueOnce(new TypeError("unreachable"));
    const fallback = fetchWithOfflineReads(plan, { ...request("work-a"), signal: controller.signal });
    await started;
    controller.abort();
    const rejected = expect(fallback).rejects.toBe(controller.signal.reason);
    releaseMatch();
    await rejected;
    expect(hasCachedReads()).toBe(false);
  });

  it("keeps live reads and access denial handling working when reading Cache Storage throws", async () => {
    const descriptor = Object.getOwnPropertyDescriptor(globalThis, "caches");
    Object.defineProperty(globalThis, "caches", { configurable: true, get() { throw new DOMException("storage denied", "SecurityError"); } });
    try {
      network.mockResolvedValueOnce(saved());
      expect(await (await fetchWithOfflineReads(plan, request("work-a"))).text()).toBe('{"revision":"8"}');
      network.mockResolvedValueOnce(new Response(null, { status: 403 }));
      expect((await fetchWithOfflineReads(plan, request("work-b"))).status).toBe(403);
      expect(hasCachedReads()).toBe(false);
    } finally {
      if (descriptor) Object.defineProperty(globalThis, "caches", descriptor);
      else delete (globalThis as { caches?: unknown }).caches;
    }
  });
});
