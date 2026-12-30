import { ChangeFeedService } from "@vrooli/proto-types/live-change/v1/change_feed_pb";

const watchPath = `/${ChangeFeedService.typeName}/${ChangeFeedService.method.watchChanges.name}`;

/** REST inventory is mounted at /api/v1. Connect paths are relative to the API origin. */
export function requestPath(target: unknown): string {
  const url = target instanceof Request ? target.url : String(target);
  return new URL(url, window.location.origin).pathname.replace(/^\/api\/v1(?=\/)/, "");
}

/** Only the exact read procedure may be excluded from mutation assertions. */
export function isRosterWatch(target: unknown, method = "GET"): boolean {
  const url = new URL(target instanceof Request ? target.url : String(target), window.location.origin);
  return url.origin === window.location.origin && method === "POST" && url.pathname === watchPath;
}

/** Simulate a previous controller serving the roster without a change feed. */
export function missingRosterWatch(): Promise<Response> {
  return Promise.resolve(new Response(null, { status: 404 }));
}
