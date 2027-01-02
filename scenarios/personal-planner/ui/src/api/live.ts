import { createClient } from "@connectrpc/connect";
import { ChangeFeedService } from "@vrooli/proto-types/live-change/v1/change_feed_pb";

import { transport } from "./client";

const changeFeed = createClient(ChangeFeedService, transport);

/** One long-poll request on the workspace's authenticated Connect transport. */
export function requestLiveChanges(after: string | null, signal: AbortSignal): Promise<{ cursor: string }> {
  return changeFeed.watchChanges({ after: after ?? "" }, { signal });
}
