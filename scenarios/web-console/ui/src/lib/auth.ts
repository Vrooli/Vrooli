import { AuthClient } from "@vrooli/react-component-library/AuthClient/1";
import { APIError, requireSuccessfulResponse } from "./errors";

const LEGACY_ACCESS_TOKEN_KEY = "vrooli.web.access-token";
const AUTH_STATE_KEY = "vrooli.web.auth-state";
const AUTH_VERIFIER_KEY = "vrooli.web.auth-verifier";
const AUTH_RETURN_KEY = "vrooli.web.auth-return";
const AUTH_REDIRECT_KEY = "vrooli.web.auth-redirect";
// A signed-out workspace makes many sequential requests while it opens.
// Recheck periodically for a sign-in in another tab. Callbacks bypass this.
const SIGNED_OUT_RECHECK_MS = 15_000;

interface StoredAccessToken {
  accessToken: string;
  expiresAt: string;
}

const authFetch: typeof fetch = async (input, init) => {
  const response = await fetch(input, init);
  return requireSuccessfulResponse(response, "Sign-in request failed");
};

const authClient = new AuthClient({ baseURL: window.location.origin, fetchImpl: authFetch });
let webAccessToken: StoredAccessToken | null = null;
let signedOutUntil = 0;
let accessTokenRequest: Promise<string | null> | null = null;
let authGeneration = 0;
let authCallbackRequest: Promise<boolean> | null = null;

function clearLegacyAccessToken(): void {
  try { sessionStorage.removeItem(LEGACY_ACCESS_TOKEN_KEY); } catch { /* storage is optional */ }
}

// Old releases stored the short-lived bearer here. Remove it on every module
// load and never treat it as an input to the new memory-only auth owner.
clearLegacyAccessToken();

function currentWebAccessToken(): StoredAccessToken | null {
  if (!webAccessToken) return null;
  if (!webAccessToken.accessToken || Number.isNaN(new Date(webAccessToken.expiresAt).getTime()) || Date.now() >= new Date(webAccessToken.expiresAt).getTime() - 30_000) {
    webAccessToken = null;
    return null;
  }
  return webAccessToken;
}

function cacheWebAccessToken(accessToken: string, expiresAt: string): string | null {
  const expires = new Date(expiresAt).getTime();
  if (!accessToken || !Number.isFinite(expires) || Date.now() >= expires - 30_000) {
    webAccessToken = null;
    return null;
  }
  authGeneration++;
  signedOutUntil = 0;
  webAccessToken = { accessToken, expiresAt };
  return accessToken;
}

export function getWebAccessToken(): string | null {
  return currentWebAccessToken()?.accessToken ?? null;
}

function clearWebAccessToken(): void {
  authGeneration++;
  signedOutUntil = 0;
  webAccessToken = null;
  accessTokenRequest = null;
  clearLegacyAccessToken();
}

async function reacquireWebAccessToken(): Promise<string | null> {
  const current = currentWebAccessToken();
  if (current) return current.accessToken;
  if (Date.now() < signedOutUntil) return null;
  if (accessTokenRequest) return accessTokenRequest;
  const generation = authGeneration;
  // Shared by unrelated requests. A caller cancelling must not cancel this
  // refresh, but a stalled refresh must not poison every subsequent retry.
  const controller = new AbortController();
  const deadline = setTimeout(() => { controller.abort(); }, 20_000);
  const request = authClient.request<{ access_token?: string; expires_at?: string }>("/api/v1/auth/subscription/access-token", { method: "GET", signal: controller.signal })
    .then((result) => generation === authGeneration
      ? cacheWebAccessToken(result.access_token ?? "", result.expires_at ?? "")
      : null)
    .catch((cause: unknown) => {
      // Anonymous browser sessions are expected. Keep that state as `null`,
      // while allowing dependency and transport failures to reach the caller's
      // existing action reporter instead of silently treating them as signed out.
      if (cause instanceof APIError && cause.code === "subscription_sign_in_required") {
        if (generation === authGeneration) signedOutUntil = Date.now() + SIGNED_OUT_RECHECK_MS;
        return null;
      }
      throw cause;
    })
    .finally(() => {
      clearTimeout(deadline);
      if (accessTokenRequest === request) accessTokenRequest = null;
    });
  accessTokenRequest = request;
  return request;
}

export async function getAccessToken(): Promise<string | null> {
  if (window.desktop?.auth?.getAccessToken) {
    return window.desktop.auth.getAccessToken();
  }
  await completeWebAuthCallback();
  return reacquireWebAccessToken();
}

// Token refreshes may finish during sign-in, so only a new sign-in or
// disconnect supersedes a pending authorization.
let signInGeneration = 0;

function clearPendingSignIn(): void {
  sessionStorage.removeItem(AUTH_STATE_KEY);
  sessionStorage.removeItem(AUTH_VERIFIER_KEY);
  sessionStorage.removeItem(AUTH_REDIRECT_KEY);
  sessionStorage.removeItem(AUTH_RETURN_KEY);
}

async function completeWebAuthCallbackOnce(): Promise<boolean> {
  if (window.desktop?.auth) return false;
  const params = new URLSearchParams(window.location.search);
  const code = params.get("code");
  const receivedState = params.get("state");
  if (!code && !receivedState) return false;

  const generation = signInGeneration;
  const expectedState = sessionStorage.getItem(AUTH_STATE_KEY);
  const verifier = sessionStorage.getItem(AUTH_VERIFIER_KEY);
  const redirectURI = sessionStorage.getItem(AUTH_REDIRECT_KEY);
  const localQuery = sessionStorage.getItem(AUTH_RETURN_KEY);
  clearPendingSignIn();
  params.delete("code");
  params.delete("state");
  const validState = expectedState && expectedState === receivedState;
  const remainingSearch = localQuery !== null
    ? (validState ? workspaceQuery(new URLSearchParams(localQuery)) : "")
    : params.toString();
  window.history.replaceState({}, document.title, `${window.location.pathname}${remainingSearch ? `?${remainingSearch}` : ""}`);
  if (!validState) {
    throw new Error("Authentication callback state validation failed");
  }
  if (!code || !verifier || !redirectURI) {
    throw new Error("Authentication callback was incomplete or expired");
  }

  const result = await authClient.request<{ access_token?: string; expires_at?: string }>("/api/v1/auth/subscription/session/exchange", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code, code_verifier: verifier, redirect_uri: redirectURI }),
  });
  if (generation !== signInGeneration) return false;
  const accessToken = result.access_token;
  const expiresAt = result.expires_at;
  if (!accessToken || !expiresAt || Number.isNaN(new Date(expiresAt).getTime()) || Date.now() >= new Date(expiresAt).getTime()) {
    throw new Error("Authentication callback was incomplete or expired");
  }
  cacheWebAccessToken(accessToken, expiresAt);
  return true;
}

export function completeWebAuthCallback(): Promise<boolean> {
  if (!authCallbackRequest) {
    const request = completeWebAuthCallbackOnce().finally(() => {
      if (authCallbackRequest === request) authCallbackRequest = null;
    });
    authCallbackRequest = request;
  }
  return authCallbackRequest;
}

function toBase64URL(bytes: Uint8Array): string {
  let binary = "";
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/g, "");
}

// Only navigation identifiers survive a round trip. Never send them to LPBS
// or persist arbitrary query parameters, callback credentials or fragments.
function workspaceQuery(params: URLSearchParams): string {
  const local = new URLSearchParams();
  for (const key of ["workspace", "session", "model"]) {
    const value = params.get(key);
    if (value) local.set(key, value);
  }
  return local.toString();
}

function isLoopbackCallback(url: URL): boolean {
  return url.protocol === "http:" && !url.username && !url.password && ["127.0.0.1", "[::1]"].includes(url.hostname) && Boolean(url.port);
}

// Machine authorization is a native or loopback flow. A tunnel requires
// the separate, workspace-scoped hosted approval protocol.
export function canStartMachineSignIn(): boolean {
  return Boolean(window.desktop?.auth) || isLoopbackCallback(new URL(window.location.href));
}

export async function startSignIn(): Promise<void> {
  const generation = ++signInGeneration;
  clearPendingSignIn();
  if (window.desktop?.auth) {
    const result = await window.desktop.auth.signIn();
    if (generation === signInGeneration) sessionStorage.setItem(AUTH_STATE_KEY, result.state);
    return;
  }
  const callback = new URL(window.location.href);
  const localQuery = workspaceQuery(callback.searchParams);
  callback.search = "";
  callback.hash = "";
  if (!isLoopbackCallback(callback)) {
    throw new Error("Web Console account sign-in requires a local loopback address");
  }
  const redirectURI = callback.toString();
  const state = crypto.randomUUID();
  const verifier = toBase64URL(crypto.getRandomValues(new Uint8Array(32)));
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(verifier));
  const challenge = toBase64URL(new Uint8Array(digest));
  const authority = await authClient.request<{ authorization_url?: string }>("/api/v1/auth/subscription/authorization");
  if (generation !== signInGeneration) return;
  if (!authority.authorization_url) throw new Error("Subscription authority is unavailable");
  const authURL = new URL(authority.authorization_url);
  if (!["http:", "https:"].includes(authURL.protocol) || !authURL.pathname.endsWith("/auth/login")) {
    throw new Error("Subscription authority returned an invalid sign-in address");
  }
  sessionStorage.setItem(AUTH_STATE_KEY, state);
  sessionStorage.setItem(AUTH_VERIFIER_KEY, verifier);
  sessionStorage.setItem(AUTH_REDIRECT_KEY, redirectURI);
  sessionStorage.setItem(AUTH_RETURN_KEY, localQuery);
  authURL.searchParams.set("redirect_uri", redirectURI);
  authURL.searchParams.set("app", "Aquila");
  authURL.searchParams.set("state", state);
  authURL.searchParams.set("code_challenge", challenge);
  authURL.searchParams.set("code_challenge_method", "S256");
  window.location.assign(authURL.toString());
}

export async function signOut(): Promise<void> {
  signInGeneration++;
  authCallbackRequest = null;
  try { clearPendingSignIn(); } catch { /* Storage may be disabled. Still revoke the session. */ }
  try {
    if (window.desktop?.auth) {
      await window.desktop.auth.signOut();
    } else {
      try {
        await authClient.request("/api/v1/auth/subscription/session", { method: "DELETE" });
      } finally {
        clearWebAccessToken();
      }
    }
  } finally {
    sessionStorage.removeItem("web-console.ai.remote-consent-receipt");
    sessionStorage.removeItem("web-console.ai.remote-consent-source");
  }
}
