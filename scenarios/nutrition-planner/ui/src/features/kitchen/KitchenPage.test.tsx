import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { create } from "@bufbuild/protobuf";
import { ProfileSchema } from "@vrooli/proto-types/nutrition-planner/v1/profile/profile_pb";
import { expectNoA11yViolations, renderWithProviders } from "../../test-utils";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

const listInventoryBatches = vi.hoisted(() => vi.fn());
const listInventoryEvents = vi.hoisted(() => vi.fn());
const recordInventoryEvent = vi.hoisted(() => vi.fn());
const listRecipes = vi.hoisted(() => vi.fn());
const getProfile = vi.hoisted(() => vi.fn());
const applyProfile = vi.hoisted(() => vi.fn());
const previewProfile = vi.hoisted(() => vi.fn());
const saveKitchenDevices = vi.hoisted(() => vi.fn());
const listShoppingAcquisitions = vi.hoisted(() => vi.fn());
vi.mock("../../api/inventory", () => ({ listInventoryBatches, listInventoryEvents, recordInventoryEvent }));
vi.mock("../../api/recipes", () => ({ listRecipes }));
vi.mock("../../api/profile", () => ({ getProfile, applyProfile, previewProfile, saveKitchenDevices }));
vi.mock("../../api/workspace", () => ({ ensureWorkspace: vi.fn().mockResolvedValue({ id: "w1" }) }));
vi.mock("../../api/acquisitions", () => ({ listShoppingAcquisitions }));

import { KitchenPage } from "./KitchenPage";
import { kitchenScene } from "./equipmentArtwork";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { localDateString } from "../../lib/dates";
import { mealPrioritiesPath } from "../../lib/priorityScope";

const t = i18n.t.bind(i18n);
const kitchen = strings.kitchen;

function acquisition(reviewId: string, time: string, stock: Record<string, string>) {
  return {
    receipt: { reviewId, createdAt: `2026-10-05T${time}:00Z`, recoveredAt: "", lines: [
      { lineKey: "ingredient:tofu", itemId: "tofu", label: "Firm tofu", amount: "400", unit: "g" },
    ] },
    stock: [{ lineKey: "ingredient:tofu", label: "Firm tofu", stockEventId: `stock-${reviewId}`, unit: "g",
      plannedAmount: "800", outstandingAmount: "0", availableAfterPrep: "100", preparationDate: "2026-10-05", ...stock }],
  };
}

Object.defineProperty(HTMLElement.prototype, "scrollIntoView", { configurable: true, value: vi.fn() });

describe("KitchenPage", () => {
  beforeEach(async () => {
    await i18n.changeLanguage("en");
    vi.clearAllMocks();
    listInventoryBatches.mockResolvedValue([]);
    listInventoryEvents.mockResolvedValue([]);
    recordInventoryEvent.mockImplementation((input) => Promise.resolve({ id: input.id, lotId: input.lotId ?? input.id, workspaceId: input.workspaceId, kind: input.kind, itemId: input.itemId, amount: input.amount, amountMode: input.amountMode, expression: input.expression ?? "", storage: input.storage ?? "pantry", bestBeforeDate: input.bestBeforeDate ?? "", useSoon: input.useSoon ?? false, unit: input.unit, createdAt: new Date().toISOString() }));
    listRecipes.mockResolvedValue([]);
    listShoppingAcquisitions.mockResolvedValue({ acquisitions: [], nextBeforeReviewId: "" });
    let persistedProfile = { workspaceId: "w1", revision: 1n, preset: "vegan", presetVersion: 1n, activeRules: ["vegan"], excludedGroups: ["meat"], allergies: ["peanut"], appliances: ["stove"], cookware: ["saucepan"], tools: ["chef_knife"], kitchenDevices: [], costWeight: 0.2, effortWeight: 0.4, varietyWeight: 0.4, draftJson: "" };
    getProfile.mockImplementation(() => Promise.resolve(persistedProfile));
    previewProfile.mockResolvedValue({ savedPlanEligibility: { findings: [], unavailable: false, planRevision: 1n } });
    applyProfile.mockImplementation((input) => {
      persistedProfile = { ...persistedProfile, ...input, revision: persistedProfile.revision + 1n };
      return Promise.resolve({ profile: persistedProfile, matchingMeals: 0n, needsReviewMeals: 0n, excludedMeals: 0n });
    });
    saveKitchenDevices.mockImplementation((_workspaceId, devices) => { persistedProfile = { ...persistedProfile, kitchenDevices: devices, revision: persistedProfile.revision + 1n }; return Promise.resolve(persistedProfile); });
  });

  it("opens the Preferences tab with the meal scope selected from a planner link", async () => {
    renderWithProviders(<KitchenPage />, { route: mealPrioritiesPath({ date: localDateString(), slotName: "family dinner" }) });
    expect(await screen.findByRole("radio", { name: i18n.t(strings.kitchenPreferences.mealScope) })).toBeChecked();
    expect(screen.getByRole("tab", { name: t(strings.kitchenPreferences.heading) })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByText(/Applies to family dinner on .* only/)).toBeVisible();
  });

  it("shows two confirmed acquisitions beside current stock and opens an exact workspace receipt by keyboard", async () => {
    listShoppingAcquisitions.mockResolvedValue({ acquisitions: [
      acquisition("receipt-two", "15:00", { beforeAmount: "500", afterAmount: "900", currentAmount: "900" }),
      acquisition("receipt/one", "14:00", { beforeAmount: "100", afterAmount: "500", currentAmount: "900" }),
    ], nextBeforeReviewId: "" });
    const { container } = renderWithProviders(<KitchenPage />);
    const history = await screen.findByRole("region", { name: t(strings.kitchenAcquisitions.heading) });
    expect(await within(history).findByText(t(strings.kitchenAcquisitions.stockTransition, { before: "100", after: "500", unit: "g" }))).toBeVisible();
    expect(within(history).getByText(t(strings.kitchenAcquisitions.stockTransition, { before: "500", after: "900", unit: "g" }))).toBeVisible();
    const opening = within(history).getByRole("region", { name: t(strings.kitchenAcquisitions.startingStock) });
    expect(within(opening).getByText(t(kitchen.quantityWithUnit, { amount: "100", unit: "g" }))).toBeVisible();
    const balance = within(history).getByRole("region", { name: t(strings.kitchenAcquisitions.currentStock) });
    for (const amount of ["900", "800", "100"]) {
      expect(within(balance).getByText(t(kitchen.quantityWithUnit, { amount, unit: "g" }))).toBeVisible();
    }
    expect(within(history).getByRole("heading", { name: t(strings.kitchenAcquisitions.readyForPrep) })).toBeVisible();
    expect(within(history).getByRole("link", { name: t(strings.kitchenAcquisitions.reviewPrep) })).toHaveAttribute("href", expect.stringContaining("view=time-cost"));
    const links = within(history).getAllByRole("link", { name: /View receipt/ });
    expect(links).toHaveLength(2);
    expect(links[0]).toHaveAttribute("href", "/groceries?workspace=w1&receipt=receipt%2Fone");
    expect(links[1]).toHaveAttribute("href", "/groceries?workspace=w1&receipt=receipt-two");
    links[0]?.focus();
    await userEvent.tab();
    expect(links[1]).toHaveFocus();
    expect(screen.getByRole("heading", { name: t(kitchen.ingredients) })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: t(kitchen.batches) })).toBeInTheDocument();
    await expectNoA11yViolations(container);
  });

  it("offers another acquisition first while preparation still has a verified shortage", async () => {
    listShoppingAcquisitions.mockResolvedValue({ acquisitions: [acquisition("receipt-one", "14:00", {
      beforeAmount: "100", afterAmount: "500", currentAmount: "500", outstandingAmount: "300", availableAfterPrep: "0",
    })], nextBeforeReviewId: "" });
    renderWithProviders(<KitchenPage />);
    const prep = await screen.findByRole("region", { name: t(strings.kitchenAcquisitions.stillNeededForPrep) });
    expect(within(prep).getByRole("link", { name: t(strings.kitchenAcquisitions.recordAnother) })).toHaveAttribute("href", "/groceries?workspace=w1&afterReceipt=receipt-one");
    expect(within(prep).getByRole("link", { name: t(strings.kitchenAcquisitions.reviewPrep) })).toBeVisible();
  });

  it("keeps earlier receipts available without separating recent purchases from their balance", async () => {
    listShoppingAcquisitions.mockResolvedValue({ acquisitions: [
      acquisition("recent-two", "15:00", { beforeAmount: "500", afterAmount: "900", currentAmount: "900" }),
      acquisition("recent-one", "14:00", { beforeAmount: "100", afterAmount: "500", currentAmount: "900" }),
      acquisition("earlier", "13:00", { beforeAmount: "100", afterAmount: "300", currentAmount: "900" }),
    ], nextBeforeReviewId: "" });
    renderWithProviders(<KitchenPage />);
    await screen.findByRole("heading", { name: t(strings.kitchenAcquisitions.readyForPrep) });
    expect(screen.getAllByRole("link", { name: /View receipt/ })).toHaveLength(2);
    await userEvent.click(screen.getByText(t(strings.kitchenAcquisitions.earlierReceipts)));
    await waitFor(() => expect(screen.getAllByRole("link", { name: /View receipt/ })).toHaveLength(3));
  });

  it("keeps reversed and unmatched legacy receipts reviewable and focuses the earlier page on load", async () => {
    const reversed = acquisition("reversed", "16:00", {});
    reversed.receipt.recoveredAt = "2026-10-06T13:00:00Z";
    const older = acquisition("legacy", "14:00", { stockEventId: "" });
    listShoppingAcquisitions.mockImplementation((_workspace: string, cursor: string) => Promise.resolve(cursor
      ? { acquisitions: [older], nextBeforeReviewId: "" }
      : { acquisitions: [reversed], nextBeforeReviewId: "reversed" }));
    renderWithProviders(<KitchenPage />);
    const earlier = await screen.findByRole("button", { name: t(strings.kitchenAcquisitions.loadOlder) });
    earlier.focus();
    await userEvent.keyboard("{Enter}");
    expect(await screen.findByText(t(strings.kitchenAcquisitions.legacy))).toBeVisible();
    expect(screen.getByText(t(strings.kitchenAcquisitions.reversed))).toBeVisible();
    await waitFor(() => expect(screen.getAllByRole("link", { name: /View receipt/ })[0]).toHaveFocus());
    expect(listShoppingAcquisitions).toHaveBeenLastCalledWith("w1", "reversed", expect.any(AbortSignal));
  });

  it("shows saved equipment and groups recorded inventory evidence by storage", async () => {
    const stock = { id: "p1", kind: "purchase", itemId: "tofu", amount: "400", unit: "g", storage: "fridge", createdAt: "2026-10-05T12:00:00Z" };
    listInventoryEvents.mockResolvedValue([stock]);
    renderWithProviders(<KitchenPage />);
    await waitFor(() => expect(screen.getByRole("heading", { name: t(kitchen.ingredients) })).toBeInTheDocument());
    const quantity = t(kitchen.quantityWithUnit, stock);
    expect(screen.getByText(quantity)).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: t(kitchen.fridge) })).toBeInTheDocument();
    expect(screen.getByText(t(kitchen.lastChecked, { date: t(kitchen.noCheck) }))).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: t(kitchen.freezer) }));
    expect(screen.getByText(t(kitchen.stockEmpty))).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: t(kitchen.all) }));
    expect(screen.getByText(stock.itemId)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: t(kitchen.manageShopping) })).toHaveAttribute("href", "/groceries");
    await userEvent.click(screen.getByRole("tab", { name: t(kitchen.equipment) }));
    expect(screen.getByRole("heading", { name: t(kitchen.equipmentQuestion) })).toBeVisible();
    expect(screen.getByText(t(kitchen.equipmentHelp))).toBeVisible();
    expect(screen.getByTestId("kitchen-selected-count")).toHaveTextContent(t(kitchen.selectedEquipmentCount, { count: 3 }));
    expect(screen.getByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.cooktop) }) })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: t(kitchen.selectEquipment, { equipment: t(kitchen.oven) }) })).toHaveAttribute("aria-pressed", "false");
  });

  it("[REQ:EXPL-002] derives Use soon from a recorded date and passes readable ingredient labels to Explore", async () => {
    const date = new Date();
    date.setDate(date.getDate() + 2);
    const bestBeforeDate = `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`;
    listInventoryEvents.mockResolvedValue([{ id: "a1", kind: "assertion", itemId: "greens", amount: "unknown", amountMode: "unknown", storage: "fridge", bestBeforeDate, useSoon: false, unit: "", createdAt: "2026-10-08T14:00:00Z" }]);
    listRecipes.mockResolvedValue([{ ingredients: [{ id: "greens", name: "Leafy greens" }] }]);
    renderWithProviders(<KitchenPage />);
    const findMeals = await screen.findByRole("link", { name: t(kitchen.findMeals) });
    const explore = new URL(findMeals.getAttribute("href") ?? "", "http://localhost");
    expect(explore.searchParams.get("ingredients")).toBe("greens");
    expect(explore.searchParams.get("ingredientNames")).toBe(JSON.stringify({ greens: "Leafy greens" }));
    expect(explore.searchParams.get("filter")).toBe("ingredients");
    expect(explore.searchParams.get("rules")).toBe("vegan");
    expect(screen.getByText(t(kitchen.lastChecked, { date: new Date("2026-10-08T14:00:00Z").toLocaleString("en") }))).toHaveTextContent(/10\/8\/2026/);
    expect(screen.getByText(t(kitchen.useSoonStatus, { source: t(kitchen.dateFlag) }))).toBeInTheDocument();
    expect(listInventoryEvents).toHaveBeenCalledTimes(1);
    expect(recordInventoryEvent).not.toHaveBeenCalled();
  });

  it("offers row actions that append stock evidence instead of rewriting history", async () => {
    const stock = { id: "a1", kind: "assertion", itemId: "beans", amount: "2", amountMode: "exact", unit: "cans", storage: "pantry", createdAt: "2026-10-08T14:00:00Z" };
    listInventoryEvents.mockResolvedValue([stock]);
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByText(t(kitchen.actions)));
    await userEvent.click(screen.getByRole("button", { name: t(kitchen.markOut) }));
    await waitFor(() => expect(recordInventoryEvent).toHaveBeenCalledWith(expect.objectContaining({ kind: "assertion", itemId: "beans", amount: "unknown", amountMode: "out", storage: "pantry", lotId: "a1" })));
    expect(screen.getAllByText(stock.itemId)).toHaveLength(1);
    expect(screen.getAllByText(t(kitchen.out)).length).toBeGreaterThan(1);
  });


  it("reveals stock editing on request and keeps adjustments tied to their saved lot", async () => {
    const lot = { id: "a1", lotId: "beans-lot", kind: "assertion", itemId: "beans", amount: "2", amountMode: "exact", unit: "cans", storage: "fridge", createdAt: "2026-10-08T14:00:00Z" };
    listInventoryEvents.mockResolvedValue([lot]);
    renderWithProviders(<KitchenPage />);
    const user = userEvent.setup();
    const add = await screen.findByRole("button", { name: t(kitchen.addIngredient) });
    expect(add).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByLabelText(t(kitchen.ingredient))).not.toBeInTheDocument();
    await user.click(add);
    expect(screen.getByLabelText(t(kitchen.ingredient))).toHaveFocus();
    await user.click(screen.getByRole("button", { name: t(strings.actions.cancel) }));
    expect(add).toHaveFocus();

    await user.click(screen.getByText(t(kitchen.actions)));
    const saveStorage = screen.getByRole("button", { name: t(kitchen.saveStorage) });
    expect(saveStorage).toBeDisabled();
    await user.selectOptions(screen.getByLabelText(t(kitchen.moveIngredient, { item: "beans" })), "freezer");
    expect(saveStorage).toBeEnabled();

    const adjust = screen.getByRole("button", { name: t(kitchen.adjustAmount) });
    await user.click(adjust);
    expect(screen.getByLabelText(t(kitchen.amountMode))).toHaveFocus();
    expect(screen.getByLabelText(t(kitchen.ingredient))).toHaveAttribute("readonly");
    expect(screen.getByLabelText(t(kitchen.ingredient))).toHaveValue("beans");
    await user.clear(screen.getByLabelText(t(kitchen.amount)));
    await user.type(screen.getByLabelText(t(kitchen.amount)), "1");
    await user.click(screen.getByRole("button", { name: t(kitchen.saveAmount) }));
    await waitFor(() => expect(recordInventoryEvent).toHaveBeenCalledWith(expect.objectContaining({ itemId: "beans", lotId: "beans-lot", amount: "1", storage: "fridge" })));
  });

  it("[REQ:SYS-006] persists disconnected stock locally and requires an online review and explicit confirmation", async () => {
    localStorage.clear();
    const connection = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
    try {
      const user = userEvent.setup();
      const opened = renderWithProviders(<KitchenPage />);
      await user.click(await screen.findByRole("button", { name: t(kitchen.addIngredient) }));
      await user.type(await screen.findByLabelText(t(kitchen.ingredient)), "chickpeas");
      await user.type(screen.getByLabelText(t(kitchen.amount)), "2");
      await user.type(screen.getByLabelText(t(kitchen.unit)), "cans");
      await user.click(screen.getByRole("button", { name: t(strings.actualDrafts.saveStock) }));
      expect(await screen.findByText(t(strings.actualDrafts.savedOnDevice), { exact: false })).toBeInTheDocument();
      expect(recordInventoryEvent).not.toHaveBeenCalled();
      opened.unmount();

      renderWithProviders(<KitchenPage />);
      const panel = await screen.findByRole("region", { name: t(strings.actualDrafts.stockTitle) });
      expect(within(panel).getByText(t(kitchen.stockDraftSummary, { item: "chickpeas", amount: "2 cans", storage: t(kitchen.pantry) }))).toBeInTheDocument();
      expect(within(panel).getByRole("button", { name: t(strings.actualDrafts.review) })).toBeDisabled();
      act(() => { connection.mockReturnValue(true); window.dispatchEvent(new Event("online")); });
      expect(recordInventoryEvent).not.toHaveBeenCalled();
      await user.click(within(panel).getByRole("button", { name: t(strings.actualDrafts.review) }));
      expect(await within(panel).findByText((content) => content.includes(t(strings.actualDrafts.stockNone)))).toBeInTheDocument();
      expect(listInventoryEvents).toHaveBeenLastCalledWith("w1", { fresh: true });
      expect(recordInventoryEvent).not.toHaveBeenCalled();

      const confirm = within(panel).getByRole("button", { name: t(strings.actualDrafts.confirm) });
      fireEvent.click(confirm);
      fireEvent.click(confirm);
      expect(await within(panel).findByText(t(strings.actualDrafts.recorded))).toBeInTheDocument();
      expect(recordInventoryEvent).toHaveBeenCalledTimes(1);
      expect(recordInventoryEvent).toHaveBeenCalledWith(expect.objectContaining({ itemId: "chickpeas", amount: "2", unit: "cans", stockDraftBase: { latestEventId: "", matchingEventIds: [] } }));
    } finally {
      connection.mockRestore();
      localStorage.clear();
    }
  });

  it("preserves a stock draft if its lot changes after online review", async () => {
    localStorage.clear();
    const connection = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
    try {
      const lot = { id: "a1", lotId: "beans-lot", kind: "assertion", itemId: "beans", amount: "2", amountMode: "exact", unit: "cans", storage: "pantry", bestBeforeDate: "", createdAt: "2026-10-08T14:00:00Z" };
      listInventoryEvents.mockResolvedValue([lot]);
      const user = userEvent.setup();
      renderWithProviders(<KitchenPage />);
      await user.click(await screen.findByText(t(kitchen.actions)));
      await user.click(screen.getByRole("button", { name: t(kitchen.markOut) }));
      const panel = await screen.findByRole("region", { name: t(strings.actualDrafts.stockTitle) });
      act(() => { connection.mockReturnValue(true); window.dispatchEvent(new Event("online")); });
      await user.click(within(panel).getByRole("button", { name: t(strings.actualDrafts.review) }));
      const confirm = await within(panel).findByRole("button", { name: t(strings.actualDrafts.confirm) });
      listInventoryEvents.mockResolvedValue([lot, { ...lot, id: "a2", amount: "5", createdAt: "2026-10-09T14:00:00Z" }]);
      await user.click(confirm);
      expect(await within(panel).findByRole("alert")).toHaveTextContent(t(strings.actualDrafts.stockChanged));
      expect(within(panel).getByText(t(kitchen.stockDraftSummary, { item: "beans", amount: t(kitchen.out), storage: t(kitchen.pantry) }))).toBeInTheDocument();
      expect(recordInventoryEvent).not.toHaveBeenCalled();
    } finally {
      connection.mockRestore();
      localStorage.clear();
    }
  });
  it("keeps inventory unknown when no evidence exists", async () => {
    getProfile.mockResolvedValue(undefined);
    renderWithProviders(<KitchenPage />);
    await waitFor(() => expect(screen.getByText(t(kitchen.stockEmpty))).toBeInTheDocument());
    expect(screen.getByText(t(kitchen.noBatches))).toBeInTheDocument();
  });

  it("records and displays qualitative evidence without turning it into a quantity", async () => {
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("button", { name: t(kitchen.addIngredient) }));
    await userEvent.type(await screen.findByLabelText(t(kitchen.ingredient)), "rice");
    await userEvent.selectOptions(screen.getByLabelText(t(kitchen.amountMode)), "qualitative");
    await userEvent.selectOptions(screen.getByLabelText(t(kitchen.storage)), "freezer");
    await userEvent.type(screen.getByLabelText(t(kitchen.originalExpression)), "Some left");
    await userEvent.type(screen.getByLabelText(t(kitchen.bestBefore)), "2099-01-01");
    await userEvent.click(screen.getByLabelText(t(kitchen.flaggedUseSoon)));
    await userEvent.click(screen.getByRole("button", { name: t(kitchen.addIngredient) }));
    await waitFor(() => expect(recordInventoryEvent).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", kind: "assertion", itemId: "rice", amount: "unknown", amountMode: "qualitative", expression: "Some left", storage: "freezer", bestBeforeDate: "2099-01-01", useSoon: true, lotId: expect.stringContaining("lot-"), unit: "" })));
    expect(screen.getByRole("heading", { name: t(kitchen.freezer) })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: t(kitchen.findMeals) })).toHaveAttribute("href", expect.stringContaining("ingredients=rice"));
    expect(screen.getByRole("link", { name: t(kitchen.findMeals) })).toHaveAttribute("href", expect.stringContaining("filter=ingredients"));
    expect(screen.getByRole("link", { name: t(kitchen.findMeals) })).toHaveAttribute("href", expect.stringContaining("rules=vegan"));
    expect(screen.getByText(t(kitchen.useSoonStatus, { source: t(kitchen.manualFlag) }))).toBeVisible();
    expect(screen.queryByText(/Some left g/)).not.toBeInTheDocument();
  });

  it("opens the authoritative Cooktop tile from the scene without changing saved equipment", async () => {
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: t(kitchen.equipment) }));
    await userEvent.click(screen.getByRole("tab", { name: t(kitchen.cookware) }));
    await userEvent.click(screen.getByRole("button", { name: t(strings.kitchenScene.viewTile) }));
    expect(screen.getByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.cooktop) }) })).toHaveFocus();
    expect(previewProfile).not.toHaveBeenCalled();
    expect(applyProfile).not.toHaveBeenCalled();
  });

  it("previews affected meals before a removal and retains the reviewed meals after saving", async () => {
    const affectedRecipe = "Sesame tofu";
    const previouslyIneligible = "Already ineligible";
    previewProfile.mockResolvedValue({ savedPlanEligibility: { unavailable: false, planRevision: 1n, findings: [
      { recipeId: "tofu", recipeRevision: 1n, recipeName: affectedRecipe, date: "2026-12-07", slotName: "dinner",
        previousStatus: "eligible", status: "ineligible", reasons: [{ code: "method_requirement_unavailable", rule: "stove" }] },
      { recipeId: "soup", recipeRevision: 1n, recipeName: previouslyIneligible, date: "2026-12-08", slotName: "dinner",
        previousStatus: "ineligible", status: "ineligible", reasons: [] },
    ] } });
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: t(kitchen.equipment) }));
    const tile = screen.getByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.cooktop) }) });
    await userEvent.click(tile);
    const heading = await screen.findByRole("heading", { name: t(kitchen.reviewRemoval, { equipment: t(kitchen.cooktop) }) });
    expect(heading).toHaveFocus();
    expect(previewProfile).toHaveBeenLastCalledWith(expect.objectContaining({ expectedRevision: 1n, appliances: [] }));
    expect(applyProfile).not.toHaveBeenCalled();
    expect(screen.getByText(affectedRecipe)).toBeVisible();
    expect(screen.queryByText(previouslyIneligible)).not.toBeInTheDocument();
    expect(tile).toHaveAttribute("aria-pressed", "true");

    await userEvent.click(screen.getByRole("button", { name: t(strings.actions.cancel) }));
    expect(tile).toHaveFocus();
    expect(applyProfile).not.toHaveBeenCalled();
    await userEvent.click(tile);
    await userEvent.click(await screen.findByRole("button", { name: t(kitchen.confirmRemoval) }));
    expect(await screen.findByRole("heading", { name: t(kitchen.equipmentRemoved, { equipment: t(kitchen.cooktop) }) })).toHaveFocus();
    expect(applyProfile).toHaveBeenCalledOnce();
    expect(applyProfile).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", expectedRevision: 1n, appliances: [] }));
    expect(tile).toHaveAttribute("aria-pressed", "false");
    expect(screen.getByRole("link", { name: t(strings.setupPlanImpact.reviewWeek) })).toHaveAttribute("href", expect.stringContaining("date=2026-12-07"));
  });

  it("keeps saved equipment when the impact preview fails and recovers on retry", async () => {
    previewProfile.mockRejectedValueOnce(new Error("connection lost"));
    renderWithProviders(<KitchenPage />, { route: "/kitchen?tab=equipment" });
    const tile = await screen.findByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.cooktop) }) });
    await userEvent.click(tile);
    expect(await screen.findByRole("alert")).toHaveTextContent(t(kitchen.removalReviewError));
    expect(tile).toHaveAttribute("aria-pressed", "true");
    expect(applyProfile).not.toHaveBeenCalled();
    await userEvent.click(tile);
    expect(await screen.findByText(t(kitchen.noAffectedMeals))).toBeVisible();
    expect(applyProfile).not.toHaveBeenCalled();
  });

  it("retains equipment controls when the scene fails", async () => {
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: t(kitchen.equipment) }));
    fireEvent.error(screen.getByRole("img", { name: t(strings.kitchenScene.alt) }));
    expect(screen.getByText(t(strings.kitchenScene.unavailable))).toHaveAttribute("role", "status");
    expect(screen.getByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.cooktop) }) })).toBeEnabled();
    expect(applyProfile).not.toHaveBeenCalled();
  });

  it("ships the reviewed, bounded Light and Evening scene assets", () => {
    for (const appearance of [kitchenScene.light, kitchenScene.dark]) {
      const bytes = readFileSync(resolve("public", appearance.src.slice(1)));
      expect(bytes.toString("ascii", 8, 12)).toBe("WEBP");
      expect(bytes.length).toBeLessThan(150 * 1024);
      expect(createHash("sha256").update(bytes).digest("hex")).toBe(appearance.sha256);
    }
  });

  it("saves an appliance change immediately while preserving the rest of the profile", async () => {
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: t(kitchen.equipment) }));
    await userEvent.click(screen.getByRole("button", { name: t(kitchen.selectEquipment, { equipment: t(kitchen.oven) }) }));
    await waitFor(() => expect(applyProfile).toHaveBeenCalledWith({
      workspaceId: "w1", expectedRevision: 1n, preset: "vegan", excludedGroups: ["meat"], allergies: ["peanut"], appliances: ["stove", "oven"], cookware: ["saucepan"], tools: ["chef_knife"], costWeight: 0.2, effortWeight: 0.4, varietyWeight: 0.4,
    }));
    expect(screen.getByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.oven) }) })).toHaveAttribute("aria-pressed", "true");
  });

  it("offers the complete R15.2 equipment catalog and persists canonical IDs", async () => {
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: t(kitchen.equipment) }));
    await userEvent.click(screen.getByText(t(kitchen.moreEquipment), { selector: "summary" }));
    for (const label of [kitchen.pressureCooker, kitchen.kettle, kitchen.foodProcessor, kitchen.immersionBlender, kitchen.refrigerator, kitchen.freezerAccess]) {
      expect(screen.getByRole("button", { name: t(kitchen.selectEquipment, { equipment: t(label) }) })).toBeVisible();
    }
    await userEvent.click(screen.getByRole("button", { name: t(kitchen.selectEquipment, { equipment: t(kitchen.pressureCooker) }) }));
    await waitFor(() => expect(applyProfile).toHaveBeenLastCalledWith(expect.objectContaining({ appliances: ["stove", "pressure_cooker"] })));

    await userEvent.click(screen.getByRole("tab", { name: t(kitchen.cookware) }));
    for (const label of [kitchen.casseroleDish, kitchen.steamerBasket]) {
      expect(screen.getByRole("button", { name: t(kitchen.selectEquipment, { equipment: t(label) }) })).toBeVisible();
    }
    await userEvent.click(screen.getByRole("button", { name: t(kitchen.selectEquipment, { equipment: t(kitchen.casseroleDish) }) }));
    await waitFor(() => expect(applyProfile).toHaveBeenLastCalledWith(expect.objectContaining({ cookware: ["saucepan", "casserole_dish"] })));

    await userEvent.click(screen.getByRole("tab", { name: t(kitchen.tools) }));
    expect(screen.getByRole("button", { name: t(kitchen.selectEquipment, { equipment: t(kitchen.basicUtensils) }) })).toBeVisible();
    await userEvent.click(screen.getByRole("button", { name: t(kitchen.selectEquipment, { equipment: t(kitchen.kitchenScale) }) }));
    await waitFor(() => expect(applyProfile).toHaveBeenLastCalledWith(expect.objectContaining({ tools: ["chef_knife", "kitchen_scale"] })));
  });

  it("shows legacy cookware IDs as their canonical selected choices", async () => {
    getProfile.mockResolvedValue(create(ProfileSchema, {
      workspaceId: "w1", revision: 3n, preset: "vegan", appliances: ["stove"],
      cookware: ["stock_pot", "sheet_pan"], tools: ["chef_knife"],
    }));
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: t(kitchen.equipment) }));
    await userEvent.click(screen.getByRole("tab", { name: t(kitchen.cookware) }));
    expect(screen.getByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.stockpot) }) })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.bakingSheet) }) })).toHaveAttribute("aria-pressed", "true");
  });

  it("saves range and pressure-only multicooker device details without changing categories, then reloads them", async () => {
    const view = renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: t(kitchen.equipment) }));
    await userEvent.click(screen.getByText(t(kitchen.devices), { selector: "summary" }));
    await userEvent.type(screen.getByLabelText(t(kitchen.capacity)), "5 burners");
    await userEvent.click(screen.getByLabelText(t(kitchen.cooktop)));
    await userEvent.click(screen.getByLabelText(t(kitchen.oven)));
    await userEvent.click(screen.getByRole("button", { name: t(kitchen.addDevice) }));
    await waitFor(() => expect(screen.getByText(t(kitchen.deviceFunctions, { functions: `${t(kitchen.cooktop)}, ${t(kitchen.oven)}` }))).toBeInTheDocument());
    const range = saveKitchenDevices.mock.calls.at(-1)?.[1][0];
    expect(range).toMatchObject({ type: "range", count: 1, capacity: "5 burners", capabilities: ["cooktop", "oven"] });
    expect(range.id).toMatch(/^device-/);
    await userEvent.selectOptions(screen.getByLabelText(t(kitchen.deviceType)), "multicooker");
    await userEvent.clear(screen.getByLabelText(t(kitchen.capacity)));
    await userEvent.type(screen.getByLabelText(t(kitchen.capacity)), "6 qt");
    await userEvent.click(screen.getByLabelText(t(kitchen.pressureCook)));
    await userEvent.click(screen.getByRole("button", { name: t(kitchen.addDevice) }));
    await waitFor(() => expect(screen.getByText(t(kitchen.deviceFunctions, { functions: t(kitchen.pressureCook) }))).toBeInTheDocument());
    expect(saveKitchenDevices).toHaveBeenLastCalledWith("w1", expect.arrayContaining([
      expect.objectContaining({ id: range.id, type: "range", capabilities: ["cooktop", "oven"] }),
      expect.objectContaining({ type: "multicooker", count: 1, capacity: "6 qt", capabilities: ["pressure_cook"] }),
    ]));
    expect(screen.getByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.cooktop) }) })).toHaveAttribute("aria-pressed", "true");
    view.unmount();
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: t(kitchen.equipment) }));
    expect(screen.getByText(t(kitchen.deviceFunctions, { functions: `${t(kitchen.cooktop)}, ${t(kitchen.oven)}` }))).toBeInTheDocument();
    expect(screen.getByText(t(kitchen.deviceFunctions, { functions: t(kitchen.pressureCook) }))).toBeInTheDocument();
    await userEvent.click(screen.getByRole("tab", { name: t(kitchen.cookware) }));
    expect(screen.getByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.saucepan) }) })).toHaveAttribute("aria-pressed", "true");
  });

  it("shows and persists semantic cookware and tool selections", async () => {
    const view = renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: t(kitchen.equipment) }));
    await userEvent.click(screen.getByRole("tab", { name: t(kitchen.cookware) }));
    expect(screen.getByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.saucepan) }) })).toHaveAttribute("aria-pressed", "true");
    await userEvent.click(screen.getByRole("button", { name: t(kitchen.selectEquipment, { equipment: t(kitchen.fryingPan) }) }));
    await waitFor(() => expect(applyProfile).toHaveBeenLastCalledWith(expect.objectContaining({ cookware: ["saucepan", "frying_pan"], tools: ["chef_knife"] })));
    await waitFor(() => expect(screen.getByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.fryingPan) }) })).toBeInTheDocument());
    await userEvent.click(screen.getByRole("tab", { name: t(kitchen.tools) }));
    expect(screen.getByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.chefsKnife) }) })).toHaveAttribute("aria-pressed", "true");
    await userEvent.click(screen.getByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.chefsKnife) }) }));
    await userEvent.click(await screen.findByRole("button", { name: t(kitchen.confirmRemoval) }));
    await waitFor(() => expect(applyProfile).toHaveBeenLastCalledWith(expect.objectContaining({ cookware: ["saucepan", "frying_pan"], tools: [] })));
    await userEvent.click(screen.getByRole("tab", { name: t(kitchen.cookware) }));
    expect(screen.getByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.fryingPan) }) })).toHaveAttribute("aria-pressed", "true");
    view.unmount();
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: t(kitchen.equipment) }));
    await userEvent.click(screen.getByRole("tab", { name: t(kitchen.cookware) }));
    expect(screen.getByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.saucepan) }) })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.fryingPan) }) })).toHaveAttribute("aria-pressed", "true");
    await userEvent.click(screen.getByRole("tab", { name: t(kitchen.tools) }));
    expect(screen.getByRole("button", { name: t(kitchen.selectEquipment, { equipment: t(kitchen.chefsKnife) }) })).toHaveAttribute("aria-pressed", "false");
  });

  it("keeps an equipment choice visible after save failure and retries it", async () => {
    applyProfile.mockRejectedValueOnce(new Error("offline"));
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: t(kitchen.equipment) }));
    await userEvent.click(screen.getByRole("button", { name: t(kitchen.selectEquipment, { equipment: t(kitchen.oven) }) }));
    expect(await screen.findByRole("alert")).toHaveTextContent("offline");
    expect(screen.getByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.oven) }) })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByText(t(kitchen.unsavedEquipmentChoice, { equipment: t(kitchen.oven) }))).toBeVisible();
    expect(screen.getByTestId("kitchen-selected-count")).toHaveTextContent(t(kitchen.selectedEquipmentCount, { count: 4 }));
    await userEvent.click(screen.getByRole("button", { name: t(kitchen.retryEquipmentSave) }));
    await waitFor(() => expect(screen.queryByText(t(kitchen.unsavedEquipmentChoice, { equipment: t(kitchen.oven) }))).not.toBeInTheDocument());
    expect(screen.getByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.oven) }) })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByTestId("kitchen-selected-count")).toHaveTextContent(t(kitchen.selectedEquipmentCount, { count: 4 }));
    expect(applyProfile).toHaveBeenCalledTimes(2);
  });

  it("lets a user discard a cookware choice that could not be saved", async () => {
    applyProfile.mockRejectedValue(new Error("profile unavailable"));
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: t(kitchen.equipment) }));
    await userEvent.click(screen.getByRole("tab", { name: t(kitchen.cookware) }));
    await userEvent.click(screen.getByRole("button", { name: t(kitchen.selectEquipment, { equipment: t(kitchen.fryingPan) }) }));
    expect(await screen.findByRole("alert")).toHaveTextContent("profile unavailable");
    expect(screen.getByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.fryingPan) }) })).toHaveAttribute("aria-pressed", "true");
    await userEvent.click(screen.getByRole("button", { name: t(kitchen.discardEquipmentChoice) }));
    expect(screen.getByRole("button", { name: t(kitchen.selectEquipment, { equipment: t(kitchen.fryingPan) }) })).toHaveAttribute("aria-pressed", "false");
    expect(screen.getByTestId("kitchen-selected-count")).toHaveTextContent(t(kitchen.selectedEquipmentCount, { count: 3 }));
  });

  it("mounts saved priorities beside household rules with a link to nutrition targets", async () => {
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: t(strings.kitchenPreferences.heading) }));
    const copy = strings.kitchenPreferences;
    expect(screen.getByRole("heading", { name: t(copy.heading) })).toBeInTheDocument();
    expect(screen.getAllByText(t(strings.kitchenFood.vegan))).toHaveLength(2);
    expect(screen.getByRole("slider", { name: t(copy.lowCost) })).toHaveValue("20");
    expect(screen.getByRole("slider", { name: t(copy.savingTime) })).toHaveValue("40");
    expect(screen.getByRole("link", { name: t(copy.nutritionTargets) })).toHaveAttribute("href", "/nutrition");
  });

  it("keeps keyboard focus and selection aligned across Kitchen and equipment tabs", async () => {
    renderWithProviders(<KitchenPage />);
    const onHand = await screen.findByRole("tab", { name: t(kitchen.onHand) });
    fireEvent.keyDown(onHand, { key: "End" });
    const preferences = screen.getByRole("tab", { name: t(strings.kitchenPreferences.heading) });
    expect(preferences).toHaveFocus();
    expect(preferences).toHaveAttribute("aria-selected", "true");
    fireEvent.keyDown(preferences, { key: "ArrowLeft" });
    const equipment = screen.getByRole("tab", { name: t(kitchen.equipment) });
    expect(equipment).toHaveFocus();
    fireEvent.keyDown(equipment, { key: "Home" });
    expect(onHand).toHaveFocus();
    fireEvent.keyDown(onHand, { key: "x" });
    expect(onHand).toHaveFocus();

    await userEvent.click(equipment);
    const appliances = screen.getByRole("tab", { name: t(kitchen.appliances) });
    fireEvent.keyDown(appliances, { key: "ArrowDown" });
    const cookware = screen.getByRole("tab", { name: t(kitchen.cookware) });
    expect(cookware).toHaveFocus();
    fireEvent.keyDown(cookware, { key: "End" });
    const tools = screen.getByRole("tab", { name: t(kitchen.tools) });
    expect(tools).toHaveFocus();
    fireEvent.keyDown(tools, { key: "ArrowUp" });
    expect(cookware).toHaveFocus();
    fireEvent.keyDown(cookware, { key: "Home" });
    expect(appliances).toHaveFocus();
  });

  it("keeps unconfigured equipment and preference values explicit", async () => {
    getProfile.mockResolvedValue(undefined);
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: t(kitchen.equipment) }));
    expect(screen.getByText(t(kitchen.needProfile))).toBeInTheDocument();
    expect(screen.getByRole("button", { name: t(kitchen.selectEquipment, { equipment: t(kitchen.oven) }) })).toBeDisabled();
    await userEvent.click(screen.getByRole("tab", { name: t(kitchen.cookware) }));
    expect(screen.getByRole("button", { name: t(kitchen.selectEquipment, { equipment: t(kitchen.fryingPan) }) })).toBeDisabled();
    await userEvent.click(screen.getByRole("tab", { name: t(strings.kitchenPreferences.heading) }));
    expect(screen.getByText(t(strings.kitchenPreferences.noProfile))).toBeInTheDocument();
  });

  it("opens Kitchen tabs in Arabic and moves keyboard focus in the RTL direction", async () => {
    await setLocale("ar");
    const { container } = renderWithProviders(<KitchenPage />);
    const start = await screen.findByRole("tab", { name: t(kitchen.onHand) });
    expect(document.documentElement).toHaveAttribute("dir", "rtl");
    fireEvent.keyDown(start, { key: "ArrowLeft" });
    const equipment = screen.getByRole("tab", { name: t(kitchen.equipment) });
    expect(equipment).toHaveFocus();
    expect(equipment).toHaveAttribute("aria-selected", "true");
    expect(screen.getByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.cooktop) }) })).toBeVisible();
    await expectNoA11yViolations(container);
  });

  it("shows the selected food pattern and dated meal scope in Japanese", async () => {
    await setLocale("ja");
    const date = localDateString();
    renderWithProviders(<KitchenPage />, { route: mealPrioritiesPath({ date, slotName: "dinner" }) });
    expect(await screen.findByRole("radio", { name: t(strings.kitchenPreferences.mealScope) })).toBeChecked();
    expect(screen.getAllByText(t(strings.kitchenFood.vegan))).toHaveLength(2);
    const formattedDate = new Intl.DateTimeFormat("ja", { month: "long", day: "numeric", year: "numeric", timeZone: "UTC" }).format(new Date(`${date}T12:00:00Z`));
    expect(screen.getByText(t(strings.kitchenPreferences.expiresAfterMeal, { date: formattedDate, slot: t(strings.meals.dinner) }))).toBeVisible();
  });

  it("labels saved preference fields when the profile records no values", async () => {
    const profile = { workspaceId: "w1", revision: 1n, preset: "", presetVersion: 1n, activeRules: [], excludedGroups: [], allergies: [], appliances: [], costWeight: 0.2, effortWeight: 0.4, varietyWeight: 0.4, draftJson: "" };
    getProfile.mockResolvedValue(profile);
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: t(strings.kitchenPreferences.heading) }));
    expect(screen.getByText(t(strings.kitchenPreferences.notConfigured))).toBeInTheDocument();
    expect(screen.getByText(t(strings.kitchenPreferences.noAllergies))).toBeInTheDocument();
    expect(screen.getByText(t(strings.kitchenPreferences.noGroups))).toBeInTheDocument();
  });

  it("shows one measured batch and falls back to event facts without inferring amounts", async () => {
    const historicalRecipe = "soup";
    listInventoryBatches.mockResolvedValue([{ id: "b1", recipeId: "missing-recipe", recipeRevision: 3n, yieldAmount: "4", availableAmount: "2", unit: "bowls" }]);
    listInventoryEvents.mockResolvedValue([
      { id: "e1", kind: "prepare", recipeId: historicalRecipe, itemId: "", amount: "", unit: "", createdAt: "2026-10-05T12:00:00Z" },
      { id: "e2", kind: "purchase", recipeId: "", itemId: "", amount: "", unit: "", createdAt: "2026-10-04T12:00:00Z" },
    ]);
    renderWithProviders(<KitchenPage />);
    await screen.findByRole("heading", { name: t(kitchen.batches) });
    expect(screen.getByText(t(kitchen.batchCount, { count: 1 }))).toBeInTheDocument();
    expect(screen.getByText(t(kitchen.savedRecipe))).toBeInTheDocument();
    expect(screen.queryByText(historicalRecipe)).not.toBeInTheDocument();
  });

  it("reports Kitchen loading errors and retains a non-Error appliance save failure", async () => {
    listRecipes.mockRejectedValueOnce("offline");
    const first = renderWithProviders(<KitchenPage />);
    expect(await screen.findByRole("alert")).toHaveTextContent(t(kitchen.loadError));
    expect(screen.queryByRole("tablist", { name: t(kitchen.sections) })).not.toBeInTheDocument();

    first.unmount();
    listRecipes.mockResolvedValue([]);
    applyProfile.mockRejectedValue("offline");
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: t(kitchen.equipment) }));
    await userEvent.click(screen.getByRole("button", { name: t(kitchen.selectEquipment, { equipment: t(kitchen.oven) }) }));
    expect(await screen.findByRole("alert")).toHaveTextContent(t(kitchen.equipmentSaveError));
    expect(screen.getByRole("button", { name: t(kitchen.removeEquipment, { equipment: t(kitchen.oven) }) })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: t(kitchen.discardEquipmentChoice) })).toBeVisible();
  });
});
