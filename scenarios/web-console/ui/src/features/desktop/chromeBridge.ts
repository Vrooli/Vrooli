import { authenticatedRestFetch } from "../../api/client";

import {localChromeRuntime,bridgeId,isLocalOrigin,sendChromePairing} from "../../../../../device-control/extension-client/bridge";

export async function readChromeResponse(response: Response) {
  const payload: unknown = await response.json();
  if (!payload || typeof payload !== "object" || Array.isArray(payload)) throw new Error("Invalid Chrome response");
  return payload as Record<string, unknown>;
}

// This is a routing offer only. Never synthesize a pairing code for an idle conversation.
export async function offerChromeRegistration(signal: AbortSignal) {
  const runtime = localChromeRuntime();
  if (!runtime) return "install" as const;
  const response = await authenticatedRestFetch("/api/v1/browser/hosts/offer", {
    method: "POST", signal, mode: "same-origin", cache: "no-store", redirect: "error",
  });
  if (!response.ok) return "inactive" as const;
  const { registration_code, registration_origin, expires_at } = await readChromeResponse(response);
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
  if (response.status === 409 || response.status === 410) {
    const failure = await response.clone().json().catch(() => null) as { code?: string } | null;
    if (failure?.code === "browser_pairing_unavailable") return "unavailable" as const;
    return "inactive" as const;
  }
  if (response.status === 403) return "denied" as const;
  if (!response.ok) return "failed" as const;
  return sendChromePairing(id, signal, await readChromeResponse(response), registration);
}

export interface ChromeHost {
  id: string;
  label: string;
  online: boolean;
  agent_tabs?: boolean;
  extension_version?: string;
  protocol_versions?: string[];
  capabilities?: string[];
  compatibility?: { status?: string; reason?: string };
}

type HostAction = { host_id: string } | {
  host_id: string;
  web_console_session_id: string;
  destination: "google-cloud" | "new-tab" | "existing" | "agent-tab" | "share-tab";
  tab_id?: number;
};

export async function chromePending(id: string, signal: AbortSignal) {
  const response = await authenticatedRestFetch(`/api/v1/browser/hosts/pending?session_id=${encodeURIComponent(id)}`, {
    signal, mode: "same-origin", redirect: "error", cache: "no-store",
  });
  if (!response.ok) return undefined;
  const payload = await readChromeResponse(response);
  return typeof payload.pending === "boolean" ? payload as { pending: boolean; expires_at?: string } : undefined;
}

export interface ChromeTabEntry {
  id: number;
  title: string;
  url: string;
  active: boolean;
  fav_icon?: string;
}
// Open tabs the owner can connect remotely, without the extension popup.
export async function chromeTabs(id: string, signal: AbortSignal) {
  const response = await authenticatedRestFetch(`/api/v1/browser/hosts/tabs?session_id=${encodeURIComponent(id)}`, {
    signal, mode: "same-origin", redirect: "error", cache: "no-store",
  });
  if (!response.ok) return undefined;
  const payload = await readChromeResponse(response);
  return Array.isArray(payload.tabs) ? (payload.tabs as ChromeTabEntry[]) : undefined;
}

export function reloadChromeHost(signal: AbortSignal, hostId: string) {
  return authenticatedRestFetch("/api/v1/browser/hosts/reload", {
    method: "POST", headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ host_id: hostId }), signal, mode: "same-origin", redirect: "error", cache: "no-store",
  });
}

export function chromeHosts(signal: AbortSignal, action?: HostAction) {
  const path = !action ? "" : "destination" in action ? "/request" : "/forget";
  return authenticatedRestFetch("/api/v1/browser/hosts" + path, {
    signal, mode: "same-origin", redirect: "error", cache: "no-store",
    ...(action && {
      method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(action),
    }),
  });
}
