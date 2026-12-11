import { describe, expect, it } from "vitest";
import { create } from "@bufbuild/protobuf";
import { ProfileSchema } from "@vrooli/proto-types/nutrition-planner/v1/profile/profile_pb";

import { activeAnswers, readSetup } from "./setupDraft";

describe("setupDraft equipment IDs", () => {
  it("starts first-run setup with vegan restrictions active", () => {
    expect(activeAnswers().preset).toBe("vegan");
    expect(readSetup().answers.preset).toBe("vegan");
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
