import { describe, expect, it } from "vitest";
import {
  calendarAddress, editOf, editOfEvent, editProblem, eventInputOf, matchingInstants, newerPlan, nutritionKey, readCalendarHandoff, readEventLink,
  readMealBlock, sameSource, withoutHandoff, type NutritionProposal,
} from "./nutritionHandoff";

/** Nutrition Planner's event link (mealCalendar.ts `nutritionEventURL`). */
function eventLink(kind: string): URLSearchParams {
  const params = new URLSearchParams({
    view: "month",
    nutrition_event_kind: kind,
    nutrition_title: `Synthetic ${kind}`,
    nutrition_notes: "Owner review required",
    nutrition_start_at: "2026-11-01T01:30:00-04:00",
    nutrition_end_at: "2026-11-01T01:50:00-04:00",
    nutrition_timezone: "America/New_York",
    nutrition_workspace_id: "home",
    nutrition_source_event_id: `${kind}:2026-11-01:dinner`,
    nutrition_plan_revision: "12",
  });
  if (["meal", "prep", "cook"].includes(kind)) {
    params.set("nutrition_recipe_id", "tofu");
    params.set("nutrition_recipe_revision", "4");
  }
  return params;
}

/** Nutrition Planner's meal-block hash (mealCalendar.ts `mealBlockURL`). */
const BLOCK = "#contract=nutrition.v1&workspace=home&date=2026-12-21&slot=dinner&kind=cook&title=Cook+tofu&revision=7&recipe=tofu&recipeRevision=4&timezone=America%2FNew_York&method=stove&sourceEvent=cook%3A2026-12-21%3Adinner&minutes=45";

const proposal = (result: { proposal: NutritionProposal | null }) => {
  if (!result.proposal) throw new Error("link did not read");
  return result.proposal;
};

describe("event link", () => {
  it.each(["meal", "prep", "cook", "shopping", "fast"] as const)("preserves typed %s source identity", (kind) => {
    const { proposal: p, error } = readEventLink(eventLink(kind));
    expect(error).toBeNull();
    expect(p).toMatchObject({
      kind, date: "2026-11-01", time: "01:30", minutes: 20, timezone: "America/New_York", key: nutritionKey("home", `${kind}:2026-11-01:dinner`),
      nutritionOrigin: { contract_version: 1, workspace_id: "home", source_event_id: `${kind}:2026-11-01:dinner`, event_kind: kind, plan_revision: "12" },
    });
    if (["meal", "prep", "cook"].includes(kind)) expect(p?.nutritionOrigin).toMatchObject({ recipe_id: "tofu", recipe_revision: "4" });
    else expect(p?.nutritionOrigin).not.toHaveProperty("recipe_id");
  });

  it("rejects unsupported kinds, unordered intervals, and recipe identity on fasting events", () => {
    expect(readEventLink(eventLink("personal"))).toEqual({ proposal: null, error: "kind" });
    const unordered = eventLink("meal");
    unordered.set("nutrition_end_at", "2026-11-01T01:20:00-04:00");
    expect(readEventLink(unordered).error).toBe("interval");
    const fastWithRecipe = eventLink("fast");
    fastWithRecipe.set("nutrition_recipe_id", "tofu");
    fastWithRecipe.set("nutrition_recipe_revision", "4");
    expect(readEventLink(fastWithRecipe).error).toBe("recipe");
    const badZone = eventLink("meal");
    badZone.set("nutrition_timezone", "Mars/Olympus");
    expect(readEventLink(badZone).error).toBe("zone");
    expect(readEventLink(new URLSearchParams("view=month"))).toEqual({ proposal: null, error: null });
  });

  it("encodes the command key one code point per six hex digits", () => {
    expect(nutritionKey("h", "é")).toBe("nutrition.v1.000068.0000e9");
  });
});

describe("meal-block link", () => {
  it("reads the typed contract with its command key and the minutes to propose", () => {
    const p = proposal(readMealBlock(BLOCK));
    expect(p).toMatchObject({ link: "block", kind: "cook", date: "2026-12-21", time: "", minutes: 45, title: "Cook tofu", key: nutritionKey("home", "cook:2026-12-21:dinner") });
    expect(p.nutritionOrigin).toEqual({ contract_version: 1, workspace_id: "home", source_event_id: "cook:2026-12-21:dinner", event_kind: "cook", plan_revision: "7", recipe_id: "tofu", recipe_revision: "4" });
    expect(p.mealOrigin).toBeUndefined();
  });

  it("rejects invalid dates and keeps a saved slot identity across changes to its label and revision", () => {
    const base = "#workspace=demo&date=2026-11-01&slot=dinner&kind=cook";
    const pin = "&recipe=soup&recipeRevision=2&method=stove&timezone=Asia%2FKathmandu";
    const first = proposal(readMealBlock(base + "&title=Cook+soup&revision=3" + pin));
    const updated = proposal(readMealBlock(base + "&title=Cook+tofu&revision=5"));
    expect(first.key).toBe(updated.key);
    expect(first.title).not.toBe(updated.title);
    expect(first.mealOrigin).toMatchObject({ recipe_id: "soup", recipe_revision: "2", plan_revision: "3", timezone: "Asia/Kathmandu" });
    expect(updated.mealOrigin).toBeUndefined();
    expect(readMealBlock(base + "&recipe=soup&revision=3").error).toBe("block");
    expect(readMealBlock(base.replace("11-01", "02-30") + "&revision=3").error).toBe("block");
    expect(readMealBlock(BLOCK.replace("nutrition.v1", "nutrition.v9")).error).toBe("block");
  });
});

describe("civil time", () => {
  it("returns both distinct fold instants and rejects skipped wall time", () => {
    expect(matchingInstants("2026-11-01", "01:30", "America/New_York").map((v) => v.toISOString()))
      .toEqual(["2026-11-01T05:30:00.000Z", "2026-11-01T06:30:00.000Z"]);
    expect(matchingInstants("2026-03-08", "02:30", "America/New_York")).toEqual([]);
    expect(matchingInstants("2026-11-01", "00:00", "Asia/Kathmandu")[0]?.toISOString()).toBe("2026-10-31T18:15:00.000Z");
  });
});

describe("old Plan addresses", () => {
  it("send an event link to Calendar on its day with every field kept", () => {
    const link = eventLink("fast");
    const to = calendarAddress("plan", `?${link.toString()}`, "");
    const url = new URL(to, "http://x");
    expect(url.pathname).toBe("/calendar");
    expect(url.searchParams.get("day")).toBe("2026-11-01");
    expect(url.searchParams.has("view")).toBe(false);
    expect(proposal(readCalendarHandoff(url.search, url.hash))).toEqual(proposal(readEventLink(link)));
  });

  it("send a meal block to Calendar on its planned day with the hash intact", () => {
    const to = calendarAddress("meal-block", "", BLOCK);
    const url = new URL(to, "http://x");
    expect(url.pathname).toBe("/calendar");
    expect(url.searchParams.get("day")).toBe("2026-12-21");
    expect(url.hash).toBe(BLOCK);
    expect(proposal(readCalendarHandoff(url.search, url.hash))).toEqual(proposal(readMealBlock(BLOCK)));
  });

  it("keep an accepted event's review link and plain old addresses", () => {
    expect(calendarAddress("plan", "?view=month&event=e1&date=2026-12-21", "")).toBe("/calendar?day=2026-12-21&event=e1");
    expect(calendarAddress("plan", "?view=month", "")).toBe("/calendar");
    expect(withoutHandoff(`?day=2026-11-01&event=e1&${eventLink("meal").toString()}&handoff=meal-block`)).toBe("?day=2026-11-01&view=month");
  });
});

describe("owner review", () => {
  it("sends an untouched event link's own instants, and converts an edited time in the event's zone", () => {
    const p = proposal(readEventLink(eventLink("meal")));
    const edit = editOf(p);
    // 01:30 on 1 Nov is in New York's autumn fold, so the owner must pick which one.
    expect(editProblem(p, edit)).toBe("fold");
    expect(eventInputOf(p, edit)).toBeNull();
    expect(eventInputOf(p, { ...edit, time: "18:00", fold: null })).toMatchObject({ start_at: "2026-11-01T23:00:00.000Z", end_at: "2026-11-01T23:20:00.000Z", event_kind: "meal" });
    const calm = proposal(readEventLink(new URLSearchParams(eventLink("meal").toString().replace(/01%3A30/g, "18%3A30").replace(/01%3A50/g, "18%3A50"))));
    expect(eventInputOf(calm, editOf(calm))).toMatchObject({ start_at: "2026-11-01T18:30:00-04:00", end_at: "2026-11-01T18:50:00-04:00", notes: "Owner review required" });
  });

  it("needs a start for a meal block, and a confirmed move off the planned day", () => {
    const p = proposal(readMealBlock(BLOCK));
    expect(editProblem(p, editOf(p))).toBe("time");
    const timed = { ...editOf(p), time: "17:30" };
    expect(eventInputOf(p, timed)).toMatchObject({ subject: "Nooch", notes: "Nooch planned date 2026-12-21, plan revision 7", start_at: "2026-12-21T22:30:00.000Z", end_at: "2026-12-21T23:15:00.000Z" });
    expect(editProblem(p, { ...timed, date: "2026-12-22" })).toBe("move");
    expect(editProblem(p, { ...timed, date: "2026-12-22", moveConfirmed: true })).toBeNull();
    expect(editProblem(p, { ...timed, minutes: 721 })).toBe("length");
    expect(editProblem(p, { ...timed, title: " " })).toBe("title");
    expect(editProblem(p, { ...timed, timezone: "Local" })).toBe("zone");
  });

  it("recognises its own accepted event, notices a newer plan, and reopens at the stored time", () => {
    const p = proposal(readMealBlock(BLOCK));
    const stored = { title: "Cook tofu", start_at: "2026-12-21T22:30:00Z", end_at: "2026-12-21T23:15:00Z", timezone: "America/New_York", all_day: false, start_date: "",
      nutrition_origin: { ...p.nutritionOrigin!, plan_revision: "6" } };
    expect(sameSource(p, stored)).toBe(true);
    expect(newerPlan(p, stored)).toBe("7");
    expect(sameSource(p, { ...stored, nutrition_origin: { ...stored.nutrition_origin, recipe_revision: "5" } })).toBe(false);
    expect(editOfEvent(p, stored)).toMatchObject({ date: "2026-12-21", time: "17:30", minutes: 45, fold: null });
  });
});
