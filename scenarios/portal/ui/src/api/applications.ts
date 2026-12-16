import { Code, ConnectError, createClient } from "@connectrpc/connect";
import { ApplicationCatalogService, ApplicationLifecycleAction, ApplicationLifecycleService } from "@vrooli/proto-types/portal/v1/surfaces/surfaces_pb";
import type { Application } from "@vrooli/proto-types/portal/v1/surfaces/surfaces_pb";
import type { ChatAccess } from "./chat";
import { transport } from "./client";

export type { Application } from "@vrooli/proto-types/portal/v1/surfaces/surfaces_pb";

const catalog = createClient(ApplicationCatalogService, transport);
const lifecycle = createClient(ApplicationLifecycleService, transport);
const TARGET_RESOLUTION_TIMEOUT_MS = 15_000;
const LIFECYCLE_ACTION_TIMEOUT_MS = 180_000;

export const listApplications = (signal?: AbortSignal) => catalog.listApplications({}, { signal });

/** Vrooli's control plane reports stopped work as both `available` and `stopped`. */
export function isApplicationStopped(runtimeState: string): boolean {
  return runtimeState === "stopped" || runtimeState === "available";
}

export type ApplicationStartResult = { application: Application; outcome: string };

export class ApplicationStartAuthenticationError extends Error {
  constructor() {
    super("A current Portal account session is required to start an application");
    this.name = "ApplicationStartAuthenticationError";
  }
}

/** Start uses the existing operator-authorized lifecycle owner. It is never
 * inferred from a catalogue read and is never automatically retried. */
export async function startApplication(scenario: string, access?: ChatAccess): Promise<ApplicationStartResult> {
  if (!/^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$/.test(scenario) || scenario === "portal") {
    throw new InvalidApplicationTargetError(scenario);
  }
  access?.signal.throwIfAborted();
  if (!access?.account?.token || access.account.expires <= Date.now()) {
    throw new ApplicationStartAuthenticationError();
  }
  const response = await lifecycle.act(
    { scenario, action: ApplicationLifecycleAction.START },
    {
      headers: { Authorization: `Bearer ${access.account.token}` },
      signal: access.signal,
      timeoutMs: LIFECYCLE_ACTION_TIMEOUT_MS,
    },
  );
  if (response.application?.scenario !== scenario) throw new InvalidApplicationTargetError(scenario);
  return { application: response.application, outcome: response.outcome };
}

export type ApplicationInstanceVariant = "auto" | "live" | "shadow";
export type ApplicationTarget = { application: Application; url: string; variant?: ApplicationInstanceVariant; shadowAvailable?: boolean };

export class InvalidApplicationTargetError extends Error {
  constructor(scenario: string) {
    super(`Gateway returned an invalid target for ${scenario}`);
    this.name = "InvalidApplicationTargetError";
  }
}

export class ApplicationTargetUnavailableError extends Error {
  constructor(readonly scenario: string) {
    super(`Portal could not confirm application ${scenario} is available`);
    this.name = "ApplicationTargetUnavailableError";
  }
}

export type ApplicationTargetMode = "direct" | "gateway";

export type ValidatedApplicationTarget = {
  target: ApplicationTarget;
  url: string;
  mode: ApplicationTargetMode;
};

export async function resolveApplication(
  scenario: string,
  signal?: AbortSignal,
  mode: ApplicationTargetMode = "direct",
  variant: ApplicationInstanceVariant = "live",
): Promise<ApplicationTarget> {
  let response: Awaited<ReturnType<typeof catalog.resolveApplication>>;
  try {
    response = await catalog.resolveApplication(
      { scenario, useGateway: mode === "gateway", instanceVariant: variant },
      { signal, timeoutMs: TARGET_RESOLUTION_TIMEOUT_MS },
    );
  } catch (cause) {
    if (cause instanceof ConnectError && cause.code === Code.FailedPrecondition) {
      throw new ApplicationTargetUnavailableError(scenario);
    }
    throw cause;
  }
  const target = safeApplicationTarget(response.url, scenario, mode);
  const resolvedVariant = response.instanceVariant === "shadow" ? "shadow" : response.instanceVariant === "live" ? "live" : "auto";
  if (response.application?.scenario !== scenario || !target || (variant !== "auto" && resolvedVariant !== variant)) {
    throw new InvalidApplicationTargetError(scenario);
  }
  return { application: response.application, url: target, variant: resolvedVariant, shadowAvailable: response.shadowAvailable };
}

function safeApplicationTarget(value: string, scenario: string, mode: ApplicationTargetMode): string | null {
  if (mode === "gateway") return value === `/apps/${scenario}/proxy/` ? value : null;
  try {
    const url = new URL(value);
    if ((url.protocol !== "https:" && url.protocol !== "http:") || url.username || url.password
      || url.origin === window.location.origin || url.pathname !== "/" || url.search || url.hash) return null;
    const currentHost = window.location.hostname.toLowerCase();
    const isLoopback = ["localhost", "127.0.0.1", "0.0.0.0", "::1", "[::1]"].includes(currentHost);
    const privateIPv4 = currentHost.match(/^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/);
    const octets = privateIPv4?.slice(1).map(Number);
    const [first, second] = octets ?? [];
    const isPrivateIPv4 = Boolean(octets && octets.every(value => value <= 255)
      && (first === 10 || first === 172 && second !== undefined && second >= 16 && second <= 31 || first === 192 && second === 168));
    const labels = currentHost.split(".");
    const privateLAN = isPrivateIPv4 || /^\[f[cd][0-9a-f]{2}:/u.test(currentHost);
    // A remote browser's localhost is a different device. Only accept a
    // port on the same LAN host, or a sibling HTTPS origin for a tunnel.
    const portTarget = isLoopback || privateLAN;
    if (!portTarget && (labels.length < 3 || octets || currentHost.includes(":"))) return null;
    const expectedHost = isLoopback ? "localhost" : privateLAN ? currentHost : `${scenario}.${labels.slice(1).join(".")}`;
    if (url.hostname.toLowerCase() !== expectedHost) return null;
    if (portTarget) {
      const explicitPort = Number(url.port);
      if (url.protocol === "http:" && !isLoopback && window.location.protocol === "https:") return null;
      if (!url.port || explicitPort < 1024 || explicitPort > 65535) return null;
    } else if (url.protocol !== "https:" || url.port) {
      return null;
    }
    return url.href;
  } catch {
    return null;
  }
}

/** Reuses the catalog owner's URL contract at route-state and widget boundaries. */
export function validateApplicationTarget(value: unknown): ValidatedApplicationTarget | null {
  if (!value || typeof value !== "object") return null;
  const candidate = value as Record<string, unknown>;
  const application = candidate.application;
  if (!application || typeof application !== "object") return null;
  const descriptor = application as Record<string, unknown>;
  const scenario = descriptor.scenario;
  const label = descriptor.label;
  const url = candidate.url;
  if (typeof scenario !== "string" || typeof label !== "string" || typeof url !== "string"
    || !/^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$/.test(scenario) || scenario === "portal") return null;

  const mode: ApplicationTargetMode = url === `/apps/${scenario}/proxy/` ? "gateway" : "direct";
  const safeUrl = safeApplicationTarget(url, scenario, mode);
  if (!safeUrl) return null;
  const variant = candidate.variant;
  if (variant !== undefined && variant !== "auto" && variant !== "live" && variant !== "shadow") return null;
  const shadowAvailable = candidate.shadowAvailable;
  if (shadowAvailable !== undefined && typeof shadowAvailable !== "boolean") return null;
  const target: ApplicationTarget = {
    application: application as Application,
    url: safeUrl,
    ...(variant ? { variant } : {}),
    ...(typeof shadowAvailable === "boolean" ? { shadowAvailable } : {}),
  };
  return { target, url: safeUrl, mode };
}
