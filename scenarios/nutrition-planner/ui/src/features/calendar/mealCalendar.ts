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

export type NutritionEvent = {
  workspaceId: string;
  sourceEventId: string;
  planRevision: string | number | bigint;
  eventKind: "meal" | "prep" | "cook" | "shopping" | "fast";
  title: string;
  notes?: string;
  startAt: string;
  endAt: string;
  timezone: string;
  recipeId?: string;
  recipeRevision?: string | number | bigint;
};

export function nutritionEventURL(base: string, input: NutritionEvent): string | undefined {
  const url = plannerURL(base, "plan");
  if (!url) return;
  const params = new URLSearchParams({
    view: "month",
    nutrition_event_kind: input.eventKind,
    nutrition_title: input.title,
    nutrition_notes: input.notes ?? "",
    nutrition_start_at: input.startAt,
    nutrition_end_at: input.endAt,
    nutrition_timezone: input.timezone,
    nutrition_workspace_id: input.workspaceId,
    nutrition_source_event_id: input.sourceEventId,
    nutrition_plan_revision: String(input.planRevision),
  });
  if (input.recipeId && input.recipeRevision !== undefined) {
    params.set("nutrition_recipe_id", input.recipeId);
    params.set("nutrition_recipe_revision", String(input.recipeRevision));
  }
  url.search = params.toString();
  return url.toString();
}

function plannerURL(base: string, path: string): URL | undefined {
  let url: URL;
  try {
    url = new URL(base.endsWith("/") ? base : base + "/");
  } catch {
    return;
  }
  if (!["https:", "http:"].includes(url.protocol) || url.username || url.password || url.search || url.hash) return;
  return new URL(path, url);
}
