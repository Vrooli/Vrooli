const routeOrigin = "http://rcl.workspace.local";

/** A local route, never a protocol-relative, scripted, or cross-origin URL. */
export function isWorkspaceRouteHref(value: string): boolean {
  if (
    !value.startsWith("/") ||
    value.startsWith("//") ||
    value.includes("\\") ||
    Array.from(value).some((character) => character.charCodeAt(0) < 0x20)
  ) {
    return false;
  }
  try {
    return new URL(value, routeOrigin).origin === routeOrigin;
  } catch {
    return false;
  }
}

export interface WorkspaceRoutablePage {
  id: string;
  route: string;
}

/** Resolve an explicit preview link to a page already present in the workspace. */
export function resolveWorkspaceRoutePage<T extends WorkspaceRoutablePage>(
  pages: T[],
  href: string,
): T | undefined {
  if (!isWorkspaceRouteHref(href)) return undefined;
  const target = new URL(href, routeOrigin);
  for (const page of pages) {
    if (!page.route.startsWith("/") || page.route.startsWith("//")) continue;
    try {
      const route = new URL(page.route, routeOrigin);
      if (
        route.origin === routeOrigin &&
        route.pathname + route.search === target.pathname + target.search
      ) {
        return page;
      }
    } catch {
      // An unaddressable page is not a preview navigation target.
    }
  }
  return undefined;
}
