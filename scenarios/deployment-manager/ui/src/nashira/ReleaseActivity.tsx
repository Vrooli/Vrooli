import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { ArrowRight, CircleAlert, Clock3 } from "lucide-react";
import { useState } from "react";
import type { DeploymentProfile } from "../api/profiles";
import { request } from "./shops";
import { Retry } from "./feedback";
import { destination } from "./destinations";

interface Work {
  kind: "operation" | "review";
  id: string;
  app: string;
  profile: string;
  state: string;
  channel: string;
  revision: string;
  release?: string;
  stage?: string;
  deployment?: string;
  updated: string;
}

const stateNames: Record<string, string> = {
  queued: "Waiting for a worker",
  running: "In progress",
  ambiguous: "Outcome unknown. Check before retrying.",
  failed: "Release failed",
  collecting: "Collecting evidence",
  blocked: "Readiness blocked",
  agent_review: "Awaiting review",
};
function waiting(item: Work) {
  return ["queued", "running", "collecting"].includes(item.state);
}
function target(item: Work, profile: DeploymentProfile) {
  const query = new URLSearchParams({ app: item.app, profile: item.profile });
  if (item.kind === "review") {
    query.set("page", "checks");
    query.set("review", item.id);
    return "?" + query.toString();
  }
  query.set("operation_id", item.id);
  if (destination(profile) === "cloud") {
    query.set("page", "cloud");
    if (item.deployment) {
      query.set("deployment", item.deployment);
      query.set("environment", item.channel === "stable" ? "production" : item.channel);
    }
    return "?" + query.toString();
  }
  return (
    "/releases/" +
    encodeURIComponent(item.release ?? "") +
    "?" +
    query.toString()
  );
}

export function ReleaseActivity({
  profiles,
  app,
}: {
  profiles: DeploymentProfile[];
  app?: string;
}) {
  const [all, expand] = useState(false);
  const checks = useQuery({
    queryKey: ["release-activity"],
    queryFn: async () => {
      const rows = await request<Work[]>("shops/activity");
      if (
        !Array.isArray(rows) ||
        rows.some(
          (item) =>
            !item.id ||
            !item.app ||
            !item.profile ||
            !item.state ||
            !item.channel ||
            (item.deployment !== undefined && typeof item.deployment !== "string") ||
            typeof item.revision !== "string" ||
            !Number.isFinite(Date.parse(item.updated)) ||
            !(
              item.kind === "review" ||
              (item.kind === "operation" && item.release)
            ),
        )
      )
        throw new Error("The deployment report is incomplete.");
      return rows;
    },
    retry: false,
    refetchOnWindowFocus: "always",
    refetchInterval: (q) => (q.state.data?.some(waiting) ? 5000 : 45000),
  });
  if (checks.error)
    return (
      <Retry
        title="Couldn’t check active releases"
        error={checks.error}
        retry={() => void checks.refetch()}
      />
    );
  const byId = new Map(profiles.map((p) => [p.id, p]));
  const visible = (checks.data ?? []).flatMap((item) => {
    const p = byId.get(item.profile);
    return p && p.scenario === item.app && (!app || item.app === app)
      ? [{ item, p }]
      : [];
  });
  if (!visible.length) return null;
  const preview = visible.slice(0, 3);
  const remaining = visible.length - preview.length;
  return (
    <section className="release-activity">
      <h2>In progress and waiting</h2>
      <div aria-live="polite">
        {(all ? visible : preview).map(({ item, p }) => {
          const active = waiting(item);
          const Icon = active ? Clock3 : CircleAlert;
          const stage = item.stage?.replace(/[_-]/g, " ");
          const summary = stateNames[item.state] || item.state;
          const delayed =
            active && Date.now() - Date.parse(item.updated) > 300000;
          return (
            <Link
              key={item.kind + item.id}
              className="arow"
              to={target(item, p)}
            >
              <Icon size={22} className={!active || delayed ? "badt" : "mut"} />
              <span>
                <b>
                  {p.name} ·{" "}
                  {item.kind === "review"
                    ? item.revision.slice(0, 10)
                    : item.revision}{" "}
                  · {item.channel}
                </b>
                <span>
                  {item.deployment && <small>Server · {item.deployment}</small>}
                  {summary}
                  {stage ? " · " + stage : ""}
                </span>
                <small>
                  {delayed ? "No recent update. " : ""}Last report{" "}
                  {new Date(item.updated).toLocaleString()}
                </small>
              </span>
              <ArrowRight size={18} />
            </Link>
          );
        })}
      </div>
      {remaining > 0 && (
        <button
          className="b txt"
          aria-expanded={all}
          onClick={() => expand(!all)}
        >
          {all
            ? "Show less"
            : remaining === 1
              ? "1 more deployment"
              : String(remaining) + " more deployments"}
        </button>
      )}
    </section>
  );
}
