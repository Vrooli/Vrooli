import { useEffect } from "react";

import { registerLiveBusy } from "../api/live";

/** Keep live refreshes deferred while this view has a write in flight. */
export function useLiveBusy(busy: boolean): void {
  useEffect(() => {
    if (!busy) return;
    return registerLiveBusy();
  }, [busy]);
}
