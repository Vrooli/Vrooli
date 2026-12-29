import { beforeEach, describe, expect, it, vi } from "vitest";
import { Code, ConnectError } from "@connectrpc/connect";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../../test-utils";
import { requireArrayItem } from "../../test-utils/assertions";
import { i18n } from "../../i18n";
import { strings } from "../../consts/strings";

const addManualShoppingItem = vi.hoisted(() => vi.fn());
const setShoppingAisles = vi.hoisted(() => vi.fn());
const getShoppingPreview = vi.hoisted(() => vi.fn());
const getPlan = vi.hoisted(() => vi.fn());
const getCoverage = vi.hoisted(() => vi.fn());
const setShoppingChecked = vi.hoisted(() => vi.fn());
const setShoppingPickup = vi.hoisted(() => vi.fn());
const setShoppingHaveThis = vi.hoisted(() => vi.fn());
const confirmShoppingPurchases = vi.hoisted(() => vi.fn());
const listInventoryEvents = vi.hoisted(() => vi.fn());
const listInventoryBatches = vi.hoisted(() => vi.fn());
const correctInventoryBatchYield = vi.hoisted(() => vi.fn());
const prepareInventoryBatch = vi.hoisted(() => vi.fn());
const consumeInventoryBatchPortion = vi.hoisted(() => vi.fn());
const undoInventoryBatchPortion = vi.hoisted(() => vi.fn());
const listRecipes = vi.hoisted(() => vi.fn());
const getProfile = vi.hoisted(() => vi.fn());
const exportGroceriesCSV = vi.hoisted(() => vi.fn());
const exportGroceriesPDF = vi.hoisted(() => vi.fn());
vi.mock("../../api/planning", () => ({ addManualShoppingItem, setShoppingAisles, getShoppingPreview, getPlan, setShoppingChecked, setShoppingPickup, setShoppingHaveThis, confirmShoppingPurchases, exportGroceriesPDF }));
vi.mock("../../api/nutrition", () => ({ getCoverage }));
vi.mock("../../api/inventory", () => ({ listInventoryEvents, listInventoryBatches, correctInventoryBatchYield, prepareInventoryBatch, consumeInventoryBatchPortion, undoInventoryBatchPortion }));
vi.mock("../../api/recipes", () => ({ listRecipes }));
vi.mock("../../api/profile", () => ({ getProfile }));
vi.mock("../../api/portability", () => ({ exportGroceriesCSV }));
vi.mock("../../api/workspace", () => ({ ensureWorkspace: vi.fn().mockResolvedValue({ id: "w1" }) }));
import { GroceriesPage } from "./GroceriesPage";

type PurchaseRequest = Parameters<typeof import("../../api/planning").confirmShoppingPurchases>[0];

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isPurchaseRequest(value: unknown): value is PurchaseRequest {
  return isRecord(value) && typeof value.workspaceId === "string" && typeof value.reviewId === "string"
    && Array.isArray(value.lines) && value.lines.every((line) => isRecord(line)
      && typeof line.lineKey === "string" && typeof line.itemId === "string" && typeof line.amount === "string"
      && typeof line.unit === "string" && typeof line.price === "string" && typeof line.omitted === "boolean"
      && (line.label === undefined || typeof line.label === "string")
      && (line.pickupId === undefined || typeof line.pickupId === "string")
      && (line.purchaseOnly === undefined || typeof line.purchaseOnly === "boolean"));
}

function purchaseRequestAt(index: number): PurchaseRequest {
  const args = requireArrayItem(confirmShoppingPurchases.mock.calls, index, "purchase confirmation call");
  const candidate: unknown = args[0];
  if (!isPurchaseRequest(candidate)) throw new Error("Purchase confirmation call did not contain a valid request.");
  return candidate;
}

describe("GroceriesPage", () => {
  beforeEach(async () => { await i18n.changeLanguage("en"); localStorage.clear(); sessionStorage.clear(); vi.clearAllMocks(); getShoppingPreview.mockReset(); getPlan.mockResolvedValue({ hasPlan: false }); getCoverage.mockResolvedValue([]); setShoppingChecked.mockResolvedValue(true); setShoppingHaveThis.mockResolvedValue(true); confirmShoppingPurchases.mockResolvedValue(undefined); listInventoryEvents.mockResolvedValue([]); listInventoryBatches.mockResolvedValue([]); listRecipes.mockResolvedValue([]); getProfile.mockResolvedValue(undefined); exportGroceriesCSV.mockResolvedValue({ filename: "daily-groceries.csv", content: "key,label\n", revision: 1n }); });
  it("opens an unscoped list for today and the next six local dates", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    try {
      vi.setSystemTime(new Date(2026, 11, 29, 22, 30));
      getShoppingPreview.mockResolvedValue({ revision: 7n, lines: [] });
      renderWithProviders(<GroceriesPage />);
      await waitFor(() => expect(getShoppingPreview).toHaveBeenCalledWith({
        workspaceId: "w1", expectedRevision: -1n, fromDate: "2026-12-29", toDate: "2027-01-04",
      }));
    } finally {
      vi.useRealTimers();
    }
  });

  it("adds a household item, shops in the saved aisle order, and records it on the receipt", async () => {
    const pantry = { key: "ingredient:rice", aisle: "pantry", label: "Rice", need: "300 g", stock: "unknown", missing: "300 g", packageCount: "unknown", price: "unknown", sourceRecipeIds: [], checked: false, haveThis: false };
    const initial = { revision: 1n, lines: [pantry], aisleOrder: ["pantry", "household", "other"], manualHistory: [] };
    let soap = { ...pantry, key: "", label: "Dish soap", aisle: "household", need: "2 bottle", missing: "2 bottle", manual: true };
    let projection = initial;
    getShoppingPreview.mockImplementation(() => Promise.resolve(projection));
    addManualShoppingItem.mockImplementation((_workspace: string, item: { lineKey: string }) => {
      soap = { ...soap, key: item.lineKey };
      projection = { ...initial, lines: [pantry, soap] };
      return Promise.resolve();
    });
    setShoppingAisles.mockImplementation((_workspace: string, { aisleOrder }: { aisleOrder: string[] }) => {
      projection = { ...initial, aisleOrder, lines: [soap, pantry] };
      return Promise.resolve();
    });
    renderWithProviders(<GroceriesPage />);
    await userEvent.click(await screen.findByRole("button", { name: "Add item" }));
    expect(screen.getByRole("textbox", { name: "Item name" })).toHaveFocus();
    await userEvent.type(screen.getByRole("textbox", { name: "Item name" }), "Dish soap");
    fireEvent.change(screen.getByRole("textbox", { name: "Quantity" }), { target: { value: "2" } });
    fireEvent.change(screen.getByRole("textbox", { name: "Unit" }), { target: { value: "bottle" } });
    await userEvent.selectOptions(screen.getByRole("combobox", { name: "Aisle" }), "household");
    await userEvent.click(screen.getByRole("button", { name: "Save item" }));
    await screen.findByRole("heading", { name: "Dish soap" });
    expect(screen.getByText(i18n.t(strings.groceries.buyQuantity, { quantity: "2 bottles" }))).toBeVisible();
    expect(screen.getByText(i18n.t(strings.manualGroceries.requested, { quantity: "2 bottles" }))).toBeInTheDocument();
    expect(addManualShoppingItem).toHaveBeenCalledWith("w1", { lineKey: expect.stringMatching(/^manual:/), label: "Dish soap", amount: "2", unit: "bottle", aisle: "household" });
    await userEvent.click(screen.getByRole("button", { name: "Aisle order" }));
    await userEvent.click(screen.getByRole("button", { name: "Move Household up" }));
    await userEvent.click(screen.getByRole("button", { name: "Save aisle order" }));
    await userEvent.click(screen.getByRole("button", { name: "Shop" }));
    expect(screen.getByText(i18n.t(strings.groceries.buyQuantity, { quantity: "2 bottles" }))).toBeVisible();
    const household = screen.getByRole("heading", { name: "Household" });
    expect(household.compareDocumentPosition(screen.getByRole("heading", { name: "Pantry" })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    await userEvent.click(screen.getByRole("checkbox", { name: "Check Dish soap" }));
    await userEvent.click(screen.getByRole("button", { name: "Review purchases" }));
    const review = screen.getByRole("region", { name: "Purchase preview" });
    await userEvent.type(within(review).getByRole("textbox", { name: "Actual quantity Dish soap" }), "2");
    expect(within(review).getByText(i18n.t(strings.manualGroceries.purchaseCount, { count: 1 }))).toBeInTheDocument();
    await userEvent.click(within(review).getByRole("button", { name: "Confirm and record purchase" }));
    expect(confirmShoppingPurchases).toHaveBeenCalledWith(expect.objectContaining({ lines: [{
      lineKey: soap.key, itemId: soap.key, amount: "2", unit: "bottle", price: "", omitted: false,
    }] }));
  });

  it("[REQ:GROC-006] separates review from the store checklist and remembers the chosen mode", async () => {
    getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [
      { key: "ingredient:rice", label: "rice", need: "300 g", stock: "unknown", missing: "300 g", packageCount: "unknown", price: "unknown", sourceRecipeIds: [], checked: false, haveThis: false },
      { key: "ingredient:beans", label: "beans", need: "2 cans", stock: "unknown", missing: "2 cans", packageCount: "unknown", price: "unknown", sourceRecipeIds: [], checked: true, haveThis: false },
    ] });
    renderWithProviders(<GroceriesPage />);
    await screen.findByRole("heading", { name: "Review what you need" });
    expect(screen.getAllByText(i18n.t(strings.groceries.have))).toHaveLength(2);
    await userEvent.click(screen.getByRole("button", { name: "Shop" }));
    expect(localStorage.getItem("nutrition-planner.groceries.mode")).toBe("shop");
    expect(screen.getByRole("heading", { name: "Shopping list" })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "beans" })).not.toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Picked up" })).toBeInTheDocument();
    await userEvent.click(screen.getAllByText(i18n.t(strings.groceries.details))[0]!);
    await userEvent.click(screen.getByRole("checkbox", { name: "Have this rice" }));
    expect(setShoppingHaveThis).toHaveBeenCalledWith({ workspaceId: "w1", lineKey: "ingredient:rice", haveThis: true });
    expect(screen.getByRole("checkbox", { name: "Check rice" })).not.toBeChecked();
    await userEvent.click(screen.getByRole("checkbox", { name: "Check rice" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Undo pickup of rice" })).toHaveFocus());
    expect(screen.queryByRole("button", { name: "Confirm and record purchase" })).not.toBeInTheDocument();
    expect(screen.getByText(/does not record payment, inventory, or eating/i)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Review purchases" }));
    expect(screen.getByRole("region", { name: "Purchase preview" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Confirm and record purchase" })).toBeInTheDocument();
    expect(localStorage.getItem("nutrition-planner.groceries.mode")).toBe("review");
    expect(screen.getByRole("heading", { name: "Confirm purchases" })).toHaveFocus();
  });
  it("[REQ:GROC-006] restores Shop after reload at a phone viewport", async () => {
    getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [
      { key: "ingredient:rice", label: "rice", need: "300 g", stock: "unknown", missing: "300 g", packageCount: "unknown", price: "unknown", sourceRecipeIds: [], checked: false, haveThis: false },
    ] });
    const originalMatchMedia = window.matchMedia.bind(window);
    const viewport = vi.spyOn(window, "matchMedia").mockImplementation((query) => {
      const result = originalMatchMedia(query);
      if (query === "(max-width: 767px)") Object.defineProperty(result, "matches", { configurable: true, value: false });
      return result;
    });
    try {
      renderWithProviders(<GroceriesPage />);
      await screen.findByRole("heading", { name: "Review what you need" });
      await userEvent.click(screen.getByRole("button", { name: "Shop" }));
      expect(await screen.findByRole("heading", { name: "Shopping list" })).toBeVisible();
      expect(localStorage.getItem("nutrition-planner.groceries.mode")).toBe("shop");

      cleanup();
      viewport.mockImplementation((query) => {
        const result = originalMatchMedia(query);
        if (query === "(max-width: 767px)") Object.defineProperty(result, "matches", { configurable: true, value: true });
        return result;
      });
      renderWithProviders(<GroceriesPage />);
      expect(await screen.findByRole("heading", { name: "Shopping list" })).toBeVisible();
      expect(screen.getByRole("button", { name: "Review" })).toHaveAttribute("aria-pressed", "false");
      expect(screen.getByRole("button", { name: "Shop" })).toHaveAttribute("aria-pressed", "true");
    } finally {
      viewport.mockRestore();
    }
  });
  it("retains the URL week scope on reload and requests groceries for that exact range", async () => {
    getShoppingPreview.mockResolvedValue({ revision: 5n, lines: [{ key: "ingredient:rice", label: "rice", need: "100 g", stock: "120 g", availableStock: "80 g", missing: "20 g", packageCount: "unknown", price: "unknown", sourceRecipeIds: ["target-recipe"], checked: false, haveThis: false }] });
    getPlan.mockResolvedValue({ hasPlan: true, draft: { occurrences: [], unresolved: [] } });
    renderWithProviders(<GroceriesPage />, { routerEntries: ["/groceries?fromDate=2026-10-27&toDate=2026-11-02"] });
    expect(await screen.findByText(i18n.t(strings.groceries.weekScope, { from: "2026-10-27", to: "2026-11-02" }))).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "rice" })).toBeInTheDocument();
    expect(screen.getByText(/120 g on hand/)).toBeVisible();
    expect(screen.getByText(i18n.t(strings.groceries.availableStock, { quantity: "80 g" }))).toBeVisible();
    expect(screen.getByText(i18n.t(strings.groceries.buyQuantity, { quantity: "20 g" }))).toBeVisible();
    expect(getShoppingPreview).toHaveBeenCalledWith({ workspaceId: "w1", expectedRevision: -1n, fromDate: "2026-10-27", toDate: "2026-11-02" });
    await waitFor(() => expect(getCoverage).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", fromDate: "2026-10-27", toDate: "2026-11-02" })));
  });
  it("does not treat the first known line amount as a basket estimate", async () => {
    getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [
      { key: "ingredient:rice", label: "rice", need: "1 bag", stock: "unknown", missing: "1 bag", packageCount: "1", price: "$4.00", checkoutTotal: "$4.00", sourceRecipeIds: [], checked: false, haveThis: false },
      { key: "ingredient:beans", label: "beans", need: "2 cans", stock: "unknown", missing: "2 cans", packageCount: "2", price: "$2.00", checkoutTotal: "$4.00", sourceRecipeIds: [], checked: false, haveThis: false },
    ] });
    renderWithProviders(<GroceriesPage />);
    await screen.findByRole("heading", { name: "Review what you need" });
    expect(screen.getByText(i18n.t(strings.groceries.checkoutEstimate)).nextElementSibling).toHaveTextContent("Not recorded");
    await userEvent.click(requireArrayItem(screen.getAllByText(i18n.t(strings.groceries.reviewDetail)), 0, "first purchase detail"));
    expect(screen.getAllByText(/Checkout total: \$4\.00/)).toHaveLength(2);
  });
  it("keeps basket estimate unavailable when line currencies are mixed or unknown", async () => {
    getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [
      { key: "ingredient:rice", label: "rice", need: "1 bag", stock: "unknown", missing: "1 bag", packageCount: "1", price: "USD 4.00", checkoutTotal: "USD 4.00", sourceRecipeIds: [], checked: false, haveThis: false },
      { key: "ingredient:beans", label: "beans", need: "2 cans", stock: "unknown", missing: "2 cans", packageCount: "unknown", price: "unknown", checkoutTotal: "unknown", sourceRecipeIds: [], checked: false, haveThis: false },
    ] });
    renderWithProviders(<GroceriesPage />);
    await screen.findByRole("heading", { name: "Review what you need" });
    expect(screen.getByText(i18n.t(strings.groceries.checkoutEstimate)).nextElementSibling).toHaveTextContent("Not recorded");
  });
  it("shows unknown facts and persists checklist-only state", async () => {
    getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [{ key: "ingredient:rice", label: "rice", need: "unknown", stock: "unknown", missing: "unknown", packageCount: "unknown", price: "unknown", sourceRecipeIds: ["r1"], checked: false, haveThis: false }] });
    renderWithProviders(<GroceriesPage />);
    await waitFor(() => expect(screen.getByRole("heading", { name: "rice" })).toBeInTheDocument());
    expect(screen.getByText(/Package price: unknown/)).toBeInTheDocument();
    expect(screen.getByText(/Portion cost: unknown · Checkout total: unknown · Actual spend: unknown/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("checkbox", { name: "Check rice" }));
    expect(setShoppingChecked).toHaveBeenCalledWith({ workspaceId: "w1", lineKey: "ingredient:rice", checked: true });
    await userEvent.click(screen.getByRole("checkbox", { name: "Have this rice" }));
    expect(setShoppingHaveThis).toHaveBeenCalledWith({ workspaceId: "w1", lineKey: "ingredient:rice", haveThis: true });
    expect(screen.getByRole("checkbox", { name: "Check rice" })).toBeChecked();
    await userEvent.click(screen.getByRole("checkbox", { name: "Have this rice" }));
    expect(setShoppingHaveThis).toHaveBeenLastCalledWith({ workspaceId: "w1", lineKey: "ingredient:rice", haveThis: false });
    expect(screen.getByRole("checkbox", { name: "Check rice" })).toBeChecked();
  });
  it("keeps the line unchanged when checklist persistence fails", async () => {
    getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [{ key: "ingredient:rice", label: "rice", need: "unknown", stock: "unknown", missing: "unknown", packageCount: "unknown", price: "unknown", sourceRecipeIds: [], checked: false }] });
    setShoppingChecked.mockRejectedValue(new Error("offline"));
    renderWithProviders(<GroceriesPage />);
    await waitFor(() => expect(screen.getByRole("checkbox", { name: "Check rice" })).toBeInTheDocument());
    await userEvent.click(screen.getByRole("checkbox", { name: "Check rice" }));
    expect(screen.getByRole("checkbox", { name: "Check rice" })).not.toBeChecked();
  });
  it("[REQ:SYS-006] queues offline pickup through reload, then writes the desired state once when reconnected", async () => {
    const online = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
    try {
      localStorage.setItem("nutrition-planner.groceries.mode", "shop");
      getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [{ key: "ingredient:rice", label: "rice", need: "100 g", stock: "unknown", missing: "100 g", packageCount: "unknown", price: "unknown", sourceRecipeIds: [], checked: false, haveThis: false }] });
      const first = renderWithProviders(<GroceriesPage />);
      await userEvent.click(await screen.findByRole("checkbox", { name: "Check rice" }));
      expect(await screen.findByRole("button", { name: "Undo pickup of rice" })).toHaveFocus();
      expect(await screen.findByText(/saved on this device until you reconnect/i)).toBeInTheDocument();
      expect(setShoppingChecked).not.toHaveBeenCalled();
      first.unmount();

      renderWithProviders(<GroceriesPage />);
      expect(await screen.findByRole("button", { name: "Undo pickup of rice" })).toBeInTheDocument();
      online.mockReturnValue(true);
      fireEvent(window, new Event("online"));
      await waitFor(() => expect(setShoppingChecked).toHaveBeenCalledOnce());
      expect(setShoppingChecked).toHaveBeenCalledWith({ workspaceId: "w1", lineKey: "ingredient:rice", checked: true, expectedPlanRevision: 1n });
      await waitFor(() => expect(screen.queryByText(/pending pickup changes/i)).not.toBeInTheDocument());
      expect(screen.getByRole("button", { name: "Undo pickup of rice" })).toBeInTheDocument();
    } finally {
      online.mockRestore();
    }
  });

  it("preserves the offline measured amount when the live requirement grows", async () => {
    const online = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
    const rice = { key: "ingredient:rice", label: "Rice", need: "800 g", stock: "100 g", missing: "700 g", packageCount: "unknown", price: "unknown",
      sourceRecipeIds: [], checked: false, haveThis: false, pickupUnit: "g", pickupAmount: "700", remainingToPickUp: "700 g" };
    let projection: { revision: bigint; lines: Array<typeof rice & { pickup?: { id: string; amount: string; unit: string; stockCompatible: boolean } }> } = { revision: 1n, lines: [rice] };
    try {
      localStorage.setItem("nutrition-planner.groceries.mode", "shop");
      getShoppingPreview.mockImplementation(() => Promise.resolve(projection));
      const first = renderWithProviders(<GroceriesPage />);
      await userEvent.click(await screen.findByRole("checkbox", { name: i18n.t(strings.groceries.checkedLabel, { item: rice.label }) }));
      expect(setShoppingPickup).not.toHaveBeenCalled();
      first.unmount();

      renderWithProviders(<GroceriesPage />);
      expect(await screen.findByRole("button", { name: i18n.t(strings.groceries.undoLabel, { item: rice.label }) })).toBeVisible();
      const changed = { ...rice, need: "1000 g", missing: "900 g", pickupAmount: "900", remainingToPickUp: "900 g" };
      projection = { revision: 2n, lines: [changed] };
      online.mockReturnValue(true);
      fireEvent(window, new Event("online"));
      const conflict = await screen.findByRole("region", { name: i18n.t(strings.groceries.queueConflictHeading) });
      expect(conflict).toHaveTextContent(i18n.t(strings.groceries.queueConflictNeed, { need: changed.missing }));
      expect(conflict).toHaveTextContent(i18n.t(strings.groceries.queueConflictAmount, { amount: "700", unit: "g" }));
      expect(setShoppingChecked).not.toHaveBeenCalled();
      expect(setShoppingPickup).not.toHaveBeenCalled();
      setShoppingPickup.mockImplementation((request: { pickupId: string }) => {
        const pickup = { id: request.pickupId, amount: "700", unit: "g", stockCompatible: true };
        projection = { revision: 2n, lines: [{ ...changed, checked: true, remainingToPickUp: "200 g", pickup }] };
        return Promise.resolve(pickup);
      });
      await userEvent.click(within(conflict).getByRole("button", { name: i18n.t(strings.groceries.queueConflictApply) }));
      await waitFor(() => expect(setShoppingPickup).toHaveBeenCalledOnce());
      expect(setShoppingPickup).toHaveBeenCalledWith(expect.objectContaining({ amount: "700", unit: "g", expectedPlanRevision: 2n }));
      await waitFor(() => expect(conflict).not.toBeInTheDocument());
      expect(confirmShoppingPurchases).not.toHaveBeenCalled();
    } finally {
      online.mockRestore();
    }
  });


  it("[REQ:SYS-006] restores actual purchase drafts through an offline reload and requires live review before an explicit write", async () => {
    const online = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
    const rice = { key: "ingredient:rice", label: "rice", need: "100 g", missing: "100 g", stock: "0 g", packageCount: "1", price: "", sourceRecipeIds: [], checked: false, haveThis: false };
    const beans = { ...rice, key: "ingredient:beans", label: "beans", need: "1 can" };
    try {
      getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [rice, beans] });
      const user = userEvent.setup();
      const first = renderWithProviders(<GroceriesPage />);
      await user.type(await screen.findByRole("textbox", { name: "Actual quantity rice" }), "40");
      await user.type(screen.getByRole("textbox", { name: "Actual price rice" }), "1.20");
      await user.click(screen.getByRole("checkbox", { name: "Omit beans" }));
      expect(screen.getByRole("status")).toHaveTextContent("Saved on this device. Not yet recorded.");
      expect(confirmShoppingPurchases).not.toHaveBeenCalled();
      first.unmount();
      sessionStorage.clear();

      getShoppingPreview.mockRejectedValueOnce(new Error("No retained shopping list"));
      renderWithProviders(<GroceriesPage />);
      const review = await screen.findByRole("region", { name: "Purchase preview" });
      expect(review).toHaveTextContent("40 g");
      expect(review).toHaveTextContent("Actual price: 1.20");
      expect(review).toHaveTextContent("Not purchased");
      expect(within(review).getByRole("button", { name: "Confirm and record purchase" })).toBeDisabled();

      online.mockReturnValue(true);
      fireEvent(window, new Event("online"));
      expect(confirmShoppingPurchases).not.toHaveBeenCalled();
      getShoppingPreview.mockRejectedValueOnce(new Error("Server still unreachable"));
      await user.click(within(review).getByRole("button", { name: "Review current shopping list" }));
      expect(await screen.findByRole("alert")).toHaveTextContent("Server still unreachable");
      expect(confirmShoppingPurchases).not.toHaveBeenCalled();

      getShoppingPreview.mockResolvedValue({ revision: 2n, lines: [{ ...rice, stock: "20 g", missing: "80 g" }, beans] });
      await user.click(within(review).getByRole("button", { name: "Review current shopping list" }));
      expect(await within(review).findByText(/The shopping list changed/)).toBeInTheDocument();
      expect(getShoppingPreview).toHaveBeenLastCalledWith(expect.objectContaining({ workspaceId: "w1" }), { fresh: true });
      expect(confirmShoppingPurchases).not.toHaveBeenCalled();
      const confirm = within(review).getByRole("button", { name: "Confirm and record purchase" });
      fireEvent.click(confirm);
      fireEvent.click(confirm);
      await waitFor(() => expect(confirmShoppingPurchases).toHaveBeenCalledOnce());
      expect(confirmShoppingPurchases).toHaveBeenCalledWith(expect.objectContaining({ lines: [
        expect.objectContaining({ lineKey: "ingredient:rice", amount: "40", unit: "g", price: "1.20", omitted: false }),
        expect.objectContaining({ lineKey: "ingredient:beans", omitted: true }),
      ] }));
      await waitFor(() => expect(screen.queryByRole("region", { name: "Purchase preview" })).not.toBeInTheDocument());
    } finally { online.mockRestore(); }
  });

  it("preserves a purchase draft if a reviewed line disappears before confirmation", async () => {
    const online = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
    const rice = { key: "ingredient:rice", label: "rice", need: "100 g", missing: "100 g", stock: "0 g", packageCount: "1", price: "", sourceRecipeIds: [], checked: false, haveThis: false };
    try {
      getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [rice] });
      const user = userEvent.setup();
      renderWithProviders(<GroceriesPage />);
      await user.type(await screen.findByRole("textbox", { name: "Actual quantity rice" }), "40");
      await user.click(screen.getByRole("button", { name: "Preview purchase" }));
      online.mockReturnValue(true);
      fireEvent(window, new Event("online"));
      await user.click(screen.getByRole("button", { name: "Review current shopping list" }));
      const confirm = await screen.findByRole("button", { name: "Confirm and record purchase" });
      getShoppingPreview.mockResolvedValue({ revision: 2n, lines: [] });
      await user.click(confirm);
      expect(await screen.findByText(/The shopping list changed/)).toBeInTheDocument();
      expect(confirmShoppingPurchases).not.toHaveBeenCalled();
      await user.click(screen.getByRole("button", { name: "Review current shopping list" }));
      const review = screen.getByRole("region", { name: "Purchase preview" });
      expect(within(review).getByRole("alert")).toHaveTextContent(/absent from the current list/);
      expect(review).toHaveTextContent("40 g");
      expect(within(review).getByRole("button", { name: "Confirm and record purchase" })).toBeDisabled();
      await user.click(within(review).getByRole("button", { name: "Remove rice from draft" }));
      expect(within(review).queryByText(/40 g/)).not.toBeInTheDocument();
      expect(confirmShoppingPurchases).not.toHaveBeenCalled();
    } finally { online.mockRestore(); }
  });

  it("estimates checkout from compatible package totals when every needed item has a price", async () => {
    getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [
      { key: "ingredient:rice", label: "rice", need: "300 g", missing: "200 g", stock: "100 g", packageCount: "1", checkoutTotal: "2.15 USD", sourceRecipeIds: [], checked: false, haveThis: false },
      { key: "ingredient:beans", label: "beans", need: "100 g", missing: "100 g", stock: "unknown", packageCount: "1", checkoutTotal: "1.2 USD", sourceRecipeIds: [], checked: false, haveThis: false },
      { key: "ingredient:oil", label: "oil", need: "20 ml", missing: "0 ml", stock: "20 ml", packageCount: "0", checkoutTotal: "unknown", sourceRecipeIds: [], checked: false, haveThis: false },
    ] });
    renderWithProviders(<GroceriesPage />);
    expect((await screen.findByText(i18n.t(strings.groceries.checkoutEstimate))).nextElementSibling).toHaveTextContent("3.35 USD");
  });

  it("previews same-unit stock and remaining need while flagging an incompatible purchase unit", async () => {
    getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [
      { key: "ingredient:rice", label: "rice", need: "800.5 g", missing: "700 g", stock: "100.5 g", packageCount: "unknown", sourceRecipeIds: [], checked: true, haveThis: false },
    ] });
    renderWithProviders(<GroceriesPage />);
    await userEvent.click(await screen.findByRole("button", { name: "Preview purchase" }));
    await userEvent.type(screen.getByRole("textbox", { name: "Actual quantity rice" }), "400.25");
    expect(screen.getByText(i18n.t(strings.groceries.estimatedStock)).nextElementSibling).toHaveTextContent("500.75 g");
    expect(screen.getByText(i18n.t(strings.groceries.stillToAcquire)).nextElementSibling).toHaveTextContent("299.75 g");
    const unit = screen.getByRole("textbox", { name: "Actual unit rice" });
    await userEvent.clear(unit);
    await userEvent.type(unit, "bag");
    expect(screen.getByText(/entered unit differs/i)).toBeInTheDocument();
    expect(screen.queryByText(i18n.t(strings.groceries.estimatedStock))).not.toBeInTheDocument();
    expect(confirmShoppingPurchases).not.toHaveBeenCalled();
  });

  it("sends only reviewed lines and leaves previous actuals blank in a new trip", async () => {
    getShoppingPreview.mockResolvedValue({ revision: 3n, lines: [
      { key: "ingredient:rice", label: "rice", need: "100 g", stock: "40 g", missing: "60 g", packageCount: "unknown", price: "unknown", sourceRecipeIds: [], checked: true, haveThis: false, actualQuantity: "40", actualUnit: "g", actualPrice: "1.20", purchaseOmitted: false },
      { key: "ingredient:beans", label: "beans", need: "2 can", stock: "unknown", missing: "2 can", packageCount: "unknown", price: "unknown", sourceRecipeIds: [], checked: false, haveThis: false },
    ] });
    renderWithProviders(<GroceriesPage />);
    await userEvent.click(await screen.findByRole("button", { name: "Start a new trip" }));
    await userEvent.click(screen.getByRole("button", { name: "Preview purchase" }));
    const rice = screen.getByRole("textbox", { name: "Actual quantity rice" });
    expect(rice).toHaveValue("");
    expect(screen.getByRole("button", { name: "Confirm and record purchase" })).toBeDisabled();
    await userEvent.type(rice, "60");
    await userEvent.click(screen.getByRole("button", { name: "Confirm and record purchase" }));
    expect(confirmShoppingPurchases).toHaveBeenCalledWith(expect.objectContaining({ lines: [
      { lineKey: "ingredient:rice", itemId: "rice", amount: "60", unit: "g", price: "", omitted: false },
    ] }));
    expect(getShoppingPreview).toHaveBeenLastCalledWith(expect.objectContaining({ expectedRevision: -1n }));
  });

  it("previews reviewed actual quantities and omissions before confirming them together", async () => {
    getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [
      { key: "ingredient:rice", label: "rice", need: "100 g", stock: "unknown", missing: "unknown", packageCount: "unknown", price: "unknown", sourceRecipeIds: [], checked: true, haveThis: false, actualQuantity: "", actualUnit: "", actualPrice: "", purchaseOmitted: false },
      { key: "ingredient:beans", label: "beans", need: "2 can", stock: "unknown", missing: "unknown", packageCount: "unknown", price: "unknown", sourceRecipeIds: [], checked: false, haveThis: false, actualQuantity: "", actualUnit: "", actualPrice: "", purchaseOmitted: false },
    ] });
    renderWithProviders(<GroceriesPage />);
    await waitFor(() => expect(screen.getByRole("button", { name: "Preview purchase" })).toBeInTheDocument());
    await userEvent.type(screen.getByRole("textbox", { name: "Actual quantity rice" }), "40");
    await userEvent.clear(screen.getByRole("textbox", { name: "Actual unit rice" }));
    await userEvent.type(screen.getByRole("textbox", { name: "Actual unit rice" }), "g");
    await userEvent.type(screen.getByRole("textbox", { name: "Actual price rice" }), "1.20");
    await userEvent.click(screen.getByRole("checkbox", { name: "Omit beans" }));
    await userEvent.click(screen.getByRole("button", { name: "Preview purchase" }));
    const preview = screen.getByRole("region", { name: "Purchase preview" });
    expect(within(preview).getByRole("textbox", { name: "Actual quantity rice" })).toHaveValue("40");
    expect(within(preview).getByRole("textbox", { name: "Actual unit rice" })).toHaveValue("g");
    expect(preview).toHaveTextContent("Not purchased");
    await userEvent.click(screen.getByRole("button", { name: "Confirm and record purchase" }));
    await waitFor(() => expect(confirmShoppingPurchases).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", lines: [
      expect.objectContaining({ lineKey: "ingredient:rice", itemId: "rice", amount: "40", unit: "g", price: "1.20", omitted: false }),
      expect.objectContaining({ lineKey: "ingredient:beans", itemId: "beans", omitted: true }),
    ] })));
    expect(screen.queryByRole("button", { name: "Record purchase" })).not.toBeInTheDocument();
  });
  it("requires an explicit new trip after reloading a confirmed review", async () => {
    getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [{ key: "ingredient:rice", label: "rice", need: "100 g", stock: "40 g", missing: "60 g", packageCount: "unknown", price: "unknown", sourceRecipeIds: [], checked: false, haveThis: false, actualQuantity: "40", actualUnit: "g", actualPrice: "1.20", purchaseOmitted: false }] });
    renderWithProviders(<GroceriesPage />);
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("This trip is confirmed"));
    expect(screen.queryByRole("button", { name: "Preview purchase" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Start a new trip" }));
    expect(screen.getByRole("button", { name: "Preview purchase" })).toBeInTheDocument();
  });

  it.each([
    { handoff: "first-trip", opensShop: true },
    { handoff: "stale-trip", opensShop: false },
  ])("opens a new Shop trip only after its matching receipt", async ({ handoff, opensShop }) => {
    getShoppingPreview.mockResolvedValue({
      revision: 1n,
      lines: [{ key: "ingredient:tofu", label: "Firm tofu", need: "800 g", stock: "500 g", missing: "300 g",
        packageCount: "unknown", price: "unknown", sourceRecipeIds: [], checked: false, pickupAmount: "300", pickupUnit: "g" }],
      latestPurchaseReview: { reviewId: "first-trip", createdAt: "2026-12-01", lines: [] },
    });
    renderWithProviders(<GroceriesPage />, { routerEntries: [`/groceries?workspace=w1&afterReceipt=${handoff}`] });
    const shop = await screen.findByRole("button", { name: "Shop" });
    expect(shop).toHaveAttribute("aria-pressed", String(opensShop));
    if (opensShop) {
      expect(screen.getByRole("button", { name: "Set picked-up amount for Firm tofu" })).toBeEnabled();
    } else {
      expect(screen.getByRole("button", { name: "Start a new trip" })).toBeVisible();
    }
    expect(getShoppingPreview).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1" }), { fresh: true });
    expect(confirmShoppingPurchases).not.toHaveBeenCalled();
  });

  it("shows added quantities when returning to Shop while keeping the recorded receipt", async () => {
    const tofu = {
      key: "ingredient:tofu", label: "Firm tofu", need: "800 g", stock: "500 g", missing: "300 g",
      packageCount: "unknown", price: "unknown", sourceRecipeIds: [],
      actualQuantity: "400", actualUnit: "g", checked: false, haveThis: false,
    };
    const receipt = { reviewId: "first-trip", createdAt: "2026-11-30", lines: [
      { lineKey: tofu.key, itemId: "tofu", label: tofu.label, amount: "400", unit: "g", price: "", omitted: false },
    ] };
    getShoppingPreview.mockResolvedValueOnce({ revision: 1n, lines: [tofu], latestPurchaseReview: receipt })
      .mockResolvedValue({ revision: 2n, lines: [tofu], latestPurchaseReview: receipt,
        addedQuantities: [{ lineKey: "ingredient:rice", label: "Dry rice", amount: "150", unit: "g" }] });
    renderWithProviders(<GroceriesPage />);
    await screen.findByText(i18n.t(strings.groceries.tripConfirmed));
    fireEvent(window, new Event("focus"));
    const change = await screen.findByRole("region", { name: i18n.t(strings.shoppingPlanChange.heading) });
    expect(change).toHaveTextContent("150 g");
    expect(change).toHaveTextContent("400 g");
    expect(screen.queryByText(i18n.t(strings.groceries.tripConfirmed))).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: i18n.t(strings.groceries.previewPurchase) })).toBeInTheDocument();
    expect(confirmShoppingPurchases).not.toHaveBeenCalled();
  });
  it("retains the exact payload through reload and checks for a receipt before enabling retry", async () => {
    const lines = [
      { key: "ingredient:rice", label: "rice", need: "100 g", stock: "unknown", missing: "unknown", packageCount: "unknown", price: "unknown", sourceRecipeIds: [], checked: false, haveThis: false },
      { key: "ingredient:beans", label: "beans", need: "2 cans", stock: "unknown", missing: "unknown", packageCount: "unknown", price: "unknown", sourceRecipeIds: [], checked: false, haveThis: false },
    ];
    getShoppingPreview.mockResolvedValueOnce({ revision: 1n, lines }).mockRejectedValueOnce(new Error("refresh unavailable"))
      .mockRejectedValueOnce(new Error("receipt unavailable")).mockRejectedValueOnce(new Error("reload unavailable"))
      .mockResolvedValue({ revision: 1n, lines, purchaseLookup: {} });
    const firstView = renderWithProviders(<GroceriesPage />);
    await userEvent.type(await screen.findByRole("textbox", { name: "Actual quantity rice" }), "40");
    await userEvent.type(screen.getByRole("textbox", { name: "Actual price rice" }), "1.20");
    await userEvent.click(screen.getByRole("checkbox", { name: "Omit beans" }));
    await userEvent.click(screen.getByRole("button", { name: "Preview purchase" }));
    await userEvent.click(screen.getByRole("button", { name: "Confirm and record purchase" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(strings.groceries.pendingPreviewError));
    const recovery = screen.getByRole("region", { name: "Retained purchase draft" });
    expect(recovery).toHaveTextContent("40 g");
    expect(recovery).toHaveTextContent("Actual price: 1.20");
    expect(recovery).toHaveTextContent("Not purchased");
    expect(within(recovery).queryByRole("textbox")).not.toBeInTheDocument();
    const firstRequest = structuredClone(purchaseRequestAt(0));
    expect(JSON.parse(localStorage.getItem("nutrition-planner.groceries.pending-purchase:w1") || "null")).toEqual(firstRequest);

    firstView.unmount();
    sessionStorage.clear();
    renderWithProviders(<GroceriesPage />);
    expect(await screen.findByRole("region", { name: "Retained purchase draft" })).toHaveTextContent("40 g");
    expect(await screen.findByRole("alert")).toHaveTextContent("reload unavailable");
    await userEvent.click(screen.getByRole("button", { name: "Keep draft and return" }));
    await userEvent.click(screen.getByRole("button", { name: "Resume purchase confirmation" }));
    expect(screen.queryByRole("button", { name: "Retry exact confirmation" })).not.toBeInTheDocument();
    getShoppingPreview.mockRejectedValueOnce(new Error("offline response"));
    await userEvent.click(screen.getByRole("button", { name: "Check recorded status" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(strings.groceries.pendingPreviewError));
    expect(screen.queryByRole("button", { name: "Retry exact confirmation" })).not.toBeInTheDocument();
    getShoppingPreview.mockResolvedValueOnce({
      revision: 1n,
      lines,
      latestPurchaseReview: { reviewId: firstRequest.reviewId, lines: [{ ...firstRequest.lines[0], amount: "60" }] },
    });
    await userEvent.click(screen.getByRole("button", { name: "Check recorded status" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(strings.groceries.conflictingReceipt));
    expect(screen.queryByRole("button", { name: "Retry exact confirmation" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Check recorded status" }));
    expect(getShoppingPreview).toHaveBeenLastCalledWith(expect.objectContaining({ workspaceId: "w1", purchaseReviewId: firstRequest.reviewId }), { fresh: true });
    expect(confirmShoppingPurchases).toHaveBeenCalledTimes(1);
    await userEvent.click(screen.getByRole("button", { name: "Retry exact confirmation" }));
    await waitFor(() => expect(confirmShoppingPurchases).toHaveBeenCalledTimes(2));
    expect(purchaseRequestAt(1)).toEqual(firstRequest);
    expect(purchaseRequestAt(1).reviewId).toBe(firstRequest.reviewId);
    await waitFor(() => expect(localStorage.getItem("nutrition-planner.groceries.pending-purchase:w1")).toBeNull());
  });

  it("opens the matching receipt after a lost confirmation response without another write", async () => {
    const tofu = { key: "ingredient:tofu", label: "Firm tofu", need: "800 g", stock: "100 g", missing: "700 g", packageCount: "2", price: "unknown", sourceRecipeIds: [], checked: false, haveThis: false };
    getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [tofu] });
    confirmShoppingPurchases.mockRejectedValueOnce(new ConnectError("connection lost", Code.Unavailable));
    renderWithProviders(<GroceriesPage />);
    await userEvent.type(await screen.findByRole("textbox", { name: "Actual quantity Firm tofu" }), "400");
    await userEvent.click(screen.getByRole("button", { name: "Preview purchase" }));
    await userEvent.click(screen.getByRole("button", { name: "Confirm and record purchase" }));
    const request = purchaseRequestAt(0);
    expect(await screen.findByRole("heading", { name: "Check before recording again" })).toHaveFocus();
    getShoppingPreview.mockResolvedValue({
      revision: 1n,
      lines: [{ ...tofu, stock: "500 g", missing: "300 g" }],
      latestPurchaseReview: { reviewId: request.reviewId, createdAt: "2026-10-11T10:00:00Z", recoveryAvailable: true, lines: request.lines },
    });
    await userEvent.click(screen.getByRole("button", { name: "Check recorded status" }));
    const receipt = await screen.findByRole("list", { name: i18n.t(strings.recordedPurchase.title) });
    expect(receipt).toBeVisible();
    expect(receipt.closest("details")?.querySelector("summary")).toHaveFocus();
    expect(receipt).toHaveTextContent("400 g");
    const need = i18n.t(strings.groceries.need, { quantity: "800 g" });
    const stock = i18n.t(strings.groceries.stock, { quantity: "500 g" });
    const quantities = `${need} · ${stock}`;
    expect(screen.getByText(quantities)).toBeInTheDocument();
    expect(confirmShoppingPurchases).toHaveBeenCalledTimes(1);
    expect(localStorage.getItem("nutrition-planner.groceries.pending-purchase:w1")).toBeNull();
  });


  it("reconciles an already recorded purchase receipt on reload without sending confirmation again", async () => {
    const reviewId = "recorded-once";
    const lines = [{ lineKey: "ingredient:rice", itemId: "rice", amount: "40.00", unit: "g", price: "1.20", omitted: false }];
    localStorage.setItem("nutrition-planner.groceries.pending-purchase:w1", JSON.stringify({ workspaceId: "w1", reviewId, lines }));
    getShoppingPreview.mockResolvedValue({
      revision: 1n, lines: [],
      latestPurchaseReview: { reviewId, createdAt: "2026-10-11T10:00:00Z", recoveryAvailable: false, lines: [{ ...lines[0], amount: "40" }] },
    });
    renderWithProviders(<GroceriesPage />);
    expect(await screen.findByRole("heading", { name: i18n.t(strings.layout.nav.groceries) })).toBeInTheDocument();
    await waitFor(() => expect(localStorage.getItem("nutrition-planner.groceries.pending-purchase:w1")).toBeNull());
    expect(screen.queryByRole("region", { name: "Purchase preview" })).not.toBeInTheDocument();
    expect(confirmShoppingPurchases).not.toHaveBeenCalled();
  });

  it("opens an earlier receipt after a later trip and explains its correction without resubmitting", async () => {
    const reviewId = "earlier";
    const line = { lineKey: "ingredient:rice", itemId: "rice", amount: "400", unit: "g", price: "", omitted: false };
    localStorage.setItem("nutrition-planner.groceries.pending-purchase:w1", JSON.stringify({ workspaceId: "w1", reviewId, lines: [line] }));
    getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [],
      latestPurchaseReview: { reviewId: "later", createdAt: "2026-10-12T10:00:00Z", recoveryAvailable: true, lines: [{ ...line, amount: "500" }] },
      purchaseLookup: { receipt: { reviewId, createdAt: "2026-10-11T10:00:00Z", recoveredAt: "2026-10-12T08:00:00Z",
        replacementReviewId: "earlier-corrected", recoveryAvailable: false, lines: [line] } },
    });
    renderWithProviders(<GroceriesPage />);
    const earlier = await screen.findByRole("list", { name: i18n.t(strings.recordedPurchase.earlierTitle) });
    expect(earlier).toBeVisible();
    expect(earlier).toHaveTextContent("400 g");
    expect(screen.getByText(i18n.t(strings.recordedPurchase.earlierCorrected))).toBeVisible();
    expect(getShoppingPreview).toHaveBeenCalledWith(expect.objectContaining({ purchaseReviewId: reviewId }), { fresh: true });
    expect(confirmShoppingPurchases).not.toHaveBeenCalled();
    expect(localStorage.getItem("nutrition-planner.groceries.pending-purchase:w1")).toBeNull();
  });

  it("keeps the pending purchase when a matching snapshot is available but live verification fails", async () => {
    const reviewId = "retained";
    const line = { lineKey: "ingredient:rice", itemId: "rice", amount: "400", unit: "g", price: "", omitted: false };
    localStorage.setItem("nutrition-planner.groceries.pending-purchase:w1", JSON.stringify({ workspaceId: "w1", reviewId, lines: [line] }));
    getShoppingPreview.mockRejectedValueOnce(new Error("Network unavailable")).mockResolvedValue({ revision: 1n, lines: [],
      latestPurchaseReview: { reviewId, createdAt: "2026-10-11T10:00:00Z", recoveryAvailable: true, lines: [line] },
    });
    renderWithProviders(<GroceriesPage />);
    expect(await screen.findByRole("button", { name: i18n.t(strings.groceries.lookupReceipt) })).toBeEnabled();
    expect(screen.queryByRole("button", { name: i18n.t(strings.groceries.retryExact) })).not.toBeInTheDocument();
    expect(localStorage.getItem("nutrition-planner.groceries.pending-purchase:w1")).not.toBeNull();
  });

  it("releases a rejected validation payload so the user can correct it with a new review ID", async () => {
    const lines = [{ key: "ingredient:rice", label: "rice", need: "100 g", stock: "unknown", missing: "unknown", packageCount: "unknown", price: "unknown", sourceRecipeIds: [], checked: false, haveThis: false }];
    getShoppingPreview.mockResolvedValue({ revision: 1n, lines });
    confirmShoppingPurchases.mockRejectedValueOnce(new ConnectError('purchase row "ingredient:rice" requires a positive actual quantity', Code.InvalidArgument));
    renderWithProviders(<GroceriesPage />);
    const quantity = await screen.findByRole("textbox", { name: "Actual quantity rice" });
    await userEvent.type(quantity, "0");
    await userEvent.click(screen.getByRole("button", { name: "Preview purchase" }));
    await userEvent.click(screen.getByRole("button", { name: "Confirm and record purchase" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("requires a positive actual quantity");
    const correctedQuantity = screen.getByRole("textbox", { name: "Actual quantity rice" });
    expect(correctedQuantity).toBeEnabled();
    expect(correctedQuantity).toHaveValue("0");
    expect(localStorage.getItem("nutrition-planner.groceries.pending-purchase:w1")).toBeNull();
    const rejectedReviewId = purchaseRequestAt(0).reviewId;

    await userEvent.clear(correctedQuantity);
    await userEvent.type(correctedQuantity, "20");
    await userEvent.click(screen.getByRole("button", { name: "Confirm and record purchase" }));
    await waitFor(() => expect(confirmShoppingPurchases).toHaveBeenCalledTimes(2));
    expect(purchaseRequestAt(1).reviewId).not.toBe(rejectedReviewId);
    expect(requireArrayItem(purchaseRequestAt(1).lines, 0, "corrected purchase line")).toMatchObject({ amount: "20", unit: "g" });
  });
  it("prepares and portions a declared recipe batch", async () => {
    getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [] });
    listRecipes.mockResolvedValue([{ id: "r1", revision: 2n, name: "Soup", canonicalYield: "4", servingUnit: "serving", ingredients: [{ id: "rice", name: "Rice", amount: "500", unit: "g" }] }]);
    prepareInventoryBatch.mockResolvedValue({ id: "b1", recipeId: "r1", recipeRevision: 2n, yieldAmount: "4", availableAmount: "4", unit: "serving" });
    consumeInventoryBatchPortion.mockResolvedValue({ id: "b1", recipeId: "r1", recipeRevision: 2n, yieldAmount: "4", availableAmount: "3", unit: "serving" });
    renderWithProviders(<GroceriesPage />);
    await waitFor(() => expect(screen.getByRole("combobox", { name: "Batch recipe" })).toBeInTheDocument());
    await userEvent.selectOptions(screen.getByRole("combobox", { name: "Batch recipe" }), "r1");
    await userEvent.click(screen.getByRole("button", { name: "Prepare a batch" }));
    await waitFor(() => expect(screen.getByText(i18n.t(strings.groceries.batchYield, { yield: "4 serving", available: "4 serving" }))).toBeInTheDocument());
    await userEvent.click(screen.getByRole("button", { name: "Consume portion from b1" }));
    expect(consumeInventoryBatchPortion).toHaveBeenCalledWith(expect.objectContaining({ batchId: "b1", amount: "1", recipeId: "r1" }));
  });
  it("restores only measured prepared yield as Kitchen stock", async () => {
    getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [] });
    listRecipes.mockResolvedValue([{ id: "r1", revision: 3n, name: "Lentil soup" }]);
    listInventoryBatches.mockResolvedValue([{ id: "cook-session:cook-1", recipeId: "r1", recipeRevision: 3n, yieldAmount: "3.5", availableAmount: "2.5", unit: "bowls" }]);
    renderWithProviders(<GroceriesPage />);
    await waitFor(() => expect(screen.getByRole("heading", { name: "Prepared Kitchen stock" })).toBeInTheDocument());
    expect(screen.getByText(i18n.t(strings.groceries.batchRevision, { meal: "Lentil soup", revision: "3" }))).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.groceries.batchYield, { yield: "3.5 bowls", available: "2.5 bowls" }))).toBeInTheDocument();
  });
  it("reports selected equipment without filling in an unselected capability", async () => {
    getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [] });
    getProfile.mockResolvedValue({ appliances: ["stove", "rice_cooker"] });
    renderWithProviders(<GroceriesPage />);
    await waitFor(() => expect(screen.getByRole("heading", { name: "Cooking equipment" })).toBeInTheDocument());
    const equipment = within(screen.getByRole("list", { name: i18n.t(strings.groceries.selectedEquipment) }));
    expect(equipment.getAllByRole("listitem").map((item) => item.textContent)).toEqual(["stove", "rice cooker"]);
  });
  it("corrects a measured yield while preserving the saved remaining portion count", async () => {
    getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [] });
    const original = { id: "b1", recipeId: "r1", recipeRevision: 3n, yieldAmount: "3.5", availableAmount: "2.5", unit: "bowls" };
    listInventoryBatches.mockResolvedValue([original]);
    correctInventoryBatchYield.mockResolvedValue({ ...original, yieldAmount: "4", availableAmount: "3" });
    renderWithProviders(<GroceriesPage />);
    const input = await screen.findByRole("textbox", { name: "Correct yield for b1" });
    await userEvent.clear(input); await userEvent.type(input, "4");
    await userEvent.click(screen.getByRole("button", { name: "Save yield correction" }));
    await waitFor(() => expect(correctInventoryBatchYield).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", batchId: "b1", yieldAmount: "4", unit: "bowls" })));
    expect(await screen.findByText(i18n.t(strings.groceries.batchYield, { yield: "4 bowls", available: "3 bowls" }))).toBeInTheDocument();
    expect(screen.getByText(/recorded nutrition intake stays separate/i)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Consume portion from b1" }));
    expect(consumeInventoryBatchPortion).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", batchId: "b1", amount: "1", unit: "bowls" }));
  });
  it("downloads the current checklist as CSV", async () => {
    getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [] });
    const createObjectURL = vi.fn().mockReturnValue("blob:test");
    const revokeObjectURL = vi.fn();
    Object.defineProperty(URL, "createObjectURL", { value: createObjectURL, configurable: true });
    Object.defineProperty(URL, "revokeObjectURL", { value: revokeObjectURL, configurable: true });
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);
    renderWithProviders(<GroceriesPage />);
    await userEvent.click(await screen.findByText(i18n.t(strings.groceries.export)));
    await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.groceries.csvAll) }));
    expect(exportGroceriesCSV).toHaveBeenCalledWith({ workspaceId: "w1", expectedRevision: 1n });
    expect(createObjectURL).toHaveBeenCalled();
    expect(revokeObjectURL).toHaveBeenCalledWith("blob:test");
    click.mockRestore();
  });

  it("downloads the selected dates and current saved revision as a Letter PDF", async () => {
    const copy = strings.groceries;
    getShoppingPreview.mockResolvedValue({ revision: 7n, lines: [] });
    exportGroceriesPDF.mockResolvedValue({ filename: "dated-groceries.pdf", content: new Uint8Array([37, 80, 68, 70]), revision: 7n });
    const createObjectURL = vi.fn().mockReturnValue("blob:pdf");
    const revokeObjectURL = vi.fn();
    Object.defineProperty(URL, "createObjectURL", { value: createObjectURL, configurable: true });
    Object.defineProperty(URL, "revokeObjectURL", { value: revokeObjectURL, configurable: true });
    let download = "";
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) { download = this.download; });
    try {
      renderWithProviders(<GroceriesPage />, { initialEntries: ["/groceries?fromDate=2026-11-30&toDate=2026-12-06"] });
      await userEvent.click(await screen.findByText(i18n.t(copy.export)));
      await userEvent.click(screen.getByRole("button", { name: i18n.t(copy.pdfLetter) }));
      expect(exportGroceriesPDF).toHaveBeenCalledWith({ workspaceId: "w1", expectedRevision: 7n, fromDate: "2026-11-30", toDate: "2026-12-06", pageSize: "LETTER" });
      expect(createObjectURL).toHaveBeenCalledWith(expect.objectContaining({ type: "application/pdf", size: 4 }));
      expect(download).toBe("dated-groceries.pdf");
      expect(revokeObjectURL).toHaveBeenCalledWith("blob:pdf");
    } finally {
      click.mockRestore();
    }
  });

  it("keeps partial pickup separate from stock until the reviewed quantity is confirmed", async () => {
    const line = {
      key: "ingredient:tofu", label: "Firm tofu", need: "800 g", stock: "100 g", missing: "700 g",
      pickupAmount: "700", pickupUnit: "g", remainingToPickUp: "700 g",
      packageCount: "unknown", price: "unknown", sourceRecipeIds: [], checked: false, haveThis: false,
    };
    getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [line] });
    setShoppingPickup.mockImplementationOnce((input: { pickupId: string }) => {
      const pickup = { id: input.pickupId, amount: "400", unit: "g", stockCompatible: true };
      getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [{ ...line, pickup, checked: true, remainingToPickUp: "300 g" }] });
      return Promise.resolve(pickup);
    });
    confirmShoppingPurchases.mockImplementationOnce(() => {
      getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [{ ...line, stock: "500 g", missing: "300 g" }] });
      return Promise.resolve();
    });

    renderWithProviders(<GroceriesPage />);
    await userEvent.click(await screen.findByRole("button", { name: "Shop" }));
    await userEvent.click(await screen.findByRole("button", { name: "Set picked-up amount for Firm tofu" }));
    await userEvent.type(screen.getByRole("textbox", { name: "Picked-up amount for Firm tofu" }), "400");
    await userEvent.click(screen.getByRole("button", { name: "Save pickup" }));
    expect(await screen.findAllByText(i18n.t(strings.pickup.remaining, { quantity: "300 g" }))).toHaveLength(2);
    expect(screen.getByText(i18n.t(strings.pickup.queuedAmount, { quantity: "400 g" }))).toBeInTheDocument();
    expect(screen.getByText(/100 g on hand/)).toBeInTheDocument();
    expect(setShoppingChecked).not.toHaveBeenCalled();
    expect(confirmShoppingPurchases).not.toHaveBeenCalled();

    await userEvent.click(screen.getByRole("button", { name: "Review purchases" }));
    const review = screen.getByRole("region", { name: "Purchase preview" });
    expect(within(review).getByText(i18n.t(strings.purchasePreview.onHandAfter)).nextElementSibling).toHaveTextContent("500 g");
    expect(confirmShoppingPurchases).not.toHaveBeenCalled();
    await userEvent.click(within(review).getByRole("button", { name: "Confirm 1 purchase" }));
    expect(confirmShoppingPurchases).toHaveBeenCalledWith(expect.objectContaining({ lines: [{
      lineKey: line.key, itemId: "tofu", amount: "400", unit: "g", price: "", omitted: false,
      pickupId: setShoppingPickup.mock.calls[0]?.[0].pickupId,
    }] }));
  });

  it("[REQ:GROC-002] shows the new shortage beside a retained pickup after the plan grows", async () => {
    localStorage.setItem("nutrition-planner.groceries.mode", "shop");
    getShoppingPreview.mockResolvedValue({ revision: 2n, lines: [{
      key: "ingredient:rice", label: "Rice", need: "300 g", stock: "150 g", missing: "150 g",
      pickupAmount: "150", pickupUnit: "g", remainingToPickUp: "50 g", packageCount: "unknown", price: "unknown",
      sourceRecipeIds: ["rice-bowl"], checked: true, haveThis: false,
      pickupMismatch: true, pickup: { id: "rice-partial-pickup", amount: "100", unit: "g", stockCompatible: true, plannedNeed: "150", plannedUnit: "g" },
    }] });

    renderWithProviders(<GroceriesPage />);

    expect(await screen.findByText(i18n.t(strings.pickup.queuedAmount, { quantity: "100 g" }))).toBeVisible();
    expect(screen.getAllByText(i18n.t(strings.pickup.remaining, { quantity: "50 g" }))).toHaveLength(2);
    expect(screen.getAllByText(i18n.t(strings.pickup.stockShortage, { quantity: "150 g" }))).toHaveLength(2);
    expect(screen.getAllByText(i18n.t(strings.pickup.planChanged))).toHaveLength(2);
  });

  it("returns a legacy draft without a current pickup to Shop instead of enabling another confirmation", async () => {
    getShoppingPreview.mockResolvedValue({ revision: 1n, lines: [{
      key: "ingredient:rice", label: "rice", need: "100 g", stock: "40 g", missing: "60 g",
      pickupAmount: "60", pickupUnit: "g", packageCount: "unknown", price: "unknown",
      sourceRecipeIds: [], checked: false, haveThis: false,
    }] });
    confirmShoppingPurchases.mockRejectedValueOnce(new ConnectError(
      "The picked-up quantity changed or was already confirmed. Reload Groceries to review the current pickup.", Code.Aborted,
    ));
    renderWithProviders(<GroceriesPage />);
    await userEvent.type(await screen.findByRole("textbox", { name: "Actual quantity rice" }), "40");
    await userEvent.click(screen.getByRole("button", { name: "Preview purchase" }));
    await userEvent.click(screen.getByRole("button", { name: "Confirm and record purchase" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(strings.purchasePreview.reviewPriorReceipt));
    expect(screen.queryByRole("button", { name: "Confirm and record purchase" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: i18n.t(strings.purchasePreview.returnToShop) }));
    expect(screen.getByRole("button", { name: i18n.t(strings.groceries.shop) })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: i18n.t(strings.pickup.editLabel, { item: "rice" }) })).toBeInTheDocument();
    expect(confirmShoppingPurchases).toHaveBeenCalledOnce();
    expect(setShoppingPickup).not.toHaveBeenCalled();
  });
});
