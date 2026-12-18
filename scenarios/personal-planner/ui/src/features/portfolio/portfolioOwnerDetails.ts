import type { PortfolioOwnerWorkItem } from "../../api/portfolioRead";

export const approvedOwnerPrivacyClass = "internal_project_metadata";

export function portfolioOwnerLink(item: PortfolioOwnerWorkItem): string | undefined {
  if (!item.ownerRoute || item.ownerRouteState === "unavailable") return undefined;
  try {
    const url = new URL(item.ownerRoute);
    if (url.protocol !== "http:" || (url.hostname !== "127.0.0.1" && url.hostname !== "localhost") ||
      !url.port || url.username || url.password || url.hash) return undefined;
    const params = Array.from(url.searchParams.entries());
    if (item.sourceId === "content-desk") {
      if (url.pathname !== "/content" || params.length !== 1 || params[0]?.[0] !== "workIntentId" ||
        params[0]?.[1] !== item.sourceItemId) return undefined;
      return url.toString();
    }
    if (item.sourceId === "seo-optimizer") {
      const expectedPath = `/work/${encodeURIComponent(item.sourceItemId)}`;
      if (item.ownerRouteState !== "available" || url.pathname !== expectedPath || params.length !== 1 ||
        params[0]?.[0] !== "snapshot_revision" || !params[0]?.[1]) return undefined;
      return url.toString();
    }
  } catch {
    return undefined;
  }
  return undefined;
}

