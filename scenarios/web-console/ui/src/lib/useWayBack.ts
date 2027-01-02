import { useEffect, useMemo, useState } from "react";
import { readWayBack, wayBackLink } from "@vrooli/api-base/client/way-back";

import { fetchOwnAppLink } from "../api/notifications";
import { logActionFailure } from "./errors";

/** The link back to whoever sent the person to this address, once it is known. */
export function useWayBack(search: string): string | undefined {
  // Only the two parameters matter: the rest of the query changes as panes do.
  const asked = readWayBack(search);
  const from = asked?.from;
  const path = asked?.path;
  const way = useMemo(() => (path ? { ...(from ? { from } : {}), path } : undefined), [from, path]);
  const [found, setFound] = useState<{ way: typeof way; link?: string }>({ way: undefined });
  useEffect(() => {
    if (!way) return;
    let gone = false;
    void wayBackLink(way, (app) => fetchOwnAppLink(app).catch((cause: unknown) => {
      logActionFailure("way_back.lookup", cause, { app });
      return "";
    })).then((link) => { if (!gone) setFound({ way, link }); });
    return () => { gone = true; };
  }, [way]);
  return way && found.way === way ? found.link : undefined;
}
