import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { renderWithProviders } from "../../test-utils";
import { i18n, setLocale } from "../../i18n";
import { strings } from "../../consts/strings";
import { refreshLiveData } from "../../api/live";

const getShoppingPreview = vi.hoisted(() => vi.fn());
const getPlan = vi.hoisted(() => vi.fn());
const listRecipes = vi.hoisted(() => vi.fn());
const listInventoryBatches = vi.hoisted(() => vi.fn());
const getProfile = vi.hoisted(() => vi.fn());
const setShoppingChecked = vi.hoisted(() => vi.fn());
const setShoppingPickup = vi.hoisted(() => vi.fn());
const setShoppingHaveThis = vi.hoisted(() => vi.fn());
const confirmShoppingPurchases = vi.hoisted(() => vi.fn());
const addManualShoppingItem = vi.hoisted(() => vi.fn());
const setShoppingAisles = vi.hoisted(() => vi.fn());
const setManualShoppingItemRemoved = vi.hoisted(() => vi.fn());
const getCoverage = vi.hoisted(() => vi.fn());
vi.mock("../../api/planning", () => ({
  addManualShoppingItem, setShoppingAisles, setManualShoppingItemRemoved, getShoppingPreview, getPlan,
  setShoppingChecked, setShoppingPickup, setShoppingHaveThis, confirmShoppingPurchases,
  exportGroceriesPDF: vi.fn(),
}));
vi.mock("../../api/nutrition", () => ({ getCoverage }));
vi.mock("../../api/inventory", () => ({
  listInventoryEvents: vi.fn().mockResolvedValue([]), listInventoryBatches, correctInventoryBatchYield: vi.fn(),
  prepareInventoryBatch: vi.fn(), consumeInventoryBatchPortion: vi.fn(), undoInventoryBatchPortion: vi.fn(),
}));
vi.mock("../../api/recipes", () => ({ listRecipes }));
vi.mock("../../api/profile", () => ({ getProfile }));
vi.mock("../../api/portability", () => ({ exportGroceriesCSV: vi.fn() }));
vi.mock("../../api/workspace", () => ({ ensureWorkspace: vi.fn().mockResolvedValue({ id: "w1" }) }));
import { GroceriesPage } from "./GroceriesPage";

const rice = { key: "ingredient:rice", label: "rice", need: "100 g", stock: "unknown", missing: "100 g", packageCount: "unknown", price: "unknown", sourceRecipeIds: [], checked: false, haveThis: false };

beforeEach(async () => {
  await setLocale("en");
  vi.clearAllMocks();
  getPlan.mockResolvedValue({ hasPlan: false });
  getCoverage.mockResolvedValue([]);
  listRecipes.mockResolvedValue([]);
  listInventoryBatches.mockResolvedValue([]);
  getProfile.mockResolvedValue(undefined);
  setShoppingChecked.mockResolvedValue(true);
  setShoppingHaveThis.mockResolvedValue(true);
});

afterEach(() => cleanup());

describe("GroceriesPage live refresh", () => {
  it("updates the list while preserving typed purchase edits and requires a fresh review", async () => {
    getShoppingPreview.mockResolvedValueOnce({ revision: 1n, lines: [rice] })
      .mockResolvedValueOnce({ revision: 2n, lines: [
        { ...rice, need: "200 g", missing: "200 g" },
        { ...rice, key: "ingredient:beans", label: "beans", need: "2 cans", missing: "2 cans" },
      ] });
    const user = userEvent.setup();
    renderWithProviders(<GroceriesPage />);
    const input = await screen.findByRole("textbox", { name: "Actual quantity rice" });
    await user.type(input, "40");
    expect(input).toHaveValue("40");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.groceries.previewPurchase) }));

    const controller = new AbortController();
    await act(async () => { await refreshLiveData(controller.signal); });

    await waitFor(() => expect(screen.getByRole("option", { name: "beans" })).toBeInTheDocument());
    expect(screen.getByRole("textbox", { name: "Actual quantity rice" })).toHaveValue("40");
    expect(screen.getByText(i18n.t(strings.groceries.purchaseListUpdated))).toBeInTheDocument();
    expect(screen.getByRole("button", { name: i18n.t(strings.groceries.reviewLivePurchaseList) })).toBeInTheDocument();
    expect(getShoppingPreview).toHaveBeenLastCalledWith(
      expect.objectContaining({ workspaceId: "w1", expectedRevision: -1n }),
      expect.objectContaining({ fresh: true, signal: controller.signal }),
    );
  });
});
