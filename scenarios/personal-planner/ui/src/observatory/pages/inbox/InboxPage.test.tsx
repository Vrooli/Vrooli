import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../../consts/strings";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { setLocale } from "../../../i18n";
import { monthDay } from "../../model/format";
import { civilNow } from "../../model/today";
import { hm } from "../../model/time";
import { emptyReplies, makeRpc, renderWithShell, today, tx, ZONE, type Rpc } from "../../testing/rig";
import { InboxDrawer } from "../../overlays/InboxDrawer";
import { PortfolioStatusRow } from "../../ui/PortfolioStatus";
import InboxPage from "./InboxPage";

const rpc: Rpc = vi.hoisted(() => Object.create(null) as Rpc);
vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => rpc,
}));

const c = strings.observatory.inbox;
const WORK = 1;
const PORTFOLIO = 3;
const OWNER = 4;
const REVIEW = 5;
const CHANGE = 6;
const ALL = [1, 2, 3, 4, 5];
const TODAY = 1;
const SOMEDAY = 4;
const DROP = 5;
const ESTIMATE = 6;
const KEEP = 7;
const RELEASE = 8;
const ACCEPT = 9;
const MOVE = 10;
/** Fixture titles (data, not copy). */
const LUNCH = "Lunch with Lia";
const STALE = "Stale request";
const OPEN_URL = "https://portfolio.example/lines/seo#p1";
const MEAL = "Meal prep: lentil soup";
const LAUNCH = "Launch the SEO report";
const MEASURE = "Connect SEO measurement";
const DRAFT = "Draft the report";
const PROMISE = "SEO report live";
const DONE_MEANS = "Approved brief is published to the desk";

const items = () => [
  { ref: { kind: WORK, id: "i1" }, title: LUNCH, sourceId: "planner", calendarSourceId: "planner.tasks", sourceLabel: "", allowedActions: ALL },
  { ref: { kind: WORK, id: "i2" }, title: "Look into standing desk", sourceId: "planner", calendarSourceId: "planner.tasks", sourceLabel: "", allowedActions: ALL },
  { ref: { kind: PORTFOLIO, id: "p1" }, title: MEASURE, sourceId: "portfolio", calendarSourceId: "app:portfolio", sourceLabel: "Portfolio", line: "SEO: vrooli.com", date: "2026-12-09", late: true, allowedActions: ALL, openUrl: OPEN_URL },
];

beforeEach(async () => {
  await setLocale("en");
  Object.assign(rpc, makeRpc());
  emptyReplies(rpc);
  rpc.listInbox.mockImplementation(({ view }: { view: number }) => Promise.resolve({ items: view ? [] : items() }));
  rpc.triageInboxItem.mockResolvedValue({ undoToken: "t1" });
});
afterEach(cleanup);

describe("Inbox list", () => {
  it("groups by source and decides a row, with Undo on the server", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const { container } = renderWithShell(<InboxPage />, { inboxTab: "all" });
    expect(await screen.findByText(tx(c.capturedByYou, { n: 2 }))).toBeTruthy();
    expect(screen.getByText(tx(c.fromSource, { name: "Portfolio", n: 1 }))).toBeTruthy();
    expect(screen.getByText(tx(c.chip.wasDue, { date: "Dec 9" }))).toBeTruthy();
    const row = container.querySelector('[data-row="work:i1"]') as HTMLElement;
    fireEvent.click(within(row).getByRole("button", { name: tx(c.action.today) }));
    await act(async () => { await vi.advanceTimersByTimeAsync(700); });
    await waitFor(() => expect(rpc.triageInboxItem).toHaveBeenCalledWith(expect.objectContaining({
      ref: { kind: WORK, id: "i1" }, action: TODAY, localDate: today(),
    })));
    fireEvent.click(await screen.findByRole("button", { name: tx(strings.observatory.common.undo) }));
    await waitFor(() => expect(rpc.undoTriage).toHaveBeenCalledWith({ undoToken: "t1" }));
    vi.useRealTimers();
  });

  it("wears the calendar source the server names", async () => {
    // Group 3 is an app source (CalendarSourceGroup.APP).
    rpc.listCalendarSources.mockResolvedValue({ sources: [{ id: "app:portfolio", group: 3, name: "Portfolio", colorToken: "portfolio", kind: 1, revision: 0n }] });
    renderWithShell(<InboxPage />, { inboxTab: "apps" });
    const options = await screen.findByRole("button", { name: tx(c.sourceOptions, { name: "Portfolio" }) });
    const header = options.closest(".src-h") as HTMLElement;
    await waitFor(() => expect((header.querySelector(".sw") as HTMLElement).style.background).toBe("var(--src-portfolio)"));
    expect(screen.getByText(MEASURE)).toBeTruthy();
  });

  it("filters by tab", async () => {
    renderWithShell(<InboxPage />, { inboxTab: "apps" });
    expect(await screen.findByText(tx(c.fromSource, { name: "Portfolio", n: 1 }))).toBeTruthy();
    expect(screen.queryByText(tx(c.capturedByYou, { n: 2 }))).toBeNull();
  });
});

describe("one at a time", () => {
  it("decides the top card from the keyboard and undoes the last decision", async () => {
    renderWithShell(<InboxPage />, { inboxOneAtATime: true });
    expect(await screen.findByText(LUNCH)).toBeTruthy();
    expect(screen.getByText(tx(c.stack.progress, { done: 0, total: 3 }))).toBeTruthy();

    fireEvent.keyDown(document, { key: "l" });
    await waitFor(() => expect(rpc.triageInboxItem).toHaveBeenCalledWith(expect.objectContaining({ ref: { kind: WORK, id: "i1" }, action: SOMEDAY })));
    expect(await screen.findByText(tx(c.stack.progress, { done: 1, total: 3 }))).toBeTruthy();

    fireEvent.keyDown(document, { key: "ArrowRight" });
    await waitFor(() => expect(rpc.triageInboxItem).toHaveBeenCalledWith(expect.objectContaining({ ref: { kind: WORK, id: "i2" }, action: TODAY, localDate: today() })));

    fireEvent.click(await screen.findByRole("button", { name: tx(c.stack.undoLast) }));
    await waitFor(() => expect(rpc.undoTriage).toHaveBeenCalledWith({ undoToken: "t1" }));
    expect(await screen.findByText(tx(c.stack.progress, { done: 1, total: 3 }))).toBeTruthy();
  });

  it("only offers what the item allows", async () => {
    rpc.listInbox.mockResolvedValue({ items: [{ ref: { kind: 2, id: "s1" }, title: STALE, sourceId: "nooch", calendarSourceId: "app:nooch", sourceLabel: "Nooch", allowedActions: [SOMEDAY, 5] }] });
    renderWithShell(<InboxPage />, { inboxOneAtATime: true });
    await screen.findByText(STALE);
    const acts = document.querySelector(".oat-acts") as HTMLElement;
    expect(within(acts).getByRole<HTMLButtonElement>("button", { name: new RegExp(tx(c.action.today)) }).disabled).toBe(true);
    fireEvent.keyDown(document, { key: "t" });
    expect(rpc.triageInboxItem).not.toHaveBeenCalled();
  });
});

describe("inbox drawer", () => {
  it("opens an app's item where it is owned", async () => {
    renderWithShell(<InboxDrawer id="portfolio:p1" closing={false} />);
    const open = await screen.findByRole("link", { name: new RegExp(tx(c.menu.open, { name: "Portfolio" })) });
    expect(open.getAttribute("href")).toBe(OPEN_URL);
  });
});

describe("estimate for an app's request", () => {
  it("asks for your estimate when the server allows one, saves it as a decision and undoes it", async () => {
    rpc.listInbox.mockResolvedValue({ items: [{ ref: { kind: OWNER, id: "cd1" }, title: STALE, sourceId: "content-desk", calendarSourceId: "app:content-desk", sourceLabel: "Content Desk", line: "Content work", note: DONE_MEANS, allowedActions: [ESTIMATE, SOMEDAY, DROP] }] });
    renderWithShell(<InboxDrawer id="owner:cd1" closing={false} />);
    expect(await screen.findByText(DONE_MEANS)).toBeTruthy();
    const slider = await screen.findByRole("slider", { name: tx(c.estimate.label) });
    fireEvent.keyDown(slider, { key: "ArrowRight" });
    fireEvent.click(screen.getByRole("button", { name: tx(c.estimate.save, { d: "35 min" }) }));
    await waitFor(() => expect(rpc.triageInboxItem).toHaveBeenCalledWith(expect.objectContaining({ ref: { kind: OWNER, id: "cd1" }, action: ESTIMATE, estimateMinutes: 35 })));
    fireEvent.click(await screen.findByRole("button", { name: tx(strings.observatory.common.undo) }));
    await waitFor(() => expect(rpc.undoTriage).toHaveBeenCalledWith({ undoToken: "t1" }));
  });

  it("does not ask when the app said how long it takes", async () => {
    renderWithShell(<InboxDrawer id="portfolio:p1" closing={false} />);
    await screen.findByRole("link", { name: new RegExp(tx(c.menu.open, { name: "Portfolio" })) });
    expect(screen.queryByRole("slider")).toBeNull();
  });
});

describe("inbox drawer without an address", () => {
  it("offers no Open link when the server could not resolve one", async () => {
    renderWithShell(<InboxDrawer id="work:i1" closing={false} />);
    await screen.findByText(LUNCH);
    expect(screen.queryByRole("link")).toBeNull();
  });
});

/** Booked Nooch time whose request was withdrawn. */
const reviewItem = (allowed = [KEEP, RELEASE]) => ({
  ref: { kind: REVIEW, id: "si1" }, title: MEAL, sourceId: "nutrition-planner", calendarSourceId: "app:nutrition-planner", sourceLabel: "Nooch", line: "Meal prep",
  date: "2026-12-22", startMinutes: 780, estimateMinutes: 60, allowedActions: allowed,
  review: { reason: "withdrawn", localDate: "2026-12-22", startMinutes: 780, durationMinutes: 60 },
});
/** Portfolio moved a target forward; one promise and one booked block follow it. */
const changeItem = () => ({
  ref: { kind: CHANGE, id: "seo|m1" }, title: LAUNCH, sourceId: "portfolio", calendarSourceId: "app:portfolio", sourceLabel: "Portfolio", line: "SEO: vrooli.com", allowedActions: [ACCEPT, KEEP, MOVE],
  portfolioChange: {
    kind: "changed", beforeTargetDate: "2026-12-30", afterTargetDate: "2026-12-23", reason: "Client moved the launch", baselineAccepted: true,
    promises: [{ id: "pr1", result: PROMISE, promisedDate: "2026-12-30" }],
    affected: [{ allocationId: "a1", workItemId: "w1", title: DRAFT, localDate: "2026-12-28", startMinutes: 600, durationMinutes: 90 }],
  },
});

describe("booked time whose request changed", () => {
  it("shows why and frees the time from the row, with Undo", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    rpc.listInbox.mockImplementation(({ view }: { view: number }) => Promise.resolve({ items: view ? [] : [reviewItem()] }));
    const { container } = renderWithShell(<InboxPage />, { inboxTab: "all" });
    expect(await screen.findByText(tx(c.review.chip.withdrawn))).toBeTruthy();
    const row = container.querySelector('[data-row="review:si1"]') as HTMLElement;
    expect(within(row).queryByRole("button", { name: tx(c.action.today) })).toBeNull();
    fireEvent.click(within(row).getByRole("button", { name: tx(c.answer.review.release) }));
    await act(async () => { await vi.advanceTimersByTimeAsync(700); });
    await waitFor(() => expect(rpc.triageInboxItem).toHaveBeenCalledWith(expect.objectContaining({ ref: { kind: REVIEW, id: "si1" }, action: RELEASE })));
    fireEvent.click(await screen.findByRole("button", { name: tx(strings.observatory.common.undo) }));
    await waitFor(() => expect(rpc.undoTriage).toHaveBeenCalledWith({ undoToken: "t1" }));
    vi.useRealTimers();
  });

  it("answers on the card stack with its own keys and no swipe stamps", async () => {
    rpc.listInbox.mockImplementation(({ view }: { view: number }) => Promise.resolve({ items: view ? [] : [reviewItem()] }));
    renderWithShell(<InboxPage />, { inboxOneAtATime: true });
    await screen.findByText(MEAL);
    const acts = document.querySelector(".oat-acts") as HTMLElement;
    expect(within(acts).getAllByRole("button").map((b) => b.textContent)).toEqual([`${tx(c.answer.review.keep)}K`, `${tx(c.answer.review.release)}R`]);
    expect(document.querySelector(".ocard .stamp")).toBeNull();
    fireEvent.keyDown(document, { key: "k" });
    await waitFor(() => expect(rpc.triageInboxItem).toHaveBeenCalledWith(expect.objectContaining({ ref: { kind: REVIEW, id: "si1" }, action: KEEP })));
  });
});

describe("a Portfolio change the plan follows", () => {
  afterEach(() => { vi.useRealTimers(); });
  beforeEach(() => {
    rpc.listInbox.mockImplementation(({ view }: { view: number }) => Promise.resolve({ items: view ? [] : [changeItem()] }));
  });

  it("explains the change, lists what follows it, and accepts without Undo when promises answered", async () => {
    rpc.triageInboxItem.mockResolvedValue({ undoToken: "" });
    renderWithShell(<InboxDrawer id="change:seo|m1" closing={false} />);
    expect(await screen.findByText(tx(c.change.lead.changed, { name: "Portfolio", before: "Dec 30", after: "Dec 23" }))).toBeTruthy();
    expect(screen.getByText(tx(c.change.said, { name: "Portfolio", reason: "Client moved the launch" }))).toBeTruthy();
    expect(screen.getByText(PROMISE)).toBeTruthy();
    expect(screen.getByText(DRAFT)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: tx(c.answer.change.accept) }));
    await waitFor(() => expect(rpc.triageInboxItem).toHaveBeenCalledWith(expect.objectContaining({ ref: { kind: CHANGE, id: "seo|m1" }, action: ACCEPT })));
    expect(await screen.findByText(/promises keep this/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: tx(strings.observatory.common.undo) })).toBeNull();
  });

  it("moves a booked block only after the server checks the destination", async () => {
    // This fixture moves a deadline to December 23. That date must still
    // be in the future for the planner to use it as a scheduling bound.
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-12-18T12:00:00Z"));
    rpc.suggestSlots.mockResolvedValue({ suggestions: [{ slots: [{ localDate: "2026-12-21", startMinutes: 540 }] }] });
    rpc.previewInboxMove.mockResolvedValue({
      proposalId: "mp1", expectedScheduleRevision: 7n, feasible: true, reason: "", localDate: "2026-12-21", startMinutes: 540, durationMinutes: 90,
    });
    renderWithShell(<InboxDrawer id="change:seo|m1" closing={false} />);
    fireEvent.click(await screen.findByRole("button", { name: tx(c.action.move) }));
    await waitFor(() => expect(rpc.suggestSlots).toHaveBeenCalledWith(expect.objectContaining({ items: [{ durationMinutes: 90, notAfterDate: "2026-12-23" }] })));
    await waitFor(() => expect(rpc.previewInboxMove).toHaveBeenCalledWith({ ref: { kind: CHANGE, id: "seo|m1" }, allocationId: "a1", localDate: "2026-12-21", startMinutes: 540 }));
    const confirm = screen.getByRole<HTMLButtonElement>("button", { name: tx(c.move.confirm) });
    await waitFor(() => expect(confirm.disabled).toBe(false));
    fireEvent.click(confirm);
    await waitFor(() => expect(rpc.triageInboxItem).toHaveBeenCalledWith(expect.objectContaining({
      ref: { kind: CHANGE, id: "seo|m1" }, action: MOVE, proposalId: "mp1", expectedScheduleRevision: 7n,
    })));
  });

  it("does not offer a move the server reports as not fitting", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-12-29T12:00:00Z"));
    rpc.suggestSlots.mockResolvedValue({ suggestions: [{ slots: [] }] });
    rpc.previewInboxMove.mockResolvedValue({ proposalId: "", expectedScheduleRevision: 7n, feasible: false, reason: "Outside your hours", localDate: "2026-12-28", startMinutes: 600, durationMinutes: 90 });
    renderWithShell(<InboxDrawer id="change:seo|m1" closing={false} />);
    fireEvent.click(await screen.findByRole("button", { name: tx(c.action.move) }));
    expect(await screen.findByText(tx(c.move.blocked, { reason: "Outside your hours" }))).toBeTruthy();
    expect(rpc.suggestSlots).toHaveBeenCalledWith(expect.objectContaining({ items: [{ durationMinutes: 90, notAfterDate: "" }] }));
    expect(screen.getByRole<HTMLButtonElement>("button", { name: tx(c.move.confirm) }).disabled).toBe(true);
  });
});

describe("Portfolio's status (Settings > About)", () => {
  const sync = strings.observatory.portfolioSync;
  it("says when Portfolio's rows are from, in the workspace's time", async () => {
    const at = new Date("2026-12-11T14:39:00Z");
    rpc.listInbox.mockImplementation(() => Promise.resolve({ items: [], portfolio: { state: 2, observedAt: timestampFromDate(at) } }));
    renderWithShell(<PortfolioStatusRow />);
    const local = civilNow(at, ZONE);
    expect(await screen.findByText(tx(sync.stale, { when: `${monthDay(local.date)}, ${hm(local.minute)}` }))).toBeTruthy();
  });

  it("says it is up to date when Portfolio is current", async () => {
    rpc.listInbox.mockImplementation(() => Promise.resolve({ items: [], portfolio: { state: 1 } }));
    renderWithShell(<PortfolioStatusRow />);
    expect(await screen.findByText(tx(sync.current))).toBeTruthy();
  });
});
