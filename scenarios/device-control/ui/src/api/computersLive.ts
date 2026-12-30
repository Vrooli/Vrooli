import { createClient } from "@connectrpc/connect";
import { useQueryClient } from "@tanstack/react-query";
import { createLiveQueryWatch } from "@vrooli/api-base";
import { ChangeFeedService } from "@vrooli/proto-types/live-change/v1/change_feed_pb";
import { useEffect, useState } from "react";

import { useOperatorGeneration } from "../app/operator";
import { transport } from "./client";

export const computersKey = ["linked-computers"] as const;

const changeFeed = createClient(ChangeFeedService, transport);
const subscribe = createLiveQueryWatch(computersKey);

/** Share one bounded ChangeFeedService watch per query client and report
 * whether it is live. Callers use that signal only to choose between live
 * invalidation and the slower polling fallback; authorization, visibility and
 * transient failures remain owned by the watch itself. */
export function useComputersLiveChanges(visible: boolean): boolean {
  const client = useQueryClient();
  const generation = useOperatorGeneration();
  const [live, setLive] = useState({ generation, live: false });
  useEffect(() => {
    if (!visible) return;
    return subscribe(client, {
      generation,
      request: (after, signal) => changeFeed.watchChanges({ after: after ?? "" }, { signal }),
      refreshIfUnavailable: true,
      onState: (state) => setLive({ generation, live: state === "live" }),
    });
  }, [client, generation, visible]);
  return Object.is(live.generation, generation) && live.live;
}
