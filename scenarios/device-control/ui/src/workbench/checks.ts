import { useQuery } from "@tanstack/react-query";
import { request } from "@/api/client";

export interface Report {
  id: string; input_sha256: string; url: string; profile: string; status: string; reason?: string;
  started_at: string; duration_ms: number; browser?: string; evidence_expires_at: string; requests: number;
  checks?: { viewport: string; name: string; status: string; detail: string }[];
  evidence?: { viewport: string; path: string; sha256: string; width: number; height: number }[];
}
export const path = "/api/v1/verifications";
export const queryKey = ["workbench", "verifications"];
export function useVerifications() {
  return useQuery({
    queryKey, retry: false,
    queryFn: async ({ signal }) => {
      const items: Report[] = [];
      const seen = new Set<string>();
      let cursor: string | undefined;
      do {
        const page: { verifications: Report[]; next_cursor?: string } = await request(
          path + (cursor ? "?cursor=" + encodeURIComponent(cursor) : ""), { signal },
        );
        items.push(...page.verifications);
        cursor = page.next_cursor;
        if (cursor && seen.has(cursor)) throw new Error("Verification service repeated its cursor.");
        if (cursor) seen.add(cursor);
      } while (cursor);
      return items;
    },
    refetchInterval: q => q.state.data?.some(r => r.status === "running") ? 3000 : false,
  });
}


type Item<T> = T extends (infer E)[] ? E : never;
type Check = Item<Report["checks"]>;
type Capture = Item<Report["evidence"]>;
export interface Comparison {
  current_id: string;
  previous_id: string;
  regressions: number;
  fixes: number;
  unchanged: number;
  changes: { before: Check; after: Check; action: string }[];
  evidence: { before: Capture; after: Capture; changed: boolean }[];
}

function terminal(r: Report) {
  return r.status === "failed" || r.status === "passed";
}
export function matchingChecks(report: Report, items: Report[]) {
  if (!report.input_sha256 || !terminal(report)) return [];
  return items.filter(item => item.id !== report.id && terminal(item) &&
    item.input_sha256 === report.input_sha256 && item.url === report.url && item.profile === report.profile &&
    item.checks?.length === report.checks?.length && item.evidence?.length === report.evidence?.length &&
    Date.parse(item.started_at) <= Date.parse(report.started_at))
    .sort((a, b) => Date.parse(b.started_at) - Date.parse(a.started_at));
}
