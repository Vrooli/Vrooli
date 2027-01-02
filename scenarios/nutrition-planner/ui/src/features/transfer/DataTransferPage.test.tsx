import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Code, ConnectError } from "@connectrpc/connect";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { expectNoA11yViolations, renderWithProviders } from "../../test-utils";

const copy = strings.transfer;
const t = i18n.getFixedT("en");
const recipeName = "Soup";
const warning = "Empty allergen lists do not establish absence.";
const caloriesPerServing = "123.4567890123456789";
const excludedReason = "Salad is excluded from suggestions.";
const createDownloadURL = vi.fn(() => "blob:test");
const review = { workspaceRevision: 2n, currentCounts: { workspace: 1, recipe: 1, plan: 1, shopping_state: 1, profile: 1 }, snapshotToken: "reviewed-snapshot" };

const ensureWorkspace = vi.hoisted(() => vi.fn());
const listRecipes = vi.hoisted(() => vi.fn());
const exportRecipes = vi.hoisted(() => vi.fn());
const exportWorkspace = vi.hoisted(() => vi.fn());
const exportGroceriesCSV = vi.hoisted(() => vi.fn());
const exportWeeklyPDF = vi.hoisted(() => vi.fn());
const exportRecipePDF = vi.hoisted(() => vi.fn());
const previewWorkspaceImport = vi.hoisted(() => vi.fn());
const applyWorkspaceImport = vi.hoisted(() => vi.fn());
const previewRecipesImport = vi.hoisted(() => vi.fn());
const applyRecipesImport = vi.hoisted(() => vi.fn());
const getRestoreCheckpoint = vi.hoisted(() => vi.fn());
const recoverRestoreCheckpoint = vi.hoisted(() => vi.fn());
const exploreRecipes = vi.hoisted(() => vi.fn());
const getPlan = vi.hoisted(() => vi.fn());
const generatePlan = vi.hoisted(() => vi.fn());
const applyPlan = vi.hoisted(() => vi.fn());

vi.mock("../../api/workspace", () => ({ ensureWorkspace }));
vi.mock("../../api/recipes", () => ({ listRecipes }));
vi.mock("../../api/portability", () => ({ exportRecipes, exportWorkspace, exportGroceriesCSV, exportWeeklyPDF, exportRecipePDF, previewWorkspaceImport, applyWorkspaceImport, previewRecipesImport, applyRecipesImport, getRestoreCheckpoint, recoverRestoreCheckpoint }));
vi.mock("../../api/planning", () => ({ exploreRecipes, getPlan, generatePlan, applyPlan }));

import { DataTransferPage } from "./DataTransferPage";
import { incomingRecordCounts, parseImportObject } from "./importContent";

describe("DataTransferPage", () => {
  it("guards parsed restore JSON before reading format or record kinds", () => {
    expect(parseImportObject(JSON.stringify({ format: "daily.workspace" }))?.format).toBe("daily.workspace");
    expect(parseImportObject("not-json")).toBeUndefined();
    expect(parseImportObject("null")).toBeUndefined();
    expect(parseImportObject(JSON.stringify([1, 2]))).toBeUndefined();
    expect(incomingRecordCounts({ records: [{ kind: "recipe" }, null, { kind: 4 }, "workspace"] }, ["recipe", "workspace"]))
      .toEqual({ recipe: 1, workspace: 0 });
    expect(incomingRecordCounts({ records: "not-an-array" }, ["recipe"])).toEqual({ recipe: 0 });
  });

  beforeEach(async () => {
    await setLocale("en");
    vi.clearAllMocks();
    localStorage.clear();
    ensureWorkspace.mockResolvedValue({ id: "w1", revision: 2n });
    listRecipes.mockResolvedValue([{ id: "r1", name: recipeName }]);
    exportRecipes.mockResolvedValue({ filename: "daily-recipes.json", content: "{}", omissions: [] });
    exportWorkspace.mockResolvedValue({ filename: "daily-workspace.json", content: JSON.stringify({ format: "daily.workspace", manifest: { recordKinds: ["workspace", "recipe", "recipe_revision", "plan", "shopping_state", "nutrition_target", "profile", "intake_event", "supplement_schedule", "supplement_schedule_revision", "catalog_revision", "meal_intake", "stock_event", "stock_batch", "stock_receipt_proposal", "cooking_session"] }, records: [{ kind: "workspace", id: "w1", revision: 2 }, { kind: "recipe" }, { kind: "plan" }, { kind: "shopping_state" }, { kind: "profile" }] }), omissions: [] });
    exportGroceriesCSV.mockResolvedValue({ filename: "daily-groceries.csv", content: "key,label\n", revision: 2n });
    exportWeeklyPDF.mockResolvedValue({ filename: "weekly.pdf", content: new Uint8Array([37, 80, 68, 70]), revision: 2n });
    exportRecipePDF.mockResolvedValue({ filename: "recipe-r1.pdf", content: new Uint8Array([37, 80, 68, 70]) });
    previewWorkspaceImport.mockResolvedValue({ ...review, valid: true, format: "daily.workspace", schemaVersion: 2, recordCount: 3, recordKinds: ["workspace", "recipe", "recipe_revision", "plan", "shopping_state", "nutrition_target", "profile", "intake_event", "supplement_schedule", "supplement_schedule_revision"], omissions: [], errors: [] });
    applyWorkspaceImport.mockResolvedValue({ workspaceRevision: 3n, recipesApplied: 1, checkpointId: "cp1" });
    previewRecipesImport.mockResolvedValue({ valid: true, format: "daily.recipes", schemaVersion: 2, recipeCount: 1, duplicateCount: 0, conflictCount: 0, errors: [] });
    applyRecipesImport.mockResolvedValue({ workspaceRevision: 3n, recipesApplied: 1, recipesSkipped: 0, remappedIds: [] });
    getRestoreCheckpoint.mockResolvedValue({ checkpointId:"cp1",createdAt:"2026-10-07T00:00:00Z",restoreRevision:2n,workspaceRevision:3n,snapshotToken:"recovery-snapshot",recipeCount:1,planIncluded:true,omissions:["inventory","authentication"] });
    recoverRestoreCheckpoint.mockResolvedValue({ workspaceRevision:4n,recipesRestored:1,planRestored:true,recoveryCheckpointId:"cp2",omissions:["inventory","authentication"] });
    Object.defineProperty(URL, "createObjectURL", { configurable: true, value: createDownloadURL });
    Object.defineProperty(URL, "revokeObjectURL", { configurable: true, value: vi.fn() });
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);
  });

  afterEach(() => { vi.restoreAllMocks(); Reflect.deleteProperty(URL, "createObjectURL"); Reflect.deleteProperty(URL, "revokeObjectURL"); });

  it("exposes distinct native, PDF, and CSV export cards", async () => {
    renderWithProviders(<DataTransferPage />);
    await waitFor(() => expect(screen.getByRole("option", { name: recipeName })).toBeInTheDocument());
    expect(screen.getByRole("heading", { name: t(copy.page.title) })).toBeInTheDocument();
    expect(screen.getByText(t(copy.page.intro))).toBeInTheDocument();
    expect(screen.getByRole("button", { name: t(copy.export.recipes) })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: t(copy.export.workspace) })).toBeInTheDocument();
    expect(t(copy.export.workspace)).toBe("Download Nooch data (JSON)");
    expect(t(copy.export.workspace)).not.toMatch(/backup/i);
    expect(t(copy.page.intro)).toMatch(/leaves out prices, routines, sign-in details/i);
    expect(t(copy.export.workspaceDescription)).toMatch(/personal nutrition data/i);
    expect(screen.getByRole("button", { name: t(copy.export.week) })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: t(copy.export.groceries) })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: t(copy.export.recipe) })).toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: t(copy.export.pdfPaperSize) })).toHaveValue("A4");
  });

  it.each(["ar", "ja"] as const)("renders the Transfer actions in %s", async (locale) => {
    await setLocale(locale);
    const view = renderWithProviders(<DataTransferPage />);
    try {
      const localText = i18n.getFixedT(locale);
      expect(screen.getByRole("heading", { name: localText(copy.page.title) })).toBeInTheDocument();
      expect(screen.getByRole("link", { name: localText(copy.page.importLegacy) })).toBeInTheDocument();
      expect(screen.getByLabelText(localText(copy.legacy.chooseFile))).toBeInTheDocument();
      expect(screen.getByRole("button", { name: localText(copy.export.workspace) })).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: t(copy.export.workspace) })).not.toBeInTheDocument();
      await screen.findByRole("option", { name: recipeName });
      await userEvent.click(screen.getByRole("button", { name: localText(copy.export.recipes) }));
      expect(await screen.findByText(localText(copy.export.recipesReady, { omissions: 0 }))).toBeInTheDocument();
    } finally {
      view.unmount();
      await setLocale("en");
    }
  });

  it("keeps the transfer center free of automated accessibility violations", async () => {
    const { container } = renderWithProviders(<DataTransferPage />);
    await waitFor(() => expect(screen.getByRole("option", { name: recipeName })).toBeInTheDocument());
    await expectNoA11yViolations(container);
  });

  it("runs every export and staged restore action", async () => {
    renderWithProviders(<DataTransferPage />);
    await waitFor(() => expect(screen.getByRole("option", { name: recipeName })).toBeInTheDocument());
    await userEvent.click(screen.getByRole("button", { name: t(copy.export.recipes) }));
    await userEvent.click(screen.getByRole("button", { name: t(copy.export.workspace) }));
    await userEvent.click(screen.getByRole("button", { name: t(copy.export.week) }));
    await userEvent.click(screen.getByRole("button", { name: t(copy.export.groceries) }));
    await userEvent.selectOptions(screen.getByRole("combobox", { name: t(copy.export.pdfPaperSize) }), "LETTER");
    await userEvent.selectOptions(screen.getByRole("combobox", { name: t(copy.export.recipeSelect) }), "r1");
    await userEvent.click(screen.getByRole("button", { name: t(copy.export.recipe) }));
    const backup = JSON.stringify({ manifest: { recordKinds: ["workspace", "recipe"] }, records: [{ kind: "workspace" }, { kind: "recipe" }] });
    const file = new File([backup], "backup.json", { type: "application/json" });
    Object.defineProperty(file, "text", { value: () => Promise.resolve(backup) });
    fireEvent.change(screen.getByLabelText(t(copy.restore.chooseFile)), { target: { files: [file] } });
    await waitFor(() => expect(screen.getByRole("button", { name: t(copy.restore.applyWorkspace) })).toBeInTheDocument());
    expect(screen.getByText(t(copy.families.recipeHistory))).toBeInTheDocument();
    expect(screen.getByText(t(copy.families.recipes)).parentElement).toHaveTextContent(`1${t(copy.restore.replace)}`);
    await userEvent.click(screen.getByRole("button", { name: t(copy.restore.applyWorkspace) }));
    expect(exportRecipes).toHaveBeenCalledWith("w1");
    expect(exportWorkspace).toHaveBeenCalledWith("w1");
    expect(exportWeeklyPDF).toHaveBeenCalledWith({ workspaceId: "w1", expectedRevision: -1n, pageSize: "A4" });
    expect(exportGroceriesCSV).toHaveBeenCalledWith({ workspaceId: "w1", expectedRevision: -1n });
    expect(exportRecipePDF).toHaveBeenCalledWith({ workspaceId: "w1", recipeId: "r1", pageSize: "LETTER" });
    expect(applyWorkspaceImport).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", expectedWorkspaceRevision: 2n, contentJson: backup, expectedSnapshotToken: "reviewed-snapshot" }));
  });

  it("shows per-family replacement, clear, and legacy preservation counts", async () => {
    const backup = JSON.stringify({ manifest: { recordKinds: ["workspace", "recipe", "recipe_revision", "plan", "shopping_state", "nutrition_target", "profile", "intake_event", "supplement_schedule", "supplement_schedule_revision"] }, records: [{ kind: "workspace" }, { kind: "recipe" }, { kind: "recipe_revision" }, { kind: "plan" }, { kind: "shopping_state" }, { kind: "supplement_schedule" }, { kind: "supplement_schedule_revision" }] });
    renderWithProviders(<DataTransferPage />);
    await waitFor(() => expect(screen.getByRole("option", { name: recipeName })).toBeInTheDocument());
    const file = new File([backup], "backup.json", { type: "application/json" });
    Object.defineProperty(file, "text", { value: () => Promise.resolve(backup) });
    fireEvent.change(screen.getByLabelText(t(copy.restore.chooseFile)), { target: { files: [file] } });
    await waitFor(() => expect(screen.getByText(t(copy.restore.impact))).toBeInTheDocument());
    expect(screen.getByText(t(copy.families.supplements)).parentElement).toHaveTextContent(`1${t(copy.restore.replace)}`);
    expect(screen.getByText(t(copy.families.targets)).parentElement).toHaveTextContent(`0${t(copy.restore.clear)}`);
    previewWorkspaceImport.mockResolvedValueOnce({ ...review, valid: true, format: "daily.workspace", schemaVersion: 2, recordCount: 1, recordKinds: ["workspace"], omissions: ["inventory"], errors: [] });
    const legacy = new File(["{}"], "legacy.json", { type: "application/json" });
    Object.defineProperty(legacy, "text", { value: () => Promise.resolve("{}") });
    fireEvent.change(screen.getByLabelText(t(copy.restore.chooseFile)), { target: { files: [legacy] } });
    await waitFor(() => expect(screen.getByText(t(copy.restore.omissions, { omissions: "inventory" }))).toBeInTheDocument());
    expect(screen.getByText(t(copy.families.recipes)).parentElement).toHaveTextContent(`1—${t(copy.restore.preserve)}`);
  });

  it("requires an authoritative snapshot before allowing restore", async () => {
    renderWithProviders(<DataTransferPage />);
    await screen.findByRole("option", { name: recipeName });
    previewWorkspaceImport.mockResolvedValueOnce({ valid: true, errors: [], omissions: [] });
    const file = new File(["{}"], "backup.json", { type: "application/json" });
    Object.defineProperty(file, "text", { value: () => Promise.resolve("{}") });
    fireEvent.change(screen.getByLabelText(t(copy.restore.chooseFile)), { target: { files: [file] } });
    expect(await screen.findByRole("button", { name: t(copy.restore.applyWorkspace) })).toBeDisabled();
    expect(screen.getByRole("alert")).toHaveTextContent(t(copy.restore.compareFailed, { reason: t(copy.restore.compareUnavailable) }));
  });

  it("retries an uncertain restore with its original key and clears a definitively stale review", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DataTransferPage />);
    await screen.findByRole("option", { name: recipeName });
    const file = new File(["{}"], "backup.json", { type: "application/json" });
    Object.defineProperty(file, "text", { value: () => Promise.resolve("{}") });
    fireEvent.change(screen.getByLabelText(t(copy.restore.chooseFile)), { target: { files: [file] } });
    const apply = await screen.findByRole("button", { name: t(copy.restore.applyWorkspace) });
    applyWorkspaceImport
      .mockRejectedValueOnce(new ConnectError("Response lost", Code.Unavailable))
      .mockRejectedValueOnce(new ConnectError("Snapshot changed", Code.Aborted));
    await user.click(apply);
    await waitFor(() => expect(apply).toBeEnabled());
    await user.click(apply);
    expect(await screen.findByText(t(copy.restore.stale))).toBeInTheDocument();
    expect(applyWorkspaceImport.mock.calls[1]).toEqual(applyWorkspaceImport.mock.calls[0]);
    expect(apply).not.toBeInTheDocument();
  });

  it("routes a native recipe file through staged conflict review and apply", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DataTransferPage />);
    await waitFor(() => expect(screen.getByRole("option", { name: recipeName })).toBeInTheDocument());
    const file = new File(['{"format":"daily.recipes"}'], "recipes.json", { type: "application/json" });
    Object.defineProperty(file, "text", { value: () => Promise.resolve('{"format":"daily.recipes"}') });
    fireEvent.change(screen.getByLabelText(t(copy.restore.chooseFile)), { target: { files: [file] } });
    await waitFor(() => expect(screen.getByText(t(copy.restore.recipeSummary, { format: "daily.recipes", version: 2, recipes: 1, duplicates: 0, conflicts: 0 }))).toBeInTheDocument());
    await user.selectOptions(screen.getByLabelText(t(copy.restore.conflictPolicy)), "replace");
    await user.click(screen.getByRole("button", { name: t(copy.restore.applyRecipes) }));
    expect(previewRecipesImport).toHaveBeenCalledWith({ workspaceId: "w1", contentJson: '{"format":"daily.recipes"}' });
    expect(applyRecipesImport).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", expectedWorkspaceRevision: 2n, conflictPolicy: "replace" }));
  });

  it("[REQ:PORT-003] reviews legacy source flags and undated workspace history before adding drafts", async () => {
    const user = userEvent.setup();
    const content = '{"schemaVersion":1,"recipes":[]}';
    const file = new File([content], "prototype.json", { type: "application/json" });
    Object.defineProperty(file, "text", { value: () => Promise.resolve(content) });
    previewRecipesImport.mockResolvedValueOnce({
      valid: true, conflictCount: 1, errors: [],
      legacyReview: {
        fingerprint: "reviewed-file",
        warnings: [warning],
        recipes: [{
          id: "breakfast", name: "Earlier breakfast", reviewed: false, sample: true, servings: "1",
          caloriesPerServing, proteinPerServing: "0", costPerServing: "1.05", effortMinutes: "12.5",
        }],
        weekTemplateJson: JSON.stringify({
          format: "legacy.prototype.week-template",
          plan: ["breakfast", null, null, null, null, null, null], completed: [0], checked: ["oats"],
          recipeNames: { breakfast: "Earlier breakfast" },
        }),
      },
    });
    applyRecipesImport.mockResolvedValueOnce({ workspaceRevision: 3n, recipesApplied: 1, recipesSkipped: 0, remappedIds: ["breakfast=new-breakfast"] });
    const { container } = renderWithProviders(<DataTransferPage />);
    fireEvent.change(screen.getByLabelText(t(copy.legacy.chooseFile)), { target: { files: [file] } });
    const apply = await screen.findByRole("button", { name: t(copy.legacy.addDrafts) });
    expect(previewRecipesImport).toHaveBeenCalledWith({ workspaceId: "w1", contentJson: content, legacyPrototype: true });
    expect(applyRecipesImport).not.toHaveBeenCalled();
    expect(screen.getByText(warning)).toBeInTheDocument();
    expect(screen.getByText(t(copy.legacy.completed))).toBeInTheDocument();
    expect(screen.getByText(t(copy.legacy.checkedGroceries, { items: "oats" }))).toBeInTheDocument();
    await user.click(screen.getByText(t(copy.legacy.recipeValuesSingle, { recipes: 1 })));
    expect(screen.getByText(caloriesPerServing)).toBeVisible();
    expect(screen.getByText(t(copy.legacy.sampleRecipe, { name: "Earlier breakfast" }))).toBeVisible();
    await expectNoA11yViolations(container);
    await user.click(apply);
    expect(applyRecipesImport).toHaveBeenCalledWith(expect.objectContaining({
      workspaceId: "w1", expectedWorkspaceRevision: 2n, contentJson: content,
      conflictPolicy: "copy_incoming", legacyPrototype: true, legacyReviewFingerprint: "reviewed-file",
    }));
    expect(applyWorkspaceImport).not.toHaveBeenCalled();
    expect(await screen.findByText(t(copy.legacy.appliedSingle, { added: 1, skipped: 0 }))).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: t(copy.legacy.downloadTemplate) }));
    expect(createDownloadURL).toHaveBeenCalledWith(expect.any(Blob));
  });

  it("reopens a saved template and applies only eligible choices on dates without a saved plan", async () => {
    const user = userEvent.setup();
    const content = JSON.stringify({
      format: "legacy.prototype.week-template",
      plan: ["soup", "toast", "salad", "missing", "pie", null, null],
      completed: [0], checked: ["oats"],
      recipeNames: { soup: "Soup", toast: "Toast", salad: "Salad", pie: "Pie" },
    });
    const file = new File([content], "nooch-legacy-week-template.json", { type: "application/json" });
    Object.defineProperty(file, "text", { value: () => Promise.resolve(content) });
    const revision = 5n;
    getPlan.mockResolvedValue({
      hasPlan: true,
      draft: { currentRevision: revision, occurrences: [{ date: "2030-03-03", slotName: "lunch", recipeId: "existing" }], unresolved: [] },
    });
    const approved = { date: "2030-03-02", slotName: "dinner", mode: "fixed", quantity: "2", recipeId: "soup", recipeRevision: 3, recipeName: "Soup", locked: true };
    const conflicting = { ...approved, date: "2030-03-06", recipeId: "pie", recipeName: "Pie" };
    exploreRecipes.mockImplementation((_workspace: string, date: string) => {
      const candidate = [approved, conflicting].find((item) => item.date === date);
      return Promise.resolve({
        planRevision: revision,
        candidates: candidate ? [{ recipeId: candidate.recipeId, recipeRevision: 3n }] : [],
        blockingReasons: [{ reference: "salad", message: excludedReason }],
      });
    });
    generatePlan.mockImplementation(({ dates }: { dates: string[] }) => Promise.resolve({
      currentRevision: revision, occurrences: [approved, conflicting].filter((meal) => dates.includes(meal.date)), unresolved: [],
      inputReferences: [`review:${dates.join(",")}`],
      nutritionFit: dates.includes(conflicting.date) ? [{ date: conflicting.date, status: "required_conflict" }] : [],
    }));
    applyPlan.mockRejectedValueOnce(new Error("The plan changed")).mockResolvedValueOnce({ revision: 6n });

    const { container } = renderWithProviders(<DataTransferPage />);
    fireEvent.change(screen.getByLabelText(t(copy.legacy.chooseFile)), { target: { files: [file] } });
    const review = await screen.findByRole("button", { name: t(copy.placement.review) });
    expect(previewRecipesImport).not.toHaveBeenCalled();
    expect(applyRecipesImport).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText(t(copy.placement.startDate)), { target: { value: "2030-03-02" } });
    await user.selectOptions(screen.getByLabelText(t(copy.placement.mealSlot)), "dinner");
    fireEvent.change(screen.getByLabelText(t(copy.placement.portions)), { target: { value: "2" } });
    await user.click(review);
    const save = await screen.findByRole("button", { name: t(copy.placement.save) });
    expect(getPlan).toHaveBeenCalledWith({ workspaceId: "w1", fromDate: "2030-03-02", toDate: "2030-03-08" }, { fresh: true });
    expect(exploreRecipes).toHaveBeenCalledTimes(3);
    expect(generatePlan).toHaveBeenLastCalledWith({
      workspaceId: "w1", dates: ["2030-03-02"],
      mealSlots: [{ date: "2030-03-02", slotName: "dinner", mode: "fixed", quantity: "2", lockedRecipeId: "soup" }],
    });
    expect(screen.getByText(t(copy.placement.skipped, { reason: t(copy.placement.occupied) }))).toBeInTheDocument();
    expect(screen.getByText(t(copy.placement.skipped, { reason: excludedReason }))).toBeInTheDocument();
    expect(screen.getByText(t(copy.placement.skipped, { reason: t(copy.placement.missingRecipe) }))).toBeInTheDocument();
    expect(screen.getByText(t(copy.placement.skipped, { reason: t(copy.placement.nutritionConflict) }))).toBeInTheDocument();
    expect(applyPlan).not.toHaveBeenCalled();
    await expectNoA11yViolations(container);
    await user.click(save);
    expect(await screen.findByRole("alert")).toHaveTextContent(t(copy.placement.reviewAgain, { reason: "The plan changed" }));
    expect(screen.queryByRole("button", { name: t(copy.placement.save) })).not.toBeInTheDocument();
    await user.click(review);
    await user.click(await screen.findByRole("button", { name: t(copy.placement.save) }));
    expect(getPlan).toHaveBeenCalledTimes(2);
    expect(applyPlan).toHaveBeenLastCalledWith(expect.objectContaining({
      workspaceId: "w1", expectedRevision: revision,
      draft: expect.objectContaining({ occurrences: [approved], unresolved: [], inputReferences: ["review:2030-03-02"] }),
    }));
    expect(await screen.findByRole("link", { name: t(copy.placement.openWeek) })).toHaveAttribute("href", "/week?start=2030-03-02");
  });

  it("requires explicit confirmation and reports truthful checkpoint recovery", async () => {
    renderWithProviders(<DataTransferPage />);
    await waitFor(() => expect(screen.getByRole("option", { name: recipeName })).toBeInTheDocument());
    const file = new File(["{}"], "backup.json", { type: "application/json" });
    Object.defineProperty(file, "text", { value: () => Promise.resolve("{}") });
    fireEvent.change(screen.getByLabelText(t(copy.restore.chooseFile)), { target: { files: [file] } });
    await waitFor(() => expect(screen.getByRole("button", { name: t(copy.restore.applyWorkspace) })).toBeInTheDocument());
    await userEvent.click(screen.getByRole("button", { name: t(copy.restore.applyWorkspace) }));
    await waitFor(() => expect(screen.getByText(t(copy.restore.applied, { revision: "3" }))).toBeInTheDocument());
    expect(screen.getByText(t(copy.checkpoint.scope, { omissions: "inventory, authentication" }))).toBeInTheDocument();
    const recover = screen.getByRole("button", { name: t(copy.checkpoint.recover) });
    expect(recover).toBeDisabled();
    await userEvent.click(screen.getByLabelText(t(copy.checkpoint.confirm)));
    await userEvent.click(recover);
    await waitFor(() => expect(recoverRestoreCheckpoint).toHaveBeenCalledWith(expect.objectContaining({workspaceId:"w1",checkpointId:"cp1",expectedWorkspaceRevision:3n,expectedSnapshotToken:"recovery-snapshot",idempotencyKey:expect.any(String)})));
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(t(copy.checkpoint.recoveredWithPlan, { revision: "4", recipes: 1, omissions: "inventory, authentication" })));
  });

  it("reports export and restore failures without pretending a file was created", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DataTransferPage />);
    await waitFor(() => expect(screen.getByRole("option", { name: recipeName })).toBeInTheDocument());
    exportRecipes.mockRejectedValueOnce("recipes unavailable");
    await user.click(screen.getByRole("button", { name: t(copy.export.recipes) }));
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(t(copy.export.recipesFailed)));
    exportWorkspace.mockRejectedValueOnce("workspace unavailable");
    await user.click(screen.getByRole("button", { name: t(copy.export.workspace) }));
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(t(copy.export.workspaceFailed)));
    exportWeeklyPDF.mockRejectedValueOnce("week unavailable");
    await user.click(screen.getByRole("button", { name: t(copy.export.week) }));
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(t(copy.export.weekFailed)));
    exportGroceriesCSV.mockRejectedValueOnce("groceries unavailable");
    await user.click(screen.getByRole("button", { name: t(copy.export.groceries) }));
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(t(copy.export.groceriesFailed)));
    await user.click(screen.getByRole("button", { name: t(copy.export.recipe) }));
    expect(screen.getByRole("status")).toHaveTextContent(t(copy.export.recipeRequired));
    await user.selectOptions(screen.getByRole("combobox", { name: t(copy.export.recipeSelect) }), "r1");
    exportRecipePDF.mockRejectedValueOnce("recipe unavailable");
    await user.click(screen.getByRole("button", { name: t(copy.export.recipe) }));
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(t(copy.export.recipeFailed)));
    previewWorkspaceImport.mockResolvedValueOnce({ valid: false, format: "", schemaVersion: 0, recordCount: 0, recordKinds: [], omissions: [], errors: ["bad backup"] });
    const file = new File(["bad"], "bad.json", { type: "application/json" });
    Object.defineProperty(file, "text", { value: () => Promise.resolve("bad") });
    fireEvent.change(screen.getByLabelText(t(copy.restore.chooseFile)), { target: { files: [file] } });
    await waitFor(() => expect(screen.getByText(t(copy.restore.invalid))).toBeInTheDocument());
    previewWorkspaceImport.mockRejectedValueOnce("preview unavailable");
    fireEvent.change(screen.getByLabelText(t(copy.restore.chooseFile)), { target: { files: [file] } });
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(t(copy.restore.inspectFailed)));
    previewWorkspaceImport.mockResolvedValueOnce({ ...review, valid: true, format: "daily.workspace", schemaVersion: 2, recordCount: 1, recordKinds: ["workspace"], omissions: [], errors: [] });
    const validBackup = JSON.stringify({ manifest: { recordKinds: ["workspace"] }, records: [{ kind: "workspace" }] });
    const validFile = new File([validBackup], "backup.json", { type: "application/json" });
    Object.defineProperty(validFile, "text", { value: () => Promise.resolve(validBackup) });
    fireEvent.change(screen.getByLabelText(t(copy.restore.chooseFile)), { target: { files: [validFile] } });
    await waitFor(() => expect(screen.getByRole("button", { name: t(copy.restore.applyWorkspace) })).toBeInTheDocument());
    applyWorkspaceImport.mockRejectedValueOnce("restore unavailable");
    await user.click(screen.getByRole("button", { name: t(copy.restore.applyWorkspace) }));
    await waitFor(() => expect(screen.getByText(t(copy.restore.applyFailed))).toBeInTheDocument());
  });

  it("reports initial transfer-option failures and visible omissions", async () => {
    ensureWorkspace.mockRejectedValueOnce("workspace unavailable");
    const first = renderWithProviders(<DataTransferPage />);
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(t(copy.page.loadFailed)));
    first.unmount();
    vi.clearAllMocks();
    ensureWorkspace.mockResolvedValue({ id: "w1", revision: 2n });
    listRecipes.mockResolvedValue([]);
    exportWorkspace.mockResolvedValue({ filename: "daily-workspace.json", content: JSON.stringify({ format: "daily.workspace", manifest: { recordKinds: ["workspace"] }, records: [{ kind: "workspace", id: "w1", revision: 2 }] }), omissions: ["inventory"] });
    renderWithProviders(<DataTransferPage />);
    await waitFor(() => expect(screen.getByRole("button", { name: t(copy.export.workspace) })).toBeInTheDocument());
    await userEvent.click(screen.getByRole("button", { name: t(copy.export.workspace) }));
    await waitFor(() => expect(screen.getByText(t(copy.export.workspaceReady, { omissions: 1 }))).toBeInTheDocument());
    expect(screen.getByRole("status")).toHaveTextContent(/omitted data-domain count: 1/i);
    expect(screen.getByRole("status")).toHaveTextContent(/not a full install backup/i);
    previewWorkspaceImport.mockResolvedValueOnce({ ...review, valid: true, format: "daily.workspace", schemaVersion: 2, recordCount: 1, recordKinds: ["workspace"], omissions: ["inventory"], errors: [] });
    const file = new File(["{}"], "backup.json", { type: "application/json" });
    Object.defineProperty(file, "text", { value: () => Promise.resolve("{}") });
    fireEvent.change(screen.getByLabelText(t(copy.restore.chooseFile)), { target: { files: [file] } });
    await waitFor(() => expect(screen.getByText(t(copy.restore.omissions, { omissions: "inventory" }))).toBeInTheDocument());
  });
});
