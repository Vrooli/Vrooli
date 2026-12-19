import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../../consts/strings";
import { setLocale } from "../../../i18n";
import { mondayAfter } from "../../model/closeDay";
import { addDays } from "../../model/time";
import { emptyReplies, makeRpc, renderWithShell, today, tx, type Rpc } from "../../testing/rig";
import { CloseDay } from "./CloseDay";

type CloseRpc = Rpc & { listActuals: ReturnType<typeof vi.fn>; carryForwardAllocation: ReturnType<typeof vi.fn>; closeDay: ReturnType<typeof vi.fn> };
const rpc: CloseRpc = vi.hoisted(() => Object.create(null) as CloseRpc);
vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => rpc,
}));

const c = strings.observatory.review.close;
const ALLOCATION = 4;
const PLANNED = 2;
/** Fixture titles (data, not copy). */
const REVIEW = "Review the redesign";
const DENTIST = "Book dentist appointment";

function work(id: string, title: string, revision: bigint, minutes: number) {
  return { id, title, remainingMinutes: minutes, originalEstimateMinutes: minutes, revision, triageState: PLANNED, status: 1, originRef: "" };
}
function block(id: string, workItemId: string, title: string, date: string, start: number | null, minutes: number) {
  return {
    id: `allocation:${id}`, kind: ALLOCATION, sourceId: "planner.tasks", title, refId: id, workItemId, revision: 2n,
    startLocalDate: date, endLocalDate: date, startMinute: start ?? 0, endMinute: start === null ? 0 : start + minutes, anyTime: start === null, counts: true,
  };
}
const capacity = (localDate: string, safeSpareMinutes: number) => ({
  localDate, countedBusyMinutes: 0, overByMinutes: 0, dayOff: false,
  wholeDay: { availabilityMinutes: 540, protectedMinutes: 0, plannedOccupancyMinutes: 0, reserveMinutes: 60, safeSpareMinutes },
  workingWindows: [{ startMinute: 540, endMinute: 1080 }], freeIntervals: [],
});

/** The step-2 card holding one item. */
const card = (title: string) => within(screen.getByText(title).closest(".card") as HTMLElement);
/** Text that Rich splits across a `<b>`, matched on the element that holds all of it. */
const whole = (text: string) => (_: string, el: Element | null) => el?.textContent === text && ![...el.children].some((ch) => ch.textContent === text);
const next = () => fireEvent.click(screen.getByRole("button", { name: tx(c.next) }));

beforeEach(async () => {
  await setLocale("en");
  Object.assign(rpc, makeRpc(), { listActuals: vi.fn(), carryForwardAllocation: vi.fn(), closeDay: vi.fn() });
  emptyReplies(rpc);
  const d = today();
  rpc.listDayCapacity.mockImplementation(({ startLocalDate }: { startLocalDate: string }) =>
    Promise.resolve({ days: [capacity(startLocalDate, startLocalDate === d ? 120 : 300)] }));
  rpc.listCalendarFeed.mockResolvedValue({ items: [block("a1", "w1", REVIEW, d, 570, 90), block("a2", "w2", DENTIST, d, null, 5)] });
  rpc.listWorkItems.mockImplementation(({ scope }: { scope: number }) =>
    Promise.resolve({ workItems: scope === 2 ? [] : [work("w1", REVIEW, 7n, 90), work("w2", DENTIST, 5n, 5)] }));
  rpc.listActuals.mockResolvedValue({ actuals: [{ workItemId: "w1", sessionId: "s1", reportedMinutes: 110n }] });
  rpc.carryForwardAllocation.mockResolvedValue({ allocation: { id: "a9" } });
  rpc.dropWork.mockResolvedValue({});
  rpc.closeDay.mockResolvedValue({});
});
afterEach(cleanup);

describe("Close the day", () => {
  it("step 1 shows what focus recorded, and a tick is undone on the server", async () => {
    rpc.completeWork.mockResolvedValue({ undoToken: "u1" });
    const { container } = renderWithShell(<CloseDay />);
    expect(await screen.findByText(tx(c.doneTitle))).toBeTruthy();
    expect(await screen.findByText(tx(c.focusOver, { d: "1 h 50", over: "20 min" }))).toBeTruthy();
    expect(screen.getByText(tx(c.planned, { d: "5 min" }))).toBeTruthy();
    act(() => { fireEvent.click(container.querySelector('[data-row="w1"] .chk') as Element); });
    await waitFor(() => expect(rpc.completeWork).toHaveBeenCalledWith({ id: "w1", expectedRevision: 7n }));
    fireEvent.click(await screen.findByRole("button", { name: tx(strings.observatory.common.undo) }));
    await waitFor(() => expect(rpc.undoWorkCommand).toHaveBeenCalledWith({ undoToken: "u1" }));
  });

  it("walks all three steps, sends each choice, then closes the day with the note", async () => {
    const d = today();
    renderWithShell(<CloseDay />);
    await screen.findByText(tx(c.doneTitle));
    expect(screen.getByText(tx(c.stepOf, { n: 1, total: 3 }))).toBeTruthy();

    next();
    expect(await screen.findByText(tx(c.leftTitle))).toBeTruthy();
    expect(card(REVIEW).getByRole("button", { name: tx(c.dest.tomorrow) }).getAttribute("aria-pressed")).toBe("true");
    fireEvent.click(card(REVIEW).getByRole("button", { name: tx(c.dest.monday) }));
    fireEvent.click(card(REVIEW).getByRole("button", { name: tx(c.reasons.underestimated) }));
    fireEvent.click(card(DENTIST).getByRole("button", { name: tx(c.dest.drop) }));
    // Tomorrow keeps its 5 h: nothing lands there any more.
    expect(await screen.findByText(whole(tx(c.tomorrowFree, { d: "5 h" })))).toBeTruthy();

    // Back keeps the choices.
    fireEvent.click(screen.getByRole("button", { name: tx(c.back) }));
    expect(await screen.findByText(tx(c.doneTitle))).toBeTruthy();
    next();
    expect(card(REVIEW).getByRole("button", { name: tx(c.dest.monday) }).getAttribute("aria-pressed")).toBe("true");

    next();
    expect(await screen.findByText(tx(c.noteTitle))).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: tx(c.prompts.wentWell) }));
    const note = screen.getByRole("textbox", { name: tx(c.noteTitle) });
    fireEvent.change(note, { target: { value: `${(note as HTMLTextAreaElement).value}Shipped the review.` } });
    expect(rpc.carryForwardAllocation).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: tx(c.closeDay) }));

    await waitFor(() => expect(rpc.closeDay).toHaveBeenCalledWith({ localDate: d, reflectionText: `${tx(c.prompts.wentWell)} Shipped the review.` }));
    // No start: the server picks Monday's first open slot.
    expect(rpc.carryForwardAllocation).toHaveBeenCalledWith({ allocationId: "a1", targetLocalDate: mondayAfter(d), reasonCode: "underestimated" });
    expect(rpc.suggestSlots).not.toHaveBeenCalled();
    expect(rpc.dropWork).toHaveBeenCalledWith({ id: "w2", expectedRevision: 5n });
    expect(await screen.findByText(tx(c.closedFree, { d: "5 h" }))).toBeTruthy();
    // The flow starts over for the next day.
    expect(await screen.findByText(tx(c.doneTitle))).toBeTruthy();
    expect(rpc.listDayCapacity).toHaveBeenCalledWith(expect.objectContaining({ startLocalDate: addDays(d, 1) }));
  });

  it("keeps the steps and says why when the server refuses a move", async () => {
    rpc.carryForwardAllocation.mockRejectedValue(new Error("2026-12-21 has no open 90-minute slot"));
    renderWithShell(<CloseDay />);
    await screen.findByText(tx(c.doneTitle));
    next();
    await screen.findByText(tx(c.leftTitle));
    next();
    fireEvent.click(screen.getByRole("button", { name: tx(c.closeDay) }));
    expect(await screen.findByText((text) => text.startsWith(tx(c.failed, { message: "" }).trim()))).toBeTruthy();
    expect(rpc.closeDay).not.toHaveBeenCalled();
    expect(screen.getByText(tx(c.noteTitle))).toBeTruthy();
  });
});
