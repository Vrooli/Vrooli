export type MealOrigin = {
  workspace_id: string;
  planned_date: string;
  slot: string;
  purpose: "prep" | "cook";
  plan_revision: string;
  recipe_id: string;
  recipe_revision: string;
  method_id?: string;
  timezone: string;
};

export type MealBlock = {
  key: string;
  date: string;
  title: string;
  revision: string;
  minutes: string;
  timezone: string;
  origin?: MealOrigin;
  nutritionOrigin?: {
    contract_version: 1;
    workspace_id: string;
    source_event_id: string;
    event_kind: "prep" | "cook";
    plan_revision: string;
    recipe_id: string;
    recipe_revision: string;
  };
};

export function validMealBlockDate(value: string) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const date = new Date(value + "T12:00:00Z");
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value;
}

export function readMealBlock(hash: string): MealBlock | undefined {
  const params = new URLSearchParams(hash.replace(/^#/, ""));
  const workspace = params.get("workspace") ?? "";
  const date = params.get("date") ?? "";
  const slot = params.get("slot") ?? "";
  const kind = params.get("kind");
  const revision = params.get("revision") ?? "";
  const minutes = Number(params.get("minutes"));
  if (!/^[\w.-]{1,100}$/.test(workspace) || !slot || slot !== slot.trim() || new TextEncoder().encode(slot).length > 160 || !validMealBlockDate(date) ||
    !/^\d{1,20}$/.test(revision) || (kind !== "prep" && kind !== "cook")) return;
  const title = (params.get("title") ?? "").trim().slice(0, 140);
  const recipeId = params.get("recipe") ?? "";
  const recipeRevision = params.get("recipeRevision") ?? "";
  const methodId = params.get("method") ?? undefined;
  const timezone = params.get("timezone") ?? "";
  const contract = params.get("contract") ?? "";
  const sourceEventId = params.get("sourceEvent") ?? "";
  const sourcePresent = recipeId || recipeRevision || timezone || methodId;
  let origin: MealOrigin | undefined;
  let nutritionOrigin: MealBlock["nutritionOrigin"];
  if (sourcePresent) {
    if (!positiveRevision(revision) || !positiveRevision(recipeRevision) || !recipeId.trim() ||
        new TextEncoder().encode(recipeId).length > 240 || (methodId && new TextEncoder().encode(methodId).length > 240) ||
        !isIanaTimezone(timezone)) return;
    origin = {
      workspace_id: workspace, planned_date: date, slot, purpose: kind,
      plan_revision: revision, recipe_id: recipeId, recipe_revision: recipeRevision, method_id: methodId, timezone,
    };
    if (contract === "nutrition.v1") {
      if (!sourceEventId || new TextEncoder().encode(sourceEventId).length > 240) return;
      nutritionOrigin = {
        contract_version: 1, workspace_id: workspace, source_event_id: sourceEventId,
        event_kind: kind, plan_revision: revision, recipe_id: recipeId, recipe_revision: recipeRevision,
      };
      origin = undefined;
    } else if (contract) return;
  } else if (contract || sourceEventId) {
    return;
  }
  const key = nutritionOrigin
    ? `nutrition.v1.${encodeKeyPart(workspace)}.${encodeKeyPart(sourceEventId)}`
    : "nooch." + [workspace, date, slot.toLowerCase(), kind].map((value) => encodeURIComponent(value)).join("~");
  return {
    key,
    date, title: title || (kind === "cook" ? "Cook meal" : "Meal prep"), revision, minutes: Number.isInteger(minutes) && minutes > 0 && minutes <= 720 ? String(minutes) : "", timezone, origin, nutritionOrigin,
  };
}

function encodeKeyPart(value: string) {
  return Array.from(value, (character) => (character.codePointAt(0) ?? 0).toString(16).padStart(6, "0")).join("");
}

function positiveRevision(value: string) {
  return /^[1-9]\d{0,19}$/.test(value) && BigInt(value) <= 18446744073709551615n;
}

export function isIanaTimezone(value: string) {
  if (!value || value.startsWith("+") || value.startsWith("-") || value === "Local") return false;
  try {
    new Intl.DateTimeFormat("en", { timeZone: value });
    return true;
  } catch {
    return false;
  }
}

export function matchesMealOrigin(left: MealOrigin, right: MealOrigin) {
  return left.workspace_id === right.workspace_id && left.planned_date === right.planned_date
    && left.slot.toLowerCase() === right.slot.toLowerCase() && left.purpose === right.purpose
    && left.recipe_id === right.recipe_id && left.recipe_revision === right.recipe_revision
    && (left.method_id ?? "") === (right.method_id ?? "");
}

export function localParts(instant: Date, timeZone: string): { date: string; time: string } {
  const parts = new Intl.DateTimeFormat("en", {
    timeZone, year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23",
  }).formatToParts(instant);
  const part = (type: string) => parts.find((entry) => entry.type === type)?.value;
  return { date: `${part("year")}-${part("month")}-${part("day")}`, time: `${part("hour")}:${part("minute")}` };
}

export function matchingInstants(date: string, time: string, timeZone: string): Date[] {
  if (!validMealBlockDate(date) || !/^([01]\d|2[0-3]):[0-5]\d$/.test(time)) return [];
  const naive = Date.parse(`${date}T${time}:00Z`);
  // Probe offsets on either side of the local date so DST gaps/folds
  // resolve by matching the wall time, including half-hour transitions.
  const offsets = new Set<number>();
  for (const hours of [-36, -12, 0, 12, 36]) {
    const probe = naive + hours * 3_600_000;
    const local = localParts(new Date(probe), timeZone);
    offsets.add(Date.parse(`${local.date}T${local.time}:00Z`) - probe);
  }
  return [...offsets].map((offset) => new Date(naive - offset)).filter((instant) => {
    const local = localParts(instant, timeZone);
    return local.date === date && local.time === time;
  }).sort((left, right) => left.getTime() - right.getTime());
}
