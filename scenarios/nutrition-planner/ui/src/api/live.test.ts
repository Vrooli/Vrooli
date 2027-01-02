import { afterEach, describe, expect, it, vi } from "vitest";
import { Code, ConnectError } from "@connectrpc/connect";

import { isOnline } from "./connectivity";
import { refreshLiveData, registerLiveBusy, isLiveBusy, requestLiveChanges, subscribeLiveRefresh } from "./live";

afterEach(() => {
  window.dispatchEvent(new Event("offline"));
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

function requestUrl(input: RequestInfo | URL): URL {
  if (typeof input !== "string") throw new Error("Expected a string request URL");
  return new URL(input, window.location.href);
}

function requestBody(init: RequestInit | undefined): unknown {
  const body = init?.body;
  if (typeof body === "string") return JSON.parse(body);
  if (body instanceof Uint8Array) return JSON.parse(new TextDecoder().decode(body));
  if (body instanceof ArrayBuffer) return JSON.parse(new TextDecoder().decode(body));
  if (ArrayBuffer.isView(body)) {
    return JSON.parse(new TextDecoder().decode(new Uint8Array(body.buffer, body.byteOffset, body.byteLength)));
  }
  throw new Error("Expected a JSON request body");
}

describe("live changes request contract", () => {
  it("uses the generated ChangeFeedService through freshTransport with the cursor in the request", async () => {
    const signals: boolean[] = [];
    const fetchMock = vi.fn<typeof fetch>().mockImplementation((_input, init) => {
      if (!init?.signal) throw new Error("Missing abort signal");
      signals.push(init.signal.aborted);
      return Promise.resolve(Response.json({ cursor: "next" }));
    });
    vi.stubGlobal("fetch", fetchMock);
    const controller = new AbortController();

    await expect(requestLiveChanges(null, controller.signal)).resolves.toMatchObject({ cursor: "next" });
    const firstCall = fetchMock.mock.calls[0];
    if (!firstCall) throw new Error("Missing live request");
    const [url, init] = firstCall;
    expect(requestUrl(url).pathname).toBe("/vrooli.live_change.v1.ChangeFeedService/WatchChanges");
    expect(init?.method).toBe("POST");
    expect(requestBody(init)).toEqual({});
    expect(signals).toEqual([false]);

    fetchMock.mockResolvedValueOnce(Response.json({ cursor: "third" }));
    await expect(requestLiveChanges("cursor /+", controller.signal)).resolves.toMatchObject({ cursor: "third" });
    expect(requestBody(fetchMock.mock.calls[1]?.[1])).toEqual({ after: "cursor /+" });
  });

  it("uses fetchLive via fresh reads so cursor success and loss update connectivity", async () => {
    vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
    const fetchMock = vi.fn<typeof fetch>();
    vi.stubGlobal("fetch", fetchMock);
    fetchMock.mockResolvedValueOnce(Response.json({ cursor: "next" }));
    await expect(requestLiveChanges(null, new AbortController().signal)).resolves.toMatchObject({ cursor: "next" });
    expect(isOnline()).toBe(true);

    fetchMock.mockRejectedValueOnce(new TypeError("network down"));
    await expect(requestLiveChanges("next", new AbortController().signal)).rejects.toThrow("network down");
    expect(isOnline()).toBe(false);
  });

  it("propagates Connect authentication failures from the typed client", async () => {
    vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValue(Response.json(
      { code: "unauthenticated", message: "sign in again" },
      { status: 401 },
    ));
    vi.stubGlobal("fetch", fetchMock);
    await expect(requestLiveChanges(null, new AbortController().signal)).rejects.toMatchObject({
      code: Code.Unauthenticated,
    });
    expect(isOnline()).toBe(false);
  });
});

describe("live refresh fan-out", () => {
  it("notifies every subscriber and rejects when a consumer fails", async () => {
    const received: string[] = [];
    const offA = subscribeLiveRefresh(() => { received.push("a"); throw new Error("broken"); });
    const offB = subscribeLiveRefresh((signal) => { received.push(signal.aborted ? "aborted" : "b"); });
    try {
      const controller = new AbortController();
      await expect(refreshLiveData(controller.signal)).rejects.toThrow("broken");
      expect(received).toEqual(["a", "b"]);
    } finally {
      offA();
      offB();
    }
  });

  it("propagates Connect permission denial without an adapter", async () => {
    const denied = new ConnectError("permission denied", Code.PermissionDenied);
    const off = subscribeLiveRefresh(() => Promise.reject(denied));
    try {
      await expect(refreshLiveData(new AbortController().signal)).rejects.toBe(denied);
    } finally {
      off();
    }
  });

  it("tracks mutation busy tokens until released", () => {
    expect(isLiveBusy()).toBe(false);
    const release = registerLiveBusy();
    expect(isLiveBusy()).toBe(true);
    release();
    expect(isLiveBusy()).toBe(false);
  });
});
