import { fireEvent, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";
import { renderWithProviders } from "../../test-utils";

const copy = strings.mealPreferences;

const { recordMealPreference, getMealPreferences, updateMealPreferences } = vi.hoisted(() => ({
  recordMealPreference: vi.fn(),
  getMealPreferences: vi.fn(),
  updateMealPreferences: vi.fn(),
}));
vi.mock("../../api/preferences", async (load) => ({ ...await load<typeof import("../../api/preferences")>(), recordMealPreference, getMealPreferences, updateMealPreferences }));

import { MealDeviationFeedback, SwapFeedback } from "./MealFeedback";
import { MealPreferenceSettings } from "./MealPreferenceSettings";

describe("Meal preferences", () => {
  beforeEach(async () => {
    await i18n.changeLanguage("en");
    vi.resetAllMocks();
    recordMealPreference.mockResolvedValue({});
  });

  it("saves a directional breakfast-to-dinner preference", async () => {
    const user = userEvent.setup();
    getMealPreferences.mockResolvedValue({ cooldownDays: 14, meals: [], slotPairs: [] });
    updateMealPreferences.mockResolvedValue({ cooldownDays: 14, meals: [], slotPairs: [
      { suggestedSlot: "breakfast", targetSlot: "dinner", frequency: 1 },
    ] });
    renderWithProviders(<MealPreferenceSettings workspaceId="w1" />);
    const setting = await screen.findByRole("combobox", { name: i18n.t(copy.slotPair, { suggested: i18n.t(strings.meals.breakfast), target: i18n.t(strings.meals.dinner) }) });
    await user.selectOptions(setting, "1");
    expect(updateMealPreferences).toHaveBeenCalledWith("w1", { slotPairs: [
      { suggestedSlot: "breakfast", targetSlot: "dinner", frequency: 1 },
    ] });
  });

  it("saves a swap reason with one tap and reuses the event reference on retry", async () => {
    const user = userEvent.setup();
    const onDismiss = vi.fn();
    recordMealPreference.mockRejectedValueOnce(new Error("Connection lost"));
    renderWithProviders(<SwapFeedback workspaceId="w1" meal={{ recipeId: "r1", recipeName: "Bowl", date: "2026-11-30", slotName: "dinner" }} onDismiss={onDismiss} />);
    expect(recordMealPreference).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: i18n.t(copy.missingIngredients) }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Connection lost");
    await user.click(screen.getByRole("button", { name: i18n.t(copy.missingIngredients) }));
    expect(await screen.findByRole("status")).toHaveTextContent(i18n.t(copy.reasonSaved));
    expect(recordMealPreference).toHaveBeenCalledTimes(2);
    expect(recordMealPreference.mock.calls[0]?.[0]).toEqual(recordMealPreference.mock.calls[1]?.[0]);
    expect(recordMealPreference).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", recipeId: "r1", mealDate: "2026-11-30", slotName: "dinner", source: "swap", signal: "missing_ingredients" }));
    await user.click(screen.getByRole("button", { name: i18n.t(copy.done) }));
    expect(onDismiss).toHaveBeenCalledOnce();
  });

  it("[REQ:FDB-003] [REQ:EXPL-002] shows named breaks and resets learned choices while preserving an excluded meal", async () => {
    const user = userEvent.setup();
    const exclusion = { recipeId: "r2", recipeName: "Pasta", excluded: true, learnedSignal: "", cooldownUntil: "" };
    getMealPreferences.mockResolvedValue({ cooldownDays: 14, meals: [
      { recipeId: "r1", recipeName: "Bowl", excluded: false, learnedSignal: "bored", cooldownUntil: "2026-12-03" },
      { recipeId: "r3", recipeName: "Curry", excluded: false, learnedSignal: "less_often", cooldownUntil: "" },
      exclusion,
    ] });
    updateMealPreferences.mockResolvedValue({ cooldownDays: 14, meals: [exclusion] });
    renderWithProviders(<MealPreferenceSettings workspaceId="w1" />);
    const panel = screen.getByRole("region", { name: i18n.t(copy.settingsTitle) });
    expect(await within(panel).findByText(i18n.t(copy.activeBored))).toBeVisible();
    expect(within(panel).getByText(i18n.t(copy.lessOften))).toBeVisible();
    expect(within(panel).getByText(i18n.t(copy.backOn, { date: "Dec 3, 2026" }))).toBeVisible();
    expect(within(panel).getByText(i18n.t(copy.activeExcluded))).toBeVisible();
    await user.click(within(panel).getByRole("button", { name: i18n.t(copy.reset) }));
    expect(updateMealPreferences).not.toHaveBeenCalled();
    await user.click(within(panel).getByRole("button", { name: i18n.t(copy.confirmReset) }));
    expect(await within(panel).findByRole("status")).toHaveTextContent(i18n.t(copy.resetSaved));
    expect(updateMealPreferences).toHaveBeenCalledWith("w1", { resetLearned: true });
    expect(within(panel).queryByText(/^Bowl$/)).not.toBeInTheDocument();
    expect(within(panel).getByRole("button", { name: i18n.t(copy.allow, { meal: "Pasta" }) })).toBeVisible();
  });

  it("saves the configured break duration", async () => {
    const user = userEvent.setup();
    getMealPreferences.mockResolvedValue({ cooldownDays: 14, meals: [] });
    updateMealPreferences.mockResolvedValue({ cooldownDays: 7, meals: [] });
    renderWithProviders(<MealPreferenceSettings workspaceId="w1" />);
    const days = await screen.findByRole("spinbutton", { name: i18n.t(copy.breakDays) });
    fireEvent.change(days, { target: { value: "7" } });
    await user.click(screen.getByRole("button", { name: i18n.t(copy.saveDays) }));
    expect(await screen.findByRole("status")).toHaveTextContent(i18n.t(copy.daysSaved));
    expect(updateMealPreferences).toHaveBeenCalledWith("w1", { cooldownDays: 7 });
  });

  it("moves focus to meal preferences when opened from a feedback deep link", async () => {
    window.history.replaceState(null, "", "/settings#meal-preferences");
    getMealPreferences.mockResolvedValue({ cooldownDays: 14, meals: [] });
    renderWithProviders(<MealPreferenceSettings workspaceId="w1" />);
    expect(await screen.findByRole("heading", { name: i18n.t(copy.settingsTitle) })).toHaveFocus();
    window.history.replaceState(null, "", "/");
  });

  it("shows effort evidence and lets the user reset it without a rotation choice", async () => {
    const user = userEvent.setup();
    getMealPreferences.mockResolvedValue({ cooldownDays: 14, meals: [
      { recipeId: "r1", recipeName: "Bowl", recentEffortFeedback: { mealDays: 2, expiresOn: "2026-12-27" } },
    ] });
    updateMealPreferences.mockResolvedValue({ cooldownDays: 14, meals: [] });
    renderWithProviders(<MealPreferenceSettings workspaceId="w1" />);
    expect(await screen.findByText(i18n.t(copy.effortReports, { count: 2 }))).toBeVisible();
    expect(screen.getByText(i18n.t(copy.effortEffect, { date: "Dec 27, 2026" }))).toBeVisible();
    await user.click(screen.getByRole("button", { name: i18n.t(copy.reset) }));
    await user.click(screen.getByRole("button", { name: i18n.t(copy.confirmReset) }));
    expect(await screen.findByText(i18n.t(copy.empty))).toBeVisible();
  });

  it("keeps a saved swap dismissible when its optional feedback fails", async () => {
    const user = userEvent.setup();
    const onDismiss = vi.fn();
    recordMealPreference.mockRejectedValueOnce(new Error("Feedback is temporarily unavailable"));
    renderWithProviders(<SwapFeedback workspaceId="w1" meal={{ recipeId: "r1", recipeName: "Bowl", date: "2026-11-30" }} onDismiss={onDismiss} />);
    await user.click(screen.getByRole("button", { name: i18n.t(copy.bored) }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Feedback is temporarily unavailable");
    expect(screen.getByRole("heading", { name: i18n.t(copy.swapSaved) })).toBeVisible();
    expect(screen.getByRole("link", { name: i18n.t(copy.manage) })).toHaveAttribute("href", "/settings#meal-preferences");
    await user.click(screen.getByRole("button", { name: i18n.t(copy.dismiss) }));
    expect(onDismiss).toHaveBeenCalledOnce();
    expect(recordMealPreference.mock.calls).toEqual([
      [expect.objectContaining({ source: "swap", signal: "bored", slotName: "meal" })],
    ]);
  });

  it("opens deviation feedback on request and records a deliberate rotation choice separately", async () => {
    const user = userEvent.setup();
    renderWithProviders(<MealDeviationFeedback workspaceId="w1" meal={{ recipeId: "r1", recipeName: "Bowl", date: "2026-11-30", slotName: "lunch" }} />);
    expect(screen.queryByRole("button", { name: i18n.t(copy.socialMeal) })).not.toBeInTheDocument();
    await user.click(screen.getByText(i18n.t(copy.mealFeedback)));
    await user.click(await screen.findByRole("button", { name: i18n.t(copy.socialMeal) }));
    expect(await screen.findByRole("status")).toHaveTextContent(i18n.t(copy.reasonSaved));
    const context = { workspaceId: "w1", recipeId: "r1", mealDate: "2026-11-30", slotName: "lunch" };
    expect(recordMealPreference).toHaveBeenNthCalledWith(1, expect.objectContaining({ ...context, source: "deviation", signal: "social_meal" }));
    await user.click(screen.getByRole("button", { name: i18n.t(copy.exclude) }));
    expect(screen.getByRole("status")).toHaveTextContent(i18n.t(copy.excludedSaved));
    expect(screen.getByRole("button", { name: i18n.t(copy.exclude) })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: i18n.t(copy.keepInRotation) })).toBeDisabled();
    expect(recordMealPreference).toHaveBeenNthCalledWith(2, expect.objectContaining({ ...context, source: "meal_choice", signal: "exclude" }));
  });

  it("reuses the allow receipt when refreshing preferences fails after a successful write", async () => {
    const user = userEvent.setup();
    const exclusion = { recipeId: "r2", recipeName: "Pasta", excluded: true, learnedSignal: "", cooldownUntil: "" };
    getMealPreferences
      .mockResolvedValueOnce({ cooldownDays: 14, meals: [exclusion] })
      .mockRejectedValueOnce(new Error("Could not refresh preferences"))
      .mockResolvedValueOnce({ cooldownDays: 14, meals: [] });
    renderWithProviders(<MealPreferenceSettings workspaceId="w1" />);
    const allowName = i18n.t(copy.allow, { meal: exclusion.recipeName });

    await user.click(await screen.findByRole("button", { name: allowName }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Could not refresh preferences");
    expect(screen.getByText(exclusion.recipeName)).toBeVisible();
    await user.click(screen.getByRole("button", { name: allowName }));
    expect(await screen.findByRole("status")).toHaveTextContent(i18n.t(copy.allowSaved));
    expect(screen.queryByText(exclusion.recipeName)).not.toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(recordMealPreference).toHaveBeenCalledTimes(2);
    expect(recordMealPreference).toHaveBeenNthCalledWith(1, {
      workspaceId: "w1", recipeId: "r2", source: "meal_choice", signal: "allow", eventKey: expect.stringMatching(/^[a-f0-9]{32}$/),
    });
    expect(recordMealPreference.mock.calls[0]?.[0]).toEqual(recordMealPreference.mock.calls[1]?.[0]);
  });

  it("keeps the learned meals after a failed reset and makes confirmation cancelable", async () => {
    const user = userEvent.setup();
    getMealPreferences.mockResolvedValue({ cooldownDays: 14, meals: [
      { recipeId: "r1", recipeName: "Bowl", excluded: false, learnedSignal: "keep_in_rotation", cooldownUntil: "" },
    ] });
    updateMealPreferences.mockRejectedValueOnce(new Error("Preferences are temporarily unavailable"));
    renderWithProviders(<MealPreferenceSettings workspaceId="w1" />);

    await user.click(await screen.findByRole("button", { name: i18n.t(copy.reset) }));
    await user.click(screen.getByRole("button", { name: i18n.t(copy.confirmReset) }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Preferences are temporarily unavailable");
    expect(screen.getByText(i18n.t(copy.activeRotation))).toBeVisible();
    await user.click(screen.getByRole("button", { name: i18n.t(strings.actions.cancel) }));
    expect(screen.queryByRole("button", { name: i18n.t(copy.confirmReset) })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: i18n.t(copy.reset) })).toBeEnabled();
    expect(updateMealPreferences.mock.calls).toEqual([["w1", { resetLearned: true }]]);
  });
});
