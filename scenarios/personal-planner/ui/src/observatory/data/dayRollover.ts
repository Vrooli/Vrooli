import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef } from "react";
import type { IsoDate } from "../model/time";
import { DAY_SCOPED_KEYS } from "./queryKeys";
import { useWorkspaceProfile } from "./settings";
import { useWorkspaceNow } from "./today";

/**
 * Refreshes every day-scoped read when the workspace date changes (local
 * midnight in the profile's zone, a zone change, or a laptop waking the next
 * morning). Mounted once, in the shell.
 */
export function useWorkspaceDayRollover(): void {
  const { today } = useWorkspaceNow();
  // Until the profile answers, "today" is the browser's; its zone arriving is not a new day.
  const zoneKnown = useWorkspaceProfile().isSuccess;
  const client = useQueryClient();
  const seen = useRef<IsoDate | null>(null);
  useEffect(() => {
    if (!zoneKnown) return;
    const previous = seen.current;
    seen.current = today;
    if (previous === null || previous === today) return;
    for (const queryKey of DAY_SCOPED_KEYS) void client.invalidateQueries({ queryKey });
  }, [today, zoneKnown, client]);
}
