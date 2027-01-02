import { create } from "@bufbuild/protobuf";
import { CatalogRevisionSchema, NutrientValueSchema } from "@vrooli/proto-types/nutrition-planner/v1/catalog/catalog_pb";
import { SavedPlanAssessmentSchema } from "@vrooli/proto-types/nutrition-planner/v1/shared/plan_eligibility_pb";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Route, Routes, useLocation } from "react-router-dom";
import { renderWithProviders } from "../../test-utils";
import { requireValue } from "../../test-utils/assertions";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { localDateString } from "../../lib/dates";
const generatePlan = vi.hoisted(() => vi.fn());
const getPlan = vi.hoisted(() => vi.fn());
const applyPlan = vi.hoisted(() => vi.fn());
const getCoverage = vi.hoisted(() => vi.fn());
const getRecipeCoverage = vi.hoisted(() => vi.fn());
const getMealTiming = vi.hoisted(() => vi.fn());
const listFastSchedules = vi.hoisted(() => vi.fn());
const setMealIntake = vi.hoisted(() => vi.fn());
const recordMealPreference = vi.hoisted(() => vi.fn());
const previewSwap = vi.hoisted(() => vi.fn());
const exploreRecipes = vi.hoisted(() => vi.fn().mockResolvedValue({ candidates: [], blockingReasons: [] }));
const listCatalogRevisions = vi.hoisted(() => vi.fn().mockResolvedValue([]));
const getRecipe = vi.hoisted(() => vi.fn());
const getRecipeRevision = vi.hoisted(() => vi.fn());
const startCookingSession = vi.hoisted(() => vi.fn());
const listCookingSessions = vi.hoisted(() => vi.fn());
const listSupplementSchedules = vi.hoisted(() => vi.fn().mockResolvedValue([]));
const getPreparedCoverage = vi.hoisted(() => vi.fn());
const getProfile = vi.hoisted(() => vi.fn());

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function generatedPlanSlots(index: number): { slotName: string }[] {
  const call = generatePlan.mock.calls[index];
  const request: unknown = call?.[0];
  if (!isRecord(request) || !Array.isArray(request.mealSlots)
      || !request.mealSlots.every((slot) => isRecord(slot) && typeof slot.slotName === "string")) {
    throw new Error("Plan generation request did not contain meal slots.");
  }
  return request.mealSlots;
}

vi.mock("../../api/planning", () => ({
  generatePlan, getPlan, applyPlan, getPreparedCoverage,
  previewSwap: async (...args: Parameters<typeof import("../../api/planning").previewSwap>) => {
    const result: unknown = await previewSwap(...args);
    if (!isRecord(result) || typeof result.revision !== "bigint" || !isRecord(result.preview)) {
      throw new Error("Swap preview mock did not provide a review envelope.");
    }
    return {
      ...result,
      affectedDates: Array.isArray(result.affectedDates) ? result.affectedDates : [],
      preview: {
        ...result.preview,
        relatedOccurrences: Array.isArray(result.preview.relatedOccurrences) ? result.preview.relatedOccurrences : [],
        preparedBatchImpacts: Array.isArray(result.preview.preparedBatchImpacts) ? result.preview.preparedBatchImpacts : [],
        shoppingChanges: Array.isArray(result.preview.shoppingChanges) ? result.preview.shoppingChanges : [],
      },
    };
  },
  exploreRecipes: async (...args: Parameters<typeof import("../../api/planning").exploreRecipes>) => {
    const result: unknown = await exploreRecipes(...args);
    if (!isRecord(result) || !Array.isArray(result.candidates)) throw new Error("Recipe exploration mock did not return candidates.");
    return { ...result, blockingReasons: Array.isArray(result.blockingReasons) ? result.blockingReasons : [] };
  },
}));
vi.mock("../../api/nutrition", () => ({ getCoverage, getRecipeCoverage, setMealIntake, listIntakes: () => Promise.resolve([]) }));
vi.mock("../../api/timing", () => ({ getMealTiming }));
vi.mock("../../api/fasting", () => ({ listFastSchedules }));
vi.mock("../../api/preferences", async (load) => ({ ...await load<typeof import("../../api/preferences")>(), recordMealPreference }));
vi.mock("../../api/recipes", () => ({ getRecipe, getRecipeRevision, listRecipes: () => Promise.resolve([]) }));
vi.mock("../../api/catalog", () => ({ listCatalogRevisions }));
vi.mock("../../api/cooking", () => ({ startCookingSession, listCookingSessions }));
vi.mock("../../api/supplement", () => ({ listSupplementSchedules, scheduleAppliesOnLocalDate: (schedule: { confirmed: boolean; paused: boolean; startDate: string; endDate: string; weekdays: number[] }, date: string) => schedule.confirmed && !schedule.paused && date >= schedule.startDate && (!schedule.endDate || date <= schedule.endDate) && schedule.weekdays.includes(new Date(`${date}T00:00:00Z`).getUTCDay()) }));
vi.mock("../../api/workspace", () => ({ ensureWorkspace: () => Promise.resolve({ id: "w1" }) }));
vi.mock("../../api/profile", () => ({ getProfile }));
beforeEach(async () => {
  await setLocale("en");
  vi.resetAllMocks();
  getPreparedCoverage.mockResolvedValue({ revision: 0n, groups: [] });
  getProfile.mockResolvedValue({ revision: 1n, preset: "balanced", excludedGroups: [], allergies: [], appliances: [], cookware: [], tools: [], costWeight: 1, effortWeight: 1, varietyWeight: 1 });
  getCoverage.mockResolvedValue([{ preparedIntakes: [], mealIntakes: [] }]);
  getRecipeCoverage.mockResolvedValue({ nutrients: [] });
  getMealTiming.mockResolvedValue({ windows: [], timezone: "UTC" });
  listFastSchedules.mockResolvedValue({ schedules: [] });
  generatePlan.mockResolvedValue({ occurrences: [], unresolved: [], currentRevision: 0n });
  listCatalogRevisions.mockResolvedValue([]);
  listSupplementSchedules.mockResolvedValue([]);
  listCookingSessions.mockResolvedValue([]);
  getRecipeRevision.mockResolvedValue({ name: "", ingredients: [] });
  exploreRecipes.mockResolvedValue({ candidates: [], blockingReasons: [] });
  getPlan.mockImplementation(async (input) => ({ draft: await generatePlan(input), hasPlan: true }));
});
import { TodayPage } from "./TodayPage";
import { WeekPage } from "../week/WeekPage";

function renderPlanWeek() {
  return renderWithProviders(<Routes>
    <Route path="/today" element={<TodayPage />} />
    <Route path="/week" element={<WeekPage />} />
  </Routes>, { routerEntries: ["/today"] });
}

function CurrentPath() { return <output data-testid="current-path">{useLocation().pathname}{useLocation().search}</output>; }
const renderToday = (path = "/today") => renderWithProviders(<><TodayPage /><CurrentPath /></>, { routerEntries: [path] });

it("defers meal, fasting and supplement reads when the first visit opens setup", async () => {
  getPlan.mockResolvedValue({ draft: { occurrences: [], unresolved: [] }, hasPlan: false });
  getProfile.mockResolvedValue(undefined);
  renderWithProviders(<Routes>
    <Route path="/today" element={<TodayPage />} />
    <Route path="/setup" element={<CurrentPath />} />
  </Routes>, { routerEntries: ["/today"] });
  expect(await screen.findByTestId("current-path")).toHaveTextContent("/setup");
  expect(getPlan).toHaveBeenCalledTimes(1);
  expect(getMealTiming).not.toHaveBeenCalled();
  expect(listFastSchedules).not.toHaveBeenCalled();
  expect(listSupplementSchedules).not.toHaveBeenCalled();
});
async function startDayReview() {
  await userEvent.click(await screen.findByText(i18n.t(strings.today.wholeDay)));
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.replanDay) }));
}

it.each([
  { label: "matching saved plan", coverageRevision: 4n, showAllocations: true },
  { label: "older reservation revision", coverageRevision: 3n, showAllocations: false },
])("uses the planned household allocation for the $label", async ({ coverageRevision, showAllocations }) => {
  const monday = localDateString(new Date(2026, 11, 7, 18));
  const tuesday = localDateString(new Date(2026, 11, 8, 12));
  const meal = { date: monday, slotName: "dinner", recipeId: "tofu", recipeRevision: 1, recipeName: "Sesame tofu bowl",
    quantity: "1", householdQuantity: "2" };
  const draft = {
    currentRevision: 4n, occurrences: [meal], unresolved: [], prep: { days: [{ date: monday, meals: [{
      slotName: "dinner", recipeId: "tofu", revision: 1, householdPortions: "2", batchYield: "4", servingUnit: "serving",
      laterUses: [{ date: tuesday, slotName: "lunch" }],
    }] }] },
  };
  getPlan.mockResolvedValue({ draft, hasPlan: true });
  getPreparedCoverage.mockResolvedValue({
    revision: coverageRevision,
    groups: [{ source: { date: monday, slotName: "dinner" }, recipeId: "tofu", recipeRevision: 1,
      batchIds: [], planned: "4", actual: "unknown", reservations: [
        { meal: { date: monday, slotName: "dinner" }, planned: "2" },
        { meal: { date: tuesday, slotName: "lunch" }, planned: "2" },
      ] }],
  });
  renderToday();
  const hero = await screen.findByRole("article", { name: i18n.t(strings.today.day.nextMeal) });
  await waitFor(() => expect(getPreparedCoverage).toHaveBeenCalledWith({ workspaceId: "w1", fromDate: monday, toDate: monday }, { fresh: true }));
  if (showAllocations) {
    await waitFor(() => expect(hero).toHaveTextContent("Cook 4 servings · 2 for dinner · 2 for Tuesday lunch"));
    expect(hero).not.toHaveTextContent("1 for dinner");
  } else {
    expect(hero).toHaveTextContent("Cook 4 servings for this meal and one later meal");
    expect(hero).not.toHaveTextContent("Tuesday lunch");
  }
});

const savedMealReason = "Fits the previous saved food rules.";

it("opens the recorded nutrition deep link from a prepared intake correction", async () => {
  renderToday("/today?scope=recorded#today-nutrition");
  const recorded = await screen.findByRole("button", { name: i18n.t(strings.nutritionPage.recorded) });
  expect(recorded).toHaveAttribute("aria-pressed", "true");
  expect(recorded.closest("details")).toHaveAttribute("open");
});

function savedMealAssessmentFixture(date = localDateString()) {
  const meal = {
    date, slotName: "dinner", recipeId: "tofu", recipeRevision: 2, recipeName: "Pinned tofu",
    locked: true, reason: savedMealReason, quantity: "1",
  };
  const draft = { occurrences: [meal], unresolved: [], currentRevision: 4n };
  const finding = {
    date, slotName: meal.slotName, recipeId: meal.recipeId, recipeRevision: 2n,
    status: "ineligible", reasons: [{ code: "allergen_present", rule: "soy" }],
  };
  return { meal, draft, finding };
}

it.each([
  { status: "ineligible", heading: strings.setupPlanImpact.conflict, code: "allergen_present", reason: strings.setupPlanImpact.allergenPresent },
  { status: "needs_information", heading: strings.setupPlanImpact.needsReview, code: "allergen_evidence_unknown", reason: strings.setupPlanImpact.allergenUnknown },
])("sends an assessed $status meal to Week while keeping the saved pin visible", async ({ status, heading, code, reason }) => {
  const date = localDateString();
  const { draft, finding } = savedMealAssessmentFixture(date);
  getPlan.mockResolvedValue({
    draft, hasPlan: true,
    savedMealEligibility: create(SavedPlanAssessmentSchema, {
      planRevision: draft.currentRevision, findings: [{ ...finding, status, reasons: [{ code, rule: "soy" }] }],
    }),
  });
  renderToday();
  const hero = await screen.findByRole("article", { name: i18n.t(strings.today.day.nextMeal) });
  expect(within(hero).getByRole("heading", { name: "Pinned tofu" })).toBeVisible();
  expect(within(hero).getByRole("img", { name: i18n.t(strings.recipe.noPhoto) })).toBeInTheDocument();
  expect(within(hero).getByRole("status")).toHaveTextContent(i18n.t(heading));
  expect(within(hero).getByRole("status")).toHaveTextContent(i18n.t(reason, { rule: i18n.t(strings.kitchenFood.soy) }));
  expect(within(hero).queryByText(savedMealReason)).not.toBeInTheDocument();
  expect(within(hero).queryByRole("button", { name: i18n.t(strings.recipe.startCook) })).not.toBeInTheDocument();
  expect(within(hero).queryByRole("button", { name: i18n.t(strings.today.swap.button) })).not.toBeInTheDocument();
  const review = within(hero).getByRole("link", { name: i18n.t(strings.setupPlanImpact.reviewWeek) });
  await userEvent.click(review);
  expect(screen.getByTestId("current-path")).toHaveTextContent(`/week?workspace=w1&start=${date}&date=${date}&range=day`);
  expect(applyPlan).not.toHaveBeenCalled();
  expect(startCookingSession).not.toHaveBeenCalled();
});

it.each([
  { label: "another slot", finding: { slotName: "lunch" } },
  { label: "another recipe revision", finding: { recipeRevision: 1n } },
  { label: "an unrelated plan revision", assessment: { planRevision: 3n } },
  { label: "an unavailable assessment", assessment: { unavailable: true } },
  { label: "a historical slot", date: "2024-01-01" },
  { label: "a recorded slot", recorded: true },
])("leaves the existing meal path intact for $label", async ({ date, finding: changedFinding, assessment, recorded }) => {
  const { meal, draft, finding } = savedMealAssessmentFixture(date);
  if (recorded) {
    getCoverage.mockResolvedValue([{ preparedIntakes: [], mealIntakes: [{
      slotName: meal.slotName, recipeId: meal.recipeId, recipeRevision: 2n, quantity: "0.5", remainingQuantity: "0.5",
    }] }]);
  }
  getPlan.mockResolvedValue({
    draft, hasPlan: true,
    savedMealEligibility: create(SavedPlanAssessmentSchema, {
      planRevision: draft.currentRevision, ...assessment, findings: [{ ...finding, ...changedFinding }],
    }),
  });
  renderToday();
  if (recorded) {
    expect(await screen.findByRole("button", { name: i18n.t(strings.today.intake.undoEaten) })).toBeVisible();
  }
  const start = await screen.findByRole("button", { name: i18n.t(strings.recipe.startCook) });
  expect(screen.getByText(savedMealReason)).toBeVisible();
  expect(screen.queryByRole("link", { name: i18n.t(strings.setupPlanImpact.reviewWeek) })).not.toBeInTheDocument();
  await userEvent.click(start);
  expect(screen.getByTestId("current-path")).toHaveTextContent("/recipes/tofu/revisions/2");
});

it("refreshes the warning after saving a new revision that retains the affected pin", async () => {
  const date = localDateString();
  const { draft, finding } = savedMealAssessmentFixture(date);
  getPlan.mockResolvedValue({
    draft, hasPlan: true, savedMealEligibility: create(SavedPlanAssessmentSchema, {
      planRevision: draft.currentRevision, findings: [finding],
    }),
  });
  generatePlan.mockResolvedValue(draft);
  applyPlan.mockResolvedValue({ revision: 5n });
  renderToday();
  const review = i18n.t(strings.setupPlanImpact.reviewWeek);
  expect(await screen.findByRole("link", { name: review })).toBeVisible();
  await startDayReview();
  getPlan.mockResolvedValueOnce({
    draft: { ...draft, currentRevision: 5n }, hasPlan: true,
    savedMealEligibility: create(SavedPlanAssessmentSchema, { planRevision: 5n, findings: [finding] }),
  });
  await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.today.day.save) }));
  expect(await screen.findByText(i18n.t(strings.today.day.saved))).toBeVisible();
  expect(screen.getByRole("link", { name: review })).toBeVisible();
  expect(screen.queryByRole("button", { name: i18n.t(strings.recipe.startCook) })).not.toBeInTheDocument();
  expect(getPlan).toHaveBeenCalledWith({ workspaceId: "w1", fromDate: date, toDate: date }, { fresh: true });
  expect(applyPlan).toHaveBeenCalledWith(expect.objectContaining({ draft }));
});

describe("TodayPage", () => { beforeEach(() => { vi.clearAllMocks(); listCatalogRevisions.mockResolvedValue([]); listSupplementSchedules.mockResolvedValue([]); getPlan.mockImplementation(async (input) => ({ draft: await generatePlan(input), hasPlan: true })); }); it("shows a persisted empty state without generating during mount", async () => { getPlan.mockResolvedValue({ draft: { occurrences: [], unresolved: [], currentRevision: 0n }, hasPlan: false }); renderToday(); await waitFor(() => expect(screen.getByRole("button", { name: i18n.t(strings.today.day.planWeek) })).toBeInTheDocument()); expect(getPlan).toHaveBeenCalled(); expect(generatePlan).not.toHaveBeenCalled(); expect(screen.queryByText(/^\$0\.00$/)).not.toBeInTheDocument(); });
it("plans the next seven local dates with the profile slots and opens Week for review", async () => {
  const start = new Date();
  const dates = Array.from({ length: 7 }, (_, offset) => localDateString(new Date(start.getFullYear(), start.getMonth(), start.getDate() + offset)));
  getProfile.mockResolvedValue({ draftJson: JSON.stringify({ mealSlots: ["breakfast", "lunch"] }) });
  getPlan.mockResolvedValue({ draft: { occurrences: [], unresolved: [], currentRevision: 0n }, hasPlan: false });
  generatePlan.mockResolvedValue({ occurrences: dates.map(date => ({ date, slotName: "lunch", recipeId: "r1", recipeName: "Soup" })), unresolved: [], currentRevision: 0n });
  renderPlanWeek();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.day.planWeek) }));
  expect(await screen.findByRole("region", { name: i18n.t(strings.week.reviewRegion) })).toBeVisible();
  expect(generatePlan).toHaveBeenCalledTimes(1);
  expect(generatePlan).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", dates }));
  expect(generatedPlanSlots(0).map(slot => slot.slotName)).toEqual(dates.flatMap(() => ["breakfast", "lunch"]));
  expect(applyPlan).not.toHaveBeenCalled();
});

it("fills around saved meals without locking or replacing them when the week is saved", async () => {
  const today = localDateString();
  getCoverage.mockResolvedValue([{ date: today, preparedIntakes: [], mealIntakes: [] }]);
  const next = new Date();
  next.setDate(next.getDate() + 1);
  const future = { date: localDateString(next), slotName: "dinner", recipeId: "kept", recipeName: "Saved meal", quantity: "2", locked: false, recipeRevision: 3 };
  const added = { date: today, slotName: "dinner", recipeId: "new", recipeName: "New meal", locked: false };
  getPlan.mockImplementation(({ fromDate, toDate }) => Promise.resolve({
    draft: { occurrences: fromDate === toDate ? [] : [future], unresolved: [], currentRevision: 7n }, hasPlan: fromDate !== toDate,
  }));
  generatePlan.mockResolvedValue({ occurrences: [added, { ...future, locked: true }], unresolved: [], currentRevision: 7n });
  applyPlan.mockResolvedValue({ revision: 8n });
  renderPlanWeek();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.day.planWeek) }));
  await screen.findByRole("region", { name: i18n.t(strings.week.reviewRegion) });
  expect(generatedPlanSlots(0)).toContainEqual(expect.objectContaining({ date: future.date, slotName: "dinner", quantity: "2", lockedRecipeId: "kept" }));
  expect(applyPlan).not.toHaveBeenCalled();
  await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.week.save) }));
  expect(applyPlan).toHaveBeenCalledWith(expect.objectContaining({
    expectedRevision: 7n, draft: expect.objectContaining({ occurrences: [future, added] }),
  }));
});
it("keeps a persisted open slot user-controlled", async () => { generatePlan.mockResolvedValue({ occurrences: [{ date: "2026-09-21", slotName: "snack", recipeName: "", locked: false, reason: "Open slot remains user-controlled" }], unresolved: [] }); renderToday(); await waitFor(() => expect(screen.getByRole("heading", { name: i18n.t(strings.today.day.openSlot) })).toBeInTheDocument()); expect(screen.getByText(/user-controlled/)).toBeInTheDocument(); }); it("shows persisted meals without fabricated metrics", async () => { generatePlan.mockResolvedValue({ occurrences: [{ date: "2026-09-21", recipeName: "Bowl", locked: false, reason: "Known fit" }], unresolved: [] }); renderToday(); await waitFor(() => expect(screen.getByRole("heading", { name: "Bowl" })).toBeInTheDocument()); expect(screen.queryByText(/^0 g$/)).not.toBeInTheDocument(); }); });
it("keeps both Today rows and week ahead of the detailed daily review", async () => {
  const date = new Date().toISOString().slice(0, 10);
  getPlan.mockResolvedValue({ draft: { occurrences: [{ date, slotName: "dinner", recipeId: "dinner", recipeName: "Dinner", locked: false, reason: "Saved" }], unresolved: [], currentRevision: 2n }, hasPlan: true });
  const { container } = renderToday();
  await screen.findByRole("heading", { name: "Dinner" });
  const sections = [...container.querySelectorAll(".today-hero, .today-overview, .today-week-section, .daylist")];
  expect(sections.map(section => section.matches(".daylist") ? "timeline" : section.classList[0])).toEqual(["today-hero", "timeline", "today-week-section", "today-overview"]);
});
it("places the truthful empty-plan action before week context", async () => {
  getPlan.mockResolvedValue({ draft: { occurrences: [], unresolved: [], currentRevision: 0n }, hasPlan: false });
  const { container } = renderToday();
  await screen.findByRole("button", { name: i18n.t(strings.today.day.planWeek) });
  const empty = container.querySelector(".today-empty-state");
  const week = container.querySelector(".today-week-section");
  expect(empty).toBeInTheDocument();
  expect(container.querySelector(".t-grid > .today-fuel")).toBeInTheDocument();
  expect(container.querySelector(".t-grid.two .daylist")).toBeInTheDocument();
  const strip = await screen.findByRole("list", { name: i18n.t(strings.today.week.heading) });
  expect(strip.querySelectorAll(".ws-none")).toHaveLength(7);
  expect(strip.querySelector(".ws-k")).toBeNull();
  expect(week).toBeInTheDocument();
  expect(requireValue(empty, "today empty state").compareDocumentPosition(requireValue(week, "today week section")) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
});
it("uses the persisted week snapshot for the seven-day strip and links each occurrence to its date", async () => {
  const today = new Date();
  const dateOf = (value: Date) => `${value.getFullYear()}-${String(value.getMonth() + 1).padStart(2, "0")}-${String(value.getDate()).padStart(2, "0")}`;
  const todayDate = dateOf(today);
  const tomorrow = new Date(today); tomorrow.setDate(tomorrow.getDate() + 1);
  const tomorrowDate = dateOf(tomorrow);
  const weekEnd = new Date(today); weekEnd.setDate(weekEnd.getDate() + 6);
  const weekEndDate = dateOf(weekEnd);
  getPlan.mockImplementation(({ fromDate }: { fromDate: string } = { fromDate: todayDate }) => Promise.resolve({
    draft: { occurrences: [
      { date: todayDate, slotName: "dinner", recipeId: "dinner", recipeName: "Today's bowl", locked: false, reason: "Saved today" },
      { date: tomorrowDate, slotName: "lunch", recipeId: "lunch", recipeName: "Tomorrow's soup", locked: false, reason: "Saved ahead" },
    ].filter((item) => item.date >= fromDate), unresolved: [], currentRevision: 4n },
    hasPlan: true,
  }));
  getCoverage.mockImplementation(({ fromDate, toDate }) => Promise.resolve(fromDate === toDate ? [{ preparedIntakes: [], mealIntakes: [] }] : [{
    date: tomorrowDate, preparedIntakes: [], mealIntakes: [],
    expected: { contributions: [], nutrients: [{ sources: [], nutrientId: "energy_kcal", known: "1840", complete: true, targets: [{ lower: "1900", upper: "2200" }] }] },
  }]));
  renderToday();
  const strip = await screen.findByRole("list", { name: i18n.t(strings.today.week.heading) });
  const tomorrowMeal = screen.getByRole("link", { name: /Tomorrow's soup/ });
  await waitFor(() => expect(tomorrowMeal).toHaveAccessibleDescription("1,840 kcal"));
  expect(strip.querySelectorAll(".ws-k .meter")).toHaveLength(1);
  expect(strip.querySelectorAll(".ws-none")).toHaveLength(5);
  expect(strip).toContainElement(tomorrowMeal);
  expect(tomorrowMeal).toHaveAttribute("href", `/week?range=day&date=${tomorrowDate}`);
  expect(getPlan).toHaveBeenCalledWith(expect.objectContaining({ fromDate: todayDate, toDate: todayDate }));
  expect(getPlan).toHaveBeenCalledWith(expect.objectContaining({ fromDate: todayDate, toDate: weekEndDate }));
});
it("keeps Today available when week and supplement reads fail", async () => {
  getPlan.mockImplementationOnce(async (input) => ({ draft: await generatePlan(input), hasPlan: true })).mockRejectedValueOnce(new Error("week snapshot unavailable"));
  listSupplementSchedules.mockRejectedValue(new Error("schedule service unavailable"));
  renderToday();
  expect(await screen.findByRole("heading", { level: 1 })).toBeInTheDocument();
  expect(await screen.findByText(i18n.t(strings.today.week.unavailable))).toBeInTheDocument();
  expect(screen.getByText(i18n.t(strings.today.supplements.unavailable))).toBeInTheDocument();
});

it("[REQ:TODAY-001] renders the persisted day while the week is pending and retries only the failed week", async () => {
  const date = localDateString();
  const mealName = "Saved sesame bowl";
  const day = { draft: { occurrences: [{ date, slotName: "dinner", recipeId: "sesame", recipeRevision: 1, recipeName: mealName }], unresolved: [], currentRevision: 3n }, hasPlan: true };
  let rejectWeek!: (reason: Error) => void;
  const weekRead = new Promise<never>((_resolve, reject) => { rejectWeek = reject; });
  getPlan.mockImplementation(({ fromDate, toDate }, options) =>
    fromDate === toDate || options?.fresh ? Promise.resolve(day) : weekRead);
  renderToday();
  expect(await screen.findByRole("heading", { name: mealName })).toBeVisible();
  expect(screen.getByText(i18n.t(strings.today.week.loading))).toBeInTheDocument();
  const stripName = i18n.t(strings.today.week.heading);
  expect(screen.queryByRole("list", { name: stripName })).not.toBeInTheDocument();
  act(() => { rejectWeek(new Error("week unavailable")); });
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.week.retry) }));
  expect(await screen.findByRole("list", { name: stripName })).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: stripName })).toHaveFocus();
  expect(getPlan.mock.calls.filter(([range]) => range.fromDate === range.toDate)).toHaveLength(1);
  expect(generatePlan).not.toHaveBeenCalled();
});

it("[REQ:TODAY-001] never substitutes an empty or sample day when the primary read fails", async () => {
  const date = localDateString();
  const empty = { draft: { occurrences: [], unresolved: [], currentRevision: 0n }, hasPlan: false };
  getPlan.mockImplementation(({ fromDate, toDate }, options) =>
    fromDate === toDate && !options?.fresh ? Promise.reject(new Error("saved day unavailable")) : Promise.resolve(empty));
  renderToday();
  expect(await screen.findByRole("alert")).toHaveTextContent("saved day unavailable");
  const emptyAction = i18n.t(strings.today.day.planWeek);
  expect(screen.queryByRole("button", { name: emptyAction })).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.errorBoundary.retry) }));
  expect(await screen.findByRole("button", { name: emptyAction })).toBeVisible();
  expect(getPlan).toHaveBeenCalledWith({ workspaceId: "w1", fromDate: date, toDate: date }, { fresh: true });
  expect(generatePlan).not.toHaveBeenCalled();
});

it("takes keyboard focus to the recovered meal when a day retry succeeds", async () => {
  const date = localDateString();
  const mealName = "Recovered lentil bowl";
  const saved = {
    draft: { occurrences: [{ date, slotName: "dinner", recipeId: "lentils", recipeRevision: 1, recipeName: mealName }], unresolved: [], currentRevision: 2n },
    hasPlan: true,
  };
  getPlan.mockImplementation(({ fromDate, toDate }, options) =>
    fromDate === toDate && !options?.fresh ? Promise.reject(new Error("saved day unavailable")) : Promise.resolve(saved));
  renderToday();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.errorBoundary.retry) }));
  const meal = await screen.findByRole("heading", { name: mealName });
  await waitFor(() => expect(meal).toHaveFocus());
});

it("keeps the saved week strip current when a pre-save read finishes late", async () => {
  const date = localDateString();
  const priorMeal = "Original sesame bowl";
  const revisedMeal = "Saved tofu bowl";
  const oldDay = { draft: { occurrences: [{ date, slotName: "dinner", recipeId: "sesame", recipeRevision: 1, recipeName: priorMeal }], unresolved: [], currentRevision: 3n }, hasPlan: true };
  const newDraft = { ...oldDay.draft, occurrences: [{ ...oldDay.draft.occurrences[0], recipeId: "tofu", recipeName: revisedMeal }] };
  const newWeek = { draft: { ...newDraft, currentRevision: 4n }, hasPlan: true };
  let finishOldWeek!: (snapshot: typeof oldDay) => void;
  const oldWeek = new Promise<typeof oldDay>((resolve) => { finishOldWeek = resolve; });
  getPlan.mockImplementation(({ fromDate, toDate }, options) =>
    fromDate === toDate ? Promise.resolve(oldDay) : options?.fresh ? Promise.resolve(newWeek) : oldWeek);
  generatePlan.mockResolvedValue(newDraft);
  applyPlan.mockResolvedValue({ revision: 4n });
  renderToday();
  await startDayReview();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.day.save) }));
  const strip = await screen.findByRole("list", { name: i18n.t(strings.today.week.heading) });
  expect(within(strip).getByText(revisedMeal)).toBeVisible();
  await act(async () => { finishOldWeek(oldDay); await oldWeek; });
  expect(within(strip).getByText(revisedMeal)).toBeVisible();
  expect(within(strip).queryByText(priorMeal)).not.toBeInTheDocument();
});
it("shows a safe error when drafting fails without an Error object", async () => { getPlan.mockResolvedValue({ draft: { occurrences: [], unresolved: [], currentRevision: 0n }, hasPlan: false }); generatePlan.mockRejectedValue("offline"); renderPlanWeek(); await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.day.planWeek) })); expect(await screen.findByRole("alert")).toHaveTextContent("Unable to draft this week."); });
it("shows the server message when drafting fails with an Error", async () => { getPlan.mockResolvedValue({ draft: { occurrences: [], unresolved: [], currentRevision: 0n }, hasPlan: false }); generatePlan.mockRejectedValue(new Error("planner unavailable")); renderPlanWeek(); await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.day.planWeek) })); expect(await screen.findByRole("alert")).toHaveTextContent("planner unavailable"); });
describe("TodayPage actions", () => { it("applies the visible draft without starting cooking", async () => { const date = new Date().toISOString().slice(0, 10); generatePlan.mockResolvedValue({ currentRevision: 1n, occurrences: [{ date, recipeId: "r1", recipeRevision: 2, recipeName: "Bowl", locked: false, reason: "Known fit" }], unresolved: [] }); applyPlan.mockResolvedValue({ revision: 2n }); renderToday(); await waitFor(() => expect(screen.getByRole("heading", { name: "Bowl" })).toBeInTheDocument()); expect(screen.getByRole("img", { name: i18n.t(strings.recipe.noPhoto) })).toBeInTheDocument(); expect(screen.getByRole("button", { name: i18n.t(strings.recipe.startCook) })).toBeInTheDocument(); await startDayReview(); await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.day.save) })); await waitFor(() => expect(screen.getByText(i18n.t(strings.today.day.saved))).toBeInTheDocument()); expect(applyPlan).toHaveBeenCalled(); expect(startCookingSession).not.toHaveBeenCalled(); expect(screen.getByTestId("current-path")).toHaveTextContent("/today"); }); it("surfaces an apply failure", async () => { generatePlan.mockResolvedValue({ occurrences: [{ date: "2026-09-21", recipeName: "Bowl", locked: false, reason: "Known fit" }], unresolved: [] }); applyPlan.mockRejectedValue(new Error("stale draft")); renderToday(); await waitFor(() => expect(screen.getByRole("heading", { name: "Bowl" })).toBeInTheDocument()); await startDayReview(); await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.day.save) })); await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("stale draft")); }); });

it("keeps a stale day draft for review and makes loading the latest saved day explicit", async () => {
  const date = new Date().toISOString().slice(0, 10);
  const baseline = { occurrences: [{ date, slotName: "dinner", recipeId: "old", recipeName: "Old bowl", locked: false, reason: "Saved" }], unresolved: [], currentRevision: 4n };
  const latest = { occurrences: [{ date, slotName: "dinner", recipeId: "new", recipeName: "New soup", locked: false, reason: "Saved elsewhere" }], unresolved: [], currentRevision: 5n };
  getPlan.mockResolvedValueOnce({ draft: baseline, hasPlan: true }).mockResolvedValueOnce({ draft: latest, hasPlan: true }).mockResolvedValueOnce({ draft: { ...latest, occurrences: [{ ...latest.occurrences[0], recipeName: "New soup" }] }, hasPlan: true });
  generatePlan.mockResolvedValue(baseline);
  applyPlan.mockRejectedValueOnce(new Error("revision changed elsewhere"));
  renderToday();
  await startDayReview();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.day.save) }));
  expect(await screen.findByRole("alert")).toHaveTextContent("revision changed elsewhere");
  expect(screen.getByRole("button", { name: i18n.t(strings.today.day.save) })).toBeDisabled();
  await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.today.day.reviewLatest) }));
  expect(await screen.findByText(/Old bowl → New soup/)).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.today.day.useLatest) }));
  expect(screen.getByRole("heading", { name: "New soup" })).toBeInTheDocument();
  expect(screen.queryByRole("region", { name: i18n.t(strings.today.day.staleReview) })).not.toBeInTheDocument();
});
it("does not show stale recovery for an ordinary save error", async () => {
  const date = new Date().toISOString().slice(0, 10);
  getPlan.mockResolvedValue({ draft: { occurrences: [{ date, slotName: "dinner", recipeId: "dinner", recipeName: "Dinner", locked: false, reason: "Saved" }], unresolved: [], currentRevision: 2n }, hasPlan: true });
  generatePlan.mockImplementation(async () => (await getPlan()).draft);
  applyPlan.mockRejectedValue(new Error("storage unavailable"));
  renderToday();
  await startDayReview();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.day.save) }));
  expect(await screen.findByRole("alert")).toHaveTextContent("storage unavailable");
  expect(screen.queryByRole("region", { name: i18n.t(strings.today.day.staleReview) })).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: i18n.t(strings.today.day.save) })).toBeEnabled();
});
it("lists added and removed occurrences from a stale saved day", async () => {
  const date = new Date().toISOString().slice(0, 10);
  const baseline = { occurrences: [
    { date, slotName: "dinner", recipeId: "dinner", recipeName: "Dinner", locked: false, reason: "Saved" },
    { date, slotName: "snack", recipeId: "snack", recipeName: "Snack", locked: false, reason: "Saved" },
  ], unresolved: [], currentRevision: 4n };
  const latest = { occurrences: [
    baseline.occurrences[0],
    { date, slotName: "brunch", recipeId: "brunch", recipeName: "Brunch", locked: false, reason: "Added elsewhere" },
  ], unresolved: [], currentRevision: 5n };
  getPlan.mockResolvedValueOnce({ draft: baseline, hasPlan: true }).mockResolvedValueOnce({ draft: latest, hasPlan: true }).mockResolvedValueOnce({ draft: latest, hasPlan: true });
  generatePlan.mockResolvedValue(baseline);
  applyPlan.mockRejectedValueOnce(new Error("revision changed elsewhere"));
  renderToday();
  await startDayReview();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.day.save) }));
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.day.reviewLatest) }));
  expect(await screen.findByText(new RegExp(`${date} · brunch: added Brunch`))).toBeInTheDocument();
  expect(screen.getByText(new RegExp(`${date} · snack: removed Snack`))).toBeInTheDocument();
  expect(screen.getByText(i18n.t(strings.today.day.noLocalChanges))).toBeInTheDocument();
});
it("replans from the current day while preserving its custom slot and lock", async () => {
  const previousTimezone = process.env.TZ;
  process.env.TZ = "America/New_York";
  const NativeDate = Date;
  const instant = NativeDate.parse("2026-10-07T02:30:00Z");
  vi.stubGlobal("Date", class extends NativeDate {
    constructor(...args: [value?: string | number | Date]) {
      if (args.length === 0) super(instant);
      else super(args[0] === undefined ? instant : args[0]);
    }
    static now() { return instant; }
  });
  try {
  const today = new Date();
  const date = `${today.getFullYear()}-${String(today.getMonth() + 1).padStart(2, "0")}-${String(today.getDate()).padStart(2, "0")}`;
  expect(date).toBe("2026-10-06");
  const current = { occurrences: [{ date, slotName: "brunch", mode: "fixed", quantity: "2", recipeId: "locked-recipe", recipeName: "Oats", locked: true, reason: "Saved" }], unresolved: [], currentRevision: 5n };
  getPlan.mockResolvedValueOnce({ draft: current, hasPlan: true }).mockResolvedValueOnce({ draft: current, hasPlan: true }).mockResolvedValueOnce({ draft: current, hasPlan: true });
  applyPlan.mockRejectedValueOnce(new Error("revision changed elsewhere"));
  generatePlan.mockResolvedValue({ ...current, occurrences: [{ ...current.occurrences[0], recipeName: "New oats" }] });
  renderToday();
  await startDayReview();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.day.save) }));
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.day.reviewLatest) }));
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.day.replanLatest) }));
  const call: unknown = generatePlan.mock.calls.at(-1)?.[0];
  if (!isRecord(call) || !Array.isArray(call.mealSlots) || !call.mealSlots.every((slot) => isRecord(slot)
    && typeof slot.date === "string" && typeof slot.slotName === "string" && typeof slot.mode === "string"
    && typeof slot.quantity === "string" && typeof slot.lockedRecipeId === "string")) {
    throw new Error("Plan generation did not preserve the requested fixed meal slot.");
  }
  const input = { mealSlots: call.mealSlots };
  expect(input.mealSlots).toEqual([{ date, slotName: "brunch", mode: "fixed", quantity: "2", lockedRecipeId: "locked-recipe" }]);
  } finally {
  vi.unstubAllGlobals();
  if (previousTimezone === undefined) delete process.env.TZ;
  else process.env.TZ = previousTimezone;
  }
});
it("refreshes a stale swap against the latest saved day before showing its shopping review again", async () => {
  const date = new Date().toISOString().slice(0, 10);
  const baseline = { occurrences: [{ date, slotName: "dinner", recipeId: "old", recipeName: "Old bowl", locked: false, reason: "Saved" }], unresolved: [], currentRevision: 4n };
  const latest = { occurrences: [{ date, slotName: "dinner", recipeId: "current", recipeName: "Current soup", locked: false, reason: "Saved elsewhere" }], unresolved: [], currentRevision: 5n };
  getPlan.mockResolvedValueOnce({ draft: baseline, hasPlan: true }).mockResolvedValueOnce({ draft: latest, hasPlan: true }).mockResolvedValueOnce({ draft: latest, hasPlan: true });
  exploreRecipes.mockResolvedValue({ candidates: [{ recipeId: "replacement", name: "Replacement", recipeRevision: 1n, fitReasons: [{ code: "eligible", rule: "current rules", reference: "profile", message: "Fits current food rules.", methodId: "" }], methodAssessments: [], summary: "" }] });
  const preview = (revision: bigint, recipeId: string, recipeName: string) => ({ revision, preview: { draft: { ...baseline, currentRevision: revision, occurrences: [{ ...baseline.occurrences[0], recipeId, recipeName }] }, changes: [{ date, slotName: "dinner", beforeName: "Old bowl", afterName: recipeName }], shoppingChanges: [{ key: "ingredient:rice", after: { key: "ingredient:rice", label: "rice", need: "1 bag", stock: "unknown", missing: "unknown", packageCount: "unknown", price: "unknown", sourceRecipeIds: [recipeId], checked: false } }] }, affectedDates: [date] });
  previewSwap.mockResolvedValueOnce(preview(4n, "replacement", "Replacement")).mockResolvedValueOnce(preview(5n, "replacement", "Replacement"));
  applyPlan.mockRejectedValueOnce(new Error("aborted: shopping impact input changed; refresh the review")).mockResolvedValueOnce({ revision: 6n });
  renderToday();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.swap.button) }));
  await userEvent.click(screen.getByRole("button", { name: "Review Replacement swap" }));
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.actions.applyChanges) }));
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.day.reviewLatest) }));
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.day.useLatest) }));
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.swap.refresh) }));
  expect(previewSwap).toHaveBeenLastCalledWith(expect.objectContaining({ expectedRevision: 5n, replacementRecipeId: "replacement" }));
  expect(await screen.findByRole("region", { name: i18n.t(strings.today.swap.impact) })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: i18n.t(strings.actions.applyChanges) })).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.actions.applyChanges) }));
  await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(applyPlan).toHaveBeenLastCalledWith(expect.objectContaining({ expectedRevision: 5n }));
});

it("records and undoes the exact personal portion of a household meal", async () => {
  await setLocale("en");
  const meal = { date: "2026-09-21", slotName: "dinner", recipeId: "r1", recipeRevision: 2, quantity: "1.5", householdQuantity: "3", recipeName: "Bowl", locked: false, reason: "Known fit" };
  getPlan.mockResolvedValue({ draft: { currentRevision: 1n, occurrences: [meal], unresolved: [] }, hasPlan: true });
  setMealIntake.mockImplementation(({ undo }) => {
    getCoverage.mockResolvedValue([{ preparedIntakes: [], mealIntakes: undo ? [] : [{ slotName: "dinner", recipeId: "r1", recipeRevision: 2n, quantity: "1.5", remainingQuantity: "0" }] }]);
    return Promise.resolve();
  });
  const user = userEvent.setup();
  renderToday();
  await waitFor(() => expect(screen.getByRole("button", { name: i18n.t(strings.today.intake.ateThis) })).toBeEnabled());
  expect(screen.getByText(i18n.t(strings.household.prepAndPersonal, { amount: "3", personal: "1.5" }))).toBeVisible();
  await user.click(screen.getByRole("button", { name: i18n.t(strings.today.intake.ateThis) }));
  expect(await screen.findByText(/Recorded as eaten · 1.5 portions/)).toBeInTheDocument();
  expect(setMealIntake).toHaveBeenCalledWith(expect.objectContaining({ recipeRevision: 2n, quantity: "1.5", remainingQuantity: "0" }));
  await user.click(screen.getByRole("button", { name: i18n.t(strings.today.intake.undoEaten) }));
  expect(await screen.findByRole("button", { name: i18n.t(strings.today.intake.ateThis) })).toBeInTheDocument();
});

it("[REQ:SYS-006] keeps tomorrow’s review tied to the saved portion’s own date after an offline reload", async () => {
  localStorage.clear();
  const connection = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
  const date = "2026-10-09";
  const meal = { date, slotName: "dinner", recipeId: "r1", recipeRevision: 2, quantity: "1.5", recipeName: "Bowl", locked: false, reason: "Known fit" };
  getPlan.mockResolvedValue({ draft: { currentRevision: 4n, occurrences: [meal], unresolved: [] }, hasPlan: true });
  getCoverage.mockResolvedValue([{ date, preparedIntakes: [], mealIntakes: [] }]);
  try {
    await i18n.changeLanguage("en");
    const user = userEvent.setup();
    const opened = renderToday();
    await user.click(await screen.findByRole("button", { name: "Draft eaten portion" }));
    expect(await screen.findByText(/Saved on this device. Not yet recorded/)).toBeInTheDocument();
    expect(setMealIntake).not.toHaveBeenCalled();
    opened.unmount();

    getPlan.mockImplementation(({ fromDate }) => Promise.resolve(fromDate === date
      ? { draft: { currentRevision: 4n, occurrences: [meal], unresolved: [] }, hasPlan: true }
      : { draft: { currentRevision: 4n, occurrences: [], unresolved: [] }, hasPlan: false }));
    renderToday();
    const panel = await screen.findByRole("region", { name: "Portion drafts" });
    expect(within(panel).getByText(/^Bowl · 2026-10-09 · dinner · Eaten 1\.5 · 0 still planned$/)).toBeInTheDocument();
    expect(within(panel).getByRole("button", { name: "Review draft" })).toBeDisabled();
    act(() => { connection.mockReturnValue(true); window.dispatchEvent(new Event("online")); });
    expect(setMealIntake).not.toHaveBeenCalled();
    await user.click(within(panel).getByRole("button", { name: "Review draft" }));
    expect(await within(panel).findByText(/The saved meal plans 1.5 portions/)).toBeInTheDocument();
    expect(getCoverage).toHaveBeenCalledWith({ workspaceId: "w1", fromDate: date, toDate: date, localDate: localDateString() }, { fresh: true });
    expect(setMealIntake).not.toHaveBeenCalled();
    await user.click(within(panel).getByRole("button", { name: "Confirm and record" }));
    expect(await within(panel).findByText(i18n.t(strings.actualDrafts.recorded))).toBeInTheDocument();
    expect(setMealIntake).toHaveBeenCalledTimes(1);
    expect(setMealIntake).toHaveBeenCalledWith(expect.objectContaining({ date, expectedPlanRevision: 4n, quantity: "1.5", remainingQuantity: "0", expectedIntake: {} }));
  } finally {
    connection.mockRestore();
    localStorage.clear();
  }
});

it("[REQ:SYS-006] retains an offline portion when a different amount is recorded before confirmation", async () => {
  localStorage.clear();
  const connection = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
  const date = localDateString();
  const meal = { date, slotName: "dinner", recipeId: "r1", recipeRevision: 2, quantity: "1.5", recipeName: "Bowl", locked: false, reason: "Known fit" };
  getPlan.mockResolvedValue({ draft: { currentRevision: 4n, occurrences: [meal], unresolved: [] }, hasPlan: true });
  getCoverage.mockResolvedValue([{ date, preparedIntakes: [], mealIntakes: [] }]);
  try {
    await i18n.changeLanguage("en");
    const user = userEvent.setup();
    renderToday();
    await user.click(await screen.findByRole("button", { name: "Draft eaten portion" }));
    const panel = await screen.findByRole("region", { name: "Portion drafts" });
    act(() => { connection.mockReturnValue(true); window.dispatchEvent(new Event("online")); });
    await user.click(within(panel).getByRole("button", { name: "Review draft" }));
    const confirm = await within(panel).findByRole("button", { name: "Confirm and record" });
    getCoverage.mockResolvedValue([{ date, preparedIntakes: [], mealIntakes: [{ slotName: "dinner", recipeId: "r1", recipeRevision: 2n, quantity: "2", remainingQuantity: "0" }] }]);
    await user.click(confirm);
    expect(await within(panel).findByRole("alert")).toHaveTextContent("The saved meal or its recorded portions changed");
    expect(within(panel).getByText(/Eaten 1.5/)).toBeInTheDocument();
    expect(setMealIntake).not.toHaveBeenCalled();
  } finally {
    connection.mockRestore();
    localStorage.clear();
  }
});

it("[REQ:SYS-006] recognizes a recorded portion after a connection drops before its receipt", async () => {
  localStorage.clear();
  const date = localDateString();
  const meal = { date, slotName: "dinner", recipeId: "r1", recipeRevision: 2, quantity: "1.5", recipeName: "Bowl", locked: false, reason: "Known fit" };
  getPlan.mockResolvedValue({ draft: { currentRevision: 4n, occurrences: [meal], unresolved: [] }, hasPlan: true });
  getCoverage.mockResolvedValue([{ date, preparedIntakes: [], mealIntakes: [] }]);
  setMealIntake.mockImplementationOnce(() => {
    getCoverage.mockResolvedValue([{ date, preparedIntakes: [], mealIntakes: [{ slotName: "dinner", recipeId: "r1", recipeRevision: 2n, quantity: "1.50", remainingQuantity: "0" }] }]);
    return Promise.reject(new TypeError("Network interrupted"));
  });
  try {
    await i18n.changeLanguage("en");
    const user = userEvent.setup();
    renderToday();
    await waitFor(() => expect(screen.getByRole("button", { name: i18n.t(strings.today.intake.ateThis) })).toBeEnabled());
    await user.click(screen.getByRole("button", { name: i18n.t(strings.today.intake.ateThis) }));
    const panel = await screen.findByRole("region", { name: "Portion drafts" });
    expect(within(panel).getByText(i18n.t(strings.actualDrafts.receiptUnconfirmed))).toBeInTheDocument();
    await user.click(within(panel).getByRole("button", { name: "Review draft" }));
    expect(await within(panel).findByText(i18n.t(strings.actualDrafts.portionRecorded))).toBeInTheDocument();
    expect(setMealIntake).toHaveBeenCalledTimes(1);
  } finally {
    localStorage.clear();
  }
});
it("surfaces a meal intake failure", async () => {
  generatePlan.mockResolvedValue({ currentRevision: 1n, occurrences: [{ date: "2026-09-21", slotName: "dinner", recipeId: "r1", recipeRevision: 1, quantity: "1", recipeName: "Bowl", locked: false, reason: "Known fit" }], unresolved: [] });
  setMealIntake.mockRejectedValue(new Error("stale plan"));
  renderToday();
  await waitFor(() => expect(screen.getByRole("button", { name: i18n.t(strings.today.intake.ateThis) })).toBeEnabled());
  await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.today.intake.ateThis) }));
  expect(await screen.findByRole("alert")).toHaveTextContent("stale plan");
});
it("previews and applies a scoped swap", async () => { generatePlan.mockResolvedValue({ currentRevision: 1n, occurrences: [{ date: "2026-09-21", slotName: "dinner", recipeId: "r1", recipeName: "Bowl", locked: false, reason: "Known fit" }], unresolved: [] }); exploreRecipes.mockResolvedValue({ candidates: [{ recipeId: "r2", name: "Soup", recipeRevision: 1n, fitReasons: [{ code: "eligible", rule: "current rules", reference: "profile", message: "Fits current food rules.", methodId: "" }], methodAssessments: [], summary: "" }] }); previewSwap.mockResolvedValue({ revision: 1n, preview: { draft: { currentRevision: 1n, occurrences: [{ date: "2026-09-21", recipeId: "r2", recipeName: "Soup", locked: false, reason: "Compatible" }], unresolved: [] }, changes: [{ date: "2026-09-21", slotName: "dinner", beforeName: "Bowl", afterName: "Soup" }], shoppingChanges: [{ key: "ingredient:rice", after: { key: "ingredient:rice", label: "rice", need: "300 g", stock: "50 g", missing: "250 g", packageCount: "2", price: "4.00 USD / 200 g", sourceRecipeIds: ["r2"], checked: false } }] }, affectedDates: ["2026-09-21"] }); applyPlan.mockResolvedValue({ revision: 2n }); renderToday(); await waitFor(() => expect(screen.getByRole("heading", { name: "Bowl" })).toBeInTheDocument()); await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.today.swap.button) })); await userEvent.click(screen.getByRole("button", { name: "Review Soup swap" })); await waitFor(() => expect(screen.getByText(/dinner: Bowl.*Soup/))); expect(screen.getByRole("region", { name: i18n.t(strings.today.swap.impact) })).toHaveTextContent("Added: rice"); expect(screen.getByRole("region", { name: i18n.t(strings.today.swap.impact) })).toHaveTextContent("Price: 4.00 USD / 200 g"); const actionGroup = screen.getByRole("group", { name: i18n.t(strings.actions.swapLabel) }); expect(actionGroup.querySelectorAll(":scope > button")).toHaveLength(2); expect(actionGroup.querySelectorAll("[data-primary=\"true\"]")).toHaveLength(1); await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.actions.applyChanges) })); await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument()); expect(previewSwap).toHaveBeenCalledWith(expect.objectContaining({ slotName: "dinner" })); expect(applyPlan).toHaveBeenCalled(); });
it("shows rule-eligible swap options immediately and names unavailable measures as unknown", async () => {
  previewSwap.mockClear();
  generatePlan.mockResolvedValue({ currentRevision: 1n, occurrences: [{ date: "2026-09-21", slotName: "dinner", recipeId: "r1", recipeName: "Bowl", locked: false, reason: "Saved" }], unresolved: [] });
  exploreRecipes.mockResolvedValue({ candidates: [{ recipeId: "r2", name: "Soup", recipeRevision: 3n, fitReasons: [{ code: "method_viable", rule: "Stovetop", reference: "recipe.methods.stove", message: "This complete method meets your saved kitchen requirements.", methodId: "stove" }], methodAssessments: [], summary: "A saved dinner idea." }], blockingReasons: [{ message: "Does not meet the vegan rule." }] });
  renderToday();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.swap.button) }));
  const alternatives = await screen.findByRole("list", { name: i18n.t(strings.today.swap.alternatives) });
  expect(alternatives).toHaveTextContent("Soup");
  expect(alternatives).toHaveTextContent("Active time: Time not set");
  expect(alternatives).toHaveTextContent("Protein: unknown");
  expect(alternatives).not.toHaveTextContent("Does not meet the vegan rule.");
  expect(screen.queryByLabelText(/^Replacement meal$/)).not.toBeInTheDocument();
  expect(previewSwap).not.toHaveBeenCalled();
});
it("names server-reported blockers when there are no alternative meals", async () => {
  previewSwap.mockClear();
  generatePlan.mockResolvedValue({ currentRevision: 1n, occurrences: [{ date: "2026-09-21", slotName: "dinner", recipeId: "r1", recipeName: "Bowl", locked: false, reason: "Saved" }], unresolved: [] });
  exploreRecipes.mockResolvedValue({ candidates: [], blockingReasons: [{ code: "required_group", rule: "vegan", reference: "profile", message: "No saved alternative meets the vegan rule.", methodId: "" }] });
  renderToday();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.swap.button) }));
  expect(await screen.findByRole("list", { name: i18n.t(strings.today.swap.savedExclusions) })).toHaveTextContent("vegan rule");
  expect(screen.getByRole("link", { name: i18n.t(strings.today.swap.reviewMeals) })).toHaveAttribute("href", "/meals");
  expect(screen.getByRole("link", { name: i18n.t(strings.today.swap.reviewRestrictions) })).toHaveAttribute("href", "/kitchen?tab=preferences");
  expect(previewSwap).not.toHaveBeenCalled();
});
it.each(["en", "ar", "ja"] as const)("ranks less effort by known hands-on timing in %s", async (locale) => {
  await setLocale(locale);
  generatePlan.mockResolvedValue({ currentRevision: 1n, occurrences: [{ date: "2026-09-21", slotName: "dinner", recipeId: "r1", recipeName: "Bowl", locked: false, reason: "Saved" }], unresolved: [] });
  exploreRecipes.mockResolvedValue({ candidates: [
    { recipeId: "r2", name: "Stew", recipeRevision: 1n, fitReasons: [], methodAssessments: [], summary: "A family favorite." },
    { recipeId: "r3", name: "Lentil soup", recipeRevision: 1n, fitReasons: [], methodAssessments: [], summary: "A saved recipe." },
  ] });
  previewSwap.mockImplementation(({ replacementRecipeId }: { replacementRecipeId: string }) => Promise.resolve({
    revision: 1n, preview: { prepChanges: [{ date: "2026-09-21",
      before: { activeMinutes: 12, elapsedMinutes: 20, unknownMeals: 0 },
      after: { activeMinutes: replacementRecipeId === "r3" ? 5 : 16, elapsedMinutes: 30, unknownMeals: 0 },
    }], shoppingChanges: [] },
  }));
  renderToday();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.swap.button) }));
  const alternatives = await screen.findByRole("list", { name: i18n.t(strings.today.swap.alternatives) });
  expect(await screen.findByRole("dialog", { name: i18n.t(strings.today.swap.heading) })).toContainElement(alternatives);
  if (locale !== "en") {
    expect(screen.queryByRole("button", { name: "Less effort" })).not.toBeInTheDocument();
  }
  const names = () => [...alternatives.querySelectorAll("h3")].map((heading) => heading.textContent);
  expect(names()).toEqual(["Stew", "Lentil soup"]);
  const lessEffort = screen.getByRole("button", { name: i18n.t(strings.today.swap.reasonEffort) });
  await userEvent.click(lessEffort);
  expect(lessEffort).toHaveAttribute("aria-pressed", "true");
  await waitFor(() => expect(names()).toEqual(["Lentil soup", "Stew"]));
  expect(previewSwap).toHaveBeenCalledTimes(2);
});
it("uses the existing swap preview cost and stock deltas for supported reason chips", async () => {
  generatePlan.mockResolvedValue({ currentRevision: 1n, occurrences: [{ date: "2026-09-21", slotName: "dinner", recipeId: "r1", recipeName: "Bowl", locked: false, reason: "Saved" }], unresolved: [] });
  exploreRecipes.mockResolvedValue({ candidates: [
    { recipeId: "r2", name: "Stew", recipeRevision: 1n, fitReasons: [], methodAssessments: [], summary: "" },
    { recipeId: "r3", name: "Affordable soup", recipeRevision: 1n, fitReasons: [], methodAssessments: [], summary: "" },
  ] });
  previewSwap.mockImplementation(({ replacementRecipeId }: { replacementRecipeId: string }) => {
    const cheap = replacementRecipeId === "r3";
    const line = (amount: number, missing: string) => ({ key: "ingredient:beans", label: "Beans", need: "1 bag", stock: "0 g", missing, packageCount: "1", price: "unknown", portionCost: `${amount} USD`, checkoutTotal: "unknown", actualSpend: "unknown", sourceRecipeIds: [replacementRecipeId], checked: false });
    return Promise.resolve({ revision: 1n, preview: { draft: { currentRevision: 1n, occurrences: [], unresolved: [] }, changes: [], relatedOccurrences: [], preparedBatchImpacts: [], shoppingChanges: [{ key: "ingredient:beans", before: line(8, "500 g"), after: line(cheap ? 2 : 12, cheap ? "0 g" : "300 g") }] }, affectedDates: ["2026-09-21"] });
  });
  renderToday();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.swap.button) }));
  const alternatives = await screen.findByRole("list", { name: i18n.t(strings.today.swap.alternatives) });
  const names = () => [...alternatives.querySelectorAll("h3")].map((heading) => heading.textContent);
  await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.today.swap.reasonCost) }));
  await waitFor(() => expect(names()).toEqual(["Affordable soup", "Stew"]));
  await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.today.swap.reasonIngredients) }));
  await waitFor(() => expect(names()).toEqual(["Affordable soup", "Stew"]));
  expect(previewSwap).toHaveBeenCalledTimes(2);
});
it("keeps the server candidate order when cost or ingredient preview evidence is unavailable", async () => {
  previewSwap.mockClear();
  generatePlan.mockResolvedValue({ currentRevision: 1n, occurrences: [{ date: "2026-09-21", slotName: "dinner", recipeId: "r1", recipeName: "Bowl", locked: false, reason: "Saved" }], unresolved: [] });
  exploreRecipes.mockResolvedValue({ candidates: [
    { recipeId: "r2", name: "Pantry stew", recipeRevision: 1n, fitReasons: [], methodAssessments: [], summary: "Affordable pantry ingredients." },
    { recipeId: "r3", name: "Soup", recipeRevision: 1n, fitReasons: [], methodAssessments: [], summary: "A saved meal." },
  ] });
  previewSwap.mockRejectedValue(new Error("preview unavailable"));
  renderToday();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.swap.button) }));
  const alternatives = await screen.findByRole("list", { name: i18n.t(strings.today.swap.alternatives) });
  const names = () => [...alternatives.querySelectorAll("h3")].map((heading) => heading.textContent);
  await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.today.swap.reasonCost) }));
  await waitFor(() => expect(previewSwap).toHaveBeenCalledTimes(2));
  await waitFor(() => expect(names()).toEqual(["Pantry stew", "Soup"]));
  await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.today.swap.reasonIngredients) }));
  expect(previewSwap).toHaveBeenCalledTimes(2);
  await waitFor(() => expect(names()).toEqual(["Pantry stew", "Soup"]));
});
it("keeps the server candidate order when preview line metrics are unknown", async () => {
  previewSwap.mockClear();
  generatePlan.mockResolvedValue({ currentRevision: 1n, occurrences: [{ date: "2026-09-21", slotName: "dinner", recipeId: "r1", recipeName: "Bowl", locked: false, reason: "Saved" }], unresolved: [] });
  exploreRecipes.mockResolvedValue({ candidates: [
    { recipeId: "r2", name: "Cheap pantry stew", recipeRevision: 1n, fitReasons: [], methodAssessments: [], summary: "Affordable pantry ingredients." },
    { recipeId: "r3", name: "Soup", recipeRevision: 1n, fitReasons: [], methodAssessments: [], summary: "A saved meal." },
  ] });
  const line = (recipeId: string) => ({ key: "ingredient:beans", label: "Beans", need: "unknown", stock: "unknown", missing: "unknown", packageCount: "unknown", price: "unknown", portionCost: "unknown", checkoutTotal: "unknown", actualSpend: "unknown", sourceRecipeIds: [recipeId], checked: false });
  previewSwap.mockImplementation(({ replacementRecipeId }: { replacementRecipeId: string }) => Promise.resolve({ revision: 1n, preview: { draft: { currentRevision: 1n, occurrences: [], unresolved: [] }, changes: [], relatedOccurrences: [], preparedBatchImpacts: [], shoppingChanges: [{ key: "ingredient:beans", before: line(replacementRecipeId), after: line(replacementRecipeId) }] }, affectedDates: ["2026-09-21"] }));
  renderToday();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.swap.button) }));
  const alternatives = await screen.findByRole("list", { name: i18n.t(strings.today.swap.alternatives) });
  const names = () => [...alternatives.querySelectorAll("h3")].map((heading) => heading.textContent);
  await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.today.swap.reasonCost) }));
  await waitFor(() => expect(previewSwap).toHaveBeenCalledTimes(2));
  expect(names()).toEqual(["Cheap pantry stew", "Soup"]);
  await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.today.swap.reasonIngredients) }));
  expect(previewSwap).toHaveBeenCalledTimes(2);
  expect(names()).toEqual(["Cheap pantry stew", "Soup"]);
});
it("requires impact review when target effects are absent from a scoped swap preview", async () => { generatePlan.mockResolvedValue({ currentRevision: 1n, occurrences: [{ date: "2026-09-21", slotName: "dinner", recipeId: "r1", recipeName: "Bowl", locked: false, reason: "Known fit" }], unresolved: [] }); exploreRecipes.mockResolvedValue({ candidates: [{ recipeId: "r2", name: "Soup", recipeRevision: 1n, fitReasons: [{ code: "eligible", rule: "current rules", reference: "profile", message: "Fits current food rules.", methodId: "" }], methodAssessments: [], summary: "" }] }); previewSwap.mockResolvedValue({ revision: 1n, preview: { draft: { currentRevision: 1n, occurrences: [{ date: "2026-09-21", slotName: "dinner", recipeId: "r2", recipeName: "Soup", locked: false, reason: "Compatible" }], unresolved: [] }, changes: [{ date: "2026-09-21", slotName: "dinner", beforeName: "Bowl", afterName: "Soup" }], shoppingChanges: [] }, affectedDates: ["2026-09-21"] }); renderToday(); await waitFor(() => expect(screen.getByRole("heading", { name: "Bowl" })).toBeInTheDocument()); await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.today.swap.button) })); await userEvent.click(screen.getByRole("button", { name: "Review Soup swap" })); expect(await screen.findByRole("region", { name: i18n.t(strings.today.swap.impact) })).toHaveTextContent("Nutrition impact is unavailable for this preview."); expect(screen.getByRole("button", { name: i18n.t(strings.actions.applyChanges) })).toBeInTheDocument(); expect(screen.queryByRole("button", { name: i18n.t(strings.actions.confirmSwap) })).not.toBeInTheDocument(); });
it("requires a full impact review when a scoped swap leaves prepared portions available", async () => {
  const date = new Date().toISOString().slice(0, 10);
  applyPlan.mockClear();
  generatePlan.mockResolvedValue({ currentRevision: 1n, occurrences: [{ date, slotName: "dinner", recipeId: "r1", recipeName: "Beans", locked: false, reason: "Saved" }], unresolved: [] });
  exploreRecipes.mockResolvedValue({ candidates: [{ recipeId: "r2", name: "Soup", recipeRevision: 1n, fitReasons: [{ code: "eligible", rule: "current rules", reference: "profile", message: "Fits current food rules.", methodId: "" }], methodAssessments: [], summary: "" }] });
  previewSwap.mockResolvedValue({ revision: 1n, preview: { draft: { currentRevision: 1n, occurrences: [{ date, slotName: "dinner", recipeId: "r2", recipeName: "Soup", locked: false, reason: "Swap" }], unresolved: [] }, changes: [{ date, slotName: "dinner", beforeName: "Beans", afterName: "Soup" }], relatedOccurrences: [], preparedBatchImpacts: [{ batchId: "beans-batch", recipeId: "r1", recipeName: "Beans", recipeRevision: 2, available: "1", unit: "serving" }], shoppingChanges: [] }, affectedDates: [date] });
  renderToday();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.swap.button) }));
  await userEvent.click(screen.getByRole("button", { name: "Review Soup swap" }));
  const impact = await screen.findByRole("region", { name: i18n.t(strings.today.swap.impact) });
  expect(impact).toHaveTextContent("Prepared portions to review");
  expect(impact).toHaveTextContent("Beans · revision 2 · batch beans-batch: 1 serving available");
  expect(screen.getByRole("button", { name: i18n.t(strings.actions.applyChanges) })).toBeInTheDocument();
  expect(applyPlan).not.toHaveBeenCalled();
});
it("requires a full impact review for a cross-date swap even when shopping lines do not change", async () => {
  const today = new Date().toISOString().slice(0, 10);
  const later = new Date(new Date(`${today}T12:00:00`).setDate(new Date(`${today}T12:00:00`).getDate() + 1)).toISOString().slice(0, 10);
  generatePlan.mockResolvedValue({ currentRevision: 1n, occurrences: [{ date: today, slotName: "dinner", recipeId: "r1", recipeName: "Bowl", locked: false, reason: "Known fit" }], unresolved: [] });
  exploreRecipes.mockResolvedValue({ candidates: [{ recipeId: "r2", name: "Soup", recipeRevision: 1n, fitReasons: [{ code: "eligible", rule: "current rules", reference: "profile", message: "Fits current food rules.", methodId: "" }], methodAssessments: [], summary: "" }] });
  previewSwap.mockResolvedValue({ revision: 1n, preview: { draft: { currentRevision: 1n, occurrences: [{ date: today, slotName: "dinner", recipeId: "r2", recipeName: "Soup", locked: false, reason: "Compatible" }], unresolved: [] }, changes: [{ date: today, slotName: "dinner", beforeName: "Bowl", afterName: "Soup" }], shoppingChanges: [] }, affectedDates: [today, later] });
  renderToday();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.swap.button) }));
  await userEvent.click(screen.getByRole("button", { name: "Review Soup swap" }));
  expect(await screen.findByRole("region", { name: i18n.t(strings.today.swap.impact) })).toHaveTextContent(`dates affected: ${today}, ${later}`);
  expect(screen.getByRole("button", { name: i18n.t(strings.actions.applyChanges) })).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: i18n.t(strings.actions.confirmSwap) })).not.toBeInTheDocument();
});
it("reports replacement-list failures", async () => { generatePlan.mockResolvedValue({ occurrences: [{ date: "2026-09-21", slotName: "dinner", recipeId: "r1", recipeName: "Bowl", locked: false, reason: "Known fit" }], unresolved: [] }); exploreRecipes.mockRejectedValue(new Error("eligibility unavailable")); renderToday(); await waitFor(() => expect(screen.getByRole("heading", { name: "Bowl" })).toBeInTheDocument()); await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.today.swap.button) })); await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("eligibility unavailable")); });
it("reports swap preview and apply failures", async () => { generatePlan.mockResolvedValue({ currentRevision: 1n, occurrences: [{ date: "2026-09-21", slotName: "dinner", recipeId: "r1", recipeName: "Bowl", locked: false, reason: "Known fit" }], unresolved: [] }); exploreRecipes.mockResolvedValue({ candidates: [{ recipeId: "r2", name: "Soup", recipeRevision: 1n, fitReasons: [{ code: "eligible", rule: "current rules", reference: "profile", message: "Fits current food rules.", methodId: "" }], methodAssessments: [], summary: "" }] }); previewSwap.mockRejectedValueOnce(new Error("ineligible replacement")); renderToday(); await waitFor(() => expect(screen.getByRole("heading", { name: "Bowl" })).toBeInTheDocument()); await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.today.swap.button) })); await userEvent.click(screen.getByRole("button", { name: "Review Soup swap" })); await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("ineligible replacement")); previewSwap.mockResolvedValueOnce({ revision: 1n, preview: { draft: { currentRevision: 1n, occurrences: [], unresolved: [] }, changes: [] } }); applyPlan.mockRejectedValueOnce(new Error("stale swap")); await userEvent.click(screen.getByRole("button", { name: "Review Soup swap" })); await waitFor(() => expect(screen.getByRole("button", { name: i18n.t(strings.actions.applyChanges) })).toBeInTheDocument()); await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.actions.applyChanges) })); await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("stale swap")); });
it("starts cooking by navigating to the occurrence’s pinned revision without applying the plan", async () => {
  vi.clearAllMocks();
  const date = new Date().toISOString().slice(0, 10);
  generatePlan.mockResolvedValue({ currentRevision: 8n, occurrences: [{ date, slotName: "dinner", recipeId: "r1", recipeRevision: 7, recipeName: "Bowl", quantity: "1", householdQuantity: "2", locked: false, reason: "Planned" }], unresolved: [] });
  renderToday();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.recipe.startCook) }));
  await waitFor(() => expect(screen.getByTestId("current-path")).toHaveTextContent(/\/recipes\/r1\/revisions\/7\?.*yield=2/));
  expect(applyPlan).not.toHaveBeenCalled();
  expect(startCookingSession).not.toHaveBeenCalled();
});

it("keeps cooking unavailable when an occurrence has no pinned recipe revision", async () => {
  vi.clearAllMocks();
  generatePlan.mockResolvedValue({ currentRevision: 8n, occurrences: [{ date: new Date().toISOString().slice(0, 10), slotName: "dinner", recipeId: "r1", recipeName: "Bowl", locked: false, reason: "Planned" }], unresolved: [] });
  renderToday();
  const start = await screen.findByRole("button", { name: i18n.t(strings.recipe.startCook) });
  expect(start).toBeDisabled();
  expect(screen.getByText(i18n.t(strings.today.errors.unpinnedMeal))).toBeInTheDocument();
  expect(applyPlan).not.toHaveBeenCalled();
});

it("navigates from a planned meal to its exact recipe revision", async () => { generatePlan.mockResolvedValue({ occurrences: [{ date: "2026-09-21", slotName: "dinner", recipeId: "r1", recipeName: "Bowl", locked: false, reason: "Known fit" }], unresolved: [] }); getRecipe.mockResolvedValue({ id: "r1", revision: 2n, name: "Bowl", notes: "A careful bowl", originalText: "Mix it", methods: [], requiredAppliances: [], allergenEvidence: {} }); renderToday(); await waitFor(() => expect(screen.getByRole("heading", { name: "Bowl" })).toBeInTheDocument()); await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.today.day.seeRecipeMap) })); await waitFor(() => expect(screen.getByTestId("current-path")).toHaveTextContent("/recipes/r1/revisions/2")); expect(getRecipe).toHaveBeenCalledWith("w1", "r1"); });
it("surfaces recipe loading failures", async () => { generatePlan.mockResolvedValue({ occurrences: [{ date: "2026-09-21", slotName: "dinner", recipeId: "r1", recipeName: "Bowl", locked: false, reason: "Known fit" }], unresolved: [] }); getRecipe.mockRejectedValue(new Error("recipe unavailable")); renderToday(); await waitFor(() => expect(screen.getByRole("heading", { name: "Bowl" })).toBeInTheDocument()); await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.today.day.seeRecipeMap) })); await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("recipe unavailable")); });
it("opens a saved recipe map with the actual planned slot and household portions", async () => {
  const date = localDateString();
  getPlan.mockResolvedValue({ hasPlan: true, draft: { currentRevision: 3n, unresolved: [], occurrences: [
    { date, slotName: "dinner", recipeId: "r1", recipeRevision: 7, recipeName: "Bowl", quantity: "1", householdQuantity: "2" },
  ] } });
  renderToday();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.day.seeRecipeMap) }));
  expect(screen.getByTestId("current-path")).toHaveTextContent(`/recipes/r1/revisions/7?return=%2Ftoday&sourceDate=${date}&sourceSlot=dinner&yield=2`);
  expect(getRecipe).not.toHaveBeenCalled();
});
it("uses a safe fallback for unknown recipe failures", async () => { generatePlan.mockResolvedValue({ occurrences: [{ date: "2026-09-21", slotName: "dinner", recipeId: "r1", recipeName: "Bowl", locked: false, reason: "Known fit" }], unresolved: [] }); getRecipe.mockRejectedValue("unavailable"); renderToday(); await waitFor(() => expect(screen.getByRole("heading", { name: "Bowl" })).toBeInTheDocument()); await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.today.day.seeRecipeMap) })); await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("Unable to load this recipe.")); });

it("routes Today actions to the selected persisted meal slot", async () => {
  vi.clearAllMocks();
  listSupplementSchedules.mockResolvedValue([]);
  const meals = [
    { date: "2026-09-21", slotName: "breakfast", recipeId: "oats", recipeRevision: 1, quantity: "1", recipeName: "Oats", locked: false, reason: "Breakfast" },
    { date: "2026-09-21", slotName: "dinner", recipeId: "soup", recipeRevision: 2, quantity: "1", recipeName: "Soup", locked: false, reason: "Dinner" },
  ];
  getPlan.mockResolvedValue({ draft: { occurrences: meals, unresolved: [], currentRevision: 4n }, hasPlan: true });
  setMealIntake.mockResolvedValue(undefined);
  renderToday();
  const daySummary = await screen.findByText(i18n.t(strings.today.wholeDay));
  await userEvent.click(daySummary);
  const chooseDinner = screen.queryByRole("button", { name: "Select dinner actions" });
  if (chooseDinner) await userEvent.click(chooseDinner);
  expect(screen.getByRole("heading", { name: "Soup" })).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.today.intake.ateThis) }));
  await waitFor(() => expect(setMealIntake).toHaveBeenCalledWith(expect.objectContaining({ date: "2026-09-21", slotName: "dinner", recipeId: "soup" })));
});

describe("Today fixed supplement expectations", () => { beforeEach(() => { vi.clearAllMocks(); }); it("shows confirmed schedules due on the local date without implying consumption", async () => { const now = new Date(); const localDate = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(2, "0")}`; listSupplementSchedules.mockResolvedValue([{ id: "due", revision: 1n, productRevisionId: "vitamin:p:2", dose: "1", doseUnit: "capsule", localTimes: [], weekdays: [now.getDay()], startDate: localDate, endDate: localDate, paused: false, confirmed: true }, { id: "paused", revision: 1n, productRevisionId: "paused:p:1", dose: "2", doseUnit: "tablet", localTimes: [], weekdays: [now.getDay()], startDate: localDate, endDate: "", paused: true, confirmed: true }]); renderToday(); expect(await screen.findByRole("list", { name: i18n.t(strings.today.supplements.scheduledToday) })).toHaveTextContent("vitamin:p:2 · 1 capsule scheduled"); expect(screen.queryByText(/paused:p:1/)).not.toBeInTheDocument(); expect(screen.getByText(/never that you took it/)).toBeInTheDocument(); }); });

describe("Today mapped supplement expectations", () => { beforeEach(() => { vi.clearAllMocks(); listCatalogRevisions.mockResolvedValue([]); }); it("includes pinned catalog nutrient amounts in Expected without recording a dose", async () => { const now = new Date(); const date = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(2, "0")}`; listSupplementSchedules.mockResolvedValue([{ id: "s1", revision: 3n, productRevisionId: "catalog:vitamin-c:2", dose: "2", doseUnit: "capsule", localTimes: [], weekdays: [now.getDay()], startDate: date, endDate: date, paused: false, confirmed: true, createdAt: "" }]); listCatalogRevisions.mockResolvedValue([create(CatalogRevisionSchema, { id: "vitamin-c", revision: 2n, name: "Vitamin C", productName: "Citrus tablet", servingQuantity: "1", servingUnit: "capsule", nutrients: [create(NutrientValueSchema, { nutrientId: "vitamin_c", amount: "250", unit: "mg", basis: "1", basisUnit: "capsule", evidence: "label", sourceRef: "label:2" })] })]); renderToday(); expect(await screen.findByText(/vitamin_c: 500 mg expected \(label\)/)).toBeInTheDocument(); expect(screen.getByText(/never that you took it/)).toBeInTheDocument(); }); });

describe("Today swap dialog keyboard behavior", () => {
  beforeEach(() => { vi.clearAllMocks(); });
  it("focuses the dialog, traps both Tab directions, ignores other keys, and restores the trigger on Escape", async () => {
    const user = userEvent.setup(); generatePlan.mockResolvedValue({ occurrences: [{ date: "2026-09-21", slotName: "dinner", recipeId: "r1", recipeName: "Bowl", locked: false, reason: "Known fit" }], unresolved: [] });
    exploreRecipes.mockResolvedValue({ candidates: [{ recipeId: "r2", name: "Soup", recipeRevision: 1n, fitReasons: [{ code: "eligible", rule: "current rules", reference: "profile", message: "Fits current food rules.", methodId: "" }], methodAssessments: [], summary: "" }] });
    renderToday(); const trigger = await screen.findByRole("button", { name: i18n.t(strings.today.swap.button) }); await user.click(trigger);
    const dialog = screen.getByRole("dialog"); const firstCandidate = screen.getByRole("button", { name: "Review Soup swap" });
    await waitFor(() => expect(firstCandidate).toHaveFocus()); await user.keyboard("x"); expect(firstCandidate).toHaveFocus();
    await user.keyboard("{Shift>}{Tab}{/Shift}"); const cancel = within(dialog.querySelector("header") as HTMLElement).getByRole("button", { name: i18n.t(strings.actions.cancel) }); expect(cancel).toHaveFocus();
    await user.tab(); expect(firstCandidate).toHaveFocus(); await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument()); expect(trigger).toHaveFocus();
  });
});

it("places the dimming backdrop outside the swap dialog content", async () => { vi.clearAllMocks(); generatePlan.mockResolvedValue({ occurrences: [{ date: "2026-09-21", slotName: "dinner", recipeId: "r1", recipeName: "Bowl", locked: false, reason: "Known fit" }], unresolved: [] }); exploreRecipes.mockResolvedValue({ candidates: [{ recipeId: "r2", name: "Soup", recipeRevision: 1n, fitReasons: [], methodAssessments: [], summary: "" }] }); renderToday(); await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.swap.button) })); const dialog = await screen.findByRole("dialog"); const backdrop = document.querySelector(".today-swap-backdrop"); expect(backdrop).toHaveAttribute("aria-hidden", "true"); expect(backdrop?.nextElementSibling).toBe(dialog); await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.actions.cancel) })); expect(document.querySelector(".today-swap-backdrop")).not.toBeInTheDocument(); });

it("shows the pinned revision for unchanged later uses in Today swap review", async () => {
  const todayDate = new Date();
  const format = (value: Date) => `${value.getFullYear()}-${String(value.getMonth() + 1).padStart(2, "0")}-${String(value.getDate()).padStart(2, "0")}`;
  const today = format(todayDate);
  todayDate.setDate(todayDate.getDate() + 1);
  const later = format(todayDate);
  generatePlan.mockResolvedValue({ currentRevision: 1n, occurrences: [{ date: today, slotName: "dinner", recipeId: "r1", recipeRevision: 4, recipeName: "Beans", locked: false, reason: "Saved" }], unresolved: [] });
  exploreRecipes.mockResolvedValue({ candidates: [{ recipeId: "r2", name: "Soup", recipeRevision: 1n, fitReasons: [{ code: "eligible", rule: "current rules", reference: "profile", message: "Fits current food rules.", methodId: "" }], methodAssessments: [], summary: "" }] });
  previewSwap.mockResolvedValue({ revision: 1n, preview: { draft: { currentRevision: 1n, occurrences: [], unresolved: [] }, changes: [{ date: today, slotName: "dinner", beforeName: "Beans", afterName: "Soup" }], relatedOccurrences: [{ date: later, slotName: "dinner", recipeRevision: 4, recipeName: "Beans", locked: false }], shoppingChanges: [] }, affectedDates: [today] });
  renderToday();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.swap.button) }));
  await userEvent.click(screen.getByRole("button", { name: "Review Soup swap" }));
  expect(await screen.findByText(i18n.t(strings.today.swap.relatedMeal, { date: later, slot: "dinner", recipe: "Beans", revision: 4 }))).toBeInTheDocument();
  expect(applyPlan).not.toHaveBeenCalled();
});

it("records a voluntary deviation reason from a saved meal without recording intake", async () => {
  const date = new Date().toISOString().slice(0, 10);
  getPlan.mockResolvedValue({ draft: { currentRevision: 2n, occurrences: [{
    date, slotName: "dinner", recipeId: "r1", recipeName: "Bowl", locked: false, reason: "Saved",
  }], unresolved: [] }, hasPlan: true });
  recordMealPreference.mockResolvedValue({});
  renderToday();
  await userEvent.click(await screen.findByText(i18n.t(strings.mealPreferences.mealFeedback)));
  expect(recordMealPreference).not.toHaveBeenCalled();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.mealPreferences.socialMeal) }));
  await waitFor(() => expect(recordMealPreference).toHaveBeenCalledWith(expect.objectContaining({
    workspaceId: "w1", recipeId: "r1", source: "deviation", signal: "social_meal", mealDate: date, slotName: "dinner",
  })));
  expect(setMealIntake).not.toHaveBeenCalled();
});

it("requests dinner suggestions for a swap and shows why the replacement fits", async () => {
  const date = "2026-11-30";
  getPlan.mockResolvedValue({
    draft: { occurrences: [{ date, slotName: "dinner", recipeId: "salmon", recipeName: "Lemon salmon", locked: false, reason: "Saved" }], unresolved: [], currentRevision: 3n },
    hasPlan: true,
  });
  exploreRecipes.mockResolvedValue({
    candidates: [{ recipeId: "chili", name: "Bean chili", recipeRevision: 1n,
      fitReasons: [{ code: "meal_slot_match", message: "Suggested for dinner." }], methodAssessments: [], summary: "" }],
    blockingReasons: [],
  });
  renderToday();
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.today.swap.button) }));
  expect(await screen.findByText(/^Suggested for dinner\.$/)).toBeInTheDocument();
  expect(exploreRecipes).toHaveBeenCalledWith("w1", date, "dinner");
});

it("undoes the recorded portion from the meal timeline even after the planned meal changes", async () => {
  const date = localDateString();
  const meal = { date, slotName: "dinner", recipeId: "new", recipeRevision: 3, quantity: "1", recipeName: "Soup" };
  const recorded = { recipeId: "old", recipeRevision: 2n, quantity: "0.5", remainingQuantity: "0.5" };
  getPlan.mockResolvedValue({ draft: { currentRevision: 4n, occurrences: [meal], unresolved: [] }, hasPlan: true });
  getCoverage.mockResolvedValue([{ date, preparedIntakes: [], mealIntakes: [{ slotName: "dinner", ...recorded }] }]);
  renderToday();
  const check = await screen.findByRole("button", { name: `${i18n.t(strings.today.intake.undoEaten)}: Soup` });
  await userEvent.click(check);
  expect(setMealIntake).toHaveBeenCalledWith(expect.objectContaining({
    ...recorded, date, slotName: "dinner", expectedIntake: recorded, undo: true,
  }));
});

it("picks the first uneaten meal in timeline order when coverage arrives", async () => {
  const date = localDateString();
  const occurrences = ["dinner", "breakfast", "lunch"].map(slotName => ({
    date, slotName, recipeId: slotName, recipeRevision: 1, recipeName: `${slotName} bowl`, quantity: "1",
  }));
  getPlan.mockResolvedValue({ draft: { currentRevision: 1n, occurrences, unresolved: [] }, hasPlan: true });
  getCoverage.mockResolvedValue([{ date, preparedIntakes: [], mealIntakes: [
    { slotName: "breakfast", recipeId: "breakfast", recipeRevision: 1n, quantity: "1", remainingQuantity: "0" },
  ] }]);
  renderToday();
  const hero = await screen.findByRole("article", { name: i18n.t(strings.today.day.nextMeal) });
  await waitFor(() => expect(within(hero).getByRole("heading", { name: "lunch bowl" })).toBeVisible());
  expect(screen.getByText(/2 meals to go today/)).toBeVisible();
});

it("shows tomorrow after a fully recorded day and keeps the timeline correction available", async () => {
  const tomorrow = new Date();
  tomorrow.setDate(tomorrow.getDate() + 1);
  const date = localDateString();
  const meal = { date, slotName: "lunch", recipeId: "soup", recipeRevision: 1, recipeName: "Soup", quantity: "1" };
  getPlan.mockResolvedValue({ draft: { currentRevision: 2n, occurrences: [meal], unresolved: [] }, hasPlan: true });
  getCoverage.mockResolvedValue([{ date, preparedIntakes: [], mealIntakes: [
    { slotName: "lunch", recipeId: "soup", recipeRevision: 1n, quantity: "1", remainingQuantity: "0" },
  ] }]);
  renderToday();
  expect(await screen.findByRole("heading", { name: i18n.t(strings.today.board.dayComplete) })).toBeVisible();
  expect(screen.getByRole("link", { name: i18n.t(strings.today.board.seeTomorrow) })).toHaveAttribute("href", `/week?range=day&date=${localDateString(tomorrow)}`);
  expect(screen.getByRole("button", { name: i18n.t(strings.today.intake.undoEaten) + ": Soup" })).toBeEnabled();
});
