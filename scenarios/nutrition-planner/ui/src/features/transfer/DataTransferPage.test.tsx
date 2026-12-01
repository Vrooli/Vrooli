import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expectNoA11yViolations, renderWithProviders } from "../../test-utils";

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

describe("DataTransferPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    ensureWorkspace.mockResolvedValue({ id: "w1", revision: 2n });
    listRecipes.mockResolvedValue([{ id: "r1", name: "Soup" }]);
    exportRecipes.mockResolvedValue({ filename: "daily-recipes.json", content: "{}", omissions: [] });
    exportWorkspace.mockResolvedValue({ filename: "daily-workspace.json", content: JSON.stringify({ format: "daily.workspace", manifest: { recordKinds: ["workspace", "recipe", "recipe_revision", "plan", "shopping_state", "nutrition_target", "profile", "intake_event", "supplement_schedule", "supplement_schedule_revision", "catalog_revision", "meal_intake", "stock_event", "stock_batch", "stock_receipt_proposal", "cooking_session"] }, records: [{ kind: "workspace", id: "w1", revision: 2 }, { kind: "recipe" }, { kind: "plan" }, { kind: "shopping_state" }, { kind: "profile" }] }), omissions: [] });
    exportGroceriesCSV.mockResolvedValue({ filename: "daily-groceries.csv", content: "key,label\n", revision: 2n });
    exportWeeklyPDF.mockResolvedValue({ filename: "weekly.pdf", content: new Uint8Array([37, 80, 68, 70]), revision: 2n });
    exportRecipePDF.mockResolvedValue({ filename: "recipe-r1.pdf", content: new Uint8Array([37, 80, 68, 70]) });
    previewWorkspaceImport.mockResolvedValue({ valid: true, format: "daily.workspace", schemaVersion: 2, recordCount: 3, recordKinds: ["workspace", "recipe", "recipe_revision", "plan", "shopping_state", "nutrition_target", "profile", "intake_event", "supplement_schedule", "supplement_schedule_revision"], omissions: [], errors: [] });
    applyWorkspaceImport.mockResolvedValue({ workspaceRevision: 3n, recipesApplied: 1, checkpointId: "cp1" });
    previewRecipesImport.mockResolvedValue({ valid: true, format: "daily.recipes", schemaVersion: 2, recipeCount: 1, duplicateCount: 0, conflictCount: 0, errors: [] });
    applyRecipesImport.mockResolvedValue({ workspaceRevision: 3n, recipesApplied: 1, recipesSkipped: 0, remappedIds: [] });
    getRestoreCheckpoint.mockResolvedValue({ checkpointId:"cp1",createdAt:"2026-10-07T00:00:00Z",restoreRevision:2n,recipeCount:1,planIncluded:true,omissions:["inventory","authentication"] });
    recoverRestoreCheckpoint.mockResolvedValue({ workspaceRevision:4n,recipesRestored:1,planRestored:true,recoveryCheckpointId:"cp2",omissions:["inventory","authentication"] });
    Object.defineProperty(URL, "createObjectURL", { configurable: true, value: vi.fn(() => "blob:test") });
    Object.defineProperty(URL, "revokeObjectURL", { configurable: true, value: vi.fn() });
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);
  });

  afterEach(() => { vi.restoreAllMocks(); delete (URL as unknown as { createObjectURL?: unknown }).createObjectURL; delete (URL as unknown as { revokeObjectURL?: unknown }).revokeObjectURL; });

  it("exposes distinct native, PDF, and CSV export cards", async () => {
    renderWithProviders(<DataTransferPage />);
    await waitFor(() => expect(screen.getByRole("option", { name: "Soup" })).toBeInTheDocument());
    expect(screen.getByRole("button", { name: "Export recipes" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Download workspace backup" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Export weekly PDF" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Export grocery CSV" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Export recipe PDF" })).toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: "PDF paper size" })).toHaveValue("A4");
  });

  it("keeps the transfer center free of automated accessibility violations", async () => {
    const { container } = renderWithProviders(<DataTransferPage />);
    await waitFor(() => expect(screen.getByRole("option", { name: "Soup" })).toBeInTheDocument());
    await expectNoA11yViolations(container);
  });

  it("runs every export and staged restore action", async () => {
    renderWithProviders(<DataTransferPage />);
    await waitFor(() => expect(screen.getByRole("option", { name: "Soup" })).toBeInTheDocument());
    await userEvent.click(screen.getByRole("button", { name: "Export recipes" }));
    await userEvent.click(screen.getByRole("button", { name: "Download workspace backup" }));
    await userEvent.click(screen.getByRole("button", { name: "Export weekly PDF" }));
    await userEvent.click(screen.getByRole("button", { name: "Export grocery CSV" }));
    await userEvent.selectOptions(screen.getByRole("combobox", { name: "PDF paper size" }), "LETTER");
    await userEvent.selectOptions(screen.getByRole("combobox", { name: "Recipe for PDF" }), "r1");
    await userEvent.click(screen.getByRole("button", { name: "Export recipe PDF" }));
    const backup = JSON.stringify({ manifest: { recordKinds: ["workspace", "recipe"] }, records: [{ kind: "workspace" }, { kind: "recipe" }] });
    const file = new File([backup], "backup.json", { type: "application/json" });
    Object.defineProperty(file, "text", { value: async () => backup });
    fireEvent.change(screen.getByLabelText("Choose a Nooch JSON file"), { target: { files: [file] } });
    await waitFor(() => expect(screen.getByRole("button", { name: "Restore this validated backup" })).toBeInTheDocument());
    expect(screen.getByText("Recipe history")).toBeInTheDocument();
    expect(screen.getByText("Recipes").parentElement).toHaveTextContent("1Replace");
    await userEvent.click(screen.getByRole("button", { name: "Restore this validated backup" }));
    expect(exportRecipes).toHaveBeenCalledWith("w1");
    expect(exportWorkspace).toHaveBeenCalledWith("w1");
    expect(exportWeeklyPDF).toHaveBeenCalledWith({ workspaceId: "w1", expectedRevision: -1n, pageSize: "A4" });
    expect(exportGroceriesCSV).toHaveBeenCalledWith({ workspaceId: "w1", expectedRevision: -1n });
    expect(exportRecipePDF).toHaveBeenCalledWith({ workspaceId: "w1", recipeId: "r1", pageSize: "LETTER" });
    expect(applyWorkspaceImport).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", expectedWorkspaceRevision: 2n, contentJson: backup }));
  });

  it("shows per-family replacement, clear, and legacy preservation counts", async () => {
    const backup = JSON.stringify({ manifest: { recordKinds: ["workspace", "recipe", "recipe_revision", "plan", "shopping_state", "nutrition_target", "profile", "intake_event", "supplement_schedule", "supplement_schedule_revision"] }, records: [{ kind: "workspace" }, { kind: "recipe" }, { kind: "recipe_revision" }, { kind: "plan" }, { kind: "shopping_state" }, { kind: "supplement_schedule" }, { kind: "supplement_schedule_revision" }] });
    renderWithProviders(<DataTransferPage />);
    await waitFor(() => expect(screen.getByRole("option", { name: "Soup" })).toBeInTheDocument());
    const file = new File([backup], "backup.json", { type: "application/json" });
    Object.defineProperty(file, "text", { value: async () => backup });
    fireEvent.change(screen.getByLabelText("Choose a Nooch JSON file"), { target: { files: [file] } });
    await waitFor(() => expect(screen.getByText("Workspace restore impact")).toBeInTheDocument());
    expect(screen.getByText("Supplement schedules").parentElement).toHaveTextContent("1Replace");
    expect(screen.getByText("Nutrition targets").parentElement).toHaveTextContent("0Clear");
    previewWorkspaceImport.mockResolvedValueOnce({ valid: true, format: "daily.workspace", schemaVersion: 2, recordCount: 1, recordKinds: ["workspace"], omissions: ["inventory"], errors: [] });
    const legacy = new File(["{}"], "legacy.json", { type: "application/json" });
    Object.defineProperty(legacy, "text", { value: async () => "{}" });
    fireEvent.change(screen.getByLabelText("Choose a Nooch JSON file"), { target: { files: [legacy] } });
    await waitFor(() => expect(screen.getByText("Unsupported domains omitted and preserved: inventory.")).toBeInTheDocument());
    expect(screen.getByText("Recipes").parentElement).toHaveTextContent("1—Preserve");
  });

  it("fails closed when current comparison fails or its revision is stale", async () => {
    const backup = JSON.stringify({ manifest: { recordKinds: ["workspace"] }, records: [{ kind: "workspace" }] });
    const file = new File([backup], "backup.json", { type: "application/json" });
    Object.defineProperty(file, "text", { value: async () => backup });
    renderWithProviders(<DataTransferPage />);
    await waitFor(() => expect(screen.getByRole("option", { name: "Soup" })).toBeInTheDocument());
    exportWorkspace.mockRejectedValueOnce(new Error("comparison down"));
    fireEvent.change(screen.getByLabelText("Choose a Nooch JSON file"), { target: { files: [file] } });
    await waitFor(() => expect(screen.getByRole("button", { name: "Restore this validated backup" })).toBeDisabled());
    expect(screen.getByRole("alert")).toHaveTextContent("Retry by selecting the backup again");
    exportWorkspace.mockResolvedValueOnce({ filename: "current.json", omissions: [], content: JSON.stringify({ format: "daily.workspace", manifest: { recordKinds: ["workspace"] }, records: [{ kind: "workspace", id: "w1", revision: 1 }] }) });
    fireEvent.change(screen.getByLabelText("Choose a Nooch JSON file"), { target: { files: [file] } });
    await waitFor(() => expect(screen.getByRole("button", { name: "Restore this validated backup" })).toBeDisabled());
    expect(screen.getByRole("alert")).toHaveTextContent("does not match the active revision");
  });

  it("routes a native recipe file through staged conflict review and apply", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DataTransferPage />);
    await waitFor(() => expect(screen.getByRole("option", { name: "Soup" })).toBeInTheDocument());
    const file = new File(['{"format":"daily.recipes"}'], "recipes.json", { type: "application/json" });
    Object.defineProperty(file, "text", { value: async () => '{"format":"daily.recipes"}' });
    fireEvent.change(screen.getByLabelText("Choose a Nooch JSON file"), { target: { files: [file] } });
    await waitFor(() => expect(screen.getByText(/1 recipes · 0 duplicates · 0 conflicts/)).toBeInTheDocument());
    await user.selectOptions(screen.getByLabelText("Conflict policy"), "replace");
    await user.click(screen.getByRole("button", { name: "Apply staged recipe import" }));
    expect(previewRecipesImport).toHaveBeenCalledWith({ workspaceId: "w1", contentJson: '{"format":"daily.recipes"}' });
    expect(applyRecipesImport).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", expectedWorkspaceRevision: 2n, conflictPolicy: "replace" }));
  });

  it("reviews legacy source flags and undated workspace history before adding drafts", async () => {
    const user = userEvent.setup();
    const content = '{"schemaVersion":1,"recipes":[]}';
    const file = new File([content], "prototype.json", { type: "application/json" });
    Object.defineProperty(file, "text", { value: async () => content });
    previewRecipesImport.mockResolvedValueOnce({
      valid: true, conflictCount: 1, errors: [],
      legacyReview: {
        fingerprint: "reviewed-file",
        warnings: ["Empty allergen lists do not establish absence."],
        recipes: [{
          id: "breakfast", name: "Earlier breakfast", reviewed: false, sample: true, servings: "1",
          caloriesPerServing: "123.4567890123456789", proteinPerServing: "0", costPerServing: "1.05", effortMinutes: "12.5",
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
    fireEvent.change(screen.getByLabelText("Choose a legacy prototype JSON file"), { target: { files: [file] } });
    const apply = await screen.findByRole("button", { name: "Add reviewed recipe drafts" });
    expect(previewRecipesImport).toHaveBeenCalledWith({ workspaceId: "w1", contentJson: content, legacyPrototype: true });
    expect(applyRecipesImport).not.toHaveBeenCalled();
    expect(screen.getByText("Empty allergen lists do not establish absence.")).toBeInTheDocument();
    expect(screen.getByText("Marked complete in prototype")).toBeInTheDocument();
    expect(screen.getByText("Prototype grocery checks: oats")).toBeInTheDocument();
    await user.click(screen.getByText("Original values for 1 recipe"));
    expect(screen.getByText("123.4567890123456789")).toBeVisible();
    expect(screen.getByText("Earlier breakfast · Sample recipe")).toBeVisible();
    await expectNoA11yViolations(container);
    await user.click(apply);
    expect(applyRecipesImport).toHaveBeenCalledWith(expect.objectContaining({
      workspaceId: "w1", expectedWorkspaceRevision: 2n, contentJson: content,
      conflictPolicy: "copy_incoming", legacyPrototype: true, legacyReviewFingerprint: "reviewed-file",
    }));
    expect(applyWorkspaceImport).not.toHaveBeenCalled();
    expect(await screen.findByText("1 recipe draft added. 0 skipped.")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Download undated week template" }));
    expect(URL.createObjectURL).toHaveBeenCalledWith(expect.any(Blob));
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
    Object.defineProperty(file, "text", { value: async () => content });
    const revision = 5n;
    getPlan.mockResolvedValue({
      hasPlan: true,
      draft: { currentRevision: revision, occurrences: [{ date: "2030-03-03", slotName: "lunch", recipeId: "existing" }], unresolved: [] },
    });
    const approved = { date: "2030-03-02", slotName: "dinner", mode: "fixed", quantity: "2", recipeId: "soup", recipeRevision: 3, recipeName: "Soup", locked: true };
    const conflicting = { ...approved, date: "2030-03-06", recipeId: "pie", recipeName: "Pie" };
    exploreRecipes.mockImplementation(async (_workspace: string, date: string) => {
      const candidate = [approved, conflicting].find((item) => item.date === date);
      return {
        planRevision: revision,
        candidates: candidate ? [{ recipeId: candidate.recipeId, recipeRevision: 3n }] : [],
        blockingReasons: [{ reference: "salad", message: "Salad is excluded from suggestions." }],
      };
    });
    generatePlan.mockImplementation(async ({ dates }: { dates: string[] }) => ({
      currentRevision: revision, occurrences: [approved, conflicting].filter((meal) => dates.includes(meal.date)), unresolved: [],
      inputReferences: [`review:${dates.join(",")}`],
      nutritionFit: dates.includes(conflicting.date) ? [{ date: conflicting.date, status: "required_conflict" }] : [],
    }));
    applyPlan.mockRejectedValueOnce(new Error("The plan changed")).mockResolvedValueOnce({ revision: 6n });

    const { container } = renderWithProviders(<DataTransferPage />);
    fireEvent.change(screen.getByLabelText("Choose a legacy prototype JSON file"), { target: { files: [file] } });
    const review = await screen.findByRole("button", { name: "Review dated choices" });
    expect(previewRecipesImport).not.toHaveBeenCalled();
    expect(applyRecipesImport).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText("Start date"), { target: { value: "2030-03-02" } });
    await user.selectOptions(screen.getByLabelText("Meal slot"), "dinner");
    fireEvent.change(screen.getByLabelText("Planned portions"), { target: { value: "2" } });
    await user.click(review);
    const save = await screen.findByRole("button", { name: "Save reviewed choices to Week" });
    expect(getPlan).toHaveBeenCalledWith({ workspaceId: "w1", fromDate: "2030-03-02", toDate: "2030-03-08" }, { fresh: true });
    expect(exploreRecipes).toHaveBeenCalledTimes(3);
    expect(generatePlan).toHaveBeenLastCalledWith({
      workspaceId: "w1", dates: ["2030-03-02"],
      mealSlots: [{ date: "2030-03-02", slotName: "dinner", mode: "fixed", quantity: "2", lockedRecipeId: "soup" }],
    });
    expect(screen.getByText("Skipped · This date already has a saved plan")).toBeInTheDocument();
    expect(screen.getByText("Skipped · Salad is excluded from suggestions.")).toBeInTheDocument();
    expect(screen.getByText("Skipped · Recipe missing from the template")).toBeInTheDocument();
    expect(screen.getByText("Skipped · This choice conflicts with a required nutrition target")).toBeInTheDocument();
    expect(applyPlan).not.toHaveBeenCalled();
    await expectNoA11yViolations(container);
    await user.click(save);
    expect(await screen.findByRole("alert")).toHaveTextContent("Review the dated choices again");
    expect(screen.queryByRole("button", { name: "Save reviewed choices to Week" })).not.toBeInTheDocument();
    await user.click(review);
    await user.click(await screen.findByRole("button", { name: "Save reviewed choices to Week" }));
    expect(getPlan).toHaveBeenCalledTimes(2);
    expect(applyPlan).toHaveBeenLastCalledWith(expect.objectContaining({
      workspaceId: "w1", expectedRevision: revision,
      draft: expect.objectContaining({ occurrences: [approved], unresolved: [], inputReferences: ["review:2030-03-02"] }),
    }));
    expect(await screen.findByRole("link", { name: "Open Week" })).toHaveAttribute("href", "/week?start=2030-03-02");
  });

  it("requires explicit confirmation and reports truthful checkpoint recovery", async () => {
    renderWithProviders(<DataTransferPage />);
    await waitFor(() => expect(screen.getByRole("option", { name: "Soup" })).toBeInTheDocument());
    const file = new File(["{}"], "backup.json", { type: "application/json" });
    Object.defineProperty(file, "text", { value: async () => "{}" });
    fireEvent.change(screen.getByLabelText("Choose a Nooch JSON file"), { target: { files: [file] } });
    await waitFor(() => expect(screen.getByRole("button", { name: "Restore this validated backup" })).toBeInTheDocument());
    await userEvent.click(screen.getByRole("button", { name: "Restore this validated backup" }));
    await waitFor(() => expect(screen.getByText(/pre-restore checkpoint is ready for review/)).toBeInTheDocument());
    expect(screen.getByText(/inventory, authentication/)).toBeInTheDocument();
    const recover = screen.getByRole("button", { name: "Recover this checkpoint" });
    expect(recover).toBeDisabled();
    await userEvent.click(screen.getByLabelText(/explicitly want to restore it/));
    await userEvent.click(recover);
    await waitFor(() => expect(recoverRestoreCheckpoint).toHaveBeenCalledWith(expect.objectContaining({workspaceId:"w1",checkpointId:"cp1",idempotencyKey:expect.any(String)})));
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(/Recovery complete at revision 4/));
    expect(screen.getByRole("status")).toHaveTextContent(/shopping state, nutrition targets, profile, intake events, recorded meal portions, food evidence, and supplement schedules/);
    expect(screen.getByRole("status")).toHaveTextContent(/Unsupported domains remain omitted: inventory, authentication/);
  });

  it("reports export and restore failures without pretending a file was created", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DataTransferPage />);
    await waitFor(() => expect(screen.getByRole("option", { name: "Soup" })).toBeInTheDocument());
    exportRecipes.mockRejectedValueOnce("recipes unavailable");
    await user.click(screen.getByRole("button", { name: "Export recipes" }));
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("Unable to export recipes."));
    exportWorkspace.mockRejectedValueOnce("workspace unavailable");
    await user.click(screen.getByRole("button", { name: "Download workspace backup" }));
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("Unable to export workspace."));
    exportWeeklyPDF.mockRejectedValueOnce("week unavailable");
    await user.click(screen.getByRole("button", { name: "Export weekly PDF" }));
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("Unable to export the weekly PDF."));
    exportGroceriesCSV.mockRejectedValueOnce("groceries unavailable");
    await user.click(screen.getByRole("button", { name: "Export grocery CSV" }));
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("Unable to export groceries."));
    await user.click(screen.getByRole("button", { name: "Export recipe PDF" }));
    expect(screen.getByRole("status")).toHaveTextContent("Choose a recipe before exporting its PDF.");
    await user.selectOptions(screen.getByRole("combobox", { name: "Recipe for PDF" }), "r1");
    exportRecipePDF.mockRejectedValueOnce("recipe unavailable");
    await user.click(screen.getByRole("button", { name: "Export recipe PDF" }));
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("Unable to export the recipe PDF."));
    previewWorkspaceImport.mockResolvedValueOnce({ valid: false, format: "", schemaVersion: 0, recordCount: 0, recordKinds: [], omissions: [], errors: ["bad backup"] });
    const file = new File(["bad"], "bad.json", { type: "application/json" });
    Object.defineProperty(file, "text", { value: async () => "bad" });
    fireEvent.change(screen.getByLabelText("Choose a Nooch JSON file"), { target: { files: [file] } });
    await waitFor(() => expect(screen.getByText("Import cannot be applied")).toBeInTheDocument());
    previewWorkspaceImport.mockRejectedValueOnce("preview unavailable");
    fireEvent.change(screen.getByLabelText("Choose a Nooch JSON file"), { target: { files: [file] } });
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("Unable to inspect workspace import."));
    previewWorkspaceImport.mockResolvedValueOnce({ valid: true, format: "daily.workspace", schemaVersion: 2, recordCount: 1, recordKinds: ["workspace"], omissions: [], errors: [] });
    const validBackup = JSON.stringify({ manifest: { recordKinds: ["workspace"] }, records: [{ kind: "workspace" }] });
    const validFile = new File([validBackup], "backup.json", { type: "application/json" });
    Object.defineProperty(validFile, "text", { value: async () => validBackup });
    fireEvent.change(screen.getByLabelText("Choose a Nooch JSON file"), { target: { files: [validFile] } });
    await waitFor(() => expect(screen.getByRole("button", { name: "Restore this validated backup" })).toBeInTheDocument());
    applyWorkspaceImport.mockRejectedValueOnce("restore unavailable");
    await user.click(screen.getByRole("button", { name: "Restore this validated backup" }));
    await waitFor(() => expect(screen.getByText("Unable to apply workspace restore.")).toBeInTheDocument());
  });

  it("reports initial transfer-option failures and visible omissions", async () => {
    ensureWorkspace.mockRejectedValueOnce("workspace unavailable");
    const first = renderWithProviders(<DataTransferPage />);
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("Unable to load transfer options."));
    first.unmount();
    vi.clearAllMocks();
    ensureWorkspace.mockResolvedValue({ id: "w1", revision: 2n });
    listRecipes.mockResolvedValue([]);
    exportWorkspace.mockResolvedValue({ filename: "daily-workspace.json", content: JSON.stringify({ format: "daily.workspace", manifest: { recordKinds: ["workspace"] }, records: [{ kind: "workspace", id: "w1", revision: 2 }] }), omissions: ["inventory"] });
    renderWithProviders(<DataTransferPage />);
    await waitFor(() => expect(screen.getByRole("button", { name: "Download workspace backup" })).toBeInTheDocument());
    await userEvent.click(screen.getAllByRole("button", { name: "Download workspace backup" }).at(-1)!);
    await waitFor(() => expect(screen.getByText("Backup ready. Omitted domains: 1.")).toBeInTheDocument());
    previewWorkspaceImport.mockResolvedValueOnce({ valid: true, format: "daily.workspace", schemaVersion: 2, recordCount: 1, recordKinds: ["workspace"], omissions: ["inventory"], errors: [] });
    const file = new File(["{}"], "backup.json", { type: "application/json" });
    Object.defineProperty(file, "text", { value: async () => "{}" });
    fireEvent.change(screen.getByLabelText("Choose a Nooch JSON file"), { target: { files: [file] } });
    await waitFor(() => expect(screen.getByText("Unsupported domains omitted and preserved: inventory.")).toBeInTheDocument());
  });
});
