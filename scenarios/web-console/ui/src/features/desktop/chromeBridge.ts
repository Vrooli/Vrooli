import { authenticatedRestFetch } from "../../api/client";

export const bridgeId = "offokopcpedbcbhcpgfclbhgnibkjeem";

interface ChromeRuntime {
  lastError?: unknown;
  connect?: (id: string, options: { name: string }) => {
    postMessage(message: Record<string, unknown>): void;
    disconnect(): void;
    onDisconnect: { addListener(listener: () => void): void };
    onMessage: { addListener(listener: (message: { type?: string; id?: string }) => void): void };
  };
  sendMessage: (id: string, message: Record<string, unknown>) => Promise<{ installed?: boolean; agentTabs?: boolean; registration?: boolean; standalone?: boolean; remembered?: boolean; version?: number; extensionVersion?: string; reset?: boolean; failed?: boolean; ok?: boolean } | undefined>;
}

export function localChromeRuntime() {
  if (!["localhost", "127.0.0.1"].includes(location.hostname) || window.top !== window) return;
  return (window as Window & { chrome?: { runtime?: ChromeRuntime } }).chrome?.runtime;
}

export async function detectBridge() {
  const runtime = localChromeRuntime();
  if (!runtime?.sendMessage) return false;
  try {
    const response = await runtime.sendMessage(bridgeId, { type: "VROOLI_BRIDGE_STATUS" });
    return response?.installed === true && response.version === 1 && { agentTabs: response.agentTabs === true, extensionVersion: response.extensionVersion, registration: response.registration === true, standalone: response.standalone === true };
  } catch { return false; }
}

// This is a routing offer only. Never synthesize a pairing code for an idle conversation.
export async function offerChromeRegistration(signal: AbortSignal) {
  const runtime = localChromeRuntime();
  if (!runtime) return "install" as const;
  const response = await authenticatedRestFetch("/api/v1/browser/hosts/offer", {
    method: "POST", signal, mode: "same-origin", cache: "no-store", redirect: "error",
  });
  if (!response.ok) return "inactive" as const;
  const { registration_code, registration_origin, expires_at } = await response.json() as Record<string, unknown>;
  if (!isLocalOrigin(registration_origin) || typeof registration_code !== "string" ||
      !/^[a-f0-9]{64}$/.test(registration_code) || typeof expires_at !== "string" ||
      !(Date.parse(expires_at) > Date.now())) return "inactive" as const;
  signal.throwIfAborted();
  const result = await runtime.sendMessage(bridgeId, {
    type: "VROOLI_BRIDGE_REGISTER", registration_code, registration_origin, expires_at,
  });
  if (!result?.ok) return "busy" as const;
  return result.remembered ? "inactive" as const : "register" as const;
}

// A pairing code is short lived and only goes to the pinned extension.
// Never put it into a navigation, rendered state, or diagnostic.
export async function prepareBridge(id: string, signal: AbortSignal, registration: boolean) {
  const runtime = localChromeRuntime();
  if (!runtime?.sendMessage) return "install" as const;
  const response = await authenticatedRestFetch("/api/v1/browser/pane/pair", {
    method: "POST", headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ web_console_session_id: id }), signal, cache: "no-store", redirect: "error",
  });
  if (response.status === 409) return "inactive" as const;
  if (response.status === 403) return "denied" as const;
  if (!response.ok) return "failed" as const;
  const { registration_origin, registration_code, pairing_code, bridge_origin, expires_at } = await response.json() as Record<string, unknown>;

  const expires = typeof expires_at === "string" ? Date.parse(expires_at) : NaN;
  if (!isLocalOrigin(bridge_origin) ||
      !Number.isFinite(expires) || expires <= Date.now() ||
      typeof pairing_code !== "string" || !pairing_code) return "failed" as const;
  signal.throwIfAborted();
  const result = await runtime.sendMessage(bridgeId, {
    type: "VROOLI_BRIDGE_PREPARE", request_id: id, pairing_code, bridge_origin, expires_at,
    ...(registration && typeof registration_code === "string" && registration_code &&
      (registration_origin === undefined || isLocalOrigin(registration_origin)) ? { registration_code, registration_origin } : {}),
  });
  return result?.ok ? expires : "busy" as const;
}

export interface ChromeHost {
  id: string;
  label: string;
  online: boolean;
}

type HostAction = { host_id: string } | {
  host_id: string;
  web_console_session_id: string;
  destination: "google-cloud" | "new-tab" | "existing";
};

export function chromeHosts(signal: AbortSignal, action?: HostAction) {
  const path = !action ? "" : "destination" in action ? "/request" : "/forget";
  return authenticatedRestFetch("/api/v1/browser/hosts" + path, {
    signal, mode: "same-origin", redirect: "error", cache: "no-store",
    ...(action && {
      method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(action),
    }),
  });
}

function isLocalOrigin(origin: unknown) {
  if (typeof origin !== "string") return false;
  try {
    const url = new URL(origin);
    return url.origin === origin && ["http:", "https:"].includes(url.protocol) &&
      ["127.0.0.1", "localhost"].includes(url.hostname);
  } catch { return false; }
}

// The extension forgets session storage when Chrome reloads it. A sleeping
// service worker keeps that storage, as does a completed or cancelled share.
export async function checkChromeRequest(id: string) {
  try {
    return await localChromeRuntime()?.sendMessage(bridgeId, { type: "VROOLI_BRIDGE_CHECK", request_id: id });
  } catch { return undefined; }
}
