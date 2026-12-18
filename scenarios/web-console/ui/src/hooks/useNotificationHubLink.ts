import { useActionQuery } from "../lib/actionQueries";
import { fetchScenarioLink } from "../api/notifications";

const HUB_LINK_QUERY_KEY = ["scenario-link", "notification-hub"] as const;

export function useNotificationHubLink(enabled: boolean) {
  // The link to Notification Hub is resolved server-side so it carries the
  // right shape for the operator's current origin (tunnel subdomain on mobile,
  // localhost on the same machine). A sibling subdomain is also a distinct
  // origin, which is what lets an installed Notification Hub PWA open instead of
  // a bare browser tab.
  return useActionQuery({
    queryKey: HUB_LINK_QUERY_KEY,
    queryFn: () => fetchScenarioLink("notification-hub"),
    enabled,
    staleTime: 5 * 60_000,
    retry: false,
    meta: { operation: "notifications.hub_link.get" },
  });
}

export function packetUrl(base: string | undefined, id: string, embeddedRevision?: number): string | null {
  if (!base || !id || id === "." || id === "..") return null;
  try {
    const url = new URL(base);
    if (!["http:", "https:"].includes(url.protocol)) return null;
    url.pathname = url.pathname.replace(/\/+$/, "") + (embeddedRevision == null ? "/asks/" : "/embedded/asks/") + encodeURIComponent(id);
    url.search = embeddedRevision == null ? "" : "?revision=" + embeddedRevision;
    url.hash = "";
    return url.href;
  } catch {
    return null;
  }
}
