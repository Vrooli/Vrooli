import { afterEach, describe, expect, it, vi } from "vitest";

const auth = vi.hoisted(() => ({
  completeWebAuthCallback: vi.fn(),
  getAccessToken: vi.fn(),
  startSignIn: vi.fn(),
  signOut: vi.fn(),
}));
const monetization = vi.hoisted(() => ({ deleteSubscriptionSession: vi.fn() }));

vi.mock("../lib/auth", () => auth);
vi.mock("../api/monetization", () => monetization);

import { useAuthStore } from "./authStore";

function clearDesktop(): void {
  delete (window as Window & { desktop?: unknown }).desktop;
}

afterEach(() => {
  clearDesktop();
  vi.clearAllMocks();
  useAuthStore.setState({ accessToken: null, loading: true, error: null });
});

describe("useAuthStore", () => {
  it("initializes from the current web access token", async () => {
    auth.completeWebAuthCallback.mockResolvedValue(false);
    auth.getAccessToken.mockResolvedValue("web-token");

    await useAuthStore.getState().initialize();

    expect(useAuthStore.getState()).toMatchObject({ accessToken: "web-token", loading: false, error: null });
  });

  it("syncs desktop auth changes and reports session expiry", async () => {
    let listener: ((event: { event: string }) => void) | undefined;
    Object.defineProperty(window, "desktop", {
      configurable: true,
      value: { auth: { onAuthChanged: (next: typeof listener) => { listener = next; } } },
    });
    auth.completeWebAuthCallback.mockResolvedValue(false);
    auth.getAccessToken.mockResolvedValueOnce("first-token").mockResolvedValueOnce(null);

    await useAuthStore.getState().initialize();
    listener?.({ event: "session-expired" });
    await Promise.resolve();

    expect(useAuthStore.getState()).toMatchObject({
      accessToken: null,
      loading: false,
      error: { message: "Subscription session expired", code: "session_expired", category: "authorization", retry: false },
    });
  });

  it("completes sign-in and clears the loading state", async () => {
    auth.startSignIn.mockResolvedValue(undefined);

    await expect(useAuthStore.getState().signIn()).resolves.toBeNull();

    expect(auth.startSignIn).toHaveBeenCalledOnce();
    expect(useAuthStore.getState()).toMatchObject({ loading: false, error: null });
  });

  it("keeps auth failures structured and labels sign-in operations", async () => {
    const consoleError = vi.spyOn(console, "error").mockImplementation(() => undefined);
    const signInError = Object.assign(new Error("provider unavailable"), {
      code: "oauth_unavailable",
      category: "dependency",
      requestId: "request-17",
      operationId: "operation-9",
    });
    auth.startSignIn.mockRejectedValue(signInError);
    const result = await useAuthStore.getState().signIn();
    expect(result).toMatchObject({
      message: "provider unavailable",
      code: "oauth_unavailable",
      category: "dependency",
      requestId: "request-17",
      operationId: "operation-9",
    });
    expect(useAuthStore.getState()).toMatchObject({ loading: false, error: result });
    expect(consoleError).toHaveBeenCalledWith(expect.stringContaining('"operation":"auth.sign_in"'));
    consoleError.mockRestore();

    auth.signOut.mockRejectedValue(new Error("sign-out failed"));
    useAuthStore.setState({ accessToken: "keep-me" });
    const signOutError = await useAuthStore.getState().signOut();
    expect(signOutError).toMatchObject({ message: "sign-out failed", code: "unknown_error", category: "internal" });
    expect(useAuthStore.getState()).toMatchObject({
      accessToken: null,
      loading: false,
      error: { message: "sign-out failed", code: "unknown_error", category: "internal" },
    });
  });

  it("signs out successfully and removes the access token", async () => {
    auth.signOut.mockResolvedValue(undefined);
    useAuthStore.setState({ accessToken: "active" });

    await useAuthStore.getState().signOut();

    expect(auth.signOut).toHaveBeenCalledOnce();
    expect(useAuthStore.getState()).toMatchObject({ accessToken: null, loading: false, error: null });
  });

  it("deletes the desktop subscription session once and returns cleanup failures", async () => {
    Object.defineProperty(window, "desktop", {
      configurable: true,
      value: { auth: { signOut: vi.fn() } },
    });
    auth.signOut.mockResolvedValue(undefined);
    monetization.deleteSubscriptionSession.mockRejectedValue(new Error("remote revoke failed"));
    useAuthStore.setState({ accessToken: "desktop-token" });

    const error = await useAuthStore.getState().signOut();

    expect(monetization.deleteSubscriptionSession).toHaveBeenCalledOnce();
    expect(error).toMatchObject({ message: "remote revoke failed", code: "unknown_error" });
    expect(useAuthStore.getState()).toMatchObject({ accessToken: null, loading: false, error });
  });

  it("converts callback failures into an authentication error", async () => {
    auth.completeWebAuthCallback.mockRejectedValue(new Error("bad callback"));

    await useAuthStore.getState().initialize();

    expect(useAuthStore.getState()).toMatchObject({
      loading: false,
      error: { message: "bad callback", code: "unknown_error", category: "internal" },
    });
  });
});
