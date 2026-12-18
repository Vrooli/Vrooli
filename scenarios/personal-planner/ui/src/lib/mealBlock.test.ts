import { describe, expect, it } from "vitest";
import { matchingInstants, readMealBlock } from "./mealBlock";

describe("meal block civil time", () => {
  it("returns both distinct fold instants and rejects skipped wall time", () => {
    expect(matchingInstants("2026-11-01", "01:30", "America/New_York").map((value) => value.toISOString()))
      .toEqual(["2026-11-01T05:30:00.000Z", "2026-11-01T06:30:00.000Z"]);
    expect(matchingInstants("2026-03-08", "02:30", "America/New_York")).toEqual([]);
    expect(matchingInstants("2026-11-01", "00:00", "Asia/Kathmandu")[0]?.toISOString())
      .toBe("2026-10-31T18:15:00.000Z");
  });
  it("rejects invalid dates and keeps a saved slot identity across changes to its label and revision", () => {
    const base = "#workspace=demo&date=2026-11-01&slot=dinner&kind=cook";
    const pin = "&recipe=soup&recipeRevision=2&method=stove&timezone=Asia%2FKathmandu";
    const first = readMealBlock(base + "&title=Cook+soup&revision=3" + pin);
    const updated = readMealBlock(base + "&title=Cook+tofu&revision=5");
    expect(first?.key).toBe(updated?.key);
    expect(first?.title).not.toBe(updated?.title);
    expect(first?.origin).toMatchObject({ recipe_id: "soup", recipe_revision: "2", plan_revision: "3", timezone: "Asia/Kathmandu" });
    expect(updated?.origin).toBeUndefined();
    expect(readMealBlock(base + "&recipe=soup&revision=3")).toBeUndefined();
    expect(readMealBlock(base.replace("11-01", "02-30") + "&revision=3")).toBeUndefined();
  });
});
