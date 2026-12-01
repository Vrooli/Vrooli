import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

const listInventoryBatches = vi.hoisted(() => vi.fn());
const listInventoryEvents = vi.hoisted(() => vi.fn());
const recordInventoryEvent = vi.hoisted(() => vi.fn());
const listRecipes = vi.hoisted(() => vi.fn());
const getProfile = vi.hoisted(() => vi.fn());
const applyProfile = vi.hoisted(() => vi.fn());
const saveKitchenDevices = vi.hoisted(() => vi.fn());
vi.mock("../../api/inventory", () => ({ listInventoryBatches, listInventoryEvents, recordInventoryEvent }));
vi.mock("../../api/recipes", () => ({ listRecipes }));
vi.mock("../../api/profile", () => ({ getProfile, applyProfile, saveKitchenDevices }));
vi.mock("../../api/workspace", () => ({ ensureWorkspace: vi.fn().mockResolvedValue({ id: "w1" }) }));

import { KitchenPage } from "./KitchenPage";
import { kitchenScene } from "./equipmentArtwork";
import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";
import { localDateString } from "../../lib/dates";
import { mealPrioritiesPath } from "../../lib/priorityScope";

describe("KitchenPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    listInventoryBatches.mockResolvedValue([]);
    listInventoryEvents.mockResolvedValue([]);
    recordInventoryEvent.mockImplementation(async (input) => ({ id: input.id, lotId: input.lotId ?? input.id, workspaceId: input.workspaceId, kind: input.kind, itemId: input.itemId, amount: input.amount, amountMode: input.amountMode, expression: input.expression ?? "", storage: input.storage ?? "pantry", bestBeforeDate: input.bestBeforeDate ?? "", useSoon: input.useSoon ?? false, unit: input.unit, createdAt: new Date().toISOString() }));
    listRecipes.mockResolvedValue([]);
    let persistedProfile = { workspaceId: "w1", revision: 1n, preset: "vegan", presetVersion: 1n, activeRules: ["vegan"], excludedGroups: ["meat"], allergies: ["peanut"], appliances: ["stove"], cookware: ["saucepan"], tools: ["chef_knife"], kitchenDevices: [], costWeight: 0.2, effortWeight: 0.4, varietyWeight: 0.4, draftJson: "" };
    getProfile.mockImplementation(async () => persistedProfile);
    applyProfile.mockImplementation(async (input) => {
      persistedProfile = { ...persistedProfile, ...input, revision: persistedProfile.revision + 1n };
      return { profile: persistedProfile, matchingMeals: 0n, needsReviewMeals: 0n, excludedMeals: 0n };
    });
    saveKitchenDevices.mockImplementation(async (_workspaceId, devices) => { persistedProfile = { ...persistedProfile, kitchenDevices: devices, revision: persistedProfile.revision + 1n }; return persistedProfile; });
  });

  it("opens the Preferences tab with the meal scope selected from a planner link", async () => {
    await i18n.changeLanguage("en");
    renderWithProviders(<KitchenPage />, { route: mealPrioritiesPath({ date: localDateString(), slotName: "family dinner" }) });
    expect(await screen.findByRole("radio", { name: i18n.t(strings.kitchenPreferences.mealScope) })).toBeChecked();
    expect(screen.getByRole("tab", { name: "Preferences" })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByText(/Applies to family dinner on .* only/)).toBeVisible();
  });

  it("shows saved equipment and groups recorded inventory evidence by storage", async () => {
    listInventoryEvents.mockResolvedValue([{ id: "p1", kind: "purchase", itemId: "tofu", amount: "400", unit: "g", storage: "fridge", createdAt: "2026-10-05T12:00:00Z" }]);
    renderWithProviders(<KitchenPage />);
    await waitFor(() => expect(screen.getByRole("heading", { name: "Ingredients" })).toBeInTheDocument());
    expect(screen.getByText("400 g")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Fridge" })).toBeInTheDocument();
    expect(screen.getByText(/Last checked: No check recorded/)).toBeInTheDocument();
    expect(screen.queryByText("400 g available")).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Freezer" }));
    expect(screen.getByText(/No ingredient evidence matches/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "All" }));
    expect(screen.getByText("tofu")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Manage shopping and receipts" })).toHaveAttribute("href", "/groceries");
    await userEvent.click(screen.getByRole("tab", { name: "Equipment" }));
    expect(screen.getByRole("button", { name: "Remove Cooktop" })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: "Select Oven" })).toHaveAttribute("aria-pressed", "false");
  });

  it("derives Use soon from a recorded date and shows Last checked from an assertion", async () => {
    const date = new Date();
    date.setDate(date.getDate() + 2);
    const bestBeforeDate = `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`;
    listInventoryEvents.mockResolvedValue([{ id: "a1", kind: "assertion", itemId: "greens", amount: "unknown", amountMode: "unknown", storage: "fridge", bestBeforeDate, useSoon: false, unit: "", createdAt: "2026-10-08T14:00:00Z" }]);
    renderWithProviders(<KitchenPage />);
    expect(await screen.findByRole("link", { name: "Find meals" })).toHaveAttribute("href", expect.stringContaining("ingredients=greens"));
    expect(screen.getByRole("link", { name: "Find meals" })).toHaveAttribute("href", expect.stringContaining("rules=vegan"));
    expect(screen.getByText(/Last checked:/)).toHaveTextContent(/10\/8\/2026/);
    expect(screen.getByText(/Use soon · based on recorded date/)).toBeInTheDocument();
    expect(listInventoryEvents).toHaveBeenCalledTimes(1);
    expect(recordInventoryEvent).not.toHaveBeenCalled();
  });

  it("offers row actions that append stock evidence instead of rewriting history", async () => {
    listInventoryEvents.mockResolvedValue([{ id: "a1", kind: "assertion", itemId: "beans", amount: "2", amountMode: "exact", unit: "cans", storage: "pantry", createdAt: "2026-10-08T14:00:00Z" }]);
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByText("Actions"));
    await userEvent.click(screen.getByRole("button", { name: "Mark out" }));
    await waitFor(() => expect(recordInventoryEvent).toHaveBeenCalledWith(expect.objectContaining({ kind: "assertion", itemId: "beans", amount: "unknown", amountMode: "out", storage: "pantry", lotId: "a1" })));
    expect(screen.getAllByText("beans")).toHaveLength(1);
    expect(screen.getAllByText("Out").length).toBeGreaterThan(1);
  });


  it("reveals stock editing on request and keeps adjustments tied to their saved lot", async () => {
    const lot = { id: "a1", lotId: "beans-lot", kind: "assertion", itemId: "beans", amount: "2", amountMode: "exact", unit: "cans", storage: "fridge", createdAt: "2026-10-08T14:00:00Z" };
    listInventoryEvents.mockResolvedValue([lot]);
    renderWithProviders(<KitchenPage />);
    const user = userEvent.setup();
    const add = await screen.findByRole("button", { name: "Add ingredient" });
    expect(add).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByLabelText("Ingredient")).not.toBeInTheDocument();
    await user.click(add);
    expect(screen.getByLabelText("Ingredient")).toHaveFocus();
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    expect(add).toHaveFocus();

    await user.click(screen.getByText("Actions"));
    const saveStorage = screen.getByRole("button", { name: "Save storage change" });
    expect(saveStorage).toBeDisabled();
    await user.selectOptions(screen.getByLabelText("Move beans to storage"), "freezer");
    expect(saveStorage).toBeEnabled();

    const adjust = screen.getByRole("button", { name: "Adjust amount" });
    await user.click(adjust);
    expect(screen.getByLabelText("Amount mode")).toHaveFocus();
    expect(screen.getByLabelText("Ingredient")).toHaveAttribute("readonly");
    expect(screen.getByLabelText("Ingredient")).toHaveValue("beans");
    await user.clear(screen.getByLabelText("Amount"));
    await user.type(screen.getByLabelText("Amount"), "1");
    await user.click(screen.getByRole("button", { name: "Save amount update" }));
    await waitFor(() => expect(recordInventoryEvent).toHaveBeenCalledWith(expect.objectContaining({ itemId: "beans", lotId: "beans-lot", amount: "1", storage: "fridge" })));
  });

  it("persists disconnected stock locally and requires an online review and explicit confirmation", async () => {
    localStorage.clear();
    const connection = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
    try {
      await i18n.changeLanguage("en");
      const user = userEvent.setup();
      const opened = renderWithProviders(<KitchenPage />);
      await user.click(await screen.findByRole("button", { name: "Add ingredient" }));
      await user.type(await screen.findByLabelText("Ingredient"), "chickpeas");
      await user.type(screen.getByLabelText("Amount"), "2");
      await user.type(screen.getByLabelText("Unit"), "cans");
      await user.click(screen.getByRole("button", { name: "Save stock draft" }));
      expect(await screen.findByText(/Saved on this device. Not yet recorded/)).toBeInTheDocument();
      expect(recordInventoryEvent).not.toHaveBeenCalled();
      opened.unmount();

      renderWithProviders(<KitchenPage />);
      const panel = await screen.findByRole("region", { name: "Stock drafts" });
      expect(within(panel).getByText("chickpeas · 2 cans · pantry")).toBeInTheDocument();
      expect(within(panel).getByRole("button", { name: "Review draft" })).toBeDisabled();
      act(() => { connection.mockReturnValue(true); window.dispatchEvent(new Event("online")); });
      expect(recordInventoryEvent).not.toHaveBeenCalled();
      await user.click(within(panel).getByRole("button", { name: "Review draft" }));
      expect(await within(panel).findByText(/There are no existing entries/)).toBeInTheDocument();
      expect(listInventoryEvents).toHaveBeenLastCalledWith("w1", { fresh: true });
      expect(recordInventoryEvent).not.toHaveBeenCalled();

      const confirm = within(panel).getByRole("button", { name: "Confirm and record" });
      fireEvent.click(confirm);
      fireEvent.click(confirm);
      expect(await within(panel).findByText("Recorded in this workspace.")).toBeInTheDocument();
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
      await i18n.changeLanguage("en");
      const lot = { id: "a1", lotId: "beans-lot", kind: "assertion", itemId: "beans", amount: "2", amountMode: "exact", unit: "cans", storage: "pantry", bestBeforeDate: "", createdAt: "2026-10-08T14:00:00Z" };
      listInventoryEvents.mockResolvedValue([lot]);
      const user = userEvent.setup();
      renderWithProviders(<KitchenPage />);
      await user.click(await screen.findByText("Actions"));
      await user.click(screen.getByRole("button", { name: "Mark out" }));
      const panel = await screen.findByRole("region", { name: "Stock drafts" });
      act(() => { connection.mockReturnValue(true); window.dispatchEvent(new Event("online")); });
      await user.click(within(panel).getByRole("button", { name: "Review draft" }));
      const confirm = await within(panel).findByRole("button", { name: "Confirm and record" });
      listInventoryEvents.mockResolvedValue([lot, { ...lot, id: "a2", amount: "5", createdAt: "2026-10-09T14:00:00Z" }]);
      await user.click(confirm);
      expect(await within(panel).findByRole("alert")).toHaveTextContent("Stock evidence for this ingredient changed");
      expect(within(panel).getByText("beans · Out · pantry")).toBeInTheDocument();
      expect(recordInventoryEvent).not.toHaveBeenCalled();
    } finally {
      connection.mockRestore();
      localStorage.clear();
    }
  });
  it("keeps inventory unknown when no evidence exists", async () => {
    getProfile.mockResolvedValue(undefined);
    renderWithProviders(<KitchenPage />);
    await waitFor(() => expect(screen.getByText(/No ingredient evidence matches/)).toBeInTheDocument());
    expect(screen.getByText("No prepared portions yet")).toBeInTheDocument();
  });

  it("records and displays qualitative evidence without turning it into a quantity", async () => {
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("button", { name: "Add ingredient" }));
    await userEvent.type(await screen.findByLabelText("Ingredient"), "rice");
    await userEvent.selectOptions(screen.getByLabelText("Amount mode"), "qualitative");
    await userEvent.selectOptions(screen.getByLabelText("Storage"), "freezer");
    await userEvent.type(screen.getByLabelText("Original expression"), "Some left");
    await userEvent.type(screen.getByLabelText("Best-before date"), "2099-01-01");
    await userEvent.click(screen.getByLabelText("Use soon (set by you)"));
    await userEvent.click(screen.getByRole("button", { name: "Add ingredient" }));
    await waitFor(() => expect(recordInventoryEvent).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", kind: "assertion", itemId: "rice", amount: "unknown", amountMode: "qualitative", expression: "Some left", storage: "freezer", bestBeforeDate: "2099-01-01", useSoon: true, lotId: expect.stringContaining("lot-"), unit: "" })));
    expect(screen.getByRole("heading", { name: "Freezer" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Find meals" })).toHaveAttribute("href", expect.stringContaining("ingredients=rice"));
    expect(screen.getByRole("link", { name: "Find meals" })).toHaveAttribute("href", expect.stringContaining("rules=vegan"));
    expect(screen.getByText("Use soon · set by you")).toBeVisible();
    expect(screen.queryByText(/Some left g/)).not.toBeInTheDocument();
  });

  it("saves the scene cooktop through the same profile action as the equipment tiles", async () => {
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: "Equipment" }));
    const hotspot = screen.getByRole("button", { name: strings.kitchenScene.action });
    expect(hotspot).toHaveAttribute("aria-pressed", "true");
    await userEvent.click(hotspot);
    await waitFor(() => expect(applyProfile).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", appliances: [] })));
    expect(screen.getByRole("button", { name: "Select Cooktop" })).toHaveAttribute("aria-pressed", "false");
  });

  it("retains equipment controls when the scene fails", async () => {
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: "Equipment" }));
    fireEvent.error(screen.getByRole("img", { name: strings.kitchenScene.alt }));
    expect(screen.getByRole("status")).toHaveTextContent(strings.kitchenScene.unavailable);
    expect(screen.getByRole("button", { name: "Remove Cooktop" })).toBeEnabled();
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
    await userEvent.click(await screen.findByRole("tab", { name: "Equipment" }));
    await userEvent.click(screen.getByRole("button", { name: "Select Oven" }));
    await waitFor(() => expect(applyProfile).toHaveBeenCalledWith({
      workspaceId: "w1", expectedRevision: 1n, preset: "vegan", excludedGroups: ["meat"], allergies: ["peanut"], appliances: ["stove", "oven"], cookware: ["saucepan"], tools: ["chef_knife"], costWeight: 0.2, effortWeight: 0.4, varietyWeight: 0.4,
    }));
    expect(screen.getByRole("button", { name: "Remove Oven" })).toHaveAttribute("aria-pressed", "true");
  });

  it("saves range and pressure-only multicooker device details without changing categories, then reloads them", async () => {
    const view = renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: "Equipment" }));
    await userEvent.type(screen.getByLabelText("Capacity"), "5 burners");
    await userEvent.click(screen.getByLabelText("Cooktop"));
    await userEvent.click(screen.getByLabelText("Oven"));
    await userEvent.click(screen.getByRole("button", { name: "Add device" }));
    await waitFor(() => expect(screen.getByText("Enabled: Cooktop, Oven")).toBeInTheDocument());
    const range = saveKitchenDevices.mock.calls.at(-1)?.[1][0];
    expect(range).toMatchObject({ type: "range", count: 1, capacity: "5 burners", capabilities: ["cooktop", "oven"] });
    expect(range.id).toMatch(/^device-/);
    await userEvent.selectOptions(screen.getByLabelText("Device type"), "multicooker");
    await userEvent.clear(screen.getByLabelText("Capacity"));
    await userEvent.type(screen.getByLabelText("Capacity"), "6 qt");
    await userEvent.click(screen.getByLabelText("Pressure cook"));
    await userEvent.click(screen.getByRole("button", { name: "Add device" }));
    await waitFor(() => expect(screen.getByText("Enabled: Pressure cook")).toBeInTheDocument());
    expect(saveKitchenDevices).toHaveBeenLastCalledWith("w1", expect.arrayContaining([
      expect.objectContaining({ id: range.id, type: "range", capabilities: ["cooktop", "oven"] }),
      expect.objectContaining({ type: "multicooker", count: 1, capacity: "6 qt", capabilities: ["pressure_cook"] }),
    ]));
    expect(screen.getByRole("button", { name: "Remove Cooktop" })).toHaveAttribute("aria-pressed", "true");
    view.unmount();
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: "Equipment" }));
    expect(screen.getByText("Enabled: Cooktop, Oven")).toBeInTheDocument();
    expect(screen.getByText("Enabled: Pressure cook")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("tab", { name: "Cookware" }));
    expect(screen.getByRole("button", { name: "Remove Saucepan" })).toHaveAttribute("aria-pressed", "true");
  });

  it("shows and persists semantic cookware and tool selections", async () => {
    const view = renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: "Equipment" }));
    await userEvent.click(screen.getByRole("tab", { name: "Cookware" }));
    expect(screen.getByRole("button", { name: "Remove Saucepan" })).toHaveAttribute("aria-pressed", "true");
    await userEvent.click(screen.getByRole("button", { name: "Select Frying pan" }));
    await waitFor(() => expect(applyProfile).toHaveBeenLastCalledWith(expect.objectContaining({ cookware: ["saucepan", "frying_pan"], tools: ["chef_knife"] })));
    await waitFor(() => expect(screen.getByRole("button", { name: "Remove Frying pan" })).toBeInTheDocument());
    await userEvent.click(screen.getByRole("tab", { name: "Tools" }));
    expect(screen.getByRole("button", { name: "Remove Chef’s knife" })).toHaveAttribute("aria-pressed", "true");
    await userEvent.click(screen.getByRole("button", { name: "Remove Chef’s knife" }));
    await waitFor(() => expect(applyProfile).toHaveBeenLastCalledWith(expect.objectContaining({ cookware: ["saucepan", "frying_pan"], tools: [] })));
    await userEvent.click(screen.getByRole("tab", { name: "Cookware" }));
    expect(screen.getByRole("button", { name: "Remove Frying pan" })).toHaveAttribute("aria-pressed", "true");
    view.unmount();
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: "Equipment" }));
    await userEvent.click(screen.getByRole("tab", { name: "Cookware" }));
    expect(screen.getByRole("button", { name: "Remove Saucepan" })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: "Remove Frying pan" })).toHaveAttribute("aria-pressed", "true");
    await userEvent.click(screen.getByRole("tab", { name: "Tools" }));
    expect(screen.getByRole("button", { name: "Select Chef’s knife" })).toHaveAttribute("aria-pressed", "false");
  });

  it("rolls an optimistic equipment choice back when profile saving fails", async () => {
    applyProfile.mockRejectedValue(new Error("offline"));
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: "Equipment" }));
    await userEvent.click(screen.getByRole("button", { name: "Select Oven" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("offline");
    expect(screen.getByRole("button", { name: "Select Oven" })).toHaveAttribute("aria-pressed", "false");
  });

  it("rolls a cookware choice back and exposes the save failure", async () => {
    applyProfile.mockRejectedValue(new Error("profile unavailable"));
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: "Equipment" }));
    await userEvent.click(screen.getByRole("tab", { name: "Cookware" }));
    await userEvent.click(screen.getByRole("button", { name: "Select Frying pan" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("profile unavailable");
    expect(screen.getByRole("button", { name: "Select Frying pan" })).toHaveAttribute("aria-pressed", "false");
  });

  it("mounts saved priorities beside household rules with a link to nutrition targets", async () => {
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: "Preferences" }));
    const copy = strings.kitchenPreferences;
    expect(screen.getByRole("heading", { name: copy.heading })).toBeInTheDocument();
    expect(screen.getAllByText("vegan")).toHaveLength(2);
    expect(screen.getByRole("slider", { name: copy.lowCost })).toHaveValue("20");
    expect(screen.getByRole("slider", { name: copy.savingTime })).toHaveValue("40");
    expect(screen.getByRole("link", { name: copy.nutritionTargets })).toHaveAttribute("href", "/nutrition");
  });

  it("keeps keyboard focus and selection aligned across Kitchen and equipment tabs", async () => {
    renderWithProviders(<KitchenPage />);
    const onHand = await screen.findByRole("tab", { name: "On hand" });
    fireEvent.keyDown(onHand, { key: "End" });
    const preferences = screen.getByRole("tab", { name: "Preferences" });
    expect(preferences).toHaveFocus();
    expect(preferences).toHaveAttribute("aria-selected", "true");
    fireEvent.keyDown(preferences, { key: "ArrowLeft" });
    const equipment = screen.getByRole("tab", { name: "Equipment" });
    expect(equipment).toHaveFocus();
    fireEvent.keyDown(equipment, { key: "Home" });
    expect(onHand).toHaveFocus();
    fireEvent.keyDown(onHand, { key: "x" });
    expect(onHand).toHaveFocus();

    await userEvent.click(equipment);
    const appliances = screen.getByRole("tab", { name: "Appliances" });
    fireEvent.keyDown(appliances, { key: "ArrowDown" });
    const cookware = screen.getByRole("tab", { name: "Cookware" });
    expect(cookware).toHaveFocus();
    fireEvent.keyDown(cookware, { key: "End" });
    const tools = screen.getByRole("tab", { name: "Tools" });
    expect(tools).toHaveFocus();
    fireEvent.keyDown(tools, { key: "ArrowUp" });
    expect(cookware).toHaveFocus();
    fireEvent.keyDown(cookware, { key: "Home" });
    expect(appliances).toHaveFocus();
  });

  it("keeps unconfigured equipment and preference values explicit", async () => {
    getProfile.mockResolvedValue(undefined);
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: "Equipment" }));
    expect(screen.getByText(/No saved profile exists yet/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Select Oven" })).toBeDisabled();
    await userEvent.click(screen.getByRole("tab", { name: "Cookware" }));
    expect(screen.getByRole("button", { name: "Select Frying pan" })).toBeDisabled();
    await userEvent.click(screen.getByRole("tab", { name: "Preferences" }));
    expect(screen.getByText(strings.kitchenPreferences.noProfile)).toBeInTheDocument();
  });

  it("labels saved preference fields when the profile records no values", async () => {
    const profile = { workspaceId: "w1", revision: 1n, preset: "", presetVersion: 1n, activeRules: [], excludedGroups: [], allergies: [], appliances: [], costWeight: 0.2, effortWeight: 0.4, varietyWeight: 0.4, draftJson: "" };
    getProfile.mockResolvedValue(profile);
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: "Preferences" }));
    expect(screen.getByText(strings.kitchenPreferences.notConfigured)).toBeInTheDocument();
    expect(screen.getByText(strings.kitchenPreferences.noAllergies)).toBeInTheDocument();
    expect(screen.getByText(strings.kitchenPreferences.noGroups)).toBeInTheDocument();
  });

  it("shows one measured batch and falls back to event facts without inferring amounts", async () => {
    listInventoryBatches.mockResolvedValue([{ id: "b1", recipeId: "missing-recipe", recipeRevision: 3n, yieldAmount: "4", availableAmount: "2", unit: "bowls" }]);
    listInventoryEvents.mockResolvedValue([
      { id: "e1", kind: "prepare", recipeId: "soup", itemId: "", amount: "", unit: "", createdAt: "2026-10-05T12:00:00Z" },
      { id: "e2", kind: "purchase", recipeId: "", itemId: "", amount: "", unit: "", createdAt: "2026-10-04T12:00:00Z" },
    ]);
    renderWithProviders(<KitchenPage />);
    await screen.findByRole("heading", { name: "Prepared batches" });
    expect(screen.getByText("1 batch")).toBeInTheDocument();
    expect(screen.getByText("Saved recipe")).toBeInTheDocument();
    expect(screen.queryByText("soup")).not.toBeInTheDocument();
  });

  it("reports Kitchen loading errors and rolls back a non-Error appliance save failure", async () => {
    listRecipes.mockRejectedValueOnce("offline");
    const first = renderWithProviders(<KitchenPage />);
    expect(await screen.findByRole("alert")).toHaveTextContent("Unable to load Kitchen inventory.");
    expect(screen.queryByRole("tablist", { name: "Kitchen sections" })).not.toBeInTheDocument();

    first.unmount();
    listRecipes.mockResolvedValue([]);
    applyProfile.mockRejectedValue("offline");
    renderWithProviders(<KitchenPage />);
    await userEvent.click(await screen.findByRole("tab", { name: "Equipment" }));
    await userEvent.click(screen.getByRole("button", { name: "Select Oven" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Equipment selection could not be saved.");
    expect(screen.getByRole("button", { name: "Select Oven" })).toHaveAttribute("aria-pressed", "false");
  });
});
