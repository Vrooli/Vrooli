import { Code, ConnectError } from "@connectrpc/connect";
import { create } from "@bufbuild/protobuf";
import { AllocationSchema, ChangeAllocationResponseSchema } from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { changeAllocation } from "../api/calendar";
import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";
import { AllocationEditor } from "./AllocationEditor";

vi.mock("../api/calendar", () => ({ changeAllocation: vi.fn() }));
const copy = strings.schedulePlanning;
const changed = create(ChangeAllocationResponseSchema);
const timed = create(AllocationSchema, {
  id: "placed-1", title: "Pack research materials", localDate: "2026-12-02", startMinutes: 540, durationMinutes: 45, revision: 6n,
});

function open(allocation = timed) {
  const onRefresh = vi.fn();
  const onSaved = vi.fn();
  renderWithProviders(<AllocationEditor allocation={allocation} onClose={vi.fn()} onRefresh={onRefresh} onSaved={onSaved} />);
  return { onRefresh, onSaved };
}

beforeEach(() => { vi.mocked(changeAllocation).mockReset(); });

describe("accepted placement commands", () => {
  it("moves a timed allocation with its displayed revision", async () => {
    const user = userEvent.setup();
    vi.mocked(changeAllocation).mockResolvedValue(changed);
    const { onSaved } = open();
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).queryByRole("option", { name: copy.split })).not.toBeInTheDocument();
    fireEvent.change(within(dialog).getByLabelText(copy.start), { target: { value: "10:20" } });
    await user.click(within(dialog).getByRole("button", { name: copy.moveAction }));
    expect(changeAllocation).toHaveBeenCalledWith(expect.objectContaining({
      allocationId: timed.id,
      expectedRevision: timed.revision,
      change: { case: "move", value: { localDate: timed.localDate, startMinutes: 620 } },
    }));
    expect(onSaved).toHaveBeenCalledWith(copy.moved);
  });

  it("moves dated effort without a fabricated start time", async () => {
    vi.mocked(changeAllocation).mockResolvedValue(changed);
    open(create(AllocationSchema, { ...timed, dated: true, startMinutes: -1 }));
    expect(screen.queryByLabelText(copy.start)).not.toBeInTheDocument();
    fireEvent.change(screen.getByLabelText(copy.date), { target: { value: "2026-12-03" } });
    await userEvent.click(screen.getByRole("button", { name: copy.moveAction }));
    expect(changeAllocation).toHaveBeenCalledWith(expect.objectContaining({
      change: { case: "move", value: { localDate: "2026-12-03", startMinutes: 0 } },
    }));
  });

  it("locks a placement with its displayed revision and retries the same command after a lost response", async () => {
    vi.mocked(changeAllocation).mockRejectedValueOnce(new Error("transport lost")).mockResolvedValueOnce(changed);
    const { onSaved } = open();
    await userEvent.click(screen.getByRole("button", { name: copy.lockAction }));
    expect(await screen.findByRole("alert")).toHaveTextContent(copy.unknown);
    expect(screen.queryByRole("button", { name: copy.moveAction })).not.toBeInTheDocument();
    expect(screen.getByLabelText(copy.start)).toBeDisabled();
    await userEvent.click(screen.getByRole("button", { name: copy.retry }));
    expect(changeAllocation).toHaveBeenCalledTimes(2);
    expect(changeAllocation).toHaveBeenCalledWith(expect.objectContaining({
      allocationId: timed.id,
      expectedRevision: timed.revision,
      change: { case: "setLock", value: { locked: true } },
    }));
    expect(vi.mocked(changeAllocation).mock.calls[1]).toEqual(vi.mocked(changeAllocation).mock.calls[0]);
    expect(onSaved).toHaveBeenCalledWith(copy.lockSaved);
  });

  it("offers unlock as the only edit for a locked dated placement", async () => {
    vi.mocked(changeAllocation).mockResolvedValue(changed);
    const { onSaved } = open(create(AllocationSchema, { ...timed, dated: true, locked: true, revision: 7n }));
    expect(screen.getByText(copy.locked)).toBeVisible();
    expect(screen.queryByLabelText(copy.change)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: copy.moveAction })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: copy.splitAction })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: copy.cancel })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: copy.unlock }));
    expect(changeAllocation).toHaveBeenCalledWith(expect.objectContaining({
      allocationId: timed.id,
      expectedRevision: 7n,
      change: { case: "setLock", value: { locked: false } },
    }));
    expect(onSaved).toHaveBeenCalledWith(copy.unlockSaved);
  });

  it("retries a cancellation receipt unchanged after a lost response", async () => {
    const user = userEvent.setup();
    vi.mocked(changeAllocation).mockRejectedValueOnce(new Error("transport lost")).mockResolvedValueOnce(changed);
    const { onSaved } = open();
    const action = screen.getByRole("dialog").querySelector("select");
    if (!action) throw new Error("Missing allocation action picker");
    await user.selectOptions(action, "cancel");
    expect(screen.queryByLabelText(copy.date)).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: copy.cancel }));
    expect(await screen.findByRole("alert")).toHaveTextContent(copy.unknown);
    expect(action).toBeDisabled();
    await user.click(screen.getByRole("button", { name: copy.retry }));
    expect(changeAllocation).toHaveBeenCalledTimes(2);
    expect(vi.mocked(changeAllocation).mock.calls[1]).toEqual(vi.mocked(changeAllocation).mock.calls[0]);
    expect(changeAllocation).toHaveBeenCalledWith(expect.objectContaining({ change: { case: "cancel", value: {} } }));
    expect(onSaved).toHaveBeenCalledWith(copy.canceled);
  });

  it("offers only refresh after another client changes the allocation", async () => {
    vi.mocked(changeAllocation).mockRejectedValue(new ConnectError("stale", Code.Aborted));
    const { onRefresh, onSaved } = open();
    await userEvent.click(screen.getByRole("button", { name: copy.moveAction }));
    expect(await screen.findByRole("alert")).toHaveTextContent(copy.stale);
    expect(screen.getByLabelText(copy.start)).toBeDisabled();
    await userEvent.click(screen.getByRole("button", { name: copy.refresh }));
    expect(onRefresh).toHaveBeenCalledOnce();
    expect(onSaved).not.toHaveBeenCalled();
    expect(changeAllocation).toHaveBeenCalledOnce();
  });

  it("keeps a rejected placement editable and uses a new key for the revision", async () => {
    vi.mocked(changeAllocation).mockRejectedValueOnce(new ConnectError("Protected time", Code.FailedPrecondition)).mockResolvedValueOnce(changed);
    const { onSaved } = open();
    const move = screen.getByRole("button", { name: copy.moveAction });
    await userEvent.click(move);
    expect(await screen.findByRole("alert")).toHaveTextContent("Protected time");
    expect(screen.getByLabelText(copy.start)).toBeEnabled();
    fireEvent.change(screen.getByLabelText(copy.start), { target: { value: "14:10" } });
    await userEvent.click(move);
    await waitFor(() => expect(onSaved).toHaveBeenCalledWith(copy.moved));
    expect(vi.mocked(changeAllocation).mock.calls[0]?.[0].idempotencyKey).not.toEqual(vi.mocked(changeAllocation).mock.calls[1]?.[0].idempotencyKey);
  });
});
