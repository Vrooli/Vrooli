import { create } from "@bufbuild/protobuf";
import { CatalogRevisionSchema } from "@vrooli/proto-types/nutrition-planner/v1/catalog/catalog_pb";
import { act, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import { FoodSourceCapture } from "./FoodSourceCapture";

const capture = vi.hoisted(() => ({ searchFoods: vi.fn(), reviewFood: vi.fn(), saveFood: vi.fn() }));
vi.mock("../../api/capture", () => capture);

const copy = strings.capture;
const candidate = create(CatalogRevisionSchema, {
  id: "fixture-food", name: "Cooked lentils", revision: 1n, servingQuantity: "100", servingUnit: "g",
  sourceRef: "https://fdc.nal.usda.gov/food-details/2/nutrients",
});
const review = { reviewId: "fixture-review", candidate, warnings: [] };

async function search() {
  const user = userEvent.setup();
  const onSave = vi.fn();
  renderWithProviders(<>
    <FoodSourceCapture workspaceId="fixture" available onSave={onSave} />
    <button type="button">Other action</button>
  </>);
  await user.click(screen.getByText(i18n.t(copy.fdcTitle)));
  await user.type(screen.getByRole("searchbox", { name: i18n.t(copy.foodName) }), "lentils{Enter}");
  const result = await screen.findByRole("button", { name: i18n.t(copy.reviewFdcMatch, { name: candidate.name, id: "2" }) });
  return { user, result, onSave };
}

describe("Food source review focus", () => {
  beforeEach(async () => {
    await i18n.changeLanguage("en");
    vi.resetAllMocks();
    capture.searchFoods.mockResolvedValue({ matches: [
      { sourceId: "1", name: "Raw lentils" },
      { sourceId: "2", name: candidate.name },
    ] });
  });

  it("moves through evidence, restores the selected result, and focuses the save confirmation", async () => {
    capture.reviewFood.mockResolvedValue(review);
    capture.saveFood.mockRejectedValueOnce(new Error("Save interrupted")).mockResolvedValueOnce({ revision: candidate });
    const { user, result, onSave } = await search();
    result.focus();
    await user.keyboard("{Enter}");
    expect(await screen.findByRole("heading", { name: candidate.name })).toHaveFocus();
    await user.tab();
    expect(screen.getByRole("link", { name: i18n.t(copy.fdcEvidence) })).toHaveFocus();

    await user.click(screen.getByRole("button", { name: i18n.t(copy.saveFood) }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Save interrupted");
    await user.click(screen.getByRole("button", { name: i18n.t(copy.backToResults) }));
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.getByRole("button", { name: result.getAttribute("aria-label") ?? "" })).toHaveFocus();
    expect(onSave).not.toHaveBeenCalled();

    await user.keyboard("{Enter}");
    await user.click(await screen.findByRole("button", { name: i18n.t(copy.saveFood) }));
    expect(await screen.findByText(i18n.t(copy.foodSaved, { name: candidate.name }))).toHaveFocus();
    expect(onSave).toHaveBeenCalledTimes(1);
    expect(onSave).toHaveBeenCalledWith(candidate);
  });

  it("leaves focus outside capture when a pending review completes", async () => {
    let deliverReview: (value: typeof review) => void = () => undefined;
    capture.reviewFood.mockImplementation(() => new Promise<typeof review>((resolve) => { deliverReview = resolve; }));
    const { user, result } = await search();
    await user.click(result);
    const outside = screen.getByRole("button", { name: "Other action" });
    outside.focus();
    await act(async () => {
      deliverReview(review);
      await Promise.resolve();
    });
    expect(await screen.findByRole("heading", { name: candidate.name })).toBeVisible();
    expect(outside).toHaveFocus();
  });
});
