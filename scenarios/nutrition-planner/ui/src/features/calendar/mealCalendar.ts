import { useQuery } from "@tanstack/react-query";
import { buildApiUrl } from "@vrooli/api-base";
import { REST_API_BASE } from "../../api/client";

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function mealCalendarTargetFromConfig(config: unknown): string {
  if (!isRecord(config)) return "";
  const url = config.url;
  return typeof url === "string" ? url : "";
}

export function useMealCalendarTarget(enabled: boolean) {
  return useQuery({
    queryKey: ["meal-calendar-target"],
    queryFn: async () => {
      const response = await fetch(buildApiUrl("/calendar-target", { baseUrl: REST_API_BASE }), { cache: "no-store" });
      if (!response.ok) throw new Error("Calendar destination is unavailable.");
      const config: unknown = await response.json();
      return mealCalendarTargetFromConfig(config);
    },
    enabled,
    retry: false,
    staleTime: 60_000,
  });
}

export type MealBlock = {
  workspaceId: string;
  date: string;
  slot: string;
  kind: "prep" | "cook";
  title: string;
  revision: string | number | bigint;
  recipeId: string;
  recipeRevision: string | number | bigint;
  methodId?: string;
  timezone?: string;
  minutes?: number;
};

export function mealBlockURL(base: string, input: MealBlock): string | undefined {
  let url: URL;
  try {
    url = new URL(base.endsWith("/") ? base : base + "/");
  } catch {
    return;
  }
  if (!["https:", "http:"].includes(url.protocol) || url.username || url.password || url.search || url.hash) return;
  url = new URL("plan/meal-block", url);
  const params = new URLSearchParams({
    workspace: input.workspaceId,
    date: input.date,
    slot: input.slot,
    kind: input.kind,
    title: input.kind === "cook" ? `Cook ${input.title}` : `Prep ${input.title}`,
    revision: String(input.revision),
    recipe: input.recipeId,
    recipeRevision: String(input.recipeRevision),
    timezone: input.timezone ?? Intl.DateTimeFormat().resolvedOptions().timeZone,
  });
  if (input.methodId) params.set("method", input.methodId);
  if (input.minutes !== undefined && input.minutes > 0 && Number.isFinite(input.minutes)) {
    params.set("minutes", String(Math.min(720, Math.ceil(input.minutes))));
  }
  url.hash = params.toString();
  return url.toString();
}
