// [REQ:PLAN-P0-005]
import { act, cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../../consts/strings";
import { setLocale } from "../../../i18n";
import { addDays } from "../../model/time";
import { emptyReplies, makeRpc, renderWithShell, today, tx, type Rpc } from "../../testing/rig";
import TodayPage from "./TodayPage";

const rpc: Rpc = vi.hoisted(() => Object.create(null) as Rpc);
vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => rpc,
}));

const c = strings.observatory.today;
const ALLOCATION = 4;
const NATIVE_EVENT = 1;
const PLANNED = 2;
/** Fixture titles (data, not copy). */
const REVIEW = "Review the redesign";

function work(id: string, title: string, revision: bigint, extra: Record<string, unknown> = {}) {
  return { id, title, remainingMinutes: 30, originalEstimateMinutes: 30, revision, triageState: PLANNED, status: 1, originRef: "", ...extra };
}
function block(id: string, workItemId: string, title: string, date: string, start: number | null, extra: Record<string, unknown> = {}) {
  return {
    id: `allocation:${id}`, kind: ALLOCATION, sourceId: "planner.tasks", title, refId: id, workItemId, revision: 2n,
    startLocalDate: date, endLocalDate: date, startMinute: start ?? 0, endMinute: start === null ? 0 : start + 30, anyTime: start === null, counts: true, ...extra,
  };
}

beforeEach(async () => {
  await setLocale("en");
  Object.assign(rpc, makeRpc());
  emptyReplies(rpc);
  const d = today();
  rpc.listDayCapacity.mockResolvedValue({ days: [{
    localDate: d, countedBusyMinutes: 60, overByMinutes: 0, dayOff: false,
    wholeDay: { availabilityMinutes: 540, protectedMinutes: 0, plannedOccupancyMinutes: 120, reserveMinutes: 60, safeSpareMinutes: 300 },
    workingWindows: [{ startMinute: 540, endMinute: 1080 }], freeIntervals: [{ startMinute: 720, endMinute: 840 }],
  }] });
  rpc.listCalendarFeed.mockResolvedValue({ items: [
    { id: "event:e1", kind: NATIVE_EVENT, sourceId: "planner.tasks", title: "Stand-up", startLocalDate: d, endLocalDate: d, startMinute: 540, endMinute: 570, counts: true },
    block("a1", "w1", REVIEW, d, 570),
    block("a2", "w2", "Book dentist appointment", d, null),
    block("a3", "w3", "Verify the sitemap", addDays(d, -2), 600),
    block("a4", "w4", "Easy run", d, 420, { completed: true }),
  ] });
  rpc.listWorkItems.mockImplementation(({ scope }: { scope: number }) => Promise.resolve({ workItems: scope === 2
    ? [work("w4", "Easy run", 4n, { status: 4 })]
    : [work("w1", REVIEW, 7n), work("w2", "Book dentist appointment", 5n, { remainingMinutes: 5 }), work("w3", "Verify the sitemap", 3n)] }));
});
afterEach(cleanup);

/** PortfolioSyncState on the wire. */
const UNAVAILABLE = 3;

describe("Today", () => {
  it("projects the engine's fit and sorts work into slipped, scheduled, any time and done", async () => {
    renderWithShell(<TodayPage />);
    expect(await screen.findByText((_, el) => el?.className === "fit-sentence" && el.textContent === tx(c.fit.fits, { free: "5 h" }))).toBeTruthy();
    expect(screen.getByText(tx(c.group.slipped, { n: 1 }))).toBeTruthy();
    expect(screen.getByText(tx(c.group.scheduled, { n: 1 }))).toBeTruthy();
    expect(screen.getByText(tx(c.group.anyTime, { n: 1 }))).toBeTruthy();
    expect(screen.getByText(tx(c.group.done, { n: 1 }))).toBeTruthy();
    expect(screen.getAllByText(REVIEW).length).toBeGreaterThan(0);
  });

  it("checks a row off with the revision it saw, and Undo reverses it on the server", async () => {
    rpc.completeWork.mockResolvedValue({ undoToken: "u1" });
    const { container } = renderWithShell(<TodayPage />);
    await screen.findByText(tx(c.group.scheduled, { n: 1 }));
    const chk = container.querySelector('[data-row="w1"] .chk');
    expect(chk).toBeTruthy();
    act(() => { fireEvent.click(chk as Element); });
    await waitFor(() => expect(rpc.completeWork).toHaveBeenCalledWith({ id: "w1", expectedRevision: 7n }));
    fireEvent.click(await screen.findByRole("button", { name: tx(strings.observatory.common.undo) }));
    await waitFor(() => expect(rpc.undoWorkCommand).toHaveBeenCalledWith({ undoToken: "u1" }));
  });

  it("shows a missed block with a link to where its work moved", async () => {
    const d = today();
    rpc.listCalendarFeed.mockResolvedValue({ items: [
      block("m1", "w5", "Send the invoice", addDays(d, -3), 600, { status: "missed", counts: false }),
      block("a5", "w5", "Send the invoice", d, 900),
    ] });
    rpc.listWorkItems.mockImplementation(({ scope }: { scope: number }) => Promise.resolve({ workItems: scope === 2 ? [] : [work("w5", "Send the invoice", 9n)] }));
    const { container } = renderWithShell(<TodayPage />);
    expect(await screen.findByText(tx(c.group.slipped, { n: 1 }))).toBeTruthy();
    const moved = container.querySelector("button.chipbtn");
    expect(moved?.textContent).toContain(tx(strings.observatory.item.movedTo, { when: "" }).trim());
  });

  it("puts slipped work into today's gaps where the engine says it fits", async () => {
    rpc.suggestSlots.mockResolvedValue({ suggestions: [{ slots: [{ localDate: today(), startMinutes: 720, durationMinutes: 30 }] }] });
    rpc.changeAllocation.mockResolvedValue({ allocations: [{ id: "a3", revision: 3n }] });
    renderWithShell(<TodayPage />);
    fireEvent.click(await screen.findByRole("button", { name: tx(c.group.putInGaps) }));
    await waitFor(() => expect(rpc.changeAllocation).toHaveBeenCalledWith(expect.objectContaining({
      allocationId: "a3", expectedRevision: 2n, change: { case: "move", value: { localDate: today(), startMinutes: 720 } },
    })));
    expect(rpc.suggestSlots).toHaveBeenCalledWith(expect.objectContaining({ items: [{ workItemId: "w3", durationMinutes: 30 }], fromLocalDate: today(), horizonDays: 1 }));
    expect(await screen.findByText(tx(c.toast.slippedMoved, { n: 1 }))).toBeTruthy();
  });
});

describe("Portfolio's status", () => {
  const sync = strings.observatory.portfolioSync;
  it("stays off Today; Settings > About owns it", async () => {
    rpc.listCalendarFeed.mockResolvedValue({ items: [], portfolio: { state: UNAVAILABLE } });
    renderWithShell(<TodayPage />);
    await screen.findByRole("heading", { level: 1 });
    expect(screen.queryByText(tx(sync.unavailable))).toBeNull();
  });
});
