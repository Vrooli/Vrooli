import { useEffect, useRef } from "react";

import { subscribeLiveRefresh, type LiveRefreshHandler } from "../api/live";

/** Subscribe an open view to the shared live cursor without re-registering per render. */
export function useLiveRefresh(handler: LiveRefreshHandler, enabled = true): void {
  const latest = useRef(handler);
  latest.current = handler;
  useEffect(() => {
    if (!enabled) return;
    return subscribeLiveRefresh((signal) => latest.current(signal));
  }, [enabled]);
}
