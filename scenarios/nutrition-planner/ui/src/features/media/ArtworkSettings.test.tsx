import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { create } from "@bufbuild/protobuf";
import {
  ArtworkAction, ArtworkAppearance, ArtworkJobSchema, ArtworkKind,
  ArtworkSettingsSchema, ArtworkState, ArtworkTargetSchema, type ArtworkJob,
} from "@vrooli/proto-types/nutrition-planner/v1/artwork/artwork_pb";

import { strings } from "../../consts/strings";
import { renderWithProviders } from "../../test-utils";

const getArtworkSettings = vi.hoisted(() => vi.fn());
const setArtworkPermission = vi.hoisted(() => vi.fn());
const quoteArtwork = vi.hoisted(() => vi.fn());
const updateArtwork = vi.hoisted(() => vi.fn());
const listRecipes = vi.hoisted(() => vi.fn());
const listActiveArtwork = vi.hoisted(() => vi.fn());

vi.mock("../../api/artwork", async (load) => ({
  ...await load<typeof import("../../api/artwork")>(), getArtworkSettings, setArtworkPermission, quoteArtwork, updateArtwork,
  listActiveArtwork,
}));
vi.mock("../../api/recipes", () => ({ listRecipes }));

import { ArtworkSettings } from "./ArtworkSettings";
import { MealMediaFrame } from "./mealMedia";

const job = (state: ArtworkState, fields: Partial<Omit<ArtworkJob, "$typeName" | "$unknown">> = {}) => create(ArtworkJobSchema, {
  id: "job-a", recipeName: "Lemon chickpeas", visualPrompt: "Soft daylight. Lemon chickpeas on a plate.",
  quoteExpiresAt: "2026-12-01T00:00:00Z", modelId: "local-diffusion", state,
  target: { recipeId: "recipe-a", recipeRevision: 2n, kind: ArtworkKind.MEAL, appearance: ArtworkAppearance.LIGHT },
  ...fields,
});

describe("Artwork generation settings", () => {
  beforeEach(() => {
    vi.resetAllMocks();
    getArtworkSettings.mockResolvedValue(create(ArtworkSettingsSchema, {
      capabilityDetail: "A local Image Tools model is ready.", localModelReady: true,
    }));
    setArtworkPermission.mockResolvedValue(create(ArtworkSettingsSchema, {
      capabilityDetail: "A local Image Tools model is ready.", localGenerationEnabled: true, localModelReady: true,
    }));
    listRecipes.mockResolvedValue([{ id: "recipe-a", name: "Lemon chickpeas", revision: 2n }]);
  });

  it("[REQ:GEN-001] opens Off and requires distinct quote, submit, review, and activation actions", async () => {
    const user = userEvent.setup();
    quoteArtwork.mockResolvedValue(job(ArtworkState.QUOTED));
    updateArtwork.mockResolvedValueOnce(job(ArtworkState.RUNNING));
    const published = { contentSha256: "hash-a", width: 320, height: 240, rightsBasis: "Generated locally"};
    updateArtwork.mockResolvedValueOnce(job(ArtworkState.AWAITING_REVIEW, published));
    updateArtwork.mockResolvedValueOnce(job(ArtworkState.APPROVED, published));
    getArtworkSettings.mockResolvedValueOnce(create(ArtworkSettingsSchema, { localModelReady: true }));
    getArtworkSettings.mockResolvedValueOnce(create(ArtworkSettingsSchema, {
      localModelReady: true, localGenerationEnabled: true, jobs: [job(ArtworkState.AVAILABLE, published)],
    }));
    updateArtwork.mockResolvedValueOnce(job(ArtworkState.AVAILABLE, published));

    renderWithProviders(<ArtworkSettings workspaceId="home" />);
    expect(await screen.findByText(strings.artwork.off)).toBeVisible();
    expect(quoteArtwork).not.toHaveBeenCalled();
    expect(updateArtwork).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: strings.artwork.enable }));
    await screen.findByRole("option", { name: "Lemon chickpeas" });
    await user.selectOptions(screen.getByRole("combobox", { name: strings.artwork.meal }), "recipe-a");
    await user.type(screen.getByRole("textbox", { name: new RegExp(strings.artwork.visualDescription) }), "Lemon chickpeas on a plate");
    await user.click(screen.getByRole("button", { name: strings.artwork.getQuote }));
    expect(await screen.findByText(/Soft daylight/)).toBeVisible();
    expect(quoteArtwork).toHaveBeenCalledWith("home", {
      recipeId: "recipe-a", recipeRevision: 2n, kind: ArtworkKind.MEAL, appearance: ArtworkAppearance.LIGHT,
    }, "Lemon chickpeas on a plate", "");
    expect(updateArtwork).not.toHaveBeenCalled();

    await user.click(screen.getByRole("button", { name: strings.artwork.accept }));
    await user.click(await screen.findByRole("button", { name: strings.artwork.checkResult }));
    expect(await screen.findByRole("img", { name: strings.artwork.generatedAlt })).toBeVisible();
    expect(screen.queryByRole("button", { name: strings.artwork.activate })).toBeNull();
    await user.click(screen.getByRole("button", { name: strings.artwork.approve }));
    await user.click(await screen.findByRole("button", { name: strings.artwork.activate }));
    expect(await screen.findByText(strings.artwork.stateAvailable)).toBeVisible();
    expect(updateArtwork.mock.calls).toEqual([
      ["home", "job-a", ArtworkAction.ACCEPT],
      ["home", "job-a", ArtworkAction.CONTINUE],
      ["home", "job-a", ArtworkAction.APPROVE],
      ["home", "job-a", ArtworkAction.ACTIVATE],
    ]);
  });

  it("quotes one explicit Evening variation and leaves a priced quote unaccepted", async () => {
    const user = userEvent.setup();
    getArtworkSettings.mockResolvedValue(create(ArtworkSettingsSchema, { localGenerationEnabled: true, localModelReady: true }));
    quoteArtwork.mockResolvedValue(job(ArtworkState.QUOTED, {
      target: create(ArtworkTargetSchema, {
        recipeId: "recipe-a", recipeRevision: 2n, kind: ArtworkKind.SCENE, appearance: ArtworkAppearance.EVENING,
      }),
      maximumProviderChargeCents: 45,
    }));
    updateArtwork.mockResolvedValue(job(ArtworkState.CANCELED));
    renderWithProviders(<ArtworkSettings workspaceId="home" />);
    await screen.findByRole("option", { name: "Lemon chickpeas" });
    const form = within(screen.getByRole("form", { name: strings.artwork.quoteForm }));
    const getQuote = form.getByRole("button", { name: strings.artwork.getQuote });
    expect(getQuote).toBeDisabled();
    await user.selectOptions(form.getByRole("combobox", { name: strings.artwork.meal }), "recipe-a");
    await user.selectOptions(form.getByRole("combobox", { name: strings.artwork.imageType }), String(ArtworkKind.SCENE));
    await user.selectOptions(form.getByRole("combobox", { name: strings.artwork.appearance }), String(ArtworkAppearance.EVENING));
    await user.type(form.getByRole("textbox"), "Lemon chickpeas by the kitchen window");
    const another = form.getByRole("checkbox", { name: strings.artwork.another });
    await user.click(another);
    await user.click(getQuote);

    expect(await screen.findByRole("button", { name: strings.artwork.accept })).toBeDisabled();
    expect(screen.getByText(/0\.45/)).toBeVisible();
    expect(another).not.toBeChecked();
    expect(quoteArtwork).toHaveBeenCalledWith("home", {
      recipeId: "recipe-a", recipeRevision: 2n, kind: ArtworkKind.SCENE, appearance: ArtworkAppearance.EVENING,
    }, "Lemon chickpeas by the kitchen window", expect.stringMatching(/^[a-f0-9-]{36}$/));
    expect(updateArtwork).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: strings.artwork.cancel }));
    expect(await screen.findByText(strings.artwork.stateCanceled)).toBeVisible();
    expect(updateArtwork.mock.calls).toEqual([["home", "job-a", ArtworkAction.CANCEL]]);
  });

  it("hides dispatch actions when turned Off and offers cancellation of an uncertain submission", async () => {
    const user = userEvent.setup();
    const jobs = [job(ArtworkState.SUBMITTING, { detail: "The submission receipt is unavailable." })];
    getArtworkSettings.mockResolvedValue(create(ArtworkSettingsSchema, { localGenerationEnabled: true, jobs }));
    setArtworkPermission.mockResolvedValue(create(ArtworkSettingsSchema, { jobs }));
    updateArtwork.mockResolvedValue(job(ArtworkState.CANCEL_PENDING, {
      detail: "Submission status is unknown. Any result from this attempt will stay out of Nooch.",
    }));
    renderWithProviders(<ArtworkSettings workspaceId="home" />);
    expect(await screen.findByRole("button", { name: strings.artwork.resume })).toBeEnabled();
    expect(screen.queryByRole("form", { name: strings.artwork.quoteForm })).not.toBeInTheDocument();
    expect(listRecipes).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: strings.artwork.disable }));
    expect(await screen.findByText(strings.artwork.off)).toBeVisible();
    expect(setArtworkPermission.mock.calls).toEqual([["home", false]]);
    expect(screen.queryByRole("button", { name: strings.artwork.resume })).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: strings.artwork.cancel }));
    expect(await screen.findByText(strings.artwork.stateCancelPending)).toBeVisible();
    expect(screen.getByText(/Any result from this attempt will stay out of Nooch/)).toBeVisible();
    expect(screen.queryByRole("button", { name: strings.artwork.checkCancellation })).not.toBeInTheDocument();
    expect(updateArtwork.mock.calls).toEqual([["home", "job-a", ArtworkAction.CANCEL]]);
  });

  it("retries an interrupted submission using its original job and can reject the resulting image", async () => {
    const user = userEvent.setup();
    const receiptDetail = "The submission receipt is unavailable.";
    const rightsBasis = "Generated locally";
    getArtworkSettings.mockResolvedValue(create(ArtworkSettingsSchema, {
      localGenerationEnabled: true, jobs: [job(ArtworkState.QUOTED)],
    }));
    updateArtwork
      .mockResolvedValueOnce(job(ArtworkState.SUBMITTING, { detail: receiptDetail }))
      .mockRejectedValueOnce(new Error("Connection lost"))
      .mockResolvedValueOnce(job(ArtworkState.RUNNING))
      .mockResolvedValueOnce(job(ArtworkState.AWAITING_REVIEW, {
        contentSha256: "hash-a", width: 320, height: 240, rightsBasis,
      }))
      .mockResolvedValueOnce(job(ArtworkState.REJECTED));

    renderWithProviders(<ArtworkSettings workspaceId="home" />);
    await user.click(await screen.findByRole("button", { name: strings.artwork.accept }));
    expect(await screen.findByText(receiptDetail)).toBeVisible();
    await user.click(screen.getByRole("button", { name: strings.artwork.resume }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Connection lost");
    await user.click(screen.getByRole("button", { name: strings.artwork.resume }));
    await user.click(await screen.findByRole("button", { name: strings.artwork.checkResult }));
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(await screen.findByRole("img", { name: strings.artwork.generatedAlt })).toHaveAttribute("width", "320");
    expect(screen.getByRole("figure")).toHaveTextContent(`${rightsBasis} · 320 × 240`);

    await user.click(screen.getByRole("button", { name: strings.artwork.reject }));
    expect(await screen.findByText(strings.artwork.stateRejected)).toBeVisible();
    expect(screen.queryByRole("img")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: strings.artwork.activate })).not.toBeInTheDocument();
    expect(quoteArtwork).not.toHaveBeenCalled();
    expect(updateArtwork.mock.calls).toEqual([
      ["home", "job-a", ArtworkAction.ACCEPT],
      ["home", "job-a", ArtworkAction.CONTINUE],
      ["home", "job-a", ArtworkAction.CONTINUE],
      ["home", "job-a", ArtworkAction.CONTINUE],
      ["home", "job-a", ArtworkAction.REJECT],
    ]);
  });

  it("reloads after a lost cancellation response and checks cancellation with a known provider receipt", async () => {
    const user = userEvent.setup();
    getArtworkSettings
      .mockResolvedValueOnce(create(ArtworkSettingsSchema, {
        jobs: [job(ArtworkState.RUNNING, { imageToolsJobId: "provider-job" })],
      }))
      .mockResolvedValueOnce(create(ArtworkSettingsSchema, {
        jobs: [job(ArtworkState.CANCEL_PENDING, { imageToolsJobId: "provider-job" })],
      }));
    updateArtwork.mockRejectedValueOnce(new Error("Connection lost")).mockResolvedValueOnce(job(ArtworkState.CANCELED));
    renderWithProviders(<ArtworkSettings workspaceId="home" />);
    await user.click(await screen.findByRole("button", { name: strings.artwork.cancel }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Connection lost");
    await user.click(screen.getByRole("button", { name: strings.artwork.refresh }));
    await user.click(await screen.findByRole("button", { name: strings.artwork.checkCancellation }));
    expect(await screen.findByText(strings.artwork.stateCanceled)).toBeVisible();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(updateArtwork.mock.calls).toEqual([
      ["home", "job-a", ArtworkAction.CANCEL],
      ["home", "job-a", ArtworkAction.CONTINUE],
    ]);
  });

  it("withdraws an active image from the meal frame while retaining the approved receipt", async () => {
    const user = userEvent.setup();
    const image = { contentSha256: "hash-a", width: 320, height: 240, rightsBasis: "Generated locally" };
    const available = job(ArtworkState.AVAILABLE, image);
    const approved = job(ArtworkState.APPROVED, image);
    getArtworkSettings
      .mockResolvedValueOnce(create(ArtworkSettingsSchema, { jobs: [available] }))
      .mockResolvedValueOnce(create(ArtworkSettingsSchema, { jobs: [approved] }));
    listActiveArtwork.mockResolvedValueOnce([available]).mockResolvedValueOnce([]);
    updateArtwork.mockResolvedValueOnce(approved);

    const fallbackText = "No meal artwork";
    renderWithProviders(<>
      <ArtworkSettings workspaceId="home" />
      <MealMediaFrame
        workspaceId="home" recipeId="recipe-a" recipeRevision={2} appearance="light"
        className="recipe-media" label="Lemon chickpeas" fallbackText={fallbackText} records={[]}
      />
    </>);
    const frame = await screen.findByRole("img", { name: new RegExp(strings.media.servingInspiration) });
    expect(frame.querySelector("img")).toHaveAttribute("src", expect.stringContaining("/artwork/home/job-a"));
    await user.click(screen.getByRole("button", { name: strings.artwork.deactivate }));
    expect(await screen.findByText(fallbackText)).toBeVisible();
    expect(screen.getByRole("button", { name: strings.artwork.activate })).toBeEnabled();
    expect(screen.getByRole("img", { name: strings.artwork.generatedAlt })).toBeVisible();
    expect(updateArtwork.mock.calls).toEqual([["home", "job-a", ArtworkAction.DEACTIVATE]]);
  });

  it("recovers an unavailable settings read on refresh and surfaces recipe lookup failure without quoting", async () => {
    const user = userEvent.setup();
    getArtworkSettings
      .mockRejectedValueOnce(new Error("Artwork settings are temporarily unavailable"))
      .mockResolvedValueOnce(create(ArtworkSettingsSchema, { localGenerationEnabled: true, localModelReady: true }));
    listRecipes.mockRejectedValue(new Error("Recipes are temporarily unavailable"));
    renderWithProviders(<ArtworkSettings workspaceId="home" />);

    expect(await screen.findByText(strings.artwork.loadError)).toBeVisible();
    expect(screen.queryByRole("button", { name: strings.artwork.enable })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: strings.artwork.refresh }));
    expect(await screen.findByText(strings.artwork.recipeError)).toBeVisible();
    expect(screen.queryByText(strings.artwork.loadError)).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: strings.artwork.getQuote })).toBeDisabled();
    expect(quoteArtwork).not.toHaveBeenCalled();
  });
});
