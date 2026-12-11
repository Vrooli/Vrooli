import { Code, ConnectError } from "@connectrpc/connect";
import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useCallback, useState } from "react";
import { beforeEach, expect, it, vi } from "vitest";
import type { MealMoveReview, PlanDraft, PlanOccurrence, PrepSlot, ShoppingLine } from "../../api/planning";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import { MealMoveDialog } from "./MealMoveDialog";

const api = vi.hoisted(() => ({
  previewMealMove: vi.fn(),
  applyPlan: vi.fn(),
}));
vi.mock("../../api/planning", async (original) => ({
  ...await original<typeof import("../../api/planning")>(),
  ...api,
}));

const copy = strings.mealMove;
const moveTrigger = "Move Sesame tofu";

const source: PrepSlot = { date: "2030-04-18", slotName: "dinner" };
const destination: PrepSlot = { date: "2030-04-19", slotName: "dinner" };
const locked: PrepSlot = { date: "2030-04-20", slotName: "dinner" };
const leftover: PrepSlot = { date: "2030-04-21", slotName: "lunch" };
const tofu: PlanOccurrence = {
  ...source, recipeId: "tofu", recipeName: "Sesame tofu", recipeRevision: 2,
  quantity: "2", householdQuantity: "3", locked: false, reason: "Planned",
};
const soup: PlanOccurrence = {
  ...destination, recipeId: "soup", recipeName: "Tomato soup", recipeRevision: 1,
  quantity: "1", locked: false, reason: "Planned",
};
const reserved = { ...tofu, ...leftover, leftoverSourceDate: source.date, leftoverSourceSlot: source.slotName };
const saved: PlanDraft = {
  currentRevision: 6n, inputReferences: [], runId: "fixture", seed: 0, unresolved: [],
  occurrences: [tofu, soup, { ...locked, recipeId: "oats", recipeName: "Oats", recipeRevision: 1, locked: true, reason: "Planned" }, reserved],
};
const groceryLine: ShoppingLine = {
  key: "ingredient:tomato", label: "Tomatoes", need: "2", stock: "1", missing: "1",
  packageCount: "1", price: "unknown", sourceRecipeIds: [soup.recipeId], checked: false,
  haveThis: false, actualQuantity: "", actualUnit: "", actualPrice: "", purchaseOmitted: false,
};
const swapped: MealMoveReview = {
  revision: saved.currentRevision,
  draft: { ...saved, inputReferences: ["review-receipt"], occurrences: [
    { ...soup, ...source }, { ...tofu, ...destination },
    { ...reserved, leftoverSourceDate: destination.date },
  ] },
  changed: [source, destination, leftover],
  shoppingChanges: [],
};
const replaced: MealMoveReview = {
  ...swapped, draft: { ...swapped.draft, occurrences: [
    { ...source, mode: "open", recipeId: "", recipeName: "", locked: false, reason: "" },
    { ...tofu, ...destination },
    { ...reserved, leftoverSourceDate: destination.date },
  ] },
  shoppingChanges: [{ key: groceryLine.key, before: groceryLine }],
};

function setup(initialDestination?: PrepSlot) {
  const onApplied = vi.fn();
  const onRefresh = vi.fn();
  const user = userEvent.setup();
  function MoveFromWeek() {
    const [open, setOpen] = useState(false);
    const close = useCallback(() => setOpen(false), []);
    return <>
      <button type="button" onClick={() => setOpen(true)}>{moveTrigger}</button>
      {open && <MealMoveDialog
        workspaceId="home" saved={saved} source={source} initialDestination={initialDestination}
        dates={[source.date, destination.date, locked.date, leftover.date]} slotNames={["lunch", "dinner"]}
        onClose={close} onApplied={onApplied} onRefresh={onRefresh}
      />}
    </>;
  }
  renderWithProviders(<MoveFromWeek />);
  const trigger = screen.getByRole("button", { name: moveTrigger });
  return { user, trigger, onApplied, onRefresh };
}

beforeEach(async () => {
  await setLocale("en");
  vi.resetAllMocks();
});

it("[REQ:WEEK-004] requires an explicit choice and applies the reviewed swap once", async () => {
  api.previewMealMove.mockResolvedValue(swapped);
  api.applyPlan.mockResolvedValue({ revision: 7n, inputReferences: ["saved-reference"], undoId: "move-undo" });
  const { user, trigger, onApplied } = setup();
  await user.click(trigger);
  const picker = within(screen.getByRole("dialog", { name: i18n.t(copy.title) }));
  await user.selectOptions(picker.getByLabelText(i18n.t(copy.date)), destination.date);
  const swap = picker.getByRole("radio", { name: new RegExp(i18n.t(copy.swap)) });
  const replace = picker.getByRole("radio", { name: new RegExp(i18n.t(copy.replace)) });
  const reviewButton = picker.getByRole("button", { name: i18n.t(copy.review) });
  expect(swap).not.toBeChecked();
  expect(replace).not.toBeChecked();
  expect(reviewButton).toBeDisabled();
  expect(api.previewMealMove).not.toHaveBeenCalled();
  await user.click(swap);
  await user.click(reviewButton);

  const review = within(await screen.findByRole("dialog", { name: i18n.t(copy.review) }));
  expect(api.previewMealMove).toHaveBeenCalledWith({
    workspaceId: "home", expectedRevision: 6n, source, destination, action: "swap",
  }, expect.any(AbortSignal));
  expect(review.getByRole("heading", { name: i18n.t(copy.review) })).toHaveFocus();
  expect(review.getByText(i18n.t(strings.week.portionOther, { amount: "3" }))).toBeVisible();
  expect(review.getByText(soup.recipeName)).toBeVisible();
  expect(review.getByText(i18n.t(copy.leftoverFrom, { slot: `Friday, April 19 · ${i18n.t(strings.week.dinner)}` }))).toBeVisible();
  expect(api.applyPlan).not.toHaveBeenCalled();

  await user.click(review.getByRole("button", { name: i18n.t(copy.apply) }));
  expect(api.applyPlan).toHaveBeenCalledTimes(1);
  expect(api.applyPlan).toHaveBeenCalledWith({ workspaceId: "home", expectedRevision: 6n, draft: swapped.draft });
  expect(onApplied).toHaveBeenCalledWith(
    { ...swapped.draft, inputReferences: ["saved-reference"], currentRevision: 7n }, destination, "move-undo",
  );
});

it("[REQ:WEEK-004] lets keyboard users review a replacement and Escape without writing", async () => {
  api.previewMealMove.mockResolvedValue(replaced);
  const { user, trigger, onApplied } = setup(destination);
  await user.tab();
  expect(trigger).toHaveFocus();
  await user.keyboard("{Enter}");
  const picker = within(screen.getByRole("dialog", { name: i18n.t(copy.title) }));
  expect(picker.getByLabelText(i18n.t(copy.date))).toHaveFocus();
  await user.tab();
  expect(picker.getByLabelText(i18n.t(copy.slot))).toHaveFocus();
  await user.tab();
  expect(picker.getByRole("radio", { name: new RegExp(i18n.t(copy.swap)) })).toHaveFocus();
  await user.keyboard("{ArrowRight}");
  expect(picker.getByRole("radio", { name: new RegExp(i18n.t(copy.replace)) })).toBeChecked();
  await user.tab();
  expect(picker.getByRole("button", { name: i18n.t(copy.review) })).toHaveFocus();
  await user.keyboard("{Enter}");

  const review = within(await screen.findByRole("dialog", { name: i18n.t(copy.review) }));
  expect(review.getByText(i18n.t(copy.removed, { recipe: soup.recipeName }))).toBeVisible();
  await user.click(review.getByText(i18n.t(strings.week.moreSwapImpact)));
  const removedIngredient = `${i18n.t(strings.week.shoppingRemoved)} ${groceryLine.label}`;
  expect(review.getByText(removedIngredient)).toBeVisible();
  await user.keyboard("{Escape}");
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(trigger).toHaveFocus();
  expect(api.applyPlan).not.toHaveBeenCalled();
  expect(onApplied).not.toHaveBeenCalled();
});

it("discards the old choice when editing the destination and blocks locked slots", async () => {
  api.previewMealMove.mockResolvedValue(replaced);
  const { user, trigger } = setup(destination);
  await user.click(trigger);
  const picker = within(screen.getByRole("dialog", { name: i18n.t(copy.title) }));
  await user.click(picker.getByRole("radio", { name: new RegExp(i18n.t(copy.replace)) }));
  await user.click(picker.getByRole("button", { name: i18n.t(copy.review) }));
  const review = within(await screen.findByRole("dialog", { name: i18n.t(copy.review) }));
  await user.click(review.getByRole("button", { name: i18n.t(copy.edit) }));
  await user.selectOptions(picker.getByLabelText(i18n.t(copy.date)), locked.date);
  expect(picker.getByText(i18n.t(copy.locked, { recipe: saved.occurrences.find(({ locked }) => locked)?.recipeName }))).toBeVisible();
  expect(picker.getByRole("button", { name: i18n.t(copy.review) })).toBeDisabled();
  await user.selectOptions(picker.getByLabelText(i18n.t(copy.date)), source.date);
  expect(picker.getByText(i18n.t(copy.sameSlot))).toBeVisible();
  await user.selectOptions(picker.getByLabelText(i18n.t(copy.date)), destination.date);
  expect(picker.getByRole("radio", { name: new RegExp(i18n.t(copy.replace)) })).not.toBeChecked();
  expect(picker.getByRole("button", { name: i18n.t(copy.review) })).toBeDisabled();
  expect(api.previewMealMove).toHaveBeenCalledTimes(1);
  expect(api.applyPlan).not.toHaveBeenCalled();
});

it("blocks a stale apply and offers to reload Week", async () => {
  api.previewMealMove.mockResolvedValue(swapped);
  api.applyPlan.mockRejectedValue(new ConnectError("The saved plan changed", Code.Aborted));
  const { user, trigger, onApplied, onRefresh } = setup(destination);
  await user.click(trigger);
  const picker = within(screen.getByRole("dialog", { name: i18n.t(copy.title) }));
  await user.click(picker.getByRole("radio", { name: new RegExp(i18n.t(copy.swap)) }));
  await user.click(picker.getByRole("button", { name: i18n.t(copy.review) }));
  const review = within(await screen.findByRole("dialog", { name: i18n.t(copy.review) }));
  await user.click(review.getByRole("button", { name: i18n.t(copy.apply) }));
  expect(await review.findByRole("alert")).toHaveTextContent("The saved plan changed");
  expect(review.getByRole("button", { name: i18n.t(copy.apply) })).toBeDisabled();
  expect(onApplied).not.toHaveBeenCalled();
  await user.click(review.getByRole("button", { name: i18n.t(copy.reload) }));
  expect(onRefresh).toHaveBeenCalledTimes(1);
});

it("cancels a pending preview when the dialog closes", async () => {
  const observed = vi.fn();
  api.previewMealMove.mockImplementation((_input: unknown, signal: AbortSignal) =>
    new Promise((_resolve, reject) => {
      signal.addEventListener("abort", () => {
        observed();
        reject(new Error("Preview cancelled"));
      }, { once: true });
    }),
  );
  const { user, trigger, onApplied } = setup(destination);
  await user.click(trigger);
  const picker = within(screen.getByRole("dialog", { name: i18n.t(copy.title) }));
  await user.click(picker.getByRole("radio", { name: new RegExp(i18n.t(copy.swap)) }));
  await user.click(picker.getByRole("button", { name: i18n.t(copy.review) }));
  expect(picker.getByRole("status")).toHaveTextContent(i18n.t(copy.reviewing));

  await user.click(picker.getByRole("button", { name: i18n.t(strings.actions.cancel) }));
  expect(observed).toHaveBeenCalledTimes(1);
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(api.applyPlan).not.toHaveBeenCalled();
  expect(onApplied).not.toHaveBeenCalled();
});

it("requires a fresh Week load if the destination changes before review", async () => {
  api.previewMealMove.mockRejectedValue(new ConnectError("The destination changed", Code.Aborted));
  const { user, trigger, onRefresh } = setup(destination);
  await user.click(trigger);
  const picker = within(screen.getByRole("dialog", { name: i18n.t(copy.title) }));
  await user.click(picker.getByRole("radio", { name: new RegExp(i18n.t(copy.replace)) }));
  await user.click(picker.getByRole("button", { name: i18n.t(copy.review) }));
  expect(await picker.findByRole("alert")).toHaveTextContent("The destination changed");
  expect(picker.getByRole("button", { name: i18n.t(copy.review) })).toBeDisabled();
  expect(picker.queryByRole("button", { name: i18n.t(copy.apply) })).not.toBeInTheDocument();
  await user.click(picker.getByRole("button", { name: i18n.t(copy.reload) }));
  expect(onRefresh).toHaveBeenCalledTimes(1);
  expect(api.applyPlan).not.toHaveBeenCalled();
});
