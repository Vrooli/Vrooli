import type { NutritionOrigin } from "../api/calendar";

export type NutritionCalendarHandoff = {
  eventKind: NutritionOrigin["event_kind"];
  title: string;
  notes: string;
  startAt: string;
  endAt: string;
  timezone: string;
  localDate: string;
  origin: NutritionOrigin;
};

const handoffKeys = [
  "nutrition_event_kind", "nutrition_title", "nutrition_notes", "nutrition_start_at", "nutrition_end_at",
  "nutrition_timezone", "nutrition_workspace_id", "nutrition_source_event_id", "nutrition_plan_revision",
  "nutrition_recipe_id", "nutrition_recipe_revision",
];

export function parseNutritionCalendarHandoff(params: URLSearchParams): { handoff: NutritionCalendarHandoff | null; error: string } {
  if (!handoffKeys.some((key) => params.has(key))) return { handoff: null, error: "" };
  const value = (key: string) => params.get(key)?.trim() ?? "";
  const kind = value("nutrition_event_kind");
  if (!["meal", "prep", "cook", "shopping", "fast"].includes(kind)) return { handoff: null, error: "This Nutrition Planner calendar link has an unsupported event kind." };
  const title = value("nutrition_title");
  const notes = params.get("nutrition_notes") ?? "";
  const startAt = value("nutrition_start_at");
  const endAt = value("nutrition_end_at");
  const timezone = value("nutrition_timezone");
  const workspaceID = value("nutrition_workspace_id");
  const sourceEventID = value("nutrition_source_event_id");
  const planRevision = value("nutrition_plan_revision");
  const recipeID = value("nutrition_recipe_id");
  const recipeRevision = value("nutrition_recipe_revision");
  if (!title || !workspaceID || !/^[A-Za-z0-9._-]{1,100}$/.test(workspaceID) || !sourceEventID || sourceEventID.length > 240 || !/^[1-9][0-9]{0,19}$/.test(planRevision)) {
    return { handoff: null, error: "This Nutrition Planner calendar link is missing a title or valid source identity." };
  }
  const instant = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/;
  const start = Date.parse(startAt);
  const end = Date.parse(endAt);
  if (!instant.test(startAt) || !instant.test(endAt) || !Number.isFinite(start) || !Number.isFinite(end) || end <= start) {
    return { handoff: null, error: "This Nutrition Planner calendar link needs an ordered timed interval with explicit offsets." };
  }
  try { new Intl.DateTimeFormat("en-US", { timeZone: timezone }).format(start); }
  catch { return { handoff: null, error: "This Nutrition Planner calendar link has an invalid IANA timezone." }; }
  if ((recipeID && (!recipeRevision || recipeID.length > 240 || !/^[1-9][0-9]{0,19}$/.test(recipeRevision))) || (!recipeID && recipeRevision) || ((kind === "fast" || kind === "shopping") && (recipeID || recipeRevision))) {
    return { handoff: null, error: "Recipe identity must include a valid ID and revision pair; shopping and fasting events cannot include a recipe." };
  }
  const parts = new Intl.DateTimeFormat("en-CA", { timeZone: timezone, year: "numeric", month: "2-digit", day: "2-digit" }).formatToParts(start);
  const part = (type: string) => parts.find((entry) => entry.type === type)?.value ?? "";
  const localDate = `${part("year")}-${part("month")}-${part("day")}`;
  const eventKind = kind as NutritionCalendarHandoff["eventKind"];
  return {
    error: "",
    handoff: {
      eventKind, title, notes, startAt, endAt, timezone, localDate,
      origin: {
        contract_version: 1,
        workspace_id: workspaceID,
        source_event_id: sourceEventID,
        event_kind: eventKind,
        plan_revision: planRevision,
        ...(recipeID ? { recipe_id: recipeID, recipe_revision: recipeRevision } : {}),
      },
    },
  };
}
