import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { create } from "@bufbuild/protobuf";
import { CatalogRevisionSchema, NutrientValueSchema } from "@vrooli/proto-types/nutrition-planner/v1/catalog/catalog_pb";
import { CoverageSliceSchema, DailyCoverageSchema } from "@vrooli/proto-types/nutrition-planner/v1/nutrition/nutrition_pb";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { IntakeEvent } from "../../api/nutrition";
import { localDateString } from "../../lib/dates";
import { renderWithProviders, requireValue } from "../../test-utils";

const listTargets = vi.hoisted(() => vi.fn());
const listCatalogRevisions = vi.hoisted(() => vi.fn().mockResolvedValue([]));
const createTarget = vi.hoisted(() => vi.fn());
const listIntakes = vi.hoisted(() => vi.fn());
type RecordIntakeInput = Parameters<typeof import("../../api/nutrition").recordIntake>[0];
const recordIntake = vi.hoisted(() => vi.fn<(input: RecordIntakeInput) => Promise<IntakeEvent>>());
const getCoverage = vi.hoisted(() => vi.fn());
const listSupplementSchedules = vi.hoisted(() => vi.fn());
const createSupplementSchedule = vi.hoisted(() => vi.fn());
const updateSupplementSchedule = vi.hoisted(() => vi.fn());
const listRoutineTemplates = vi.hoisted(() => vi.fn());
const createRoutineTemplate = vi.hoisted(() => vi.fn());
const generateRoutineOccurrences = vi.hoisted(() => vi.fn());
vi.mock("../../api/nutrition", () => ({ listTargets, createTarget, listIntakes, recordIntake, getCoverage }));
vi.mock("../../api/catalog", () => ({ listCatalogRevisions }));
vi.mock("../../api/supplement", async (getOriginal) => ({ ...await getOriginal<typeof import("../../api/supplement")>(), listSupplementSchedules, createSupplementSchedule, updateSupplementSchedule, listSupplementIntakes: vi.fn().mockResolvedValue([]) }));
vi.mock("../../api/routine", () => ({ listRoutineTemplates, createRoutineTemplate, generateRoutineOccurrences }));
vi.mock("../../api/profile", () => ({ getProfile: vi.fn().mockResolvedValue(undefined) }));
vi.mock("../../api/workspace", () => ({ ensureWorkspace: vi.fn().mockResolvedValue({ id: "w1" }) }));
import { NutritionPage } from "./NutritionPage";

describe("NutritionPage", () => {
  beforeEach(async () => { await setLocale("en"); vi.clearAllMocks(); listCatalogRevisions.mockResolvedValue([]); listTargets.mockResolvedValue([]); listIntakes.mockResolvedValue([]); listSupplementSchedules.mockResolvedValue([]); listRoutineTemplates.mockResolvedValue([]); getCoverage.mockResolvedValue([]); });
  it.each([
    ["nutrition-routine", strings.nutritionPage.dailyRoutine],
    ["nutrition-supplements", strings.nutritionPage.supplementSchedule],
  ] as const)("focuses the requested section after loading %s", async (fragment, headingKey) => {
    renderWithProviders(<NutritionPage />, { routerEntries: [`/nutrition?workspace=w1#${fragment}`] });
    const heading = await screen.findByRole("heading", { name: i18n.t(headingKey) });
    await waitFor(() => expect(heading).toHaveFocus());
  });

  it("offers pinned catalog revisions for evidence-backed supplement schedules", async () => {
    listCatalogRevisions.mockResolvedValue([create(CatalogRevisionSchema, { id: "vitamin-d", revision: 3n, name: "Vitamin D", productName: "D3 softgel", servingQuantity: "1", servingUnit: "capsule", nutrients: [create(NutrientValueSchema, { nutrientId: "vitamin_d", amount: "25", unit: "mcg", basis: "1", basisUnit: "capsule", evidence: "label" })] })]);
    renderWithProviders(<NutritionPage />, { routerEntries: ["/nutrition#nutrition-supplements"] });
    const product = await screen.findByRole("combobox", { name: i18n.t(strings.nutritionPage.productRevision) });
    expect(within(product).getByRole("option", { name: "D3 softgel · revision 3 · Vitamin D" })).toHaveValue("catalog:vitamin-d:3");
  });

  it("keeps an empty account honest and saves only an entered target", async () => {
    renderWithProviders(<NutritionPage />, { routerEntries: ["/nutrition#nutrition-targets"] });
    await waitFor(() => expect(screen.getByText(i18n.t(strings.nutritionPage.noTargets))).toBeInTheDocument());
    expect(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.saveTarget) })).toBeDisabled();
    await userEvent.type(screen.getByLabelText(i18n.t(strings.nutritionPage.minimumInput, { nutrient: i18n.t(strings.nutritionPage.names.protein), unit: "g" })), "80");
    await userEvent.selectOptions(screen.getByLabelText(i18n.t(strings.nutritionPage.priority)), "required");
    createTarget.mockResolvedValue({ id: "t1", revision: 1n, nutrientId: "protein", lower: "80", upper: "unknown", period: "local_day", scope: "planned_day", enforcement: "required", provenance: "user_assertion", effectiveFrom: "2026-09-18T00:00:00Z", effectiveTo: "", active: true });
    await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.saveTarget) }));
    expect(createTarget).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", nutrientId: "protein", lower: "80", upper: "unknown", enforcement: "required" }));
    await waitFor(() => expect(screen.getByRole("listitem")).toHaveTextContent(/Protein.*required/));
  });

  it("keeps rejected bounds editable and applies the corrected micronutrient range to the selected local-day scope", async () => {
    const user = userEvent.setup();
    const today = localDateString();
    createTarget.mockRejectedValueOnce(new Error("The minimum must be at or below the maximum.")).mockResolvedValueOnce({
      id: "t2", revision: 1n, nutrientId: "folate_equivalents", lower: "300.5", upper: "400",
      period: "local_day", scope: "expected_day", enforcement: "informational", provenance: "user_assertion",
      effectiveFrom: `${today}T00:00:00Z`, effectiveTo: "", active: true,
    });
    renderWithProviders(<NutritionPage />, { routerEntries: ["/nutrition#nutrition-targets"] });
    await user.selectOptions(await screen.findByLabelText(i18n.t(strings.nutritionPage.nutrient)), "folate_equivalents");
    await user.selectOptions(screen.getByLabelText(i18n.t(strings.nutritionPage.applicableScope)), "expected");
    expect(screen.queryByLabelText(i18n.t(strings.nutritionPage.priority))).not.toBeInTheDocument();
    const minimum = screen.getByLabelText(i18n.t(strings.nutritionPage.minimumInput, { nutrient: i18n.t(strings.nutritionPage.names.folate_equivalents), unit: "µg" }));
    const maximum = screen.getByLabelText(i18n.t(strings.nutritionPage.maximumInput, { nutrient: i18n.t(strings.nutritionPage.names.folate_equivalents), unit: "µg" }));
    await user.type(minimum, "500");
    await user.type(maximum, "400");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.saveTarget) }));
    expect(await screen.findByRole("alert")).toHaveTextContent("The minimum must be at or below the maximum.");
    expect(minimum).toHaveValue(500);
    expect(maximum).toHaveValue(400);
    expect(screen.getByText(i18n.t(strings.nutritionPage.noTargets))).toBeInTheDocument();
    expect(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.planned) })).toHaveAttribute("aria-pressed", "true");

    await user.clear(minimum);
    await user.type(minimum, "300.5");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.saveTarget) }));
    expect(createTarget).toHaveBeenLastCalledWith(expect.objectContaining({
      nutrientId: "folate_equivalents", lower: "300.5", upper: "400", period: "local_day",
      scope: "expected_day", enforcement: "informational", effectiveFrom: `${today}T00:00:00Z`,
    }));
    expect(await screen.findByRole("list", { name: i18n.t(strings.nutritionPage.targetList) })).toHaveTextContent("Folate equivalents");
    expect(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.expected) })).toHaveAttribute("aria-pressed", "true");
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    await waitFor(() => expect(getCoverage).toHaveBeenCalledTimes(2));
  });

  it("shows the previous seven days, today and six planned days with one coverage request", async () => {
    const days = Array.from({ length: 14 }, (_, index) => {
      const date = new Date();
      date.setDate(date.getDate() + index - 7);
      const energy = { nutrientId: "energy_kcal", known: "2000", unit: "kcal", complete: true };
      return create(DailyCoverageSchema, {
        date: localDateString(date),
        planned: { nutrients: [energy] },
        recorded: { nutrients: [{ ...energy, targets: [{ status: index === 0 ? "fail" : "pass" }] }] },
      });
    });
    getCoverage.mockResolvedValue(days);
    renderWithProviders(<NutritionPage />);
    expect(await screen.findByText(i18n.t(strings.nutritionPage.rangeSummary, { days: 6 }))).toBeVisible();
    expect(screen.getAllByRole("button", { name: /2,000 kcal/ })).toHaveLength(14);
    expect(getCoverage).toHaveBeenCalledWith(expect.objectContaining({
      fromDate: days[0]?.date, toDate: days[13]?.date,
    }));
  });

  it("selects earlier coverage without treating missing energy as zero", async () => {
    const yesterday = new Date();
    yesterday.setDate(yesterday.getDate() - 1);
    getCoverage.mockResolvedValue([
      create(DailyCoverageSchema, { date: localDateString(yesterday), planned: { nutrients: [
        { nutrientId: "energy_kcal", known: "0", unit: "kcal", complete: true },
        { nutrientId: "protein", known: "77", unit: "g", complete: true },
      ] } }),
      create(DailyCoverageSchema, { date: localDateString(), planned: {} }),
    ]);
    renderWithProviders(<NutritionPage />);
    expect(await screen.findByRole("button", { name: /Unknown/i })).toHaveAttribute("aria-pressed", "true");
    await userEvent.click(screen.getByRole("button", { name: /0 kcal/ }));
    await userEvent.click(screen.getByText(i18n.t(strings.nutritionPage.dailyCoverage), { selector: "summary" }));
    expect(screen.getByText(/^77 g$/, { selector: "strong" })).toBeVisible();
    expect(getCoverage).toHaveBeenCalledTimes(1);
  });

  it("shows the three daily scopes independently and keeps zero distinct from an unknown amount", async () => {
    const user = userEvent.setup();
    const protein = (known: string, complete: boolean) => create(CoverageSliceSchema, {
      nutrients: [{ nutrientId: "protein", known, unit: "g", complete }],
    });
    getCoverage.mockResolvedValue([create(DailyCoverageSchema, {
      date: localDateString(), planned: protein("85", true), recorded: protein("0", true), expected: protein("unknown", false),
    })]);
    renderWithProviders(<NutritionPage />);
    const coverage = within(await screen.findByRole("region", { name: i18n.t(strings.nutritionPage.dailyCoverage) }));
    expect(await coverage.findByText(/^85 g$/)).toBeVisible();
    await user.click(coverage.getByRole("button", { name: i18n.t(strings.nutritionPage.recorded) }));
    expect(coverage.getByText(/^0 g$/)).toBeVisible();
    expect(coverage.queryByText(/^85 g$/)).not.toBeInTheDocument();
    expect(coverage.getByText(/you’ve logged/)).toBeVisible();
    await user.click(coverage.getByRole("button", { name: i18n.t(strings.nutritionPage.expected) }));
    expect(coverage.getByText(i18n.t(strings.nutritionPage.unknown))).toBeVisible();
    expect(coverage.queryByText(/^0 g$/)).not.toBeInTheDocument();
    expect(coverage.getByText(/remaining planned food/)).toBeVisible();
    expect(getCoverage).toHaveBeenCalledTimes(1);
    expect(recordIntake).not.toHaveBeenCalled();
  });
  it("records actual intake separately from targets", async () => {
    recordIntake.mockResolvedValue({ id: "e1", date: "2026-09-18", recipeId: "", recipeRevision: 0n, nutrientId: "protein", amount: "41.5", unit: "g", reason: "user-recorded intake", correctionOf: "", recordedAt: "" });
    renderWithProviders(<NutritionPage />);
    await waitFor(() => expect(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.recordIntake) })).toBeInTheDocument());
    await userEvent.type(screen.getByLabelText(i18n.t(strings.nutritionPage.intakeAmount, { nutrient: i18n.t(strings.nutritionPage.names.protein), unit: "g" })), "41.5");
    await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.recordIntake) }));
    expect(recordIntake).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", nutrientId: "protein", amount: "41.5", unit: "g" }));
    await waitFor(() => expect(screen.getByRole("list", { name: i18n.t(strings.nutritionPage.intakeHistory) })).toHaveTextContent("41.5 g"));
  });
  it("shows known subtotals and scope-specific target evidence", async () => {
    getCoverage.mockResolvedValue([{ planned: { nutrients: [{
      nutrientId: "protein", known: "41.5", unit: "g", complete: false,
      unresolved: ["dinner: missing ingredient evidence"], sources: [], targets: [{ provenance: "user_assertion", lower: "80", upper: "unknown", status: "unknown", reason: "partial" }],
    }], contributions: [], unresolved: [] } }]);
    renderWithProviders(<NutritionPage />);
    expect(await screen.findByText(/^41\.5 g$/)).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.nutritionPage.unresolvedTarget))).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.nutritionPage.subtotal))).toBeInTheDocument();
    await userEvent.click(screen.getByText(i18n.t(strings.nutritionPage.evidenceFor, { nutrient: i18n.t(strings.nutritionPage.names.protein) })));
    expect(screen.getByText(/^dinner: missing ingredient evidence$/)).toBeVisible();
  });
  it("refreshes coverage after recording intake and keeps read failures explicit", async () => {
    getCoverage.mockResolvedValueOnce([]).mockRejectedValueOnce(new Error("offline"));
    recordIntake.mockResolvedValue({ id: "e2", date: "2026-09-18", recipeId: "", recipeRevision: 0n, nutrientId: "protein", amount: "41.5", unit: "g", reason: "user-recorded intake", correctionOf: "", recordedAt: "" });
    renderWithProviders(<NutritionPage />);
    await userEvent.type(await screen.findByLabelText(i18n.t(strings.nutritionPage.intakeAmount, { nutrient: i18n.t(strings.nutritionPage.names.protein), unit: "g" })), "41.5");
    await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.recordIntake) }));
    await waitFor(() => expect(screen.getByRole("list", { name: i18n.t(strings.nutritionPage.intakeHistory) })).toHaveTextContent("41.5 g"));
    expect(await screen.findByText(i18n.t(strings.nutritionPage.coverageUnavailable))).toBeInTheDocument();
    expect(getCoverage).toHaveBeenCalledTimes(2);
  });

  it("appends a retriable intake correction and preserves the superseded event for review", async () => {
    const user = userEvent.setup();
    const event: IntakeEvent = {
      id: "original", date: "2026-09-18", recipeId: "breakfast", recipeRevision: 3n, nutrientId: "vitamin_b12",
      amount: "8", unit: "ug", reason: "", correctionOf: "", recordedAt: "",
    };
    listIntakes.mockResolvedValue([event]);
    recordIntake.mockRejectedValueOnce(new Error("Connection interrupted.")).mockResolvedValueOnce({
      ...event, id: "replacement", amount: "4.5", correctionOf: event.id, reason: "user-entered correction",
    });
    renderWithProviders(<NutritionPage />);
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.nutritionPage.correctEvent, { nutrient: i18n.t(strings.nutritionPage.names.vitamin_b12), date: "2026-09-18" }) }));
    expect(screen.queryByLabelText(i18n.t(strings.nutritionPage.intakeDate))).not.toBeInTheDocument();
    const amount = screen.getByLabelText(i18n.t(strings.nutritionPage.correctAmount, { nutrient: i18n.t(strings.nutritionPage.names.vitamin_b12), unit: "µg" }));
    expect(amount).toHaveFocus();
    expect(amount).toHaveValue("8");
    await user.clear(amount);
    await user.type(amount, "4.5");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.saveCorrection) }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Connection interrupted.");
    expect(amount).toHaveValue("4.5");
    expect(screen.queryByText(i18n.t(strings.nutritionPage.superseded))).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.saveCorrection) }));
    const request = requireValue(recordIntake.mock.calls.at(0)?.at(0), "recorded intake request");
    expect(request).toMatchObject({
      id: expect.any(String), date: event.date, recipeId: event.recipeId, recipeRevision: event.recipeRevision,
      nutrientId: "vitamin_b12", amount: "4.5", unit: "ug", correctionOf: "original",
    });
    expect(recordIntake).toHaveBeenLastCalledWith(request);
    const history = within(screen.getByRole("list", { name: i18n.t(strings.nutritionPage.intakeHistory) }));
    const [current, original] = history.getAllByRole("listitem");
    expect(current).toHaveTextContent("Vitamin B12: 4.5 µg");
    expect(original).toHaveTextContent("Vitamin B12: 8 µg");
    expect(original).toHaveTextContent("Superseded");
    expect(history.getAllByRole("button")).toHaveLength(1);
    expect(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.recorded) })).toHaveAttribute("aria-pressed", "true");
    await waitFor(() => expect(getCoverage).toHaveBeenCalledTimes(2));
  });

  it("accepts decimal intake of another registered nutrient and rejects future dates from the form", async () => {
    const user = userEvent.setup();
    const today = localDateString();
    recordIntake.mockResolvedValue({
      id: "e3", date: today, recipeId: "", recipeRevision: 0n, nutrientId: "omega3_epa",
      amount: "0.125", unit: "g", reason: "user-recorded intake", correctionOf: "", recordedAt: "",
    });
    renderWithProviders(<NutritionPage />);
    await user.selectOptions(await screen.findByLabelText(i18n.t(strings.nutritionPage.intakeNutrient)), "omega3_epa");
    const date = screen.getByLabelText(i18n.t(strings.nutritionPage.intakeDate));
    const save = screen.getByRole("button", { name: i18n.t(strings.nutritionPage.recordIntake) });
    fireEvent.change(date, { target: { value: "2999-01-01" } });
    await user.type(screen.getByLabelText(i18n.t(strings.nutritionPage.intakeAmount, { nutrient: i18n.t(strings.nutritionPage.names.omega3_epa), unit: "g" })), "0.125");
    expect(save).toBeDisabled();
    expect(recordIntake).not.toHaveBeenCalled();
    fireEvent.change(date, { target: { value: today } });
    await user.click(save);
    expect(recordIntake).toHaveBeenCalledWith(expect.objectContaining({ date: today, nutrientId: "omega3_epa", amount: "0.125", unit: "g" }));
    expect(await screen.findByRole("list", { name: i18n.t(strings.nutritionPage.intakeHistory) })).toHaveTextContent("Omega-3 EPA: 0.125 g");
  });
  it("surfaces a load failure instead of rendering an empty nutrition state", async () => {
    listTargets.mockRejectedValue(new Error("offline"));
    renderWithProviders(<NutritionPage />);
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("offline"));
  });
  it("creates and pauses a confirmed supplement schedule without rewriting intake", async () => {
    const today = localDateString();
    createSupplementSchedule.mockResolvedValue({ id: "s1", revision: 1n, productRevisionId: "omega-1", dose: "1", doseUnit: "capsule", localTimes: [], weekdays: [0, 1, 2, 3, 4, 5, 6], startDate: "2026-09-18", endDate: "", paused: false, confirmed: true, createdAt: "" });
    updateSupplementSchedule.mockResolvedValue({ id: "s1", revision: 2n, productRevisionId: "omega-1", dose: "1", doseUnit: "capsule", localTimes: [], weekdays: [0, 1, 2, 3, 4, 5, 6], startDate: "2026-09-18", endDate: "", paused: true, confirmed: true, createdAt: "" });
    renderWithProviders(<NutritionPage />, { routerEntries: ["/nutrition#nutrition-supplements"] });
    await waitFor(() => expect(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.saveSchedule) })).toBeInTheDocument());
    await userEvent.selectOptions(screen.getByLabelText(i18n.t(strings.nutritionPage.productRevision)), "manual");
    await userEvent.type(screen.getByLabelText(i18n.t(strings.nutritionPage.productReference)), "omega-1");
    await userEvent.type(screen.getByLabelText(i18n.t(strings.nutritionPage.dose)), "1");
    const unit = screen.getByLabelText(i18n.t(strings.nutritionPage.doseUnit));
    await userEvent.clear(unit);
    await userEvent.type(unit, "capsule");
    fireEvent.change(within(screen.getByRole("region", { name: i18n.t(strings.nutritionPage.supplementSchedule) })).getByLabelText(i18n.t(strings.nutritionPage.startDate)), { target: { value: "" } });
    expect(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.saveSchedule) })).toBeDisabled();
    fireEvent.change(within(screen.getByRole("region", { name: i18n.t(strings.nutritionPage.supplementSchedule) })).getByLabelText(i18n.t(strings.nutritionPage.startDate)), { target: { value: today } });
    await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.saveSchedule) }));
    expect(createSupplementSchedule).toHaveBeenCalledWith(expect.objectContaining({ doseUnit: "capsule", startDate: today }));
    await waitFor(() => expect(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.pause) })).toBeInTheDocument());
    await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.pause) }));
    expect(updateSupplementSchedule).toHaveBeenCalledWith(expect.objectContaining({ id: "s1", expectedRevision: 1n, paused: true }));
    expect(await screen.findByRole("button", { name: i18n.t(strings.nutritionPage.resume) })).toBeVisible();
    await waitFor(() => expect(getCoverage).toHaveBeenCalledTimes(3));
    expect(recordIntake).not.toHaveBeenCalled();
  });
  it("creates an open routine slot and previews generated occurrences", async () => {
    createRoutineTemplate.mockResolvedValue({ id: "r1", revision: 1n, slotName: "breakfast", recipeId: "", quantity: "1", weekdays: [0, 1, 2, 3, 4, 5, 6], startDate: "2026-09-18", endDate: "", mode: "open", active: true });
    generateRoutineOccurrences.mockResolvedValue([{ date: "2026-09-18", slotName: "breakfast", recipeId: "", quantity: "1", templateId: "r1", templateRevision: 1n, mode: "open" }]);
    renderWithProviders(<NutritionPage />, { routerEntries: ["/nutrition#nutrition-targets"] });
    await waitFor(() => expect(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.saveRoutine) })).toBeInTheDocument());
    await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.saveRoutine) }));
    await waitFor(() => expect(screen.getByRole("list", { name: i18n.t(strings.nutritionPage.routines) })).toHaveTextContent(i18n.t(strings.nutritionPage.openSlot)));
    await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.previewToday) }));
    await waitFor(() => expect(screen.getByRole("list", { name: i18n.t(strings.nutritionPage.routineOccurrences) })).toHaveTextContent("breakfast"));
  });
  it("surfaces routine preview failures without claiming a result", async () => {
    generateRoutineOccurrences.mockRejectedValue(new Error("preview unavailable"));
    renderWithProviders(<NutritionPage />, { routerEntries: ["/nutrition#nutrition-targets"] });
    await waitFor(() => expect(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.previewToday) })).toBeInTheDocument());
    await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.previewToday) }));
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("preview unavailable"));
    expect(screen.queryByRole("list", { name: i18n.t(strings.nutritionPage.routineOccurrences) })).not.toBeInTheDocument();
  });
  it("surfaces routine save failures without adding a phantom slot", async () => {
    createRoutineTemplate.mockRejectedValue(new Error("save unavailable"));
    renderWithProviders(<NutritionPage />, { routerEntries: ["/nutrition#nutrition-targets"] });
    await waitFor(() => expect(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.saveRoutine) })).toBeInTheDocument());
    await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.saveRoutine) }));
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("save unavailable"));
    expect(screen.queryByRole("list", { name: i18n.t(strings.nutritionPage.routines) })).not.toBeInTheDocument();
  });
  it("saves a fixed routine slot when a recipe is supplied", async () => {
    createRoutineTemplate.mockResolvedValue({ id: "r2", revision: 1n, slotName: "dinner", recipeId: "recipe-1", quantity: "2", weekdays: [0, 1, 2, 3, 4, 5, 6], startDate: "2026-09-18", endDate: "", mode: "fixed", active: true });
    renderWithProviders(<NutritionPage />, { routerEntries: ["/nutrition#nutrition-targets"] });
    await waitFor(() => expect(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.saveRoutine) })).toBeInTheDocument());
    await userEvent.clear(screen.getByLabelText(i18n.t(strings.nutritionPage.mealSlot)));
    await userEvent.type(screen.getByLabelText(i18n.t(strings.nutritionPage.mealSlot)), "dinner");
    await userEvent.type(screen.getByLabelText(i18n.t(strings.nutritionPage.recipeId)), "recipe-1");
    await userEvent.clear(screen.getByLabelText(i18n.t(strings.nutritionPage.quantity)));
    await userEvent.type(screen.getByLabelText(i18n.t(strings.nutritionPage.quantity)), "2");
    const start = within(screen.getByRole("region", { name: i18n.t(strings.nutritionPage.dailyRoutine) })).getByLabelText(i18n.t(strings.nutritionPage.startDate));
    fireEvent.change(start, { target: { value: "" } });
    expect(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.saveRoutine) })).toBeDisabled();
    fireEvent.change(start, { target: { value: "2026-09-18" } });
    await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.nutritionPage.saveRoutine) }));
    await waitFor(() => expect(screen.getByRole("list", { name: i18n.t(strings.nutritionPage.routines) })).toHaveTextContent("recipe-1"));
    expect(createRoutineTemplate).toHaveBeenCalledWith(expect.objectContaining({ recipeId: "recipe-1", mode: "fixed", quantity: "2", startDate: "2026-09-18" }));
    await waitFor(() => expect(getCoverage).toHaveBeenCalledTimes(2));
  });
});
