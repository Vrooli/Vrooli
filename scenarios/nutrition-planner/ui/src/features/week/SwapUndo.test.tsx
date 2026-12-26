import { Code, ConnectError } from "@connectrpc/connect";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";
import type { PlanUndoPreview, ShoppingLine } from "../../api/planning";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import { SwapUndo } from "./SwapUndo";
import { formatLongDate, mealSlotLabel } from "./weekCopy";

const { previewPlanUndo, undoPlanSwap } = vi.hoisted(() => ({
  previewPlanUndo: vi.fn(),
  undoPlanSwap: vi.fn(),
}));

vi.mock("../../api/planning", () => ({ previewPlanUndo, undoPlanSwap }));

const scope = { workspaceId: "kitchen", undoId: "swap-receipt" };
const week = strings.week;
const copy = strings.swapUndo;
const trigger = () => screen.getByRole("button", { name: i18n.t(copy.trigger) });
const dialog = () => screen.getByRole("dialog", { name: i18n.t(copy.title) });
const confirm = () => within(dialog()).getByRole("button", { name: i18n.t(copy.confirm) });
const grocery: ShoppingLine = {
  key: "tofu", label: "Tofu", need: "800 g", stock: "200 g", missing: "600 g", packageCount: "2", price: "$6.00",
  sourceRecipeIds: ["tofu-trays"], checked: false, haveThis: false, actualQuantity: "", actualUnit: "", actualPrice: "", purchaseOmitted: false,
};
const source = { date: "2026-12-07", slotName: "dinner", beforeName: "Chickpea toast", afterName: "Tofu trays" };
const dependent = { date: "2026-12-08", slotName: "lunch", beforeName: "", beforeUnresolved: true, afterName: "Leftover tofu bowls" };
const openAfterUndo = { date: "2026-12-08", slotName: "dinner", beforeName: "Lentil wraps", afterName: "" };
const preview: PlanUndoPreview = {
  changes: [source, dependent, openAfterUndo],
  shoppingChanges: [{ key: grocery.key, after: grocery }],
};

beforeEach(async () => {
  await setLocale("en");
  previewPlanUndo.mockReset().mockResolvedValue({ reviewToken: "review-a", preview });
  undoPlanSwap.mockReset().mockResolvedValue({ revision: 14n });
});

it("checks current scope, meal assignments and grocery effects before applying the reviewed undo", async () => {
  const user = userEvent.setup();
  const onUndone = vi.fn();
  renderWithProviders(<SwapUndo {...scope} onUndone={onUndone} />);

  await user.click(trigger());
  expect(previewPlanUndo).toHaveBeenCalledWith(scope);
  expect(await within(dialog()).findByText(i18n.t(copy.scope, { count: 3, amount: "3" }))).toBeInTheDocument();
  const meals = within(dialog()).getByRole("region", { name: i18n.t(copy.meals) });
  expect(within(meals).getByText(i18n.t(copy.slot, { date: formatLongDate(source.date), slot: mealSlotLabel(source.slotName) }))).toBeVisible();
  expect(within(meals).getByText(source.beforeName)).toBeVisible();
  expect(within(meals).getByText(source.afterName)).toBeVisible();
  expect(within(meals).getByText(i18n.t(copy.unresolved))).toBeVisible();
  expect(within(meals).getByText(i18n.t(week.unassigned))).toBeVisible();
  expect(within(meals).getByText(dependent.afterName)).toBeVisible();
  const groceries = within(dialog()).getByRole("region", { name: i18n.t(copy.groceries) });
  expect(within(groceries).getByText(i18n.t(copy.shoppingItem, { action: i18n.t(week.shoppingAdded), label: grocery.label }))).toBeVisible();
  expect(within(groceries).getByText(/after undo.*600 g.*\$6\.00/i)).toBeVisible();
  expect(undoPlanSwap).not.toHaveBeenCalled();

  await user.click(confirm());
  expect(undoPlanSwap).toHaveBeenCalledOnce();
  expect(undoPlanSwap).toHaveBeenCalledWith({ ...scope, reviewToken: "review-a" });
  expect(onUndone).toHaveBeenCalledOnce();
  await waitFor(() => expect(screen.queryByRole("dialog", { name: i18n.t(copy.title) })).toBeNull());
  const receipt = screen.getByRole("status");
  expect(receipt).toHaveTextContent(i18n.t(copy.done));
  await waitFor(() => expect(receipt).toHaveFocus());
});

it("loads a new review token after a concurrent change and requires a new confirmation", async () => {
  const user = userEvent.setup();
  const onUndone = vi.fn();
  undoPlanSwap.mockRejectedValueOnce(new ConnectError("revision changed", Code.Aborted));
  previewPlanUndo
    .mockResolvedValueOnce({ reviewToken: "review-a", preview })
    .mockResolvedValueOnce({ reviewToken: "review-b", preview: { ...preview, shoppingChanges: [] } });
  renderWithProviders(<SwapUndo {...scope} onUndone={onUndone} />);

  await user.click(trigger());
  await user.click(confirm());
  expect(await within(dialog()).findByRole("alert")).toHaveTextContent(i18n.t(copy.stale));
  expect(within(dialog()).queryByRole("button", { name: i18n.t(copy.confirm) })).toBeNull();
  expect(onUndone).not.toHaveBeenCalled();
  await user.click(within(dialog()).getByRole("button", { name: i18n.t(copy.refreshPreview) }));
  expect(await within(dialog()).findByText(i18n.t(copy.noGroceries))).toBeVisible();
  expect(undoPlanSwap).toHaveBeenCalledOnce();

  await user.click(confirm());
  expect(undoPlanSwap).toHaveBeenLastCalledWith({ ...scope, reviewToken: "review-b" });
  expect(onUndone).toHaveBeenCalledOnce();
});

it("offers review of the saved plan when the receipt conflicts with newer work", async () => {
  const user = userEvent.setup();
  const onReviewLatest = vi.fn();
  previewPlanUndo.mockRejectedValue(new ConnectError("affected meal changed", Code.FailedPrecondition));
  renderWithProviders(<SwapUndo {...scope} onUndone={vi.fn()} onReviewLatest={onReviewLatest} />);

  await user.click(trigger());
  expect(await within(dialog()).findByRole("alert")).toHaveTextContent(i18n.t(copy.conflict));
  expect(within(dialog()).queryByRole("button", { name: i18n.t(copy.confirm) })).toBeNull();
  await user.click(within(dialog()).getByRole("button", { name: i18n.t(copy.reviewLatest) }));
  expect(onReviewLatest).toHaveBeenCalledOnce();
  expect(undoPlanSwap).not.toHaveBeenCalled();
});

it("returns focus to the undo trigger and ignores a preview that arrives after dismissal", async () => {
  const user = userEvent.setup();
  let resolvePreview!: (value: { reviewToken: string; preview: PlanUndoPreview }) => void;
  previewPlanUndo.mockReturnValue(new Promise((resolve) => { resolvePreview = resolve; }));
  renderWithProviders(<SwapUndo {...scope} onUndone={vi.fn()} />);

  await user.click(trigger());
  expect(within(dialog()).getByRole("status")).toHaveTextContent(i18n.t(copy.loading));
  await user.keyboard("{Escape}");
  resolvePreview({ reviewToken: "late", preview });

  await waitFor(() => expect(screen.queryByRole("dialog", { name: i18n.t(copy.title) })).toBeNull());
  expect(trigger()).toHaveFocus();
  expect(undoPlanSwap).not.toHaveBeenCalled();
});

it("keeps the review open and sends one request while undo is in progress", async () => {
  const user = userEvent.setup();
  let resolveUndo!: (value: { revision: bigint }) => void;
  undoPlanSwap.mockReturnValue(new Promise((resolve) => { resolveUndo = resolve; }));
  renderWithProviders(<SwapUndo {...scope} onUndone={vi.fn()} />);

  await user.click(trigger());
  await user.click(confirm());
  const applying = within(dialog()).getByRole("button", { name: i18n.t(strings.actions.applying) });
  expect(applying).toHaveAttribute("aria-disabled", "true");
  await user.keyboard("{Escape}");
  await user.click(applying);
  expect(applying).toBeVisible();
  expect(undoPlanSwap).toHaveBeenCalledOnce();
  resolveUndo({ revision: 14n });
  await waitFor(() => expect(screen.queryByRole("dialog", { name: i18n.t(copy.title) })).toBeNull());
});
