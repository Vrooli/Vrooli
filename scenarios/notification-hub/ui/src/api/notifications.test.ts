import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { conversationsClient, identityClient, PushWorkerNotReadyError, recipientsClient, registerBrowserPushSubscription, sessionFetch } from "./notifications";
import { advanceSessionGeneration } from "./sessionGeneration";

describe("browser push registration", () => {
  const register = vi.spyOn(recipientsClient, "registerPushSubscription");

  beforeEach(() => {
    register.mockResolvedValue({} as never);
    Object.defineProperty(navigator, "serviceWorker", {
      configurable: true,
      value: {
        ready: Promise.resolve({
          pushManager: {
            subscribe: vi.fn().mockResolvedValue({
              toJSON: () => ({
                endpoint: "https://push.example/subscription",
                keys: { p256dh: "client-key", auth: "client-auth" },
              }),
            }),
          },
        }),
      },
    });
  });

  afterEach(() => {
    register.mockReset();
  });

  it("subscribes, persists the complete browser address, and returns its JSON form", async () => {
    const result = await registerBrowserPushSubscription(new Uint8Array([1, 2, 3]));

    expect(result.endpoint).toBe("https://push.example/subscription");
    expect(register).toHaveBeenCalledWith({
      endpoint: "https://push.example/subscription",
      p256dh: "client-key",
      auth: "client-auth",
      origin: window.location.origin,
    });
  });

  it("ends enrollment without registering when the worker never activates", async () => {
    vi.useFakeTimers();
    try {
      Object.defineProperty(navigator, "serviceWorker", {
        configurable: true,
        value: { ready: new Promise(() => {}) },
      });
      const check = expect(registerBrowserPushSubscription(new Uint8Array([1]))).rejects.toBeInstanceOf(PushWorkerNotReadyError);
      await vi.advanceTimersByTimeAsync(8_000);
      await check;
      expect(register).not.toHaveBeenCalled();
    } finally {
      vi.useRealTimers();
    }
  });

  it("rejects a provider response that omits encryption keys", async () => {
    Object.defineProperty(navigator, "serviceWorker", {
      configurable: true,
      value: {
        ready: Promise.resolve({
          pushManager: {
            subscribe: vi.fn().mockResolvedValue({ toJSON: () => ({ endpoint: "https://push.example/incomplete" }) }),
          },
        }),
      },
    });

    await expect(registerBrowserPushSubscription(new Uint8Array([1]))).rejects.toThrow(
      "browser returned an incomplete push subscription",
    );
    expect(register).not.toHaveBeenCalled();
  });

  it("replaces a retired local subscription before registering the new endpoint", async () => {
    const unsubscribe = vi.fn().mockResolvedValue(true);
    const subscribe = vi.fn().mockImplementation(() => {
      expect(unsubscribe).toHaveBeenCalledOnce();
      return { toJSON: () => ({
        endpoint: "https://push.example/replacement",
        keys: { p256dh: "client-key", auth: "client-auth" },
      }) };
    });
    Object.defineProperty(navigator, "serviceWorker", {
      configurable: true,
      value: { ready: Promise.resolve({
        pushManager: { getSubscription: vi.fn().mockResolvedValue({ unsubscribe }), subscribe },
      }) },
    });

    await registerBrowserPushSubscription(new Uint8Array([1]), true);

    expect(register).toHaveBeenCalledWith(expect.objectContaining({ endpoint: "https://push.example/replacement" }));
  });

  it("announces an expired owner session on a protected API 401", async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response("", { status: 401 }));
    const expired = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    window.addEventListener("notification-hub:session-expired", expired);
    try {
      await expect(identityClient.getSession({})).rejects.toBeDefined();
      expect(expired).toHaveBeenCalledTimes(1);
      expect(fetchMock).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ credentials: "same-origin" }));
    } finally {
      window.removeEventListener("notification-hub:session-expired", expired);
      vi.unstubAllGlobals();
    }
  });

  it("ignores an old request's delayed 401 after the session generation changes", async () => {
    let resolveFetch!: (response: Response) => void;
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>((resolve) => { resolveFetch = resolve; })));
    const expired = vi.fn();
    window.addEventListener("notification-hub:session-expired", expired);
    try {
      const sessionRequest = sessionFetch("/api/v1/private");
      advanceSessionGeneration();
      resolveFetch(new Response("unauthorized", { status: 401 }));
      await sessionRequest;
      expect(expired).not.toHaveBeenCalled();
    } finally {
      window.removeEventListener("notification-hub:session-expired", expired);
      vi.unstubAllGlobals();
    }
  });

  it("does not expire the Hub session when step-up credentials are rejected", async () => {
    const expired = vi.fn();
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("", { status: 401 })));
    window.addEventListener("notification-hub:session-expired", expired);
    try {
      await expect(conversationsClient.answerRootWithPassword({})).rejects.toBeDefined();
      expect(expired).not.toHaveBeenCalled();
    } finally {
      window.removeEventListener("notification-hub:session-expired", expired);
      vi.unstubAllGlobals();
    }
  });

  it("forwards routed test mode and the selected decision fixture only when explicitly requested", async () => {
    window.history.replaceState({}, "", "/settings/reach?vrooli_test_mode=1&e4_fixture=decision-links-phone");
    const fetchMock = vi.fn().mockResolvedValue(new Response("", { status: 401 }));
    vi.stubGlobal("fetch", fetchMock);
    try {
      await expect(identityClient.getSession({})).rejects.toBeDefined();
      const [, init] = fetchMock.mock.calls[0] as [RequestInfo | URL, RequestInit];
      expect(new Headers(init.headers).get("X-Vrooli-Test-Mode")).toBe("1");
      expect(new Headers(init.headers).get("X-Notification-Hub-E4-Fixture")).toBe("decision-links-phone");

      window.history.replaceState({}, "", "/");
      fetchMock.mockClear();
      await expect(identityClient.getSession({})).rejects.toBeDefined();
      const [, ordinaryInit] = fetchMock.mock.calls[0] as [RequestInfo | URL, RequestInit];
      expect(new Headers(ordinaryInit.headers).has("X-Vrooli-Test-Mode")).toBe(false);
      expect(new Headers(ordinaryInit.headers).has("X-Notification-Hub-E4-Fixture")).toBe(false);
    } finally {
      window.history.replaceState({}, "", "/");
      vi.unstubAllGlobals();
    }
  });

  it("announces an ended routed-test lease without treating unrelated 503s as test teardown", async () => {
    window.history.replaceState({}, "", "/settings/reach?vrooli_test_mode=1&e4_fixture=old");
    const expired = vi.fn();
    window.addEventListener("notification-hub:routed-test-lease-expired", expired);
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("", { status: 503, headers: { "X-Vrooli-Test-Lease-State": "inactive" } })));
    try {
      await expect(identityClient.getSession({})).rejects.toBeDefined();
      expect(expired).toHaveBeenCalledTimes(1);
      vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("", { status: 503 })));
      await expect(identityClient.getSession({})).rejects.toBeDefined();
      expect(expired).toHaveBeenCalledTimes(1);
    } finally {
      window.removeEventListener("notification-hub:routed-test-lease-expired", expired);
      window.history.replaceState({}, "", "/");
      vi.unstubAllGlobals();
    }
  });
});
