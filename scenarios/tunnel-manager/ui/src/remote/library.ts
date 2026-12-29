import { strings } from "../consts/strings";
import { i18n } from "../i18n";
import { LeaseStatus, type Exposure } from "../api/exposure";
import { RouteSource, type ListRoutesResponse } from "../api/routes";
import type { RemoteApp } from "./types";

const glyphs: Record<string, string> = {
  "web-console": "terminal",
  mail: "mail",
  "file-browser": "folder",
  "photo-vault": "image",
  notes: "notebook",
};
export const deadline = (app: RemoteApp) =>
  app.lease?.expiresAt ? Number(app.lease.expiresAt.seconds) * 1000 : Infinity;
export function remaining(app: RemoteApp, now = Date.now()) {
  if (app.lease?.status === LeaseStatus.CLOSING)
    return i18n.t(strings.remote.closing);
  if (!app.active) return i18n.t(strings.remote.off);
  if (!app.lease) return i18n.t(strings.remote.alwaysOn);
  if (app.lease.untilStopped) return i18n.t(strings.remote.untilStopped);
  const mins = Math.ceil((deadline(app) - now) / 60000);
  if (!Number.isFinite(mins) || mins <= 0)
    return i18n.t(strings.remote.checkStatus);
  if (mins < 60) return String(mins) + i18n.t(strings.remote.minLeft);
  return (
    String(Math.floor(mins / 60)) +
    i18n.t(strings.remote.h) +
    (mins % 60 ? " " + String(mins % 60) + i18n.t(strings.remote.m) : "") +
    i18n.t(strings.remote.left)
  );
}
export function library(manifest: ListRoutesResponse, exposures: Exposure[]) {
  const available = new Map(
    manifest.availableApps.map((app) => [app.scenario, app]),
  );
  // ListExposures already reconciles current and closing grants. A scenario
  // can own several addresses, so never borrow another address's lease or URL.
  const published = new Map(exposures.map((e) => [e.publicUrl, e]));
  const describe = (id: string): RemoteApp => {
    const app = available.get(id);
    return {
      id,
      name:
        app?.name ||
        id.replace(/-/g, " ").replace(/\b\w/g, (c) => c.toUpperCase()),
      icon: glyphs[id] ?? "layout-grid",
      category: app?.category || i18n.t(strings.remote.other),
      localPort: app?.localPort,
      active: false,
    };
  };
  const registered = manifest.routes.map((route) => {
    const id = route.scenario || route.subdomain;
    const match = published.get(route.publicUrl);
    const exposure =
      match?.scenario === route.scenario && match.subdomain === route.subdomain
        ? match
        : undefined;
    const lease = exposure?.lease;
    const descriptor = describe(id);
    return {
      ...descriptor,
      route,
      exposure,
      lease,
      localPort: route.localPort,
      icon: route.source === RouteSource.EXTERNAL ? "globe" : descriptor.icon,
      active:
        route.enabled ||
        exposure?.enabled ||
        lease?.status === LeaseStatus.CLOSING ||
        lease?.status === LeaseStatus.ACTIVE,
    };
  });
  const known = new Set(registered.map((a) => a.id));
  return {
    registered: registered.sort((a, b) => Number(b.active) - Number(a.active)),
    choices: [...available.keys()].filter((id) => !known.has(id)).map(describe),
  };
}
