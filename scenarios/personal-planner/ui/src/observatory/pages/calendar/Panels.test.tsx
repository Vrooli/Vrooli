import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../../consts/strings";
import { setLocale } from "../../../i18n";
import { DEFAULT_CALENDAR, type Preferences } from "../../state/preferences";
import { NAMES, PrefsProbe, renderCalendar, SOURCES, tx } from "./calendarTestKit";
import { CalendarsPanel, DisplayPanel } from "./Panels";

const rpc = vi.hoisted(() => ({
  listCalendarSources: vi.fn(),
  updateCalendarSource: vi.fn(),
  listConnections: vi.fn(),
  listCalendarFeed: vi.fn(),
  listDayCapacity: vi.fn(),
  getProfile: vi.fn(),
}));

vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => rpc,
}));

const panel = strings.observatory.calendar.panel;
const display = panel.display;
let prefs: Preferences | null = null;
const cal = () => prefs?.calendar;

function renderPanel(View: typeof CalendarsPanel, calendar: Partial<Preferences["calendar"]> = {}) {
  const onClose = vi.fn();
  renderCalendar(<><View onClose={onClose} /><PrefsProbe onPrefs={(p) => { prefs = p; }} /></>, { prefs: { calendar: { ...DEFAULT_CALENDAR, ...calendar } } });
  return onClose;
}

beforeEach(async () => {
  await setLocale("en");
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
  for (const fn of Object.values(rpc)) fn.mockReset();
  rpc.listCalendarSources.mockResolvedValue({ sources: SOURCES, colorTokens: ["tasks", "work", "family"] });
  rpc.listConnections.mockResolvedValue({ connections: [] });
  rpc.listCalendarFeed.mockResolvedValue({ items: [], timezone: "UTC" });
  rpc.listDayCapacity.mockResolvedValue({ days: [] });
  rpc.getProfile.mockResolvedValue({ profile: { timezone: "UTC", weekStart: "monday" } });
  prefs = null;
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

describe("CalendarsPanel", () => {
  it("changes the lens and leaves the saved view", async () => {
    renderPanel(CalendarsPanel, { savedView: "everything" });
    const lens = screen.getByRole("radiogroup", { name: tx(panel.show) });
    fireEvent.click(within(lens).getByRole("radio", { name: tx(panel.lens.fyi) }));
    await waitFor(() => expect(cal()?.lens).toBe("fyi"));
    expect(cal()?.savedView).toBeNull();
    expect(screen.getByText(tx(panel.saved)).closest(".saved")).toHaveClass("show");
  });

  it("hides one source with its switch and shows only one with “only”; locked sources have neither", async () => {
    renderPanel(CalendarsPanel);
    fireEvent.click(await screen.findByRole("switch", { name: tx(panel.showSource, { name: NAMES.work }) }));
    await waitFor(() => expect(cal()?.hidden).toEqual(["calendar:c1:work"]));
    const family = screen.getByText(NAMES.family).closest(".srow");
    if (!(family instanceof HTMLElement)) throw new Error("no Family row");
    fireEvent.click(within(family).getByRole("button", { name: tx(panel.only) }));
    await waitFor(() => expect(cal()?.hidden).toEqual(["planner.routines", "calendar:c1:work"]));
    const machine = screen.getByText(NAMES.machine).closest(".srow");
    if (!(machine instanceof HTMLElement)) throw new Error("no machine row");
    expect(within(machine).queryByRole("switch")).toBeNull();
    expect(within(machine).getByText(tx(panel.always))).toBeInTheDocument();
  });

  it("saves the current filter as “My view 1” and selects it", async () => {
    renderPanel(CalendarsPanel, { lens: "me", hidden: ["calendar:c1:family"] });
    fireEvent.click(screen.getByRole("button", { name: tx(panel.saveView) }));
    await waitFor(() => expect(cal()?.views).toHaveLength(1));
    const [view] = cal()?.views ?? [];
    expect(view).toMatchObject({ name: "My view 1", lens: "me", hidden: ["calendar:c1:family"] });
    expect(cal()?.savedView).toBe(view?.id);
    expect(screen.getByRole("button", { name: view?.name })).toHaveClass("on");
  });

  it("switches a source's kind on the server", async () => {
    rpc.updateCalendarSource.mockResolvedValue({ source: SOURCES[2] });
    renderPanel(CalendarsPanel);
    const work = (await screen.findByText(NAMES.work)).closest(".srow");
    if (!(work instanceof HTMLElement)) throw new Error("no Work row");
    fireEvent.click(within(work).getByRole("button", { name: tx(panel.kindMe) }));
    await waitFor(() => expect(rpc.updateCalendarSource).toHaveBeenCalledWith(expect.objectContaining({ id: "calendar:c1:work", kind: 2 })));
  });
});

describe("DisplayPanel", () => {
  it("changes density, hours and FYI display, and Reset keeps saved views", async () => {
    const views = [{ id: "v1", name: "Work", lens: "all" as const, hidden: [], fyi: "lane" as const }];
    renderPanel(DisplayPanel, { views });
    fireEvent.click(within(screen.getByRole("radiogroup", { name: tx(display.density) })).getByRole("radio", { name: tx(display.compact) }));
    fireEvent.click(within(screen.getByRole("radiogroup", { name: tx(display.hours) })).getByRole("radio", { name: tx(display.full) }));
    fireEvent.click(within(screen.getByRole("radiogroup", { name: tx(display.fyi) })).getByRole("radio", { name: tx(display.blocks) }));
    fireEvent.click(screen.getByRole("switch", { name: tx(display.weekends) }));
    await waitFor(() => expect(cal()).toMatchObject({ density: "compact", hours: "full", fyi: "blocks", weekends: !DEFAULT_CALENDAR.weekends }));
    fireEvent.click(screen.getByRole("button", { name: tx(display.reset) }));
    await waitFor(() => expect(cal()).toEqual({ ...DEFAULT_CALENDAR, views }));
    const monday = new Intl.DateTimeFormat("en", { weekday: "long" }).format(new Date(2026, 11, 14));
    expect(await screen.findByText(monday)).toBeInTheDocument();
  });
});
