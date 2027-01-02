import { useEffect, useState } from "react";
import { getCoverage, type DailyCoverage } from "../../api/nutrition";
import type { PlanDraft } from "../../api/planning";
import { localDateString } from "../../lib/dates";

type CoverageRead = { state: "loading" | "error" | "ready"; days: DailyCoverage[] };

export function useCoverage(workspaceId: string, fromDate: string, toDate: string, draft?: PlanDraft, refresh = 0, enabled = true): CoverageRead {
  const [result, setResult] = useState<CoverageRead>({ state: "loading", days: [] });
  useEffect(() => {
    if (!enabled || !workspaceId || !fromDate || !toDate) return;
    let active = true;
    setResult((current) => ({ ...current, state: "loading" }));
    async function load() {
      const draftJson = draft ? JSON.stringify({ occurrences: draft.occurrences, unresolved: draft.unresolved }) : undefined;
      try {
        const days = await getCoverage({ workspaceId, fromDate, toDate, localDate: localDateString(), draftJson });
        if (active) setResult({ state: "ready", days });
      } catch {
        if (active) setResult({ state: "error", days: [] });
      }
    }
    void load();
    return () => { active = false; };
  }, [workspaceId, fromDate, toDate, draft, refresh, enabled]);

  return result;
}
