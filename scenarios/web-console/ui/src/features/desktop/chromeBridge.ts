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
  inventory_status?: "complete" | "partial";
  extension_inventory?: Array<{ id: string; version: string; enabled: boolean }>;
  protocol_versions?: string[];
  capabilities?: string[];
  compatibility?: { status?: string; reason?: string };
}

type HostAction = { host_id: string } | {
  host_id: string;
  web_console_session_id: string;
  destination: "google-cloud" | "new-tab" | "existing" | "agent-tab" | "share-tab" | "close-tab";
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

export function reloadChromeHost(signal: AbortSignal, hostId: string, stopShareId?: string) {
  return authenticatedRestFetch("/api/v1/browser/hosts/reload", {
    method: "POST", headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ host_id: hostId, stop_share_id: stopShareId }), signal, mode: "same-origin", redirect: "error", cache: "no-store",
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

export type ChromePopupTarget = { studio_id: string } | { pane_handle: string };
export type ChromePopupState = {
  title: string;
  message: string;
  actions: Array<{ id: string; label: string }>;
};

export async function openChromeExtension(hostId: string, extensionId: string, target?: ChromePopupTarget, action?: string, signal?: AbortSignal) {
  const response = await authenticatedRestFetch("/api/v1/browser/hosts/open-extension", {
    method: "POST", headers: { "Content-Type": "application/json" },
    signal,
    body: JSON.stringify({ host_id: hostId, extension_id: extensionId, ...target,
      ...(action && { popup_command: { action } }) }),
    mode: "same-origin", redirect: "error", cache: "no-store",
  });
  const result = await readChromeResponse(response).catch(() => undefined);
  if (!response.ok || result?.status !== "opened") {
    throw Object.assign(new Error("Chrome did not confirm the popup"), { code: result?.code });
  }
  if (action) {
    const state = result.popup_state as ChromePopupState | undefined;
    if (!state || typeof state.title !== "string" || typeof state.message !== "string" ||
        !Array.isArray(state.actions) || state.actions.length > 32 ||
        !state.actions.every(item => typeof item?.label === "string" && typeof item.id === "string" && /^[A-Za-z0-9_-]{1,128}$/.test(item.id))) {
      throw new Error("Invalid extension response");
    }
    return state;
  }
}

export async function requestChromeReload(signal: AbortSignal, host: ChromeHost, confirmStop?: () => boolean) {
  let response = await reloadChromeHost(signal, host.id);
  let result = await response.json().catch(() => ({})) as Record<string, unknown>;
  if (response.status === 409 && result.reason === "sharing" && typeof result.confirmation_id === "string"
      && !signal.aborted && confirmStop) {
    if (!confirmStop()) return { status: "reloadCancelled" } as const;
    response = await reloadChromeHost(signal, host.id, result.confirmation_id);
    result = await response.json().catch(() => ({})) as Record<string, unknown>;
  }
  if (!response.ok) {
    if (result.code === "share_not_restored") return { status: "reloadShareLost" } as const;
    if (response.status !== 409) return { status: "failed" } as const;
    return { status: result.code === "host_busy" ? "reloadBusy" : "offline" } as const;
  }
  // A request is complete only after the new service worker reports back.
  if (result.status !== "reloaded") return { status: "reconnecting" } as const;
  const updated: ChromeHost = {
    ...host,
    ...(typeof result.extension_version === "string" ? { extension_version: result.extension_version } : {}),
    ...(Array.isArray(result.protocol_versions) ? { protocol_versions: result.protocol_versions as string[] } : {}),
    ...(Array.isArray(result.capabilities) ? { capabilities: result.capabilities as string[] } : {}),
    ...(result.compatibility && typeof result.compatibility === "object"
      ? { compatibility: result.compatibility as ChromeHost["compatibility"] } : {}),
  };
  return { status: "reloaded", host: updated } as const;
}

export function offerSharedTab(targetId: string) {
  return authenticatedRestFetch("/api/v1/browser/hosts/share-target", {
    method: "POST", headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ target_id: targetId }),
    mode: "same-origin", redirect: "error", cache: "no-store",
  });
}
