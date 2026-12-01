import { beforeEach, describe, expect, it, vi } from "vitest";
import { create } from "@bufbuild/protobuf";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ProfileSchema } from "@vrooli/proto-types/nutrition-planner/v1/profile/profile_pb";
import { strings } from "../../consts/strings";
import { renderWithProviders } from "../../test-utils";

const getProfile = vi.hoisted(() => vi.fn());
const saveProfileDraft = vi.hoisted(() => vi.fn());
const applyProfile = vi.hoisted(() => vi.fn());
vi.mock("../../api/profile", () => ({ getProfile, saveProfileDraft, applyProfile }));
vi.mock("../../api/workspace", () => ({ ensureWorkspace: vi.fn().mockResolvedValue({ id: "w1" }) }));

import { OnboardingPage } from "./OnboardingPage";

describe("OnboardingPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    let revision = 0n;
    getProfile.mockResolvedValue(undefined);
    saveProfileDraft.mockImplementation(() => Promise.resolve(create(ProfileSchema, { revision: ++revision })));
    applyProfile.mockImplementation(() => Promise.resolve({ profile: create(ProfileSchema, { revision: ++revision }), matchingMeals: 2n, needsReviewMeals: 1n, excludedMeals: 3n }));
  });

  it("preserves a draft while moving through steps", async () => {
    const user = userEvent.setup();
    renderWithProviders(<OnboardingPage />);
    await waitFor(() => expect(screen.getByRole("heading", { name: strings.setupWizard.title })).toBeInTheDocument());
    await user.click(screen.getByLabelText("vegan"));
    await user.click(screen.getByRole("button", { name: strings.setupWizard.next }));
    await waitFor(() => expect(screen.getByText(`2. ${strings.setupWizard.allergies}`)).toBeInTheDocument());
    expect(saveProfileDraft).toHaveBeenCalledWith("w1", expect.stringContaining("vegan"));
    await user.click(screen.getByRole("button", { name: strings.setupWizard.back }));
    expect(screen.getByLabelText("vegan")).toBeChecked();
  });

  it("offers selectable meal slots and persists them with the onboarding draft", async () => {
    const user = userEvent.setup();
    renderWithProviders(<OnboardingPage />);
    await waitFor(() => expect(screen.getByRole("heading", { name: strings.setupWizard.title })).toBeInTheDocument());
    for (let index = 0; index < 3; index += 1) await user.click(screen.getByRole("button", { name: strings.setupWizard.next }));
    expect(screen.getByLabelText("breakfast")).not.toBeChecked();
    await user.click(screen.getByLabelText("breakfast"));
    await user.click(screen.getByLabelText("lunch"));
    await user.click(screen.getByRole("button", { name: strings.setupWizard.apply }));
    await waitFor(() => expect(applyProfile).toHaveBeenCalled());
    const savedDraft = JSON.parse(saveProfileDraft.mock.calls.at(-1)?.[1] as string) as { mealSlots: string[] };
    expect(savedDraft.mealSlots).toEqual(["breakfast", "lunch"]);
  });

  it("reads selected meal slots back from the persisted onboarding draft", async () => {
    getProfile.mockResolvedValue(create(ProfileSchema, { draftJson: JSON.stringify({ step: 3, mealSlots: ["breakfast", "dinner"] }) }));
    renderWithProviders(<OnboardingPage />);
    expect(await screen.findByLabelText("breakfast")).toBeChecked();
    expect(screen.getByLabelText("lunch")).not.toBeChecked();
    expect(screen.getByLabelText("dinner")).toBeChecked();
  });

  it("allows zero appliances and applies the final profile", async () => {
    const user = userEvent.setup();
    renderWithProviders(<OnboardingPage />);
    await waitFor(() => expect(screen.getByRole("heading", { name: strings.setupWizard.title })).toBeInTheDocument());
    for (let index = 0; index < 3; index += 1) await user.click(screen.getByRole("button", { name: strings.setupWizard.next }));
    await user.click(screen.getByRole("button", { name: strings.setupWizard.apply }));
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(`${strings.setupReady.fits}:2`));
    expect(applyProfile).toHaveBeenCalledWith(expect.objectContaining({ workspaceId: "w1", appliances: [] }));
  });

  it("explains when no cataloged meal matches without relaxing restrictions", async () => {
    const user = userEvent.setup();
    applyProfile.mockResolvedValue({ profile: {}, matchingMeals: 0n, needsReviewMeals: 1n, excludedMeals: 4n });
    renderWithProviders(<OnboardingPage />);
    await waitFor(() => expect(screen.getByRole("heading", { name: strings.setupWizard.title })).toBeInTheDocument());
    for (let index = 0; index < 3; index += 1) await user.click(screen.getByRole("button", { name: strings.setupWizard.next }));
    await user.click(screen.getByRole("button", { name: strings.setupWizard.apply }));
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(strings.setupReady.noMatches));
    expect(screen.getByRole("heading", { name: strings.setupReady.title })).toHaveFocus();
    expect(screen.getByRole("link", { name: strings.setupReady.addMeal })).toHaveAttribute("href", "/meals?workspace=w1#meal-name");
    expect(screen.getByRole("link", { name: strings.setupReady.explore })).toHaveAttribute("href", "/meals/explore?workspace=w1");
    expect(screen.getByRole("link", { name: strings.setupReady.today })).toHaveAttribute("href", "/?workspace=w1");
    expect(applyProfile).toHaveBeenCalledWith(expect.objectContaining({ completeSetup: true }));
  });

  it("opens a completed configuration with a safe exit and an explicit edit action", async () => {
    getProfile.mockResolvedValue(create(ProfileSchema, {
      preset: "vegan", draftJson: JSON.stringify({ step: 3, setupCompleted: true, mealSlots: ["breakfast"] }),
    }));
    renderWithProviders(<OnboardingPage />);
    expect(await screen.findByRole("heading", { name: strings.setupReady.title })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: strings.setupReady.today })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: strings.setupWizard.apply })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: strings.setupReady.edit }));
    expect(screen.getByLabelText("vegan")).toBeChecked();
    expect(applyProfile).not.toHaveBeenCalled();
  });

  it("uses the active food rules and ranking weights when reopening completed setup", async () => {
    const user = userEvent.setup();
    const current = create(ProfileSchema, {
      revision: 8n, preset: "vegan", allergies: ["peanut", "soy"], excludedGroups: ["meat"],
      appliances: ["stove"], cookware: ["saucepan"], tools: ["chef_knife"], effortWeight: .9, costWeight: .3, varietyWeight: .4,
      draftJson: JSON.stringify({ step: 3, allergies: "peanut", effort: .2, mealSlots: ["breakfast"] }),
    });
    getProfile.mockResolvedValue(current);
    saveProfileDraft.mockResolvedValue(create(ProfileSchema, { ...current, revision: 9n }));
    renderWithProviders(<OnboardingPage />);
    await user.click(await screen.findByRole("button", { name: strings.setupWizard.apply }));
    expect(applyProfile).toHaveBeenCalledWith(expect.objectContaining({
      expectedRevision: 9n, preset: "vegan", allergies: ["peanut", "soy"], excludedGroups: ["meat"],
      effortWeight: .9, appliances: ["stove"], cookware: ["saucepan"], tools: ["chef_knife"],
    }));
  });

  it("requires a reload before applying after a concurrent household rule edit", async () => {
    const user = userEvent.setup();
    getProfile.mockResolvedValue(create(ProfileSchema, { revision: 8n, draftJson: JSON.stringify({ step: 3 }) }));
    saveProfileDraft.mockResolvedValue(create(ProfileSchema, { revision: 10n, allergies: ["soy"] }));
    renderWithProviders(<OnboardingPage />);
    await user.click(await screen.findByRole("button", { name: strings.setupWizard.apply }));
    expect(await screen.findByRole("alert")).toHaveTextContent(strings.kitchenPreferences.profileChanged);
    expect(screen.getByRole("button", { name: strings.setupWizard.apply })).toBeDisabled();
    expect(applyProfile).not.toHaveBeenCalled();
  });
});
