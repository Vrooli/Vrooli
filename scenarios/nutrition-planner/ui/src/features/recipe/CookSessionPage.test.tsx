import { beforeEach, describe, expect, it, vi } from "vitest";
import { create } from "@bufbuild/protobuf";
import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { CookingSessionSchema, TimerSchema } from "@vrooli/proto-types/nutrition-planner/v1/cooking/cooking_pb";
import { RecipeIngredientSchema, RecipeMethodSchema, RecipeSchema, RecipeStepSchema } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { renderWithProviders } from "../../test-utils";
import { TestAppRouter } from "../../app/routes";
import { i18n } from "../../i18n";
import { CookSessionPage } from "./CookSessionPage";
import { RecipeDetailPage } from "./RecipeDetailPage";

const getCookingSession = vi.hoisted(() => vi.fn());
const saveCookingSession = vi.hoisted(() => vi.fn());
const startCookingSession = vi.hoisted(() => vi.fn());
const listCookingSessions = vi.hoisted(() => vi.fn());
const getRecipeRevision = vi.hoisted(() => vi.fn());
const listInventoryBatches = vi.hoisted(() => vi.fn());
const prepareInventoryBatch = vi.hoisted(() => vi.fn());
vi.mock("../../api/cooking", () => ({ getCookingSession, saveCookingSession, startCookingSession, listCookingSessions }));
vi.mock("../../api/inventory", () => ({ listInventoryBatches, prepareInventoryBatch }));
vi.mock("../../api/recipes", () => ({ getRecipeRevision }));
vi.mock("../../api/workspace", () => ({ ensureWorkspace: vi.fn().mockResolvedValue({ id: "w1" }) }));

const recipe = create(RecipeSchema, { id: "r1", revision: 3n, name: "Bean soup", canonicalYield: "4", servingUnit: "bowls", ingredients: [{ id: "beans", name: "Beans", amount: "2", unit: "cup" }], methods: [{ id: "stove", name: "Stovetop", steps: [{ id: "chop", instruction: "Chop vegetables" }, { id: "simmer", instruction: "Simmer for ten minutes" }] }] });
const session = create(CookingSessionSchema, { id: "cook-1", workspaceId: "w1", recipeId: "r1", recipeRevision: 3n, methodId: "stove", scale: "4", currentStepIndex: 0, status: "active", version: 1n });

describe("CookSessionPage", () => {
  beforeEach(async () => { await i18n.changeLanguage("en"); vi.clearAllMocks(); getCookingSession.mockResolvedValue(session); getRecipeRevision.mockResolvedValue(recipe); listInventoryBatches.mockResolvedValue([]); prepareInventoryBatch.mockResolvedValue({ id: "cook-session:cook-1", recipeId: "r1", recipeRevision: 3n, yieldAmount: "5", availableAmount: "5", unit: "bowls" }); saveCookingSession.mockImplementation(async (input) => create(CookingSessionSchema, { ...session, currentStepIndex: input.currentStepIndex, completedSteps: input.completedSteps, timers: input.timers, status: input.finish ? "finished" : session.status, actualYield: input.actualYield, yieldUnit: input.yieldUnit, version: input.expectedVersion + 1n })); });

  it("shows the resumed cue only when a saved session is reopened", async () => {
    const user = userEvent.setup();
    listCookingSessions.mockResolvedValue([]);
    startCookingSession.mockResolvedValue(session);
    const launch = renderWithProviders(<MemoryRouter initialEntries={["/recipes/r1/revisions/3"]} future={{ v7_startTransition: true, v7_relativeSplatPath: true }}>
      <Routes>
        <Route path="/recipes/:id/revisions/:revision" element={<RecipeDetailPage />} />
        <Route path="/cook/:sessionId" element={<CookSessionPage />} />
      </Routes>
    </MemoryRouter>, { withoutRouter: true });
    await user.click(await screen.findByRole("button", { name: "Start cooking" }));
    await screen.findByRole("heading", { name: "Chop vegetables" });
    expect(screen.queryByLabelText("Cooking session resumed")).not.toBeInTheDocument();
    expect(startCookingSession).toHaveBeenCalledTimes(1);

    launch.unmount();
    getCookingSession.mockResolvedValue(create(CookingSessionSchema, { ...session, version: 4n, currentStepIndex: 1, completedSteps: ["chop"] }));
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    const reopened = await screen.findByLabelText("Cooking session resumed");
    expect(reopened).toHaveTextContent("1 of 2 steps completed · Current step 2");
    expect(screen.getByRole("heading", { name: "Simmer for ten minutes" })).toBeInTheDocument();
    expect(saveCookingSession).not.toHaveBeenCalled();
  });

  it("shows a persistent wide step rail that navigates without marking steps done", async () => {
    const fallback = window.matchMedia.bind(window);
    const viewport = vi.spyOn(window, "matchMedia").mockImplementation((query) => {
      const result = fallback(query);
      return query === "(min-width: 1120px)" ? { ...result, matches: true } : result;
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

  it("keeps navigation separate from explicit step completion", async () => {
    const user = userEvent.setup();
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await screen.findByRole("heading", { name: "Chop vegetables" });
    await user.click(screen.getByRole("button", { name: "Next step" }));
    await waitFor(() => expect(saveCookingSession).toHaveBeenLastCalledWith(expect.objectContaining({ currentStepIndex: 1, completedSteps: [] })));
    await user.click(screen.getByRole("button", { name: "Mark step done" }));
    await waitFor(() => expect(saveCookingSession).toHaveBeenLastCalledWith(expect.objectContaining({ currentStepIndex: 1, completedSteps: ["simmer"] })));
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
    expect(linked.getByText("Unresolved component: prepared-mixture")).toBeInTheDocument();
    expect(linked.queryByText(/Onions/)).not.toBeInTheDocument();
  });

  it("does not scale or guess quantities when recipe yield or session target is unknown", async () => {
    getRecipeRevision.mockResolvedValue(create(RecipeSchema, { ...recipe, canonicalYield: "", ingredients: [create(RecipeIngredientSchema, { id: "beans", name: "Beans", amount: "2", unit: "cup" })], methods: [create(RecipeMethodSchema, { id: "stove", name: "Stovetop", steps: [create(RecipeStepSchema, { id: "chop", instruction: "Chop vegetables", inputs: ["beans"] })] })] }));
    getCookingSession.mockResolvedValue(create(CookingSessionSchema, { ...session, scale: "unknown" }));
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    const linked = within(await screen.findByRole("region", { name: "Ingredients for this step" }));
    expect(within(linked.getByRole("list")).getByRole("listitem")).toHaveTextContent(/Beans\s*Amount unknown cup/);
  });

  it("opens an accessible step list with completion from the persisted session", async () => {
    const user = userEvent.setup();
    getCookingSession.mockResolvedValue(create(CookingSessionSchema, { ...session, completedSteps: ["chop"] }));
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    const opener = await screen.findByRole("button", { name: "View all steps" });
    await user.click(opener);
    const dialog = screen.getByRole("dialog", { name: "Cooking steps" });
    expect(dialog).toBeInTheDocument();
    expect(within(dialog).getByRole("button", { name: /Step 1 · Current Chop vegetables Completed/ })).toBeInTheDocument();
    expect(within(dialog).getByRole("button", { name: /Step 2 Simmer for ten minutes Not completed/ })).toBeInTheDocument();
    expect(document.activeElement).toBe(within(dialog).getByRole("button", { name: "Close step list" }));
    await user.tab({ shift: true });
    expect(document.activeElement).toBe(within(dialog).getByRole("button", { name: /Step 2 Simmer for ten minutes Not completed/ }));
    await user.tab();
    expect(document.activeElement).toBe(within(dialog).getByRole("button", { name: "Close step list" }));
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
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("closes the step list with Escape and returns focus to its opener", async () => {
    const user = userEvent.setup();
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    const opener = await screen.findByRole("button", { name: "View all steps" });
    await user.click(opener);
    const close = screen.getByRole("button", { name: "Close step list" });
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(document.activeElement).toBe(opener);
    await user.click(opener);
    await user.click(screen.getByRole("button", { name: "Close step list" }));
    expect(document.activeElement).toBe(opener);
    expect(close).not.toBeInTheDocument();
    expect(saveCookingSession).not.toHaveBeenCalled();
  });

  it("saves running timers and restores them from the session after reload", async () => {
    const user = userEvent.setup();
    let persisted = session;
    getCookingSession.mockImplementation(async () => persisted);
    saveCookingSession.mockImplementation(async (input) => { persisted = create(CookingSessionSchema, { ...persisted, timers: input.timers, version: persisted.version + 1n }); return persisted; });
    const view = renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await user.click(await screen.findByRole("button", { name: "Timers" }));
    expect(screen.getByRole("heading", { name: "Timers" })).toHaveFocus();
    await user.type(screen.getByLabelText("Timer minutes"), "10");
    await user.click(screen.getByRole("button", { name: "Start timer for this step" }));
    await waitFor(() => expect(persisted.timers).toHaveLength(1));
    expect(persisted.timers[0]?.durationSeconds).toBe(600n);
    view.unmount();
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    expect((await screen.findByText("10:00")).parentElement).toHaveTextContent("Chop vegetables");
  });

  it("keeps finishing without actual yield separate from Kitchen stock", async () => {
    const user = userEvent.setup();
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await user.click(await screen.findByRole("button", { name: "Finish cooking" }));
    expect(await screen.findByText(/no stock change recorded/i)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Add measured yield to Kitchen stock" })).not.toBeInTheDocument();
    expect(prepareInventoryBatch).not.toHaveBeenCalled();
  });

  it("adds only the explicitly confirmed actual yield to Kitchen stock", async () => {
    const user = userEvent.setup();
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await screen.findByRole("heading", { name: "Chop vegetables" });
    await user.type(screen.getByRole("textbox", { name: "Actual yield" }), "5");
    await user.click(screen.getByRole("button", { name: "Finish cooking" }));
    await user.click(await screen.findByRole("button", { name: "Add measured yield to Kitchen stock" }));
    await waitFor(() => expect(prepareInventoryBatch).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", eventId: "cook-yield:cook-1", batchId: "cook-session:cook-1", recipeId: "r1", recipeRevision: 3n, yieldAmount: "5", unit: "bowls", requirements: [{ itemId: "beans", amount: "2", unit: "cup" }] })));
    expect(await screen.findByText(/Kitchen stock updated: 5 bowls available/)).toBeInTheDocument();
  });


  it("restores measured yield after an offline reload and records it only on explicit online Finish", async () => {
    const online = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
    try {
      const user = userEvent.setup();
      const first = renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
      await user.type(await screen.findByRole("textbox", { name: "Actual yield" }), "5");
      expect(screen.getByText(/saved on this device. not yet recorded/i)).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "Finish cooking" })).toBeDisabled();
      expect(saveCookingSession).not.toHaveBeenCalled();
      first.unmount();

      renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
      expect(await screen.findByRole("textbox", { name: "Actual yield" })).toHaveValue("5");
      expect(screen.getByRole("button", { name: "Finish cooking" })).toBeDisabled();
      act(() => { online.mockReturnValue(true); window.dispatchEvent(new Event("online")); });
      expect(saveCookingSession).not.toHaveBeenCalled();
      await user.click(screen.getByRole("button", { name: "Finish cooking" }));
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
    await user.click(screen.getByRole("button", { name: "Finish cooking" }));
    expect(await screen.findByRole("heading", { name: "Simmer for ten minutes" })).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Actual yield" })).toHaveValue("5");
    expect(screen.getByRole("button", { name: "Finish cooking" })).toBeDisabled();
    expect(saveCookingSession).not.toHaveBeenCalled();

    await user.click(screen.getByRole("button", { name: "Review current cooking session" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Finish cooking" })).toBeEnabled());
    expect(saveCookingSession).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Finish cooking" }));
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
    await user.click(screen.getByRole("button", { name: "Finish cooking" }));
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
    await user.click(screen.getByRole("button", { name: "Finish cooking" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Connection lost");
    expect(screen.getByRole("button", { name: "Finish cooking" })).toBeDisabled();
    const attempted = saveCookingSession.mock.calls[0]?.[0];
    await user.click(screen.getByRole("button", { name: "Review current cooking session" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Finish cooking" })).toBeEnabled());
    expect(saveCookingSession).toHaveBeenCalledOnce();
    await user.click(screen.getByRole("button", { name: "Finish cooking" }));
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
    saveCookingSession.mockImplementation(async (input) => create(CookingSessionSchema, { ...paused, timers: input.timers, version: paused.version + 1n }));
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    expect(await screen.findByText(/Check the food and equipment/)).toBeInTheDocument();
    expect(screen.getByText("9:00")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Resume" }));
    await waitFor(() => expect(saveCookingSession).toHaveBeenCalledWith(expect.objectContaining({ timers: [expect.objectContaining({ pausedAt: "", elapsedSeconds: 60n })] })));
  });

  it("adds one minute to a running timer deadline", async () => {
    const user = userEvent.setup();
    const running = create(CookingSessionSchema, { ...session, timers: [create(TimerSchema, { id: "running", stepId: "chop", durationSeconds: 600n, startedAt: new Date().toISOString(), elapsedSeconds: 0n })] });
    getCookingSession.mockResolvedValue(running);
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await user.click(await screen.findByRole("button", { name: "Add minute" }));
    await waitFor(() => expect(saveCookingSession).toHaveBeenCalledWith(expect.objectContaining({ timers: [expect.objectContaining({ id: "running", durationSeconds: 660n, startedAt: running.timers[0]?.startedAt })] })));
  });

  it("adds one minute to paused remaining time without resuming", async () => {
    const user = userEvent.setup();
    const paused = create(CookingSessionSchema, { ...session, timers: [create(TimerSchema, { id: "paused", stepId: "chop", durationSeconds: 600n, startedAt: "2026-10-03T10:00:00Z", pausedAt: "2026-10-03T10:00:30Z", elapsedSeconds: 30n })] });
    getCookingSession.mockResolvedValue(paused);
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await user.click(await screen.findByRole("button", { name: "Add minute" }));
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
    const opened = screen.getByRole("dialog", { name: dialogName });
    expect(opened).toHaveAccessibleDescription(/Chop vegetables/);
    const cancel = within(opened).getByRole("button", { name: "Keep timer" });
    expect(cancel).toHaveFocus();
    await user.click(cancel);
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(opener).toHaveFocus();
    await user.click(opener);
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(opener).toHaveFocus();
    expect(saveCookingSession).not.toHaveBeenCalled();

    await user.click(opener);
    await user.click(within(screen.getByRole("dialog", { name: dialogName })).getByRole("button", { name: "Confirm reset" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(opener).toHaveFocus();
    expect(saveCookingSession).toHaveBeenCalledTimes(1);
    expect(saveCookingSession).toHaveBeenCalledWith(expect.objectContaining({
      sessionId: "cook-1", expectedVersion: 4n, currentStepIndex: 1, completedSteps: ["chop"], finish: false,
      timers: [expect.objectContaining({
        id: chosen.id, stepId: chosen.stepId, durationSeconds: 300n, originalDurationSeconds: 300n, elapsedSeconds: 0n, pausedAt: "",
      }), other],
    }));
    expect(saveCookingSession.mock.calls[0]?.[0].timers[0].startedAt).not.toBe(chosen.startedAt);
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
    const dialog = screen.getByRole("dialog", { name: "Restart timer at 7:00?" });
    expect(dialog).toHaveAccessibleDescription(/restart at its saved duration/);
    await user.click(within(dialog).getByRole("button", { name: "Confirm reset" }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent("Cooking session changed.");
    expect(saveCookingSession).toHaveBeenCalledWith(expect.objectContaining({ timers: [expect.objectContaining({
      durationSeconds: 420n, originalDurationSeconds: 0n,
    })] }));
    await user.click(within(dialog).getByRole("button", { name: "Keep timer" }));
    expect(screen.getByText("5:00")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Resume" })).toBeEnabled();
  });

  it("dismisses only the selected timer", async () => {
    const user = userEvent.setup();
    const timers = ["one", "two"].map((id) => create(TimerSchema, { id, stepId: "chop", durationSeconds: 600n, startedAt: new Date().toISOString(), elapsedSeconds: 0n }));
    getCookingSession.mockResolvedValue(create(CookingSessionSchema, { ...session, timers }));
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    const dismissButtons = await screen.findAllByRole("button", { name: "Dismiss timer" });
    await user.click(dismissButtons[0]!);
    await waitFor(() => expect(saveCookingSession).toHaveBeenCalledWith(expect.objectContaining({ timers: [expect.objectContaining({ id: "two" })] })));
  });

  it("announces each expired timer once without saving or completing cooking", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-10-07T12:00:00Z"));
    const expired = create(CookingSessionSchema, { ...session, timers: [create(TimerSchema, { id: "expired", stepId: "chop", durationSeconds: 1n, startedAt: "2026-10-07T11:59:58Z", elapsedSeconds: 0n })] });
    getCookingSession.mockResolvedValue(expired);
    const view = renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    const announcement = screen.getByRole("status");
    expect(announcement).toHaveTextContent("Timer for Chop vegetables has ended.");
    await act(async () => { vi.advanceTimersByTime(3000); });
    expect(announcement).toHaveTextContent("Timer for Chop vegetables has ended.");
    expect(saveCookingSession).not.toHaveBeenCalled();
    expect(prepareInventoryBatch).not.toHaveBeenCalled();
    expect(screen.getByText(/Step 1 of 2/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Finish cooking" })).toBeInTheDocument();
    view.unmount();
    vi.useRealTimers();
  });

  it("shows a paused elapsed timer without announcing an alarm or resuming it", async () => {
    const saved = create(CookingSessionSchema, { ...session, timers: [create(TimerSchema, {
      id: "restored-timer", stepId: "chop", durationSeconds: 10n, startedAt: "2026-10-03T10:00:00Z",
      pausedAt: "2026-10-03T10:00:30Z",
    })] });
    getCookingSession.mockResolvedValue(saved);
    renderWithProviders(<TestAppRouter initialEntries={["/cook/cook-1"]} />, { withoutRouter: true });
    expect(await screen.findByText("0:00")).toBeInTheDocument();
    expect(screen.getByRole("status")).toBeEmptyDOMElement();
    expect(screen.getByRole("button", { name: "Resume" })).toBeDisabled();
    expect(saveCookingSession).not.toHaveBeenCalled();
    expect(prepareInventoryBatch).not.toHaveBeenCalled();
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
    expect(await screen.findByText("No steps recorded")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Start timer for this step" })).toBeDisabled();
  });
});
