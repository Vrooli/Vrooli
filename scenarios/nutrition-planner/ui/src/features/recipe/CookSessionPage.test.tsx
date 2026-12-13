import { beforeEach, describe, expect, it, vi } from "vitest";
import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { CookingSessionSchema, TimerSchema } from "@vrooli/proto-types/nutrition-planner/v1/cooking/cooking_pb";
import { RecipeIngredientSchema, RecipeMethodSchema, RecipeSchema, RecipeStepSchema } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { renderWithProviders } from "../../test-utils";
import { requireArrayItem, requireHTMLElement, requireValue } from "../../test-utils/assertions";
import { TestAppRouter } from "../../app/routes";
import { i18n } from "../../i18n";
import { strings } from "../../consts/strings";
import { CookSessionPage } from "./CookSessionPage";
import { sessionNoticeKey, timerDraftKey } from "./cookTimerIntents";
import { RecipeDetailPage } from "./RecipeDetailPage";

type SaveCookingInput = Parameters<typeof import("../../api/cooking").saveCookingSession>[0];
type CookingSession = Awaited<ReturnType<typeof import("../../api/cooking").getCookingSession>>;

const getCookingSession = vi.hoisted(() => vi.fn<typeof import("../../api/cooking").getCookingSession>());
const syncCookingTimers = vi.hoisted(() => vi.fn());
const saveCookingSession = vi.hoisted(() => vi.fn<typeof import("../../api/cooking").saveCookingSession>());
const startCookingSession = vi.hoisted(() => vi.fn());
const listCookingSessions = vi.hoisted(() => vi.fn());
const getRecipeRevision = vi.hoisted(() => vi.fn());
const listInventoryBatches = vi.hoisted(() => vi.fn());
const prepareInventoryBatch = vi.hoisted(() => vi.fn());
const correctInventoryBatchYield = vi.hoisted(() => vi.fn());
const previewBatchPreparation = vi.hoisted(() => vi.fn());
const getPreparedCoverage = vi.hoisted(() => vi.fn());
vi.mock("../../api/cooking", () => ({ getCookingSession, syncCookingTimers, saveCookingSession, startCookingSession, listCookingSessions }));
vi.mock("../../api/inventory", () => ({ listInventoryBatches, prepareInventoryBatch, previewBatchPreparation, correctInventoryBatchYield }));
vi.mock("../../api/planning", async (importOriginal) => ({ ...await importOriginal<typeof import("../../api/planning")>(), getPreparedCoverage }));
vi.mock("../../api/recipes", () => ({ getRecipeRevision }));
vi.mock("../../api/workspace", () => ({ ensureWorkspace: vi.fn().mockResolvedValue({ id: "w1" }) }));

const recipe = create(RecipeSchema, { id: "r1", revision: 3n, name: "Bean soup", canonicalYield: "4", servingUnit: "bowls", ingredients: [{ id: "beans", name: "Beans", amount: "2", unit: "cup" }], methods: [{ id: "stove", name: "Stovetop", steps: [{ id: "chop", instruction: "Chop vegetables" }, { id: "simmer", instruction: "Simmer for ten minutes" }] }] });
const firstStepTitle = requireValue(requireArrayItem(recipe.methods, 0, "recipe method").steps.at(0), "first recipe step").instruction;
const timerActionName = (action: string, step = firstStepTitle) => i18n.t(strings.cook.timerActionFor, { action, step });
const session = create(CookingSessionSchema, { id: "cook-1", workspaceId: "w1", recipeId: "r1", recipeRevision: 3n, methodId: "stove", scale: "4", currentStepIndex: 0, status: "active", version: 1n });

describe("CookSessionPage", () => {
  it("explains that timer controls wait for server clock confirmation", async () => {
    syncCookingTimers.mockImplementation(() => new Promise(() => {}));
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    expect(await screen.findByText(i18n.t(strings.cook.timerClockChecking))).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Start timer for this step" })).toBeDisabled();
  });

  async function confirmReviewedBatch(user: ReturnType<typeof userEvent.setup>) {
    const button = screen.getByRole("button", { name: /Record batch/ });
    await waitFor(() => expect(button).toBeEnabled());
    await user.click(button);
  }

  beforeEach(() => {
    previewBatchPreparation.mockReset().mockResolvedValue({ reviewToken: "reviewed-stock", stockChanges: [], alreadyRecorded: false });
  });
  beforeEach(async () => { await i18n.changeLanguage("en"); localStorage.clear(); vi.clearAllMocks(); getCookingSession.mockResolvedValue(session); getRecipeRevision.mockResolvedValue(recipe); listInventoryBatches.mockResolvedValue([]); getPreparedCoverage.mockResolvedValue({ revision: 1n, groups: [] }); prepareInventoryBatch.mockResolvedValue({ id: "cook-session:cook-1", recipeId: "r1", recipeRevision: 3n, yieldAmount: "5", availableAmount: "5", unit: "bowls" }); saveCookingSession.mockImplementation((input: SaveCookingInput) => Promise.resolve(create(CookingSessionSchema, { ...session, currentStepIndex: input.currentStepIndex, completedSteps: input.completedSteps, timers: input.timers, status: input.finish ? "finished" : input.status ?? session.status, actualYield: input.actualYield ?? "", yieldUnit: input.yieldUnit ?? "", version: input.expectedVersion + 1n }))); });


  beforeEach(() => {
    syncCookingTimers.mockImplementation(async () => {
      const lastReadResult = getCookingSession.mock.results.at(-1)?.value;
      const lastRead = lastReadResult ? await lastReadResult : undefined;
      const lastSaveResult = saveCookingSession.mock.results.at(-1)?.value;
      const lastSave = lastSaveResult ? await lastSaveResult.catch(() => undefined) : undefined;
      const observed: CookingSession = lastSave && (!lastRead || lastSave.version > lastRead.version) ? lastSave : lastRead ?? session;
      const now = Date.now();
      const timers = observed.timers.map((timer) => {
        const deadline = Date.parse(timer.startedAt) + Number(timer.durationSeconds - timer.elapsedSeconds) * 1000;
        return !timer.pausedAt && !timer.expiredAt && deadline <= now ? { ...timer, expiredAt: new Date(deadline).toISOString() } : timer;
      });
      return { session: create(CookingSessionSchema, { ...observed, timers }), serverNow: new Date(now).toISOString() };
    });
  });

  it("shows the resumed cue only when a saved session is reopened", async () => {
    const user = userEvent.setup();
    listCookingSessions.mockResolvedValue([]);
    startCookingSession.mockResolvedValue(session);
    const launch = renderWithProviders(<MemoryRouter initialEntries={["/recipes/r1/revisions/3"]}>
      <Routes>
        <Route path="/recipes/:id/revisions/:revision" element={<RecipeDetailPage />} />
        <Route path="/cook/:sessionId" element={<CookSessionPage />} />
      </Routes>
    </MemoryRouter>, { withoutRouter: true });
    await user.click(await screen.findByRole("button", { name: "Start cooking" }));
    await screen.findByRole("heading", { name: "Chop vegetables" });
    expect(screen.queryByLabelText(i18n.t(strings.cook.sessionResumed))).not.toBeInTheDocument();
    expect(startCookingSession).toHaveBeenCalledTimes(1);

    launch.unmount();
    getCookingSession.mockResolvedValue(create(CookingSessionSchema, { ...session, version: 4n, currentStepIndex: 1, completedSteps: ["chop"] }));
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    const reopened = await screen.findByLabelText(i18n.t(strings.cook.sessionResumed));
    expect(reopened).toHaveTextContent("1 of 2 steps completed · Current step 2");
    expect(screen.getByRole("heading", { name: "Simmer for ten minutes" })).toBeInTheDocument();
    expect(saveCookingSession).not.toHaveBeenCalled();
  });

  it("[REQ:COOK-001] keeps an active session on its pinned recipe revision after a recipe edit", async () => {
    const edited = create(RecipeSchema, {
      ...recipe, revision: 4n, name: "Bean soup updated",
      methods: [create(RecipeMethodSchema, { id: "stove", name: "Updated stovetop", steps: [create(RecipeStepSchema, { id: "new-step", instruction: "Use the new method" })] })],
    });
    getRecipeRevision.mockImplementation((_workspaceId, _recipeId, revision) => Promise.resolve(revision === 3n ? recipe : edited));
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });

    expect(await screen.findByRole("heading", { name: "Chop vegetables" })).toBeInTheDocument();
    expect(getRecipeRevision).toHaveBeenCalledWith("w1", "r1", 3n);
    expect(getRecipeRevision).not.toHaveBeenCalledWith("w1", "r1", 4n);
    expect(screen.getByText(/Revision 3 · Stovetop/)).toBeInTheDocument();
    expect(screen.queryByText(/Use the new method/)).not.toBeInTheDocument();
  });

  it("[REQ:COOK-001] pauses cooking durably without changing progress or timers", async () => {
    const runningTimer = create(TimerSchema, { id: "timer-1", stepId: "chop", durationSeconds: 600n, startedAt: new Date(Date.now() + 60 * 60 * 1000).toISOString() });
    const cooking = create(CookingSessionSchema, { ...session, currentStepIndex: 1, completedSteps: ["chop"], timers: [runningTimer] });
    getCookingSession.mockResolvedValue(cooking);
    saveCookingSession.mockImplementation((input: SaveCookingInput) => Promise.resolve(create(CookingSessionSchema, {
      ...cooking, status: input.status ?? "active", currentStepIndex: input.currentStepIndex, completedSteps: input.completedSteps,
      timers: input.timers, version: input.expectedVersion + 1n,
    })));
    const user = userEvent.setup();
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    expect(await screen.findByRole("note")).toHaveTextContent(i18n.t(strings.cook.pauseTimersNote));
    await user.click(await screen.findByRole("button", { name: "Pause cooking" }));
    await waitFor(() => expect(saveCookingSession).toHaveBeenCalledWith(expect.objectContaining({
      status: "paused", currentStepIndex: 1, completedSteps: ["chop"],
      timers: [expect.objectContaining({ id: "timer-1", startedAt: runningTimer.startedAt, pausedAt: "" })],
    })));
    await waitFor(() => expect(screen.queryByRole("heading", { name: "Chop vegetables" })).not.toBeInTheDocument());
  });

  it("[REQ:COOK-001] confirms abandonment, preserves history, and records no food or stock", async () => {
    const user = userEvent.setup();
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    const abandonTrigger = await screen.findByRole("button", { name: "Abandon session" });
    await user.click(abandonTrigger);
    const dialog = screen.getByRole("alertdialog", { name: "Abandon this cooking session?" });
    expect(dialog).toHaveAttribute("data-rcl-alert-dialog", "true");
    expect(dialog).toHaveTextContent("Completed steps will stay in history");
    expect(dialog).toHaveTextContent("Running timers will pause");
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument());
    expect(saveCookingSession).not.toHaveBeenCalled();

    await user.click(abandonTrigger);
    const confirmation = screen.getByRole("alertdialog", { name: "Abandon this cooking session?" });
    await user.click(within(confirmation).getByRole("button", { name: "Abandon session" }));
    await waitFor(() => expect(saveCookingSession).toHaveBeenCalledWith(expect.objectContaining({ status: "abandoned" })));
    expect(prepareInventoryBatch).not.toHaveBeenCalled();
    await waitFor(() => expect(screen.queryByRole("heading", { name: "Chop vegetables" })).not.toBeInTheDocument());
  });

  it("[REQ:COOK-002] shows persisted step completion in the wide step rail", async () => {
    const fallback = window.matchMedia.bind(window);
    const viewport = vi.spyOn(window, "matchMedia").mockImplementation((query) => {
      const result = fallback(query);
      if (query === "(min-width: 1120px)") Object.defineProperty(result, "matches", { value: true });
      return result;
    });
    try {
      getCookingSession.mockResolvedValue(create(CookingSessionSchema, { ...session, currentStepIndex: 1, completedSteps: ["chop"] }));
      const user = userEvent.setup();
      renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
      const rail = within(await screen.findByRole("navigation", { name: "Cooking steps" }));
      expect(rail.getByRole("button", { name: /Step 2 · Current Simmer for ten minutes Not completed/ })).toHaveAttribute("aria-current", "step");
      expect(screen.queryByRole("button", { name: "View all steps" })).not.toBeInTheDocument();
      await user.click(rail.getByRole("button", { name: /Step 1 Chop vegetables Completed/ }));
      expect(await screen.findByRole("heading", { name: "Chop vegetables" })).toBeInTheDocument();
      expect(rail.getByRole("button", { name: /Step 1 · Current Chop vegetables Completed/ })).toHaveAttribute("aria-current", "step");
      expect(saveCookingSession).toHaveBeenCalledWith(expect.objectContaining({ currentStepIndex: 0, completedSteps: ["chop"] }));
    } finally {
      viewport.mockRestore();
    }
  });

  it("[REQ:COOK-002] keeps navigation separate from explicit step completion", async () => {
    const user = userEvent.setup();
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await screen.findByRole("heading", { name: "Chop vegetables" });
    await user.click(screen.getByRole("button", { name: "Next step" }));
    await waitFor(() => expect(saveCookingSession).toHaveBeenLastCalledWith(expect.objectContaining({ currentStepIndex: 1, completedSteps: [] })));
    await user.click(screen.getByRole("button", { name: "Mark step done" }));
    await waitFor(() => expect(saveCookingSession).toHaveBeenLastCalledWith(expect.objectContaining({ currentStepIndex: 1, completedSteps: ["simmer"] })));
  });

  it("[REQ:COOK-002] warns before completing a step with unfinished prerequisites and allows explicit override", async () => {
    const dependentRecipe = create(RecipeSchema, { ...recipe, methods: [create(RecipeMethodSchema, { id: "stove", name: "Stovetop", steps: [
      create(RecipeStepSchema, { id: "chop", instruction: "Chop vegetables" }),
      create(RecipeStepSchema, { id: "simmer", instruction: "Simmer for ten minutes", dependsOn: ["chop", "missing-step"] }),
    ] })] });
    getRecipeRevision.mockResolvedValue(dependentRecipe);
    getCookingSession.mockResolvedValue(create(CookingSessionSchema, { ...session, currentStepIndex: 1 }));
    const user = userEvent.setup();
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await screen.findByRole("heading", { name: "Simmer for ten minutes" });
    const markDone = screen.getByRole("button", { name: "Mark step done" });
    await user.click(markDone);
    const dialog = screen.getByRole("alertdialog", { name: i18n.t(strings.cook.stepPrerequisiteTitle) });
    expect(dialog).toHaveAttribute("data-rcl-alert-dialog", "true");
    expect(dialog).toHaveAccessibleDescription(i18n.t(strings.cook.stepPrerequisiteDescription, { steps: "Chop vegetables, missing step" }));
    expect(within(dialog).getByText(i18n.t(strings.cook.stepPrerequisiteDescription, { steps: "Chop vegetables, missing step" }))).toBeInTheDocument();
    await waitFor(() => expect(document.activeElement).toBe(within(dialog).getByRole("button", { name: i18n.t(strings.cook.stepPrerequisiteCancel) })));
    expect(saveCookingSession).not.toHaveBeenCalled();
    await user.click(within(dialog).getByRole("button", { name: i18n.t(strings.cook.stepPrerequisiteCancel) }));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument());
    expect(document.activeElement).toBe(markDone);
    expect(saveCookingSession).not.toHaveBeenCalled();

    await user.click(markDone);
    await user.click(screen.getByRole("button", { name: i18n.t(strings.cook.stepPrerequisiteOverride) }));
    await waitFor(() => expect(saveCookingSession).toHaveBeenLastCalledWith(expect.objectContaining({ completedSteps: ["simmer"] })));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument());
    expect(screen.getByRole("button", { name: i18n.t(strings.cook.stepDone) })).toHaveAttribute("aria-disabled", "true");
  });

  it("[REQ:COOK-002] completes a dependent step without warning when its prerequisite is already done", async () => {
    const dependentRecipe = create(RecipeSchema, { ...recipe, methods: [create(RecipeMethodSchema, { id: "stove", name: "Stovetop", steps: [
      create(RecipeStepSchema, { id: "chop", instruction: "Chop vegetables" }),
      create(RecipeStepSchema, { id: "simmer", instruction: "Simmer for ten minutes", dependsOn: ["chop"] }),
    ] })] });
    getRecipeRevision.mockResolvedValue(dependentRecipe);
    getCookingSession.mockResolvedValue(create(CookingSessionSchema, { ...session, currentStepIndex: 1, completedSteps: ["chop"] }));
    const user = userEvent.setup();
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await screen.findByRole("heading", { name: "Simmer for ten minutes" });
    await user.click(screen.getByRole("button", { name: "Mark step done" }));
    await waitFor(() => expect(saveCookingSession).toHaveBeenLastCalledWith(expect.objectContaining({ completedSteps: ["chop", "simmer"] })));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("shows only current-step linked ingredients scaled to the pinned session yield", async () => {
    const scopedRecipe = create(RecipeSchema, { ...recipe, canonicalYield: "4", ingredients: [
      create(RecipeIngredientSchema, { id: "beans", name: "Beans", amount: "2", unit: "cup", preparation: "rinsed" }),
      create(RecipeIngredientSchema, { id: "carrots", name: "Carrots", amount: "to taste" }),
      create(RecipeIngredientSchema, { id: "salt", name: "Salt", amount: "   " }),
      create(RecipeIngredientSchema, { id: "onions", name: "Onions", amount: "1", unit: "whole" }),
    ], methods: [create(RecipeMethodSchema, { id: "stove", name: "Stovetop", steps: [
      create(RecipeStepSchema, { id: "chop", instruction: "Chop vegetables", inputs: ["beans", "Carrots", "salt", "prepared-mixture"] }),
      create(RecipeStepSchema, { id: "simmer", instruction: "Simmer for ten minutes", inputs: ["onions"] }),
    ] })] });
    getRecipeRevision.mockResolvedValue(scopedRecipe);
    getCookingSession.mockResolvedValue(create(CookingSessionSchema, { ...session, scale: "6" }));
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    const linked = within(await screen.findByRole("region", { name: "Ingredients for this step" }));
    expect(within(linked.getByRole("list")).getAllByRole("listitem")[0]).toHaveTextContent(/Beans\s*rinsed\s*3 cup/);
    expect(within(linked.getByRole("list")).getAllByRole("listitem")[1]).toHaveTextContent(/Carrots\s*to taste/);
    expect(within(linked.getByRole("list")).getAllByRole("listitem")[2]).toHaveTextContent(/Salt\s*Amount unknown/);
    expect(linked.getByText(i18n.t(strings.recipe.unresolvedComponent, { id: "prepared-mixture" }))).toBeInTheDocument();
    expect(linked.queryByText(/Onions/)).not.toBeInTheDocument();
  });

  it("does not scale or guess quantities when recipe yield or session target is unknown", async () => {
    getRecipeRevision.mockResolvedValue(create(RecipeSchema, { ...recipe, canonicalYield: "", ingredients: [create(RecipeIngredientSchema, { id: "beans", name: "Beans", amount: "2", unit: "cup" })], methods: [create(RecipeMethodSchema, { id: "stove", name: "Stovetop", steps: [create(RecipeStepSchema, { id: "chop", instruction: "Chop vegetables", inputs: ["beans"] })] })] }));
    getCookingSession.mockResolvedValue(create(CookingSessionSchema, { ...session, scale: "unknown" }));
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    const linked = within(await screen.findByRole("region", { name: "Ingredients for this step" }));
    expect(within(linked.getByRole("list")).getByRole("listitem")).toHaveTextContent(/Beans\s*Amount unknown cup/);
  });

  it("[REQ:COOK-002] opens an accessible phone step list with persisted completion", async () => {
    const user = userEvent.setup();
    getCookingSession.mockResolvedValue(create(CookingSessionSchema, { ...session, completedSteps: ["chop"] }));
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    const opener = await screen.findByRole("button", { name: "View all steps" });
    await user.click(opener);
    const dialog = screen.getByRole("dialog", { name: "Cooking steps" });
    expect(dialog.closest("[data-rcl-responsive-dialog]")).toBeInTheDocument();
    expect(dialog).toBeInTheDocument();
    expect(within(dialog).getByRole("button", { name: /Step 1 · Current Chop vegetables Completed/ })).toBeInTheDocument();
    expect(within(dialog).getByRole("button", { name: /Step 2 Simmer for ten minutes Not completed/ })).toBeInTheDocument();
    const close = within(dialog).getByRole("button", { name: "Close step list" });
    await waitFor(() => expect(document.activeElement).toBe(close));
    await user.tab({ shift: true });
    expect(document.activeElement).toBe(within(dialog).getByRole("button", { name: /Step 2 Simmer for ten minutes Not completed/ }));
    await user.tab();
    expect(document.activeElement).toBe(close);
  });

  it("persists direct step navigation without changing completed steps and restores focus", async () => {
    const user = userEvent.setup();
    getCookingSession.mockResolvedValue(create(CookingSessionSchema, { ...session, completedSteps: ["chop"] }));
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    const opener = await screen.findByRole("button", { name: "View all steps" });
    await user.click(opener);
    await user.click(screen.getByRole("button", { name: /Step 2 Simmer for ten minutes Not completed/ }));
    await waitFor(() => expect(saveCookingSession).toHaveBeenLastCalledWith(expect.objectContaining({ currentStepIndex: 1, completedSteps: ["chop"] })));
    await waitFor(() => expect(document.activeElement).toBe(opener));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("closes the step list with Escape and returns focus to its opener", async () => {
    const user = userEvent.setup();
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    const opener = await screen.findByRole("button", { name: "View all steps" });
    await user.click(opener);
    const dialog = screen.getByRole("dialog", { name: "Cooking steps" });
    expect(within(dialog).getByRole("button", { name: "Close step list" })).toBeInTheDocument();
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    await waitFor(() => expect(document.activeElement).toBe(opener));
    await user.click(opener);
    await user.click(within(screen.getByRole("dialog", { name: "Cooking steps" })).getByRole("button", { name: "Close step list" }));
    await waitFor(() => expect(document.activeElement).toBe(opener));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(saveCookingSession).not.toHaveBeenCalled();
  });

  it("[REQ:COOK-003] saves running timers and restores them from the session after reload", async () => {
    const user = userEvent.setup();
    let persisted = session;
    getCookingSession.mockImplementation(() => Promise.resolve(persisted));
    saveCookingSession.mockImplementation((input: SaveCookingInput) => { persisted = create(CookingSessionSchema, { ...persisted, timers: input.timers, version: persisted.version + 1n }); return Promise.resolve(persisted); });
    const view = renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await user.click(await screen.findByRole("button", { name: "Timers" }));
    expect(screen.getByRole("heading", { name: "Timers" })).toHaveFocus();
    await user.type(screen.getByLabelText(i18n.t(strings.cook.timerMinutes)), "10");
    await user.click(screen.getByRole("button", { name: "Start timer for this step" }));
    await waitFor(() => expect(persisted.timers).toHaveLength(1));
    expect(persisted.timers[0]?.durationSeconds).toBe(600n);
    view.unmount();
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    expect((await screen.findByText("10:00")).parentElement).toHaveTextContent("Chop vegetables");
  });

  it("[REQ:COOK-006] keeps finishing without actual yield separate from Kitchen stock", async () => {
    const user = userEvent.setup();
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await user.click(await screen.findByRole("button", { name: "Finish without inventory" }));
    expect(await screen.findByText(/no stock change recorded/i)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Record batch" })).not.toBeInTheDocument();
    expect(prepareInventoryBatch).not.toHaveBeenCalled();
  });

  it("adds only the explicitly confirmed actual yield to Kitchen stock", async () => {
    const user = userEvent.setup();
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await screen.findByRole("heading", { name: "Chop vegetables" });
    await user.type(screen.getByRole("textbox", { name: "Actual yield" }), "5");
    await confirmReviewedBatch(user);
    await waitFor(() => expect(prepareInventoryBatch).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", eventId: "cook-yield:cook-1", batchId: "cook-session:cook-1", recipeId: "r1", recipeRevision: 3n, yieldAmount: "5", unit: "bowls", requirements: [{ itemId: "beans", amount: "2", unit: "cup" }] })));
    expect(await screen.findByRole("heading", { name: "Prepared batch recorded" })).toBeInTheDocument();
  });

  it("restores reviewed raw amounts offline and records corrections and omissions separately from yield", async () => {
    const online = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
    const ingredients = [
      ...recipe.ingredients,
      create(RecipeIngredientSchema, { id: "salt", name: "Salt", amount: "1", unit: "tsp" }),
      create(RecipeIngredientSchema, { id: "herbs", name: "Herbs", amount: "to taste", unit: "g" }),
      create(RecipeIngredientSchema, { id: "oil", name: "Oil", amount: "1" }),
    ];
    getRecipeRevision.mockResolvedValue(create(RecipeSchema, { ...recipe, ingredients }));
    try {
      const user = userEvent.setup();
      const first = renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
      await user.type(await screen.findByRole("textbox", { name: "Actual yield" }), "5");
      const beans = screen.getByRole("textbox", { name: "Beans" });
      expect(beans).toHaveValue("2");
      await user.clear(beans);
      await user.type(beans, "1.75");
      await user.clear(screen.getByRole("textbox", { name: "Salt" }));
      expect(screen.getByRole("textbox", { name: "Herbs" })).toHaveValue("");
      expect(screen.queryByRole("textbox", { name: "Oil" })).not.toBeInTheDocument();
      expect(screen.getByRole("button", { name: "Record batch" })).toBeDisabled();
      first.unmount();

      renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
      expect(await screen.findByRole("textbox", { name: "Beans" })).toHaveValue("1.75");
      expect(screen.getByRole("textbox", { name: "Salt" })).toHaveValue("");
      expect(screen.getByRole("textbox", { name: "Actual yield" })).toHaveValue("5");
      act(() => { online.mockReturnValue(true); window.dispatchEvent(new Event("online")); });
      expect(prepareInventoryBatch).not.toHaveBeenCalled();
      await confirmReviewedBatch(user);
      expect(await screen.findByRole("heading", { name: "Prepared batch recorded" })).toHaveFocus();
      expect(saveCookingSession).toHaveBeenCalledOnce();
      expect(prepareInventoryBatch).toHaveBeenCalledOnce();
      expect(prepareInventoryBatch).toHaveBeenCalledWith(expect.objectContaining({
        yieldAmount: "5", requirements: [{ itemId: "beans", amount: "1.75", unit: "cup" }],
      }));
    } finally { online.mockRestore(); }
  });

  it("checks for a committed batch after the stock receipt is lost and avoids repeating its raw deductions", async () => {
    const prepared = { id: "cook-session:cook-1", recipeId: "r1", recipeRevision: 3n, yieldAmount: "5", availableAmount: "5", unit: "bowls" };
    saveCookingSession.mockImplementationOnce((input: SaveCookingInput) => {
      const result = create(CookingSessionSchema, { ...session, actualYield: input.actualYield ?? "", yieldUnit: input.yieldUnit ?? "", version: 2n, status: "finished" });
      getCookingSession.mockResolvedValue(result);
      return Promise.resolve(result);
    });
    prepareInventoryBatch.mockRejectedValueOnce(new TypeError("Lost Kitchen receipt"));
    const user = userEvent.setup();
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await user.type(await screen.findByRole("textbox", { name: "Actual yield" }), "5");
    await confirmReviewedBatch(user);
    expect(await screen.findByRole("alert")).toHaveTextContent("Lost Kitchen receipt");
    expect(screen.getByRole("textbox", { name: "Beans" })).toBeDisabled();
    listInventoryBatches.mockResolvedValue([prepared]);
    await user.click(screen.getByRole("button", { name: "Check and confirm batch" }));
    expect(await screen.findByRole("heading", { name: "Prepared batch recorded" })).toBeInTheDocument();
    expect(listInventoryBatches).toHaveBeenLastCalledWith("w1", { fresh: true });
    expect(prepareInventoryBatch).toHaveBeenCalledOnce();
    expect(saveCookingSession).toHaveBeenCalledOnce();
  });

  it("reviews raw stock and meal coverage before confirmation and requires a fresh review after a conflict", async () => {
    const plannedId = "planned.2026-11-30.64696e6e6572.preview";
    const plannedSession = create(CookingSessionSchema, { ...session, id: plannedId });
    getCookingSession.mockResolvedValue(plannedSession);
    const dinner = { date: "2026-11-30", slotName: "dinner" };
    const lunch = { date: "2026-12-01", slotName: "lunch" };
    const coverage = {
      source: dinner, recipeId: "r1", recipeRevision: 3, recipeName: "Bean soup", unit: "serving",
      batchIds: ["cook-session:" + plannedId], available: "3", planned: "4", actual: "3", shortfall: "1",
      reservations: [
        { meal: dinner, planned: "2", covered: "2", taken: "0", shortfall: "0" },
        { meal: lunch, planned: "2", covered: "1", taken: "0", shortfall: "1" },
      ],
    };
    previewBatchPreparation.mockResolvedValue({ reviewToken: "before", stockChanges: [
      { itemId: "beans", unit: "cup", beforeAmount: "3", usedAmount: "2", afterAmount: "1" },
    ], coverage, alreadyRecorded: false });
    saveCookingSession.mockImplementationOnce((input: SaveCookingInput) => {
      const saved = create(CookingSessionSchema, { ...plannedSession, actualYield: "3", yieldUnit: input.yieldUnit ?? "", version: 2n, status: "finished" });
      getCookingSession.mockResolvedValue(saved);
      return Promise.resolve(saved);
    });
    prepareInventoryBatch.mockRejectedValueOnce(new ConnectError("the reviewed stock changed", Code.FailedPrecondition));
    const user = userEvent.setup();
    renderWithProviders(<TestAppRouter initialEntries={["/cook/" + plannedId]} />, { withoutRouter: true });
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.cook.finish) }));
    expect(screen.getByRole("heading", { name: i18n.t(strings.cook.finishReview) })).toHaveFocus();
    await user.type(screen.getByRole("textbox", { name: i18n.t(strings.cook.actualYield) }), "3.0");
    const stock = await screen.findByRole("region", { name: i18n.t(strings.cook.stockProjection) });
    expect(stock).toHaveTextContent("Before cooking3 cup");
    expect(stock).toHaveTextContent("After recording1 cup");
    expect(screen.getByRole("heading", { name: i18n.t(strings.cook.projectedShortfall, { amount: "1", unit: "serving" }) })).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.cook.reservationShort, { covered: "1", planned: "2", shortfall: "1", unit: "servings" }))).toBeInTheDocument();
    expect(screen.getByRole("button", { name: i18n.t(strings.cook.recordBatchReview, { slot: "Tuesday lunch" }) })).toBeEnabled();
    expect(saveCookingSession).not.toHaveBeenCalled();
    expect(prepareInventoryBatch).not.toHaveBeenCalled();

    await confirmReviewedBatch(user);
    expect(await screen.findByText(i18n.t(strings.cook.stockPreviewStale))).toBeVisible();
    expect(screen.getByRole("button", { name: /Record batch/ })).toBeDisabled();
    expect(prepareInventoryBatch).toHaveBeenLastCalledWith(expect.objectContaining({ reviewToken: "before", yieldAmount: "3" }));
    previewBatchPreparation.mockResolvedValueOnce({ reviewToken: "after", stockChanges: [
      { itemId: "beans", unit: "cup", beforeAmount: "4", usedAmount: "2", afterAmount: "2" },
    ], coverage, alreadyRecorded: false });
    await user.click(screen.getByRole("button", { name: i18n.t(strings.cook.refreshStockPreview) }));
    expect(await screen.findByRole("region", { name: i18n.t(strings.cook.stockProjection) })).toHaveTextContent("Before cooking4 cup");
    expect(prepareInventoryBatch).toHaveBeenCalledOnce();
    await confirmReviewedBatch(user);
    expect(await screen.findByRole("heading", { name: i18n.t(strings.cook.batchRecorded) })).toBeInTheDocument();
    expect(prepareInventoryBatch).toHaveBeenLastCalledWith(expect.objectContaining({ reviewToken: "after" }));
    expect(saveCookingSession).toHaveBeenCalledOnce();
  });

  it("uses the matching batch coverage and links to the affected Week meal", async () => {
    const plannedSession = "planned.2026-10-05.64696e6e6572.cook-1";
    const batch = { id: "cook-session:" + plannedSession, recipeId: "r1", recipeRevision: 3n, yieldAmount: "4", availableAmount: "3", unit: "serving" };
    const source = { date: "2026-10-05", slotName: "dinner" };
    const meal = { date: "2026-10-06", slotName: "lunch" };
    const group = { source, recipeId: "r1", recipeName: "Bean soup", recipeRevision: 3n, batchIds: [batch.id], planned: "5", actual: "4", available: "4", unit: "servings", shortfall: "1",
      reservations: [
        { meal: source, planned: "2", covered: "2", taken: "0", shortfall: "0", locked: false, canRepair: false, state: "covered" },
        { meal, planned: "3", covered: "2", taken: "0", shortfall: "1", locked: false, canRepair: true, state: "partial" },
      ],
    };
    getCookingSession.mockResolvedValue(create(CookingSessionSchema, { ...session, id: plannedSession, actualYield: "3", yieldUnit: "serving", status: "finished" }));
    listInventoryBatches.mockResolvedValue([batch]);
    getPreparedCoverage.mockResolvedValue({ revision: 1n, groups: [{ ...group, batchIds: ["another"], shortfall: "6" }, group] });
    renderWithProviders(<TestAppRouter initialEntries={["/cook/" + plannedSession]} />, { withoutRouter: true });
    expect(await screen.findByRole("heading", { name: "1 serving short for planned meals" })).toBeInTheDocument();
    expect(screen.getByText(/^4 servings$/)).toBeInTheDocument();
    expect(screen.getByText(/^3 servings$/)).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.cook.originalRecordedYield, { amount: "3", unit: "servings" }))).toBeVisible();
    expect(screen.getByText(/Tuesday · lunch/i)).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.cook.reservationShort, { covered: "2", planned: "3", shortfall: "1", unit: "servings" }))).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Review shortfall in Week" })).toHaveAttribute("href",
      "/week?workspace=w1&start=2026-10-05&date=2026-10-06&view=time-cost&range=all#prepared-shortfall");
    expect(prepareInventoryBatch).not.toHaveBeenCalled();
  });


  it("[REQ:SYS-006] restores measured yield after an offline reload and records it only on explicit online Finish", async () => {
    const online = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
    try {
      const user = userEvent.setup();
      const first = renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
      await user.type(await screen.findByRole("textbox", { name: "Actual yield" }), "5");
      expect(screen.getByText(/saved on this device. not yet recorded/i)).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "Save yield only" })).toBeDisabled();
      expect(saveCookingSession).not.toHaveBeenCalled();
      first.unmount();

      renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
      expect(await screen.findByRole("textbox", { name: "Actual yield" })).toHaveValue("5");
      expect(screen.getByRole("button", { name: "Save yield only" })).toBeDisabled();
      act(() => { online.mockReturnValue(true); window.dispatchEvent(new Event("online")); });
      expect(saveCookingSession).not.toHaveBeenCalled();
      await user.click(screen.getByRole("button", { name: "Save yield only" }));
      expect(await screen.findByText(/actual yield 5 bowls recorded/i)).toBeInTheDocument();
      expect(getCookingSession).toHaveBeenLastCalledWith("w1", "cook-1", { fresh: true });
      expect(saveCookingSession).toHaveBeenCalledOnce();
      expect(saveCookingSession).toHaveBeenCalledWith(expect.objectContaining({ expectedVersion: 1n, finish: true, actualYield: "5", yieldUnit: "bowls" }));
      expect(prepareInventoryBatch).not.toHaveBeenCalled();
      expect(localStorage.getItem("nooch.cook-yield.v1:w1:cook-1")).toBeNull();
    } finally { online.mockRestore(); }
  });

  it("preserves measured yield when cooking progress changes and finishes only with the reviewed revision", async () => {
    const user = userEvent.setup();
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await user.type(await screen.findByRole("textbox", { name: "Actual yield" }), "5");
    getCookingSession.mockResolvedValue(create(CookingSessionSchema, {
      ...session, version: 2n, currentStepIndex: 1, completedSteps: ["chop"],
    }));
    await user.click(screen.getByRole("button", { name: "Save yield only" }));
    expect(await screen.findByRole("heading", { name: "Simmer for ten minutes" })).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Actual yield" })).toHaveValue("5");
    expect(screen.getByRole("button", { name: "Save yield only" })).toBeDisabled();
    expect(saveCookingSession).not.toHaveBeenCalled();

    await user.click(screen.getByRole("button", { name: "Review current cooking session" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Save yield only" })).toBeEnabled());
    expect(saveCookingSession).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Save yield only" }));
    expect(await screen.findByText(/actual yield 5 bowls recorded/i)).toBeInTheDocument();
    expect(saveCookingSession).toHaveBeenCalledOnce();
    expect(saveCookingSession).toHaveBeenCalledWith(expect.objectContaining({ expectedVersion: 2n, currentStepIndex: 1, completedSteps: ["chop"], actualYield: "5" }));
    expect(prepareInventoryBatch).not.toHaveBeenCalled();
  });

  it("recognizes exact recorded yield after a lost Finish receipt without sending another write", async () => {
    const user = userEvent.setup();
    const first = renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await user.type(await screen.findByRole("textbox", { name: "Actual yield" }), "5.0");
    saveCookingSession.mockImplementationOnce(() => {
      getCookingSession.mockResolvedValue(create(CookingSessionSchema, { ...session, version: 2n, status: "finished", actualYield: "5", yieldUnit: "bowls" }));
      return Promise.reject(new TypeError("Disconnected before receipt"));
    });
    await user.click(screen.getByRole("button", { name: "Save yield only" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Disconnected before receipt");
    expect(screen.getByText(/check the cooking session to see whether it was recorded/i)).toBeInTheDocument();
    first.unmount();

    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    expect(await screen.findByText(/actual yield 5 bowls recorded/i)).toBeInTheDocument();
    expect(localStorage.getItem("nooch.cook-yield.v1:w1:cook-1")).toBeNull();
    expect(saveCookingSession).toHaveBeenCalledOnce();
    expect(prepareInventoryBatch).not.toHaveBeenCalled();
  });


  it("checks an interrupted Finish before retrying the same operation explicitly", async () => {
    const user = userEvent.setup();
    saveCookingSession.mockRejectedValueOnce(new TypeError("Connection lost"));
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await user.type(await screen.findByRole("textbox", { name: "Actual yield" }), "5");
    await user.click(screen.getByRole("button", { name: "Save yield only" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Connection lost");
    expect(screen.getByRole("button", { name: "Save yield only" })).toBeDisabled();
    const attempted = saveCookingSession.mock.calls[0]?.[0];
    await user.click(screen.getByRole("button", { name: "Review current cooking session" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Save yield only" })).toBeEnabled());
    expect(saveCookingSession).toHaveBeenCalledOnce();
    await user.click(screen.getByRole("button", { name: "Save yield only" }));
    expect(await screen.findByText(/actual yield 5 bowls recorded/i)).toBeInTheDocument();
    expect(saveCookingSession).toHaveBeenCalledTimes(2);
    expect(saveCookingSession.mock.calls[1]?.[0]).toEqual(attempted);
    expect(prepareInventoryBatch).not.toHaveBeenCalled();
  });

  it("keeps the local draft visible when an offline reload cannot recover the cooking session", async () => {
    const online = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
    try {
      const user = userEvent.setup();
      const first = renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
      await user.type(await screen.findByRole("textbox", { name: "Actual yield" }), "5");
      first.unmount();
      getCookingSession.mockRejectedValueOnce(new Error("No retained session"));
      renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
      expect(await screen.findByText(/measured yield draft: 5 bowls/i)).toBeInTheDocument();
      expect(saveCookingSession).not.toHaveBeenCalled();
      act(() => { online.mockReturnValue(true); window.dispatchEvent(new Event("online")); });
      await user.click(screen.getByRole("button", { name: "Review current cooking session" }));
      expect(await screen.findByRole("textbox", { name: "Actual yield" })).toHaveValue("5");
      expect(saveCookingSession).not.toHaveBeenCalled();
    } finally { online.mockRestore(); }
  });

  it("resumes a paused timer with elapsed time preserved", async () => {
    const user = userEvent.setup();
    const paused = create(CookingSessionSchema, { ...session, timers: [create(TimerSchema, { id: "timer-1", stepId: "chop", durationSeconds: 600n, startedAt: "2026-10-03T10:00:00Z", pausedAt: "2026-10-03T10:00:30Z", elapsedSeconds: 30n })] });
    getCookingSession.mockResolvedValue(paused);
    saveCookingSession.mockImplementation((input: SaveCookingInput) => Promise.resolve(create(CookingSessionSchema, { ...paused, timers: input.timers, version: paused.version + 1n })));
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    expect(await screen.findByText(/Check the food and equipment/)).toBeInTheDocument();
    expect(screen.getByText("9:00")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: timerActionName(i18n.t(strings.cook.resume)) }));
    await waitFor(() => expect(saveCookingSession).toHaveBeenCalledWith(expect.objectContaining({ timers: [expect.objectContaining({ pausedAt: "", elapsedSeconds: 60n })] })));
  });

  it("[REQ:COOK-003] adds one minute to a running timer deadline", async () => {
    const user = userEvent.setup();
    const running = create(CookingSessionSchema, { ...session, timers: [create(TimerSchema, { id: "running", stepId: "chop", durationSeconds: 600n, startedAt: new Date().toISOString(), elapsedSeconds: 0n })] });
    getCookingSession.mockResolvedValue(running);
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await user.click(await screen.findByRole("button", { name: timerActionName(i18n.t(strings.cook.addMinute)) }));
    await waitFor(() => expect(saveCookingSession).toHaveBeenCalledWith(expect.objectContaining({ timers: [expect.objectContaining({ id: "running", durationSeconds: 660n, startedAt: running.timers[0]?.startedAt })] })));
  });

  it("[REQ:COOK-003] adds one minute to paused remaining time without resuming", async () => {
    const user = userEvent.setup();
    const paused = create(CookingSessionSchema, { ...session, timers: [create(TimerSchema, { id: "paused", stepId: "chop", durationSeconds: 600n, startedAt: "2026-10-03T10:00:00Z", pausedAt: "2026-10-03T10:00:30Z", elapsedSeconds: 30n })] });
    getCookingSession.mockResolvedValue(paused);
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await user.click(await screen.findByRole("button", { name: timerActionName(i18n.t(strings.cook.addMinute)) }));
    await waitFor(() => expect(saveCookingSession).toHaveBeenCalledWith(expect.objectContaining({ timers: [expect.objectContaining({ id: "paused", durationSeconds: 660n, startedAt: "2026-10-03T10:00:00Z", pausedAt: "2026-10-03T10:00:30Z", elapsedSeconds: 30n })] })));
  });

  it("cancels a reset with no write and restarts only the confirmed timer at its original duration", async () => {
    const user = userEvent.setup();
    const chosen = create(TimerSchema, {
      id: "first-timer", stepId: "chop", durationSeconds: 420n, originalDurationSeconds: 300n,
      startedAt: "2026-10-03T10:00:00Z", pausedAt: "2026-10-03T10:10:00Z", elapsedSeconds: 15n,
    });
    const other = create(TimerSchema, {
      id: "second-timer", stepId: "simmer", durationSeconds: 600n, originalDurationSeconds: 600n,
      startedAt: "2026-10-03T10:00:00Z", pausedAt: "2026-10-03T10:04:00Z", elapsedSeconds: 30n,
    });
    getCookingSession.mockResolvedValue(create(CookingSessionSchema, { ...session, version: 4n, completedSteps: ["chop"], currentStepIndex: 1, timers: [chosen, other] }));
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    const opener = await screen.findByRole("button", { name: "Reset timer for Chop vegetables" });

    await user.click(opener);
    const dialogName = "Restart timer at 5:00?";
    const opened = screen.getByRole("alertdialog", { name: dialogName });
    expect(opened).toHaveAttribute("data-rcl-alert-dialog", "true");
    expect(opened).toHaveAccessibleDescription(/Chop vegetables/);
    const cancel = within(opened).getByRole("button", { name: "Keep timer" });
    await waitFor(() => expect(cancel).toHaveFocus());
    await user.click(cancel);
    await waitFor(() => expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument());
    expect(opener).toHaveFocus();
    await user.click(opener);
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument());
    expect(opener).toHaveFocus();
    expect(saveCookingSession).not.toHaveBeenCalled();

    await user.click(opener);
    await user.click(within(screen.getByRole("alertdialog", { name: dialogName })).getByRole("button", { name: "Confirm reset" }));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument());
    expect(opener).toHaveFocus();
    expect(saveCookingSession).toHaveBeenCalledTimes(1);
    expect(saveCookingSession).toHaveBeenCalledWith(expect.objectContaining({
      sessionId: "cook-1", expectedVersion: 4n, currentStepIndex: 1, completedSteps: ["chop"], finish: false,
      timers: [expect.objectContaining({
        id: chosen.id, stepId: chosen.stepId, durationSeconds: 300n, originalDurationSeconds: 300n, elapsedSeconds: 0n, pausedAt: "",
      }), other],
    }));
    expect(requireArrayItem(requireArrayItem(saveCookingSession.mock.calls, 0, "saved cooking session call")[0].timers, 0, "reset timer").startedAt).not.toBe(chosen.startedAt);
    expect(prepareInventoryBatch).not.toHaveBeenCalled();
  });

  it("discloses the legacy duration and keeps the timer available after a rejected reset", async () => {
    const user = userEvent.setup();
    const legacy = create(TimerSchema, {
      id: "legacy", stepId: "chop", durationSeconds: 420n,
      startedAt: "2026-10-03T10:00:00Z", pausedAt: "2026-10-03T10:02:00Z",
    });
    getCookingSession.mockResolvedValue(create(CookingSessionSchema, { ...session, timers: [legacy] }));
    saveCookingSession.mockRejectedValueOnce(new Error("Cooking session changed. Reload to review it."));
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await user.click(await screen.findByRole("button", { name: "Reset timer for Chop vegetables" }));
    const dialog = screen.getByRole("alertdialog", { name: "Restart timer at 7:00?" });
    expect(dialog).toHaveAccessibleDescription(/restart at its saved duration/);
    await user.click(within(dialog).getByRole("button", { name: "Confirm reset" }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(i18n.t(strings.cook.saveError));
    expect(saveCookingSession).toHaveBeenCalledWith(expect.objectContaining({ timers: [expect.objectContaining({
      durationSeconds: 420n, originalDurationSeconds: 0n,
    })] }));
    await user.click(within(dialog).getByRole("button", { name: "Keep timer" }));
    expect(screen.getByText("5:00")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: timerActionName(i18n.t(strings.cook.resume)) })).toBeEnabled();
  });

  it("names individual timer controls and dismisses only the selected timer", async () => {
    const user = userEvent.setup();
    const timers = ["one", "two"].map((id) => create(TimerSchema, { id, stepId: "chop", durationSeconds: 600n, startedAt: new Date().toISOString(), elapsedSeconds: 0n }));
    getCookingSession.mockResolvedValue(create(CookingSessionSchema, { ...session, timers }));
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    const first = i18n.t(strings.cook.numberedTimer, { step: firstStepTitle, number: 1 });
    const second = i18n.t(strings.cook.numberedTimer, { step: firstStepTitle, number: 2 });
    const firstDismiss = await screen.findByRole("button", { name: timerActionName(i18n.t(strings.cook.dismissTimer), first) });
    expect(screen.getByRole("button", { name: timerActionName(i18n.t(strings.cook.dismissTimer), second) })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: timerActionName(i18n.t(strings.cook.pause), first) })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: timerActionName(i18n.t(strings.cook.addMinute), second) })).toBeInTheDocument();
    await user.click(firstDismiss);
    await waitFor(() => expect(saveCookingSession).toHaveBeenCalledWith(expect.objectContaining({ timers: [expect.objectContaining({ id: "two" })] })));
  });

  it("[REQ:COOK-005] announces each expired timer once without saving or completing cooking", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-10-07T12:00:00Z"));
    const expired = create(CookingSessionSchema, { ...session, timers: [create(TimerSchema, { id: "expired", stepId: "chop", durationSeconds: 1n, startedAt: "2026-10-07T11:59:58Z", elapsedSeconds: 0n })] });
    getCookingSession.mockResolvedValue(expired);
    const view = renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    const announcement = screen.getByRole("status");
    expect(announcement).toHaveTextContent("Timer for Chop vegetables has ended.");
    await act(async () => { await vi.advanceTimersByTimeAsync(3000); });
    expect(announcement).toHaveTextContent("Timer for Chop vegetables has ended.");
    expect(saveCookingSession).not.toHaveBeenCalled();
    expect(prepareInventoryBatch).not.toHaveBeenCalled();
    expect(screen.getByText(/Step 1 of 2/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Mark step done" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Finish cooking" })).toBeInTheDocument();
    view.unmount();
    const reopened = renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(screen.getByText(i18n.t(strings.cook.elapsed))).toBeInTheDocument();
    expect(screen.getByRole("status")).toBeEmptyDOMElement();
    reopened.unmount();
    vi.useRealTimers();
  });

  it("shows a paused elapsed timer without announcing an alarm or resuming it", async () => {
    const saved = create(CookingSessionSchema, { ...session, timers: [create(TimerSchema, {
      id: "restored-timer", stepId: "chop", durationSeconds: 10n, startedAt: "2026-10-03T10:00:00Z",
      pausedAt: "2026-10-03T10:00:30Z",
    })] });
    getCookingSession.mockResolvedValue(saved);
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    const elapsedCard = (await screen.findByText(i18n.t(strings.cook.elapsed))).closest("li");
    expect(elapsedCard).toHaveTextContent(i18n.t(strings.cook.timerStepSeparate));
    expect(screen.getByRole("status")).toBeEmptyDOMElement();
    expect(screen.queryByRole("button", { name: timerActionName(i18n.t(strings.cook.resume)) })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: timerActionName(i18n.t(strings.cook.pause)) })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: timerActionName(i18n.t(strings.cook.addMinute)) })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: timerActionName(i18n.t(strings.cook.dismissExpiry)) })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Reset timer for Chop vegetables" })).toBeEnabled();
    expect(saveCookingSession).not.toHaveBeenCalled();
    expect(prepareInventoryBatch).not.toHaveBeenCalled();
  });

  it("moves focus to dismissal when the focused timer expires", async () => {
    vi.useFakeTimers({ toFake: ["Date", "performance", "setInterval", "clearInterval", "setTimeout", "clearTimeout"] });
    try {
      vi.setSystemTime(new Date("2026-10-07T12:00:00Z"));
      const timer = create(TimerSchema, {
        id: "expiring", stepId: "chop", durationSeconds: 2n, startedAt: "2026-10-07T12:00:00Z",
      });
      const running = create(TimerSchema, {
        id: "running", stepId: "simmer", durationSeconds: 60n, startedAt: "2026-10-07T12:00:00Z",
      });
      getCookingSession.mockResolvedValue(create(CookingSessionSchema, { ...session, timers: [timer, running] }));
      const view = renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
      await act(async () => { await Promise.resolve(); await Promise.resolve(); });
      const card = requireHTMLElement(screen.getByRole("heading", { name: recipe.methods[0]?.steps[0]?.instruction, level: 3 }).closest("li"), "cooking step card");
      within(card).getByRole("button", { name: timerActionName(i18n.t(strings.cook.pause)) }).focus();
      await act(async () => { await vi.advanceTimersByTimeAsync(3000); });
      expect(within(card).getByRole("button", { name: timerActionName(i18n.t(strings.cook.dismissExpiry)) })).toHaveFocus();
      expect(screen.getByText(i18n.t(strings.cook.running)).closest("li")?.nextElementSibling).toBe(card);
      expect(saveCookingSession).not.toHaveBeenCalled();
      view.unmount();
    } finally {
      vi.useRealTimers();
    }
  });

  it("refreshes a sibling tab change and does not send a write", async () => {
    const start = new Date().toISOString();
    const timer = create(TimerSchema, { id: "rice", stepId: "chop", durationSeconds: 60n, startedAt: start });
    const base = create(CookingSessionSchema, { ...session, timers: [timer] });
    getCookingSession.mockResolvedValue(base);
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await screen.findByText(i18n.t(strings.cook.running));
    const paused = create(CookingSessionSchema, { ...base, version: 2n, timers: [{ ...timer, pausedAt: start }] });
    syncCookingTimers.mockResolvedValue({ session: paused, serverNow: start });
    const notice = JSON.stringify([timerDraftKey(base.workspaceId, base.id), base.startedAt, "2"]);
    act(() => { window.dispatchEvent(new StorageEvent("storage", { key: sessionNoticeKey, newValue: notice })); });
    expect(await screen.findByText(i18n.t(strings.cook.paused))).toBeInTheDocument();
    expect(saveCookingSession).not.toHaveBeenCalled();
  });

  it("retains an offline pause locally and reconciles it once on the same revision", async () => {
    const browser = vi.spyOn(navigator, "onLine", "get").mockReturnValue(true);
    const user = userEvent.setup();
    try {
      const timer = create(TimerSchema, { id: "rice", stepId: "chop", durationSeconds: 60n, startedAt: new Date().toISOString() });
      const base = create(CookingSessionSchema, { ...session, timers: [timer] });
      getCookingSession.mockResolvedValue(base);
      renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
      await screen.findByText(i18n.t(strings.cook.running));
      await waitFor(() => expect(screen.getByRole("button", { name: timerActionName(i18n.t(strings.cook.pause)) })).toHaveAttribute("aria-disabled", "false"));
      browser.mockReturnValue(false);
      act(() => { window.dispatchEvent(new Event("offline")); });
      await user.click(screen.getByRole("button", { name: timerActionName(i18n.t(strings.cook.pause)) }));
      expect(await screen.findByText(i18n.t(strings.cook.timerDraftSaved))).toBeInTheDocument();
      expect(screen.getByText(i18n.t(strings.cook.paused))).toBeInTheDocument();
      expect(saveCookingSession).not.toHaveBeenCalled();
      browser.mockReturnValue(true);
      act(() => { window.dispatchEvent(new Event("online")); });
      await waitFor(() => expect(screen.queryByText(i18n.t(strings.cook.timerDraftSaved))).not.toBeInTheDocument());
      expect(saveCookingSession).toHaveBeenCalledTimes(1);
      expect(saveCookingSession).toHaveBeenCalledWith(expect.objectContaining({ expectedVersion: base.version, finish: false,
        completedSteps: [], timers: [expect.objectContaining({ id: timer.id, pausedAt: expect.any(String) })] }));
    } finally {
      browser.mockRestore();
    }
  });

  it("[REQ:SYS-006] retains a conflicting offline action until the current timer is explicitly reviewed", async () => {
    const browser = vi.spyOn(navigator, "onLine", "get").mockReturnValue(true);
    const user = userEvent.setup();
    try {
      const timer = create(TimerSchema, { id: "rice", stepId: "chop", durationSeconds: 60n, startedAt: new Date().toISOString() });
      const base = create(CookingSessionSchema, { ...session, timers: [timer] });
      getCookingSession.mockResolvedValue(base);
      renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
      await screen.findByText(i18n.t(strings.cook.running));
      await waitFor(() => expect(screen.getByRole("button", { name: timerActionName(i18n.t(strings.cook.pause)) })).toHaveAttribute("aria-disabled", "false"));
      browser.mockReturnValue(false);
      act(() => { window.dispatchEvent(new Event("offline")); });
      await user.click(screen.getByRole("button", { name: timerActionName(i18n.t(strings.cook.pause)) }));
      expect(await screen.findByText(i18n.t(strings.cook.timerDraftSaved))).toBeInTheDocument();

      const updated = create(CookingSessionSchema, { ...base, version: 2n, timers: [{ ...timer, durationSeconds: 120n }] });
      getCookingSession.mockResolvedValue(updated);
      browser.mockReturnValue(true);
      act(() => { window.dispatchEvent(new Event("online")); });
      expect(await screen.findByText(i18n.t(strings.cook.timerDraftConflict))).toBeInTheDocument();
      expect(screen.getByText(i18n.t(strings.cook.running))).toBeInTheDocument();
      expect(saveCookingSession).not.toHaveBeenCalled();
      await user.click(screen.getByRole("button", { name: i18n.t(strings.cook.applyTimerChanges) }));
      await waitFor(() => expect(saveCookingSession).toHaveBeenCalledTimes(1));
      expect(saveCookingSession).toHaveBeenCalledWith(expect.objectContaining({ expectedVersion: updated.version,
        timers: [expect.objectContaining({ durationSeconds: 120n, pausedAt: expect.any(String) })] }));
    } finally {
      browser.mockRestore();
    }
  });

  it("reports a failed session load without inventing a recipe method", async () => {
    getCookingSession.mockRejectedValue("offline");
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    expect(await screen.findByRole("alert")).toHaveTextContent("Unable to resume this cooking session.");
    expect(getRecipeRevision).not.toHaveBeenCalled();
  });

  it("explains when the pinned method has no recorded steps", async () => {
    const noSteps = create(RecipeSchema, { ...recipe, methods: [create(RecipeMethodSchema, { id: "stove", name: "Stovetop", steps: [] })] });
    getRecipeRevision.mockResolvedValue(noSteps);
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    expect(await screen.findByText(i18n.t(strings.cook.noSteps))).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Start timer for this step" })).toBeDisabled();
  });
});
