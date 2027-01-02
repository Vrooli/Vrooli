import { isKnownWorkspacePath, parseSidePane } from "./workspaceRoutes";
import { createContext } from "react";
import { parseFilePreviewDeepLink } from "../stores/useFilePreviewDeepLinkStore";
import {
  rewriteLocalhostUrlForProxy,
  type TerminalLinkActivation,
} from "./terminalFileLinks";

export type LinkDestination = {
  scenario: string;
  local: string;
  external?: string;
  apiPort?: number;
};
export type ConsoleLink = {
  file?: string;
  workspace?: string;
  href: string;
  alternative?: string;
  via?: "tunnel" | "local";
};

export const ConsoleLinks = createContext<{
  destinations: LinkDestination[];
  navigate?: (path: string) => void;
  choose?: (activation: TerminalLinkActivation) => void;
}>({ destinations: [] });

function webUrl(value: string, base?: string) {
  try {
    const u = new URL(value, base);
    if (/^https?:$/.test(u.protocol) && !u.username && !u.password) return u;
  } catch {
    /* A path or a malformed URL. */
  }
  return undefined;
}

function local(u: URL) {
  return /^(localhost\.?|127(?:\.\d+){3}|0\.0\.0\.0|\[::1\])$/i.test(
    u.hostname,
  );
}
function port(u: URL) {
  return Number(u.port || (u.protocol === "https:" ? 443 : 80));
}

// Copy URL parts individually. A path starting with // must never choose a host.
function at(base: URL, route: string, source: URL) {
  const result = new URL(base.href);
  result.pathname = base.pathname.replace(/\/$/, "") + route;
  result.search = source.search;
  result.hash = source.hash;
  return result.href;
}

// Markdown may contain hundreds of paths. Parse origins once per immutable
// discovery snapshot rather than once per anchor.
const registries = new WeakMap<
  LinkDestination[],
  { d: LinkDestination; ui?: URL; external?: URL }[]
>();
function destinationRegistry(destinations: LinkDestination[]) {
  const cached = registries.get(destinations);
  if (cached) return cached;
  const registry = destinations.map((d) => ({
    d,
    ui: webUrl(d.local),
    external: d.external ? webUrl(d.external) : undefined,
  }));
  registries.set(destinations, registry);
  return registry;
}

export function resolveConsoleLink(
  value: string,
  origin: string,
  destinations: LinkDestination[],
): ConsoleLink | undefined {
  if (/^file:\/\/(?:localhost)?\/(?![\/\\])/i.test(value)) {
    const here = webUrl(origin);
    if (!here) return;
    try {
      const source = new URL(value);
      const file = decodeURIComponent(source.pathname);
      if (source.host || /^\/[/\\]/.test(file) || file.includes("\0")) return;
      const preview = new URL("/", here);
      preview.searchParams.set("file", file);
      preview.hash = source.hash;
      return {
        file: parseFilePreviewDeepLink(preview.search, preview.hash) ?? file,
        href: preview.href,
      };
    } catch {
      return;
    }
  }
  if (!/^(?:https?:\/\/|\/|\?file=)/i.test(value)) return;
  const here = webUrl(origin);
  const target = webUrl(value, origin);
  if (!here || !target) return;
  const registry = destinationRegistry(destinations);
  const wc = registry.find((r) => r.d.scenario === "web-console");
  const sameConsole =
    target.origin === here.origin ||
    target.origin === wc?.external?.origin ||
    (local(target) &&
      (port(target) === Number(wc?.d.apiPort) ||
        (wc?.ui && port(target) === port(wc.ui)) ||
        (local(here) && port(target) === port(here))));
  // Unwrap Web Console's own port proxy only on a confirmed console origin.
  const proxy =
    sameConsole &&
    /^\/_local\/(ipv6\/)?([1-9]\d{0,4})(\/.*|$)/.exec(target.pathname);
  let source = target;
  if (proxy) {
    if (Number(proxy[2]) > 65535) return;
    source = new URL(
      "http://" + (proxy[1] ? "[::1]" : "localhost") + ":" + proxy[2],
    );
    source.pathname = proxy[3] || "/";
    source.search = target.search;
    source.hash = target.hash;
  }
  const sourceLocal = local(source);
  const entry = registry.find(({ ui, external }) =>
    sourceLocal
      ? ui && port(source) === port(ui)
      : external &&
        source.origin === external.origin &&
        (external.pathname === "/" ||
          source.pathname === external.pathname ||
          source.pathname.startsWith(
            external.pathname.replace(/\/$/, "") + "/",
          )),
  );
  const isConsole =
    (!proxy && sameConsole) ||
    entry?.d.scenario === "web-console" ||
    (sourceLocal &&
      (port(source) === Number(wc?.d.apiPort) ||
        (local(here) && port(source) === port(here))));
  if (isConsole) {
    const path = source.pathname;
    const preview =
      /^\/api\/v1\/sessions\/[\w-]+\/file-previews\/[\w-]+\/(?:blob|runtime\/?)$/.test(
        path,
      );
    const side = parseSidePane(source.search);
    const file = preview
      ? path
      : (parseFilePreviewDeepLink(source.search, source.hash) ??
        (side?.kind === "files" ? side.path : null));
    if (file) return { file, href: at(here, path, source) };
    if (
      (proxy || /^https?:/i.test(value)) &&
      isKnownWorkspacePath(path) &&
      !path.startsWith("//")
    ) {
      return {
        href: at(here, path, source),
        workspace: path + source.search + source.hash,
      };
    }
    if (
      (!value.startsWith("/") || proxy) &&
      (source.origin !== here.origin || proxy)
    )
      return { href: at(here, path, source) };
    return;
  }
  if (entry && sourceLocal && local(here) && !proxy)
    return { href: source.href };
  const fallback = rewriteLocalhostUrlForProxy(source.href, origin);
  if (
    entry &&
    sourceLocal &&
    !local(here) &&
    entry.external?.protocol === "https:" &&
    !local(entry.external)
  ) {
    const href = at(entry.external, source.pathname, source);
    return {
      href,
      alternative: fallback ?? undefined,
      via: "tunnel",
    };
  }
  if (
    entry &&
    !sourceLocal &&
    local(here) &&
    entry.ui &&
    local(entry.ui) &&
    entry.external
  ) {
    const route =
      source.pathname.slice(
        entry.external.pathname.replace(/\/$/, "").length,
      ) || "/";
    return {
      href: at(entry.ui, route, source),
      alternative: value,
      via: "local",
    };
  }
  if (fallback) return { href: fallback };
  return;
}
