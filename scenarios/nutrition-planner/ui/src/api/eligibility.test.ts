import { beforeEach, describe, expect, it, vi } from "vitest";
import { create } from "@bufbuild/protobuf";
import { ProfileSchema } from "@vrooli/proto-types/nutrition-planner/v1/profile/profile_pb";
import { RecipeSchema } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";

const evaluate = vi.hoisted(() => vi.fn());

vi.mock("@connectrpc/connect", () => ({
  createClient: () => ({ evaluate }),
}));
vi.mock("./client", () => ({ transport: {} }));

import { evaluateFoodRules } from "./eligibility";

describe("eligibility API", () => {
  beforeEach(() => vi.clearAllMocks());

  it("sends recipe and profile evidence with deduplicated active and excluded groups", async () => {
    const recipe = create(RecipeSchema, {
      revision: 7n,
      groups: ["legume", "soy"],
      allergenEvidence: { soy: "ingredient" },
    });
    const rules = create(ProfileSchema, {
      activeRules: ["meat", "soy"],
      excludedGroups: ["soy", "nightshade"],
      allergies: ["peanut"],
    });
    const reasons = [
      { code: "excluded_group", reference: "recipe.groups", message: "Excluded" },
      { code: "allergen_evidence_unknown", reference: "allergenEvidence", message: "Unknown" },
      { code: "allergen_present", reference: "ingredients", message: "Present" },
      { code: "method_viable", reference: "methods", message: "Supported" },
      { code: "other", reference: "recipe", message: "Unrelated" },
    ];
    evaluate.mockResolvedValue({ reasons });

    await expect(evaluateFoodRules("workspace-1", rules, recipe, 11n)).resolves.toEqual(reasons.slice(0, 3));
    expect(evaluate).toHaveBeenCalledWith({
      workspaceId: "workspace-1",
      profileRevision: 11n,
      recipeRevision: 7n,
      allergies: ["peanut"],
      excludedGroups: ["meat", "soy", "nightshade"],
      recipeGroups: ["legume", "soy"],
      allergenEvidence: { soy: "ingredient" },
    });
  });

  it("returns an empty list when evaluation has no supported food rule reasons", async () => {
    evaluate.mockResolvedValue({ reasons: [
      { code: "method_requirement_unavailable", message: "Missing oven" },
      { code: "method_viable", message: "Oven available" },
    ] });

    await expect(evaluateFoodRules("workspace-2", create(ProfileSchema, {
      activeRules: [], allergies: [], excludedGroups: [],
    }), create(RecipeSchema, {
      revision: 1n, groups: [], allergenEvidence: {},
    }), 2n)).resolves.toEqual([]);
  });
});
