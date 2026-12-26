/**
 * Nutrition Planner hands a proposed calendar event to Planner by link
 * (docs/nutrition-event-contract.md). Two shapes arrive:
 *
 * - event link: `plan?view=month&nutrition_event_kind=…` with a timed interval;
 * - meal-block link: `plan/meal-block#contract=nutrition.v1&workspace&date&slot&kind=prep|cook…`,
 *   a prep or cook block whose start the owner chooses (older links omit the contract).
 *
 * Both become one `NutritionProposal`. Opening a link never creates anything:
 * the owner reviews and confirms, and the command key makes a repeat open
 * find the accepted event instead of creating a second one.
 */
import { NUTRITION_KINDS, type MealOrigin, type NutritionKind, type NutritionOrigin } from "./nutritionOrigin";
import type { IsoDate } from "./time";

const RECIPE_KINDS: readonly NutritionKind[] = ["meal", "prep", "cook"];

export type NutritionProposal = {
  /** Owner-scoped command key; the same source always gets the same key. */
  key: string;
  link: "event" | "block";
  kind: NutritionKind;
  title: string;
  notes: string;
  /** The day Nutrition Planner planned it for. */
  date: IsoDate;
  /** Proposed local start ("HH:MM"); empty when the owner chooses (meal blocks). */
  time: string;
  /** Proposed length; 0 when unknown. */
  minutes: number;
  timezone: string;
  planRevision: string;
  /** The exact instants an event link sent, reused while the owner keeps that time. */
  startAt?: string;
  endAt?: string;
  nutritionOrigin?: NutritionOrigin;
  mealOrigin?: MealOrigin;
};

export type HandoffError = "kind" | "identity" | "interval" | "zone" | "recipe" | "block";
export type HandoffResult = { proposal: NutritionProposal | null; error: HandoffError | null };

/** Longest block a meal-block link may propose, and the longest event the editor accepts. */
export const MAX_BLOCK_MINUTES = 720;
export const MAX_EVENT_MINUTES = 1440;

/* ------------------------------------------------------------ civil time */

export function isIsoDate(value: string): value is IsoDate {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const date = new Date(`${value}T12:00:00Z`);
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value;
}

export function isIanaTimezone(value: string): boolean {
  if (!value || value.startsWith("+") || value.startsWith("-") || value === "Local") return false;
  try {
    new Intl.DateTimeFormat("en", { timeZone: value });
    return true;
  } catch {
    return false;
  }
}

/** Minutes after midnight of a wall time "HH:MM", or null. */
export function wallMinute(time: string): number | null {
  const m = /^([01]\d|2[0-3]):([0-5]\d)$/.exec(time);
  return m ? Number(m[1]) * 60 + Number(m[2]) : null;
}

/** Wall date and time of an instant in a zone. */
export function localParts(instant: Date, timeZone: string): { date: IsoDate; time: string } {
  const parts = new Intl.DateTimeFormat("en", {
    timeZone, year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23",
  }).formatToParts(instant);
  const part = (type: Intl.DateTimeFormatPartTypes) => parts.find((p) => p.type === type)?.value ?? "";
  return { date: `${part("year")}-${part("month")}-${part("day")}`, time: `${part("hour")}:${part("minute")}` };
}

/**
 * Every instant showing this wall time in the zone, earliest first: none in a
 * spring-forward gap, two in an autumn fold.
 */
export function matchingInstants(date: string, time: string, timeZone: string): Date[] {
  if (!isIsoDate(date) || !/^([01]\d|2[0-3]):[0-5]\d$/.test(time)) return [];
  const naive = Date.parse(`${date}T${time}:00Z`);
  // Probe offsets either side of the date so gaps and folds (including
  // half-hour transitions) resolve by matching the wall time.
  const offsets = new Set<number>();
  for (const hours of [-36, -12, 0, 12, 36]) {
    const probe = naive + hours * 3_600_000;
    const local = localParts(new Date(probe), timeZone);
    offsets.add(Date.parse(`${local.date}T${local.time}:00Z`) - probe);
  }
  return [...offsets].map((offset) => new Date(naive - offset)).filter((instant) => {
    const local = localParts(instant, timeZone);
    return local.date === date && local.time === time;
  }).sort((a, b) => a.getTime() - b.getTime());
}

/* ----------------------------------------------------------- identities */

/** Each Unicode code point as six lowercase hex digits (the contract's key encoding). */
const keyPart = (value: string) => Array.from(value, (c) => (c.codePointAt(0) ?? 0).toString(16).padStart(6, "0")).join("");
export const nutritionKey = (workspace: string, sourceEvent: string) => `nutrition.v1.${keyPart(workspace)}.${keyPart(sourceEvent)}`;
const legacyBlockKey = (workspace: string, date: string, slot: string, kind: string) =>
  "nooch." + [workspace, date, slot.toLowerCase(), kind].map((v) => encodeURIComponent(v)).join("~");

const REVISION = /^[1-9]\d{0,19}$/;
const positiveRevision = (value: string) => REVISION.test(value) && BigInt(value) <= 18446744073709551615n;
const bytes = (value: string) => new TextEncoder().encode(value).length;
const isKind = (value: string): value is NutritionKind => (NUTRITION_KINDS as readonly string[]).includes(value);

/* -------------------------------------------------------------- parsers */

const EVENT_FIELDS = [
  "nutrition_event_kind", "nutrition_title", "nutrition_notes", "nutrition_start_at", "nutrition_end_at",
  "nutrition_timezone", "nutrition_workspace_id", "nutrition_source_event_id", "nutrition_plan_revision",
  "nutrition_recipe_id", "nutrition_recipe_revision",
] as const;
const INSTANT = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/;

export const hasEventLink = (params: URLSearchParams) => EVENT_FIELDS.some((key) => params.has(key));

/** The event link (`nutrition_*` query fields); `proposal` and `error` are both null when absent. */
export function readEventLink(params: URLSearchParams): HandoffResult {
  if (!hasEventLink(params)) return { proposal: null, error: null };
  const value = (key: (typeof EVENT_FIELDS)[number]) => params.get(key)?.trim() ?? "";
  const fail = (error: HandoffError): HandoffResult => ({ proposal: null, error });
  const kind = value("nutrition_event_kind");
  if (!isKind(kind)) return fail("kind");
  const title = value("nutrition_title");
  const workspace = value("nutrition_workspace_id");
  const sourceEvent = value("nutrition_source_event_id");
  const planRevision = value("nutrition_plan_revision");
  if (!title || !/^[A-Za-z0-9._-]{1,100}$/.test(workspace) || !sourceEvent || sourceEvent.length > 240 || !REVISION.test(planRevision)) return fail("identity");
  const startAt = value("nutrition_start_at");
  const endAt = value("nutrition_end_at");
  const start = Date.parse(startAt);
  const end = Date.parse(endAt);
  if (!INSTANT.test(startAt) || !INSTANT.test(endAt) || !Number.isFinite(start) || !Number.isFinite(end) || end <= start) return fail("interval");
  const timezone = value("nutrition_timezone");
  if (!isIanaTimezone(timezone)) return fail("zone");
  const recipeId = value("nutrition_recipe_id");
  const recipeRevision = value("nutrition_recipe_revision");
  if ((recipeId && (!recipeRevision || recipeId.length > 240 || !REVISION.test(recipeRevision))) || (!recipeId && recipeRevision)
    || (!RECIPE_KINDS.includes(kind) && (recipeId || recipeRevision))) return fail("recipe");
  const local = localParts(new Date(start), timezone);
  return {
    error: null,
    proposal: {
      key: nutritionKey(workspace, sourceEvent), link: "event", kind, title, notes: params.get("nutrition_notes") ?? "",
      date: local.date, time: local.time, minutes: Math.round((end - start) / 60_000), timezone, planRevision, startAt, endAt,
      nutritionOrigin: {
        contract_version: 1, workspace_id: workspace, source_event_id: sourceEvent, event_kind: kind, plan_revision: planRevision,
        ...(recipeId ? { recipe_id: recipeId, recipe_revision: recipeRevision } : {}),
      },
    },
  };
}

/** The meal-block link (a hash of URL fields); `block` error when it cannot be read. */
export function readMealBlock(hash: string): HandoffResult {
  const params = new URLSearchParams(hash.replace(/^#/, ""));
  const fail: HandoffResult = { proposal: null, error: "block" };
  const workspace = params.get("workspace") ?? "";
  const date = params.get("date") ?? "";
  const slot = params.get("slot") ?? "";
  const kind = params.get("kind");
  const revision = params.get("revision") ?? "";
  if (!/^[\w.-]{1,100}$/.test(workspace) || !slot || slot !== slot.trim() || bytes(slot) > 160 || !isIsoDate(date)
    || !/^\d{1,20}$/.test(revision) || (kind !== "prep" && kind !== "cook")) return fail;
  const recipeId = params.get("recipe") ?? "";
  const recipeRevision = params.get("recipeRevision") ?? "";
  const methodId = params.get("method") ?? undefined;
  const timezone = params.get("timezone") ?? "";
  const contract = params.get("contract") ?? "";
  const sourceEvent = params.get("sourceEvent") ?? "";
  let mealOrigin: MealOrigin | undefined;
  let nutritionOrigin: NutritionOrigin | undefined;
  if (recipeId || recipeRevision || timezone || methodId) {
    if (!positiveRevision(revision) || !positiveRevision(recipeRevision) || !recipeId.trim() || bytes(recipeId) > 240
      || (methodId && bytes(methodId) > 240) || !isIanaTimezone(timezone)) return fail;
    if (contract === "nutrition.v1") {
      if (!sourceEvent || bytes(sourceEvent) > 240) return fail;
      nutritionOrigin = {
        contract_version: 1, workspace_id: workspace, source_event_id: sourceEvent, event_kind: kind,
        plan_revision: revision, recipe_id: recipeId, recipe_revision: recipeRevision,
      };
    } else if (contract) {
      return fail;
    } else {
      mealOrigin = {
        workspace_id: workspace, planned_date: date, slot, purpose: kind, plan_revision: revision,
        recipe_id: recipeId, recipe_revision: recipeRevision, method_id: methodId, timezone,
      };
    }
  } else if (contract || sourceEvent) {
    return fail;
  }
  const minutes = Number(params.get("minutes"));
  return {
    error: null,
    proposal: {
      key: nutritionOrigin ? nutritionKey(workspace, sourceEvent) : legacyBlockKey(workspace, date, slot, kind),
      link: "block", kind, title: (params.get("title") ?? "").trim().slice(0, 140), notes: "",
      date, time: "", minutes: Number.isInteger(minutes) && minutes > 0 && minutes <= MAX_BLOCK_MINUTES ? minutes : 0,
      timezone, planRevision: revision, nutritionOrigin, mealOrigin,
    },
  };
}

/* -------------------------------------------- links in and out of Calendar */

/** Calendar's own marker for a carried meal-block hash. */
export const BLOCK_PARAM = "handoff";
export const BLOCK_VALUE = "meal-block";

/** What a Calendar address carries: an event link's fields, or a meal-block hash with the marker. */
export function readCalendarHandoff(search: string, hash: string): HandoffResult {
  const params = new URLSearchParams(search);
  if (params.get(BLOCK_PARAM) === BLOCK_VALUE) return readMealBlock(hash);
  return readEventLink(params);
}

/**
 * The Calendar address an old Plan link becomes. Handoff fields and the hash
 * travel unchanged; the day is the proposal's (or the old `date`), so the
 * calendar opens where the event lands. `event=<id>` keeps opening that event.
 */
export function calendarAddress(path: "plan" | "meal-block", search: string, hash: string): string {
  const from = new URLSearchParams(search);
  const to = new URLSearchParams();
  if (path === "meal-block") {
    const { proposal } = readMealBlock(hash);
    if (proposal) to.set("day", proposal.date);
    to.set(BLOCK_PARAM, BLOCK_VALUE);
    return `/calendar?${to.toString()}${hash.startsWith("#") ? hash : hash ? `#${hash}` : ""}`;
  }
  const { proposal } = readEventLink(from);
  const day = proposal?.date ?? from.get("date") ?? "";
  if (isIsoDate(day)) to.set("day", day);
  const event = from.get("event");
  if (event) to.set("event", event);
  for (const key of EVENT_FIELDS) {
    const value = from.get(key);
    if (value !== null) to.set(key, value);
  }
  const query = to.toString();
  return `/calendar${query ? `?${query}` : ""}`;
}

/** The same Calendar address with every handoff field removed (after the drawer closes). */
export function withoutHandoff(search: string): string {
  const params = new URLSearchParams(search);
  for (const key of [...EVENT_FIELDS, BLOCK_PARAM, "event"]) params.delete(key);
  const query = params.toString();
  return query ? `?${query}` : "";
}

/* ---------------------------------------------------- the owner's review */

/** What the owner edits before confirming. */
export type ProposalEdit = { title: string; date: IsoDate; time: string; minutes: number; timezone: string; fold: number | null; moveConfirmed: boolean };

export type EditProblem = "zone" | "time" | "fold" | "move" | "title" | "length";

export type EventInput = {
  title: string; subject: string; notes: string; event_kind: NutritionKind; availability: "busy"; timezone: string;
  all_day: false; start_date: ""; end_date_exclusive: ""; start_at: string; end_at: string;
};

export const editOf = (p: NutritionProposal): ProposalEdit => ({
  title: p.title, date: p.date, time: p.time, minutes: p.minutes, timezone: p.timezone, fold: null, moveConfirmed: false,
});

/** The instants the edit's wall time can mean (two in a fold, none in a gap). */
export const instantsOf = (e: ProposalEdit) => (isIanaTimezone(e.timezone) ? matchingInstants(e.date, e.time, e.timezone) : []);

/** The first thing stopping a confirm, in the order the owner meets them; null when it can be saved. */
export function editProblem(p: NutritionProposal, e: ProposalEdit): EditProblem | null {
  if (!isIanaTimezone(e.timezone)) return "zone";
  const instants = instantsOf(e);
  if (!instants.length) return "time";
  if (instants.length > 1 && e.fold === null) return "fold";
  if (p.link === "block" && e.date !== p.date && !e.moveConfirmed) return "move";
  if (!e.title.trim()) return "title";
  const limit = p.link === "block" ? MAX_BLOCK_MINUTES : MAX_EVENT_MINUTES;
  if (!Number.isInteger(e.minutes) || e.minutes < 1 || e.minutes > limit) return "length";
  return null;
}

const untouched = (p: NutritionProposal, e: ProposalEdit) =>
  e.date === p.date && e.time === p.time && e.minutes === p.minutes && e.timezone === p.timezone && e.fold === null;

/** The calendar event the owner confirms. An unchanged event link sends its own instants, so a retry is byte-identical. */
export function eventInputOf(p: NutritionProposal, e: ProposalEdit): EventInput | null {
  if (editProblem(p, e)) return null;
  const start = instantsOf(e)[e.fold ?? 0];
  if (!start) return null;
  const keep = p.startAt && p.endAt && untouched(p, e);
  return {
    title: e.title.trim(),
    subject: p.link === "block" ? "Nooch" : "",
    notes: p.link === "block" ? `Nooch planned date ${p.date}, plan revision ${p.planRevision}` : p.notes,
    event_kind: p.kind, availability: "busy", timezone: e.timezone, all_day: false, start_date: "", end_date_exclusive: "",
    start_at: keep ? p.startAt ?? "" : start.toISOString(),
    end_at: keep ? p.endAt ?? "" : new Date(start.getTime() + e.minutes * 60_000).toISOString(),
  };
}

/** The accepted event's wall date/time/length, for review and edits. */
export type StoredEvent = { start_at: string; end_at: string; timezone: string; all_day: boolean; start_date: string; nutrition_origin?: NutritionOrigin; meal_origin?: MealOrigin };

export function editOfEvent(p: NutritionProposal, event: StoredEvent & { title: string }): ProposalEdit {
  const local = localParts(new Date(event.start_at), event.timezone);
  const instants = matchingInstants(local.date, local.time, event.timezone);
  const at = instants.findIndex((i) => i.getTime() === Date.parse(event.start_at));
  return {
    title: event.title, date: local.date, time: local.time, minutes: Math.round((Date.parse(event.end_at) - Date.parse(event.start_at)) / 60_000),
    timezone: event.timezone, fold: instants.length > 1 && at >= 0 ? at : null, moveConfirmed: local.date !== p.date,
  };
}

export const eventDate = (event: StoredEvent): IsoDate => (event.all_day ? event.start_date : localParts(new Date(event.start_at), event.timezone).date);

/** Does the stored event belong to this link's source? A mismatch is a key collision the owner must resolve. */
export function sameSource(p: NutritionProposal, event: StoredEvent): boolean {
  if (p.nutritionOrigin) {
    const a = p.nutritionOrigin;
    const b = event.nutrition_origin;
    return !!b && b.workspace_id === a.workspace_id && b.source_event_id === a.source_event_id
      && b.event_kind === a.event_kind && (b.recipe_id ?? "") === (a.recipe_id ?? "") && (b.recipe_revision ?? "") === (a.recipe_revision ?? "");
  }
  const a = p.mealOrigin;
  const b = event.meal_origin;
  return !!a && !!b && a.workspace_id === b.workspace_id && a.planned_date === b.planned_date && a.slot.toLowerCase() === b.slot.toLowerCase()
    && a.purpose === b.purpose && a.recipe_id === b.recipe_id && a.recipe_revision === b.recipe_revision && (a.method_id ?? "") === (b.method_id ?? "");
}

/** The plan revision the stored event was accepted at, when Nutrition Planner has moved on since. */
export function newerPlan(p: NutritionProposal, event: StoredEvent): string | null {
  const stored = event.nutrition_origin?.plan_revision ?? event.meal_origin?.plan_revision;
  return stored && stored !== p.planRevision ? p.planRevision : null;
}
