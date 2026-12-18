import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { create } from "@bufbuild/protobuf";
import { CommitmentSchema } from "@vrooli/proto-types/personal-planner/v1/commitments/commitments_pb";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { CalendarMonth } from "./CalendarMonth";
import { strings } from "../consts/strings";
import { expectNoA11yViolations, renderWithProviders } from "../test-utils";
import { i18n, setLocale } from "../i18n";

const api = vi.hoisted(() => ({
  fetchCalendarEvents: vi.fn(),
  fetchAllocations: vi.fn(),
  fetchCalendarEvent: vi.fn(),
  createCalendarEvent: vi.fn(),
  updateCalendarEvent: vi.fn(),
  lookupCalendarEventByIdempotencyKey: vi.fn(),
  refreshPortfolioSchedule: vi.fn(),
}));
vi.mock("../api/calendar", async (importOriginal) => ({
  ...await importOriginal<typeof import("../api/calendar")>(),
  ...api,
}));
vi.mock("../api/portfolioRead", () => ({ refreshPortfolioSchedule: api.refreshPortfolioSchedule }));

function renderMonth() {
  return renderWithProviders(<CalendarMonth workspaceDate="2026-10-15" timezone="America/New_York" />);
}

// The fixtures are October and November 2026 events; pin the month the
// calendar opens on so the suite does not depend on the wall clock. Only Date
// is faked, so user-event and React Query timers keep running.
beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(new Date("2026-10-15T12:00:00-04:00"));
  api.fetchAllocations.mockResolvedValue({ allocations: [] });
  api.refreshPortfolioSchedule.mockResolvedValue({
    observation: { state: "fresh", freshness: "fresh", availability: "available", completeness: "complete" },
    lastGood: null,
    current: { version: 2, timezone: "America/New_York", completeness: "complete", events: [], roadmap: [] },
  });
});

afterEach(() => { vi.useRealTimers(); vi.clearAllMocks(); vi.unstubAllGlobals(); });

describe("CalendarMonth", () => {
  it("shows portfolio schedule records on calendar dates without creating timed events", async () => {
    await setLocale("en");
    api.fetchCalendarEvents.mockResolvedValue([]);
    api.refreshPortfolioSchedule.mockResolvedValue({
      observation: { state: "partial", freshness: "fresh", availability: "available", completeness: "partial" },
      lastGood: null,
      current: {
        version: 1,
        timezone: "America/New_York",
        completeness: "partial",
        events: [{
          id: "schedule-seo-review", at: "2026-10-14T10:00:00-04:00", channel: "seo", kind: "seo",
          title: "Map public URLs to search intent", status: "open", timeMeaning: "unspecified",
          source: { id: "seo-optimizer" }, operator_action: "Review the search intent map",
        }],
        roadmap: [],
      },
    });
    renderMonth();
    const marker = await screen.findByTestId("calendar-source-schedule-item");
    expect(marker).toHaveTextContent("Portfolio schedule item · seo");
    expect(marker).toHaveTextContent("Oct 14, 2026");
    expect(marker).toHaveTextContent("Time meaning is unspecified · no calendar time is reserved");
    expect(marker).toHaveAttribute("data-time-meaning", "unspecified");
    expect(marker).not.toHaveClass("busy");
    expect(within(screen.getByRole("region", { name: /October 14$/ })).getByTestId("calendar-source-schedule-item")).toBe(marker);
    expect(screen.queryByTestId("calendar-timed-event")).not.toBeInTheDocument();
    await expectNoA11yViolations(screen.getByTestId("calendar-month-grid"));
  });

  it("places an active promise on its calendar date without reserving time", async () => {
    await setLocale("en");
    api.fetchCalendarEvents.mockResolvedValue([]);
    const commitment = create(CommitmentSchema, {
      id: "commitment-october", result: "Send the approved plan", promisedBoundary: "2026-10-08",
      timezone: "America/New_York", state: "active", revision: 1n, acknowledgmentStatus: "unknown",
      definitionOfDone: "Email the final plan.",
    });
    renderWithProviders(<CalendarMonth workspaceDate="2026-10-15" timezone="America/New_York" commitments={[commitment]} />);

    const marker = await screen.findByTestId("calendar-commitment-deadline");
    expect(marker).toHaveTextContent("Send the approved plan");
    expect(marker).toHaveTextContent("Due Oct 8, 2026");
    expect(marker).toHaveTextContent("Promised boundary · does not reserve calendar time");
    expect(marker.closest(".calendar-day")).toHaveAttribute("aria-label", "Thursday, October 8");
    expect(screen.queryByTestId("calendar-empty-state")).not.toBeInTheDocument();
  });

  it("shows accepted timed and date-assigned Planner work beside deadlines and opens its allocation editor", async () => {
    api.fetchCalendarEvents.mockResolvedValue([]);
    const timed = {
      id: "allocation-timed", workItemId: "work-1", title: "Draft the brief", sourceLabel: "Content Desk",
      localDate: "2026-10-04", startMinutes: 16 * 60, durationMinutes: 60, state: "accepted", dated: false,
      setupMinutes: 0, revision: 2n, carriedFromId: "", parentAllocationId: "", workCompleted: false, locked: true,
    };
    const dayAssignment = {
      id: "allocation-dated", workItemId: "work-2", title: "Review the campaign", sourceLabel: "SEO Optimizer",
      localDate: "2026-10-04", startMinutes: 0, durationMinutes: 45, state: "accepted", dated: true,
      setupMinutes: 0, revision: 1n, carriedFromId: "", parentAllocationId: "", workCompleted: true, locked: false,
    };
    api.fetchAllocations.mockResolvedValue({ allocations: [timed, dayAssignment] });
    const onEditAllocation = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<CalendarMonth workspaceDate="2026-10-15" timezone="America/New_York" onEditAllocation={onEditAllocation} />);

    const cards = await screen.findAllByTestId("calendar-allocation");
    const timedCard = cards[0]!;
    const datedCard = cards[1]!;
    expect(cards).toHaveLength(2);
    expect(timedCard).toHaveTextContent("Draft the brief");
    expect(timedCard).toHaveTextContent("16:00");
    expect(datedCard).toHaveTextContent("Review the campaign");
    expect(datedCard).toHaveAttribute("data-dated", "true");
    expect(datedCard).toHaveTextContent(strings.planRanges.dateOnly);
    expect(datedCard.style.getPropertyValue("--calendar-category-hue")).not.toBe(timedCard.style.getPropertyValue("--calendar-category-hue"));
    expect(screen.queryByTestId("calendar-empty-state")).not.toBeInTheDocument();

    await user.click(timedCard);
    expect(onEditAllocation).toHaveBeenCalledWith(timed);
  });

  it("shows explicit date-only owner deadlines in the calendar without reserving time", async () => {
    await setLocale("en");
    api.fetchCalendarEvents.mockResolvedValue([]);
    api.refreshPortfolioSchedule.mockResolvedValue({
      observation: { state: "fresh", freshness: "fresh", availability: "available", completeness: "complete" },
      lastGood: {
        version: 2,
        timezone: "America/New_York",
        events: [],
        roadmap: [],
        ownerWork: {
          contract: "portfolio.owner-work",
          version: 1,
          availability: "available",
          completeness: "complete",
          sourceStates: [],
          items: [{
            id: "content-desk:intent-7", sourceId: "content-desk", sourceItemId: "intent-7", revision: 4,
            sourceFreshness: "fresh", sourceCompleteness: "complete", ownerLifecycle: "open",
            workIntent: { semanticType: "review", status: "open" },
            eventTime: { value: "2026-10-04", meaning: "wanted-by", precision: "date", timeZone: "America/New_York" },
            ownerRoute: "http://127.0.0.1:21700/content?workIntentId=intent-7", ownerRouteState: "available",
            ownerMetadata: { draftId: "draft-7", completionMeaning: "reviewed", observedAt: "2026-10-03T09:00:00Z", privacyClass: "internal_project_metadata" },
            provider: { state: "not-scheduled" },
            acceptedAllocation: { state: "not-represented-by-source" }, outcome: { state: "not-recorded" },
            effort: { state: "known", minutes: 45 }, dependencies: { state: "known", items: ["research-4"] },
          }, {
            id: "seo-optimizer:keyword-review", sourceId: "seo-optimizer", sourceItemId: "keyword-review", revision: 2,
            sourceFreshness: "stale", sourceCompleteness: "partial", ownerLifecycle: "open",
            workIntent: { semanticType: "review", status: "open" },
            eventTime: { value: "2026-10-04", meaning: "wanted-by", precision: "date", timeZone: "America/New_York" },
            ownerRoute: "/seo/review", provider: { state: "not-scheduled" },
            acceptedAllocation: { state: "not-represented-by-source" }, outcome: { state: "not-recorded" },
            effort: { state: "unknown" }, dependencies: { state: "unknown" },
          }, {
            id: "content-desk/unspecified", sourceId: "content-desk", sourceItemId: "unspecified", revision: 1,
            sourceFreshness: "fresh", sourceCompleteness: "complete", ownerLifecycle: "open",
            workIntent: { semanticType: "work", status: "open" },
            eventTime: { value: "2026-10-05T10:00:00-04:00", meaning: "unspecified", precision: "instant", timeZone: "America/New_York" },
            ownerRoute: "/content", provider: { state: "not-scheduled" },
            acceptedAllocation: { state: "not-represented-by-source" }, outcome: { state: "not-recorded" },
          }],
        },
      },
      current: null,
    });

    renderMonth();
    const renderedDeadlines = await screen.findAllByTestId("calendar-source-deadline");
    const firstDeadline = renderedDeadlines[0]!;
    expect(firstDeadline).toHaveTextContent("Deadline · content-desk / review");
    expect(firstDeadline).toHaveTextContent("reviewed");
    expect(firstDeadline).toHaveTextContent("Due date · does not reserve time");
    expect(firstDeadline).toHaveAttribute("data-overdue", "true");
    expect(firstDeadline).toHaveTextContent("Overdue");
    expect(firstDeadline).not.toHaveClass("busy");
    expect(screen.queryByText(/unspecified/)).not.toBeInTheDocument();
    expect(screen.queryByTestId("calendar-empty-state")).not.toBeInTheDocument();

    await userEvent.setup().click(within(firstDeadline).getByText("Work details"));
    expect(firstDeadline).toHaveTextContent("Source effort: 45 minutes");
    expect(firstDeadline).toHaveTextContent("Source dependencies: research-4");
    expect(within(firstDeadline).getByRole("link", { name: "Open owner item" })).toHaveAttribute(
      "href", "http://127.0.0.1:21700/content?workIntentId=intent-7",
    );
    const dueDay = screen.getByRole("region", { name: /October 4$/ });
    expect(within(dueDay).getAllByTestId("calendar-source-deadline")).toHaveLength(2);
    const staleUnknownDeadline = within(dueDay).getAllByTestId("calendar-source-deadline")[1]!;
    expect(staleUnknownDeadline.style.getPropertyValue("--calendar-category-hue")).not.toBe(firstDeadline.style.getPropertyValue("--calendar-category-hue"));
    await userEvent.setup().click(within(staleUnknownDeadline).getByText("Work details"));
    expect(staleUnknownDeadline).toHaveTextContent("Estimated effort: unknown");
    expect(staleUnknownDeadline).toHaveTextContent("Dependencies: unknown");
    expect(staleUnknownDeadline).toHaveTextContent("Deadline · seo-optimizer / review");
    expect(staleUnknownDeadline).toHaveTextContent("review · keyword-review");
    expect(within(staleUnknownDeadline).queryByRole("link")).not.toBeInTheDocument();
  });

  it("marks owner-work from a stale last-good schedule as stale in the date grid", async () => {
    await setLocale("en");
    api.fetchCalendarEvents.mockResolvedValue([]);
    api.refreshPortfolioSchedule.mockResolvedValue({
      observation: { state: "unavailable", freshness: "stale", availability: "unavailable", completeness: "unknown" },
      lastGoodFreshness: "stale",
      lastGood: {
        version: 2,
        timezone: "America/New_York",
        events: [],
        roadmap: [],
        ownerWork: {
          contract: "portfolio.owner-work",
          version: 1,
          availability: "available",
          completeness: "complete",
          sourceStates: [],
          items: [{
            id: "content-desk:intent-7", sourceId: "content-desk", sourceItemId: "intent-7", revision: 4,
            sourceFreshness: "fresh", sourceCompleteness: "complete", ownerLifecycle: "open",
            workIntent: { semanticType: "review", status: "open" },
            eventTime: { value: "2026-10-04", meaning: "wanted-by", precision: "date", timeZone: "America/New_York" },
            ownerRoute: "/content?workIntentId=intent-7", ownerRouteState: "unavailable",
            ownerMetadata: { privacyClass: "internal_project_metadata", completionMeaning: "reviewed" },
            provider: { state: "not-scheduled" },
            acceptedAllocation: { state: "not-represented-by-source" }, outcome: { state: "not-recorded" },
            effort: { state: "unknown" }, dependencies: { state: "unknown" },
          }],
        },
      },
      current: null,
    });

    renderMonth();
    const marker = await screen.findByTestId("calendar-source-deadline");
    await userEvent.setup().click(within(marker).getByText("Work details"));

    expect(marker).toHaveTextContent("Source freshness stale · completeness complete");
    expect(marker).toHaveTextContent("Source item intent-7 · revision 4");
    expect(within(marker).queryByRole("link")).not.toBeInTheDocument();
  });

  it("preserves an explicit linked month and returns Today to the workspace month", async () => {
    api.fetchCalendarEvents.mockResolvedValue([]);
    const user = userEvent.setup();
    renderWithProviders(<CalendarMonth workspaceDate="2026-12-01" timezone="Pacific/Kiritimati" initialDate="2027-01-19" />);
    expect(await screen.findByRole("heading", { name: "January 2027" })).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Today" }));
    expect(screen.getByRole("heading", { name: "December 2026" })).toBeVisible();
    await user.click(screen.getByRole("button", { name: /Add event on .*December 1$/ }));
    expect(screen.getByLabelText("Event start date")).toHaveValue("2026-12-01");
    expect(screen.getByLabelText("Exclusive event end date")).toHaveValue("2026-12-02");
    expect(screen.getByLabelText("Event timezone")).toHaveValue("Pacific/Kiritimati");
  });

  it("shows loading and error states while keeping navigation available", async () => {
    api.fetchCalendarEvents.mockRejectedValue(new Error("offline"));
    renderMonth();
    await screen.findByRole("alert");
    expect(screen.getByText(/Events for this month are unavailable/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Previous month" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Today" })).toBeEnabled();
  });

  it("keeps an empty month grid visible and navigates with keyboard controls", async () => {
    await setLocale("en");
    api.fetchCalendarEvents.mockResolvedValue([]);
    const user = userEvent.setup();
    renderMonth();
    await screen.findByLabelText(/dates$/);
    const grid = screen.getByLabelText(/dates$/);
    expect(within(grid).getAllByRole("region").length).toBeGreaterThanOrEqual(28);
    expect(await screen.findByTestId("calendar-empty-state")).toHaveTextContent("No events this month. The date grid stays open so you can add one.");

    screen.getByRole("button", { name: "Next month" }).focus();
    await user.keyboard("{Enter}");
    await waitFor(() => expect(api.fetchCalendarEvents).toHaveBeenCalledTimes(2));
    expect(api.fetchCalendarEvents.mock.calls[0]).not.toEqual(api.fetchCalendarEvents.mock.calls[1]);
    expect(screen.getByLabelText(/dates$/)).toBeInTheDocument();
  });

  it("labels an empty partial Portfolio month as incomplete and keeps add available", async () => {
    await setLocale("en");
    api.fetchCalendarEvents.mockResolvedValue([]);
    api.refreshPortfolioSchedule.mockResolvedValue({
      observation: { state: "partial", freshness: "fresh", availability: "available", completeness: "partial" },
      lastGood: null,
      current: { version: 2, timezone: "America/New_York", completeness: "partial", events: [], roadmap: [] },
    });
    renderMonth();

    expect(await screen.findByTestId("calendar-empty-state")).toHaveTextContent("other work may be missing");
    expect(screen.getByTestId("calendar-add-first-in-month")).toBeEnabled();
    expect(screen.getByLabelText(/dates$/)).toBeInTheDocument();
    await expectNoA11yViolations(screen.getByTestId("calendar-month-grid"));
  });

  it("does not present an unavailable empty Portfolio source as a complete schedule", async () => {
    await setLocale("en");
    api.fetchCalendarEvents.mockResolvedValue([]);
    api.refreshPortfolioSchedule.mockResolvedValue({
      observation: { state: "unavailable", freshness: "unknown", availability: "unavailable", completeness: "unknown" },
      lastGood: null,
      current: null,
    });
    renderMonth();

    expect(await screen.findByTestId("calendar-empty-state")).toHaveTextContent("Portfolio is unavailable");
    expect(screen.getByTestId("calendar-empty-state")).toHaveTextContent("no saved schedule");
    expect(screen.getByTestId("calendar-add-first-in-month")).toBeEnabled();
  });

  it("keeps an unknown or legacy empty Portfolio observation distinct from a complete snapshot", async () => {
    await setLocale("en");
    api.fetchCalendarEvents.mockResolvedValue([]);
    api.refreshPortfolioSchedule.mockResolvedValue({
      observation: { state: "legacy", freshness: "unknown", availability: "available", completeness: "unknown" },
      lastGood: null,
      current: null,
    });
    renderMonth();

    expect(await screen.findByTestId("calendar-empty-state")).toHaveTextContent("no confirmed complete schedule");
    expect(screen.getByTestId("calendar-add-first-in-month")).toBeEnabled();
  });

  it("identifies an empty last-good Portfolio month as saved when its source is stale", async () => {
    await setLocale("en");
    api.fetchCalendarEvents.mockResolvedValue([]);
    api.refreshPortfolioSchedule.mockResolvedValue({
      observation: { state: "unavailable", freshness: "unknown", availability: "unavailable", completeness: "unknown" },
      lastGood: { version: 2, timezone: "America/New_York", completeness: "complete", events: [], roadmap: [] },
      current: null,
    });
    renderMonth();

    expect(await screen.findByTestId("calendar-empty-state")).toHaveTextContent("saved schedule");
    expect(screen.getByTestId("calendar-empty-state")).toHaveTextContent("current source state is shown above");
  });

  it("labels a cached fresh-empty schedule as saved after a background refetch fails", async () => {
    await setLocale("en");
    api.fetchCalendarEvents.mockResolvedValue([]);
    api.refreshPortfolioSchedule
      .mockResolvedValueOnce({
        observation: { state: "fresh", checkedAt: "2026-10-15T12:00:00Z", freshness: "fresh", availability: "available", completeness: "complete" },
        lastGood: { version: 2, revision: "cached-empty-r1", observedAt: "2026-10-15T11:00:00Z", availability: "available", completeness: "complete", timezone: "America/New_York", events: [], roadmap: [] },
        current: null,
      })
      .mockRejectedValueOnce(new Error("synthetic background transport outage"));

    const { queryClient } = renderWithProviders(<CalendarMonth workspaceDate="2026-10-15" timezone="America/New_York" />);
    expect(await screen.findByTestId("calendar-empty-state")).toHaveTextContent("No events this month");

    await act(async () => {
      await queryClient.refetchQueries({ queryKey: ["portfolio-schedule"] });
    });

    expect(api.refreshPortfolioSchedule).toHaveBeenCalledTimes(2);
    await waitFor(() => expect(screen.getByText(i18n.t(strings.portfolioCalendar.sourceUnavailable))).toBeInTheDocument());
    expect(screen.getByTestId("calendar-empty-state")).toHaveTextContent("saved schedule");
    expect(screen.getByTestId("calendar-add-first-in-month")).toBeEnabled();
    expect(screen.getByTestId("calendar-month-grid")).toBeInTheDocument();
  });

  it("supports canceling a populated all-day draft after editing every event detail", async () => {
    api.fetchCalendarEvents.mockResolvedValue([]);
    const user = userEvent.setup();
    renderMonth();
    await user.click(screen.getByRole("button", { name: "Previous month" }));
    await user.click(screen.getByRole("button", { name: "Today" }));
    fireEvent.click(await screen.findByRole("button", { name: /Add event on .*October 4$/ }));
    await user.type(screen.getByRole("textbox", { name: "Event title" }), "Draft details");
    await user.type(screen.getByRole("textbox", { name: "Context subject" }), "family awareness");
    await user.click(screen.getByRole("button", { name: "Event availability" }));
    await user.click(screen.getByRole("option", { name: "Free — awareness only" }));
    await user.clear(screen.getByLabelText("Timezone"));
    await user.type(screen.getByLabelText("Timezone"), "America/New_York");
    fireEvent.change(screen.getByLabelText("Event start date"), { target: { value: "2026-10-04" } });
    fireEvent.change(screen.getByLabelText("Exclusive event end date"), { target: { value: "2026-10-07" } });
    await user.type(screen.getByLabelText("Event notes"), "Private synthetic context");
    await user.click(screen.getByTestId("calendar-event-all-day"));
    expect(screen.getByLabelText("Event start instant")).toBeInTheDocument();
    expect(screen.queryByLabelText("Event start date")).not.toBeInTheDocument();
    await user.click(screen.getByTestId("calendar-event-all-day"));
    expect(screen.getByLabelText("Event start date")).toHaveValue("");
    await user.click(screen.getByRole("button", { name: "Close" }));
    expect(screen.queryByTestId("calendar-event-editor")).not.toBeInTheDocument();
  });

  it("creates a date-only event with an exclusive end and reports its durable identity", async () => {
    const event = { id: "synthetic-event-1", title: "Synthetic trip", subject: "owner", notes: "", availability: "busy", timezone: "America/New_York", all_day: true, start_date: "2026-10-04", end_date_exclusive: "2026-10-07", start_at: "", end_at: "", revision: 1 };
    api.fetchCalendarEvents.mockResolvedValue([]);
    api.createCalendarEvent.mockResolvedValue(event);
    const user = userEvent.setup();
    renderMonth();
    const add = await screen.findByRole("button", { name: /Add event on .*October 4/ });
    fireEvent.click(add);
    await user.type(screen.getByRole("textbox", { name: "Event title" }), "Synthetic trip");
    await user.type(screen.getByRole("textbox", { name: "Context subject" }), "owner");
    fireEvent.change(screen.getByLabelText("Event start date"), { target: { value: "2026-10-04" } });
    fireEvent.change(screen.getByLabelText("Exclusive event end date"), { target: { value: "2026-10-07" } });
    await user.click(screen.getByRole("button", { name: "Create event" }));
    await screen.findByText("Saved Synthetic trip as event synthetic-event-1, revision 1.");
    expect(api.createCalendarEvent).toHaveBeenCalledWith(expect.objectContaining({ start_date: "2026-10-04", end_date_exclusive: "2026-10-07", all_day: true }), expect.any(String));
  });

  it("keeps an all-day event and its accessible label on the same civil date when the viewer travels", async () => {
    const event = { id: "civil-trip", title: "One-day visit", subject: "", notes: "", availability: "busy", timezone: "America/New_York", all_day: true, start_date: "2026-11-01", end_date_exclusive: "2026-11-02", start_at: "", end_at: "", revision: 1 };
    const DateTimeFormat = Intl.DateTimeFormat;
    for (const viewerZone of ["Pacific/Honolulu", "Pacific/Kiritimati"]) {
      // Preserve the component's explicit zones and simulate the viewer's
      // platform default wherever a formatter omits its timezone.
      vi.spyOn(Intl, "DateTimeFormat").mockImplementation(function(locales, options) {
        return new DateTimeFormat(locales, { timeZone: viewerZone, ...options });
      });
      try {
        api.fetchCalendarEvents.mockResolvedValue([event]);
        const { unmount } = renderMonth();
        fireEvent.click(await screen.findByRole("button", { name: "Next month" }));
        const first = screen.getByRole("region", { name: /November 1$/ });
        const exclusiveEnd = screen.getByRole("region", { name: /November 2$/ });
        expect(await within(first).findByRole("button", { name: /Edit One-day visit/ })).toBeInTheDocument();
        expect(within(exclusiveEnd).queryByRole("button", { name: /One-day visit/ })).not.toBeInTheDocument();
        expect(first.querySelector("time")).toHaveAttribute("datetime", "2026-11-01");
        unmount();
      } finally {
        vi.restoreAllMocks();
      }
    }
  });

  it("keeps an owner-rejected create draft editable without uncertain-save recovery", async () => {
    api.fetchCalendarEvents.mockResolvedValue([]);
    api.createCalendarEvent.mockRejectedValue(Object.assign(new Error("verified calendar event owner required"), { status: 401, code: "unauthenticated" }));
    const user = userEvent.setup();
    renderMonth();
    fireEvent.click(await screen.findByRole("button", { name: /Add event on .*October 4$/ }));
    const title = screen.getByRole("textbox", { name: "Event title" });
    await user.type(title, "Keep editable");
    await user.click(screen.getByRole("button", { name: "Create event" }));
    expect(await screen.findByText(strings.workspaceAccess.calendarWorkspace)).toBeInTheDocument();
    expect(title).toHaveValue("Keep editable");
    expect(title).toBeEnabled();
    expect(screen.getByRole("button", { name: "Create event" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Check save status" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Retry same event" })).not.toBeInTheDocument();
  });

  it("creates with a collision-resistant fallback key when randomUUID is unavailable", async () => {
    vi.stubGlobal("crypto", {});
    api.fetchCalendarEvents.mockResolvedValue([]);
    api.createCalendarEvent.mockResolvedValue({ id: "fallback-key-event", title: "Fallback", subject: "owner", notes: "", availability: "busy", timezone: "America/New_York", all_day: true, start_date: "2026-10-04", end_date_exclusive: "2026-10-05", start_at: "", end_at: "", revision: 1 });
    const user = userEvent.setup();
    renderMonth();
    await user.click(await screen.findByRole("button", { name: /Add event on .*October 4$/ }));
    await user.type(screen.getByRole("textbox", { name: "Event title" }), "Fallback");
    await user.click(screen.getByRole("button", { name: "Create event" }));
    await screen.findByText("Saved Fallback as event fallback-key-event, revision 1.");
    expect(api.createCalendarEvent.mock.calls[0]?.[1]).toMatch(/^calendar-\d+-[0-9a-f]+$/);
  });

  it("renders a New York DST-fold timed event on its civil date and edits by revision", async () => {
    const event = { id: "timed-fold-1", title: "DST fold", subject: "owner", notes: "Keep both offsets", availability: "free", timezone: "America/New_York", all_day: false, start_date: "", end_date_exclusive: "", start_at: "2026-11-01T01:30:00-04:00", end_at: "2026-11-01T01:30:00-05:00", revision: 1 };
    api.fetchCalendarEvents.mockResolvedValue([event]);
    api.fetchCalendarEvent.mockResolvedValue(event);
    api.updateCalendarEvent.mockResolvedValue({ ...event, title: "DST fold revised", revision: 2 });
    const user = userEvent.setup();
    renderMonth();
    await user.click(screen.getByRole("button", { name: "Next month" }));
    const rendered = await screen.findByRole("button", { name: /Edit DST fold, event timed-fold-1/ });
    expect(rendered).toHaveAttribute("data-testid", "calendar-timed-event");
    expect(rendered).toHaveAttribute("data-event-title", "DST fold");
    await user.click(rendered);
    expect(await screen.findByLabelText("Event start instant")).toHaveValue("2026-11-01T01:30:00-04:00");
    expect(screen.getByLabelText("Event end instant")).toHaveValue("2026-11-01T01:30:00-05:00");
    await user.clear(screen.getByRole("textbox", { name: "Event title" }));
    await user.type(screen.getByRole("textbox", { name: "Event title" }), "DST fold revised");
    await user.click(screen.getByRole("button", { name: "Save event" }));
    await screen.findByText("Updated DST fold revised to revision 2.");
    expect(api.updateCalendarEvent).toHaveBeenCalledWith("timed-fold-1", expect.objectContaining({ all_day: false, start_at: event.start_at, end_at: event.end_at }), 1);
  });

  it("keeps an edit draft visible when the expected revision conflicts", async () => {
    const event = { id: "event-conflict", title: "Original", subject: "owner", notes: "", availability: "busy", timezone: "America/New_York", all_day: true, start_date: "2026-10-04", end_date_exclusive: "2026-10-05", start_at: "", end_at: "", revision: 3 };
    api.fetchCalendarEvents.mockResolvedValue([event]);
    api.fetchCalendarEvent.mockResolvedValue(event);
    api.updateCalendarEvent.mockRejectedValue(new Error("revision conflict"));
    const user = userEvent.setup();
    renderMonth();
    await user.click(await screen.findByRole("button", { name: /Edit Original, event event-conflict/ }));
    const title = await screen.findByRole("textbox", { name: "Event title" });
    await user.clear(title);
    await user.type(title, "My draft");
    await user.click(screen.getByRole("button", { name: "Save event" }));
    expect(await screen.findByRole("status")).toHaveTextContent(/changed elsewhere/);
    expect(title).toHaveValue("My draft");
  });

  it("checks an uncertain create by idempotency key before allowing retry", async () => {
    api.fetchCalendarEvents.mockResolvedValue([]);
    api.lookupCalendarEventByIdempotencyKey.mockResolvedValue(null);
    const saved = { id: "saved-after-retry", title: "Synthetic retry", subject: "owner", notes: "", availability: "busy", timezone: "America/New_York", all_day: true, start_date: "2026-10-04", end_date_exclusive: "2026-10-05", start_at: "", end_at: "", revision: 1 };
    api.createCalendarEvent.mockRejectedValueOnce(new Error("network lost")).mockResolvedValueOnce(saved);
    const user = userEvent.setup();
    renderMonth();
    fireEvent.click(await screen.findByRole("button", { name: /Add event on .*October 4$/ }));
    await user.type(screen.getByRole("textbox", { name: "Event title" }), "Synthetic retry");
    await user.click(screen.getByRole("button", { name: "Create event" }));
    await screen.findByRole("button", { name: "Check save status" });
    const firstKey = api.createCalendarEvent.mock.calls[0]?.[1];
    expect(firstKey).toEqual(expect.any(String));
    await user.click(screen.getByRole("button", { name: "Check save status" }));
    await screen.findByText(/No event exists for this key yet/);
    await user.click(screen.getByRole("button", { name: "Retry same event" }));
    await waitFor(() => expect(api.createCalendarEvent).toHaveBeenCalledTimes(2));
    expect(api.lookupCalendarEventByIdempotencyKey).toHaveBeenCalledWith(firstKey);
    await screen.findByText("Saved Synthetic retry as event saved-after-retry, revision 1.");
    expect(api.createCalendarEvent).toHaveBeenNthCalledWith(2, expect.objectContaining({ title: "Synthetic retry" }), firstKey);
  });

  it("recovers a create that succeeded before its response was lost", async () => {
    const saved = { id: "saved-after-timeout", title: "Recovered", subject: "family awareness", notes: "", availability: "free", timezone: "America/New_York", all_day: true, start_date: "2026-10-04", end_date_exclusive: "2026-10-05", start_at: "", end_at: "", revision: 1 };
    api.fetchCalendarEvents.mockResolvedValue([]);
    api.createCalendarEvent.mockRejectedValue(new Error("response lost"));
    api.lookupCalendarEventByIdempotencyKey.mockResolvedValue(saved);
    const user = userEvent.setup();
    renderMonth();
    await user.click(await screen.findByRole("button", { name: /Add event on .*October 4$/ }));
    await user.type(screen.getByRole("textbox", { name: "Event title" }), "Recovered");
    await user.click(screen.getByRole("button", { name: "Create event" }));
    await user.click(await screen.findByRole("button", { name: "Check save status" }));
    await screen.findByText(/The earlier save succeeded: Recovered, event saved-after-timeout, revision 1/);
    expect(api.createCalendarEvent).toHaveBeenCalledTimes(1);
  });

  it("keeps an uncertain draft unchanged when status lookup is unavailable", async () => {
    api.fetchCalendarEvents.mockResolvedValue([]);
    api.createCalendarEvent.mockRejectedValue(new Error("response lost"));
    api.lookupCalendarEventByIdempotencyKey.mockRejectedValue(new Error("offline"));
    const user = userEvent.setup();
    renderMonth();
    await user.click(await screen.findByRole("button", { name: /Add event on .*October 4$/ }));
    const title = screen.getByRole("textbox", { name: "Event title" });
    await user.type(title, "Keep me");
    await user.click(screen.getByRole("button", { name: "Create event" }));
    await user.click(await screen.findByRole("button", { name: "Check save status" }));
    expect(await screen.findByText(/Event status is still unavailable/)).toBeInTheDocument();
    expect(title).toHaveValue("Keep me");
    expect(title).toBeDisabled();
  });
});
