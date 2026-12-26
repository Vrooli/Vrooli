import { queryOptions } from "@tanstack/react-query";
import { request } from "./shops";

export interface Trial {
  candidate?: { version: string; eligible: boolean; reason: string };
  state: "none" | "unconnected" | "testing" | "stopped" | "ready";
  revision: number;
  artifact_id: number;
  version: string;
  admitted: number;
  opened: number;
  failed: number;
  stop_cause?: "owner" | "launch_failed" | "launch_timeout";
  stable_version?: string;
  limit?: number;
  reason: string;
}

// Website and Linux both read the same stable channel for this profile.
export function trialOptions(
  app: string,
  profile: string,
  shop: string,
  candidate?: string,
) {
  const params = new URLSearchParams({ app, profile });
  if (candidate) params.set("candidate_version", candidate);
  return queryOptions({
    queryKey: ["trial", profile, app, candidate ?? ""],
    queryFn: () => request<Trial>(`shops/${shop}/trial?${params.toString()}`),
    retry: false,
    refetchInterval: (q) => (q.state.data?.state === "testing" ? 15000 : false),
  });
}

export function automaticStop(t: Trial) {
  return t.stop_cause === "launch_failed" || t.stop_cause === "launch_timeout";
}

export function stopDetail(t: Trial) {
  if (!automaticStop(t))
    return (
      t.reason ||
      "The website stopped offering this version to new installations."
    );
  const result =
    t.failed > 1 || t.stop_cause === "launch_timeout"
      ? "didn’t confirm startup"
      : "failed to open";
  return `${t.failed} of ${t.admitted} ${t.admitted === 1 ? "installation" : "installations"} ${result}.`;
}
