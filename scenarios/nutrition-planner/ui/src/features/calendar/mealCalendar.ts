import { useQuery } from "@tanstack/react-query";
import { buildApiUrl } from "@vrooli/api-base";
import { REST_API_BASE } from "../../api/client";
import type { PrepHandoff, PrepHandoffMeal, PrepWithdrawal } from "../../api/planning";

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
  const url = plannerURL(base, "plan/meal-block");
  if (!url) return;
  const params = new URLSearchParams({
    contract: "nutrition.v1",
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
  // Stable across plan revisions so Personal Planner can reopen the same
  // accepted event and report the source revision that was originally saved.
  params.set("sourceEvent", `${input.kind}:${input.date}:${input.slot}`);
  if (input.minutes !== undefined && input.minutes > 0 && Number.isFinite(input.minutes)) {
    params.set("minutes", String(Math.min(720, Math.ceil(input.minutes))));
  }
  url.hash = params.toString();
  return url.toString();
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

export function prepHandoffURL(base: string, snapshot: PrepHandoff, meal: PrepHandoffMeal): string | undefined {
  const appId = "nutrition-planner";
  const delivery = {
    idempotencyKey: `${meal.objectId}:${snapshot.revision}`,
    intent: {
      schemaVersion: 1,
      source: { appId, objectType: "meal_prep", objectId: meal.objectId, sourceRevision: snapshot.revision, sequence: snapshot.sequence },
      title: "Meal preparation",
      kind: "human_work",
      attention: "exclusive",
      effort: {
        originalEstimateMinutes: meal.activeMinutes,
        remaining: { centralMinutes: meal.activeMinutes },
        basis: "source",
      },
      timing: { preferredLocalDate: meal.date },
      constraints: {
        version: snapshot.revision,
        validatedAt: snapshot.validatedAt,
        validUntil: snapshot.validUntil,
        allowedActions: ["reserve_prep"],
      },
    },
  };
  return prepIntentURL(base, delivery);
}

export function prepWithdrawalURL(base: string, withdrawn: PrepWithdrawal): string | undefined {
  return prepIntentURL(base, {
    idempotencyKey: `${withdrawn.objectId}:${withdrawn.revision}`,
    intent: {
      schemaVersion: 1,
      source: {
        appId: "nutrition-planner", objectType: "meal_prep", objectId: withdrawn.objectId,
        sourceRevision: withdrawn.revision, sequence: withdrawn.sequence,
      },
      removed: true,
    },
  });
}

function prepIntentURL(base: string, delivery: object): string | undefined {
  const url = plannerURL(base, "plan/source-intents");
  if (!url) return;
  url.searchParams.set("source", "nutrition-planner");
  url.hash = new URLSearchParams({ "source-intent": JSON.stringify(delivery) }).toString();
  return url.toString();
}
