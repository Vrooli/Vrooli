import { createClient } from "@connectrpc/connect";
import type { LiveChangesState } from "@vrooli/api-base";
import { ChangeFeedService } from "@vrooli/proto-types/live-change/v1/change_feed_pb";

import { freshTransport } from "./client";

export type LiveRefreshHandler = (signal: AbortSignal) => void | Promise<void>;

const client = createClient(ChangeFeedService, freshTransport);
const listeners = new Set<LiveRefreshHandler>();
const busyTokens = new Set<symbol>();

/** Request the next scoped cursor through the authenticated fresh-read transport. */
export function requestLiveChanges(after: string | null, signal: AbortSignal): Promise<{ cursor: string }> {
  return client.watchChanges({ after: after ?? "" }, { signal });
}

export function subscribeLiveRefresh(handler: LiveRefreshHandler): () => void {
  listeners.add(handler);
  return () => { listeners.delete(handler); };
}

export async function refreshLiveData(signal: AbortSignal): Promise<void> {
  const pending: Promise<unknown>[] = [];
  const failures: unknown[] = [];
  for (const handler of Array.from(listeners)) {
    if (signal.aborted) break;
    try {
      const result = handler(signal);
      if (result) pending.push(Promise.resolve(result).then(
        () => undefined,
        (error: unknown) => { failures.push(error); },
      ));
    } catch (error) {
      failures.push(error);
    }
  }
  await Promise.all(pending);
  // All open views still refresh, but a failed read keeps the watcher on the
  // same cursor and lets it classify Connect auth denial directly.
  if (failures.length > 0) throw failures[0];
}

export function registerLiveBusy(): () => void {
  const token = Symbol("live-busy");
  busyTokens.add(token);
  return () => { busyTokens.delete(token); };
}

export function isLiveBusy(): boolean {
  return busyTokens.size > 0;
}

export type { LiveChangesState };
