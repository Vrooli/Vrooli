import { create } from "@bufbuild/protobuf";
import { RecipeSchema } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { expect, it } from "vitest";
import { recipeTimes } from "./mealWeek";

it("groups unscheduled recipes by their saved slots, including starter meals", () => {
  const recipe = create(RecipeSchema, { groups: ["plant"], mealSlots: ["Lunch", "dinner"] });
  expect([...recipeTimes(recipe)]).toEqual(["lunch", "dinner"]);
});

it("leads with the actual plan while retaining other suitable slots", () => {
  const recipe = create(RecipeSchema, { mealSlots: ["lunch", "dinner"] });
  expect([...recipeTimes(recipe, { times: new Set(["dinner"]), count: 1, dates: new Set() })]).toEqual(["dinner", "lunch"]);
});
