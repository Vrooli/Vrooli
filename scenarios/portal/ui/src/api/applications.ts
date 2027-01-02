import { Code, ConnectError, createClient } from "@connectrpc/connect";
import { ApplicationCatalogService, ApplicationLifecycleAction, ApplicationLifecycleService, ApplicationState } from "@vrooli/proto-types/portal/v1/surfaces/surfaces_pb";
import type { Application } from "@vrooli/proto-types/portal/v1/surfaces/surfaces_pb";
import { Availability } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import type { ChatAccess } from "./chat";
import { transport } from "./client";

export { ApplicationState } from "@vrooli/proto-types/portal/v1/surfaces/surfaces_pb";
export type { Application } from "@vrooli/proto-types/portal/v1/surfaces/surfaces_pb";

const catalog = createClient(ApplicationCatalogService, transport);
const lifecycle = createClient(ApplicationLifecycleService, transport);
const TARGET_RESOLUTION_TIMEOUT_MS = 15_000;
const LIFECYCLE_ACTION_TIMEOUT_MS = 180_000;
const PLAN_TIMEOUT_MS = 30_000;

export const listApplications = (signal?: AbortSignal) => catalog.listApplications({}, { signal });

/** Put away or not here: opening it never adds it; only a yes to Get does. */
export function needsGet(application: Pick<Application, "state">): boolean {
  return application.state === ApplicationState.PUT_AWAY || application.state === ApplicationState.NOT_HERE;
}

/** A declared app is not itself permission to launch or offer it. */
export function canReview(application: Pick<Application, "eligibility">): boolean {
  const check = application.eligibility;
  return !check || check.state === Availability.READY || check.state === Availability.NEEDS_APPROVAL || check.state === Availability.NEEDS_CHECK;
}

export function canOpenInPortal(application: Pick<Application, "eligibility">): boolean {
  const check = application.eligibility;
  return !check || (check.state === Availability.READY && !check.requiresDesktopWindow);
}

export class ApplicationNeedsGetError extends Error {
  constructor(readonly scenario: string) {
    super(`Application ${scenario} has to be got before it can be opened`);
    this.name = "ApplicationNeedsGetError";
  }
}

function assertTarget(scenario: string) {
  if (!/^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$/.test(scenario) || scenario === "portal") throw new InvalidApplicationTargetError(scenario);
}

/** Wakes a sleeping app. It needs no more sign-in than showing Portal does; the
 * person's own sign-in is passed on when there is one. It is never inferred from a
 * catalogue read and is never automatically retried. */
export async function wakeApplication(scenario: string, access?: ChatAccess) {
  assertTarget(scenario);
  access?.signal.throwIfAborted();
  const account = access?.account?.token && access.account.expires > Date.now() ? access.account : undefined;
  const response = await lifecycle.act({ scenario, action: ApplicationLifecycleAction.START }, {
    ...(account ? { headers: { Authorization: `Bearer ${account.token}` } } : {}),
    signal: access?.signal,
    timeoutMs: LIFECYCLE_ACTION_TIMEOUT_MS,
  });
  if (response.application?.scenario !== scenario) throw new InvalidApplicationTargetError(scenario);
  return response;
}

export type GetPlan = { url: string } | { blocker: string };

/** Where a person reads what getting an app would change and says yes: a page
 * of Vrooli Onboarding, which has the person's own sign-in. The library names
 * the page; Portal puts it on Onboarding's address as this person reaches it,
 * waking it when it sleeps, and adds nothing itself. A plan that cannot go
 * ahead gives the sentence that says why, and no page. */
export async function getPlan(scenario: string, signal: AbortSignal, access?: ChatAccess): Promise<GetPlan> {
  assertTarget(scenario);
  const { page, blocker } = await catalog.planApplication({ scenario }, { signal, timeoutMs: PLAN_TIMEOUT_MS });
  if (blocker) return { blocker };
  if (!/^\/plan\?wishes=[a-zA-Z0-9_-]+$/.test(page)) throw new InvalidApplicationTargetError("vrooli-onboarding");
  const onboarding = new URL((await openApplicationTarget("vrooli-onboarding", { signal, access })).url);
  const address = new URL(page, onboarding);
  if (address.origin !== onboarding.origin) throw new InvalidApplicationTargetError("vrooli-onboarding");
  return { url: address.href };
}

/** Opening an app: resolve it, and wake it first when it sleeps. */
export async function openApplicationTarget(
  scenario: string,
  { signal, access, mode = "direct", variant = "live" }: { signal: AbortSignal; access?: ChatAccess; mode?: ApplicationTargetMode; variant?: ApplicationInstanceVariant },
): Promise<ApplicationTarget> {
  try {
    return await resolveApplication(scenario, signal, mode, variant);
  } catch (cause) {
    if (!(cause instanceof ApplicationTargetUnavailableError)) throw cause;
    const application = (await listApplications(signal)).applications.find(item => item.scenario === scenario);
    signal.throwIfAborted();
    if (!application || application.state === ApplicationState.ON) throw cause;
    if (needsGet(application)) throw new ApplicationNeedsGetError(scenario);
    if (!canOpenInPortal(application)) throw cause;
    await wakeApplication(scenario, access ? { ...access, signal } : { actor: "legacy", signal });
    signal.throwIfAborted();
    return resolveApplication(scenario, signal, mode, variant);
  }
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
