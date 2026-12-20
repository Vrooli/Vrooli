import { afterEach, describe, expect, it, vi } from "vitest";
import { canStartMachineSignIn, completeWebAuthCallback, getAccessToken, getWebAccessToken, signOut, SIGN_IN_CLIENT_ID, startSignIn, takeCompletedSignInPurpose } from "./auth";

const { authRequest } = vi.hoisted(() => ({ authRequest: vi.fn() }));
vi.mock("@vrooli/react-component-library/AuthClient/1", () => ({
  AuthClient: class {
    request = authRequest;
  },
}));

const ACCESS_TOKEN_KEY = "vrooli.web.access-token";
const AUTH_STATE_KEY = "vrooli.web.auth-state";
const AUTH_VERIFIER_KEY = "vrooli.web.auth-verifier";
const AUTH_REDIRECT_KEY = "vrooli.web.auth-redirect";

function stubCallbackWindow(search: string): { replaceState: ReturnType<typeof vi.fn> } {
  const location = { hash: "", pathname: "/app", search };
  const replaceState = vi.fn((_state: unknown, _title: string, url: string) => {
    const next = new URL(url, "http://127.0.0.1:3210");
    location.pathname = next.pathname;
    location.search = next.search;
    location.hash = next.hash;
  });
  vi.stubGlobal("window", {
    location,
    history: { replaceState },
  });
  vi.stubGlobal("document", { title: "WC" });
  return { replaceState };
}

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  sessionStorage.removeItem(AUTH_STATE_KEY);
  sessionStorage.removeItem(AUTH_VERIFIER_KEY);
  sessionStorage.removeItem(AUTH_REDIRECT_KEY);
  sessionStorage.removeItem("vrooli.web.auth-return");
  sessionStorage.removeItem(ACCESS_TOKEN_KEY);
  authRequest.mockReset();
});

it("keeps workspace navigation local and restores it after a clean PKCE callback", async () => {
  const assign = vi.fn();
  const callback = "http://127.0.0.1:3210/app";
  vi.stubGlobal("window", { location: { href: callback + "?workspace=current&session=s1&model=m1&token=private#secret", assign } });
  vi.stubGlobal("crypto", {
    randomUUID: () => "state-1",
    getRandomValues: (bytes: Uint8Array) => bytes.fill(7),
    subtle: { digest: vi.fn().mockResolvedValue(new Uint8Array(32).fill(9).buffer) },
  });
  authRequest.mockResolvedValueOnce({ authorization_url: "http://127.0.0.1:15000/auth/login" });

  expect(canStartMachineSignIn()).toBe(true);
  await startSignIn();

  expect(assign).toHaveBeenCalledTimes(1);
  const destination = new URL(String(assign.mock.calls[0]?.[0]));
  expect(destination.origin).toBe("http://127.0.0.1:15000");
  expect(destination.pathname).toBe("/auth/login");
  expect(destination.searchParams.get("app")).toBe("Aquila");
  expect(destination.searchParams.get("client")).toBe(SIGN_IN_CLIENT_ID);
  expect(destination.searchParams.has("purpose")).toBe(false);
  expect(destination.searchParams.get("redirect_uri")).toBe(callback);
  expect(destination.searchParams.get("code_challenge_method")).toBe("S256");
  expect(destination.searchParams.get("code_challenge")).toBeTruthy();
  expect(destination.searchParams.get("code_challenge")).not.toBe(sessionStorage.getItem(AUTH_VERIFIER_KEY));
  const state = sessionStorage.getItem("vrooli.web.auth-state");
  expect(state).toBeTruthy();
  expect(destination.searchParams.get("state")).toBe(state);
  expect(sessionStorage.getItem(AUTH_REDIRECT_KEY)).toBe(callback);
  expect(authRequest).toHaveBeenCalledWith("/api/v1/auth/subscription/authorization");
  expect(sessionStorage.getItem("vrooli.web.auth-return")).toBe("workspace=current&session=s1&model=m1");
  const { replaceState } = stubCallbackWindow("?code=one-use&state=state-1&session=wrong");
  authRequest.mockResolvedValueOnce({ access_token: "at", expires_at: "2099-01-01T00:00:00Z" });
  await expect(completeWebAuthCallback()).resolves.toBe(true);
  expect(replaceState).toHaveBeenCalledWith({}, "WC", "/app?workspace=current&session=s1&model=m1");
  expect(sessionStorage.getItem("vrooli.web.auth-return")).toBeNull();
});

it("carries a sign-in purpose to the account site and hands it back once after the callback", async () => {
  const assign = vi.fn();
  vi.stubGlobal("window", { location: { href: "http://127.0.0.1:3210/app?session=s1", assign } });
  vi.stubGlobal("crypto", {
    randomUUID: () => "state-2",
    getRandomValues: (bytes: Uint8Array) => bytes.fill(7),
    subtle: { digest: vi.fn().mockResolvedValue(new Uint8Array(32).fill(9).buffer) },
  });
  authRequest.mockResolvedValueOnce({ authorization_url: "http://127.0.0.1:15000/auth/login" });

  await startSignIn({ purpose: "credits" });

  const destination = new URL(String(assign.mock.calls[0]?.[0]));
  expect(destination.searchParams.get("client")).toBe("web-console");
  expect(destination.searchParams.get("purpose")).toBe("credits");
  // The redirect URI is compared exactly at exchange time; the purpose never rides on it.
  expect(destination.searchParams.get("redirect_uri")).toBe("http://127.0.0.1:3210/app");
  stubCallbackWindow("?code=one-use&state=state-2");
  authRequest.mockResolvedValueOnce({ access_token: "at", expires_at: "2099-01-01T00:00:00Z" });
  await expect(completeWebAuthCallback()).resolves.toBe(true);
  expect(takeCompletedSignInPurpose()).toBe("credits");
  expect(takeCompletedSignInPurpose()).toBeNull();
});

it("drops a purpose the account site does not know", async () => {
  const assign = vi.fn();
  vi.stubGlobal("window", { location: { href: "http://127.0.0.1:3210/app", assign } });
  vi.stubGlobal("crypto", {
    randomUUID: () => "state-3",
    getRandomValues: (bytes: Uint8Array) => bytes.fill(7),
    subtle: { digest: vi.fn().mockResolvedValue(new Uint8Array(32).fill(9).buffer) },
  });
  authRequest.mockResolvedValueOnce({ authorization_url: "http://127.0.0.1:15000/auth/login" });
  await startSignIn({ purpose: "javascript:alert(1)" as never });
  expect(new URL(String(assign.mock.calls[0]?.[0])).searchParams.has("purpose")).toBe(false);
  expect(sessionStorage.getItem("vrooli.web.auth-purpose")).toBeNull();
});

it("refuses a hosted callback that LPBS cannot redeem as a loopback app", async () => {
  vi.stubGlobal("window", { location: { href: "https://console.example.test/", assign: vi.fn() } });
  expect(canStartMachineSignIn()).toBe(false);
  await expect(startSignIn()).rejects.toThrow("requires a local loopback address");
  expect(sessionStorage.getItem(AUTH_STATE_KEY)).toBeNull();
  expect(sessionStorage.getItem(AUTH_VERIFIER_KEY)).toBeNull();
});

describe("completeWebAuthCallback", () => {
  it("returns false when no authorization code is present", async () => {
    stubCallbackWindow("");
    await expect(completeWebAuthCallback()).resolves.toBe(false);
    expect(authRequest).not.toHaveBeenCalled();
  });

  it("exchanges a PKCE code through the same-origin API and keeps the access token in memory only", async () => {
    const expiresAt = new Date(Date.now() + 3_600_000).toISOString();
    sessionStorage.setItem(AUTH_STATE_KEY, "state-1");
    sessionStorage.setItem(AUTH_VERIFIER_KEY, "verifier-1");
    sessionStorage.setItem(AUTH_REDIRECT_KEY, "http://127.0.0.1:3210/?workspace=current");
    const { replaceState } = stubCallbackWindow("?workspace=current&code=one-use&state=state-1");
    authRequest.mockResolvedValue({ access_token: "at", expires_at: expiresAt });

    await expect(completeWebAuthCallback()).resolves.toBe(true);
    expect(authRequest).toHaveBeenCalledWith(
      "/api/v1/auth/subscription/session/exchange",
      expect.objectContaining({ method: "POST", body: JSON.stringify({ code: "one-use", code_verifier: "verifier-1", redirect_uri: "http://127.0.0.1:3210/?workspace=current" }) }),
    );
    expect(replaceState).toHaveBeenCalledWith({}, "WC", "/app?workspace=current");
    expect(getWebAccessToken()).toBe("at");
    expect(sessionStorage.getItem(ACCESS_TOKEN_KEY)).toBeNull();
    // Single-use: state and verifier are cleared after the callback.
    expect(sessionStorage.getItem(AUTH_STATE_KEY)).toBeNull();
    expect(sessionStorage.getItem(AUTH_VERIFIER_KEY)).toBeNull();
    expect(sessionStorage.getItem(AUTH_REDIRECT_KEY)).toBeNull();
  });

  it("rejects a callback whose state does not match the stored value", async () => {
    sessionStorage.setItem(AUTH_STATE_KEY, "expected");
    sessionStorage.setItem(AUTH_VERIFIER_KEY, "verifier");
    sessionStorage.setItem(AUTH_REDIRECT_KEY, "http://127.0.0.1:3210/");
    stubCallbackWindow("?code=one-use&state=forged");
    await expect(completeWebAuthCallback()).rejects.toThrow("state validation failed");
    expect(authRequest).not.toHaveBeenCalled();
  });

  it("rejects an incomplete or expired callback", async () => {
    sessionStorage.setItem(AUTH_STATE_KEY, "s");
    stubCallbackWindow("?code=one-use&state=s");
    await expect(completeWebAuthCallback()).rejects.toThrow("incomplete or expired");
  });

  it("does not return a failed exchange as a signed-in session", async () => {
    sessionStorage.setItem(AUTH_STATE_KEY, "state-1");
    sessionStorage.setItem(AUTH_VERIFIER_KEY, "verifier-1");
    sessionStorage.setItem(AUTH_REDIRECT_KEY, "http://127.0.0.1:3210/");
    stubCallbackWindow("?code=one-use&state=state-1");
    authRequest.mockResolvedValue({ access_token: "", expires_at: "" });
    await expect(completeWebAuthCallback()).rejects.toThrow("incomplete or expired");
    expect(sessionStorage.getItem(ACCESS_TOKEN_KEY)).toBeNull();
  });

  it("clears a legacy token on module startup and reacquires through the server owner after reload", async () => {
    sessionStorage.setItem(ACCESS_TOKEN_KEY, JSON.stringify({ accessToken: "legacy-bearer", expiresAt: "2099-01-01T00:00:00Z" }));
    authRequest.mockResolvedValueOnce({ access_token: "reacquired", expires_at: new Date(Date.now() + 3_600_000).toISOString() });
    vi.resetModules();
    const reloadedAuth = await import("./auth");

    expect(sessionStorage.getItem(ACCESS_TOKEN_KEY)).toBeNull();
    await expect(reloadedAuth.getAccessToken()).resolves.toBe("reacquired");
    expect(reloadedAuth.getWebAccessToken()).toBe("reacquired");
    expect(authRequest).toHaveBeenCalledWith("/api/v1/auth/subscription/access-token", { method: "GET", signal: expect.any(AbortSignal) as unknown });
  });

  it("opens a signed-out workspace without a subscription round trip for every request", async () => {
    vi.resetModules();
    const { getAccessToken } = await import("./auth");
    const { APIError } = await import("./errors");
    vi.useFakeTimers();
    const signedOut = new APIError(401, { code: "subscription_sign_in_required" });
    authRequest.mockRejectedValueOnce(signedOut)
      .mockResolvedValueOnce({ access_token: "new-session", expires_at: "2099-01-01T00:00:00Z" });
    for (let i = 0; i < 5; i++) {
      await expect(getAccessToken()).resolves.toBeNull();
      vi.advanceTimersByTime(500);
    }
    expect(authRequest).toHaveBeenCalledTimes(1);
    vi.advanceTimersByTime(15_000);
    await expect(getAccessToken()).resolves.toBe("new-session");
  });

  it("accepts a sign-in callback immediately after opening a signed-out workspace", async () => {
    vi.resetModules();
    const { getAccessToken } = await import("./auth");
    const { APIError } = await import("./errors");
    authRequest.mockRejectedValueOnce(new APIError(401, { code: "subscription_sign_in_required" }));
    await expect(getAccessToken()).resolves.toBeNull();
    sessionStorage.setItem(AUTH_STATE_KEY, "pending");
    sessionStorage.setItem(AUTH_VERIFIER_KEY, "verifier");
    sessionStorage.setItem(AUTH_REDIRECT_KEY, "http://127.0.0.1:3210/");
    stubCallbackWindow("?code=one-use&state=pending");
    authRequest.mockResolvedValueOnce({ access_token: "just-signed-in", expires_at: "2099-01-01T00:00:00Z" });
    await expect(getAccessToken()).resolves.toBe("just-signed-in");
    expect(authRequest).toHaveBeenCalledTimes(2);
  });

  it("does not remember a server error as a signed-out session", async () => {
    vi.resetModules();
    const { getAccessToken } = await import("./auth");
    const { APIError } = await import("./errors");
    const failure = new APIError(503, { code: "subscription_authority_unavailable" });
    authRequest.mockRejectedValueOnce(failure)
      .mockResolvedValueOnce({ access_token: "recovered", expires_at: "2099-01-01T00:00:00Z" });
    await expect(getAccessToken()).rejects.toBe(failure);
    await expect(getAccessToken()).resolves.toBe("recovered");
  });

  it("reacquires a new access token after the in-memory token expires", async () => {
    vi.useFakeTimers();
    const now = Date.now();
    vi.setSystemTime(now);
    sessionStorage.setItem(AUTH_STATE_KEY, "state-1");
    sessionStorage.setItem(AUTH_VERIFIER_KEY, "verifier-1");
    sessionStorage.setItem(AUTH_REDIRECT_KEY, "http://127.0.0.1:3210/");
    stubCallbackWindow("?code=one-use&state=state-1");
    authRequest.mockResolvedValueOnce({ access_token: "first", expires_at: new Date(now + 90_000).toISOString() });
    await completeWebAuthCallback();

    await expect(getAccessToken()).resolves.toBe("first");
    vi.setSystemTime(now + 120_000);
    authRequest.mockResolvedValueOnce({ access_token: "second", expires_at: new Date(now + 3_600_000).toISOString() });
    await expect(getAccessToken()).resolves.toBe("second");
    expect(authRequest).toHaveBeenCalledTimes(2);
    expect(authRequest).toHaveBeenLastCalledWith("/api/v1/auth/subscription/access-token", { method: "GET", signal: expect.any(AbortSignal) as unknown });
  });

  it("releases all callers of a stalled refresh and allows one fresh retry", async () => {
    vi.resetModules();
    const auth = await import("./auth");
    vi.useFakeTimers();
    authRequest.mockImplementationOnce((_, { signal }: RequestInit) => new Promise((_, reject) => {
      signal?.addEventListener("abort", () => { reject(new Error("Refresh aborted")); });
    })).mockResolvedValueOnce({ access_token: "recovered", expires_at: "2099-01-01T00:00:00Z" });
    const pending = Promise.allSettled([auth.getAccessToken(), auth.getAccessToken()]);
    await vi.advanceTimersByTimeAsync(20_000);
    expect((await pending).map(result => result.status)).toEqual(["rejected", "rejected"]);
    expect(authRequest).toHaveBeenCalledTimes(1);
    await expect(Promise.all([auth.getAccessToken(), auth.getAccessToken()])).resolves.toEqual(["recovered", "recovered"]);
    expect(authRequest).toHaveBeenCalledTimes(2);
  });

  it("deduplicates concurrent reacquisition for current API consumers", async () => {
    vi.resetModules();
    const reloadedAuth = await import("./auth");
    authRequest.mockResolvedValueOnce({ access_token: "shared-memory-token", expires_at: new Date(Date.now() + 3_600_000).toISOString() });

    const tokens = await Promise.all([reloadedAuth.getAccessToken(), reloadedAuth.getAccessToken(), reloadedAuth.getAccessToken()]);

    expect(tokens).toEqual(["shared-memory-token", "shared-memory-token", "shared-memory-token"]);
    expect(authRequest).toHaveBeenCalledTimes(1);
  });
});

describe("signOut", () => {
  it("discards a late callback exchange after disconnect", async () => {
    sessionStorage.setItem(AUTH_STATE_KEY, "pending");
    sessionStorage.setItem(AUTH_VERIFIER_KEY, "verifier");
    sessionStorage.setItem(AUTH_REDIRECT_KEY, "http://127.0.0.1:3210/");
    stubCallbackWindow("?code=one-use&state=pending");
    let finish!: (value: unknown) => void;
    authRequest.mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
    const exchange = completeWebAuthCallback();
    await signOut();
    finish({ access_token: "late", expires_at: "2099-01-01T00:00:00Z" });
    await expect(exchange).resolves.toBe(false);
    expect(getWebAccessToken()).toBeNull();
  });

  it("forgets unredeemed sign-in state even when disconnect is offline", async () => {
    const keys = [AUTH_STATE_KEY, AUTH_VERIFIER_KEY, AUTH_REDIRECT_KEY];
    for (const key of keys) sessionStorage.setItem(key, "pending");
    authRequest.mockRejectedValueOnce(new Error("offline"));
    await expect(signOut()).rejects.toThrow("offline");
    for (const key of keys) expect(sessionStorage.getItem(key)).toBeNull();
  });

  it("revokes the server session and clears the in-memory token", async () => {
    sessionStorage.setItem(AUTH_STATE_KEY, "state-1");
    sessionStorage.setItem(AUTH_VERIFIER_KEY, "verifier-1");
    sessionStorage.setItem(AUTH_REDIRECT_KEY, "http://127.0.0.1:3210/");
    stubCallbackWindow("?code=one-use&state=state-1");
    authRequest.mockResolvedValueOnce({ access_token: "at", expires_at: "2099-01-01T00:00:00Z" });
    await completeWebAuthCallback();
    sessionStorage.setItem("web-console.ai.remote-consent-receipt", "alice-receipt");
    sessionStorage.setItem("web-console.ai.remote-consent-source", "own-key");
    authRequest.mockResolvedValue(undefined);
    await signOut();
    expect(authRequest).toHaveBeenCalledWith(
      "/api/v1/auth/subscription/session",
      expect.objectContaining({ method: "DELETE" }),
    );
    expect(getWebAccessToken()).toBeNull();
    expect(sessionStorage.getItem(ACCESS_TOKEN_KEY)).toBeNull();
    expect(sessionStorage.getItem("web-console.ai.remote-consent-receipt")).toBeNull();
    expect(sessionStorage.getItem("web-console.ai.remote-consent-source")).toBeNull();
  });

  it("still clears the in-memory token when the revoke request fails", async () => {
    sessionStorage.setItem(AUTH_STATE_KEY, "state-1");
    sessionStorage.setItem(AUTH_VERIFIER_KEY, "verifier-1");
    sessionStorage.setItem(AUTH_REDIRECT_KEY, "http://127.0.0.1:3210/");
    stubCallbackWindow("?code=one-use&state=state-1");
    authRequest.mockResolvedValueOnce({ access_token: "at", expires_at: "2099-01-01T00:00:00Z" });
    await completeWebAuthCallback();
    authRequest.mockRejectedValue(new Error("offline"));
    await expect(signOut()).rejects.toThrow("offline");
    expect(getWebAccessToken()).toBeNull();
    expect(sessionStorage.getItem(ACCESS_TOKEN_KEY)).toBeNull();
  });
});
