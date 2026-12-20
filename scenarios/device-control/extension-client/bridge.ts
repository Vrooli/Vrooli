import { version as bundledVersion } from "../extension/manifest.json";

// Older protocol-v1 copies did not report their extension version.
export function needsUpdate(version?: string) {
  if (!version || !/^\d+(?:\.\d+){0,3}$/.test(version)) return true;
  const installed = version.split(".").map(Number);
  for (const [index, expected] of bundledVersion.split(".").map(Number).entries()) {
    const actual = installed[index] ?? 0;
    if (actual !== expected) return actual < expected;
  }
  return false;
}

export { bundledVersion };
export const bridgeId = "offokopcpedbcbhcpgfclbhgnibkjeem";
// Must stay in sync with the extension metadata and shared Go contract.
export const bridgeProtocolVersions = ["1"] as const;
export function supportsProtocol(versions?: string[]) {
  if (!versions || versions.length === 0) return true; // protocol-v1 copies did not report versions
  return versions.some(version => (bridgeProtocolVersions as readonly string[]).includes(version));
}

interface ChromeRuntime {
  lastError?: unknown;
  connect?: (
    id: string,
    options: { name: string },
  ) => {
    postMessage(message: Record<string, unknown>): void;
    disconnect(): void;
    onDisconnect: { addListener(listener: () => void): void };
    onMessage: { addListener(listener: (message: { type?: string; id?: string; recording?: unknown } | null) => void): void };
  };
  sendMessage: (
    id: string,
    message: Record<string, unknown>,
  ) => Promise<
    | {
        installed?: boolean;
        agentTabs?: boolean;
        agentTabsAllowed?: boolean;
        agentTabsRequired?: boolean;
        registration?: boolean;
        standalone?: boolean;
        remembered?: boolean;
        version?: number;
        extensionVersion?: string;
        protocolVersions?: string[];
        capabilities?: string[];
        reset?: boolean;
        failed?: boolean;
        ok?: boolean;
      }
    | undefined
  >;
}

export function localChromeRuntime() {
  if (!["localhost", "127.0.0.1"].includes(location.hostname) || window.top !== window) return;
  return (window as Window & { chrome?: { runtime?: ChromeRuntime } }).chrome?.runtime;
}

// A short-lived port binds a single transfer to the visible import sheet.
// The extension requires an explicit click in its own popup on this tab.
export function receiveChromeDraft(ready: (available: boolean) => void, receive: (draft: unknown) => void) {
  const runtime = localChromeRuntime();
  if (!runtime?.connect) return;
  let active = true;
  try {
    const port = runtime.connect(bridgeId, { name: "vrooli-recording-import" });
    port.onDisconnect.addListener(() => {
      void runtime.lastError;
      if (active) ready(false);
      active = false;
    });
    port.onMessage.addListener(message => {
      if (!active) return;
      if (message?.type === "LISTENING") ready(true);
      if (message?.type === "DRAFT" && document.visibilityState === "visible") {
        active = false;
        ready(false);
        port.disconnect();
        receive(message.recording);
      }
    });
    return () => {
      if (active) port.disconnect();
      active = false;
    };
  } catch {
    ready(false);
  }
}

export async function detectBridge() {
  const runtime = localChromeRuntime();
  if (!runtime?.sendMessage) return false;
  try {
    const response = await runtime.sendMessage(bridgeId, { type: "VROOLI_BRIDGE_STATUS" });
    return (
      response?.installed === true &&
      response.version === 1 &&
      supportsProtocol(response.protocolVersions) && {
        agentTabs: response.agentTabs === true,
        agentTabsAllowed: response.agentTabsAllowed === true,
        extensionVersion: response.extensionVersion,
        protocolVersions: response.protocolVersions,
        capabilities: response.capabilities,
        registration: response.registration === true,
        standalone: response.standalone === true,
      }
    );
  } catch {
    return false;
  }
}

function chromeReturnRoute(value: unknown) {
  if (!value || typeof value !== "object" || !("api" in value) || !("token" in value)) return;
  const { api, token } = value;
  if (isLocalOrigin(api) && typeof token === "string" && /^[a-f0-9]{64}$/.test(token)) return { api, token };
}

export async function sendChromePairing(
  id: string,
  signal: AbortSignal,
  grant: Record<string, unknown>,
  registration = false,
) {
  const runtime = localChromeRuntime();
  if (!runtime?.sendMessage) return "install" as const;
  const { registration_origin, registration_code, pairing_code, bridge_origin, expires_at } = grant;
  const route = chromeReturnRoute(grant.return_route);

  const expires = typeof expires_at === "string" ? Date.parse(expires_at) : NaN;
  if (
    !isLocalOrigin(bridge_origin) ||
    !Number.isFinite(expires) ||
    expires <= Date.now() ||
    typeof pairing_code !== "string" ||
    !pairing_code
  )
    return "failed" as const;
  signal.throwIfAborted();
  const result = await runtime.sendMessage(bridgeId, {
    type: "VROOLI_BRIDGE_PREPARE",
    request_id: id,
    pairing_code,
    bridge_origin,
    expires_at,
    ...(route && { return_route: route }),
    ...(registration &&
    typeof registration_code === "string" &&
    registration_code &&
    (registration_origin === undefined || isLocalOrigin(registration_origin))
      ? { registration_code, registration_origin }
      : {}),
  });
  return result?.ok ? expires : ("busy" as const);
}

// Ask Chrome to open and pair a dedicated Vrooli-group tab automatically.
// If the extension has not opted in yet, the pairing stays pending so the
// popup can grant access and retry the same request.
export async function sendChromeAgentTab(
  id: string,
  signal: AbortSignal,
  grant: Record<string, unknown>,
) {
  const runtime = localChromeRuntime();
  if (!runtime?.sendMessage) return "install" as const;
  const { registration_origin, registration_code, pairing_code, bridge_origin, expires_at } = grant;
  const route = chromeReturnRoute(grant.return_route);

  const expires = typeof expires_at === "string" ? Date.parse(expires_at) : NaN;
  if (
    !isLocalOrigin(bridge_origin) ||
    !Number.isFinite(expires) ||
    expires <= Date.now() ||
    typeof pairing_code !== "string" ||
    !pairing_code
  )
    return "failed" as const;
  signal.throwIfAborted();
  const result = await runtime.sendMessage(bridgeId, {
    type: "VROOLI_BRIDGE_PREPARE",
    request_id: id,
    pairing_code,
    bridge_origin,
    expires_at,
    openAgentTab: true,
    ...(route && { return_route: route }),
    ...(typeof registration_code === "string" && registration_code &&
      (registration_origin === undefined || isLocalOrigin(registration_origin))
      ? { registration_code, registration_origin }
      : {}),
  });
  if (!result?.ok) return "busy" as const;
  if (result.agentTabsRequired) return "agent-tabs" as const;
  return expires;
}

export function isLocalOrigin(origin: unknown) {
  if (typeof origin !== "string") return false;
  try {
    const url = new URL(origin);
    return (
      url.origin === origin &&
      ["http:", "https:"].includes(url.protocol) &&
      ["127.0.0.1", "localhost"].includes(url.hostname)
    );
  } catch {
    return false;
  }
}

// The extension forgets session storage when Chrome reloads it. A sleeping
// service worker keeps that storage, as does a completed or cancelled share.
export async function checkChromeRequest(id: string) {
  try {
    return await localChromeRuntime()?.sendMessage(bridgeId, { type: "VROOLI_BRIDGE_CHECK", request_id: id });
  } catch {
    return undefined;
  }
}

export async function reloadChromeBridge() {
  const runtime = localChromeRuntime();
  if (!runtime?.sendMessage) return false;
  try {
    const result = await runtime.sendMessage(bridgeId, { type: "VROOLI_BRIDGE_RELOAD" });
    return result?.ok === true;
  } catch {
    return false;
  }
}

export function cancelStudioRequest(id: string) {
  return localChromeRuntime()
    ?.sendMessage(bridgeId, { type: "VROOLI_BRIDGE_CANCEL", request_id: id })
    .catch(() => undefined);
}
