import { cleanup, screen, waitFor } from "@testing-library/react";
import { CalendarFeedItemKind } from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";
import { PortfolioSyncState } from "@vrooli/proto-types/personal-planner/v1/shared/portfolio_pb";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../../consts/strings";
import { setLocale } from "../../../i18n";
import { formatDate } from "../../../i18n/format";
import { dayName } from "../../model/format";
import { toDate } from "../../model/time";
import { Rail } from "../../shell/Chrome";
import { DEFAULT_CALENDAR } from "../../state/preferences";
import { feedItem, renderCalendar, SOURCES, tx } from "./calendarTestKit";
import CalendarPage from "./CalendarPage";

const rpc = vi.hoisted(() => ({
  listCalendarSources: vi.fn(),
  listCalendarFeed: vi.fn(),
  listDayCapacity: vi.fn(),
  listWorkItems: vi.fn(),
  getProfile: vi.fn(),
}));
// Reads the page makes that these checks do not care about answer empty.
vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => new Proxy(rpc, { get: (target, name: string) => (name in target ? target[name as keyof typeof rpc] : () => Promise.resolve({})) }),
}));

/** Noon UTC on Friday 18 December is already 02:00 on Saturday the 19th on Kiritimati (UTC+14). */
const AT = new Date("2026-12-18T12:00:00Z");
const AHEAD = "Pacific/Kiritimati";

beforeEach(async () => {
  await setLocale("en");
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(AT);
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
  for (const fn of Object.values(rpc)) fn.mockReset();
  rpc.listCalendarSources.mockResolvedValue({ sources: SOURCES, colorTokens: [] });
  rpc.listCalendarFeed.mockResolvedValue({ items: [], timezone: AHEAD });
  rpc.listDayCapacity.mockResolvedValue({ days: [] });
  rpc.listWorkItems.mockResolvedValue({ workItems: [] });
});
afterEach(() => { cleanup(); vi.useRealTimers(); vi.unstubAllGlobals(); });

const narrow = (d: string) => formatDate(toDate(d), { weekday: "narrow" });

describe("CalendarPage follows the workspace profile", () => {
  it("starts the week grid and the mini month on Sunday, and takes today from the workspace zone", async () => {
    rpc.getProfile.mockResolvedValue({ profile: { timezone: AHEAD, weekStart: "sunday" } });
    renderCalendar(<CalendarPage />, { path: "/calendar", prefs: { calendar: { ...DEFAULT_CALENDAR, view: "month" } } });
    // Month header and mini month begin on Sunday 29 November.
    await waitFor(() => expect(document.querySelector(".month .mh")).toHaveTextContent(dayName("2026-11-29")));
    expect(document.querySelector(".minimonth .mm b")).toHaveTextContent(narrow("2026-11-29"));
    expect([...document.querySelectorAll(".minimonth .mm button")][0]).toHaveTextContent("29");
    // Today is the 19th there, not the browser's 18th.
    await waitFor(() => expect(document.querySelector(".minimonth .td")).toHaveTextContent("19"));
    expect(rpc.listCalendarFeed).toHaveBeenCalledWith(expect.objectContaining({ startLocalDate: "2026-11-29", endLocalDate: "2027-01-02" }));
  });

  it("keeps Portfolio's status off the calendar; Settings > About owns it", async () => {
    rpc.getProfile.mockResolvedValue({ profile: { timezone: "UTC", weekStart: "monday" } });
    rpc.listCalendarFeed.mockResolvedValue({ items: [], timezone: "UTC", portfolio: { state: PortfolioSyncState.UNAVAILABLE } });
    renderCalendar(<CalendarPage />, { path: "/calendar?day=2026-12-18" });
    await waitFor(() => expect(rpc.listCalendarFeed).toHaveBeenCalled());
    expect(screen.queryByText(tx(strings.observatory.portfolioSync.unavailable))).toBeNull();
  });

  it("keeps Monday weeks for a Monday profile", async () => {
    rpc.getProfile.mockResolvedValue({ profile: { timezone: "UTC", weekStart: "monday" } });
    renderCalendar(<CalendarPage />, { path: "/calendar?day=2026-12-18", prefs: { calendar: { ...DEFAULT_CALENDAR, view: "month" } } });
    await waitFor(() => expect(document.querySelector(".month .mh")).toHaveTextContent(dayName("2026-11-30")));
    expect([...document.querySelectorAll(".minimonth .mm button")][0]).toHaveTextContent("30");
  });
});

describe("CalendarPage and the rail clock agree for a US Eastern device", () => {
  const withDeviceZone = async (zone: string, run: () => Promise<void>) => {
    const previous = process.env.TZ;
    process.env.TZ = zone;
    try {
      await run();
    } finally {
      if (previous === undefined) delete process.env.TZ;
      else process.env.TZ = previous;
    }
  };

  it("puts the rail clock and the day-view now line at 12:00 UTC instead of 07:00 Eastern", async () => {
    await withDeviceZone("America/New_York", async () => {
      rpc.getProfile.mockResolvedValue({ profile: { timezone: "UTC", weekStart: "monday", reserveMinutes: 60, focusSessionMinutes: 45, revision: 2n } });
      renderCalendar(<><Rail inboxCount={0} /><CalendarPage /></>, { path: "/calendar?day=2026-12-18", prefs: { calendar: { ...DEFAULT_CALENDAR, view: "day" } } });
      const foot = document.querySelector(".rail .foot .nl") as HTMLElement;
      await waitFor(() => expect(foot).toHaveTextContent("Fri, Dec 18 · 12:00"));
      expect(foot).not.toHaveTextContent("07:00");
      // Day view: 12:00 is 720 minutes; the 07:00–21:00 range at 55 px/hour puts the now line at 275 px.
      await waitFor(() => expect(document.querySelector(".wnow")).toHaveStyle({ top: "275px" }));
    });
  });

  it("reopens a saved appointment at its selected civil time regardless of the device zone", async () => {
    await withDeviceZone("America/New_York", async () => {
      rpc.getProfile.mockResolvedValue({ profile: { timezone: "UTC", weekStart: "monday", reserveMinutes: 60, focusSessionMinutes: 45, revision: 2n } });
      rpc.listCalendarFeed.mockResolvedValue({
        items: [feedItem({
          id: "event:synthetic-appointment", kind: CalendarFeedItemKind.NATIVE_EVENT, sourceId: "planner.tasks", title: "Synthetic appointment",
          startLocalDate: "2026-12-18", endLocalDate: "2026-12-18", startMinute: 600, endMinute: 690,
        })],
        timezone: "UTC",
      });
      const options = { path: "/calendar?day=2026-12-18", prefs: { calendar: { ...DEFAULT_CALENDAR, view: "day" as const } } };
      const first = renderCalendar(<CalendarPage />, options);
      expect(await screen.findByText((_, el) => el?.tagName === "B" && el.textContent === "Synthetic appointment")).toBeInTheDocument();
      expect(document.querySelector(".wb small")).toHaveTextContent("10:00–11:30");
      first.unmount();
      renderCalendar(<CalendarPage />, options);
      expect(await screen.findByText((_, el) => el?.tagName === "B" && el.textContent === "Synthetic appointment")).toBeInTheDocument();
      expect(document.querySelector(".wb small")).toHaveTextContent("10:00–11:30");
    });
  });
});
