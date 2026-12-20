import { create } from "@bufbuild/protobuf";
import { DailyCoverageSchema } from "@vrooli/proto-types/nutrition-planner/v1/nutrition/nutrition_pb";
import { screen, waitFor } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { i18n, setLocale } from "../../i18n";
import { strings } from "../../consts/strings";
import { TodayTimeline } from "./TodayTimeline";

const logs = vi.hoisted(() => vi.fn());
const coverage = vi.hoisted(() => vi.fn());
const recipe = vi.hoisted(() => vi.fn());
vi.mock("../../api/nutrition", () => ({ listIntakes: logs, getRecipeCoverage: coverage }));
vi.mock("../../api/recipes", () => ({ getRecipeRevision: recipe }));

const date = "2026-12-18";
const props = {
  workspaceId: "w1", date, now: 450, coverageState: "ready" as const, meals: [], supplements: [],
  busy: false, openMeal: vi.fn(), toggle: vi.fn(),
};
const item = { date, slotName: "breakfast", recipeId: "oats", recipeRevision: 3, recipeName: "Pear oats", quantity: "2", locked: false, reason: "" };
const day = create(DailyCoverageSchema, { date, mealIntakes: [{
  slotName: "breakfast", recipeId: "oats", recipeRevision: 3n, quantity: "1", remainingQuantity: "0", eatenMinute: 485,
}] });

beforeEach(async () => {
  await setLocale("en");
  vi.clearAllMocks();
  logs.mockResolvedValue([]);
  coverage.mockResolvedValue({ nutrients: [{ nutrientId: "energy_kcal", complete: true, known: "431" }] });
  recipe.mockResolvedValue({ name: item.recipeName });
});

it("orders corrected intake and meals by actual local time and uses the eaten portion", async () => {
  const log = { date, id: "a", nutrientId: "energy_kcal", amount: "95", unit: "kcal", reason: "Apple", recordedAt: date + "T07:05:00" };
  logs.mockResolvedValue([log, { ...log, id: "b", correctionOf: log.id, amount: "108" }]);
  const { container } = renderWithProviders(<TodayTimeline {...props} day={day} meals={[{ item, label: "Breakfast", minute: 420, sortMinute: 420 }]} />);
  await screen.findByText(i18n.t(strings.today.board.factKcal, { value: "431" }));
  await screen.findByText(log.reason);
  expect(coverage).toHaveBeenCalledWith({ workspaceId: "w1", recipeId: "oats", recipeRevision: 3n, quantity: "1" });
  expect([...container.querySelectorAll(".li time")].map(node => node.getAttribute("datetime"))).toEqual(["07:05", "08:05"]);
  expect(container).toHaveTextContent("108 kcal");
  expect(container).not.toHaveTextContent("95 kcal");
  expect([...container.querySelectorAll("time")].map(node => node.getAttribute("datetime"))).toEqual(["07:05", "07:30", "08:05"]);
});

it("keeps intake visible without a plan and does not report an incomplete calorie total", async () => {
  coverage.mockResolvedValue({ nutrients: [{ nutrientId: "energy_kcal", known: "17", complete: false }] });
  const { container } = renderWithProviders(<TodayTimeline {...props} day={day} />);
  await screen.findByText(item.recipeName);
  await waitFor(() => expect(coverage).toHaveBeenCalled());
  expect(container).not.toHaveTextContent("17 kcal");
  expect(container).not.toHaveTextContent(i18n.t(strings.weekNutritionDay.noIntake));
});

it("only reports an empty day after both reads succeed", async () => {
  renderWithProviders(<TodayTimeline {...props} day={create(DailyCoverageSchema, { date })} />);
  expect(await screen.findByText(i18n.t(strings.weekNutritionDay.noIntake))).toBeVisible();
});
