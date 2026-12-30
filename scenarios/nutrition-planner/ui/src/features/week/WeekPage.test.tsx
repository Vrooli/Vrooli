import { beforeEach, describe, expect, it, vi } from "vitest";
import { useLocation } from "react-router-dom";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../../test-utils";
import { refreshLiveData } from "../../api/live";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { localDateString } from "../../lib/dates";
import { requireArrayItem, requireHTMLElement, requireValue } from "../../test-utils/assertions";
import type { PlanDraft, generatePlan as requestGeneratePlan, previewSwap as requestSwapPreview } from "../../api/planning";

type PlanGenerationRequest = Parameters<typeof requestGeneratePlan>[0];

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function planDateRange(index: number): { fromDate: string; toDate: string } {
  const call = getPlan.mock.calls[index];
  const request: unknown = call?.[0];
  if (!isRecord(request) || typeof request.fromDate !== "string" || typeof request.toDate !== "string") {
    throw new Error("Plan request did not include a valid date range.");
  }
  return { fromDate: request.fromDate, toDate: request.toDate };
}

function isPlanGenerationRequest(value: unknown): value is PlanGenerationRequest {
  return isRecord(value) && typeof value.workspaceId === "string" && Array.isArray(value.dates)
    && value.dates.every((date) => typeof date === "string")
    && (value.mealSlots === undefined || (Array.isArray(value.mealSlots) && value.mealSlots.every((slot) =>
      isRecord(slot) && typeof slot.date === "string" && typeof slot.slotName === "string"
      && (slot.mode === undefined || typeof slot.mode === "string") && (slot.quantity === undefined || typeof slot.quantity === "string")
      && (slot.lockedRecipeId === undefined || typeof slot.lockedRecipeId === "string"))))
    && (value.lockedRecipeIds === undefined || (isRecord(value.lockedRecipeIds)
      && Object.values(value.lockedRecipeIds).every((recipeId) => typeof recipeId === "string")))
    && (value.requiredCheckoutBudget === undefined || (isRecord(value.requiredCheckoutBudget)
      && typeof value.requiredCheckoutBudget.amount === "string" && typeof value.requiredCheckoutBudget.currency === "string"));
}

function generatedPlanRequest(index: number): PlanGenerationRequest {
  const args = requireArrayItem(generatePlan.mock.calls, index, "plan generation call");
  const candidate: unknown = args[0];
  if (!isPlanGenerationRequest(candidate)) throw new Error("Plan generation call did not contain a valid request.");
  return candidate;
}
const generatePlan = vi.hoisted(() => vi.fn());
const getPlan = vi.hoisted(() => vi.fn());
const getShoppingPreview = vi.hoisted(() => vi.fn().mockResolvedValue({ lines: [] }));
const listRecipes = vi.hoisted(() => vi.fn());
const listCatalogRevisions = vi.hoisted(() => vi.fn().mockResolvedValue([]));
const applyPlan = vi.hoisted(() => vi.fn());
const exploreRecipes = vi.hoisted(() => vi.fn().mockResolvedValue({ candidates: [], blockingReasons: [] }));
const previewSwap = vi.hoisted(() => vi.fn());
const exportWeeklyPDF = vi.hoisted(() => vi.fn());
const getCoverage = vi.hoisted(() => vi.fn().mockResolvedValue([]));
const listSupplementSchedules = vi.hoisted(() => vi.fn().mockResolvedValue([]));
const scheduleAppliesOnLocalDate = vi.hoisted(() => vi.fn((_schedule: unknown, _date: string) => false));
const getProfile = vi.hoisted(() => vi.fn());
vi.mock("../../api/planning", () => ({
  generatePlan, getPlan, applyPlan, getShoppingPreview, exploreRecipes,
  getPreparedCoverage: vi.fn().mockResolvedValue({ revision: 0n, groups: [] }),
  previewSwap: async (request: Parameters<typeof requestSwapPreview>[0]) => {
    const result = await previewSwap(request);
    return {
      ...result,
      preview: { relatedOccurrences: [], preparedBatchImpacts: [], ...result.preview },
    };
  },
}));
vi.mock("../../api/recipes", () => ({ listRecipes }));
vi.mock("../../api/catalog", () => ({ listCatalogRevisions }));
vi.mock("../../api/portability", () => ({ exportWeeklyPDF }));
vi.mock("../../api/nutrition", () => ({ getCoverage }));
vi.mock("../../api/supplement", () => ({ listSupplementSchedules, scheduleAppliesOnLocalDate }));
vi.mock("../../api/workspace", () => ({ ensureWorkspace: vi.fn().mockResolvedValue({ id: "w1" }) }));
vi.mock("../../api/profile", () => ({ getProfile }));
beforeEach(async () => { await setLocale("en"); generatePlan.mockReset(); getPlan.mockReset(); getProfile.mockReset(); getProfile.mockResolvedValue(undefined); listRecipes.mockReset(); listCatalogRevisions.mockReset(); applyPlan.mockReset(); previewSwap.mockReset(); exportWeeklyPDF.mockReset(); getCoverage.mockReset(); getShoppingPreview.mockReset(); getShoppingPreview.mockResolvedValue({ lines: [] }); listSupplementSchedules.mockReset(); scheduleAppliesOnLocalDate.mockReset(); listRecipes.mockResolvedValue([]); listCatalogRevisions.mockResolvedValue([]); getCoverage.mockImplementation(({ fromDate, toDate }: { fromDate: string; toDate: string }) => Promise.resolve(mockCoverageDays(fromDate, toDate))); listSupplementSchedules.mockResolvedValue([]); scheduleAppliesOnLocalDate.mockReturnValue(false); generatePlan.mockResolvedValue({ occurrences: [], unresolved: [], currentRevision: 0n }); getPlan.mockImplementation(async (input) => ({ draft: await generatePlan(input), hasPlan: true })); });
import { WeekPage } from "./WeekPage";
import { formatWeekday, mealSlotLabel } from "./weekCopy";

it("requires a fresh, complete checkout estimate after a capped draft changes", async () => {
  const date = localDateString();
  const cap = { amount: "12.50", currency: "USD" };
  const unpricedIngredient = "Lentils";
  const saved: PlanDraft = {
    occurrences: [{ date, slotName: "dinner", recipeId: "old-soup", recipeName: "Saved soup", locked: false, reason: "Saved" }],
    unresolved: [], inputReferences: [], runId: "saved", seed: 1, currentRevision: 4n,
  };
  const proposal: PlanDraft = {
    ...saved,
    occurrences: [{ ...requireArrayItem(saved.occurrences, 0, "saved occurrence"), recipeId: "new-soup", recipeName: "New soup" }],
    checkoutBudget: { ...cap, fromDate: date, toDate: date, status: "within_budget", knownAmount: "10.00" },
  };
  const incompleteProposal: PlanDraft = {
    ...proposal,
    checkoutBudget: { ...cap, fromDate: date, toDate: date, status: "incomplete", unknownItems: [unpricedIngredient] },
  };
  getPlan.mockResolvedValue({ draft: saved, hasPlan: true });
  generatePlan
    .mockResolvedValueOnce(incompleteProposal)
    .mockResolvedValueOnce(proposal)
    .mockResolvedValueOnce({ ...proposal, checkoutBudget: undefined });
  applyPlan.mockResolvedValue({ revision: 5n });
  const user = userEvent.setup();
  renderWithProviders(<WeekPage />);
  const budget = strings.week.checkoutBudget;
  await choosePlanTool(i18n.t(budget.heading), user);
  await user.type(screen.getByLabelText(i18n.t(budget.amount)), cap.amount);
  await user.type(screen.getByLabelText(i18n.t(budget.currency)), "usd");
  await user.click(screen.getByRole("button", { name: i18n.t(budget.draft) }));
  expect(await screen.findByText(i18n.t(budget.incomplete))).toBeInTheDocument();
  expect(screen.getByText(unpricedIngredient)).toBeInTheDocument();
  const save = screen.getByRole("button", { name: i18n.t(strings.week.save) });
  expect(save).toBeDisabled();
  expect(applyPlan).not.toHaveBeenCalled();
  expect(generatePlan).toHaveBeenNthCalledWith(1, expect.objectContaining({ requiredCheckoutBudget: cap }));

  await user.click(screen.getByRole("button", { name: i18n.t(budget.retry) }));
  expect(await screen.findByText(i18n.t(budget.within))).toBeInTheDocument();
  expect(save).toBeEnabled();
  expect(generatePlan).toHaveBeenNthCalledWith(2, expect.objectContaining({ requiredCheckoutBudget: cap }));
  await user.click(screen.getByRole("button", { name: i18n.t(strings.week.lock) }));
  expect(await screen.findByText(i18n.t(budget.reviewAgain))).toBeInTheDocument();
  expect(save).toBeDisabled();

  await user.click(screen.getByRole("button", { name: i18n.t(budget.usePreference) }));
  await waitFor(() => expect(save).toBeEnabled());
  expect(generatePlan).toHaveBeenNthCalledWith(3, expect.objectContaining({ requiredCheckoutBudget: undefined }));
  await user.click(save);
  await waitFor(() => expect(applyPlan).toHaveBeenCalledWith(expect.objectContaining({
    expectedRevision: 4n,
    draft: expect.objectContaining({ checkoutBudget: undefined }),
  })));
});

function nutrient(nutrientId: string, known: string, unit = "g") {
  return { nutrientId, known, unit, complete: true, unresolved: [], sources: [], targets: [] };
}
const proteinAmounts = { planned: "32", secondDay: "34", recorded: "21", expected: "42" };
const proteinText = (amount: string) => `${amount} g`;
function mockCoverageDays(from: string, to: string) {
  const current = new Date(`${from}T12:00:00`);
  const days = [];
  for (let index = 0; index < 7 && localDateString(current) <= to; index++, current.setDate(current.getDate() + 1)) {
    days.push({
      date: localDateString(current), mealIntakes: [],
      planned: { nutrients: [nutrient("protein", index === 1 ? proteinAmounts.secondDay : proteinAmounts.planned)], contributions: [], unresolved: [] },
      recorded: { nutrients: [nutrient("protein", proteinAmounts.recorded)], contributions: [], unresolved: [] },
      expected: { nutrients: [nutrient("protein", proteinAmounts.expected)], contributions: [], unresolved: [] },
    });
  }
  return days;
}

function targetCoverageDays(from: string, to: string, failingProteinDay?: number) {
  return mockCoverageDays(from, to).map((day, index) => ({
    ...day,
    planned: {
      nutrients: [
        { ...nutrient("energy_kcal", "2100", "kcal"), targets: [{ lower: "1900", upper: "2300", status: "pass", reason: "within range", provenance: "fixture", enforcement: "required" }] },
        { ...nutrient("protein", "90"), targets: [{ lower: "80", upper: "unknown", status: index === failingProteinDay ? "fail" : "pass", reason: "fixture target", provenance: "fixture", enforcement: "required" }] },
      ],
      contributions: [],
      unresolved: [],
    },
  }));
}

it("reports every displayed energy and protein target passing only with complete evidence", async () => {
  const firstDate = localDateString();
  getCoverage.mockImplementation(({ fromDate, toDate }: { fromDate: string; toDate: string }) => Promise.resolve(targetCoverageDays(fromDate, toDate)));
  renderWithProviders(<WeekPage />, { routerEntries: [`/week?range=all&start=${firstDate}`] });
  expect(await screen.findByTestId("week-nutrition-summary")).toHaveAttribute("data-priority-targets-fit", "true");
});

it("reports a target miss when any displayed day fails its protein bound", async () => {
  const firstDate = localDateString();
  getCoverage.mockImplementation(({ fromDate, toDate }: { fromDate: string; toDate: string }) => Promise.resolve(targetCoverageDays(fromDate, toDate, 3)));
  renderWithProviders(<WeekPage />, { routerEntries: [`/week?range=all&start=${firstDate}`] });
  expect(await screen.findByTestId("week-nutrition-summary")).toHaveAttribute("data-priority-targets-fit", "false");
});

it("keeps week controls mounted through loading, a failed read, and an empty retry", async () => {
  const user = userEvent.setup();
  const emptyDraft: PlanDraft = { occurrences: [], unresolved: [], inputReferences: [], runId: "week", seed: 0, currentRevision: 4n };
  let failLoad!: (error: Error) => void;
  getPlan.mockResolvedValueOnce({ draft: emptyDraft, hasPlan: true })
    .mockReturnValueOnce(new Promise((_, reject) => { failLoad = reject; }))
    .mockResolvedValueOnce({ draft: emptyDraft, hasPlan: false });
  renderWithProviders(<WeekPage />, { routerEntries: ["/week?start=2026-11-30"] });

  await screen.findByText(i18n.t(strings.week.savedPlan));
  const tabs = screen.getByRole("tablist", { name: i18n.t(strings.week.planView) });
  const next = screen.getByRole("button", { name: i18n.t(strings.week.nextWeek) });
  const days = screen.getByRole("group", { name: i18n.t(strings.week.selectedDay) });
  const panel = screen.getByRole("tabpanel");
  await user.click(next);
  expect(await within(panel).findByText(i18n.t(strings.week.loading))).toBeVisible();
  expect(screen.queryByText(/Draft week|Saved plan/)).not.toBeInTheDocument();
  expect(next).toHaveFocus();

  failLoad(new Error("Plan service unavailable"));
  expect(await within(panel).findByRole("alert")).toHaveTextContent("Plan service unavailable");
  expect(screen.queryByText(i18n.t(strings.week.noSavedMealsHeading))).not.toBeInTheDocument();

  await user.click(within(panel).getByRole("button", { name: i18n.t(strings.errorBoundary.retry) }));
  expect(await within(panel).findByText(i18n.t(strings.week.noSavedMealsHeading))).toBeVisible();
  expect(planDateRange(2)).toEqual({ fromDate: "2026-12-07", toDate: "2026-12-13" });
  expect(screen.getByRole("tablist", { name: i18n.t(strings.week.planView) })).toBe(tabs);
  expect(screen.getByRole("button", { name: i18n.t(strings.week.nextWeek) })).toBe(next);
  expect(screen.getByRole("group", { name: i18n.t(strings.week.selectedDay) })).toBe(days);
});

it("maps the persisted onboarding meal-slot choices across the first generated week", async () => {
  vi.clearAllMocks();
  listRecipes.mockResolvedValue([]);
  getProfile.mockResolvedValue({ draftJson: JSON.stringify({ mealSlots: ["breakfast", "lunch"] }) });
  getPlan.mockResolvedValue({ draft: { occurrences: [], unresolved: [], currentRevision: 0n }, hasPlan: false });
  renderWithProviders(<WeekPage />);
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.week.planMyWeek) }));
  await waitFor(() => expect(generatePlan).toHaveBeenCalledTimes(1));
  const request = generatedPlanRequest(0);
  expect(request.mealSlots).toHaveLength(14);
  expect(new Set((request.mealSlots ?? []).map((slot) => slot.slotName))).toEqual(new Set(["breakfast", "lunch"]));
  expect(getProfile).toHaveBeenCalledWith("w1");
});
it("keeps dinner-only generation when the onboarding draft has no slot selection", async () => {
  vi.clearAllMocks();
  listRecipes.mockResolvedValue([]);
  getProfile.mockResolvedValue({ draftJson: JSON.stringify({ mealSlots: [] }) });
  getPlan.mockResolvedValue({ draft: { occurrences: [], unresolved: [], currentRevision: 0n }, hasPlan: false });
  renderWithProviders(<WeekPage />);
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.week.planMyWeek) }));
  await waitFor(() => expect(generatePlan).toHaveBeenCalledTimes(1));
  const request = generatedPlanRequest(0);
  expect(request.mealSlots).toHaveLength(7);
  expect(new Set((request.mealSlots ?? []).map((slot) => slot.slotName))).toEqual(new Set(["dinner"]));
});
it("opens contextual Explore from an empty week slot with the plan revision", async () => {
  getPlan.mockResolvedValue({ draft: { occurrences: [], unresolved: [], currentRevision: 0n }, hasPlan: false });
  renderWithProviders(<WeekPage />, { routerEntries: ["/week?range=all"] });
  const links = await screen.findAllByRole("link", { name: /Explore (meals|dinner options)/ });
  expect(links[0]).toHaveAttribute("href", expect.stringContaining("/meals/explore?date="));
  expect(links[0]?.getAttribute("href")).toContain("slot=dinner");
  expect(links[0]?.getAttribute("href")).toContain("basePlanRevision=0");
  expect(links[0]?.getAttribute("href")).toContain("expectedRecipeId=");
});
it("shows which locked meal needs review and links to that slot's options", async () => {
  const oatsName = "Cinnamon pear oats";
  const reviewMessage = "This locked meal needs review because its current eligibility changed.";
  const date = localDateString();
  getPlan.mockResolvedValue({ draft: {
    occurrences: [{ date, slotName: "breakfast", mode: "fixed", quantity: "1", recipeId: "oats", recipeName: oatsName, locked: true, reason: "Preserved locked occurrence" }],
    unresolved: [
      { date, slotName: "breakfast", code: "locked_recipe_ineligible", message: reviewMessage, candidateIds: ["oats"] },
      { date, slotName: "lunch", code: "no_eligible_meal", message: "No eligible meal was found without relaxing required rules." },
    ],
    inputReferences: [], runId: "review", seed: 0, currentRevision: 4n,
  }, hasPlan: true });
  renderWithProviders(<WeekPage />);
  expect(await screen.findByText(oatsName)).toBeInTheDocument();
  expect(screen.getByText(i18n.t(strings.week.eligibilityReview))).toBeInTheDocument();
  expect(screen.getByText(reviewMessage)).toBeInTheDocument();
  expect(screen.getByRole("link", { name: i18n.t(strings.week.reviewOptions) })).toHaveAttribute("href", expect.stringContaining("slot=breakfast"));
  expect(screen.getByRole("link", { name: "Explore lunch options" })).toHaveAttribute("href", expect.stringContaining("slot=lunch"));
});
function CurrentSearch() { const { search } = useLocation(); return <output data-testid="current-search">{search}</output>; }
describe("WeekPage", () => { beforeEach(() => { vi.clearAllMocks(); listRecipes.mockResolvedValue([]); getPlan.mockImplementation(async (input) => ({ draft: await generatePlan(input), hasPlan: true })); }); it("renders seven explicit dinner rows from the persisted date range", async () => { const user = userEvent.setup(); getPlan.mockResolvedValue({ draft: { occurrences: [], unresolved: [], currentRevision: 0n }, hasPlan: false }); renderWithProviders(<WeekPage />, { routerEntries: ["/week?range=all"] }); await waitFor(() => expect(screen.getAllByText(i18n.t(strings.week.noMealForDate))).toHaveLength(7)); await user.click(screen.getByRole("button", { name: i18n.t(strings.week.nextWeek) })); await waitFor(() => expect(getPlan).toHaveBeenCalledTimes(2)); expect(generatePlan).not.toHaveBeenCalled(); }); it("links groceries with the exact currently selected week range", async () => { getPlan.mockResolvedValue({ draft: { occurrences: [], unresolved: [], currentRevision: 0n }, hasPlan: false }); renderWithProviders(<WeekPage />, { routerEntries: ["/week?range=all"] }); const link = await screen.findByRole("link", { name: /Review groceries/ }); const request = planDateRange(0); const url = new URL(link.getAttribute("href") ?? "", "http://localhost"); expect(url.pathname).toBe("/groceries"); expect(url.searchParams.get("fromDate")).toBe(request.fromDate); expect(url.searchParams.get("toDate")).toBe(request.toDate); }); it("drafts only after explicit user action when the selected week is empty", async () => { const user = userEvent.setup(); getPlan.mockResolvedValue({ draft: { occurrences: [], unresolved: [], currentRevision: 0n }, hasPlan: false }); generatePlan.mockResolvedValue({ occurrences: [], unresolved: [{ date: "2026-10-03", code: "no_candidate", message: "No eligible meal" }], currentRevision: 0n }); renderWithProviders(<WeekPage />); await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.planMyWeek) })); await waitFor(() => expect(generatePlan).toHaveBeenCalledTimes(1)); }); it("supports explicit lock and skip controls", async () => { const user = userEvent.setup(); const date = localDateString(); generatePlan.mockResolvedValue({ occurrences: [{ date, slotName: "dinner", recipeId: "a", recipeName: "A", locked: false, reason: "Known fit" }], unresolved: [], currentRevision: 1n }); applyPlan.mockResolvedValue({ revision: 2n }); renderWithProviders(<WeekPage />); await waitFor(() => expect(screen.getByRole("button", { name: i18n.t(strings.week.lock) })).toBeInTheDocument()); await user.click(screen.getByRole("button", { name: i18n.t(strings.week.lock) })); expect(screen.getByRole("button", { name: i18n.t(strings.week.unlock) })).toBeInTheDocument(); await user.click(screen.getByRole("button", { name: i18n.t(strings.week.skip) })); expect(screen.getByText(i18n.t(strings.week.openSlot))).toBeInTheDocument(); await user.click(screen.getByRole("button", { name: i18n.t(strings.week.save) })); expect(applyPlan).toHaveBeenCalled(); }); it("previews and applies a scoped swap", async () => { const user = userEvent.setup(); const date = localDateString(); generatePlan.mockResolvedValue({ occurrences: [{ date, slotName: "dinner", recipeId: "a", recipeName: "A", locked: false, reason: "Known fit" }], unresolved: [], currentRevision: 1n }); listRecipes.mockResolvedValue([{ id: "b", name: "B" }]); previewSwap.mockResolvedValue({ revision: 1n, preview: { draft: { occurrences: [{ date, slotName: "dinner", recipeId: "b", recipeName: "B", locked: false, reason: "swapped" }], unresolved: [], inputReferences: [], runId: "seed-0", seed: 0, currentRevision: 1n }, changes: [{ date, slotName: "dinner", beforeName: "A", afterName: "B" }], shoppingChanges: [{ key: "ingredient:rice", after: { key: "ingredient:rice", label: "rice", need: "unknown", stock: "unknown", missing: "unknown", packageCount: "unknown", price: "unknown", sourceRecipeIds: ["b"], checked: false } }] }, affectedDates: [date] }); applyPlan.mockResolvedValue({ revision: 2n }); renderWithProviders(<WeekPage />); await waitFor(() => expect(screen.getByRole("heading", { name: i18n.t(strings.week.heading) })).toBeInTheDocument()); await user.click(screen.getByRole("button", { name: i18n.t(strings.week.swapMeal) })); await user.selectOptions(screen.getByLabelText(i18n.t(strings.week.replacement)), "b"); await user.click(screen.getByRole("button", { name: i18n.t(strings.actions.preview) })); await user.click(await screen.findByText(i18n.t(strings.week.shoppingImpact), { selector: "summary" })); expect(screen.getByRole("region", { name: i18n.t(strings.week.shoppingImpact) })).toHaveTextContent("Added: rice"); expect(screen.getByRole("region", { name: i18n.t(strings.week.shoppingImpact) })).toHaveTextContent("Price: unknown"); await user.click(screen.getByRole("button", { name: i18n.t(strings.week.applySwap) })); await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument()); expect(previewSwap).toHaveBeenCalledWith(expect.objectContaining({ slotName: "dinner" })); expect(applyPlan).toHaveBeenCalled(); }); });

async function choosePlanTool(label: string, user = userEvent.setup()) {
  await user.click(await screen.findByTestId("week-plan-tools"));
  const role = window.innerWidth < 640 ? "button" : "menuitem";
  await user.click(await screen.findByRole(role, { name: label }));
}

it("requires reviewing the full-week impact before an explicit replan save", async () => {
  vi.clearAllMocks();
  listRecipes.mockResolvedValue([]);
  const user = userEvent.setup();
  const previousDate = "2026-10-03";
  getPlan.mockResolvedValue({ draft: { occurrences: [
    { date: previousDate, slotName: "dinner", recipeId: "old", recipeName: "Saved soup", locked: false, reason: "saved" },
    { date: "2026-10-04", slotName: "lunch", recipeId: "old-2", recipeName: "Saved toast", locked: false, reason: "saved" },
  ], unresolved: [], currentRevision: 3n }, hasPlan: true });
  generatePlan.mockResolvedValue({ occurrences: [
    { date: previousDate, slotName: "dinner", recipeId: "new", recipeName: "New rice", locked: false, reason: "generated" },
    { date: "2026-10-04", slotName: "lunch", recipeId: "new-2", recipeName: "New beans", locked: false, reason: "generated" },
  ], unresolved: [
    { date: "2026-10-05", code: "no_candidate", message: "No eligible meal" },
    { date: "2026-10-06", code: "no_candidate", message: "Another date needs review" },
  ], currentRevision: 3n });
  renderWithProviders(<WeekPage />, { routerEntries: ["/week?range=all"] });
  await choosePlanTool(i18n.t(strings.week.replan), user);
  expect(await screen.findByText(/2 meal or lock changes to review/)).toBeInTheDocument();
  await user.click(screen.getByText(i18n.t(strings.week.fullReview)));
  expect(screen.getByText(/Saved soup → New rice/)).toBeInTheDocument();
  expect(screen.getAllByRole("listitem").some((item) => item.textContent.includes("2026-10-05") && item.textContent.includes("No eligible meal"))).toBe(true);
  expect(applyPlan).not.toHaveBeenCalled();
});

it("[REQ:VIS-001] uses the selected Week page title", async () => {
  renderWithProviders(<WeekPage />);
  expect(await screen.findByRole("heading", { level: 1, name: "Your week" })).toBeVisible();
});

it("states when a generated week has no changes to the saved plan", async () => {
  vi.clearAllMocks();
  listRecipes.mockResolvedValue([]);
  getPlan.mockResolvedValue({ draft: { occurrences: [], unresolved: [], currentRevision: 0n }, hasPlan: true });
  renderWithProviders(<WeekPage />);
  expect(await screen.findByRole("heading", { name: i18n.t(strings.week.heading) })).toBeInTheDocument();
  expect(screen.queryByRole("region", { name: i18n.t(strings.week.reviewRegion) })).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: i18n.t(strings.week.save) })).not.toBeInTheDocument();
  await choosePlanTool(i18n.t(strings.week.replan));
  expect(await screen.findByText(i18n.t(strings.week.noPlanChanges))).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: i18n.t(strings.week.save) })).not.toBeInTheDocument();
  await userEvent.click(screen.getByText(i18n.t(strings.week.fullReview)));
  expect(screen.getByText(i18n.t(strings.week.noChanges))).toBeInTheDocument();
});

it("summarizes explicit lock and unlock changes against the saved week", async () => {
  vi.clearAllMocks();
  listRecipes.mockResolvedValue([]);
  const date = new Date();
  date.setHours(0, 0, 0, 0);
  const selectedDate = `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`;
  getPlan.mockResolvedValue({ draft: { occurrences: [{ date: selectedDate, slotName: "dinner", recipeId: "soup", recipeName: "Soup", locked: false, reason: "saved" }], unresolved: [], currentRevision: 1n }, hasPlan: true });
  renderWithProviders(<WeekPage />);
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.week.lock) }));
  await userEvent.click(screen.getByText(i18n.t(strings.week.fullReview)));
  expect(screen.getByText(/Soup \(locked\)/)).toBeInTheDocument();
});

it("labels an explicitly unlocked saved occurrence in the review", async () => {
  vi.clearAllMocks();
  listRecipes.mockResolvedValue([]);
  const date = new Date();
  date.setHours(0, 0, 0, 0);
  const selectedDate = `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`;
  getPlan.mockResolvedValue({ draft: { occurrences: [{ date: selectedDate, slotName: "dinner", recipeId: "soup", recipeName: "Soup", locked: true, reason: "saved" }], unresolved: [], currentRevision: 1n }, hasPlan: true });
  renderWithProviders(<WeekPage />);
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.week.unlock) }));
  await userEvent.click(screen.getByText(i18n.t(strings.week.fullReview)));
  expect(screen.getByText(/Soup \(unlocked\)/)).toBeInTheDocument();
});

it("reviews newly added open slots without pretending they contain a recipe", async () => {
  vi.clearAllMocks();
  listRecipes.mockResolvedValue([]);
  getPlan.mockResolvedValue({ draft: { occurrences: [], unresolved: [], currentRevision: 1n }, hasPlan: true });
  generatePlan.mockResolvedValue({ occurrences: [{ date: "2026-10-03", slotName: "snack", recipeId: "", recipeName: "", locked: false, reason: "open" }], unresolved: [], currentRevision: 1n });
  renderWithProviders(<WeekPage />);
  await choosePlanTool(i18n.t(strings.week.replan));
  await userEvent.click(screen.getByText(i18n.t(strings.week.fullReview)));
  expect(screen.getByText(/2026-10-03 · snack: added open slot/)).toBeInTheDocument();
});

it("describes an open slot changing modes without inventing a recipe name", async () => {
  vi.clearAllMocks();
  listRecipes.mockResolvedValue([]);
  getPlan.mockResolvedValue({ draft: { occurrences: [{ date: "2026-10-03", slotName: "snack", mode: "open", recipeId: "", recipeName: "", locked: false, reason: "saved open slot" }], unresolved: [], currentRevision: 1n }, hasPlan: true });
  generatePlan.mockResolvedValue({ occurrences: [{ date: "2026-10-03", slotName: "snack", mode: "social", recipeId: "", recipeName: "", locked: false, reason: "social" }], unresolved: [], currentRevision: 1n });
  renderWithProviders(<WeekPage />);
  await choosePlanTool(i18n.t(strings.week.replan));
  await userEvent.click(screen.getByText(i18n.t(strings.week.fullReview)));
  expect(screen.getByText(/2026-10-03 · snack: open slot → social meal/)).toBeInTheDocument();
});

it("replans all persisted slots while carrying open and locked identity forward", async () => {
  vi.clearAllMocks();
  listRecipes.mockResolvedValue([]);
  const date = new Date();
  date.setHours(0, 0, 0, 0);
  const selectedDate = `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`;
  getPlan.mockResolvedValue({ draft: { occurrences: [
    { date: selectedDate, slotName: "breakfast", mode: "fixed", quantity: "1", recipeId: "locked-id", recipeName: "Fixed breakfast", locked: true, reason: "owner lock" },
    { date: selectedDate, slotName: "dinner", mode: "open", quantity: "2", recipeId: "", recipeName: "", locked: false, reason: "open by owner" },
  ], unresolved: [], currentRevision: 5n }, hasPlan: true });
  generatePlan.mockResolvedValue({ occurrences: [], unresolved: [], currentRevision: 5n });
  renderWithProviders(<WeekPage />);
  await choosePlanTool(i18n.t(strings.week.replan));
  await waitFor(() => expect(generatePlan).toHaveBeenCalledTimes(1));
  const request = generatedPlanRequest(0);
  expect(request.mealSlots).toContainEqual({ date: selectedDate, slotName: "breakfast", mode: "fixed", quantity: "1", lockedRecipeId: "locked-id" });
  expect(request.mealSlots).toContainEqual({ date: selectedDate, slotName: "dinner", mode: "open", quantity: "2", lockedRecipeId: "" });
});

it("[REQ:WEEK-001] renders every saved slot for a date instead of collapsing the week to dinner", async () => {
  vi.clearAllMocks();
  listRecipes.mockResolvedValue([]);
  const breakfastRecipe = "Oats";
  const dinnerRecipe = "Soup";
  const date = new Date();
  date.setHours(0, 0, 0, 0);
  const selectedDate = `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`;
  getPlan.mockResolvedValue({ draft: { occurrences: [
    { date: selectedDate, slotName: "breakfast", recipeId: "b", recipeName: breakfastRecipe, locked: true, reason: "locked" },
    { date: selectedDate, slotName: "dinner", recipeId: "d", recipeName: dinnerRecipe, locked: false, reason: "planned" },
  ], unresolved: [], currentRevision: 2n }, hasPlan: true });
  renderWithProviders(<WeekPage />);
  expect(await screen.findByText(breakfastRecipe)).toBeInTheDocument();
  expect(screen.getByText(dinnerRecipe)).toBeInTheDocument();
  expect(screen.getByText(i18n.t(strings.week.breakfast))).toBeInTheDocument();
});

it("separates planned and recorded nutrition and supports a one-day agenda", async () => {
  vi.clearAllMocks();
  listRecipes.mockResolvedValue([]);
  let today = "";
  getPlan.mockImplementation((input: { fromDate: string }) => {
    today = input.fromDate;
    const occurrences = Array.from({ length: 7 }, (_, index) => {
      const day = new Date(`${today}T12:00:00`);
      day.setDate(day.getDate() + index);
      const dayString = localDateString(day);
      return { date: dayString, slotName: index === 1 ? "lunch" : "dinner", recipeId: index === 1 ? "r2" : "r1", recipeName: index === 1 ? "Bean soup" : "Lentil bowl", locked: false, reason: "planned" };
    });
    return Promise.resolve({ draft: { occurrences, unresolved: [], currentRevision: 1n }, hasPlan: true });
  });
  const firstDate = localDateString();
  renderWithProviders(<WeekPage />, { routerEntries: [`/week?range=all&start=${firstDate}&date=${firstDate}`] });
  const user = userEvent.setup();
  await user.click(await screen.findByRole("tab", { name: i18n.t(strings.week.nutritionView) }));
  expect(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.planned) })).toHaveAttribute("aria-pressed", "true");
  const bounds = within(await screen.findByRole("complementary", { name: i18n.t(strings.weekNutritionDay.bounds) }));
  const weeklyScopes = bounds.getByText(i18n.t(strings.week.dailyScopes)).closest("details");
  expect(weeklyScopes).not.toHaveAttribute("open");
  expect(await bounds.findAllByText(proteinText(proteinAmounts.planned))).toHaveLength(6);
  expect(screen.queryByText(proteinText(proteinAmounts.recorded))).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.recorded) }));
  expect(screen.getAllByText(proteinText(proteinAmounts.recorded))).toHaveLength(7);
  expect(screen.queryByText(proteinText(proteinAmounts.planned))).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.expected) }));
  expect(screen.getAllByText(proteinText(proteinAmounts.expected))).toHaveLength(7);
  await user.click(screen.getByRole("button", { name: i18n.t(strings.week.singleDay) }));
  const daySelect = screen.getByRole("group", { name: i18n.t(strings.week.selectedDay) });
  await user.click(requireArrayItem(within(daySelect).getAllByRole("button"), 1, "second day"));
  expect(screen.getByText(proteinText(proteinAmounts.expected))).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.planned) }));
  expect(screen.getByText(proteinText(proteinAmounts.secondDay))).toBeInTheDocument();
  expect(screen.queryByText(proteinText(proteinAmounts.recorded))).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.recorded) }));
  expect(screen.getAllByText(proteinText(proteinAmounts.recorded))).toHaveLength(1);
});

it("shows a confirmed supplement schedule as expected without recording or changing its dose", async () => {
  vi.clearAllMocks();
  listRecipes.mockResolvedValue([]);
  getPlan.mockResolvedValue({ draft: { occurrences: [], unresolved: [], currentRevision: 1n }, hasPlan: true });
  const vitaminDose = "25";
  const vitaminDoseDisplay = `${vitaminDose} µg`;
  getCoverage.mockImplementation(({ fromDate, toDate }: { fromDate: string; toDate: string }) =>
    Promise.resolve(mockCoverageDays(fromDate, toDate).map((day) => ({
      ...day,
      expected: { nutrients: [nutrient("vitamin_d", vitaminDose, "ug")], contributions: [], unresolved: [] },
    }))),
  );
  renderWithProviders(<WeekPage />);
  await userEvent.click(await screen.findByRole("tab", { name: i18n.t(strings.week.nutritionView) }));
  await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.expected) }));
  await userEvent.click(await screen.findByText(i18n.t(strings.nutritionPage.moreNutrients)));
  expect(screen.getByText(vitaminDoseDisplay)).toBeVisible();
  expect(screen.getByText(i18n.t(strings.nutritionPage.expectedDescription))).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.recorded) }));
  expect(screen.queryByText(vitaminDoseDisplay)).not.toBeInTheDocument();
});

it("names the remaining portion when expected nutrition combines intake and the matching current plan", async () => {
  const date = localDateString();
  getPlan.mockResolvedValue({ draft: { occurrences: [{
    date, slotName: "dinner", recipeId: "bowl", recipeRevision: 2, recipeName: "Example bowl", quantity: "1",
  }], unresolved: [], currentRevision: 1n }, hasPlan: true });
  getCoverage.mockImplementation(({ fromDate, toDate }: { fromDate: string; toDate: string }) =>
    Promise.resolve(mockCoverageDays(fromDate, toDate).map((day) => day.date === date ? {
      ...day, mealIntakes: [{ slotName: "dinner", recipeId: "bowl", recipeRevision: 2n, quantity: "0.5", remainingQuantity: "0.25" }],
    } : day)),
  );
  renderWithProviders(<WeekPage />, { routerEntries: [`/week?view=nutrition&range=day&date=${date}`] });
  const user = userEvent.setup();
  const meals = within(await screen.findByRole("list", { name: i18n.t(strings.weekNutritionDay.timeline) }));
  const remaining = i18n.t(strings.today.intake.remaining, { amount: "0.25" });
  expect(meals.getByText(i18n.t(strings.weekNutritionDay.recordedPortions, { amount: "0.5" }))).toBeVisible();
  expect(meals.queryByText(remaining)).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.expected) }));
  expect(meals.getByText(remaining)).toBeVisible();
  await user.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.recorded) }));
  expect(meals.queryByText(remaining)).not.toBeInTheDocument();
});

it("shows named prep allocations, a dated snack action, and an explicit supplement state in Nutrition", async () => {
  const monday = "2026-10-05";
  const tuesday = "2026-10-06";
  const meal = { recipeId: "tofu", recipeRevision: 1, recipeName: "Sesame tofu bowl", quantity: "2", locked: false, reason: "" };
  getPlan.mockResolvedValue({ hasPlan: true, draft: {
    currentRevision: 1n, unresolved: [],
    occurrences: [
      { ...meal, date: monday, slotName: "dinner" },
      { ...meal, date: tuesday, slotName: "lunch", leftoverSourceDate: monday, leftoverSourceSlot: "dinner" },
    ],
    prep: { days: [{ date: monday, meals: [{ ...meal, revision: 1, slotName: "dinner", portions: "2", batchYield: "4", laterUses: [{ date: tuesday, slotName: "lunch" }] }] }] },
  } });
  renderWithProviders(<WeekPage />, { routerEntries: [`/week?view=nutrition&range=day&start=${monday}&date=${monday}`] });
  const copy = strings.weekNutritionDay;
  const timeline = within(await screen.findByRole("list", { name: i18n.t(copy.timeline) }));
  const dinner = timeline.getByText(meal.recipeName).closest("li");
  expect(dinner).toHaveTextContent(i18n.t(copy.namedPortions, { amount: 2, meal: "Monday dinner" }));
  expect(dinner).toHaveTextContent(i18n.t(copy.namedPortions, { amount: 2, meal: "Tuesday lunch" }));
  expect(timeline.getByText(i18n.t(copy.snacks))).toBeVisible();
  expect(timeline.getByRole("link", { name: i18n.t(copy.addSnack) })).toHaveAttribute("href", `/meals/explore?date=${monday}&slot=snack&basePlanRevision=1&expectedRecipeId=&workspace=w1`);
  expect(timeline.getByRole("link", { name: i18n.t(copy.addRoutine) })).toHaveAttribute("href", "/nutrition?workspace=w1#nutrition-routine");
  expect(timeline.getByText(i18n.t(copy.noSupplements))).toBeVisible();
  expect(timeline.getByRole("link", { name: i18n.t(copy.supplementSchedules) })).toHaveAttribute("href", "/nutrition?workspace=w1#nutrition-supplements");
});

it("[REQ:WEEK-003] keeps the same saved week revision and its unknowns connected across Meals, Nutrition, and Time & cost", async () => {
  const monday = "2026-10-05";
  const tuesday = "2026-10-06";
  const bowl = { recipeId: "tofu", recipeRevision: 1, recipeName: "Sesame tofu bowl", quantity: "2", locked: false, reason: "Saved" };
  const saved: PlanDraft = {
    currentRevision: 7n,
    runId: "saved-week-7",
    seed: 14,
    inputReferences: [],
    unresolved: [],
    occurrences: [
      { ...bowl, date: monday, slotName: "dinner" },
      { ...bowl, date: tuesday, slotName: "lunch", leftoverSourceDate: monday, leftoverSourceSlot: "dinner" },
    ],
    prep: { activeMinutes: 14, elapsedMinutes: 35, separateActiveMinutes: 40, savingsMinutes: 26, unknownMeals: 0, days: [
      { date: monday, activeMinutes: 12, elapsedMinutes: 30, separateActiveMinutes: 20, meals: [
        { recipeId: "tofu", revision: 1, recipeName: bowl.recipeName, methodId: "stovetop", portions: "2", slotName: "dinner", batchYield: "4", laterUses: [{ date: tuesday, slotName: "lunch" }] },
      ] },
      { date: tuesday, activeMinutes: 2, elapsedMinutes: 5, separateActiveMinutes: 20, meals: [
        { recipeId: "tofu", revision: 1, recipeName: bowl.recipeName, methodId: "stovetop", portions: "2", slotName: "lunch", leftoverFrom: { date: monday, slotName: "dinner" } },
      ] },
    ] },
  };
  getPlan.mockResolvedValue({ draft: saved, hasPlan: true });
  getCoverage.mockImplementation(({ fromDate, toDate }: { fromDate: string; toDate: string }) =>
    Promise.resolve(mockCoverageDays(fromDate, toDate).map((day) => day.date === monday ? {
      ...day,
      planned: { nutrients: [nutrient("protein", "40"), { ...nutrient("sodium", "unknown", "mg"), complete: false }], contributions: [], unresolved: [] },
    } : day)),
  );
  getShoppingPreview.mockResolvedValue({ lines: [
    { portionCost: "5.25 USD", checkoutTotal: "6 USD", actualSpend: "unknown" },
    { portionCost: "unknown", checkoutTotal: "unknown", actualSpend: "unknown" },
  ] });

  renderWithProviders(<WeekPage />, { routerEntries: [`/week?view=meals&range=all&start=${monday}&date=${monday}`] });
  const user = userEvent.setup();
  expect(await screen.findAllByText(bowl.recipeName)).not.toHaveLength(0);
  expect(screen.getByText(/Saved plan/)).toBeInTheDocument();

  await user.click(screen.getByRole("tab", { name: i18n.t(strings.week.nutritionView) }));
  expect(await screen.findByRole("list", { name: i18n.t(strings.weekNutritionDay.timeline) })).toHaveTextContent(bowl.recipeName);
  expect(screen.getByText(proteinText("40"))).toBeVisible();
  await user.click(await screen.findByText(i18n.t(strings.nutritionPage.moreNutrients)));
  expect(screen.getByText(i18n.t(strings.nutritionPage.names.sodium))).toBeVisible();
  expect(screen.getAllByText(i18n.t(strings.nutritionPage.unknown))).not.toHaveLength(0);
  expect(screen.getByText(i18n.t(strings.weekNutritionDay.noIntake))).toBeVisible();

  await user.click(screen.getByRole("tab", { name: i18n.t(strings.week.timeCost) }));
  expect(await screen.findByRole("list", { name: i18n.t(strings.weekPrep.dailyCoverage) })).toHaveTextContent(bowl.recipeName);
  const workload = requireHTMLElement(screen.getByRole("heading", { name: i18n.t(strings.weekPrep.workload) }).closest(".week-prep-metrics"), "week prep metrics");
  expect(workload).toHaveTextContent("14");
  expect(workload).toHaveTextContent("35");
  expect(workload).toHaveTextContent("26");
  expect(await screen.findByText(/USD.*5\.25.*1 of 2 lines/)).toBeVisible();
  const costs = requireHTMLElement(screen.getByRole("heading", { name: i18n.t(strings.weekPrep.checkoutAndPortionCost) }).parentElement, "week cost summary");
  expect(costs).toHaveTextContent(/USD 6\.00 · 1 of 2 lines/);
  expect(costs).toHaveTextContent(/Unknown · 0 of 2 lines/);
  expect(getShoppingPreview).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", expectedRevision: 7n, fromDate: monday, toDate: "2026-10-11" }));
  expect(getPlan.mock.calls.every(([request]) => request.workspaceId === "w1")).toBe(true);
});

it.each([390, 1440])("orders selected-day nutrition controls and summary for the %i px layout", async (width) => {
  const previousWidth = window.innerWidth;
  Object.defineProperty(window, "innerWidth", { configurable: true, value: width });
  try {
    const date = "2026-10-05";
    const recipeName = "Saved bowl";
    getPlan.mockResolvedValue({ draft: { occurrences: [{ date, slotName: "dinner", recipeId: "bowl", recipeName, quantity: "1" }], unresolved: [], currentRevision: 7n }, hasPlan: true });
    renderWithProviders(<WeekPage />, { routerEntries: [`/week?view=nutrition&range=day&start=${date}&date=${date}`] });

    const strip = await screen.findByRole("group", { name: i18n.t(strings.week.selectedDay) });
    const scopes = screen.getByRole("group", { name: i18n.t(strings.nutritionPage.scopeSelector) });
    const chronology = within(screen.getByRole("list", { name: i18n.t(strings.weekNutritionDay.timeline) })).getByText(recipeName).closest(".week-nutrition-chronology");
    const layout = requireHTMLElement(screen.getByRole("heading", { name: i18n.t(strings.weekNutritionDay.bounds) }).closest(".week-nutrition-layout"), "week nutrition layout");
    const [chronologyColumn, nutritionColumn] = Array.from(layout.children);
    expect(chronologyColumn).toBe(chronology);
    expect(nutritionColumn).toBe(screen.getByRole("complementary", { name: i18n.t(strings.weekNutritionDay.bounds) }));
    expect(within(requireHTMLElement(nutritionColumn ?? null, "nutrition summary column")).getByRole("heading", { name: i18n.t(strings.weekNutritionDay.noIntakeHeading) })).toBeVisible();
    if (width < 640) {
      const glance = await screen.findByRole("region", { name: i18n.t(strings.weekNutritionDay.knownSoFar) });
      expect(glance).toHaveTextContent(proteinText(proteinAmounts.planned));
      expect(glance.compareDocumentPosition(layout) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
      expect(screen.getAllByText(proteinText(proteinAmounts.planned))).toHaveLength(1);
      expect(strip.compareDocumentPosition(scopes) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    } else {
      expect(screen.queryByRole("region", { name: i18n.t(strings.weekNutritionDay.knownSoFar) })).not.toBeInTheDocument();
      expect(within(requireHTMLElement(nutritionColumn ?? null, "nutrition summary column")).getByText(proteinText(proteinAmounts.planned))).toBeVisible();
      expect(strip.compareDocumentPosition(scopes) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    }
  } finally {
    Object.defineProperty(window, "innerWidth", { configurable: true, value: previousWidth });
  }
});

it("[REQ:WEEK-002] [REQ:UX-003] defaults compact screens to a selected-day agenda and labels the full-day scope", async () => {
  const previousWidth = window.innerWidth;
  Object.defineProperty(window, "innerWidth", { configurable: true, value: 390 });
  const savedRecipe = "Saved dinner";
  const date = localDateString(new Date());
  getPlan.mockResolvedValue({ draft: { occurrences: [{ date, slotName: "dinner", recipeId: "meal", recipeName: savedRecipe, locked: false, reason: "Persisted" }], unresolved: [], currentRevision: 1n }, hasPlan: true });
  renderWithProviders(<WeekPage />);
  expect(await screen.findByRole("button", { name: i18n.t(strings.week.allWeek) })).toBeVisible();
  expect(screen.getByText(i18n.t(strings.week.fullDay))).toBeInTheDocument();
  expect(screen.getByText(savedRecipe)).toBeInTheDocument();
  expect(screen.getByRole("list", { name: i18n.t(strings.week.agenda) })).toBeInTheDocument();
  Object.defineProperty(window, "innerWidth", { configurable: true, value: previousWidth });
});

it("puts phone meals ahead of optional planning tools and keeps each meal's actions available", async () => {
  const previousWidth = window.innerWidth;
  Object.defineProperty(window, "innerWidth", { configurable: true, value: 390 });
  const date = localDateString(new Date());
  const savedRecipe = "Saved dinner";
  getPlan.mockResolvedValue({ draft: { occurrences: [{ date, slotName: "dinner", recipeId: "meal", recipeName: savedRecipe, locked: false, reason: "Persisted" }], unresolved: [], currentRevision: 1n }, hasPlan: true });
  const user = userEvent.setup();
  try {
    renderWithProviders(<WeekPage />);
    const agenda = await screen.findByRole("list", { name: i18n.t(strings.week.agenda) });
    const trigger = screen.getByRole("button", { name: i18n.t(strings.week.planTools) });
    expect(screen.queryByText(i18n.t(strings.week.checkoutBudget.heading))).not.toBeInTheDocument();
    expect(trigger).toHaveAttribute("data-rcl-icon-button");
    await user.click(trigger);
    const tools = within(screen.getByRole("dialog", { name: i18n.t(strings.week.planTools) }));
    expect(tools.getByRole("button", { name: i18n.t(strings.week.checkoutBudget.heading) })).toBeVisible();
    await user.click(tools.getByRole("button", { name: i18n.t(strings.week.download) }));
    const formats = within(screen.getByRole("dialog", { name: i18n.t(strings.week.download) }));
    expect(formats.getByRole("button", { name: i18n.t(strings.recipe.a4) })).toBeVisible();
    const back = formats.getByRole("button", { name: i18n.t(strings.week.backToPlanTools) });
    expect(back).toHaveFocus();
    expect(back).toHaveAttribute("data-rcl-icon-button");
    expect(back).toHaveTextContent(/^$/);
    expect(back.closest("header")).toContainElement(formats.getByRole("heading"));
    expect(formats.queryByTestId("overlays.bottom-sheet.close")).not.toBeInTheDocument();
    await user.click(formats.getByRole("button", { name: i18n.t(strings.week.backToPlanTools) }));
    expect(screen.getByRole("dialog", { name: i18n.t(strings.week.planTools) })).toBeVisible();
    await user.keyboard("{Escape}");
    await waitFor(() => expect(trigger).toHaveFocus());
    expect(within(agenda).queryByText(i18n.t(strings.week.noSupplements))).not.toBeInTheDocument();

    await user.click(within(agenda).getByText(savedRecipe));
    expect(within(agenda).getByRole("button", { name: i18n.t(strings.week.swapMeal) })).toBeVisible();
    expect(within(agenda).getByRole("button", { name: i18n.t(strings.week.lock) })).toBeVisible();
  } finally {
    Object.defineProperty(window, "innerWidth", { configurable: true, value: previousWidth });
  }
});

describe("Week swap dialog keyboard behavior", () => { beforeEach(() => { vi.clearAllMocks(); listRecipes.mockResolvedValue([{ id: "b", name: "B" }]); }); it("focuses the dialog and restores the trigger on Escape", async () => { const user = userEvent.setup(); const date = localDateString(); generatePlan.mockResolvedValue({ occurrences: [{ date, slotName: "dinner", recipeId: "a", recipeName: "A", locked: false, reason: "Known fit" }], unresolved: [], currentRevision: 1n }); renderWithProviders(<WeekPage />); await waitFor(() => expect(screen.getByRole("button", { name: i18n.t(strings.week.swapMeal) })).toBeInTheDocument()); const trigger = screen.getByRole("button", { name: i18n.t(strings.week.swapMeal) }); await user.click(trigger); expect(screen.getByLabelText(i18n.t(strings.week.replacement))).toHaveFocus(); await user.keyboard("{Escape}"); expect(screen.queryByRole("dialog")).not.toBeInTheDocument(); expect(trigger).toHaveFocus(); }); });

it("shows a drafting failure while the selected week is empty", async () => { getPlan.mockResolvedValue({ draft: { occurrences: [], unresolved: [], currentRevision: 0n }, hasPlan: false }); generatePlan.mockRejectedValue(new Error("no eligible meals")); renderWithProviders(<WeekPage />); await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.week.planMyWeek) })); expect(await screen.findByRole("alert")).toHaveTextContent("no eligible meals"); });
it("states when a swap does not add or remove shopping lines", async () => {
  const originalRecipe = "A";
  const date = localDateString();
  getPlan.mockResolvedValue({ draft: { occurrences: [{ date, slotName: "dinner", recipeId: "a", recipeName: originalRecipe, locked: false, reason: "saved" }], unresolved: [], currentRevision: 1n }, hasPlan: true });
  listRecipes.mockResolvedValue([{ id: "b", name: "B" }]);
  previewSwap.mockResolvedValue({ revision: 1n, preview: { draft: { occurrences: [{ date, slotName: "dinner", recipeId: "b", recipeName: "B", locked: false, reason: "swap" }], unresolved: [], inputReferences: [], runId: "seed-0", seed: 0, currentRevision: 1n }, changes: [{ date, slotName: "dinner", beforeName: originalRecipe, afterName: "B" }], shoppingChanges: [] }, affectedDates: [date] });
  renderWithProviders(<WeekPage />);
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.swapMeal) }));
  await user.selectOptions(screen.getByLabelText(i18n.t(strings.week.replacement)), "b");
  await user.click(screen.getByRole("button", { name: i18n.t(strings.actions.preview) }));
  expect(await screen.findByText(i18n.t(strings.week.singleSlotImpact))).toBeInTheDocument();
  expect(screen.getByRole("region", { name: i18n.t(strings.week.currentAndProposed) })).toHaveTextContent("Current");
  expect(screen.getByRole("region", { name: i18n.t(strings.week.currentAndProposed) })).toHaveTextContent("A");
  expect(screen.getByRole("region", { name: i18n.t(strings.week.currentAndProposed) })).toHaveTextContent("B");
  expect(screen.getByRole("region", { name: i18n.t(strings.week.currentAndProposed) })).toHaveTextContent("Not applied");
  expect(screen.queryByRole("region", { name: i18n.t(strings.week.shoppingImpact) })).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: i18n.t(strings.actions.confirmSwap) })).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: i18n.t(strings.actions.keepPlan) }));
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(applyPlan).not.toHaveBeenCalled();
  expect(screen.getByText(originalRecipe)).toBeInTheDocument();
});
it("requires review of unchanged later occurrences of the same recipe", async () => {
  const date = localDateString();
  const later = localDateString(new Date(Date.now() + 2 * 86400000));
  getPlan.mockResolvedValue({ draft: { occurrences: [{ date, slotName: "dinner", recipeId: "a", recipeName: "A", locked: false, reason: "saved" }, { date: later, slotName: "lunch", recipeId: "a", recipeName: "A", locked: false, reason: "saved" }], unresolved: [], currentRevision: 1n }, hasPlan: true });
  listRecipes.mockResolvedValue([{ id: "b", name: "B" }]);
  previewSwap.mockResolvedValue({ revision: 1n, preview: { draft: { occurrences: [{ date, slotName: "dinner", recipeId: "b", recipeName: "B", locked: false, reason: "swap" }, { date: later, slotName: "lunch", recipeId: "a", recipeName: "A", locked: false, reason: "saved" }], unresolved: [], inputReferences: [], runId: "seed-0", seed: 0, currentRevision: 1n }, changes: [{ date, slotName: "dinner", beforeName: "A", afterName: "B" }], relatedOccurrences: [{ date: later, slotName: "lunch", recipeRevision: 3, recipeName: "A", locked: false }], preparedBatchImpacts: [{ batchId: "batch-a", recipeId: "a", recipeName: "A", recipeRevision: 3, available: "2", unit: "servings" }], shoppingChanges: [] }, affectedDates: [date] });
  renderWithProviders(<WeekPage />);
  const user = userEvent.setup();
  await user.click(requireArrayItem(await screen.findAllByRole("button", { name: i18n.t(strings.week.swapMeal) }), 0, "swap meal button"));
  await user.selectOptions(screen.getByLabelText(i18n.t(strings.week.replacement)), "b");
  await user.click(screen.getByRole("button", { name: i18n.t(strings.actions.preview) }));
  await user.click(await screen.findByText(i18n.t(strings.week.moreSwapImpact), { selector: "summary" }));
  const impact = screen.getByRole("region", { name: i18n.t(strings.week.reviewScope) });
  expect(impact).toHaveTextContent("Later uses to review");
  expect(impact).toHaveTextContent(`${later} · lunch: A`);
  expect(impact).toHaveTextContent("revision 3");
  expect(impact).toHaveTextContent("These slots use the original recipe");
  expect(impact).toHaveTextContent("Prepared portions to review");
  expect(impact).toHaveTextContent("A · revision 3 · batch batch-a: 2 servings available");
  expect(impact).toHaveTextContent("does not allocate or consume a batch");
  expect(screen.getByRole("button", { name: i18n.t(strings.week.applySwap) })).toBeInTheDocument();
  expect(applyPlan).not.toHaveBeenCalled();
});
it("requires a wide review when only prepared batch portions add an impact", async () => {
  const date = localDateString();
  applyPlan.mockClear();
  getPlan.mockResolvedValue({ draft: { occurrences: [{ date, slotName: "dinner", recipeId: "a", recipeName: "A", locked: false, reason: "saved" }], unresolved: [], currentRevision: 1n }, hasPlan: true });
  listRecipes.mockResolvedValue([{ id: "b", name: "B" }]);
  previewSwap.mockResolvedValue({ revision: 1n, preview: { draft: { occurrences: [{ date, slotName: "dinner", recipeId: "b", recipeName: "B", locked: false, reason: "swap" }], unresolved: [], inputReferences: [], runId: "seed-0", seed: 0, currentRevision: 1n }, changes: [{ date, slotName: "dinner", beforeName: "A", afterName: "B" }], preparedBatchImpacts: [{ batchId: "batch-a", recipeId: "a", recipeName: "A", recipeRevision: 2, available: "3", unit: "servings" }], shoppingChanges: [] }, affectedDates: [date] });
  renderWithProviders(<WeekPage />);
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.swapMeal) }));
  await user.selectOptions(screen.getByLabelText(i18n.t(strings.week.replacement)), "b");
  await user.click(screen.getByRole("button", { name: i18n.t(strings.actions.preview) }));
  await user.click(await screen.findByText(i18n.t(strings.week.moreSwapImpact), { selector: "summary" }));
  const impact = screen.getByRole("region", { name: i18n.t(strings.week.reviewScope) });
  expect(impact).toHaveTextContent("A · revision 2 · batch batch-a: 3 servings available");
  expect(screen.getByRole("button", { name: i18n.t(strings.week.applySwap) })).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: i18n.t(strings.actions.confirmSwap) })).not.toBeInTheDocument();
  expect(applyPlan).not.toHaveBeenCalled();
});
it("reports a stale save for the selected local day instead of claiming the week was saved", async () => {
  const date = localDateString(new Date());
  getPlan.mockResolvedValue({ draft: { occurrences: [{ date, slotName: "dinner", recipeId: "r1", recipeName: "Bowl", locked: false, reason: "Known fit" }], unresolved: [], currentRevision: 4n }, hasPlan: true });
  applyPlan.mockRejectedValue(new Error("plan changed elsewhere"));
  renderWithProviders(<WeekPage />);
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.week.lock) }));
  await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.week.save) }));
  expect(await screen.findByRole("alert")).toHaveTextContent("plan changed elsewhere");
  expect(screen.queryByText(/Week saved/)).not.toBeInTheDocument();
});
it("keeps an ordinary save failure separate from stale recovery", async () => {
  const date = localDateString(new Date());
  getPlan.mockResolvedValue({ draft: { occurrences: [{ date, slotName: "dinner", recipeId: "dinner", recipeName: "Dinner", locked: false, reason: "Saved" }], unresolved: [], currentRevision: 2n }, hasPlan: true });
  applyPlan.mockRejectedValue(new Error("storage unavailable"));
  renderWithProviders(<WeekPage />);
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.week.lock) }));
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.week.save) }));
  expect(await screen.findByRole("alert")).toHaveTextContent("storage unavailable");
  expect(screen.queryByRole("region", { name: i18n.t(strings.week.staleRegion) })).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: i18n.t(strings.week.save) })).toBeEnabled();
});
it("shows a safe page error when the saved week cannot be loaded", async () => { getPlan.mockRejectedValue("offline"); renderWithProviders(<WeekPage />); expect(await screen.findByRole("alert")).toHaveTextContent("Unable to load this week."); expect(screen.queryByRole("list", { name: i18n.t(strings.week.agenda) })).not.toBeInTheDocument(); });
it("keeps the draft and reports failure when stale review cannot load the latest week", async () => {
  const recipeName = "Bowl";
  const date = localDateString(new Date());
  getPlan.mockResolvedValueOnce({ draft: { occurrences: [{ date, slotName: "dinner", recipeId: "bowl", recipeName: recipeName, locked: false, reason: "Saved" }], unresolved: [], currentRevision: 4n }, hasPlan: true }).mockRejectedValueOnce(new Error("latest revision unavailable"));
  applyPlan.mockRejectedValueOnce(new Error("plan changed elsewhere"));
  const user = userEvent.setup();
  renderWithProviders(<WeekPage />);
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.lock) }));
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.save) }));
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.reviewLatest) }));
  expect(await screen.findByRole("alert")).toHaveTextContent("latest revision unavailable");
  expect(screen.getByText(recipeName)).toBeInTheDocument();
});
it("reviews and rebases non-overlapping local and current-week changes after a stale save", async () => {
  const date = localDateString(new Date());
  const baseline: PlanDraft = { occurrences: [
    { date, slotName: "dinner", recipeId: "d1", recipeName: "Dinner", locked: false, reason: "Saved" },
    { date, slotName: "lunch", recipeId: "l1", recipeName: "Old lunch", locked: false, reason: "Saved" },
  ], unresolved: [], inputReferences: [], runId: "baseline", seed: 1, currentRevision: 4n };
  const latest: PlanDraft = { ...baseline, occurrences: [requireArrayItem(baseline.occurrences, 0, "baseline dinner"), { ...requireArrayItem(baseline.occurrences, 1, "baseline lunch"), recipeId: "l2", recipeName: "New lunch" }], currentRevision: 5n };
  getPlan.mockResolvedValueOnce({ draft: baseline, hasPlan: true }).mockResolvedValueOnce({ draft: latest, hasPlan: true });
  applyPlan.mockRejectedValueOnce(new Error("plan changed elsewhere")).mockResolvedValueOnce({ revision: 6n });
  renderWithProviders(<WeekPage />);
  const user = userEvent.setup();
  const dinnerCard = (await screen.findByText(requireArrayItem(baseline.occurrences, 0, "baseline dinner").recipeName, { exact: true })).closest("article");
  if (!dinnerCard) throw new Error("Dinner card is missing");
  await user.click(within(dinnerCard).getByRole("button", { name: i18n.t(strings.week.lock) }));
  await user.click(screen.getByRole("button", { name: i18n.t(strings.week.save) }));
  expect(await screen.findByRole("alert")).toHaveTextContent("plan changed elsewhere");
  await user.click(screen.getByRole("button", { name: i18n.t(strings.week.reviewLatest) }));
  expect(await screen.findByText(new RegExp(`${date} · lunch: Old lunch → New lunch`))).toBeInTheDocument();
  const staleReview = screen.getByRole("region", { name: i18n.t(strings.week.staleRegion) });
  expect(within(staleReview).getByRole("heading", { level: 1, name: "Your draft is still here" })).toBeInTheDocument();
  expect(staleReview).toHaveTextContent("Plan changed while you were reviewing");
  expect(staleReview).toHaveTextContent("Keep the change you were considering");
  expect(staleReview).toHaveTextContent("Review only what changed");
  await user.click(screen.getByRole("button", { name: i18n.t(strings.week.rebase) }));
  expect(screen.getByText(requireArrayItem(latest.occurrences, 1, "latest lunch").recipeName)).toBeInTheDocument();
  expect(await screen.findAllByText(/Dinner \(locked\)/)).not.toHaveLength(0);
  await user.click(screen.getByRole("button", { name: i18n.t(strings.week.save) }));
  await waitFor(() => expect(applyPlan).toHaveBeenCalled());
  expect(applyPlan).toHaveBeenLastCalledWith(expect.objectContaining({ expectedRevision: 5n, draft: expect.objectContaining({ currentRevision: 5n }) }));
});
it("accepts a local edit that independently converged with the latest saved slot", async () => {
  const date = localDateString(new Date());
  const baseline: PlanDraft = { occurrences: [{ date, slotName: "dinner", recipeId: "d1", recipeName: "Dinner", locked: false, reason: "Saved" }], unresolved: [], inputReferences: [], runId: "base", seed: 1, currentRevision: 4n };
  const latest: PlanDraft = { ...baseline, occurrences: [{ ...requireArrayItem(baseline.occurrences, 0, "baseline dinner"), locked: true }], currentRevision: 5n };
  getPlan.mockResolvedValueOnce({ draft: baseline, hasPlan: true }).mockResolvedValueOnce({ draft: latest, hasPlan: true });
  applyPlan.mockRejectedValueOnce(new Error("plan changed elsewhere")).mockResolvedValueOnce({ revision: 6n });
  const user = userEvent.setup();
  renderWithProviders(<WeekPage />);
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.lock) }));
  await user.click(screen.getByRole("button", { name: i18n.t(strings.week.save) }));
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.reviewLatest) }));
  expect(await screen.findAllByText(/Dinner \(locked\)/)).not.toHaveLength(0);
  expect(screen.getByText(i18n.t(strings.week.mergeAvailable))).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: i18n.t(strings.week.rebase) }));
  expect(screen.queryByRole("button", { name: i18n.t(strings.week.save) })).not.toBeInTheDocument();
  expect(screen.getByText(i18n.t(strings.week.noPlanChanges))).toBeInTheDocument();
  expect(applyPlan).toHaveBeenCalledTimes(1);
});
it("does not merge overlapping stale edits and lets the user explicitly load the current week", async () => {
  const date = localDateString(new Date());
  const base: PlanDraft = { occurrences: [{ date, slotName: "dinner", recipeId: "old", recipeName: "Old dinner", locked: false, reason: "Saved" }], unresolved: [], inputReferences: [], runId: "base", seed: 1, currentRevision: 2n };
  const latest: PlanDraft = { occurrences: [{ date, slotName: "dinner", recipeId: "new", recipeName: "New dinner", locked: false, reason: "Changed elsewhere" }], unresolved: [], inputReferences: [], runId: "latest", seed: 2, currentRevision: 3n };
  getPlan.mockResolvedValueOnce({ draft: base, hasPlan: true }).mockResolvedValueOnce({ draft: latest, hasPlan: true });
  applyPlan.mockRejectedValueOnce(new Error("plan changed elsewhere"));
  renderWithProviders(<WeekPage />);
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.lock) }));
  await user.click(screen.getByRole("button", { name: i18n.t(strings.week.save) }));
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.reviewLatest) }));
  expect(await screen.findByText(/Both drafts changed these same slots/)).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: i18n.t(strings.week.rebase) })).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: i18n.t(strings.week.useLatest) }));
  expect(screen.getByText(requireArrayItem(latest.occurrences, 0, "latest dinner").recipeName)).toBeInTheDocument();
  expect(screen.queryByText(/Plan changed while you were reviewing/)).not.toBeInTheDocument();
});
it("requires a fresh shopping preview after a stale swap is rebased", async () => {
  const date = localDateString(new Date());
  const saved: PlanDraft = { occurrences: [{ date, slotName: "dinner", recipeId: "old", recipeName: "Old bowl", locked: false, reason: "Saved" }], unresolved: [], inputReferences: [], runId: "saved", seed: 1, currentRevision: 4n };
  getPlan.mockResolvedValueOnce({ draft: saved, hasPlan: true }).mockResolvedValueOnce({ draft: saved, hasPlan: true });
  listRecipes.mockResolvedValue([{ id: "new", name: "New soup" }]);
  const swap = (revision: bigint) => ({ revision, preview: { draft: { ...saved, occurrences: [{ ...requireArrayItem(saved.occurrences, 0, "saved dinner"), recipeId: "new", recipeName: "New soup" }] }, changes: [{ date, slotName: "dinner", beforeName: "Old bowl", afterName: "New soup" }], shoppingChanges: [{ key: "ingredient:rice", after: { key: "ingredient:rice", label: "rice", need: "1 bag", stock: "unknown", missing: "unknown", packageCount: "unknown", price: "unknown", sourceRecipeIds: ["new"], checked: false } }] }, affectedDates: [date] });
  previewSwap.mockResolvedValueOnce(swap(4n)).mockResolvedValueOnce(swap(4n));
  applyPlan.mockRejectedValueOnce(new Error("aborted: shopping impact input changed; refresh the review")).mockResolvedValueOnce({ revision: 5n });
  const user = userEvent.setup();
  renderWithProviders(<WeekPage />);
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.swapMeal) }));
  await user.selectOptions(screen.getByLabelText(i18n.t(strings.week.replacement)), "new");
  await user.click(screen.getByRole("button", { name: i18n.t(strings.actions.preview) }));
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.applySwap) }));
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.reviewLatest) }));
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.rebase) }));
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.refreshSwap) }));
  await user.click(await screen.findByText(i18n.t(strings.week.shoppingImpact), { selector: "summary" }));
  expect(await screen.findByRole("region", { name: i18n.t(strings.week.shoppingImpact) })).toHaveTextContent("Price: unknown");
  expect(screen.getByRole("button", { name: i18n.t(strings.week.applySwap) })).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: i18n.t(strings.week.applySwap) }));
  await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(applyPlan).toHaveBeenLastCalledWith(expect.objectContaining({ expectedRevision: 4n }));
});
it("keeps stale swap review available when refreshing impact fails", async () => {
  const date = localDateString(new Date());
  const saved: PlanDraft = { occurrences: [{ date, slotName: "dinner", recipeId: "old", recipeName: "Old bowl", locked: false, reason: "Saved" }], unresolved: [], inputReferences: [], runId: "saved", seed: 1, currentRevision: 4n };
  getPlan.mockResolvedValueOnce({ draft: saved, hasPlan: true }).mockResolvedValueOnce({ draft: saved, hasPlan: true });
  listRecipes.mockResolvedValue([{ id: "new", name: "New soup" }]);
  previewSwap.mockResolvedValueOnce({ revision: 4n, preview: { draft: { ...saved, occurrences: [{ ...requireArrayItem(saved.occurrences, 0, "saved dinner"), recipeId: "new", recipeName: "New soup" }] }, changes: [{ date, slotName: "dinner", beforeName: "Old bowl", afterName: "New soup" }], shoppingChanges: [{ key: "ingredient:rice", after: { key: "ingredient:rice", label: "rice", need: "1 bag", stock: "unknown", missing: "unknown", packageCount: "unknown", price: "unknown", sourceRecipeIds: ["new"], checked: false } }] }, affectedDates: [date] }).mockRejectedValueOnce("offline");
  applyPlan.mockRejectedValueOnce(new Error("revision changed elsewhere"));
  const user = userEvent.setup();
  renderWithProviders(<WeekPage />);
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.swapMeal) }));
  await user.selectOptions(screen.getByLabelText(i18n.t(strings.week.replacement)), "new");
  await user.click(screen.getByRole("button", { name: i18n.t(strings.actions.preview) }));
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.applySwap) }));
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.reviewLatest) }));
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.rebase) }));
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.refreshSwap) }));
  expect(await screen.findByRole("alert")).toHaveTextContent("Unable to refresh the swap impact.");
  expect(screen.getByRole("region", { name: i18n.t(strings.week.swapNeedsReview) })).toBeInTheDocument();
});

it("revalidates the proposed swap against a new dependent lock without losing the draft on failure", async () => {
  const dinnerDate = new Date();
  dinnerDate.setDate(dinnerDate.getDate() - ((dinnerDate.getDay() + 6) % 7));
  const date = localDateString(dinnerDate);
  const lunchDate = new Date(dinnerDate);
  lunchDate.setDate(lunchDate.getDate() + 1);
  const next = localDateString(lunchDate);
  const dinner = { date, slotName: "dinner", recipeId: "tofu", recipeName: "Tofu", quantity: "2", reason: "", locked: false };
  const lunch = { ...dinner, date: next, slotName: "lunch", leftoverSourceDate: date, leftoverSourceSlot: "dinner" };
  const proposedDinner = { ...dinner, recipeId: "toast", recipeName: "Toast" };
  const lockedLunch = { ...lunch, locked: true };
  const original: PlanDraft = { occurrences: [dinner, lunch], unresolved: [], inputReferences: [], runId: "", seed: 0, currentRevision: 4n };
  const latest: PlanDraft = { ...original, occurrences: [dinner, lockedLunch], currentRevision: 5n };
  const freshLunch = { ...lockedLunch, leftoverSourceDate: undefined, leftoverSourceSlot: undefined };
  const preview = (draft: PlanDraft, locked: boolean) => ({
    revision: draft.currentRevision,
    affectedDates: [date, next],
    preview: {
      draft,
      changes: [{ date, slotName: "dinner", beforeName: "Tofu", afterName: "Toast" }],
      leftoverChanges: [{ meal: { date: next, slotName: "lunch" }, formerSource: { date, slotName: "dinner" }, freshCooking: true, locked }],
      shoppingChanges: [],
    },
  });
  getPlan.mockResolvedValueOnce({ draft: original, hasPlan: true }).mockResolvedValue({ draft: latest, hasPlan: true });
  listRecipes.mockResolvedValue([{ id: "toast", name: "Toast" }]);
  previewSwap.mockResolvedValueOnce(preview({ ...original, occurrences: [proposedDinner, { ...freshLunch, locked: false }] }, false))
    .mockRejectedValueOnce(new Error("Locked lunch cannot cook fresh under current rules"))
    .mockResolvedValueOnce(preview({ ...latest, occurrences: [proposedDinner, freshLunch] }, true));
  applyPlan.mockRejectedValueOnce(new Error("revision changed elsewhere")).mockResolvedValueOnce({ revision: 6n });
  const user = userEvent.setup();
  renderWithProviders(<WeekPage />, { routerEntries: [`/week?start=${date}&date=${date}&range=day`] });
  const dinnerCard = requireHTMLElement((await screen.findByText(dinner.recipeName)).closest("article"), "dinner card");
  await user.click(within(dinnerCard).getByRole("button", { name: i18n.t(strings.week.swapMeal) }));
  await user.selectOptions(screen.getByLabelText(i18n.t(strings.week.replacement)), "toast");
  await user.click(screen.getByRole("button", { name: i18n.t(strings.actions.preview) }));
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.applySwap) }));
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.reviewLatest) }));
  const recovery = await screen.findByRole("button", { name: i18n.t(strings.week.reviewChangedSwap) });
  await user.click(recovery);
  const staleReview = screen.getByRole("region", { name: i18n.t(strings.week.staleRegion) });
  expect(await within(staleReview).findByRole("alert")).toHaveTextContent("Locked lunch cannot cook fresh under current rules");
  expect(screen.getAllByRole("alert")).toHaveLength(1);
  expect(staleReview).toHaveTextContent("Tofu → Toast");
  expect(screen.queryByRole("button", { name: i18n.t(strings.week.applySwap) })).not.toBeInTheDocument();
  expect(applyPlan).toHaveBeenCalledTimes(1);
  await user.click(recovery);
  const dialog = await screen.findByRole("dialog");
  expect(dialog).toHaveTextContent("Tofu · locked");
  expect(dialog).toHaveTextContent("Will be cooked fresh.");
  expect(previewSwap.mock.lastCall?.[0]).toEqual({ workspaceId: "w1", expectedRevision: 5n, date, slotName: "dinner", replacementRecipeId: "toast" });
  await user.click(within(dialog).getByRole("button", { name: i18n.t(strings.week.applySwap) }));
  expect(applyPlan.mock.lastCall?.[0]).toMatchObject({ expectedRevision: 5n, draft: { occurrences: [proposedDinner, freshLunch] } });
});

it("requires a full impact review when a swap affects another date without changing groceries", async () => {
  const date = localDateString(new Date());
  const nextDate = localDateString(new Date(new Date(`${date}T12:00:00`).setDate(new Date(`${date}T12:00:00`).getDate() + 1)));
  generatePlan.mockResolvedValue({ occurrences: [{ date, slotName: "dinner", recipeId: "old", recipeName: "Old bowl", locked: false, reason: "Saved" }], unresolved: [], currentRevision: 4n });
  listRecipes.mockResolvedValue([{ id: "new", name: "New soup" }]);
  previewSwap.mockResolvedValue({ revision: 4n, preview: { draft: { occurrences: [{ date, slotName: "dinner", recipeId: "new", recipeName: "New soup", locked: false, reason: "Swap" }], unresolved: [], inputReferences: [], runId: "swap", seed: 1, currentRevision: 4n }, changes: [{ date, slotName: "dinner", beforeName: "Old bowl", afterName: "New soup" }], shoppingChanges: [] }, affectedDates: [date, nextDate] });
  const user = userEvent.setup();
  renderWithProviders(<WeekPage />);
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.swapMeal) }));
  await user.selectOptions(screen.getByLabelText(i18n.t(strings.week.replacement)), "new");
  await user.click(screen.getByRole("button", { name: i18n.t(strings.actions.preview) }));
  await user.click(await screen.findByText(i18n.t(strings.week.shoppingImpact), { selector: "summary" }));
  expect(await screen.findByRole("region", { name: i18n.t(strings.week.shoppingImpact) })).toHaveTextContent(`dates affected: ${date}, ${nextDate}`);
  expect(screen.getByRole("group", { name: i18n.t(strings.actions.weekSwapLabel) }).querySelectorAll(":scope > button")).toHaveLength(2);
  expect(screen.getByRole("button", { name: i18n.t(strings.week.applySwap) })).toBeInTheDocument();
});
it("switches between persisted daily nutrition evidence and unknown weekly time and cost", async () => {
  const date = localDateString(new Date());
  vi.stubGlobal("innerWidth", 1280);
  getShoppingPreview.mockResolvedValue({ lines: [] });

  scheduleAppliesOnLocalDate.mockImplementation((_schedule, checkDate) => checkDate === date);
  listSupplementSchedules.mockResolvedValue([{ id: "schedule", revision: 1n, productRevisionId: "confirmed:1", dose: "1", doseUnit: "capsule", localTimes: [], confirmed: true, paused: false, startDate: date, endDate: "", weekdays: [] }]);
  getPlan.mockResolvedValue({ draft: { occurrences: [{ date, slotName: "dinner", recipeId: "meal", recipeName: "Saved dinner", locked: false, reason: "Persisted" }], unresolved: [{ date: "2099-12-31", code: "none", message: "No eligible dinner" }], currentRevision: 3n }, hasPlan: true });
  const user = userEvent.setup();
  renderWithProviders(<WeekPage />, { routerEntries: [`/week?view=nutrition&range=day&start=${date}&date=${date}`] });
  const bounds = await screen.findByRole("complementary", { name: i18n.t(strings.weekNutritionDay.bounds) });
  expect(await within(bounds).findByText(proteinText(proteinAmounts.planned))).toBeVisible();
  expect(screen.getByRole("group", { name: i18n.t(strings.week.selectedDay) })).toBeVisible();
  await user.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.recorded) }));
  expect(bounds).toHaveTextContent("21 g");
  await user.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.expected) }));
  expect(bounds).toHaveTextContent("42 g");
  await user.click(screen.getByRole("button", { name: i18n.t(strings.week.allWeek) }));
  const otherDays = within(bounds).getByText(i18n.t(strings.week.dailyScopes)).closest("details");
  expect(otherDays?.querySelectorAll(":scope > details")).toHaveLength(6);
  await user.click(screen.getByRole("tab", { name: i18n.t(strings.week.timeCost) }));
  expect(screen.getByText(i18n.t(strings.weekPrep.unknownCosts))).toBeInTheDocument();
  expect(screen.getByRole("list", { name: i18n.t(strings.weekPrep.dailyCoverage) })).toHaveTextContent("Prep and cook time: unknown");
  expect(screen.getByRole("button", { name: i18n.t(strings.week.singleDay) })).toBeVisible();
  vi.unstubAllGlobals();
});
it("keeps the saved meal chronology when nutrition evidence is unavailable", async () => {
  const date = localDateString(new Date());
  const recipeName = "Saved dinner";
  getPlan.mockResolvedValue({ draft: { occurrences: [{ date, slotName: "dinner", recipeId: "meal", recipeName, locked: false, reason: "Persisted" }], unresolved: [], currentRevision: 1n }, hasPlan: true });
  getCoverage.mockRejectedValueOnce(new Error("Coverage temporarily unavailable"));
  renderWithProviders(<WeekPage />, { routerEntries: [`/week?view=nutrition&range=day&start=${date}&date=${date}`] });
  expect(await screen.findByText(i18n.t(strings.week.coverageUnavailable))).toBeVisible();
  expect(within(screen.getByRole("list", { name: i18n.t(strings.weekNutritionDay.timeline) })).getByText(recipeName)).toBeVisible();
  expect(screen.queryByText(i18n.t(strings.weekNutritionDay.noIntake))).not.toBeInTheDocument();
});

it("restores and links the selected Planned, Recorded, or Expected nutrition scope", async () => {
  getPlan.mockResolvedValue({ draft: { occurrences: [], unresolved: [], currentRevision: 1n }, hasPlan: true });
  renderWithProviders(<><WeekPage /><CurrentSearch /></>, { routerEntries: ["/week?view=nutrition&range=day&scope=expected"] });
  expect(await screen.findByRole("button", { name: i18n.t(strings.nutritionPage.expected) })).toHaveAttribute("aria-pressed", "true");
  await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.recorded) }));
  expect(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.recorded) })).toHaveAttribute("aria-pressed", "true");
  expect(screen.getByTestId("current-search")).toHaveTextContent("scope=recorded");
});
it("reviews additions, removals, slot states, lock changes, and unresolved dates after replan", async () => {
  const date = localDateString(new Date());
  const saved: PlanDraft = { occurrences: [
    { date, slotName: "dinner", recipeId: "before", recipeName: "Before", locked: false, mode: "flexible", quantity: "1", reason: "Saved" },
    { date, slotName: "snack", recipeId: "removed", recipeName: "Removed snack", locked: false, reason: "Saved" },
    { date, slotName: "lunch", recipeId: "gone", recipeName: "Gone lunch", locked: false, reason: "Saved" },
  ], unresolved: [], inputReferences: [], runId: "saved", seed: 1, currentRevision: 2n };
  const replanned: PlanDraft = { occurrences: [
    { date, slotName: "dinner", recipeId: "after", recipeName: "After", locked: true, mode: "fixed", quantity: "2", reason: "Replanned" },
    { date, slotName: "snack", recipeId: "", recipeName: "", locked: false, mode: "open", reason: "Kept open" },
    { date, slotName: "brunch", recipeId: "", recipeName: "", locked: false, mode: "open", reason: "New open slot" },
  ], unresolved: [{ date: "2099-12-31", code: "no_candidate", message: "No eligible meal" }], inputReferences: [], runId: "new", seed: 2, currentRevision: 2n };
  getPlan.mockResolvedValue({ draft: saved, hasPlan: true });
  generatePlan.mockResolvedValue(replanned);
  const user = userEvent.setup();
  renderWithProviders(<WeekPage />);
  await choosePlanTool(i18n.t(strings.week.replan), user);
  expect(await screen.findByText(/dinner: Before → After \(locked\)/)).toBeInTheDocument();
  await user.click(screen.getByText(i18n.t(strings.week.fullReview)));
  expect(screen.getByText(/lunch: removed Gone lunch/)).toBeInTheDocument();
  expect(screen.getByText(/snack: Removed snack → open slot/)).toBeInTheDocument();
  expect(screen.getByText(/brunch: added open slot/)).toBeInTheDocument();
  expect(screen.getByText(/No eligible meal/)).toBeInTheDocument();
});
it("reports a failed weekly export and restores the export action", async () => {
  const user = userEvent.setup();
  getPlan.mockResolvedValue({ draft: { occurrences: [], unresolved: [], currentRevision: 2n }, hasPlan: true });
  exportWeeklyPDF.mockRejectedValue("offline");
  renderWithProviders(<WeekPage />);
  const trigger = await screen.findByTestId("week-plan-tools");
  const a4 = { name: i18n.t(strings.recipe.a4) };
  await choosePlanTool(i18n.t(strings.week.download), user);
  await user.click(screen.getByRole("button", a4));
  expect(await screen.findByRole("alert")).toHaveTextContent("Unable to export this week.");
  await waitFor(() => expect(trigger).toHaveFocus());
  await choosePlanTool(i18n.t(strings.week.download), user);
  expect(screen.getByRole("button", a4)).toBeEnabled();
});

it("restores the linked Week view and range, and keeps them in the URL when changed", async () => {
  getPlan.mockResolvedValue({ draft: { occurrences: [], unresolved: [], currentRevision: 0n }, hasPlan: false });
  renderWithProviders(<><WeekPage /><CurrentSearch /></>, { routerEntries: ["/week?view=nutrition&range=day"] });
  const nutrition = await screen.findByRole("tab", { name: i18n.t(strings.week.nutritionView) });
  expect(nutrition).toHaveAttribute("aria-selected", "true");
  expect(screen.getByRole("button", { name: i18n.t(strings.week.allWeek) })).toBeVisible();
  expect(await screen.findByRole("complementary", { name: i18n.t(strings.weekNutritionDay.bounds) })).toBeInTheDocument();
  await userEvent.click(screen.getByRole("tab", { name: i18n.t(strings.week.timeCost) }));
  expect(screen.getByRole("tab", { name: i18n.t(strings.week.timeCost) })).toHaveAttribute("aria-selected", "true");
  expect(screen.getByTestId("current-search")).toHaveTextContent("view=time-cost");
  expect(screen.getByTestId("current-search")).toHaveTextContent("range=day");
});

it("renders the seven-date meal board on desktop and keeps phone agenda markup out of that layout", async () => {
  const previousWidth = window.innerWidth;
  Object.defineProperty(window, "innerWidth", { configurable: true, value: 1440 });
  try {
    const date = localDateString(new Date());
    getCoverage.mockImplementation(({ fromDate, toDate }: { fromDate: string; toDate: string }) => Promise.resolve(targetCoverageDays(fromDate, toDate)));
    const recipeName = "Dinner bowl";
    getPlan.mockResolvedValue({ draft: { occurrences: [{ date, slotName: "dinner", recipeId: "r1", recipeName, locked: true, reason: "Kept" }], unresolved: [], currentRevision: 2n }, hasPlan: true });
    renderWithProviders(<WeekPage />);
    expect(await screen.findByRole("list", { name: i18n.t(strings.week.board) })).toBeInTheDocument();
    const dates = screen.getByRole("group", { name: i18n.t(strings.week.selectedDay) });
    expect(within(dates).getAllByRole("button")).toHaveLength(7);
    expect(within(dates).getAllByRole("button")[0]).toHaveAttribute("aria-current", "date");
    expect(await within(dates).findAllByText("2,100")).toHaveLength(7);
    expect(dates.querySelectorAll('[data-nutrient="energy_kcal"]')).toHaveLength(7);
    expect(dates.querySelectorAll('[data-nutrient="protein"]')).toHaveLength(7);
    expect(document.querySelectorAll(".week-board-day")).toHaveLength(7);
    const summary = requireHTMLElement(screen.getByText(recipeName).closest("summary"), "meal disclosure summary");
    expect(summary.closest("details")).not.toHaveAttribute("open");
    await userEvent.click(summary);
    expect(summary.closest("details")).toHaveAttribute("open");
    expect(screen.getByRole("button", { name: i18n.t(strings.week.swapMeal) })).toBeInTheDocument();
    expect(screen.queryByRole("list", { name: i18n.t(strings.week.agenda) })).not.toBeInTheDocument();
  } finally {
    Object.defineProperty(window, "innerWidth", { configurable: true, value: previousWidth });
  }
});

it("opens the reviewed move flow when a meal is dragged to another desktop day", async () => {
  vi.stubGlobal("innerWidth", 1440);
  try {
    const recipeName = "Move this bowl";
    const today = localDateString();
    const tomorrowDate = new Date(`${today}T12:00:00`);
    tomorrowDate.setDate(tomorrowDate.getDate() + 1);
    const tomorrow = localDateString(tomorrowDate);
    getPlan.mockResolvedValue({ hasPlan: true, draft: {
      currentRevision: 5n, unresolved: [],
      occurrences: [{ date: today, slotName: "dinner", recipeId: "bowl", recipeRevision: 1, recipeName, locked: false }],
    } });
    renderWithProviders(<WeekPage />, { routerEntries: [`/week?start=${today}&range=all`] });
    const source = requireHTMLElement((await screen.findByText(recipeName)).closest("article"), "drag source");
    const targetDay = requireHTMLElement(document.querySelector(`time[datetime="${tomorrow}"]`)?.closest("li") ?? null, "target day");
    const destination = requireHTMLElement(targetDay.querySelector(".week-board-slot"), "target meal slot");
    const dataTransfer = { setData: vi.fn(), effectAllowed: "", dropEffect: "" };
    expect(source).toHaveAttribute("draggable", "true");
    fireEvent.dragStart(source, { dataTransfer });
    fireEvent.dragOver(destination, { dataTransfer });
    expect(destination).toHaveAttribute("data-meal-drop-ready", "true");
    fireEvent.drop(destination, { dataTransfer });
    const dialog = within(await screen.findByRole("dialog", { name: i18n.t(strings.mealMove.title) }));
    expect(dialog.getByLabelText(i18n.t(strings.mealMove.date))).toHaveValue(tomorrow);
    expect(applyPlan).not.toHaveBeenCalled();
  } finally {
    vi.unstubAllGlobals();
  }
});

it.each([390, 1440])("opens the saved batch's related meals and handoffs at %i px", async (width) => {
  const previousWidth = window.innerWidth;
  Object.defineProperty(window, "innerWidth", { configurable: true, value: width });
  try {
    const date = "2026-10-05";
    const nextDate = "2026-10-06";
    const item = { recipeId: "tofu", recipeRevision: 1, recipeName: "Sesame tofu bowl", quantity: "1", householdQuantity: "2", locked: false, reason: "" };
    const source = { date, slotName: "dinner" };
    const consumer = { date: nextDate, slotName: "lunch" };
    const outsideRange = { date: "2026-10-08", slotName: "lunch" };
    const namedSlot = (meal: typeof source) => i18n.t(strings.week.namedAllocationSlot, {
      day: formatWeekday(meal.date), slot: mealSlotLabel(meal.slotName),
    });
    const allocationText = (yieldAmount: number, slot: string) => i18n.t(strings.week.batchAllocation, {
      yield: i18n.t(strings.week.portionOther, { amount: yieldAmount }), amount: 2, slot: mealSlotLabel(slot),
    });
    const batchAllocation = allocationText(4, "dinner");
    const prepMeal = { recipeId: item.recipeId, revision: 1, recipeName: item.recipeName, methodId: "stovetop", portions: "1", householdPortions: "2" };
    const draft: PlanDraft = {
      currentRevision: 1n, runId: "test", seed: 1, inputReferences: [], unresolved: [],
      occurrences: [
        { ...source, ...item },
        { ...consumer, ...item, leftoverSourceDate: date, leftoverSourceSlot: "dinner" },
        { date, slotName: "snack", ...item, recipeName: "Evening snack" },
      ],
      prep: {
        activeMinutes: 12, elapsedMinutes: 20, separateActiveMinutes: 14, savingsMinutes: 2, unknownMeals: 0,
        days: [
          { date, activeMinutes: 10, elapsedMinutes: 18, separateActiveMinutes: 7, meals: [{
            ...prepMeal, slotName: source.slotName, batchYield: "4", laterUses: [consumer],
          }, {
            ...prepMeal, recipeName: "Evening snack", slotName: "snack", batchYield: "3", laterUses: [outsideRange],
          }] },
          { date: nextDate, activeMinutes: 2, elapsedMinutes: 2, separateActiveMinutes: 7, meals: [{
            ...prepMeal, slotName: consumer.slotName, leftoverFrom: source,
          }] },
        ],
      },
    };
    getPlan.mockResolvedValue({ draft, hasPlan: true });
    getShoppingPreview.mockResolvedValue({ lines: [] });
    renderWithProviders(<WeekPage />, { routerEntries: [`/week?start=2026-10-01&date=${date}&range=${width < 640 ? "day" : "all"}`] });
    const batch = requireHTMLElement((await screen.findByText(batchAllocation)).closest("article"), "batch article");
    const snack = requireHTMLElement(screen.getByText(allocationText(3, "snack")).closest("article"), "snack article");
    expect(within(snack).getByRole("link", { name: i18n.t(strings.week.batchFor, { meal: namedSlot(outsideRange) }) })).toHaveAttribute("href", expect.stringContaining(`start=${outsideRange.date}`));
    const reserved = within(batch).getByRole("link", { name: i18n.t(strings.week.batchReservedFor, { amount: 2, meal: namedSlot(consumer) }) });
    await userEvent.click(reserved);
    const from = await screen.findByRole("link", { name: i18n.t(strings.week.batchFrom, { meal: namedSlot(source) }) });
    expect(from.closest("article")).toHaveFocus();
    await userEvent.click(from);
    const returned = requireHTMLElement((await screen.findByText(batchAllocation)).closest("article"), "returned batch article");
    expect(returned).toHaveFocus();
    const handoffs = width < 640 ? requireHTMLElement(returned.nextElementSibling, "mobile batch handoffs") : returned;
    const groceries = new URL(requireValue(within(handoffs).getByRole("link", { name: i18n.t(strings.week.reviewGroceries) }).getAttribute("href"), "grocery review link URL"), "https://nooch.test");
    expect(groceries.pathname).toBe("/groceries");
    expect(groceries.searchParams.get("fromDate")).toBe(date);
    expect(groceries.searchParams.get("toDate")).toBe(date);
    await userEvent.click(within(handoffs).getByRole("link", { name: i18n.t(strings.week.viewPreparation) }));
    const prep = await screen.findByRole("heading", { name: item.recipeName });
    expect(prep.closest("article")).toHaveFocus();
    const prepArticle = requireHTMLElement(prep.closest("article"), "prep article");
    const recipe = new URL(requireValue(within(prepArticle).getByRole("link", { name: i18n.t(strings.weekPrep.openRecipe) }).getAttribute("href"), "recipe link URL"), "https://nooch.test");
    expect(recipe.pathname).toBe("/recipes/tofu/revisions/1");
    expect(recipe.searchParams.get("yield")).toBe("4");
    expect(recipe.searchParams.get("method")).toBe("stovetop");
  } finally {
    Object.defineProperty(window, "innerWidth", { configurable: true, value: previousWidth });
  }
});

it("keeps the selected date strip in sync with the phone day agenda", async () => {
  const previousWidth = window.innerWidth;
  Object.defineProperty(window, "innerWidth", { configurable: true, value: 390 });
  const start = new Date();
  start.setHours(0, 0, 0, 0);
  const dates = Array.from({ length: 7 }, (_, index) => {
    const date = new Date(start);
    date.setDate(date.getDate() + index);
    return localDateString(date);
  });
  const mealAt = (index: number) => `Meal ${index + 1}`;
  getPlan.mockResolvedValue({ draft: { occurrences: dates.map((date, index) => ({ date, slotName: "dinner", recipeId: `r${index}`, recipeName: mealAt(index), locked: false, reason: "Saved" })), unresolved: [], currentRevision: 2n }, hasPlan: true });
  renderWithProviders(<WeekPage />, { routerEntries: ["/week?range=day"] });
  expect(await screen.findByRole("list", { name: i18n.t(strings.week.agenda) })).toBeInTheDocument();
  const strip = screen.getByRole("group", { name: i18n.t(strings.week.selectedDay) });
  const dayButtons = strip.querySelectorAll("button");
  expect(dayButtons).toHaveLength(7);
  expect(dayButtons[0]).toHaveAttribute("aria-pressed", "true");
  expect(screen.getByText(mealAt(0))).toBeInTheDocument();
  const firstMeal = requireHTMLElement(screen.getByText(mealAt(0)).closest("article"), "first meal article");
  const mealDisclosure = requireHTMLElement(firstMeal.querySelector("summary"), "meal disclosure summary");
  expect(mealDisclosure.parentElement).not.toHaveAttribute("open");
  await userEvent.click(mealDisclosure);
  expect(mealDisclosure.parentElement).toHaveAttribute("open");
  expect(within(firstMeal).getByRole("button", { name: i18n.t(strings.week.swapMeal) })).toBeInTheDocument();
  expect(within(firstMeal).getByRole("link", { name: i18n.t(strings.week.exploreOptions) })).toHaveAttribute("href", expect.stringContaining(`date=${dates[0]}`));
  expect(screen.queryByText(mealAt(1))).not.toBeInTheDocument();
  await userEvent.click(requireValue(dayButtons[1], "second day button"));
  expect(dayButtons[1]).toHaveAttribute("aria-pressed", "true");
  expect(await screen.findByText(mealAt(1))).toBeInTheDocument();
  expect(screen.queryByText(mealAt(0))).not.toBeInTheDocument();
  expect(screen.getByText(mealAt(1)).closest("details")).not.toHaveAttribute("open");
  Object.defineProperty(window, "innerWidth", { configurable: true, value: previousWidth });
});

it("opens a planned meal with its date and slot context for cooking recovery", async () => {
  const date = localDateString();
  getPlan.mockResolvedValue({ draft: { occurrences: [{
    date, slotName: "dinner", recipeId: "tofu", recipeRevision: 3, recipeName: "Crispy tofu bowls",
    quantity: "2", locked: false, reason: "Saved plan",
  }], unresolved: [], currentRevision: 4n }, hasPlan: true });
  renderWithProviders(<WeekPage />, { routerEntries: ["/week?range=day"] });
  const link = await screen.findByRole("link", { name: i18n.t(strings.weekPrep.openRecipe) });
  const target = new URL(requireValue(link.getAttribute("href"), "planned recipe link URL"), "https://nooch.test");
  expect(target.pathname).toBe("/recipes/tofu/revisions/3");
  expect(target.searchParams.get("sourceDate")).toBe(date);
  expect(target.searchParams.get("sourceSlot")).toBe("dinner");
  expect(target.searchParams.get("return")).toContain("/week?");
});

it.each([
  ["open", strings.week.openSlotHeading],
  ["social", strings.week.socialMealHeading],
])("labels a %s slot without claiming a recipe or portions", async (mode, label) => {
  getPlan.mockResolvedValue({ draft: { occurrences: [{ date: localDateString(new Date()), slotName: "dinner", recipeId: "", recipeName: "", mode, quantity: "4", locked: false, reason: "User controlled" }], unresolved: [], currentRevision: 1n }, hasPlan: true });
  renderWithProviders(<WeekPage />);
  const title = await screen.findByText(i18n.t(label));
  expect(title.closest("article")?.querySelector("img")).toBeNull();
  expect(screen.queryByText(i18n.t(strings.week.portionOther, { amount: "4" }))).not.toBeInTheDocument();
  expect(screen.queryByText(i18n.t(strings.week.recipeUnselected))).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: i18n.t(strings.week.swapMeal) })).not.toBeInTheDocument();
});

it("orders named meals and shows the thumbnail for the pinned starter revision", async () => {
  const date = localDateString();
  const starter = { date, recipeId: "nooch-starter-nooch-demo-crispy-tofu-bowls", locked: false, reason: "Saved" };
  getPlan.mockResolvedValue({ draft: { currentRevision: 1n, unresolved: [], occurrences: [
    { ...starter, slotName: "dinner", recipeRevision: 1, recipeName: "Pinned dinner" },
    { ...starter, slotName: "lunch", recipeRevision: 2, recipeName: "Revised lunch" },
    { ...starter, slotName: "breakfast", recipeId: "unillustrated", recipeRevision: 1, recipeName: "Breakfast" },
  ] }, hasPlan: true });

  renderWithProviders(<WeekPage />);
  const agenda = await screen.findByRole("list", { name: i18n.t(strings.week.agenda) });
  const meals = within(agenda).getAllByRole("article");
  expect(meals.map((meal) => meal.querySelector("strong")?.textContent)).toEqual(["Breakfast", "Revised lunch", "Pinned dinner"]);
  expect(meals[1]?.querySelector("img")).toBeNull();
  expect(meals[2]?.querySelector("img")).toHaveAttribute("src", expect.stringContaining("crispy-tofu-bowls-small"));
});

it("shows the applied plan end state only after the revision is saved", async () => {
  const date = localDateString(new Date());
  getPlan.mockResolvedValue({ draft: { occurrences: [{ date, slotName: "dinner", recipeId: "meal", recipeName: "Saved meal", locked: false, reason: "Saved" }], unresolved: [], currentRevision: 3n }, hasPlan: true });
  applyPlan.mockResolvedValue({ revision: 4n });
  renderWithProviders(<WeekPage />);
  await userEvent.click(await screen.findByRole("button", { name: i18n.t(strings.week.lock) }));
  await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.week.save) }));
  const saved = await screen.findByRole("region", { name: i18n.t(strings.week.savedChangesRegion) });
  expect(saved).toHaveTextContent("Your plan change is saved");
  expect(saved).toHaveTextContent("Plan revision 4");
  expect(saved).toHaveTextContent(`${date} · dinner: Saved meal (locked)`);
  expect(saved).toHaveTextContent("Plan changes do not purchase groceries or consume inventory.");
  expect(saved).toHaveAttribute("aria-label", "Saved plan changes");
});

it("summarizes a saved multi-day change from the persisted affected dates", async () => {
  const start = new Date();
  start.setHours(0, 0, 0, 0);
  const dates = [0, 1].map((offset) => { const date = new Date(start); date.setDate(date.getDate() + offset); return localDateString(date); });
  getPlan.mockResolvedValue({ draft: { occurrences: dates.map((date, index) => ({ date, slotName: index ? "lunch" : "dinner", recipeId: `meal-${index}`, recipeName: `Saved meal ${index + 1}`, locked: false, reason: "Saved" })), unresolved: [], currentRevision: 3n }, hasPlan: true });
  applyPlan.mockResolvedValue({ revision: 4n });
  renderWithProviders(<WeekPage />, { routerEntries: ["/week?range=all"] });
  const lockButtons = await screen.findAllByRole("button", { name: i18n.t(strings.week.lock) });
  await userEvent.click(requireValue(lockButtons[0], "first lock button"));
  await userEvent.click(requireValue(lockButtons[1], "second lock button"));
  await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.week.save) }));
  const saved = await screen.findByRole("region", { name: i18n.t(strings.week.savedChangesRegion) });
  expect(saved).toHaveTextContent("Your changes across 2 days are saved");
  expect(saved).not.toHaveTextContent(/and .* and .* updated together/);
  expect(saved).toHaveTextContent("Plan revision 4");
});

it("shows a batch estimate, pins the recipe yield, and lets the user unlink a later portion", async () => {
  const source = localDateString(new Date());
  const tomorrow = new Date();
  tomorrow.setDate(tomorrow.getDate() + 1);
  const consumer = localDateString(tomorrow);
  const item = { recipeId: "beans", recipeRevision: 2, recipeName: "Smoky beans", quantity: "1", locked: false, reason: "" };
  const prepMeal = { recipeId: "beans", revision: 2, recipeName: "Smoky beans", portions: "1", methodId: "oven", servingUnit: "servings" };
  const laterSlot = { date: consumer, slotName: "lunch" };
  const sourceSlot = { date: source, slotName: "dinner" };
  const draft: PlanDraft = {
    currentRevision: 4n, runId: "test", seed: 1, inputReferences: [], unresolved: [],
    occurrences: [
      { ...item, date: source, slotName: "dinner" },
      { ...item, date: consumer, slotName: "lunch", leftoverSourceDate: source, leftoverSourceSlot: "dinner" },
    ],
    prep: {
      activeMinutes: 14, elapsedMinutes: 22, separateActiveMinutes: 22, savingsMinutes: 8, unknownMeals: 0,
      days: [
        { date: source, activeMinutes: 11, elapsedMinutes: 19, separateActiveMinutes: 11, meals: [{ ...prepMeal, slotName: "dinner", batchYield: "2", laterUses: [laterSlot] }] },
        { date: consumer, activeMinutes: 3, elapsedMinutes: 3, separateActiveMinutes: 11, meals: [{ ...prepMeal, slotName: "lunch", leftoverFrom: sourceSlot, reuseOptions: [sourceSlot] }] },
      ],
    },
  };
  getPlan.mockResolvedValue({ draft, hasPlan: true });
  applyPlan.mockResolvedValue({ revision: 5n });
  getShoppingPreview.mockResolvedValue({ lines: [{ portionCost: "5.25 USD", checkoutTotal: "6 USD", actualSpend: "unknown" }, { portionCost: "unknown", checkoutTotal: "unknown", actualSpend: "unknown" }] });
  renderWithProviders(<WeekPage />, { routerEntries: ["/week?view=time-cost&range=all"] });
  expect(await screen.findByText(/Cooking the same portions separately takes 22 hands-on min/)).toBeInTheDocument();
  expect(await screen.findByText(/USD.*5.25.*1 of 2 lines/)).toBeInTheDocument();
  const prepRows = within(screen.getByRole("list", { name: i18n.t(strings.weekPrep.dailyCoverage) })).getAllByRole("article");
  for (const prepRow of prepRows) await userEvent.click(requireHTMLElement(prepRow.querySelector("summary"), "prep disclosure summary"));
  const recipePath = screen.getByRole("link", { name: i18n.t(strings.weekPrep.openRecipe) }).getAttribute("href") ?? "";
  const target = new URL(recipePath, "https://nooch.test");
  expect(target.pathname).toBe("/recipes/beans/revisions/2");
  expect(target.searchParams.get("yield")).toBe("2");
  expect(target.searchParams.get("sourceDate")).toBe(source);
  expect(screen.getByRole("link", { name: i18n.t(strings.weekPrep.reviewPreparedPortion) }).getAttribute("href")).toContain("serveDate=" + consumer);
  await userEvent.selectOptions(screen.getByRole("combobox", { name: i18n.t(strings.weekPrep.portionSource) }), "");
  expect(await screen.findByText(i18n.t(strings.weekPrep.saveToRefresh))).toBeInTheDocument();
  getShoppingPreview.mockResolvedValue({ lines: [] });
  getPlan.mockResolvedValue({ draft: { ...draft, currentRevision: 5n, occurrences: draft.occurrences.map(({ leftoverSourceDate: _date, leftoverSourceSlot: _slot, ...occurrence }) => occurrence) }, hasPlan: true });
  await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.week.save) }));
  expect(applyPlan).toHaveBeenCalledWith(expect.objectContaining({ expectedRevision: 4n, draft: expect.objectContaining({
    occurrences: expect.arrayContaining([expect.objectContaining({ date: consumer, leftoverSourceDate: undefined })]),
  }) }));
});

it("suggests replacements for the active dinner slot and explains other saved choices", async () => {
  const user = userEvent.setup();
  const slotFeedback = "Pear oats: Suggested for breakfast.";
  const date = localDateString();
  generatePlan.mockResolvedValue({ occurrences: [{ date, slotName: "dinner", recipeId: "a", recipeName: "Current meal", locked: false, reason: "Saved" }], unresolved: [], currentRevision: 1n });
  listRecipes.mockResolvedValue([{ id: "chili", name: "Bean chili" }, { id: "oats", name: "Pear oats" }]);
  exploreRecipes.mockResolvedValueOnce({
    candidates: [{ recipeId: "chili", name: "Bean chili", fitReasons: [{ code: "meal_slot_match", message: "Suggested for dinner." }] }],
    blockingReasons: [{ code: "meal_slot_mismatch", reference: "recipe.meal_slots.oats", message: slotFeedback }],
  });
  renderWithProviders(<WeekPage />);
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.swapMeal) }));
  expect(await screen.findByRole("group", { name: "Suggested for dinner" })).toHaveTextContent("Bean chili");
  expect(screen.getByRole("group", { name: i18n.t(strings.week.otherMeals) })).toHaveTextContent("Pear oats");
  expect(exploreRecipes).toHaveBeenCalledWith("w1", date, "dinner");
  await user.selectOptions(screen.getByLabelText(i18n.t(strings.week.replacement)), "oats");
  expect(screen.getByText(slotFeedback)).toBeInTheDocument();
});

it("prints either paper size for the visible seven-day range after moving between weeks", async () => {
  const user = userEvent.setup();
  getPlan.mockResolvedValue({ draft: { occurrences: [], unresolved: [], currentRevision: 5n }, hasPlan: true });
  exportWeeklyPDF.mockRejectedValue(new Error("Printer unavailable"));
  renderWithProviders(<WeekPage />, { routerEntries: ["/week?start=2026-11-30"] });

  await choosePlanTool(i18n.t(strings.week.download), user);
  await user.click(screen.getByRole("button", { name: i18n.t(strings.recipe.a4) }));
  expect(exportWeeklyPDF).toHaveBeenNthCalledWith(1, { workspaceId: "w1", expectedRevision: 5n, fromDate: "2026-11-30", toDate: "2026-12-06", pageSize: "A4" });
  await user.click(screen.getByRole("button", { name: /Next week/ }));
  await choosePlanTool(i18n.t(strings.week.download), user);
  await user.click(screen.getByRole("button", { name: i18n.t(strings.recipe.letter) }));
  expect(exportWeeklyPDF).toHaveBeenNthCalledWith(2, { workspaceId: "w1", expectedRevision: 5n, fromDate: "2026-12-07", toDate: "2026-12-13", pageSize: "LETTER" });
});


it.each([
  { locale: "ja", heading: "今週の献立", slot: "夕食", saved: "2日分の変更を保存しました" },
  { locale: "ar", heading: "أسبوعك", slot: "العشاء", saved: `تم حفظ تغييراتك. عدد الأيام: ${new Intl.NumberFormat("ar").format(2)}` },
] as const)("localizes the $locale review and counts distinct saved meal dates", async ({ locale, heading, slot, saved }) => {
  await setLocale(locale);
  const meals = [
    { date: "2026-11-30", slotName: "dinner", recipeId: "m1", recipeName: "Saved soup", locked: false, reason: "Saved" },
    { date: "2026-12-01", slotName: "family dinner", recipeId: "m2", recipeName: "Saved toast", locked: false, reason: "Saved" },
  ];
  getPlan.mockResolvedValue({ hasPlan: true, draft: { occurrences: meals, unresolved: [], currentRevision: 1n } });
  generatePlan.mockResolvedValue({
    occurrences: meals.map((meal) => ({ ...meal, recipeId: `${meal.recipeId}-new`, recipeName: `New ${meal.recipeName}` })),
    unresolved: [], currentRevision: 1n,
  });
  applyPlan.mockResolvedValue({ revision: 2n });
  const user = userEvent.setup();
  renderWithProviders(<WeekPage />, { routerEntries: ["/week?start=2026-11-30&range=all"] });

  expect(await screen.findByRole("heading", { name: heading })).toBeVisible();
  expect(await screen.findAllByText(slot)).not.toHaveLength(0);
  expect(screen.getAllByText(requireArrayItem(meals, 1, "second meal").slotName)).not.toHaveLength(0);
  await choosePlanTool(i18n.t(strings.week.replan), user);
  await user.click(screen.getByRole("button", { name: i18n.t(strings.week.save) }));
  expect(await screen.findByRole("heading", { name: saved })).toBeVisible();
});

it("surfaces a current pinned-meal review while keeping it outside plan saves", async () => {
  const user = userEvent.setup();
  const date = localDateString();
  const draft: PlanDraft = {
    occurrences: [{ date, slotName: "dinner", recipeId: "tofu", recipeRevision: 1, recipeName: "Pinned tofu", locked: true, reason: "" }],
    unresolved: [], inputReferences: [], runId: "saved", seed: 0, currentRevision: 4n,
  };
  getPlan.mockResolvedValue({
    draft, hasPlan: true, savedMealEligibility: { planRevision: 4n, unavailable: false, findings: [{
      date, slotName: "dinner", recipeId: "tofu", recipeRevision: 1n, status: "ineligible", locked: true,
      reasons: [{ code: "allergen_present", rule: "soy" }],
    }] },
  });
  applyPlan.mockResolvedValue({ revision: 5n });
  renderWithProviders(<WeekPage />);
  expect(await screen.findByText(i18n.t(strings.setupPlanImpact.conflict))).toBeInTheDocument();
  expect(screen.getByText(i18n.t(strings.setupPlanImpact.allergenPresent, { rule: "soy" }))).toBeInTheDocument();
  expect(screen.getByRole("link", { name: i18n.t(strings.week.reviewOptions) })).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: i18n.t(strings.week.unlock) }));
  await user.click(screen.getByRole("button", { name: i18n.t(strings.week.save) }));
  expect(applyPlan).toHaveBeenCalledWith(expect.objectContaining({
    expectedRevision: 4n, draft: expect.not.objectContaining({ savedMealEligibility: expect.anything() }),
  }));
});

it("requires an explicit review and save to replace a flagged locked meal", async () => {
  const user = userEvent.setup();
  const date = localDateString();
  const pinned = { date, slotName: "dinner", recipeId: "tofu", recipeRevision: 1, recipeName: "Pinned tofu", locked: true, reason: "" };
  const sibling = { ...pinned, slotName: "lunch", recipeId: "salad", recipeName: "Saved salad" };
  const replacement = { ...pinned, recipeId: "rice", recipeName: "Reviewed rice", locked: false };
  const draft: PlanDraft = { occurrences: [sibling, pinned], unresolved: [], inputReferences: [], runId: "saved", seed: 0, currentRevision: 4n };
  getPlan.mockResolvedValue({
    draft, hasPlan: true, savedMealEligibility: { planRevision: 4n, unavailable: false, findings: [{
      date, slotName: "dinner", recipeId: "tofu", recipeRevision: 1n, status: "ineligible", locked: true,
      reasons: [{ code: "allergen_present", rule: "soy" }],
    }] },
  });
  for (let visit = 0; visit < 2; visit++) {
    exploreRecipes.mockResolvedValueOnce({ candidates: [{ recipeId: "rice", name: replacement.recipeName, fitReasons: [] }], blockingReasons: [] });
    previewSwap.mockResolvedValueOnce({
      revision: 4n, affectedDates: [date],
      preview: { draft: { ...draft, occurrences: [sibling, replacement] }, shoppingChanges: [],
        changes: [{ date, slotName: "dinner", beforeName: pinned.recipeName, afterName: replacement.recipeName }] },
    });
  }
  applyPlan.mockResolvedValue({ revision: 5n });
  renderWithProviders(<WeekPage />);
  const trigger = await screen.findByRole("button", { name: i18n.t(strings.week.unlockAndReview) });
  async function review() {
    await user.click(trigger);
    await screen.findByRole("option", { name: replacement.recipeName });
    await user.selectOptions(screen.getByLabelText(i18n.t(strings.week.replacement)), "rice");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.actions.preview) }));
    await screen.findByText(i18n.t(strings.week.unlockSwapReview));
    expect(previewSwap).toHaveBeenLastCalledWith(expect.objectContaining({
      date, slotName: "dinner", replacementRecipeId: "rice", unlockSelected: true,
    }));
    expect(applyPlan).not.toHaveBeenCalled();
  }
  await review();
  await user.click(screen.getByRole("button", { name: i18n.t(strings.actions.keepPlan) }));
  expect(applyPlan).not.toHaveBeenCalled();
  await review();
  await user.click(screen.getByRole("button", { name: i18n.t(strings.week.applySwap) }));
  await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(applyPlan).toHaveBeenCalledWith(expect.objectContaining({
    expectedRevision: 4n, draft: expect.objectContaining({ occurrences: [sibling, replacement] }),
  }));
});

it("keeps date selection in the day prep view where it changes the ledger", async () => {
  const user = userEvent.setup();
  renderWithProviders(<WeekPage />, { routerEntries: ["/week?view=time-cost&range=all"] });
  const day = await screen.findByRole("button", { name: i18n.t(strings.week.singleDay) });
  const dateStrip = screen.getByRole("group", { name: i18n.t(strings.week.selectedDay) });
  expect(within(dateStrip).getAllByRole("button")).toHaveLength(7);
  await user.click(day);
  expect(dateStrip.querySelectorAll('[aria-pressed="true"]')).toHaveLength(1);
});

it.each(["fresh", "replacement", "unresolved"] as const)("reports the reviewed two-day change when the leftover is %s", async (disposition) => {
  const date = localDateString();
  const later = localDateString(new Date(Date.now() + 86400000));
  const saved: PlanDraft = {
    currentRevision: 1n, runId: "saved", seed: 0, inputReferences: [], unresolved: [],
    occurrences: [
      { date, slotName: "breakfast", locked: true, recipeId: "oats", recipeName: "Overnight oats", reason: "Locked" },
      { date, slotName: "dinner", locked: false, recipeId: "tofu", recipeName: "Sesame tofu bowl", reason: "Saved", quantity: "2" },
      { date: later, slotName: "lunch", locked: false, recipeId: "tofu", recipeName: "Sesame tofu bowl", reason: "Saved", quantity: "1", householdQuantity: "2", leftoverSourceDate: date, leftoverSourceSlot: "dinner" },
    ],
  };
  const proposed: PlanDraft = {
    ...saved, occurrences: [
      requireArrayItem(saved.occurrences, 0, "locked breakfast"),
      { ...requireArrayItem(saved.occurrences, 1, "saved dinner"), recipeId: "toast", recipeName: "Chickpea toast" },
      { ...requireArrayItem(saved.occurrences, 2, "leftover lunch"), leftoverSourceDate: undefined, leftoverSourceSlot: undefined },
    ],
  };
  getPlan.mockResolvedValue({ draft: saved, hasPlan: true });
  listRecipes.mockResolvedValue([{ id: "toast", name: "Chickpea toast" }]);
  const baseline = {
    revision: 1n, affectedDates: [date, later],
    preview: {
      draft: proposed, changes: [{ date, slotName: "dinner", beforeName: "Sesame tofu bowl", afterName: "Chickpea toast" }],
      leftoverChanges: [{ meal: { date: later, slotName: "lunch" }, formerSource: { date, slotName: "dinner" }, freshCooking: true, repairable: true }],
      relatedOccurrences: [], preparedBatchImpacts: [], shoppingChanges: [],
    },
  };
  previewSwap.mockResolvedValue(baseline);
  exploreRecipes.mockImplementation((_workspaceId: string, requestedDate: string, slot: string) => Promise.resolve({
    candidates: requestedDate === later && slot === "lunch" ? [
      { recipeId: "lentils", recipeRevision: 3n, name: "Lentil salad", fitReasons: [] },
      { recipeId: "unpinned", recipeRevision: 0n, name: "Unpinned meal", fitReasons: [] },
    ] : [],
    blockingReasons: [],
  }));
  applyPlan.mockResolvedValue({ revision: 2n });
  const user = userEvent.setup();
  renderWithProviders(<WeekPage />, { routerEntries: ["/week?range=all"] });
  await user.click(requireArrayItem(await screen.findAllByRole("button", { name: i18n.t(strings.week.swapMeal) }), 1, "second swap meal button"));
  await user.selectOptions(screen.getByLabelText(i18n.t(strings.week.replacement)), "toast");
  await user.click(screen.getByRole("button", { name: i18n.t(strings.actions.preview) }));

  const dependency = await screen.findByRole("region", { name: i18n.t(strings.week.leftoverChanges) });
  const meals = screen.getByRole("region", { name: i18n.t(strings.week.currentAndProposed) });
  expect(dependency.compareDocumentPosition(meals) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(dependency).toHaveTextContent("Will be cooked fresh");
  expect(screen.getByRole("region", { name: i18n.t(strings.week.reviewScope) })).toHaveTextContent("Changed slots: 2 · Unchanged: 1 · Still locked: 1");
  expect(screen.queryByRole("region", { name: i18n.t(strings.week.savedChangesRegion) })).not.toBeInTheDocument();
  expect(applyPlan).not.toHaveBeenCalled();

  const apply = screen.getByRole("button", { name: i18n.t(strings.week.applySwap) });
  let acknowledged = proposed;
  if (disposition !== "fresh") {
    const replacement = disposition === "replacement";
    acknowledged = {
      ...proposed,
      occurrences: [requireArrayItem(proposed.occurrences, 0, "proposed breakfast"), requireArrayItem(proposed.occurrences, 1, "proposed dinner"), ...(replacement ? [{
        ...requireArrayItem(proposed.occurrences, 2, "proposed leftover lunch"), recipeId: "lentils", recipeRevision: 3, recipeName: "Lentil salad",
      }] : [])],
      unresolved: replacement ? [] : [{ date: later, slotName: "lunch", quantity: "1", householdQuantity: "2", code: "dependent_leftover_unresolved", message: "Left intentionally unresolved." }],
    };
    const updated = {
      ...baseline,
      preview: {
        ...baseline.preview,
        draft: acknowledged,
        leftoverChanges: [{ ...requireArrayItem(baseline.preview.leftoverChanges, 0, "leftover impact"), freshCooking: false, disposition, quantity: "2" }],
      },
    };
    let respond!: (value: typeof updated) => void;
    const pending = new Promise<typeof updated>((resolve) => { respond = resolve; });
    if (replacement) previewSwap.mockReturnValueOnce(pending);
    else previewSwap.mockRejectedValueOnce(new Error("Could not refresh impact")).mockReturnValueOnce(pending);
    const repairs = screen.getByRole("region", { name: i18n.t(strings.week.repairLeftovers) });
    const repairHeading = within(repairs).getByRole("heading", { name: i18n.t(strings.week.repairLeftovers) });
    const scrollRepairs = vi.fn();
    Object.defineProperty(repairHeading, "scrollIntoView", { value: scrollRepairs });
    if (replacement) {
      const picker = within(repairs).getByRole("combobox", { name: i18n.t(strings.week.repairChooseMeal) });
      await within(picker).findByRole("option", { name: "Lentil salad" });
      expect(within(picker).queryByRole("option", { name: "Unpinned meal" })).not.toBeInTheDocument();
      await user.selectOptions(picker, "lentils");
      expect(exploreRecipes).toHaveBeenCalledWith("w1", later, "lunch");
      expect(picker).toHaveFocus();
    } else {
      await user.click(within(repairs).getByRole("button", { name: "Leave 2 portions unresolved" }));
      expect(await within(repairs).findByRole("alert")).toHaveTextContent("Could not refresh impact");
      expect(apply).toBeDisabled();
      await user.click(within(repairs).getByRole("button", { name: i18n.t(strings.week.repairRetryPreview) }));
      expect(repairHeading).toHaveFocus();
      expect(scrollRepairs).not.toHaveBeenCalled();
    }
    expect(previewSwap).toHaveBeenLastCalledWith(expect.objectContaining({
      expectedRevision: 1n,
      dependentChoices: [{ date: later, slotName: "lunch", ...(replacement ? { replacementRecipeId: "lentils", replacementRecipeRevision: 3n } : { leaveUnresolved: true }) }],
    }));
    expect(apply).toBeDisabled();
    expect(applyPlan).not.toHaveBeenCalled();
    respond(updated);
    await waitFor(() => expect(apply).toBeEnabled());
    expect(dependency).toHaveTextContent(replacement ? "Will use the selected meal" : "Will be left unresolved");
  }
  await user.click(apply);
  expect(applyPlan).toHaveBeenCalledOnce();
  expect(applyPlan).toHaveBeenCalledWith(expect.objectContaining({ expectedRevision: 1n, draft: acknowledged }));
  const receipt = await screen.findByRole("region", { name: i18n.t(strings.week.savedChangesRegion) });
  expect(within(receipt).getByRole("heading", { level: 1, name: "Your changes across 2 days are saved" })).toHaveFocus();
  expect(receipt).toHaveTextContent("Plan revision 2");
  expect(receipt).toHaveTextContent("Sesame tofu bowl → Chickpea toast");
  expect(receipt).toHaveTextContent(disposition === "fresh" ? "cook Sesame tofu bowl fresh" : disposition === "replacement" ? "Sesame tofu bowl → Lentil salad" : "2 portions left unresolved");
  if (disposition === "unresolved") expect(screen.getByText(/Meal needed for 2 portions/)).toBeVisible();
  expect(receipt).toHaveTextContent("Overnight oats Locked");
  expect(within(receipt).getByRole("link", { name: i18n.t(strings.week.reviewGroceries) })).toHaveAttribute("href", expect.stringContaining("workspace=w1"));
});

describe("WeekPage live refresh", () => {
  it("applies a clean remote plan change using the standard fresh read", async () => {
    const date = localDateString();
    const oldName = "Old bowl";
    const newName = "New bowl";
    const saved: PlanDraft = { occurrences: [{ date, slotName: "dinner", recipeId: "old", recipeName: oldName, locked: false, reason: "Saved" }], unresolved: [], inputReferences: [], runId: "saved", seed: 1, currentRevision: 1n };
    const latest: PlanDraft = { ...saved, occurrences: [{ ...requireArrayItem(saved.occurrences, 0, "saved dinner"), recipeId: "new", recipeName: newName }], currentRevision: 2n };
    getPlan.mockResolvedValueOnce({ draft: saved, hasPlan: true }).mockResolvedValue({ draft: latest, hasPlan: true });
    renderWithProviders(<WeekPage />);
    expect(await screen.findByText(oldName)).toBeInTheDocument();
    const controller = new AbortController();
    await act(async () => { await refreshLiveData(controller.signal); });
    expect(await screen.findByText(newName)).toBeInTheDocument();
    expect(screen.queryByText(oldName)).not.toBeInTheDocument();
    expect(getPlan).toHaveBeenLastCalledWith(
      expect.objectContaining({ workspaceId: "w1", fromDate: date, toDate: expect.any(String) }),
      expect.objectContaining({ fresh: true, signal: controller.signal }),
    );
  });

  it("keeps unsaved local edits and requires review when a remote revision arrives", async () => {
    const date = localDateString();
    const savedName = "Saved bowl";
    const remoteName = "Remote bowl";
    const saved: PlanDraft = { occurrences: [{ date, slotName: "dinner", recipeId: "saved", recipeName: savedName, locked: false, reason: "Saved" }], unresolved: [], inputReferences: [], runId: "saved", seed: 1, currentRevision: 4n };
    const latest: PlanDraft = { ...saved, occurrences: [{ ...requireArrayItem(saved.occurrences, 0, "saved dinner"), recipeId: "remote", recipeName: remoteName }], currentRevision: 5n };
    getPlan.mockResolvedValueOnce({ draft: saved, hasPlan: true }).mockResolvedValue({ draft: latest, hasPlan: true });
    const user = userEvent.setup();
    renderWithProviders(<WeekPage />);
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.lock) }));
    expect(screen.getByRole("button", { name: i18n.t(strings.week.save) })).toBeEnabled();
    const controller = new AbortController();
    await act(async () => { await refreshLiveData(controller.signal); });
    const review = await screen.findByRole("region", { name: i18n.t(strings.week.staleRegion) });
    expect(review).toHaveTextContent(`${savedName} → ${remoteName}`);
    expect(screen.getByText(savedName)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: i18n.t(strings.week.save) })).toBeDisabled();
    expect(applyPlan).not.toHaveBeenCalled();
  });

  it("keeps the saved receipt when live refresh observes the same revision", async () => {
    const date = localDateString();
    const saved: PlanDraft = { occurrences: [{ date, slotName: "dinner", recipeId: "dinner", recipeName: "Dinner", locked: false, reason: "Saved" }], unresolved: [], inputReferences: [], runId: "saved", seed: 1, currentRevision: 4n };
    const latest: PlanDraft = { ...saved, currentRevision: 5n, occurrences: [{ ...requireArrayItem(saved.occurrences, 0, "saved dinner"), locked: true }] };
    getPlan.mockResolvedValueOnce({ draft: saved, hasPlan: true }).mockResolvedValue({ draft: latest, hasPlan: true });
    applyPlan.mockResolvedValue({ revision: 5n });
    const user = userEvent.setup();
    renderWithProviders(<WeekPage />);
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.week.lock) }));
    await user.click(screen.getByRole("button", { name: i18n.t(strings.week.save) }));
    expect(await screen.findByRole("region", { name: i18n.t(strings.week.savedChangesRegion) })).toBeInTheDocument();
    await act(async () => { await refreshLiveData(new AbortController().signal); });
    expect(screen.getByRole("region", { name: i18n.t(strings.week.savedChangesRegion) })).toBeInTheDocument();
    expect(applyPlan).toHaveBeenCalledTimes(1);
  });
});
