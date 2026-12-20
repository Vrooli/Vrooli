import { describe, expect, it } from "vitest";
import { create } from "@bufbuild/protobuf";
import { ProfileSchema } from "@vrooli/proto-types/nutrition-planner/v1/profile/profile_pb";

import { activeAnswers, readSetup } from "./setupDraft";

describe("setupDraft equipment IDs", () => {
  it("starts first-run setup with vegan restrictions active", () => {
    expect(activeAnswers().preset).toBe("vegan");
    expect(readSetup().answers.preset).toBe("vegan");
  });

  it("preserves saved nutrition details when an older draft only changes meal slots", () => {
    const saved = {
      personalNutritionProfile: { ageYears: 45, sex: "female", heightCm: 163, weightKg: 66, activityLevel: "low_active" },
      setupDraft: { step: 3, mealSlots: ["dinner"] },
    };
    const profile = create(ProfileSchema, { draftJson: JSON.stringify(saved) });
    expect(readSetup(profile).answers).toMatchObject({
      mealSlots: ["dinner"], ageYears: "45", energySex: "female", heightCm: "163", weightKg: "66", activityLevel: "low_active",
    });
  });

  it("normalizes saved aliases before setup displays or reapplies equipment", () => {
    const profile = create(ProfileSchema, {
      appliances: ["stove"],
      cookware: ["stock_pot", "sheet_pan", "saucepan"],
    });

    expect(activeAnswers(profile).cookware).toEqual(["stockpot", "baking_sheet", "saucepan"]);
    expect(readSetup(profile).answers.cookware).toEqual(["stockpot", "baking_sheet", "saucepan"]);
  });

  it("normalizes aliases inside a saved setup draft", () => {
    const profile = create(ProfileSchema, {
      draftJson: JSON.stringify({ setupDraft: { cookware: ["stock_pot", "sheet_pan"] } }),
    });

    expect(readSetup(profile).answers.cookware).toEqual(["stockpot", "baking_sheet"]);
  });
});
