import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { getRunFindings } from "../../api/runs";
import { StatusPill } from "../cards/StatusPill";

const verdictLabels: Record<string, string> = {
  PASS: "passed",
  FAIL: "failed",
  PARTIAL: "partial",
  NOT_EVALUATED: "not evaluated",
};

export function RetainedRunEvidence({ scenario, runId }: { scenario: string; runId: string }) {
  const [open, setOpen] = useState(false);
  const evidence = useQuery({
    queryKey: ["retained-run-evidence", scenario, runId],
    queryFn: async ({ signal }) => {
      const response = await getRunFindings(`scenario:${scenario}`, runId, signal);
      if (response.runId !== runId) throw new Error("Retained run identity mismatch");
      return response;
    },
    enabled: open,
    staleTime: Infinity,
    retry: false,
  });

  return (
    <details onToggle={(event) => setOpen(event.currentTarget.open)} className="mt-4 rounded-lg border border-white/10 px-3">
      <summary className="cursor-pointer py-2 text-sm font-medium text-slate-200">Phase evidence</summary>
      {open && evidence.isPending && <p role="status" className="pb-3 text-sm text-slate-400">Loading retained evidence…</p>}
      {open && evidence.isError && <p role="status" className="pb-3 text-sm text-amber-200">Retained phase evidence is unavailable.</p>}
      {open && evidence.data && (
        <div className="grid gap-2 pb-3 text-sm text-slate-300">
          <div><StatusPill status={verdictLabels[evidence.data.verdict] ?? "unknown verdict"} /></div>
          {evidence.data.phases.length === 0 ? <p>No phase results were retained.</p> : (
            <ul className="divide-y divide-white/10">
              {evidence.data.phases.map((phase) => (
                <li key={phase.name} className="flex flex-wrap items-center justify-between gap-2 py-2">
                  <span>{phase.name}</span>
                  <StatusPill status={phase.status === "missing" ? "missing result" : phase.status.replace(/_/g, " ")} />
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </details>
  );
}
