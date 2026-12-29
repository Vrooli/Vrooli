import { strings } from "../consts/strings";
import { getCurrentLocale, i18n } from "../i18n";
import { SignInState } from "@vrooli/proto-types/tunnel-manager/v1/access/access_pb";

import { accessClient } from "../api/access";
import { configClient, OwnershipState } from "../api/config";
import { exposureClient, LeaseStatus } from "../api/exposure";
import {
  routesClient,
  RouteSource,
  Tier,
  PublicExposure,
  type Route,
} from "../api/routes";
import type { DurationRequest } from "./Duration";
import type { RemoteApp } from "./types";

export function address(app: RemoteApp) {
  const url = app.route?.publicUrl || app.exposure?.publicUrl;
  if (!url) return "";
  try {
    const target = new URL(url);
    if (target.protocol === "https:" && !target.username && !target.password)
      return target.origin;
  } catch {
    return "";
  }
  return "";
}

export async function prepare(
  app: RemoteApp,
  serviceTarget: string,
  domain: string,
) {
  if (app.route) return app;
  if (
    domain &&
    (domain.length > 253 ||
      !domain.includes(".") ||
      domain
        .split(".")
        .some((label) => !/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label)))
  ) {
    throw new Error(i18n.t(strings.remote.enterTheDomainNameWithoutA));
  }
  const { route } = await routesClient.createRoute({
    scenario: app.id,
    subdomain: app.id,
    enabled: false,
    domain,
    publicExposure: PublicExposure.DISABLED,
    tier: Tier.LEASED,
    source: serviceTarget ? RouteSource.EXTERNAL : RouteSource.SCENARIO,
    localPort: serviceTarget ? 0 : app.localPort,
    serviceTarget,
  });
  if (!route || route.enabled)
    throw new Error(i18n.t(strings.remote.couldnTConfirmADisabledAddress));
  return { ...app, route };
}

export async function checkAccess(app: RemoteApp, published: boolean) {
  const url = address(app);
  if (!url) throw new Error(i18n.t(strings.remote.thisAppNeedsAValidHTTPS));
  return checkHostAccess(new URL(url).hostname, published);
}

export async function checkHostAccess(
  host: string,
  published: boolean,
  signal?: AbortSignal,
) {
  const { findings } = await accessClient.auditAccess({}, { signal });
  const match = findings.find((f) => f.hostname === host);
  if (
    findings.some(
      (f) => f.published && !f.declaredPublic && f.state !== SignInState.ASKS,
    )
  ) {
    throw new Error(i18n.t(strings.remote.someAddressesHaveUnresolvedSignIn));
  }
  if (
    !match ||
    !!match.declaredPublic ||
    !!match.closure ||
    match.publicPath?.state === SignInState.OPEN ||
    match.published !== published ||
    match.setup?.state !== SignInState.ASKS ||
    match.setup.openPaths.length ||
    (published &&
      (match.state !== SignInState.ASKS ||
        match.outside?.state !== SignInState.ASKS))
  ) {
    throw new Error(
      match?.detail || i18n.t(strings.remote.verifyPolicyError, { host }),
    );
  }
  return (
    match.setup.application?.policies.join(" · ") ||
    i18n.t(strings.remote.accountsAllowedByCloudflareAccess)
  );
}

async function revoke(leaseId: string) {
  const { retracted } = await exposureClient.revokeLease({ leaseId });
  if (!retracted)
    throw new Error(i18n.t(strings.remote.remoteClosureIsStillUnconfirmed));
}

function sameRoute(current: Route | undefined, target: Route) {
  return (
    current?.id === target.id &&
    current.publicUrl === target.publicUrl &&
    current.tier === target.tier &&
    current.scenario === target.scenario &&
    current.serviceTarget === target.serviceTarget &&
    current.localPort === target.localPort &&
    current.source === target.source &&
    !current.leaseId
  );
}

// Converting an always-on address is separate from granting a session.
// Recheck the saved target and keep it disabled across the policy change.
export async function switchToSessions(app: RemoteApp): Promise<RemoteApp> {
  const route = app.route;
  const stale = () =>
    new Error(i18n.t(strings.remote.checkThisAddressInDiagnostics));
  if (
    !route?.id ||
    route.tier !== Tier.CORE ||
    route.enabled ||
    app.active ||
    app.lease ||
    !address(app)
  )
    throw stale();
  const { route: current } = await routesClient.getRoute({ id: route.id });
  if (
    !current ||
    current.enabled ||
    !sameRoute(current, route) ||
    current.updatedAt?.seconds !== route.updatedAt?.seconds ||
    current.updatedAt?.nanos !== route.updatedAt?.nanos
  )
    throw stale();
  const { route: saved } = await routesClient.updateRoute({
    id: route.id,
    expectedUpdatedAt: current.updatedAt,
    tier: Tier.LEASED,
    enabled: false,
    publicExposure: PublicExposure.DISABLED,
  });
  if (
    !saved ||
    saved.enabled ||
    saved.publicExposure !== PublicExposure.DISABLED ||
    !sameRoute(saved, { ...route, tier: Tier.LEASED })
  )
    throw stale();
  return { ...app, route: saved };
}

// A confirmation applies to one address and one session. A refreshed inventory
// must never silently redirect the action to a replacement lease or hostname.
export function stillSelected(target: RemoteApp, apps: RemoteApp[]) {
  return apps.some(
    (current) =>
      current.active &&
      current.route?.id === target.route?.id &&
      current.route?.tier === target.route?.tier &&
      current.lease?.id === target.lease?.id &&
      address(current) === address(target) &&
      current.id === target.id,
  );
}

export async function stop(app: RemoteApp) {
  const { route, lease } = app;
  const stale = () =>
    new Error(i18n.t(strings.remote.checkThisAddressInDiagnostics));
  if (!route || !app.active) throw stale();
  if (route.tier === Tier.LEASED) {
    if (
      !lease?.id ||
      lease.scenario !== route.scenario ||
      (route.leaseId && route.leaseId !== lease.id) ||
      (lease.status !== LeaseStatus.ACTIVE &&
        lease.status !== LeaseStatus.CLOSING)
    )
      throw stale();
    return revoke(lease.id);
  }
  if (
    route.tier !== Tier.CORE ||
    lease ||
    route.leaseId ||
    !route.id ||
    !route.publicUrl ||
    !address(app)
  )
    throw stale();
  // CORE has no lease ID to protect an update by stable route ID alone.
  const { route: current } = await routesClient.getRoute({ id: route.id });
  if (
    !current?.enabled ||
    !sameRoute(current, route) ||
    current.updatedAt?.seconds !== route.updatedAt?.seconds ||
    current.updatedAt?.nanos !== route.updatedAt?.nanos
  )
    throw stale();
  const hostname = new URL(address(app)).hostname;
  const { route: disabled } = await routesClient.updateRoute({
    id: route.id,
    expectedUpdatedAt: current.updatedAt,
    enabled: false,
  });
  if (!disabled || disabled.enabled || !sameRoute(disabled, route))
    throw stale();
  const { entries } = await configClient.getDrift({});
  const entry = entries.find((item) => item.hostname === hostname);
  if (entry?.state === OwnershipState.ORPHANED) {
    await configClient.pruneIngress({ hostname });
  } else if (entry)
    throw new Error(i18n.t(strings.remote.reviewThisAddressWithItsOwner));
  const audit = await accessClient.auditAccess({});
  const finding = audit.findings.find((f) => f.hostname === hostname);
  if (!finding || finding.published)
    throw new Error(i18n.t(strings.remote.remoteClosureIsStillUnconfirmed));
}

export async function allow(
  app: RemoteApp,
  duration: DurationRequest,
  localOwnerId?: string,
) {
  const { lease, publicUrl } = await exposureClient.expose({
    scenario: app.id,
    requestedBy: "tunnel-manager",
    localOwnerId: localOwnerId || undefined,
    ...duration,
  });
  if (!lease)
    throw new Error(i18n.t(strings.remote.noSessionReturnedReviewTheAddress));
  const active = { ...app, active: true, lease };
  try {
    if (
      lease.status !== LeaseStatus.ACTIVE ||
      new URL(publicUrl).origin !== address(app)
    )
      throw new Error(i18n.t(strings.remote.theAddressChangedDuringSetup));
    await checkAccess(active, true);
  } catch (error) {
    try {
      await revoke(lease.id);
    } catch {
      throw new Error(i18n.t(strings.remote.signInVerificationFailedAndThis));
    }
    throw new Error(
      i18n.t(strings.remote.accessWasWithdrawn) + description(error),
    );
  }
  return active;
}

export function description(error: unknown) {
  return error instanceof Error
    ? error.message
    : i18n.t(strings.remote.couldnTConfirmThisChangeCheck);
}

export function deadline(date: Date) {
  return (
    i18n.t(strings.remote.ends) +
    date.toLocaleString(getCurrentLocale(), {
      year: "numeric",
      month: "short",
      day: "numeric",
      hour: "numeric",
      minute: "2-digit",
      timeZoneName: "short",
    })
  );
}
