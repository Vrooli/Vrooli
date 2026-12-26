import { authenticatedRestFetch } from "../../api/client";
import { APIError, requireSuccessfulResponse } from "../../lib/errors";
import type { WorkspaceTargetSummary } from "./WorkspaceTargetPicker";

type TargetRequestOptions = { method?: "POST"; data?: unknown; lease?: string; idempotencyKey?: string; signal?: AbortSignal; frameTag?: string };
export type TargetProvider = "browser" | "device";
export type WorkspaceTargetRef = { provider: TargetProvider; id: string };
export type BrowserSessionProfile = { id: string; name: string };
export type DeviceControllerAction = "back" | "home" | "up" | "down" | "left" | "right" | "select" | "volume-down" | "volume-up" | "mute";
interface DeviceControllerIdentity {
  id: string;
  name: string;
  kind: "virtual";
}
export type TVRemoteProfile = DeviceControllerIdentity & {
  layout: "tv-remote";
  actions: { id: DeviceControllerAction; label: string }[];
};
type DeviceControllerProfile = TVRemoteProfile | (DeviceControllerIdentity & {
  layout: "touch";
  actions: { id: "tap" | "swipe" | "back" | "home"; label: string }[];
});
export type DeviceTarget = WorkspaceTargetSummary & {
  kind: "device" | "emulator";
  controller?: DeviceControllerProfile;
  control_id?: string;
  agent_run_id?: string;
  actor_label?: string;
  return_to_run_id?: string;
  return_actor_label?: string;
  return_actor_session_id?: string;
  can_observe?: boolean;
  can_control?: boolean;
  can_prepare?: boolean;
  connection_issue?: "authorization_required";
  lock_state?: "locked" | "unlocked";
};

export interface PhysicalDeviceDiscovery {
  targets: DeviceTarget[];
  discovery_available: boolean;
}

export function deviceScreenBlocked(target: DeviceTarget) {
  return target.screen_state === "off" || target.lock_state === "locked";
}

export const route = (id: string, action: string) => `/${encodeURIComponent(id)}/${action}`;

export async function getConversationTarget(sessionId: string, signal: AbortSignal): Promise<WorkspaceTargetRef | null> {
  const response = await authenticatedRestFetch(`/api/v1/workspace/sessions/${encodeURIComponent(sessionId)}/target`, { signal, credentials: "same-origin" });
  if ([401, 403, 404].includes(response.status)) return null;
  const { target } = await (await requireSuccessfulResponse(response, "Could not check the target shared with this conversation.")).json() as { target?: Partial<WorkspaceTargetRef> | null };
  if (target === null) return null;
  if ((target?.provider === "browser" || target?.provider === "device") && typeof target.id === "string" && target.id) {
    return { provider: target.provider, id: target.id };
  }
  throw new Error("Could not check the target shared with this conversation.");
}

export async function fetchTarget(provider: TargetProvider, endpoint: string, options: TargetRequestOptions = {}) {
  const headers = new Headers();
  if (options.idempotencyKey) headers.set("Idempotency-Key", options.idempotencyKey);
  if (options.frameTag) headers.set("If-None-Match", options.frameTag);
  if (options.lease) headers.set(provider === "browser" ? "X-Browser-Target-Lease" : "X-Device-Target-Lease", options.lease);
  if (options.data !== undefined) headers.set("Content-Type", "application/json");
  return authenticatedRestFetch(`/api/v1/${provider}/targets${endpoint}`, {
    method: options.method, headers, cache: "no-store", credentials: "same-origin", signal: options.signal,
    body: options.data === undefined ? undefined : JSON.stringify(options.data),
  });
}

export async function workspaceTargetRequest(provider: TargetProvider, endpoint: string, options?: TargetRequestOptions) {
  const response = await fetchTarget(provider, endpoint, options);
  try {
    return await requireSuccessfulResponse(response, `The ${provider} target request failed`);
  } catch (failure) {
    if (provider === "device" && failure instanceof APIError && failure.code === "input_uncertain") {
      failure.message = "Input may have been applied. Check the device before repeating it.";
    }
    throw failure;
  }
}

export async function listBrowserSessionProfiles(signal?: AbortSignal): Promise<BrowserSessionProfile[]> {
  const response = await workspaceTargetRequest("browser", "/profiles", { signal });
  const { profiles } = await response.json() as { profiles: BrowserSessionProfile[] };
  return profiles;
}
