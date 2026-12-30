import { createClient, type Transport } from "@connectrpc/connect";
import { ChangeFeedService } from "@vrooli/proto-types/live-change/v1/change_feed_pb";

/** The authenticated read-only change feed on the same transport as every other call. */
export function liveChangesApi(transport: Transport) {
  const feed = createClient(ChangeFeedService, transport);
  return {
    watchChanges: (after: string | null, signal: AbortSignal) => feed.watchChanges({ after: after ?? "" }, { signal }),
  };
}
