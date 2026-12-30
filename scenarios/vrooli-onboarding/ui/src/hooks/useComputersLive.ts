import { useQueryClient } from "@tanstack/react-query";
import { createLiveQueryWatch } from "@vrooli/api-base";
import { useEffect } from "react";
import { useApi } from "../api/context";

export const COMPUTERS_LIST_KEY = ["computers", "list"] as const;
const subscribe = createLiveQueryWatch(COMPUTERS_LIST_KEY);

/** The shell owns visibility. All screens read the same authorized computer list. */
export function useComputersLiveChanges(enabled: boolean): void {
  const client = useQueryClient();
  const { live } = useApi();
  useEffect(() => {
    if (!enabled) return;
    let stop: (() => void) | undefined;
    const observe = (resuming: boolean) => {
      if (document.hidden) {
        stop?.();
        stop = undefined;
      } else if (!stop) {
        stop = subscribe(client, {
          request: live.watchChanges,
          generation: live,
          refreshIfUnavailable: resuming,
        });
      }
    };
    const onVisibility = () => observe(true);
    document.addEventListener("visibilitychange", onVisibility);
    observe(false);
    return () => {
      document.removeEventListener("visibilitychange", onVisibility);
      stop?.();
    };
  }, [client, enabled, live]);
}
