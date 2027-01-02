import { buildApiUrl } from "@vrooli/api-base";

import { API_BASE, request } from "./client";

export type KeySupport = {
  mode: "any" | "exact" | string;
  keys?: string[];
  allows_numeric?: boolean;
  note?: string;
};
export type Capability = {
  name: string;
  status: string;
  prerequisite?: string;
  next_action?: string;
  reason?: string;
  state_class?: string;
  input_steps?: string[];
  key_support?: KeySupport;
};
export type AppLaunchResult = {
  device_id: string;
  app: string;
  package?: string;
  status: string;
  foreground_package?: string;
  detail?: string;
};
export const launchDeviceApp = (id: string, app: string) =>
  request<AppLaunchResult>(`/api/v1/devices/${encodeURIComponent(id)}/launch`, {
    method: "POST",
    body: JSON.stringify({ app, wake: true }),
  });

export type DeviceTransport = {
  strategy_id: string;
  name: string;
  transport_kind?: string;
  device_class?: string;
  endpoint?: string;
  endpoints?: string[];
  operations?: string[];
  health?: string;
  health_reason?: string;
  capabilities?: Record<string, Capability>;
  properties?: PropertyDescriptor[];
  observed_at?: string;
};
export type PropertyDescriptor = {
  name: string;
  value_type: string;
  writable: boolean;
  minimum?: number;
  maximum?: number;
  enumeration?: string[];
  state_domain?: string;
};
export type IdentityClaim = { kind: string; value: string; strategy_id: string; evidence: string };
export type Device = {
  id: string;
  name: string;
  kind: string;
  device_class?: string;
  onboarding_kind?: string;
  identity_key?: string;
  claims?: IdentityClaim[];
  identity_reason?: string;
  serial?: string;
  model?: string;
  endpoint?: string;
  os_version?: string;
  host_node_id?: string;
  transport?: string;
  transport_kind?: string;
  strategy_id: string;
  status: string;
  health?: string;
  health_reason?: string;
  capabilities?: Capability[];
  properties?: PropertyDescriptor[];
  transports?: DeviceTransport[];
};
export type DeviceState = {
  foreground_package?: string;
  screen_state?: string;
  lock_state?: string;
  dream_state?: "active" | "preview" | "waking" | "inactive" | "unknown";
  dream_component?: string;
  orientation?: string;
  auto_rotate?: boolean;
  battery_level?: number;
  charging?: boolean;
  thermal_status?: string;
  display_width?: number;
  display_height?: number;
  display_density?: number;
  wireless_debugging?: {
    native_supported?: boolean;
    native_enabled?: boolean;
    legacy_tcp_enabled?: boolean;
    legacy_tcp_port?: number;
    transport?: string;
  };
  properties?: Record<
    string,
    {
      value?: unknown;
      status: string;
      reason?: string;
      transport?: string;
      source_transport?: string;
      state_domain?: string;
      observed_at?: string;
      confidence?: number;
    }
  >;
  unavailable?: Record<string, string>;
  conflicts?: Record<string, string>;
};
export type ActionSpec = {
  id: string;
  title: string;
  description: string;
  owner: string;
  kind: string;
  auto_runnable: boolean;
  requires_approval?: boolean;
  inputs?: Array<{ name: string; type: string; required?: boolean; description?: string; sensitive?: boolean }>;
  instructions: string;
  verification: string;
  verify_command?: string;
  command?: string;
};
export type StrategyProfile = {
  platform?: string;
  device_classes?: string[];
  discovery_scopes?: string[];
  transport_kind?: string;
  transport_roles?: string[];
  components?: Array<{ name: string; required: boolean; reason?: string }>;
};
export type Strategy = {
  id: string;
  description: string;
  status: string;
  reason?: string;
  profile?: StrategyProfile;
  substrates?: string[];
  tiers: string[];
  executable_step_kinds: string[];
  capabilities?: Record<string, Capability>;
  next_actions?: string[];
  promotable: boolean;
};
export type Session = {
  id: string;
  device_id: string;
  actor: string;
  state: string;
  expires_at: string;
  created_at: string;
};
export type OnboardingRung = {
  id: string;
  prerequisite?: string;
  owner?: string;
  // Machine-actionable fix handle from the server's fixed vocabulary; a UI can
  // render a targeted fix from it instead of matching on prose.
  action_id?: string;
  action_spec?: ActionSpec;
  optional?: boolean;
  status: string;
  next_action: string;
  // Set on the wireless-adb rung when a phone is advertising wireless
  // debugging over mDNS, even before this host has paired with it.
  advertised?: boolean;
};
export type OnboardingReport = { kind?: string; rungs: OnboardingRung[] | null; first_next_action: string };

export const listDevices = (options?: { cached?: boolean }) =>
  request<{ devices: Device[] | null }>(`/api/v1/devices${options?.cached ? "?cached=true" : ""}`);
export const listStrategies = () => request<{ strategies: Strategy[] | null }>("/api/v1/strategies");
export type ComponentHealth = {
  status: string;
  observed_at: string;
  exit_code?: number;
  detail?: string;
  duration_ms?: number;
};
export type ComponentReadiness = {
  name: string;
  title: string;
  kind: string;
  reason: string;
  license?: string;
  notice?: string;
  notes?: string;
  available: boolean;
  path?: string;
  source: string;
  next_action?: string;
  action_id?: string;
  action_ids?: { install?: string; update?: string; repair?: string; verify?: string };
  artifacts?: unknown[];
  host_artifact?: unknown;
  artifact_pinned?: boolean;
  installable?: boolean;
  install_reason?: string;
  staged?: {
    platform: string;
    release: boolean;
    executable?: string;
    digest?: string;
    source?: string;
    license?: string;
  };
  required_by?: Array<{ strategy_id: string; required: boolean; reason?: string }>;
  health_check?: { command?: string[]; description?: string; timeout_ms?: number };
  health?: ComponentHealth;
};
export const listComponents = (verify = false) =>
  request<{ components: ComponentReadiness[] | null; actions?: ActionSpec[] }>(
    `/api/v1/components${verify ? "?verify=1" : ""}`,
  );
export const listActions = () => request<{ actions: ActionSpec[] | null }>("/api/v1/actions");
export type ComponentActionOutcome = {
  component: string;
  action_id: string;
  status: string;
  message?: string;
  next_action?: string;
  health?: ComponentHealth;
  readiness?: ComponentReadiness;
};
export const runComponentAction = (name: string, actionId: string) =>
  request<ComponentActionOutcome>(
    `/api/v1/components/${encodeURIComponent(name)}/actions/${encodeURIComponent(actionId)}`,
    { method: "POST", body: "{}" },
  );
export type StorageApplication = {
  id: string;
  names?: string[] | null;
  executables?: string[] | null;
  directories: Record<string, string[]> | null;
};
export type AppStorageCatalog = {
  catalog: { version: number; applications: StorageApplication[] | null };
  source: string;
  overlay_path?: string;
  generation: number;
  loaded_at: string;
  error?: string;
};
export const getAppStorageCatalog = () =>
  request<AppStorageCatalog>("/api/v1/app-storage/catalog");
export const listSessions = () => request<{ sessions: Session[] }>("/api/v1/sessions");
export const killSession = (id: string) =>
  request(`/api/v1/sessions/${encodeURIComponent(id)}/kill`, { method: "POST" });
export const connectDevice = (kind: string) =>
  request<OnboardingReport>("/api/v1/devices/connect", { method: "POST", body: JSON.stringify({ kind }) });
export const pairWireless = (code: string, endpoint?: string) =>
  request<{ device: Device; transport: string }>("/api/v1/devices/pair-wireless", {
    method: "POST",
    body: JSON.stringify({ code, endpoint: endpoint ?? "" }),
  });
export const readDeviceState = (id: string) =>
  request<DeviceState>(`/api/v1/devices/${encodeURIComponent(id)}/state`);
export const startPairing = (id: string) =>
  request<{ pairing_started: boolean; pairing_id: string }>(
    `/api/v1/devices/${encodeURIComponent(id)}/pair/start`,
    { method: "POST", body: "{}" },
  );
export const cancelPairing = (id: string, pairing_id: string) =>
  request<undefined>(`/api/v1/devices/${encodeURIComponent(id)}/pair/cancel`, {
    method: "POST",
    body: JSON.stringify({ pairing_id }),
    keepalive: true,
  });
export const completePairing = (id: string, pairing_id: string, pin: string) =>
  request<{ paired: boolean }>(`/api/v1/devices/${encodeURIComponent(id)}/pair/complete`, {
    method: "POST",
    body: JSON.stringify({ pairing_id, pin }),
  });
export const refreshDevices = (
  scope: "android" | "google-tv" | "ios" | "ios-simulator" | "desktop",
  device_id?: string,
  signal?: AbortSignal,
) =>
  request<{ devices: Device[] }>("/api/v1/devices/discover", {
    method: "POST",
    body: JSON.stringify({ scope, device_id }),
    signal,
  });

export const discoverDevices = (signal?: AbortSignal) =>
  request<{
    report?: OnboardingReport;
    services: Array<{
      strategy_id: string;
      transport: string;
      transport_kind?: string;
      service?: string;
      id: string;
      name: string;
      model?: string;
      endpoint: string;
      address?: string;
      port?: number;
      txt?: Record<string, string>;
      identity_key?: string;
      identity_kind?: string;
      paired?: boolean;
      pairing_available?: boolean;
    }> | null;
    health?: string;
    reason?: string;
  }>("/api/v1/devices/discover", { method: "POST", body: JSON.stringify({ scope: "nearby" }), signal });
type StateChange = {
  device_id: string;
  attribute: string;
  old_value?: unknown;
  new_value: unknown;
  causation_id: string;
};

function isStateChange(value: unknown, id: string): value is StateChange {
  return (
    typeof value === "object" &&
    value !== null &&
    "device_id" in value &&
    value.device_id === id &&
    "attribute" in value &&
    typeof value.attribute === "string" &&
    !!value.attribute.trim() &&
    "causation_id" in value &&
    typeof value.causation_id === "string" &&
    "new_value" in value
  );
}

export function watchDeviceEvents(id: string, onEvent: (event: StateChange) => void) {
  const source = new EventSource(
    buildApiUrl(`/api/v1/devices/${encodeURIComponent(id)}/events`, { baseUrl: API_BASE }),
  );
  source.onmessage = (message: MessageEvent<unknown>) => {
    if (typeof message.data !== "string") return;
    let value: unknown;
    try {
      value = JSON.parse(message.data);
    } catch {
      return;
    }
    if (isStateChange(value, id)) onEvent(value);
  };
  return () => source.close();
}
export const auditRecords = () =>
  request<{
    records: Array<{
      id: string;
      actor: string;
      device_id: string;
      verb: string;
      outcome: string;
      created_at: string;
    }>;
  }>("/api/v1/evidence/audit");

export const reconnectDevice = (id: string) =>
  request<{ device: Device }>(`/api/v1/devices/${encodeURIComponent(id)}/reconnect`, {
    method: "POST",
    body: "{}",
  });

export const onboardNetwork = (endpoint: string) =>
  request<{ device: Device }>("/api/v1/devices/onboard-network", {
    method: "POST",
    body: JSON.stringify({ endpoint }),
  });
