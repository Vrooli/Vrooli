import { openSession, type PopupResult, type BrowserExtensionOption } from "../../../extension-client/availability";
export type { BrowserExtensionOption } from "../../../extension-client/availability";
import { useQuery } from "@tanstack/react-query";
import { request, requestRaw, studioResponse } from "./client";
import { restrictPreviews } from "../app/previews";
import type { Device } from "./deviceControl";
import { hasTransportKind } from "./topology";
import { computersKey, useComputersLiveChanges } from "./computersLive";
import { scenarioOrigin } from "./scenarioOrigin";
import { useDocumentVisible, useVisibleQuery } from "./visibleQuery";

export { computersKey } from "./computersLive";

export type BrowserProvider = "managed" | "browserbase";

export type TransportGroup = "input" | "media" | "property";

export interface Surface {
  id: string;
  name: string;
  kind: "browser" | "device" | "emulator" | "desktop" | "tv" | "speaker";
  availability: "ready" | "offline";
  driver: "idle" | "human" | "agent" | "releasing";
  capabilities: string[];
  transports?: Partial<Record<TransportGroup, string[]>>;
  control_id?: string;
  agent_run_id?: string;
  desktop_portal?: boolean;
  can_observe?: boolean;
  can_control?: boolean;
  can_prepare?: boolean;
  can_lock?: boolean;
  // Found locked and opened from here, so it locks again once it is left.
  relock?: boolean;
  is_default?: boolean;
  dedicated_tab?: boolean;
  isolated?: boolean;
  expires_at?: string;
  pending_agent?: { request_id: string; run_id: string; expires_at: string };
  snapshot_interval_ms?: number;
  managed_extensions?: Record<string, string>;
  provider?: BrowserProvider | "chrome";
  connection_issue?: string;
  restore_failed?: boolean;
  screen_state?: string;
  lock_state?: string;
  lease_expires_at?: string;
  return_to_run_id?: string;
  url?: string;
  device?: Device;
  device_class?: string;
  controller_profile?: {
    buttons?: Array<{ name: string; aliases?: string[] }>;
    axes?: Array<{ name: string; minimum: number; maximum: number }>;
    simultaneous_buttons: boolean;
    max_simultaneous_buttons?: number;
  };
  controller?: {
    id: string;
    name: string;
    kind: string;
    layout: string;
    actions: Array<{ id: string; label: string }>;
  };
}

export interface Claim extends Surface {
  lease_id: string;
  lease_expires_at: string;
}

export interface RecordedAction {
  seq: number;
  at: string;
  action: string;
  buttons?: string[];
  axes?: Array<{ name: string; value: number }>;
  x?: number;
  y?: number;
  x2?: number;
  y2?: number;
  width?: number;
  height?: number;
  key?: string;
  media?: string;
  selector?: string;
  frame_path?: string[];
  document?: number;
  click_count?: number;
  target_selector?: string;
  target_offset_x?: number;
  target_offset_y?: number;
  url?: string;
  redacted?: boolean;
  duration_ms?: number;
  delta_x?: number;
  delta_y?: number;
}

export interface Recording {
  id: string;
  surface_id: string;
  device_id?: string;
  kind: string;
  state: "recording" | "stopped";
  started_at: string;
  stopped_at?: string;
  interrupted?: boolean;
  events: RecordedAction[];
}

export interface Size {
  width: number;
  height: number;
}
export interface Point {
  x: number;
  y: number;
}
interface BrowserViewport {
  expected_viewport_width?: number;
  expected_viewport_height?: number;
}
export type Input = (
  | ({
      type: "pointer";
      action: "click" | "move" | "down" | "up";
      button: "left" | "middle" | "right";
      click_count?: 2 | 3;
      modifiers?: string[];
    } & Point &
      BrowserViewport)
  | ({ type: "pointer"; action: "drag"; button: "left"; x2: number; y2: number } & Point & BrowserViewport)
  | ({ type: "touch" } & Point &
      Required<BrowserViewport> &
      (
        | { action: "tap" | "double-tap" }
        | { action: "long-press"; duration_ms: number }
        | { action: "swipe"; x2: number; y2: number; duration_ms: number }
      ))
  | ({ type: "wheel"; delta_x: number; delta_y: number } & Point & BrowserViewport)
  | { type: "keyboard"; key: string; modifiers?: string[] }
  | { type: "keyboard"; text: string }
  | { type: "text"; text: string; transport?: string }
  | ({ type: "tap"; frame_revision?: string } & Point & Size)
  | ({ type: "swipe"; x2: number; y2: number; duration_ms: number } & Point & Size)
  | { type: "key"; key: string; frame_revision?: string; transport?: string }
  | { type: "media"; media: string; transport?: string }
  | {
      type: "controller";
      buttons: string[];
      axes?: Array<{ name: string; value: number }>;
      duration_ms: number;
    }
  | { type: "clear" }
  | { type: "property"; property: string; value: string | number | boolean; transport?: string }
) & { expected_input_source?: string };

export type Navigation = { operation: "traverse"; entryId: string } | { url: string } | { operation: "go-back" | "go-forward" | "reload" };
export interface AndroidGuest {
  available: boolean;
  reason?: string;
  max_duration_seconds: number;
  idle_timeout_seconds: number;
}
export interface BrowserbaseProject {
  connection_id: string;
  project_id: string;
  max_seconds: number;
}
export interface BrowserbaseView extends Partial<BrowserbaseProject> {
  deployment: boolean;
  ready: boolean;
  paused?: boolean;
  approval_id?: string;
  integrations_url?: string;
}
interface HostedConsent {
  approval_id: string;
  max_seconds: number;
  approved: true;
}
export interface Inventory {
  browserbase?: BrowserbaseView;
  surfaces: Surface[];
  discovery_pending?: boolean;
  browser_available?: boolean;
  browser_issue?: "credential_store_unavailable";
  browser_providers?: BrowserProvider[];
  android_guest?: AndroidGuest;
}
export interface Emulator {
  id: string;
  name: string;
}
export interface Ticket extends Boot {
  id: string;
}
export interface Boot {
  state: "starting" | "ready" | "failed";
  target?: { id: string };
  code?: string;
}

const root = "/api/v1/surfaces";
const route = (id: string) => `${root}/${encodeURIComponent(id)}`;
export const detailPath = (id: string) => `/devices/${encodeURIComponent(id)}`;
export const surfacesKey = ["surfaces"] as const;
export const surfaceKey = (id: string) => ["surface", id] as const;

// Browser origin is useful context. Paths and query parameters can
// contain sign-in links and are intentionally kept out of React Query.
export function displayOrigin(url?: string) {
  if (!url) return undefined;
  try {
    const address = new URL(url);
    if (address.protocol === "http:" || address.protocol === "https:") return address.origin;
  } catch {
    /* Keep malformed and internal driver locations private. */
  }
}

export function publicSurface({
  lease_id: _secret,
  url,
  ...surface
}: Surface & { lease_id?: string }): Surface {
  return { ...surface, url: displayOrigin(url) };
}

export async function checkStudioAccess(signal: AbortSignal) {
  const response = await requestRaw(root, { method: "HEAD", signal });
  // An SPA fallback can also return 200. Only the operator route supplies a scope.
  if (!response.headers.get("X-Surface-Scope")) throw new Error("Missing workspace scope");
  return true;
}

export type DesktopSetupStatus =
  | { state: "eligible" | "configured"; desktop: "gnome" | "kde" | "x11" }
  | { state: "ready"; surface_id: string }
  | {
      state: "unavailable";
      reason:
        | "unsupported"
        | "runtime"
        | "managed"
        | "login"
        | "compositor"
        | "portal"
        | "dialog"
        | "declined"
        | "helper"
        | "busy"
        | "local";
    };

export interface ChromeExtensionSetup {
  available: boolean;
  folder?: string;
  extension_id?: string;
  name?: string;
  version?: string;
  channel?: string;
  protocol_versions?: string[];
  capabilities?: string[];
  install_mode?: "store" | "unpacked";
  store_url?: string;
}

export const chromeSetup = (signal: AbortSignal) =>
  request<ChromeExtensionSetup>(root + "/chrome", { signal });

export const inviteChrome = (signal: AbortSignal) =>
  request<{ id: string; expires_at: string; pairing_code: string; bridge_origin: string }>(root + "/chrome", {
    method: "POST",
    signal,
  });

export interface LinkedComputerScreen {
  available: boolean;
  state: string;
  reason?: string;
  recovery?: string;
}

export interface LinkedComputer {
  id: string;
  name: string;
  os: string;
  online: boolean;
  readiness?: string;
  screen?: LinkedComputerScreen;
  can_view?: boolean;
  can_control?: boolean;
  reason?: string;
  recovery?: string;
  last_seen_at?: string;
}

interface DesktopInventory {
  computers: LinkedComputer[];
  origin?: string;
  unavailable?: boolean;
}

export function windowsSharingIssue(computer: LinkedComputer) {
  if (
    computer.os !== "windows" || !computer.online || computer.readiness !== "setup_needed" ||
    computer.can_view !== false || computer.can_control !== false || computer.screen?.available
  ) return;
  switch (computer.reason) {
    case "windows_companion_listener_failed":
    case "windows_companion_unreachable":
      return "windowsSharingConnection";
    case "windows_sharing_not_approved":
      return "windowsSharingOff";
    case "windows_companion_stopped":
    case "no_interactive_session":
      return "windowsSharingStopped";
    case "companion_probe_failed":
      if (computer.recovery === "open_companion_in_windows_login" || computer.recovery === "approve_on_windows_then_refresh") {
        return "windowsSharingCheck";
      }
  }
}

// A local Windows sharing choice does not change node presence. A visible
// roster can request a fresh observation after Bridge's 15s cache expires.
// Inspect never starts the companion or a screen session.
export function computerRefreshInterval(visible: boolean, live: boolean, roster?: DesktopInventory) {
  if (!visible) return false;
  if (roster && Array.isArray(roster.computers) && !roster.unavailable) {
    // A repeated observation with the same outcome won't advance the cursor.
    if (roster.computers.some((computer) => computer.online && computer.reason === "probe_pending")) return 1500;
    if (roster.computers.some((computer) =>
      windowsSharingIssue(computer) === "windowsSharingCheck" ||
      (computer.online && computer.reason === "windows_companion_unreachable")
    )) return 16000;
  }
  return live ? false : 15000;
}

export function useComputers() {
  const visible = useDocumentVisible();
  const live = useComputersLiveChanges(visible);
  return useQuery({
    queryKey: computersKey,
    queryFn: ({ signal }) => request<DesktopInventory>(root + "/desktop/computers", { signal }),
    staleTime: 5000,
    refetchInterval: ({ state }) => computerRefreshInterval(visible, live, state.data),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

// The computer this service runs on, which the linked roster leaves out.
export function useLocalComputer() {
  return useQuery({
    queryKey: ["local-computer"],
    queryFn: ({ signal }) => request<{ node_id?: string; surface_id?: string }>(root + "/desktop/local", { signal }),
    retry: false,
  });
}

export function desktopURL(origin: string, destination?: { node: string } | { link: true }) {
  const peer = scenarioOrigin(origin, "web-console");
  if (!peer) throw new Error("Workspace unavailable");
  const url = new URL("/desktops", peer);
  if (destination) url.hash = "node" in destination ? new URLSearchParams(destination).toString() : "link";
  return url.href;
}

export function setupDesktop(confirmed: boolean, signal: AbortSignal) {
  return request<DesktopSetupStatus>(
    root + "/desktop/setup",
    confirmed ? { method: "POST", body: JSON.stringify({ confirmed: true }), signal } : { signal },
  );
}

export const browserExtensions = (signal?: AbortSignal) =>
  request<{ extensions: BrowserExtensionOption[] }>(root + "/extensions", { signal });

export async function listSurfaces(signal?: AbortSignal) {
  const result = await request<Inventory>(root, { signal });
  if (!Array.isArray(result.surfaces)) throw new Error("Invalid device inventory.");
  result.surfaces = result.surfaces.map(publicSurface);
  restrictPreviews(result.surfaces.filter((s) => s.availability === "ready").map((s) => s.id));
  return result;
}

export function useSurfaces() {
  const visible = useVisibleQuery(surfacesKey);
  return useQuery({
    queryKey: surfacesKey,
    queryFn: ({ signal }) => listSurfaces(signal),
    staleTime: 3000,
    refetchInterval: ({ state }) => (visible ? (state.data?.discovery_pending ? 2000 : 15000) : false),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

// Match the hosted browser launcher's prerequisites. A saved project alone
// cannot start a session until this installation has a current approval.
export function hostedLimit(inventory?: Inventory) {
  const view = inventory?.browserbase;
  if (
    inventory?.browser_available !== false &&
    inventory?.browser_providers?.includes("browserbase") &&
    view?.ready &&
    !view.paused &&
    view.approval_id &&
    view.max_seconds &&
    view.max_seconds >= 60 &&
    view.max_seconds <= 3600
  )
    return view.max_seconds;
}

export const browserbaseSetup = (signal?: AbortSignal) =>
  request<BrowserbaseView>(root + "/browserbase", { signal });

export const testBrowserbase = (approval: string | undefined, project?: BrowserbaseProject) =>
  request<BrowserbaseView>(root + "/browserbase/test", {
    method: "POST",
    body: JSON.stringify({ approval_id: approval, ...project }),
  });

export const disconnectBrowserbase = (approval: string) =>
  request<BrowserbaseView>(root + "/browserbase/disconnect", {
    method: "POST",
    body: JSON.stringify({ approval_id: approval }),
  });

export function openBrowser(
  name: string,
  requestId: string,
  provider: BrowserProvider,
  consent?: HostedConsent,
) {
  const trimmed = name.trim();
  return request<Surface>(root + "/browser", {
    method: "POST",
    headers: { "Idempotency-Key": requestId },
    body: JSON.stringify(
      provider === "browserbase" ? { name: trimmed, provider, consent } : trimmed ? { name: trimmed } : {},
    ),
  });
}

export const emulators = (signal?: AbortSignal) =>
  request<{ emulators: Emulator[] | null }>(root + "/emulators", { signal });
export const boot = (id: string, method: "POST" | "GET", signal?: AbortSignal) =>
  request<Boot>(root + "/emulators/" + encodeURIComponent(id) + "/boot", { method, signal });

export const launchGuest = (key: string) =>
  request<Ticket>(root + "/emulators", {
    method: "POST",
    headers: { "Idempotency-Key": key },
    body: "{}",
    signal: AbortSignal.timeout(15000),
  });
export const guestStatus = (id: string, signal?: AbortSignal) =>
  request<Ticket>(root + "/emulators/" + encodeURIComponent(id), { signal });
export const iosSimulator = (surface: Surface) =>
  surface.device_class === "ios-simulator" || surface.device?.onboarding_kind === "ios-simulator";
export const temporaryAndroid = (surface: Surface) =>
  surface.kind === "emulator" && surface.isolated === true;

export const getSurface = (id: string, signal?: AbortSignal) =>
  request<Surface>(route(id), { signal }).then(publicSurface);
// An optional feed may be unsupported on an otherwise healthy target.
// Never downgrade the main viewer because an activity subscription failed.
export const fetchActivity = (id: string, signal: AbortSignal) =>
  studioResponse(route(id) + "/activity", { signal, headers: { Accept: "application/x-ndjson" } });

// Never persist this value. It links a reviewed desktop handoff to the live
// stream in this tab. An ordinary viewer cannot keep another tab's turn alive.
let desktopTab: string | undefined;
function viewerHeaders(id: string, operation: string, lease?: string) {
  const headers = new Headers();
  if (lease) headers.set("X-Surface-Lease", lease);
  if (
    id === "host-desktop" &&
    window.isSecureContext &&
    (operation === "frame-stream" || operation === "share")
  ) {
    desktopTab ??= crypto.randomUUID();
    headers.set("X-Surface-Viewer", desktopTab);
  }
  return headers;
}

export const fetchFrame = (id: string, mode: "frame" | "frame-stream" | "h264-stream", signal: AbortSignal) =>
  requestRaw(route(id) + "/" + mode, { signal, headers: viewerHeaders(id, mode) });

async function effect<T>(
  id: string,
  operation: string,
  lease?: string,
  body?: unknown,
  keepalive = false,
): Promise<T> {
  const response = await requestRaw(route(id) + "/" + operation, {
    method: "POST",
    headers: viewerHeaders(id, operation, lease),
    body: body === undefined ? undefined : JSON.stringify(body),
    keepalive,
    signal: keepalive
      ? undefined
      : AbortSignal.timeout(operation === "navigate" || operation === "share" || operation === "launcher" ? 60000 : 15000),
  });
  if (response.headers.get("X-Surface-Recording-Error") === "interrupted") {
    throw new RecordingInterrupted();
  }
  if (response.status === 204 || response.headers.get("content-length") === "0") return undefined as T;
  return response.json() as Promise<T>;
}

export class RecordingInterrupted extends Error {}

export interface PortalLauncherCandidate {
  component: string;
  priority?: number;
  enabled_setting?: number;
}

export interface PortalLauncherStatus {
  device_id: string;
  detected: boolean;
  installed: boolean;
  package?: string;
  version?: string;
  version_code?: number;
  home_component?: string;
  current_home_package?: string;
  selected: boolean;
  home_candidates?: PortalLauncherCandidate[];
  role_holders?: string[];
  override?: {
    requested: boolean;
    allowed: boolean;
    connected: boolean;
    foreground: boolean;
    pause_reason?: string;
    last_event?: string;
    last_event_at_ms?: number;
    previous_home?: string;
    last_stock_class?: string;
    last_failure_at_ms?: number;
    retry_at_ms?: number;
  };
  crash?: {
    reason?: string;
    timestamp_ms?: number;
    crash_class?: string;
    crash_at_ms?: number;
  };
  boot?: {
    route_attempted_boot?: number;
    connected_boot?: number;
    broadcast_boot?: number;
    broadcast_state?: string;
  };
  app_health?: string;
  app_alert?: boolean;
  app_active?: boolean;
  foreground?: boolean;
  health: "healthy" | "override" | "fallback" | "permission_needed" | "disconnected" | "paused" | "missing";
  message: string;
  warning?: string;
  next_action?: string;
  can_enable: boolean;
  can_disable: boolean;
  can_repair: boolean;
  observed_at: string;
}

export const readPortalLauncher = (id: string, signal?: AbortSignal) =>
  request<PortalLauncherStatus>(route(id) + "/launcher", { signal });

export const actOnPortalLauncher = (id: string, action: "enable" | "disable" | "repair") =>
  effect<PortalLauncherStatus>(id, "launcher", undefined, { action });

export const closeSurface = (id: string) => effect<undefined>(id, "close");
export const endHostedBrowser = (id: string, approval: string, control: string) =>
  effect<undefined>(id, "close", undefined, { approval_id: approval, control_id: control });
export const shareTurn = (id: string, lease: string, request_id: string, control_id: string) =>
  effect<Surface>(id, "share", lease, { request_id, control_id });
export const claim = (id: string, lease?: string) => effect<Claim>(id, "claim", lease);
export const release = (id: string, lease: string) =>
  effect<undefined>(id, "release", lease, undefined, true);
export function sendInput(id: string, lease: string, action: Input) {
  const browser =
    action.type === "keyboard" ||
    action.type === "pointer" ||
    action.type === "touch" ||
    action.type === "wheel";
  return effect<undefined>(
    id,
    "input",
    lease,
    browser ? { ...action, input_id: crypto.randomUUID() } : action,
  );
}
export const getBrowserHistory = (id: string, lease: string) =>
  request<import("@vrooli/surface-presentation").BrowserHistory>(route(id) + "/navigation-history", {
    headers: viewerHeaders(id, "navigation-history", lease),
    signal: AbortSignal.timeout(15000),
    cache: "no-store",
  });
export async function openExtensionPopup(id: string, lease: string, extensionId: string) {
  return openSession(async command => {
    const data = await effect<{ result: PopupResult }>(id, "extension-action", lease, { extension_id: extensionId, ...command });
    return data.result;
  });
}
export const navigateBrowser = (id: string, lease: string, action: Navigation) =>
  effect<{ url: string }>(id, "navigate", lease, action);
export const resizeBrowser = (id: string, lease: string, size: Size) =>
  effect<Size>(id, "viewport", lease, size);
export const captureActions = (id: string, lease: string, command: "start" | "stop") =>
  effect<Recording>(id, "recording/" + command, lease, undefined, command === "stop");

export const reopen = (id: string) => effect<Surface>(id, "open");
// Wakes the screen and, when locked, enters the unlock method saved for this device.
export const wake = (id: string) => effect<Surface>(id, "ready");

// How a device's lock screen opens. The list of methods comes from the API,
// and the code itself is write-only: it is sent once and never read back.
export interface UnlockMethod {
  id: string;
  secret: "none" | "digits" | "text" | "pattern";
  min_length?: number;
  max_length?: number;
}
export interface DeviceUnlock {
  method: string;
  attention?: "rejected" | "code_missing" | "store_unavailable";
  methods: UnlockMethod[];
}
export const unlockKey = (id: string) => [...surfaceKey(id), "unlock"] as const;
export const readUnlock = (id: string, signal?: AbortSignal) =>
  request<DeviceUnlock>(route(id) + "/unlock", { signal });
export const saveUnlock = (id: string, method: string, secret: string) =>
  effect<DeviceUnlock>(id, "unlock", undefined, { method, secret });
// Only a physical Android phone or tablet reached over ADB has a lock this app can open.
export const lockable = (surface: Surface) =>
  surface.kind === "device" &&
  surface.device?.kind === "physical" &&
  hasTransportKind(surface.device, "adb");
// Turns the screen off, which locks a device that has a lock. A page that is
// leaving sends restore: only a device found locked is locked again.
export const lockDevice = (id: string, restore = false) =>
  effect<Surface>(id, "lock", undefined, { restore }, restore);
export const takeControl = (id: string, control_id: string) =>
  effect<Claim>(id, "take-control", undefined, { control_id });
export const returnControl = (id: string, lease: string, control_id: string, run_id: string) =>
  effect<Surface>(id, "return", lease, { control_id, run_id });

export type Checkpoint = {
  id: string;
  captured_at: string;
  agent_run_id: string;
  action: string;
  width: number;
  height: number;
  availability: string;
};
export const listCheckpoints = (id: string, signal?: AbortSignal) =>
  request<{ checkpoints: Checkpoint[] }>(route(id) + "/history", { signal });
export const checkpointImage = (id: string, checkpoint: string, signal: AbortSignal) =>
  requestRaw(route(id) + "/history/" + encodeURIComponent(checkpoint), { signal });
export const listRecordings = (id: string, signal?: AbortSignal) =>
  request<{ recordings: Omit<Recording, "events">[] }>(route(id) + "/recordings", { signal });
export const getRecording = (id: string, recording: string, signal?: AbortSignal) =>
  request<Recording>(route(id) + "/recording?recording_id=" + encodeURIComponent(recording), {
    signal,
  });
