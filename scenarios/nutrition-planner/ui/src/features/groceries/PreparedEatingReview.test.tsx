import { create } from "@bufbuild/protobuf";
import { PreparedIntakeReceiptSchema } from "@vrooli/proto-types/nutrition-planner/v1/nutrition/nutrition_pb";
import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import { PreparedEatingReview } from "./PreparedEatingReview";

const rpc = vi.hoisted(() => ({ recordPreparedIntake: vi.fn(), undoPreparedIntake: vi.fn() }));
vi.mock("../../api/nutrition", () => rpc);

const copy = strings.preparedEating;
const props = {
  workspaceId: "workspace", date: "2026-11-30", slotName: "dinner", recipeId: "recipe", recipeName: "Sesame tofu",
  recipeRevision: 1, planRevision: 2n, choices: [{ id: "batch", maximum: "2", position: 1 }], receipts: [],
  disabled: false, onRefresh: vi.fn().mockResolvedValue(undefined), onBusy: vi.fn(),
};

function received(id: string, correctionOf = "") {
  return create(PreparedIntakeReceiptSchema, {
    id, correctionOf, quantity: "1", recordedAt: "2026-11-30T18:00:00Z",
  });
}

async function chooseAndConfirm(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole("button", { name: i18n.t(copy.record) }));
  const dialog = screen.getByRole("dialog", { name: i18n.t(copy.record) });
  expect(within(dialog).getByLabelText(i18n.t(copy.amount))).toHaveValue("1");
  await user.click(within(dialog).getByRole("button", { name: i18n.t(copy.confirmRecord) }));
}

beforeEach(async () => {
  await i18n.changeLanguage("en");
  localStorage.clear();
  vi.clearAllMocks();
});
afterEach(() => localStorage.clear());

it("records separate portions and reverses the chosen entry", async () => {
  const user = userEvent.setup();
  rpc.recordPreparedIntake.mockResolvedValue(received("receipt"));
  rpc.undoPreparedIntake.mockResolvedValue(received("undo", "second"));
  const { rerender } = renderWithProviders(<PreparedEatingReview {...props} />);
  await chooseAndConfirm(user);
  expect(await screen.findByText(i18n.t(copy.recorded))).toBeVisible();
  expect(rpc.recordPreparedIntake).toHaveBeenCalledWith(expect.objectContaining({
    date: props.date, slotName: props.slotName, batchId: "batch", quantity: "1",
    recipeRevision: 1n, expectedPlanRevision: 2n,
  }));

  rerender(<PreparedEatingReview {...props} receipts={[received("first")]} choices={[{ id: "batch", maximum: "1", position: 1 }]} />);
  await chooseAndConfirm(user);
  expect(await screen.findByText(i18n.t(copy.recorded))).toBeVisible();
  expect(rpc.recordPreparedIntake).toHaveBeenCalledTimes(2);
  const [first, second] = rpc.recordPreparedIntake.mock.calls;
  expect(first?.[0].operationId).not.toBe(second?.[0].operationId);

  rerender(<PreparedEatingReview {...props} receipts={[received("first"), received("second")]} choices={[]} />);
  await user.click(screen.getByRole("button", { name: i18n.t(copy.undoEntry, { number: 2 }) }));
  const dialog = screen.getByRole("dialog", { name: i18n.t(copy.undoTitle) });
  await user.click(within(dialog).getByRole("button", { name: i18n.t(copy.confirmUndo) }));
  expect(await screen.findByText(i18n.t(copy.restored))).toBeVisible();
  expect(rpc.undoPreparedIntake).toHaveBeenCalledWith(expect.objectContaining({ intakeId: "second" }));

  rerender(<PreparedEatingReview {...props} receipts={[received("first"), received("second"), received("undo", "second")]} />);
  expect(screen.getByText(/restored at/i)).toBeVisible();
  expect(screen.getByRole("button", { name: i18n.t(copy.undoEntry, { number: 1 }) })).toBeVisible();
  expect(screen.queryByRole("button", { name: i18n.t(copy.undoEntry, { number: 2 }) })).toBeNull();
});

it("retries the immutable operation after a lost response and reload", async () => {
  const user = userEvent.setup();
  rpc.recordPreparedIntake.mockRejectedValueOnce(new TypeError("connection closed")).mockResolvedValue(received("after retry"));
  const { unmount } = renderWithProviders(<PreparedEatingReview {...props} />);
  await chooseAndConfirm(user);
  const pending = i18n.t(copy.pending);
  expect(await screen.findByText(pending)).toBeVisible();
  unmount();
  renderWithProviders(<PreparedEatingReview {...props} planRevision={3n} choices={[]} />);
  expect(screen.getByText(pending)).toBeVisible();
  await user.click(screen.getByRole("button", { name: i18n.t(copy.retry) }));
  expect(await screen.findByText(i18n.t(copy.recorded))).toBeVisible();
  expect(rpc.recordPreparedIntake).toHaveBeenCalledTimes(2);
  expect(rpc.recordPreparedIntake.mock.calls[0]).toEqual(rpc.recordPreparedIntake.mock.calls[1]);
});
