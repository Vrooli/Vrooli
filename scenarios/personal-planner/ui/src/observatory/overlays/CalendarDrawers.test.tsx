import { create } from "@bufbuild/protobuf";
import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AllocationSchema, CalendarFeedItemKind, CalendarSourceKind, RoutineSchema, SlotReason } from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";
import { InboxItemKind, TriageAction } from "@vrooli/proto-types/personal-planner/v1/inbox/inbox_pb";
import { WorkItemStatus, WorkTriageState } from "@vrooli/proto-types/personal-planner/v1/work/work_pb";
import { strings } from "../../consts/strings";
import { setLocale } from "../../i18n";
import { calItemOf, type CalendarFeed } from "../data/calendar";
import { calendarKeys } from "../data/queryKeys";
import { dayName } from "../model/format";
import { addDays, isoOf } from "../model/time";
import { feedItem, NAMES, OpenDrawer, PrefsProbe, renderCalendar, SOURCES, tx, Where } from "../pages/calendar/calendarTestKit";
import type { OverlayState } from "../state/overlays";
import type { Preferences } from "../state/preferences";
import { DrawerLayer } from "./layers";

const rpc = vi.hoisted(() => ({
  getWorkItem: vi.fn(),
  listWorkItems: vi.fn(),
  suggestSlots: vi.fn(),
  createAllocation: vi.fn(),
  changeAllocation: vi.fn(),
  listCalendarSources: vi.fn(),
  updateCalendarSource: vi.fn(),
  listRoutines: vi.fn(),
  updateRoutine: vi.fn(),
  deleteRoutine: vi.fn(),
  undoDeleteRoutine: vi.fn(),
  createEvent: vi.fn(),
  setEventCanceled: vi.fn(),
  getCurrentSession: vi.fn(),
  listInbox: vi.fn(),
  triageInboxItem: vi.fn(),
  undoTriage: vi.fn(),
  captureWork: vi.fn(),
}));

vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => rpc,
}));

const place = strings.observatory.calendar.place;
const event = strings.observatory.calendar.event;
const routines = strings.observatory.calendar.routines;
const today = isoOf(new Date());
const tomorrow = addDays(today, 1);

beforeEach(async () => {
  await setLocale("en");
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
  for (const fn of Object.values(rpc)) fn.mockReset();
  rpc.listCalendarSources.mockResolvedValue({ sources: SOURCES, colorTokens: ["tasks", "work", "family"] });
  rpc.listWorkItems.mockResolvedValue({ workItems: [] });
  rpc.getCurrentSession.mockResolvedValue({});
  rpc.listInbox.mockResolvedValue({ items: [] });
  rpc.getWorkItem.mockResolvedValue({
    workItem: { id: "w1", title: "Write Aquila offer terms", remainingMinutes: 60, originalEstimateMinutes: 60, status: WorkItemStatus.OPEN, triageState: WorkTriageState.PLANNED, dueDate: "2027-01-04", revision: 3n },
    steps: [],
  });
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

describe("PlaceDrawer", () => {
  const slot = (date: string, start: number, reason: SlotReason, best = false, minutes = 60) => ({ localDate: date, startMinutes: start, durationMinutes: minutes, reasons: [reason], anchorTitle: "Lunch with Lia", freeAfterMinutes: 135, best, reason: "" });

  it("lists the engine's times, previews one on Calendar, accepts it and undoes it", async () => {
    rpc.suggestSlots.mockResolvedValue({ suggestions: [{ workItemId: "w1", durationMinutes: 60, slots: [slot(tomorrow, 600, SlotReason.AFTER_BLOCK, true), slot(addDays(today, 3), 840, SlotReason.ROOMY_DAY)] }] });
    rpc.createAllocation.mockResolvedValue({ allocation: create(AllocationSchema, { id: "a1", revision: 1n }) });
    rpc.changeAllocation.mockResolvedValue({ allocations: [] });
    let where = "";
    const seen: { overlays?: OverlayState } = {};
    renderCalendar(<><OpenDrawer drawer={{ kind: "place", id: "w1" }} onState={(s) => { seen.overlays = s; }} /><DrawerLayer /><Where onChange={(w) => { where = w; }} /></>, { path: "/" });

    const bestWhen = `${dayName(tomorrow)} ${Number(tomorrow.slice(8))} · 10:00–11:00`;
    const best = await screen.findByText(bestWhen);
    expect(screen.getByText(tx(place.reasons.afterBlock, { block: "Lunch with Lia" }))).toBeInTheDocument();
    expect(rpc.suggestSlots).toHaveBeenCalledWith(expect.objectContaining({ items: [expect.objectContaining({ workItemId: "w1", durationMinutes: 60 })], fromLocalDate: today, limit: 3 }));

    // From another page the preview travels to Calendar with the drawer still open.
    fireEvent.click(best);
    await waitFor(() => expect(where).toBe(`/calendar?day=${tomorrow}`));
    expect(seen.overlays?.ghost).toEqual({ taskId: "w1", title: "Write Aquila offer terms", blocks: [{ date: tomorrow, start: 600, minutes: 60 }] });
    expect(seen.overlays?.carry).toBe(true);
    const preview = document.querySelector(".focusbox");
    expect(preview).toHaveTextContent(`${tx(place.previewOn)} ${dayName(tomorrow)} still has 2 h 15 free after this.`);

    fireEvent.click(screen.getByRole("button", { name: tx(place.accept) }));
    await waitFor(() => expect(rpc.createAllocation).toHaveBeenCalledWith(expect.objectContaining({ workItemId: "w1", localDate: tomorrow, startMinutes: 600, durationMinutes: 60, dated: false })));
    expect(await screen.findByText(tx(place.scheduled, { title: "Write Aquila offer terms", day: dayName(tomorrow), time: "10:00" }))).toBeInTheDocument();
    expect(seen.overlays?.drawer).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: tx(strings.observatory.common.undo) }));
    await waitFor(() => expect(rpc.changeAllocation).toHaveBeenCalledWith(expect.objectContaining({ allocationId: "a1", expectedRevision: 1n, change: { case: "cancel", value: {} } })));
  });

  it("asks for two ordered sessions when split, and books a date without a time", async () => {
    rpc.suggestSlots.mockResolvedValue({ suggestions: [{ slots: [slot(tomorrow, 600, SlotReason.EARLIEST_FIT, true, 30)] }, { slots: [slot(tomorrow, 900, SlotReason.EARLIEST_FIT, false, 30)] }] });
    rpc.createAllocation.mockResolvedValue({ allocation: create(AllocationSchema, { id: "a2", revision: 1n }) });
    renderCalendar(<><OpenDrawer drawer={{ kind: "place", id: "w1" }} /><DrawerLayer /></>);
    fireEvent.click(await screen.findByRole("button", { name: tx(place.split) }));
    await waitFor(() => expect(rpc.suggestSlots).toHaveBeenLastCalledWith(expect.objectContaining({ items: [expect.objectContaining({ durationMinutes: 30 }), expect.objectContaining({ durationMinutes: 30 })] })));
    expect(await screen.findByText(new RegExp(`10:00–10:30 \\+ .*15:00–15:30`))).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: tx(place.dateOnly) }));
    await waitFor(() => expect(rpc.createAllocation).toHaveBeenCalledWith(expect.objectContaining({ workItemId: "w1", localDate: tomorrow, durationMinutes: 60, dated: true })));
  });

  it("keeps the drawer open and says why when the day is full", async () => {
    const { ConnectError, Code } = await import("@connectrpc/connect");
    rpc.suggestSlots.mockResolvedValue({ suggestions: [{ slots: [slot(tomorrow, 600, SlotReason.EARLIEST_FIT, true)] }] });
    rpc.createAllocation.mockRejectedValue(new ConnectError("the day is full", Code.FailedPrecondition));
    renderCalendar(<><OpenDrawer drawer={{ kind: "place", id: "w1" }} /><DrawerLayer /></>);
    fireEvent.click(await screen.findByText(/10:00–11:00/));
    fireEvent.click(screen.getByRole("button", { name: tx(place.accept) }));
    expect(await screen.findByText(tx(place.failed, { message: "the day is full" }))).toBeInTheDocument();
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });
});

describe("Giving an app's date a time", () => {
  const SEO = "Connect SEO measurement";
  const NOOCH_PREP = "Batch-cook lentils";
  const waiting = [
    { ref: { kind: InboxItemKind.PORTFOLIO_ACTION, id: "p1" }, title: SEO, sourceId: "portfolio", calendarSourceId: "app:portfolio", sourceLabel: "Portfolio", date: tomorrow, allowedActions: [TriageAction.SCHEDULE] },
    // No length from the app: the server asks for an estimate before it can be scheduled.
    { ref: { kind: InboxItemKind.SOURCE_REQUEST, id: "s1" }, title: NOOCH_PREP, sourceId: "nutrition-planner", calendarSourceId: "app:nutrition-planner", sourceLabel: "Nooch", date: tomorrow, allowedActions: [TriageAction.ESTIMATE, TriageAction.SOMEDAY, TriageAction.DROP] },
  ];
  const slot = { localDate: tomorrow, startMinutes: 600, durationMinutes: 30, reasons: [SlotReason.EARLIEST_FIT], anchorTitle: "", freeAfterMinutes: 90, best: true, reason: "" };
  beforeEach(() => {
    rpc.listInbox.mockImplementation(({ view }: { view: number }) => Promise.resolve({ items: view ? [] : waiting }));
    rpc.suggestSlots.mockResolvedValue({ suggestions: [{ slots: [slot] }] });
    rpc.triageInboxItem.mockResolvedValue({ undoToken: "u1", workItemId: "w9" });
    rpc.undoTriage.mockResolvedValue({});
  });
  const dateTag = (id: string, refId: string, title: string) => feedItem({ id, kind: CalendarFeedItemKind.DATE_TAG, sourceId: "app:portfolio", title, refId, startLocalDate: tomorrow, endLocalDate: tomorrow, startMinute: 0, endMinute: 0, dateOnly: true, counts: false });

  it("decides the waiting Portfolio action at the chosen time, keeping its origin, and undoes it", async () => {
    const seen: { overlays?: OverlayState } = {};
    const view = renderCalendar(<><OpenDrawer drawer={{ kind: "event", id: "portfolio:p1" }} onState={(o) => { seen.overlays = o; }} /><DrawerLayer /></>);
    act(() => { view.client.setQueryData<CalendarFeed>(calendarKeys.feed("2026-11-30", "2027-01-03"), { items: [calItemOf(dateTag("portfolio:p1", "p1", SEO))], timezone: "UTC", freshness: "fresh" }); });
    fireEvent.click(await screen.findByRole("button", { name: tx(event.giveTime) }));
    await waitFor(() => expect(seen.overlays?.drawer).toEqual({ kind: "place", id: "p1", inbox: "portfolio" }));
    // App work is not Planner work yet, so the engine is asked for a length, not a work item.
    await waitFor(() => expect(rpc.suggestSlots).toHaveBeenCalledWith(expect.objectContaining({ items: [expect.objectContaining({ workItemId: "", durationMinutes: 30 })] })));
    expect(screen.queryByRole("button", { name: tx(place.split) })).toBeNull();
    fireEvent.click(await screen.findByText(/10:00–10:30/));
    fireEvent.click(screen.getByRole("button", { name: tx(place.accept) }));
    await waitFor(() => expect(rpc.triageInboxItem).toHaveBeenCalledWith(expect.objectContaining({
      ref: { kind: InboxItemKind.PORTFOLIO_ACTION, id: "p1" }, action: TriageAction.SCHEDULE, localDate: tomorrow, startMinutes: 600, estimateMinutes: 30,
    })));
    expect(rpc.captureWork).not.toHaveBeenCalled();
    await waitFor(() => expect(seen.overlays?.drawer).toBeNull());
    fireEvent.click(await screen.findByRole("button", { name: tx(strings.observatory.common.undo) }));
    await waitFor(() => expect(rpc.undoTriage).toHaveBeenCalledWith({ undoToken: "u1" }));
  });

  it("asks how long an app's request takes when it did not say, and never offers a day without a time", async () => {
    renderCalendar(<><OpenDrawer drawer={{ kind: "place", id: "s1", inbox: "source" }} /><DrawerLayer /></>);
    const length = await screen.findByRole("spinbutton", { name: tx(place.length) });
    expect(screen.queryByRole("button", { name: tx(place.dateOnly) })).toBeNull();
    fireEvent.change(length, { target: { value: "45" } });
    await waitFor(() => expect(rpc.suggestSlots).toHaveBeenLastCalledWith(expect.objectContaining({ items: [expect.objectContaining({ durationMinutes: 45 })] })));
    fireEvent.click(await screen.findByText(/10:00–10:30/));
    fireEvent.click(screen.getByRole("button", { name: tx(place.accept) }));
    await waitFor(() => expect(rpc.triageInboxItem).toHaveBeenCalledWith(expect.objectContaining({
      ref: { kind: InboxItemKind.SOURCE_REQUEST, id: "s1" }, action: TriageAction.SCHEDULE, localDate: tomorrow, startMinutes: 600,
    })));
    // The estimate is the Inbox's own decision, given first.
    expect(rpc.triageInboxItem.mock.calls[0]?.[0]).toMatchObject({ ref: { kind: InboxItemKind.SOURCE_REQUEST, id: "s1" }, action: TriageAction.ESTIMATE, estimateMinutes: 45 });
  });

  it("never offers a day without a time for Content Desk owner work either (it is booked the same way)", async () => {
    rpc.listInbox.mockResolvedValue({ items: [{ ref: { kind: InboxItemKind.OWNER_WORK, id: "o1" }, title: SEO, sourceId: "content-desk", calendarSourceId: "app:content-desk", sourceLabel: "Content Desk", estimateMinutes: 30, allowedActions: [TriageAction.SCHEDULE] }] });
    renderCalendar(<><OpenDrawer drawer={{ kind: "place", id: "o1", inbox: "owner" }} /><DrawerLayer /></>);
    expect(await screen.findByText(/10:00–10:30/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: tx(place.dateOnly) })).toBeNull();
  });

  it("offers no time for a date whose request is no longer waiting", async () => {
    const view = renderCalendar(<><OpenDrawer drawer={{ kind: "event", id: "intake:gone" }} /><DrawerLayer /></>);
    act(() => { view.client.setQueryData<CalendarFeed>(calendarKeys.feed("2026-11-30", "2027-01-03"), { items: [calItemOf(dateTag("intake:gone", "gone", NOOCH_PREP))], timezone: "UTC", freshness: "fresh" }); });
    await screen.findByRole("dialog", { name: NOOCH_PREP });
    await waitFor(() => expect(rpc.listInbox).toHaveBeenCalled());
    expect(screen.queryByRole("button", { name: tx(event.giveTime) })).toBeNull();
  });
});

describe("EventDrawer", () => {
  const WHERE = "Meet";
  function renderEvent(over: Parameters<typeof feedItem>[0] = {}) {
    let prefs: Preferences | null = null;
    const view = renderCalendar(<><OpenDrawer drawer={{ kind: "event", id: "imported:c1:a" }} /><DrawerLayer /><PrefsProbe onPrefs={(p) => { prefs = p; }} /></>);
    act(() => { view.client.setQueryData<CalendarFeed>(calendarKeys.feed("2026-11-30", "2027-01-03"), { items: [calItemOf(feedItem({ openUrl: "https://calendar.example/e/1", location: WHERE, ...over }))], timezone: "UTC", freshness: "fresh" }); });
    return { ...view, prefs: () => prefs };
  }

  it("shows an imported event with where it is from and that it counts", async () => {
    renderEvent();
    const dialog = await screen.findByRole("dialog", { name: "Call with Dana" });
    expect(within(dialog).getByText("11:00–12:00", { exact: false })).toBeInTheDocument();
    expect(await within(dialog).findByText(tx(event.countsMe))).toBeInTheDocument();
    expect(within(dialog).getByText(WHERE)).toBeInTheDocument();
    expect(within(dialog).getByRole("link", { name: tx(event.openIn, { name: NAMES.provider }) })).toHaveAttribute("href", "https://calendar.example/e/1");
    expect(within(dialog).getByText(tx(event.readOnly, { name: NAMES.provider }))).toBeInTheDocument();
  });

  it("switches the source's kind on the server and hides the source from the calendar", async () => {
    rpc.updateCalendarSource.mockResolvedValue({ source: { ...SOURCES[2], kind: CalendarSourceKind.FYI, revision: 1n } });
    const { prefs } = renderEvent();
    fireEvent.click(await screen.findByRole("button", { name: tx(event.treatFyi) }));
    await waitFor(() => expect(rpc.updateCalendarSource).toHaveBeenCalledWith(expect.objectContaining({ id: "calendar:c1:work", kind: CalendarSourceKind.FYI })));
    fireEvent.click(screen.getByRole("button", { name: tx(event.hide, { name: NAMES.work }) }));
    await waitFor(() => expect(prefs()?.calendar.hidden).toEqual(["calendar:c1:work"]));
    expect(prefs()?.calendar.savedView).toBeNull();
  });

  /** Source Intake's owner REST read/watch for one job; the reply mirrors what the PUT asked for. */
  function stubActivity(reply: (notify: boolean) => Response = (notify) => Response.json({ id: "job1", state: "running", progressPercent: 64, notifyWhenDone: notify })) {
    const calls: Array<{ method: string; url: string; body: unknown }> = [];
    vi.stubGlobal("fetch", vi.fn((url: string, init?: RequestInit) => {
      const body: unknown = typeof init?.body === "string" ? JSON.parse(init.body) : null;
      calls.push({ method: init?.method ?? "GET", url, body });
      return Promise.resolve(init?.method === "PUT" ? reply((body as { notifyWhenDone: boolean }).notifyWhenDone) : Response.json({ id: "job1", state: "running", progressPercent: 64, notifyWhenDone: false }));
    }));
    return calls;
  }
  const JOB_URL = "https://image-tools.example/jobs/job1";
  const job = { kind: CalendarFeedItemKind.ACTIVITY, sourceId: "machine:image-tools", title: "LoRA training", refId: "job1", startLocalDate: "2026-12-17", startMinute: 1350, endLocalDate: "2026-12-18", endMinute: 340, counts: false, link: "/jobs/job1", openUrl: "" };

  it("shows a machine job's live state and progress from its owner, and never counts it", async () => {
    stubActivity();
    renderEvent(job);
    const running = [tx(event.state.running), "64%", tx(event.finishesAbout, { time: "05:40" })].join(" · ");
    expect(await screen.findByText(running)).toBeInTheDocument();
    expect(screen.getByText(tx(event.onMachine))).toBeInTheDocument();
    expect(screen.getByText(tx(event.countsFyi))).toBeInTheDocument();
    expect(document.querySelector(".oat-prog span")).toHaveStyle({ width: "64%" });
    // Its app route alone is another app's address, so nothing opens until the server resolves one.
    expect(screen.queryByRole("link")).toBeNull();
  });

  it("opens a job where the server resolved its owner's address", async () => {
    vi.stubGlobal("fetch", vi.fn(() => Promise.resolve(Response.json({ id: "job1", state: "running", openUrl: JOB_URL }))));
    renderEvent(job);
    expect(await screen.findByRole("link", { name: tx(event.openIn, { name: NAMES.machine }) })).toHaveAttribute("href", JOB_URL);
  });

  it("“Tell me when it ends” saves the choice on the server and stays on", async () => {
    const calls = stubActivity();
    renderEvent(job);
    fireEvent.click(await screen.findByRole("button", { name: tx(event.watch) }));
    expect(await screen.findByRole("button", { name: tx(event.watching) })).toHaveAttribute("aria-pressed", "true");
    expect(calls.at(-1)).toEqual({ method: "PUT", url: expect.stringMatching(/\/api\/v1\/source-intake\/activity\/job1\/watch$/), body: { notifyWhenDone: true } });
    expect(await screen.findByText(tx(event.watchOn, { title: job.title }))).toBeInTheDocument();
  });

  it("puts the choice back when the server refuses it", async () => {
    stubActivity(() => Response.json({ code: "not_found", message: "that job is gone" }, { status: 404 }));
    renderEvent(job);
    fireEvent.click(await screen.findByRole("button", { name: tx(event.watch) }));
    expect(await screen.findByText(new RegExp(tx(event.failed, { message: "" })))).toBeInTheDocument();
    expect(screen.getByRole("button", { name: tx(event.watch) })).toHaveAttribute("aria-pressed", "false");
  });
});

describe("RoutinesDrawer", () => {
  it("edits a routine with ISO weekdays and deletes one", async () => {
    const TITLE = "Easy run";
    const RENAMED = "Easy run · 5 km";
    const routine = create(RoutineSchema, { id: "r1", title: TITLE, kind: "fixed", timezone: "UTC", startDate: "2026-12-01", weekdays: [1, 3, 5], startMinute: 420, durationMinutes: 35, frequencyPerWeek: 3, revision: 4n, active: true });
    rpc.listRoutines.mockResolvedValue({ routines: [routine] });
    rpc.updateRoutine.mockResolvedValue({ routine });
    rpc.deleteRoutine.mockResolvedValue({ undoToken: "r-undo" });
    rpc.undoDeleteRoutine.mockResolvedValue({ routine });
    renderCalendar(<><OpenDrawer drawer={{ kind: "routines" }} /><DrawerLayer /></>);
    expect(await screen.findByText(/07:00 · 35 min/)).toBeInTheDocument();
    fireEvent.click(screen.getByText(TITLE));
    fireEvent.change(screen.getByDisplayValue(TITLE), { target: { value: RENAMED } });
    fireEvent.click(screen.getAllByRole("button", { pressed: false })[0]!); // Tuesday
    fireEvent.click(screen.getByRole("button", { name: tx(routines.save) }));
    await waitFor(() => expect(rpc.updateRoutine).toHaveBeenCalledWith(expect.objectContaining({
      routineId: "r1", expectedRevision: 4n, title: RENAMED, weekdays: [1, 2, 3, 5], startMinute: 420, durationMinutes: 35, frequencyPerWeek: 4,
    })));
    fireEvent.click(screen.getByText(TITLE));
    fireEvent.click(screen.getByRole("button", { name: tx(routines.delete) }));
    await waitFor(() => expect(rpc.deleteRoutine).toHaveBeenCalledWith({ routineId: "r1", expectedRevision: 4n }));
    // Undo restores the same routine with the server's single-use token.
    expect(await screen.findByText(tx(routines.deleted, { title: TITLE }))).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: tx(strings.observatory.common.undo) }));
    await waitFor(() => expect(rpc.undoDeleteRoutine).toHaveBeenCalledWith({ undoToken: "r-undo" }));
  });
});
