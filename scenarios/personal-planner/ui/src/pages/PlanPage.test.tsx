import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Code, ConnectError } from "@connectrpc/connect";
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { AllocationSchema, ChangeAllocationResponseSchema, ListAllocationsResponseSchema, ListTodayAllocationsResponseSchema, PlacementProposalSchema, RoutineOccurrenceSchema, RoutineSchema, SchedulePreviewJobSchema, ScheduleProposalSchema, UndoProposalResponseSchema } from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";
import { CommitmentRevisionSchema, CommitmentSchema, CommitmentWorkLinksSchema } from "@vrooli/proto-types/personal-planner/v1/commitments/commitments_pb";
import { WorkItemSchema, WorkSessionPolicyViewSchema } from "@vrooli/proto-types/personal-planner/v1/work/work_pb";
import { ForecastSchema } from "@vrooli/proto-types/personal-planner/v1/forecasts/forecasts_pb";
import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { applyAllocationProposal, applyScheduleProposal, cancelSchedulePreviewJob, changeAllocation, createAllocation, createRoutine, fetchAllocations, fetchCalendarEvents, fetchRoutineOccurrences, fetchRoutines, fetchSchedulePreviewJob, fetchTodayAllocations, previewAllocation, previewSchedule, rescheduleRoutineOccurrence, skipRoutineOccurrence, startSchedulePreview, undoProposal } from "../api/calendar";
import { fetchExtendedScheduleCandidates, fetchScheduleCandidates, fetchWorkItems, fetchWorkItemsForLinking, setWorkSessionPolicy, updateWorkEstimate, workSessionPolicyQuery } from "../api/work";
import { createCommitment, fetchCommitmentRevisions, fetchCommitmentWorkLinks, fetchCommitments, reviseCommitment } from "../api/commitments";
import { fetchForecast, fetchForecastHistory } from "../api/forecasts";
import { refreshPortfolioSchedule, type PortfolioScheduleView } from "../api/portfolioRead";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { i18n, setLocale } from "../i18n";
import { expectNoA11yViolations, renderWithProviders } from "../test-utils";
import { PlanPage } from "./PlanPage";

vi.mock("../api/calendar", async (importOriginal) => ({
  ...await importOriginal<typeof import("../api/calendar")>(),
  fetchCalendarEvent: vi.fn(),
  fetchTodayAllocations: vi.fn(), fetchAllocations: vi.fn(), fetchCalendarEvents: vi.fn(), applyAllocationProposal: vi.fn(), applyScheduleProposal: vi.fn(), previewAllocation: vi.fn(), previewSchedule: vi.fn(), fetchRoutines: vi.fn(), changeAllocation: vi.fn(), createAllocation: vi.fn(), createRoutine: vi.fn(), fetchRoutineOccurrences: vi.fn(), rescheduleRoutineOccurrence: vi.fn(), skipRoutineOccurrence: vi.fn(), undoProposal: vi.fn(), fetchSchedulePreviewJob: vi.fn(), startSchedulePreview: vi.fn(), cancelSchedulePreviewJob: vi.fn() }));
vi.mock("../api/work", () => ({ fetchWorkItems: vi.fn(), fetchWorkItemsForLinking: vi.fn(), fetchScheduleCandidates: vi.fn(), fetchExtendedScheduleCandidates: vi.fn(), MAX_SCHEDULE_CANDIDATES: 200, MAX_EXTENDED_SCHEDULE_CANDIDATES: 1000, updateWorkEstimate: vi.fn(), setWorkSessionPolicy: vi.fn(), workSessionPolicyQuery: vi.fn() }));
vi.mock("../api/commitments", () => ({ createCommitment: vi.fn(), fetchCommitmentRevisions: vi.fn(), fetchCommitmentWorkLinks: vi.fn(), fetchCommitments: vi.fn(), reviseCommitment: vi.fn(), updateCommitmentState: vi.fn() }));
vi.mock("../api/forecasts", () => ({ fetchForecast: vi.fn(), fetchForecastHistory: vi.fn() }));
vi.mock("../api/portfolioRead", async (importOriginal) => ({
  ...await importOriginal<typeof import("../api/portfolioRead")>(),
  fetchPortfolioProjection: vi.fn().mockResolvedValue(null),
  refreshPortfolioSchedule: vi.fn().mockResolvedValue({
    observation: { state: "unavailable", freshness: "unknown", availability: "unavailable", completeness: "unknown" },
    lastGood: null,
  }),
}));

function todayResponse(fields: MessageInitShape<typeof ListTodayAllocationsResponseSchema> = {}) {
  return create(ListTodayAllocationsResponseSchema, { localDate: "2026-12-02", timezone: "UTC", ...fields });
}

async function selectDayView(user = userEvent.setup()) {
  const dayTab = await screen.findByRole("tab", { name: "Day" });
  if (dayTab.getAttribute("aria-selected") !== "true") await user.click(dayTab);
  await waitFor(() => expect(dayTab).toHaveAttribute("aria-selected", "true"));
}

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  document.documentElement.removeAttribute("data-planner-tv");
});

beforeEach(() => {
  vi.mocked(fetchSchedulePreviewJob).mockResolvedValue(null);
  vi.mocked(fetchAllocations).mockResolvedValue(create(ListAllocationsResponseSchema));
  vi.mocked(fetchCalendarEvents).mockResolvedValue([]);
  vi.mocked(fetchRoutines).mockResolvedValue([]);
  vi.mocked(fetchRoutineOccurrences).mockResolvedValue([]);
  vi.mocked(fetchCommitments).mockResolvedValue([]);
  vi.mocked(fetchCommitmentWorkLinks).mockResolvedValue(create(CommitmentWorkLinksSchema));
  vi.mocked(fetchWorkItemsForLinking).mockResolvedValue([]);
  vi.mocked(fetchForecast).mockResolvedValue(create(ForecastSchema, { centralFinish: "2026-10-02", cautiousFinish: "2026-10-03", resultState: "feasible_in_scenario", riskState: "on_track", explanation: "Known work fits.", horizonStart: "2026-10-01", horizonEnd: "2026-10-28", knownWorkMinutes: 60n, reserveMinutes: 1680n, freshness: "current", commitmentOutlooks: [{ id: "commitment-1", result: "Send the brief", promisedBoundary: "2026-10-02", forecastFinish: "2026-10-02", riskState: "on_track", explanation: "Both labeled scenarios finish by the promised boundary of 2026-10-02." }] }));
  vi.mocked(fetchForecastHistory).mockResolvedValue([]);
});

describe("PlanPage", () => {
  it("shows an actionable commitment and its existing revision controls in the calendar", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    const commitment = create(CommitmentSchema, {
      id: "commitment-calendar-1", result: "Send the portfolio summary", promisedBoundary: "2026-12-01",
      timezone: "UTC", state: "active", revision: 1n, acknowledgmentStatus: "unknown",
      definitionOfDone: "Send the reviewed summary to the steward.",
    });
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 60, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchCommitments).mockResolvedValue([commitment]);
    renderWithProviders(<PlanPage />);

    const marker = await screen.findByTestId("calendar-commitment-deadline");
    await screen.findByRole("button", { name: i18n.t(strings.commitmentEditor.previewDueWork, { count: 0 }) });
    expect(marker).toHaveAttribute("data-overdue", "true");
    expect(marker).toHaveTextContent("Send the portfolio summary");
    await user.click(within(marker).getByText(i18n.t(strings.commitmentEditor.calendarDetails)));
    await within(marker).findByRole("button", { name: i18n.t(strings.commitmentEditor.saveWorkLinks) });
    await within(marker).findByText(i18n.t(strings.commitmentEditor.noWorkLinks));
    await within(marker).findByText(i18n.t(strings.commitmentEditor.noWorkChoices));
    await expectNoA11yViolations(screen.getByTestId(selectors.pages.plan));
    expect(within(marker).getByRole("button", { name: i18n.t(strings.commitmentEditor.fulfill) })).toBeInTheDocument();
    expect(within(marker).getByRole("button", { name: i18n.t(strings.commitmentEditor.revise) })).toBeInTheDocument();
  });

  it("previews deduplicated linked Work from visible due commitments through Calendar capacity", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    const first = create(CommitmentSchema, { id: "first-promise", result: "Send report", promisedBoundary: "2026-12-02", state: "active", revision: 1n });
    const next = create(CommitmentSchema, { id: "next-promise", result: "Review report", promisedBoundary: "2026-12-03", state: "active", revision: 1n });
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 360, breathingRoomMinutes: 60, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchCommitments).mockResolvedValue([next, first]);
    vi.mocked(fetchCommitmentWorkLinks).mockImplementation(async (id) => create(CommitmentWorkLinksSchema, {
      commitmentId: id,
      workItemIds: id === first.id ? ["work-a", "work-b"] : ["work-a"],
      revision: 2n,
    }));
    vi.mocked(fetchWorkItemsForLinking).mockResolvedValue([
      create(WorkItemSchema, { id: "work-a", title: "Draft report", remainingMinutes: 60 }),
      create(WorkItemSchema, { id: "work-b", title: "Send report", remainingMinutes: 30 }),
    ]);
    vi.mocked(previewSchedule).mockResolvedValue(create(ScheduleProposalSchema, {
      id: "due-work-preview", state: "partial", horizonEnd: "2026-12-08", baseRevision: 4n,
      placements: [{ workItemId: "work-a", title: "Draft report", state: "feasible", localDate: "2026-12-02", startMinutes: 540, durationMinutes: 60 }],
    }));
    renderWithProviders(<PlanPage />);

    await user.click(await screen.findByRole("tab", { name: "Week" }));
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.commitmentEditor.previewDueWork, { count: 2 }) }));
    await waitFor(() => expect(previewSchedule).toHaveBeenCalledWith({
      localDate: "2026-12-02", startMinutes: 540, horizonDays: 7, workItemIds: ["work-a", "work-b"],
    }));
    await user.click(screen.getByRole("tab", { name: "Month" }));
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.commitmentEditor.previewDueWork, { count: 2 }) }));
    await waitFor(() => expect(previewSchedule).toHaveBeenNthCalledWith(2, {
      localDate: "2026-12-02", startMinutes: 540, horizonDays: 28, workItemIds: ["work-a", "work-b"],
    }));
  });

  it("surfaces overdue and due-today source deadlines in Day and Week views without allocating time", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 60, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(refreshPortfolioSchedule).mockResolvedValue({
      observation: { state: "fresh", freshness: "fresh", availability: "available", completeness: "complete" },
      lastGood: {
        version: 2, timezone: "UTC", events: [], roadmap: [],
        ownerWork: {
          contract: "portfolio.owner-work", version: 1, availability: "available", completeness: "complete", sourceStates: [],
          items: [{
            id: "seo:overdue", sourceId: "seo", sourceItemId: "overdue", revision: 1,
            sourceFreshness: "fresh", sourceCompleteness: "complete", ownerLifecycle: "open",
            workIntent: { semanticType: "review", status: "open" },
            eventTime: { value: "2026-12-01", meaning: "wanted-by", precision: "date", timeZone: "UTC" },
            ownerRoute: "/seo/item", provider: { state: "not-scheduled" },
            acceptedAllocation: { state: "not-represented-by-source" }, outcome: { state: "not-recorded" },
            effort: { state: "unknown" }, dependencies: { state: "unknown" },
          }, {
            id: "content:today", sourceId: "content-desk", sourceItemId: "today", revision: 1,
            sourceFreshness: "fresh", sourceCompleteness: "complete", ownerLifecycle: "open",
            workIntent: { semanticType: "review", status: "open" },
            eventTime: { value: "2026-12-02", meaning: "wanted-by", precision: "date", timeZone: "UTC" },
            ownerRoute: "/content/item", provider: { state: "not-scheduled" },
            acceptedAllocation: { state: "not-represented-by-source" }, outcome: { state: "not-recorded" },
            effort: { state: "known", minutes: 30 }, dependencies: { state: "known", items: [] },
          }, {
            id: "content:unplaced", sourceId: "content-desk", sourceItemId: "unplaced", revision: 1,
            sourceFreshness: "fresh", sourceCompleteness: "complete", ownerLifecycle: "open",
            workIntent: { semanticType: "draft", status: "open" },
            eventTime: { value: null, meaning: "unspecified", precision: "unknown", timeZone: "UTC" },
            ownerRoute: "/content/item", provider: { state: "not-scheduled" },
            acceptedAllocation: { state: "not-represented-by-source" }, outcome: { state: "not-recorded" },
            effort: { state: "unknown" }, dependencies: { state: "unknown" },
          }],
        },
      },
    });

    renderWithProviders(<PlanPage />);
    await user.click(await screen.findByRole("tab", { name: "Day" }));
    const attention = await screen.findByTestId("calendar-deadline-attention");
    expect(within(attention).getAllByTestId("calendar-source-deadline")).toHaveLength(2);
    expect(within(attention).getByText(strings.portfolioCalendar.workNeedsDateMeaning)).toBeVisible();
    expect(within(attention).getAllByTestId("calendar-source-deadline")[0]).toHaveAttribute("data-overdue", "true");
    expect(within(attention).getAllByTestId("calendar-source-deadline")[1]).toHaveAttribute("data-overdue", "false");
    expect(screen.getByRole("tab", { name: "Day" })).toHaveAttribute("aria-selected", "true");
    expect(screen.queryByText(/busy time was reserved/i)).not.toBeInTheDocument();
    await user.click(screen.getByRole("tab", { name: "Week" }));
    const rangeDeadlines = await screen.findByTestId("calendar-deadline-range");
    expect(within(rangeDeadlines).getAllByTestId("calendar-source-deadline")).toHaveLength(2);
  });

  it("waits for workspace today and uses its week and zone instead of the traveling browser's", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-11-02T12:00:00Z"));
    let reply: ((value: Awaited<ReturnType<typeof fetchTodayAllocations>>) => void) | undefined;
    vi.mocked(fetchTodayAllocations).mockImplementation(() => new Promise((resolve) => { reply = resolve; }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    const user = userEvent.setup();
    renderWithProviders(<PlanPage />);

    expect(await screen.findByText("Calculating today’s plan…")).toBeVisible();
    expect(fetchAllocations).not.toHaveBeenCalled();
    expect(fetchRoutineOccurrences).not.toHaveBeenCalled();
    expect(fetchForecast).not.toHaveBeenCalled();
    if (!reply) throw new Error("Today capacity request did not start");
    reply(todayResponse({ localDate: "2026-11-01", timezone: "Pacific/Honolulu" }));
    await user.click(await screen.findByRole("tab", { name: "Week" }));
    await waitFor(() => {
      expect(fetchAllocations).toHaveBeenCalledWith("2026-10-26", "2026-11-01");
      expect(fetchRoutineOccurrences).toHaveBeenCalledExactlyOnceWith("2026-10-26", "2026-11-01");
    });
    await user.click(screen.getByRole("tab", { name: "Outlook" }));
    await waitFor(() => expect(fetchForecast).toHaveBeenCalledWith({
      localDate: "2026-11-01", timezone: "Pacific/Honolulu", horizonDays: 28,
    }, expect.any(AbortSignal)));
  });

  it("keeps the mobile plan spine to Day and Week until More is opened", async () => {
    const user = userEvent.setup();
    vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 60, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    renderWithProviders(<PlanPage />);
    expect(await screen.findByRole("tab", { name: "Day" })).toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: "Agenda" })).not.toBeInTheDocument();
    await user.click(screen.getByRole("tab", { name: "More" }));
    expect(screen.getByRole("dialog", { name: "More planning views" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Agenda" }));
    expect(screen.queryByRole("dialog", { name: "More planning views" })).not.toBeInTheDocument();
  });

  it("uses compact view controls in short landscape without hiding supporting views", async () => {
    const user = userEvent.setup();
    vi.stubGlobal("matchMedia", (query: string) => ({ matches: query.includes("max-height"), addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 60, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);

    renderWithProviders(<PlanPage />);

    expect(await screen.findByRole("tab", { name: "More" })).toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: "Outlook" })).not.toBeInTheDocument();
    await user.click(screen.getByRole("tab", { name: "More" }));
    await user.click(screen.getByRole("button", { name: "Outlook" }));
    expect(screen.getByRole("heading", { name: "See what the shared resource can carry." })).toBeInTheDocument();
  });

  it("shows shared workspace shortfall and through-date coverage for competing initiatives in Outlook", async () => {
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse());
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchForecast).mockResolvedValue(create(ForecastSchema, {
      horizonStart: "2026-12-02", horizonEnd: "2026-12-29", unplacedWorkMinutes: 240n,
      initiativeOutlooks: [
        { id: "first", title: "First initiative", throughDate: "2026-12-09", knownMinutes: 240n, coveredMinutes: 240n },
        { id: "second", title: "Second initiative", throughDate: "2026-12-04", knownMinutes: 240n, shortfallMinutes: 240n, unknownWorkCount: 2n },
      ],
    }));
    renderWithProviders(<PlanPage />);
    const copy = strings.forecastInitiatives;
    await userEvent.click(await screen.findByRole("tab", { name: "Outlook" }));
    const section = within(await screen.findByRole("region", { name: copy.title }));
    expect(section.getByText(copy.priority)).toBeVisible();
    expect(section.getByText(copy.workspaceShortfall)).toBeVisible();
    const [first, second] = section.getAllByRole("listitem");
    expect(first).toHaveTextContent("First initiative");
    expect(second).toHaveTextContent("Second initiative");
    expect(second).toHaveTextContent(strings.forecastWhatIf.unknownWork);
    expect(second).toHaveTextContent("2");
    expect(section.getAllByText(copy.through)).toHaveLength(2);
  });

  it("uses the mobile capacity ring instead of the desktop stat strip", async () => {
    vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 90, availableMinutes: 270, breathingRoomMinutes: 60, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);

    renderWithProviders(<PlanPage />);

    await selectDayView();
    expect(await screen.findByLabelText(strings.capacityAccounting.occupancyLabel)).toBeInTheDocument();
    expect(screen.getByText(/^33%$/)).toBeInTheDocument();
    expect(screen.queryByText(strings.capacityAccounting.occupied)).not.toBeInTheDocument();
  });

  it("opens mobile placement as a focused sheet from the thumb-zone action", async () => {
    const user = userEvent.setup();
    vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 60, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "work-1", title: "Draft", remainingMinutes: 45 })]);

    renderWithProviders(<PlanPage />);

    await selectDayView();
    expect(await screen.findByRole("button", { name: "More planning views" })).toBeInTheDocument();
    await user.click(await screen.findByRole("button", { name: "+ Place work" }));
    const dialog = screen.getByRole("dialog", { name: "Plot work on today’s chart" });
    expect(dialog).toBeInTheDocument();
    expect(within(dialog).getByTestId("forms.select")).toHaveTextContent("Draft");
    const actionBar = dialog.querySelector("[data-rcl-overlay-action-bar]");
    expect(actionBar).toBeInTheDocument();
    expect(dialog.querySelector("footer")?.contains(actionBar)).toBe(true);
  });

  it("keeps estimate calibration behind the mobile More sheet", async () => {
    const user = userEvent.setup();
    vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 60, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "work-1", title: "Draft", remainingMinutes: 45 }), create(WorkItemSchema, { id: "work-2", title: "Review", remainingMinutes: 60 })]);
    vi.mocked(updateWorkEstimate).mockResolvedValue(undefined);

    renderWithProviders(<PlanPage />);

    await selectDayView();
    expect(await screen.findByRole("button", { name: "More planning views" })).toBeInTheDocument();
    expect(screen.queryByText("Keep the estimate honest")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "More planning views" }));
    await user.click(screen.getByRole("button", { name: "Update estimate" }));
    const dialog = screen.getByRole("dialog", { name: "Update the estimate" });
    expect(within(dialog).getByText("Keep the estimate honest")).toBeInTheDocument();
    const workSelect = within(dialog).getAllByRole("combobox", { hidden: true }).find((element) => element.getAttribute("aria-label") === "Estimate work item");
    if (!workSelect) throw new Error("Estimate work item select was not rendered");
    await user.selectOptions(workSelect, "work-2");
    const remainingMinutes = within(dialog).getByLabelText("Remaining minutes");
    expect(remainingMinutes).toHaveValue(60);
    await user.clear(remainingMinutes);
    await user.type(remainingMinutes, "30");
    await user.click(within(dialog).getByRole("button", { name: strings.overlay.saveEstimate }));
    await waitFor(() => expect(updateWorkEstimate).toHaveBeenCalledWith(expect.objectContaining({ id: "work-2", remainingMinutes: 30 })));
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "Update the estimate" })).not.toBeInTheDocument());
    await user.click(screen.getByRole("button", { name: "More planning views" }));
    await user.click(screen.getByRole("button", { name: "Update estimate" }));
    const dismiss = screen.queryByTestId("overlays.responsive-dialog.grabber") ?? screen.queryByTestId("overlays.responsive-dialog.close");
    if (!dismiss) throw new Error("Responsive dialog dismiss affordance was not rendered");
    await user.click(dismiss);
    expect(screen.queryByRole("dialog", { name: "Update the estimate" })).not.toBeInTheDocument();
  });

  it("moves keyboard focus into desktop placement when it is opened", async () => {
    const user = userEvent.setup();
    vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 60, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "work-1", title: "Draft", remainingMinutes: 45 })]);

    renderWithProviders(<PlanPage />);

    await user.click(await screen.findByRole("button", { name: "+ Place work" }));
    const workItemControl = screen.getByTestId(selectors.pages.plan).querySelector<HTMLElement>("[data-rcl-select-trigger]");
    expect(workItemControl).toBeInTheDocument();
    expect(workItemControl).toHaveFocus();
  });

  it("saves work session rules, blocks stale edits, and clears back to standard scheduling", async () => {
    const user = userEvent.setup();
    const copy = strings.workSessionPolicy;
    const range = strings.scheduleRange;
    const item = create(WorkItemSchema, { id: "work-1", title: "Draft", remainingMinutes: 110 });
    const policy = { allowSplit: false, minimumMinutes: 20, preferredMinutes: 48, maximumMinutes: 0, setupMinutes: 8, allowShortFinal: false };
    let current = create(WorkSessionPolicyViewSchema, { workItemId: item.id });
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse());
    vi.mocked(fetchWorkItems).mockResolvedValue([item]);
    vi.mocked(fetchScheduleCandidates).mockResolvedValue([item]);
    vi.mocked(workSessionPolicyQuery).mockImplementation((id) => ({
      queryKey: ["work-session-policy", id],
      queryFn: () => Promise.resolve(current),
      refetchOnWindowFocus: false,
    }));
    vi.mocked(setWorkSessionPolicy).mockImplementation(({ expectedRevision, change }) => {
      if (expectedRevision !== current.revision) return Promise.reject(new ConnectError("work session policy changed", Code.Aborted));
      current = create(WorkSessionPolicyViewSchema, {
        workItemId: current.workItemId,
        revision: current.revision + 1n,
        policy: change?.case === "policy" ? change.value : undefined,
      });
      return Promise.resolve(current);
    });
    vi.mocked(previewSchedule).mockResolvedValue(create(ScheduleProposalSchema, {
      id: "range", state: "feasible", placements: [{ workItemId: item.id, state: "feasible" }],
    }));
    renderWithProviders(<PlanPage />);
    await user.click(await screen.findByRole("button", { name: range.heading }));
    const composer = within(screen.getByRole("region", { name: range.heading }));
    await user.click(await composer.findByText(range.selected));
    await user.click(composer.getByText(strings.scheduleWorkPolicy.options));
    await user.click(await composer.findByRole("button", { name: strings.scheduleWorkPolicy.format }));
    await user.click(screen.getByRole("option", { name: strings.scheduleWorkPolicy.together }));

    const placementRules = screen.getAllByText(strings.scheduleWorkPolicy.options).find((element) => !element.closest(".schedule-composer"));
    if (!placementRules) throw new Error("Placement session rules were not rendered");
    await user.click(placementRules);
    const editor = within(await screen.findByRole("form", { name: copy.forWork }));
    await user.click(editor.getByRole("checkbox", { name: copy.shortFinal }));
    await user.click(editor.getByRole("checkbox", { name: copy.split }));
    fireEvent.change(editor.getByLabelText(copy.minimum), { target: { value: "20" } });
    fireEvent.change(editor.getByLabelText(copy.preferred), { target: { value: "48" } });
    await user.clear(editor.getByLabelText(copy.maximum));
    fireEvent.change(editor.getByLabelText(copy.setup), { target: { value: "8" } });
    await user.click(editor.getByRole("button", { name: copy.save }));
    expect(await editor.findByText(copy.saved)).toBeVisible();
    expect(setWorkSessionPolicy).toHaveBeenLastCalledWith({
      workItemId: item.id, expectedRevision: 0n, change: { case: "policy", value: policy },
    });
    expect(composer.getByText(strings.scheduleWorkPolicy.savedHint)).toBeVisible();
    expect(composer.queryByRole("button", { name: strings.scheduleWorkPolicy.format })).not.toBeInTheDocument();
    await user.click(composer.getByRole("button", { name: range.preview }));
    expect(previewSchedule).toHaveBeenCalledWith(expect.not.objectContaining({ workPolicies: expect.anything() }));

    current = create(WorkSessionPolicyViewSchema, { workItemId: item.id, revision: 2n, policy: { ...policy, setupMinutes: 10 } });
    fireEvent.change(editor.getByLabelText(copy.setup), { target: { value: "9" } });
    await user.click(editor.getByRole("button", { name: copy.save }));
    expect(await editor.findByRole("alert")).toHaveTextContent(copy.stale);
    expect(editor.getByLabelText(copy.setup)).toHaveValue(9);
    expect(editor.getByRole("button", { name: copy.save })).toBeDisabled();
    await user.click(editor.getByRole("button", { name: copy.reload }));
    await waitFor(() => expect(editor.getByLabelText(copy.setup)).toHaveValue(10));
    await user.click(editor.getByRole("button", { name: copy.clear }));
    expect(await editor.findByText(copy.cleared)).toBeVisible();
    expect(setWorkSessionPolicy).toHaveBeenLastCalledWith({ workItemId: item.id, expectedRevision: 2n, change: { case: "clear", value: true } });
    expect(editor.getByText(copy.standard)).toBeVisible();
  });

  it("shows capacity and a positioned accepted allocation", async () => {
    await i18n.changeLanguage("en");
    const t = i18n.getFixedT("en");
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({
      plannedMinutes: 45,
      availableMinutes: 315,
      breathingRoomMinutes: 45,
      allocations: [{ id: "allocation-1", workItemId: "work-1", title: "Draft the launch story", startMinutes: 600, durationMinutes: 45, sourceLabel: "Cadence", state: "accepted" }],
    }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);

    renderWithProviders(<PlanPage />);

    await selectDayView();
    const block = await screen.findByRole("button", { name: "Draft the launch story, 10:00, 45 minutes" });
    expect(block.querySelector(".plan-block-title")).toHaveTextContent("45m");
    expect(screen.getByText(t(strings.capacityAccounting.occupied)).parentElement).toHaveTextContent("45 min");
    expect(screen.getByText(t(strings.capacityAccounting.safeSpare)).parentElement).toHaveTextContent("45 min");
    expect(screen.getByText("10:00 · 45 min")).toBeInTheDocument();
    expect(screen.getByText("Accepted placement is durable schedule state. Completing focus does not silently mark an allocation or work item complete.")).toBeInTheDocument();
  });

  it("uses occupied time for short allocation geometry and describes the setup separately", async () => {
    await i18n.changeLanguage("en");
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({
      plannedMinutes: 15,
      availableMinutes: 345,
      breathingRoomMinutes: 45,
      allocations: [{ id: "allocation-short", workItemId: "work-1", title: "Quick check", startMinutes: 600, durationMinutes: 15, setupMinutes: 15, sourceLabel: "Cadence", state: "accepted" }],
    }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);

    renderWithProviders(<PlanPage />);

    await selectDayView();
    const block = await screen.findByRole("button", { name: "Quick check, 10:00, 15 minutes + 15 min setup" });
    expect(block).toHaveStyle({ width: "5%" });
    expect(block.querySelector(".plan-block-title")).toHaveTextContent("15m");
    const user = userEvent.setup();
    block.focus();
    await user.keyboard("{Enter}");
    const details = screen.getByRole("dialog", { name: "Accepted allocation details" });
    expect(details).toHaveTextContent("10:00 · 15 min + 15 min setup");
    expect(within(details).getByRole("button", { name: "Close allocation details" })).toHaveFocus();
    await user.keyboard("{Escape}");
    await waitFor(() => expect(details).not.toBeInTheDocument());
    expect(block).toHaveFocus();
  });

  it("shows short allocation titles in the mobile agenda cards", async () => {
    vi.stubGlobal("matchMedia", (query: string) => ({ matches: query.includes("max-width: 42rem"), addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({
      plannedMinutes: 15,
      availableMinutes: 345,
      breathingRoomMinutes: 45,
      allocations: [{ id: "allocation-short", workItemId: "work-1", title: "Quick check", startMinutes: 600, durationMinutes: 15, sourceLabel: "Cadence", state: "accepted" }],
    }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);

    renderWithProviders(<PlanPage />);

    await selectDayView();
    const block = await screen.findByRole("button", { name: "Quick check, 10:00, 15 minutes" });
    expect(block.querySelector(".plan-block-title")).toHaveTextContent("Quick check");
    expect(block).toHaveTextContent("10:00 · 15 min");
    expect(block).toHaveTextContent("Cadence");
  });

  it("reconciles F01 in Capacity and shows the remaining scope separately", async () => {
    await i18n.changeLanguage("en");
    const t = i18n.getFixedT("en");
    const copy = strings.capacityAccounting;
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({
      plannedMinutes: 210,
      availableMinutes: 360,
      breathingRoomMinutes: 30,
      wholeDay: {
        availabilityMinutes: 480, protectedMinutes: 60, fixedBusyMinutes: 120,
        potentialCapacityMinutes: 300, reserveMinutes: 60, allocatableBudgetMinutes: 240,
        plannedOccupancyMinutes: 210, safeSpareMinutes: 30, unallocatedRoomMinutes: 90,
        timedOccupancyMinutes: 120, datedDemandMinutes: 90, dailyCapMinutes: 480,
      },
      remainingToday: {
        availabilityMinutes: 150, potentialCapacityMinutes: 150, reserveMinutes: 60,
        allocatableBudgetMinutes: 90, plannedOccupancyMinutes: 150, safeSpareMinutes: 0,
        timedOccupancyMinutes: 60, datedDemandMinutes: 90, elapsedOccupancyMinutes: 60, dailyCapMinutes: 480,
      },
      externalBusyMinutes: 90,
      externalEventCount: 2,
      externalFreshness: "fresh",
      allocations: [{ id: "allocation-1", workItemId: "work-1", title: "Draft the launch story", startMinutes: 810, durationMinutes: 120, sourceLabel: "Cadence", state: "accepted" }],
    }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);

    renderWithProviders(<PlanPage />);

    await userEvent.click(await screen.findByRole("tab", { name: "Capacity" }));
    expect(await screen.findByRole("heading", { name: t(copy.heading) })).toBeInTheDocument();
    const wholeDay = screen.getByRole("article", { name: t(copy.wholeDay) });
    const remaining = screen.getByRole("article", { name: t(copy.remainingToday) });
    const expectTotal = (article: HTMLElement, label: string, minutes: number) => {
      expect(within(article).getByText(label).parentElement).toHaveTextContent(`${minutes} min`);
    };
    expectTotal(wholeDay, t(copy.potential), 300);
    expectTotal(wholeDay, t(copy.reserve), 60);
    expectTotal(wholeDay, t(copy.budget), 240);
    expectTotal(wholeDay, t(copy.occupied), 210);
    expectTotal(wholeDay, t(copy.safeSpare), 30);
    expectTotal(wholeDay, t(copy.unallocated), 90);
    expectTotal(remaining, t(copy.budget), 90);
    expectTotal(remaining, t(copy.safeSpare), 0);
    await userEvent.click(within(wholeDay).getByText(t(copy.breakdown)));
    expectTotal(wholeDay, t(copy.windows), 480);
    expectTotal(wholeDay, t(copy.protected), 60);
    expectTotal(wholeDay, t(copy.fixed), 120);
    expect(screen.getByText(t(copy.providerHolds, { count: 2 }))).toBeInTheDocument();
    expect(screen.getByText(t(copy.providerFreshness, { freshness: "fresh" }))).toBeInTheDocument();
    expect(screen.getByText(/^13:30 · Draft the launch story$/)).toBeInTheDocument();
    expect(screen.queryByLabelText(/^Today’s accepted schedule$/)).not.toBeInTheDocument();
    await expectNoA11yViolations(screen.getByTestId(selectors.pages.plan));
  });

  it("shows deterministic central and cautious outlooks without calling them probabilities", async () => {
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 360, breathingRoomMinutes: 60, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    renderWithProviders(<PlanPage />);
    await userEvent.click(await screen.findByRole("tab", { name: "Outlook" }));
    expect(await screen.findByRole("heading", { name: "See what the shared resource can carry." })).toBeInTheDocument();
    expect(await screen.findByText("2026-10-02")).toBeInTheDocument();
    expect(screen.getByText("Known work fits.")).toBeInTheDocument();
    expect(screen.getByText(/not probabilities/)).toBeInTheDocument();
    expect(screen.getByText("Promise and outlook, side by side")).toBeInTheDocument();
    expect(screen.getByText("Send the brief")).toBeInTheDocument();
  });

  it("computes Outlook on demand and labels the old result while the new result is pending", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 360, breathingRoomMinutes: 60, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    const { queryClient } = renderWithProviders(<PlanPage />);

    await screen.findByRole("tab", { name: "Day" });
    expect(fetchForecast).not.toHaveBeenCalled();
    expect(fetchForecastHistory).not.toHaveBeenCalled();
    await user.click(screen.getByRole("tab", { name: "Outlook" }));
    expect(await screen.findByText("Known work fits.")).toBeInTheDocument();
    const saved = queryClient.getQueriesData<Awaited<ReturnType<typeof fetchForecast>>>({ queryKey: ["forecast"] })[0];
    if (!saved?.[1]) throw new Error("Expected the completed outlook");
    const [key, previous] = saved;

    let resolveRefresh: ((value: typeof previous) => void) | undefined;
    vi.mocked(fetchForecast).mockImplementationOnce(() => new Promise((resolve) => { resolveRefresh = resolve; }));
    void queryClient.invalidateQueries({ queryKey: key });
    expect(await screen.findByText("Updating outlook. Showing the previous result.")).toBeInTheDocument();
    expect(screen.getByText("Known work fits.")).toBeInTheDocument();
    if (!resolveRefresh) throw new Error("Forecast refresh did not start");
    resolveRefresh({ ...previous, explanation: "Updated after the edit.", snapshotId: "new-snapshot" });
    expect(await screen.findByText("Updated after the edit.")).toBeInTheDocument();
    expect(screen.queryByText("Updating outlook. Showing the previous result.")).not.toBeInTheDocument();
    await waitFor(() => expect(fetchForecastHistory).toHaveBeenCalledTimes(2));
  });

  it("keeps an empty plan explicit", async () => {
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 360, breathingRoomMinutes: 60, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    renderWithProviders(<PlanPage />);
    await selectDayView();
    expect(await screen.findByText("No accepted allocations yet. Place the next work item when you are ready.")).toBeInTheDocument();
  });

  it("keeps the sourced schedule with the primary Calendar and out of Commitments", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 360, breathingRoomMinutes: 60, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    renderWithProviders(<PlanPage />);

    expect(await screen.findByRole("tab", { name: "Month" })).toHaveAttribute("aria-selected", "true");
    await screen.findByTestId("portfolio-schedule-surface");
    expect(screen.getByTestId("calendar-month-grid")).toBeInTheDocument();

    await user.click(screen.getByRole("tab", { name: "Commitments" }));
    const commitments = document.querySelector(".plan-commitments-view");
    expect(commitments).not.toBeNull();
    expect(screen.queryByTestId("portfolio-schedule-surface")).not.toBeInTheDocument();
  });

  it.each([
    ["partial", {
      observation: { state: "partial", freshness: "fresh", availability: "available", completeness: "partial" },
      lastGood: null,
      current: { version: 2, timezone: "UTC", completeness: "partial", events: [], roadmap: [] },
    } as PortfolioScheduleView, "other work may be missing"],
    ["unavailable", {
      observation: { state: "unavailable", freshness: "unknown", availability: "unavailable", completeness: "unknown" },
      lastGood: null,
      current: null,
    } as PortfolioScheduleView, "Portfolio is unavailable"],
  ])("mounts the Month calendar with its %s source message and keeps local event creation available", async (_state, view, message) => {
    await setLocale("en");
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 360, breathingRoomMinutes: 60, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchCalendarEvents).mockResolvedValue([]);
    vi.mocked(refreshPortfolioSchedule).mockResolvedValue(view);
    const user = userEvent.setup();
    renderWithProviders(<PlanPage />);

    expect(await screen.findByRole("tab", { name: "Month" })).toHaveAttribute("aria-selected", "true");
    expect(await screen.findByTestId("calendar-empty-state")).toHaveTextContent(message);
    expect(screen.getByTestId("calendar-month-grid")).toBeInTheDocument();
    const add = screen.getByTestId("calendar-add-first-in-month");
    expect(add).toBeEnabled();
    await user.click(add);
    expect(await screen.findByLabelText("Event start date")).toBeInTheDocument();
  });

  it("keeps Month planning available when a cached fresh-empty Portfolio read fails to refetch", async () => {
    await setLocale("en");
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 360, breathingRoomMinutes: 60, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchCalendarEvents).mockResolvedValue([]);
    vi.mocked(refreshPortfolioSchedule)
      .mockResolvedValueOnce({
        observation: { state: "fresh", checkedAt: "2026-12-02T12:00:00Z", freshness: "fresh", availability: "available", completeness: "complete" },
        lastGood: { version: 2, revision: "cached-empty-r1", observedAt: "2026-12-02T11:00:00Z", availability: "available", completeness: "complete", timezone: "UTC", events: [], roadmap: [] },
        current: null,
      })
      .mockRejectedValueOnce(new Error("synthetic background transport outage"));
    const user = userEvent.setup();
    const { queryClient } = renderWithProviders(<PlanPage />);

    expect(await screen.findByTestId("calendar-empty-state")).toHaveTextContent("No events this month");
    await act(async () => {
      await queryClient.refetchQueries({ queryKey: ["portfolio-schedule"] });
    });

    expect(await screen.findByText(i18n.t(strings.portfolioCalendar.sourceUnavailable))).toBeInTheDocument();
    expect(screen.getByTestId("calendar-empty-state")).toHaveTextContent("saved schedule");
    expect(screen.getByTestId("calendar-month-grid")).toBeInTheDocument();
    const add = screen.getByTestId("calendar-add-first-in-month");
    expect(add).toBeEnabled();
    await user.click(add);
    expect(await screen.findByLabelText("Event start date")).toBeInTheDocument();
  });

  it("records an explicit commitment and keeps its lifecycle separate from the schedule", async () => {
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 360, breathingRoomMinutes: 60, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(createCommitment).mockResolvedValue(create(CommitmentSchema, { id: "commitment-1", result: "Send the brief", promisedBoundary: "2026-10-01", state: "proposed", risk: "unknown", acknowledgmentStatus: "unknown", revision: 1n }));
    renderWithProviders(<PlanPage />);
    await userEvent.click(await screen.findByRole("tab", { name: "Commitments" }));
    expect(await screen.findByRole("heading", { name: strings.commitmentEditor.title })).toBeInTheDocument();
    await userEvent.type(screen.getByLabelText(strings.commitmentEditor.result), "Send the brief");
    await userEvent.type(screen.getByLabelText(strings.commitmentEditor.boundary), "2026-10-01");
    await userEvent.type(screen.getByLabelText(strings.commitmentEditor.done), "A reviewed brief is sent");
    await userEvent.type(screen.getByLabelText(strings.commitmentEditor.exclusions), "Follow-up campaign");
    await userEvent.click(screen.getByRole("button", { name: strings.commitmentEditor.record }));
    await waitFor(() => expect(createCommitment).toHaveBeenCalledWith(expect.objectContaining({ result: "Send the brief", promisedBoundary: "2026-10-01", definitionOfDone: "A reviewed brief is sent", scopeExclusions: "Follow-up campaign", state: "proposed" })));
    expect(await screen.findByText(strings.commitmentEditor.created)).toHaveAttribute("role", "status");
  });

  it("revises a promise explicitly and preserves its original boundary and unknown acknowledgment", async () => {
    const original = create(CommitmentSchema, {
      id: "commitment-1", result: "Send the brief", promisedBoundary: "2026-12-04T17:00",
      definitionOfDone: "Reviewed brief sent", acknowledgmentStatus: "unknown",
      timezone: "UTC", state: "active", revision: 1n,
    });
    const revised = { ...original, promisedBoundary: "2026-12-07T12:00", revision: 2n };
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 360, breathingRoomMinutes: 60, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchCommitments).mockResolvedValueOnce([original]).mockResolvedValue([revised]);
    vi.mocked(reviseCommitment).mockResolvedValue(revised);
    vi.mocked(fetchCommitmentRevisions).mockResolvedValue([
      create(CommitmentRevisionSchema, { id: "original", promisedBoundary: original.promisedBoundary, revision: 1n, acknowledgmentStatus: "unknown" }),
      create(CommitmentRevisionSchema, { id: "revised", promisedBoundary: revised.promisedBoundary, revision: 2n, acknowledgmentStatus: "unknown", reason: "New review needed" }),
    ]);
    const user = userEvent.setup();
    renderWithProviders(<PlanPage />);
    await user.click(await screen.findByRole("tab", { name: "Commitments" }));
    await user.click(await screen.findByRole("button", { name: strings.commitmentEditor.revise }));
    const boundary = screen.getByRole("textbox", { name: strings.commitmentEditor.newBoundary });
    expect(boundary).toHaveFocus();
    await user.clear(boundary);
    await user.type(boundary, revised.promisedBoundary);
    await user.type(screen.getByRole("textbox", { name: strings.commitmentEditor.reason }), "New review needed");
    expect(reviseCommitment).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: strings.commitmentEditor.saveRevision }));
    expect(await screen.findByText(strings.commitmentEditor.saved)).toBeVisible();
    expect(reviseCommitment).toHaveBeenCalledWith(original, expect.objectContaining({
      promisedBoundary: revised.promisedBoundary, reason: "New review needed", acknowledgmentStatus: "unknown",
    }));
    expect(await screen.findByText(original.promisedBoundary)).toBeVisible();
    expect(screen.getByText(revised.promisedBoundary)).toBeVisible();
    expect(screen.getAllByText(strings.commitmentEditor.ackText)).toHaveLength(3);
  });

  it("announces an unavailable plan", async () => {
    vi.mocked(fetchTodayAllocations).mockRejectedValue(new Error("offline"));
    renderWithProviders(<PlanPage />);
    expect(await screen.findByRole("alert")).toHaveTextContent("Today’s plan is unavailable right now.");
    expect(fetchAllocations).not.toHaveBeenCalled();
    expect(fetchRoutineOccurrences).not.toHaveBeenCalled();
    expect(fetchForecast).not.toHaveBeenCalled();
    expect(screen.queryByRole("button", { name: strings.scheduleRange.heading })).not.toBeInTheDocument();
  });

  it("asks for a fresh timed preview when workspace today rolls over", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ localDate: "2026-11-01" }));
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "work-1", title: "Draft", remainingMinutes: 30 })]);
    vi.mocked(previewAllocation).mockResolvedValue(create(PlacementProposalSchema, { id: "proposal-1", baseRevision: 1n, state: "feasible", startMinutes: 540, durationMinutes: 30 }));
    const { queryClient } = renderWithProviders(<PlanPage />);
    await user.click(await screen.findByRole("button", { name: strings.pages.plan.applyRecovery.previewPlacement }));
    expect(await screen.findByRole("button", { name: "Accept 09:00" })).toBeEnabled();
    expect(previewAllocation).toHaveBeenLastCalledWith(expect.objectContaining({ localDate: "2026-11-01" }));

    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ localDate: "2026-11-02" }));
    await queryClient.invalidateQueries({ queryKey: ["today-allocations"] });
    const refresh = await screen.findByRole("button", { name: strings.pages.plan.applyRecovery.refreshProposal });
    expect(screen.queryByRole("button", { name: "Accept 09:00" })).not.toBeInTheDocument();
    expect(applyAllocationProposal).not.toHaveBeenCalled();
    await user.click(refresh);
    expect(previewAllocation).toHaveBeenLastCalledWith(expect.objectContaining({ localDate: "2026-11-02" }));
  });

  it("previews and then places the next work item into the accepted schedule", async () => {
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 480, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "work-1", title: "Draft", remainingMinutes: 45, sourceLabel: "Cadence" })]);
    vi.mocked(previewAllocation).mockResolvedValue(create(PlacementProposalSchema, { id: "proposal-1", baseRevision: 1n, state: "feasible", startMinutes: 810, durationMinutes: 60, setupMinutes: 8, reason: "Requested time is available." }));
    vi.mocked(applyAllocationProposal).mockResolvedValue(create(AllocationSchema, { id: "allocation-1" }));
    renderWithProviders(<PlanPage />);
    const placementButton = await screen.findByRole("button", { name: strings.pages.plan.applyRecovery.previewPlacement });
    await waitFor(() => expect(placementButton).toBeEnabled());
    await userEvent.clear(screen.getByLabelText("Start"));
    await userEvent.type(screen.getByLabelText("Start"), "13:30");
    await userEvent.clear(screen.getByLabelText("Minutes"));
    await userEvent.type(screen.getByLabelText("Minutes"), "60");
    await userEvent.click(placementButton);
    expect(previewAllocation).toHaveBeenCalledWith(expect.objectContaining({ workItemId: "work-1", startMinutes: 810, durationMinutes: 60 }));
    expect(screen.getByText("Requested 13:30")).toBeInTheDocument();
    expect(screen.getByText("Proposed 13:30")).toBeInTheDocument();
    expect(screen.getByTestId(selectors.planPage.placementProposal)).toHaveTextContent("60 min" + strings.scheduleWorkPolicy.setupDuration);
    await userEvent.click(await screen.findByRole("button", { name: "Accept 13:30" }));
    expect(applyAllocationProposal).toHaveBeenCalledWith({ proposalId: "proposal-1", expectedRevision: 1n, idempotencyKey: "proposal-1:apply" });
    expect(await screen.findByText(/Placed on today’s accepted schedule/)).toHaveTextContent("Placed on today’s accepted schedule");
  });

  it("records a changed remaining estimate and its reason", async () => {
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 480, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "work-1", title: "Draft", remainingMinutes: 45 })]);
    vi.mocked(updateWorkEstimate).mockResolvedValue(undefined);
    renderWithProviders(<PlanPage />);
    await selectDayView();
    await userEvent.clear(await screen.findByLabelText("Remaining minutes"));
    await userEvent.type(screen.getByLabelText("Remaining minutes"), "75");
    const reasonSelect = screen.getAllByLabelText("Estimate change reason").find((element) => element.tagName === "SELECT");
    if (!reasonSelect) throw new Error("estimate reason select not found");
    await userEvent.selectOptions(reasonSelect, "scope_changed");
    await userEvent.click(screen.getByRole("button", { name: strings.overlay.saveEstimate }));
    await waitFor(() => expect(updateWorkEstimate).toHaveBeenCalledWith({ id: "work-1", remainingMinutes: 75, reason: "scope_changed" }));
    expect(await screen.findByText(strings.schedulePlanning.estimateSaved)).toHaveAttribute("role", "status");
  });

  it("can explicitly save the entered duration as the remaining estimate without leaving placement", async () => {
    const user = userEvent.setup();
    const unknown = create(WorkItemSchema, { id: "missing-estimate", title: "Recycle boxes", remainingMinutes: 0 });
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ availableMinutes: 480, breathingRoomMinutes: 480 }));
    vi.mocked(fetchWorkItems).mockResolvedValue([unknown]);
    vi.mocked(updateWorkEstimate).mockImplementationOnce(async () => {
      vi.mocked(fetchWorkItems).mockResolvedValue([{ ...unknown, remainingMinutes: 15 }]);
    });
    vi.mocked(previewAllocation).mockResolvedValue(create(PlacementProposalSchema, {
      id: "fresh", startMinutes: 540, durationMinutes: 15, state: "feasible", baseRevision: 1n,
    }));
    renderWithProviders(<PlanPage />);

    expect(screen.queryByRole("button", { name: strings.schedulePlanning.useDurationAsEstimate })).not.toBeInTheDocument();
    await user.type(await screen.findByLabelText("Minutes"), "15");
    expect(updateWorkEstimate).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: strings.schedulePlanning.useDurationAsEstimate }));
    await waitFor(() => expect(updateWorkEstimate).toHaveBeenCalledExactlyOnceWith({
      id: unknown.id, remainingMinutes: 15, reason: "new_information",
    }));
    await waitFor(() => expect(screen.queryByRole("button", { name: strings.schedulePlanning.useDurationAsEstimate })).not.toBeInTheDocument());
    await user.click(screen.getByRole("button", { name: strings.pages.plan.applyRecovery.previewPlacement }));
    expect(previewAllocation).toHaveBeenCalledWith(expect.objectContaining({ workItemId: unknown.id, durationMinutes: 15 }));
    expect(await screen.findByTestId(selectors.planPage.placementApply)).toBeEnabled();
  });

  it("keeps TV focus on the explicit accept action when a focused preview succeeds", async () => {
    const user = userEvent.setup();
    document.documentElement.setAttribute("data-planner-tv", "");
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ availableMinutes: 480 }));
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "tv-work", title: "Sort recycling", remainingMinutes: 15 })]);
    vi.mocked(previewAllocation).mockResolvedValue(create(PlacementProposalSchema, {
      id: "tv-preview", startMinutes: 540, durationMinutes: 15, state: "feasible", baseRevision: 1n,
    }));
    renderWithProviders(<PlanPage />);
    const preview = await screen.findByRole("button", { name: strings.pages.plan.applyRecovery.previewPlacement });
    await waitFor(() => expect(preview).toBeEnabled());
    preview.focus();
    await user.keyboard("{Enter}");
    const accept = await screen.findByTestId(selectors.planPage.placementApply);
    await waitFor(() => expect(accept).toHaveFocus());
    expect(applyAllocationProposal).not.toHaveBeenCalled();
  });

  it("suggests a morning window for deep work and lets the planner accept it", async () => {
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 480, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "work-1", title: "Draft the launch story", remainingMinutes: 45 })]);
    renderWithProviders(<PlanPage />);
    await userEvent.clear(await screen.findByLabelText("Start"));
    await userEvent.type(screen.getByLabelText("Start"), "13:00");
    expect(await screen.findByLabelText("Morning energy suggestion")).toHaveTextContent("This looks like deep work.");
    await userEvent.click(screen.getByRole("button", { name: "Use 09:00" }));
    expect(screen.getByLabelText("Start")).toHaveValue("09:00");
  });

  it("keeps rejected placement explicit", async () => {
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 480, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "work-1", title: "Draft", remainingMinutes: 45 })]);
    vi.mocked(previewAllocation).mockRejectedValue(new Error("overlap"));
    renderWithProviders(<PlanPage />);
    await userEvent.click(await screen.findByRole("button", { name: strings.pages.plan.applyRecovery.previewPlacement }));
    expect(await screen.findByText(/could not be previewed/)).toHaveTextContent("could not be previewed");
  });

  it("defaults a short placement to its estimate and requires a fresh preview after editing", async () => {
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 480, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "chore", title: "Sort recycling", remainingMinutes: 25 })]);
    vi.mocked(previewAllocation).mockResolvedValue(create(PlacementProposalSchema, { id: "preview", baseRevision: 1n, state: "feasible", startMinutes: 540, durationMinutes: 25 }));
    const user = userEvent.setup();
    renderWithProviders(<PlanPage />);

    const minutes = await screen.findByLabelText("Minutes");
    expect(minutes).toHaveValue(25);
    await user.click(screen.getByRole("button", { name: strings.pages.plan.applyRecovery.previewPlacement }));
    expect(previewAllocation).toHaveBeenCalledWith(expect.objectContaining({ workItemId: "chore", durationMinutes: 25 }));
    expect(await screen.findByTestId(selectors.planPage.placementApply)).toBeEnabled();
    await user.clear(minutes);
    await user.type(minutes, "20");
    expect(screen.queryByTestId(selectors.planPage.placementApply)).not.toBeInTheDocument();
    expect(applyAllocationProposal).not.toHaveBeenCalled();
  });

  it("retries a date assignment unchanged and displays it outside the timed schedule", async () => {
    const item = create(WorkItemSchema, { id: "chore", title: "Sort recycling", remainingMinutes: 25 });
    const allocation = create(AllocationSchema, {
      id: "dated", workItemId: item.id, title: item.title, durationMinutes: 25, dated: true,
    });
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse());
    vi.mocked(fetchWorkItems).mockResolvedValue([item]);
    vi.mocked(createAllocation).mockRejectedValueOnce(new Error("response lost")).mockImplementationOnce(async () => {
      vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ allocations: [allocation] }));
      return allocation;
    });
    const user = userEvent.setup();
    renderWithProviders(<PlanPage />);

    await selectDayView();
    await user.click(await screen.findByRole("checkbox", { name: strings.schedulePlanning.withoutStart }));
    expect(screen.queryByLabelText("Start")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: strings.schedulePlanning.addToday }));
    expect(await screen.findByRole("alert")).toHaveTextContent(strings.schedulePlanning.datedUnconfirmed);
    expect(screen.getByRole("checkbox", { name: strings.schedulePlanning.withoutStart })).toBeDisabled();
    await user.click(screen.getByRole("button", { name: strings.schedulePlanning.retryDated }));
    expect(await screen.findByRole("region", { name: strings.schedulePlanning.datedRegion })).toHaveTextContent(item.title);
    expect(createAllocation).toHaveBeenCalledTimes(2);
    expect(vi.mocked(createAllocation).mock.calls[0]?.[0]).toMatchObject({ workItemId: item.id, durationMinutes: 25, dated: true, idempotencyKey: expect.any(String) });
    expect(vi.mocked(createAllocation).mock.calls[1]?.[0]).toEqual(vi.mocked(createAllocation).mock.calls[0]?.[0]);
    expect(previewAllocation).not.toHaveBeenCalled();
  });

  it("splits part of a date assignment through the revisioned allocation command", async () => {
    const dated = create(AllocationSchema, {
      id: "assigned", workItemId: "chore", title: "Sort recycling", durationMinutes: 45, dated: true, revision: 3n, localDate: "2026-12-02",
    });
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ allocations: [dated] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(changeAllocation).mockResolvedValue(create(ChangeAllocationResponseSchema));
    const user = userEvent.setup();
    renderWithProviders(<PlanPage />);

    await selectDayView();
    await user.click(await screen.findByRole("button", { name: strings.schedulePlanning.adjustTitle }));
    const editor = await screen.findByRole("dialog", { name: strings.schedulePlanning.adjustTitle });
    const operation = within(editor).getAllByLabelText(strings.schedulePlanning.change).find((element) => element.tagName === "SELECT");
    if (!operation) throw new Error("No placement change select rendered");
    await user.selectOptions(operation, "split");
    const minutes = within(editor).getByLabelText(strings.schedulePlanning.workMinutes);
    await user.clear(minutes);
    await user.type(minutes, "20");
    await user.click(within(editor).getByRole("button", { name: strings.schedulePlanning.splitAction }));
    await waitFor(() => expect(changeAllocation).toHaveBeenCalledWith(expect.objectContaining({
      allocationId: "assigned", expectedRevision: 3n,
      change: { case: "split", value: { localDate: "2026-12-02", startMinutes: 540, durationMinutes: 20, setupMinutes: 0 } },
    })));
    expect(await screen.findByText(strings.schedulePlanning.splitSaved)).toBeVisible();
  });

  it("keeps a rejected stale proposal inspectable and offers an explicit refresh", async () => {
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 480, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "work-1", title: "Draft", remainingMinutes: 45 })]);
    vi.mocked(previewAllocation)
      .mockResolvedValueOnce(create(PlacementProposalSchema, { id: "proposal-1", baseRevision: 4n, state: "feasible", startMinutes: 540, durationMinutes: 45, reason: "Requested time is available." }))
      .mockResolvedValueOnce(create(PlacementProposalSchema, { id: "proposal-2", baseRevision: 5n, state: "feasible", startMinutes: 585, durationMinutes: 45, reason: "Updated schedule is available." }));
    vi.mocked(applyAllocationProposal).mockRejectedValue(new ConnectError("schedule revision changed", Code.Aborted));
    renderWithProviders(<PlanPage />);
    await userEvent.click(await screen.findByRole("button", { name: strings.pages.plan.applyRecovery.previewPlacement }));
    await userEvent.click(screen.getByTestId(selectors.planPage.placementApply));
    expect(await screen.findByText(strings.pages.plan.applyRecovery.applyStale)).toBeInTheDocument();
    expect(screen.getByTestId(selectors.planPage.placementProposal)).toHaveTextContent("Requested time is available.");
    expect(screen.getByTestId(selectors.planPage.placementProposal)).toHaveTextContent("Proposed 09:00");
    expect(screen.getByRole("button", { name: strings.pages.plan.applyRecovery.refreshProposal })).toBeInTheDocument();
    expect(screen.queryByTestId(selectors.planPage.placementApply)).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: strings.pages.plan.applyRecovery.refreshProposal }));
    expect(await screen.findByTestId(selectors.planPage.placementProposal)).toHaveTextContent("Updated schedule is available.");
    expect(previewAllocation).toHaveBeenCalledTimes(2);
  });

  it("keeps an uncertain single apply and only retries with the same idempotency key", async () => {
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 480, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "work-1", title: "Draft", remainingMinutes: 45 })]);
    vi.mocked(previewAllocation).mockResolvedValue(create(PlacementProposalSchema, { id: "proposal-1", baseRevision: 4n, state: "feasible", startMinutes: 540, durationMinutes: 45, reason: "Requested time is available." }));
    vi.mocked(applyAllocationProposal)
      .mockRejectedValueOnce(new ConnectError("connection lost", Code.Unavailable))
      .mockResolvedValueOnce(create(AllocationSchema, { id: "allocation-1" }));
    renderWithProviders(<PlanPage />);
    await userEvent.click(await screen.findByRole("button", { name: strings.pages.plan.applyRecovery.previewPlacement }));
    await userEvent.click(screen.getByTestId(selectors.planPage.placementApply));
    expect(await screen.findByText(strings.pages.plan.applyRecovery.applyUncertain)).toBeInTheDocument();
    expect(screen.getByTestId(selectors.planPage.placementProposal)).toHaveTextContent("Requested time is available.");
    expect(screen.getByRole("button", { name: strings.pages.plan.applyRecovery.retrySameApply })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: strings.pages.plan.applyRecovery.previewPlacement })).toBeDisabled();
    await userEvent.click(screen.getByRole("button", { name: strings.pages.plan.applyRecovery.retrySameApply }));
    await waitFor(() => expect(applyAllocationProposal).toHaveBeenCalledTimes(2));
    expect(applyAllocationProposal).toHaveBeenNthCalledWith(1, { proposalId: "proposal-1", expectedRevision: 4n, idempotencyKey: "proposal-1:apply" });
    expect(applyAllocationProposal).toHaveBeenNthCalledWith(2, { proposalId: "proposal-1", expectedRevision: 4n, idempotencyKey: "proposal-1:apply" });
    expect(await screen.findByText(/Placed on today’s accepted schedule/)).toHaveTextContent("Placed on today’s accepted schedule");
  });

  it("retains a mobile stale proposal across close and reopen", async () => {
    const user = userEvent.setup();
    vi.stubGlobal("matchMedia", (query: string) => ({ matches: query.includes("max-width: 42rem"), addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 480, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "work-1", title: "Draft", remainingMinutes: 45 })]);
    vi.mocked(previewAllocation).mockResolvedValue(create(PlacementProposalSchema, { id: "proposal-1", baseRevision: 4n, state: "feasible", startMinutes: 540, durationMinutes: 45, reason: "Requested time is available." }));
    vi.mocked(applyAllocationProposal).mockRejectedValue(new ConnectError("schedule revision changed", Code.Aborted));
    renderWithProviders(<PlanPage />);
    await selectDayView();
    await user.click(await screen.findByTestId(selectors.planPage.openPlacement));
    await user.click(screen.getByRole("button", { name: strings.overlay.preview }));
    await user.click(await screen.findByTestId(selectors.planPage.placementApply));
    expect(screen.getByTestId(selectors.planPage.placementProposal)).toHaveTextContent("Requested time is available.");
    expect(screen.getByRole("button", { name: strings.overlay.refresh })).toBeInTheDocument();
    await user.keyboard("{Escape}");
    await user.click(screen.getByTestId(selectors.planPage.openPlacement));
    expect(screen.getByTestId(selectors.planPage.placementProposal)).toHaveTextContent("Requested time is available.");
  });

  it("reviews and applies a bounded multi-item backlog proposal", async () => {
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 480, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "work-1", title: "Draft", remainingMinutes: 45 }), create(WorkItemSchema, { id: "work-2", title: "Review", remainingMinutes: 30 })]);
    vi.mocked(previewSchedule).mockResolvedValue(create(ScheduleProposalSchema, {
      id: "schedule-1", state: "feasible", baseRevision: 2n, reason: "Placed all 2 selected work items.",
      placements: [
        { workItemId: "work-1", title: "Draft", state: "feasible", startMinutes: 540, durationMinutes: 45, reason: "First feasible" },
        { workItemId: "work-2", title: "Review", state: "feasible", startMinutes: 585, durationMinutes: 30, reason: "First feasible" },
      ],
    }));
    vi.mocked(applyScheduleProposal).mockResolvedValue([create(AllocationSchema, { id: "a-1" }), create(AllocationSchema, { id: "a-2" })]);
    renderWithProviders(<PlanPage />);
    await userEvent.click(await screen.findByTestId(selectors.planPage.backlogPreview));
    expect(previewSchedule).toHaveBeenCalledWith(expect.objectContaining({ workItemIds: ["work-1", "work-2"] }));
    expect(await screen.findByText(strings.scheduleRange.quickPreviewTitle)).toBeInTheDocument();
    await userEvent.click(screen.getByTestId(selectors.planPage.backlogApply));
    expect(applyScheduleProposal).toHaveBeenCalledWith({ proposalId: "schedule-1", expectedRevision: 2n, idempotencyKey: "schedule-1:apply" });
    expect(await screen.findByText(/Accepted 2 sessions/)).toHaveTextContent("Accepted 2 sessions");
  });

  it("previews selected work across a civil week and retries the same partial apply", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-03-05T12:00:00-05:00"));
    const user = userEvent.setup();
    const copy = strings.scheduleRange;
    const items = Array.from({ length: 9 }, (_, index) => create(WorkItemSchema, {
      id: `work-${index + 1}`, title: `Task ${index + 1}`, remainingMinutes: 30,
    }));
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ localDate: "2026-03-05" }));
    vi.mocked(fetchWorkItems).mockResolvedValue(items);
    vi.mocked(fetchScheduleCandidates).mockResolvedValue(items);
    const draft = { id: "range-1", localDate: "2026-03-07", horizonEnd: "2026-03-13", baseRevision: 2n, state: "feasible" };
    vi.mocked(previewSchedule).mockResolvedValue(create(ScheduleProposalSchema, {
      ...draft,
      placements: [
        { workItemId: "work-1", title: "Task 1", localDate: "2026-03-07", state: "feasible", startMinutes: 540, durationMinutes: 30 },
        { workItemId: "work-2", title: "Task 2", state: "unresolved", reason: "No known remaining effort." },
        { workItemId: "work-9", title: "Task 9", localDate: "2026-03-09", state: "feasible", startMinutes: 600, durationMinutes: 30 },
      ],
    }));
    const accepted = create(AllocationSchema, { id: "accepted", workItemId: "work-9", localDate: "2026-03-09" });
    vi.mocked(undoProposal).mockResolvedValue(create(UndoProposalResponseSchema));
    renderWithProviders(<PlanPage />);

    await user.click(await screen.findByRole("tab", { name: "Week" }));
    expect(fetchScheduleCandidates).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: copy.heading }));
    const composer = screen.getByRole("region", { name: copy.heading });
    expect(within(composer).getByRole("button", { name: copy.range })).toHaveTextContent(copy.week);
    fireEvent.change(within(composer).getByLabelText(copy.startDate), { target: { value: "2026-03-07" } });
    fireEvent.change(within(composer).getByLabelText(copy.startTime), { target: { value: "08:15" } });
    await user.click(await within(composer).findByText(copy.selected));
    await user.click(within(composer).getByRole("button", { name: copy.clear }));
    expect(within(composer).getByRole("button", { name: copy.preview })).toBeDisabled();
    await user.click(within(composer).getByRole("button", { name: copy.selectAll }));
    expect(within(composer).getByRole("button", { name: copy.preview })).toBeEnabled();
    await user.click(within(composer).getByRole("button", { name: copy.clear }));
    await user.click(within(composer).getByRole("checkbox", { name: "Task 1" }));
    await user.click(within(composer).getByRole("button", { name: copy.next }));
    expect(within(composer).getByRole("checkbox", { name: "Task 9" })).not.toBeChecked();
    await user.click(within(composer).getByRole("button", { name: copy.previous }));
    expect(within(composer).getByRole("checkbox", { name: "Task 1" })).toBeChecked();
    await user.click(within(composer).getByRole("checkbox", { name: "Task 2" }));
    await user.type(within(composer).getByRole("searchbox", { name: copy.findWork }), "Task 9");
    await user.click(within(composer).getByRole("checkbox", { name: "Task 9" }));
    await user.click(within(composer).getByRole("button", { name: copy.preview }));
    expect(previewSchedule).toHaveBeenCalledWith({ localDate: draft.localDate, horizonDays: 7, startMinutes: 495, workItemIds: ["work-1", "work-2", "work-9"] });
    const result = await screen.findByTestId(selectors.planPage.backlogProposal);
    expect(result).toHaveFocus();
    expect([...result.querySelectorAll("time")].map((time) => time.dateTime)).toEqual(["2026-03-07", "2026-03-09"]);
    expect(within(result).getByText("No known remaining effort.")).toBeVisible();
    expect(applyScheduleProposal).not.toHaveBeenCalled();

    const [option] = within(result).getAllByRole("checkbox");
    if (!option) throw new Error("Selected work checkbox is missing");
    await user.click(option);
    const allocationReadsBeforeApply = vi.mocked(fetchAllocations).mock.calls.length;
    vi.mocked(applyScheduleProposal).mockRejectedValueOnce(new ConnectError("response lost", Code.Unavailable))
      .mockResolvedValueOnce([accepted]);
    await user.click(within(result).getByTestId(selectors.planPage.backlogApply));
    expect(await screen.findByRole("alert")).toHaveTextContent(strings.pages.plan.applyRecovery.backlogApplyUncertain);
    expect(option).toBeDisabled();
    expect(screen.getByRole("button", { name: copy.heading })).toBeDisabled();
    await user.click(within(result).getByRole("button", { name: strings.pages.plan.applyRecovery.retrySameApply }));
    const command = { proposalId: "range-1", expectedRevision: 2n, idempotencyKey: "range-1:apply", selectedWorkItemIds: ["work-9"] };
    expect(vi.mocked(applyScheduleProposal).mock.calls).toEqual([[command], [command]]);
    expect(await screen.findByText("Accepted 1 session after a server recheck.")).toHaveAttribute("role", "status");
    await waitFor(() => expect(vi.mocked(fetchAllocations).mock.calls.length).toBeGreaterThan(allocationReadsBeforeApply));
    const allocationReadsAfterApply = vi.mocked(fetchAllocations).mock.calls.length;
    await user.click(screen.getByRole("button", { name: strings.schedulePlanning.undo }));
    expect(undoProposal).toHaveBeenCalledWith({ proposalId: "range-1", idempotencyKey: "range-1:ui-undo" });
    await waitFor(() => expect(vi.mocked(fetchAllocations).mock.calls.length).toBeGreaterThan(allocationReadsAfterApply));
    expect(fetchAllocations).toHaveBeenLastCalledWith("2026-03-02", "2026-03-08");
  });

  it("bounds Month to 28 days and 200 candidates and cannot accept an unconfirmed range", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-11-02T12:00:00-05:00"));
    const user = userEvent.setup();
    const copy = strings.scheduleRange;
    const items = Array.from({ length: 205 }, (_, index) => create(WorkItemSchema, {
      id: `work-${index + 1}`, title: `Task ${index + 1}`, remainingMinutes: 30,
    }));
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse());
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchScheduleCandidates).mockResolvedValue(items);
    vi.mocked(previewSchedule).mockResolvedValue(create(ScheduleProposalSchema, {
      id: "legacy-preview", localDate: "2026-12-10", state: "feasible", baseRevision: 2n,
    }));
    renderWithProviders(<PlanPage />, { route: "/plan?view=month&date=2026-12-10" });
    await user.click(await screen.findByRole("button", { name: copy.heading }));
    const composer = screen.getByRole("region", { name: copy.heading });
    const range = within(composer).getByRole("button", { name: copy.range });
    expect(range).toHaveTextContent(copy.month);
    expect(within(composer).getByLabelText(copy.startDate)).toHaveValue("2026-12-10");
    await within(composer).findByText(copy.selected);
    await user.click(within(composer).getByRole("button", { name: copy.preview }));
    expect(previewSchedule).toHaveBeenCalledWith({
      localDate: "2026-12-10", horizonDays: 28, startMinutes: 540, workItemIds: items.slice(0, 200).map((item) => item.id),
    });
    expect(await screen.findByText(copy.unsupported)).toHaveTextContent(copy.unsupported);
    expect(screen.queryByTestId(selectors.planPage.backlogApply)).not.toBeInTheDocument();
    await user.click(range);
    await user.click(screen.getByRole("option", { name: copy.day }));
    await user.click(within(composer).getByRole("button", { name: copy.preview }));
    expect(await screen.findByTestId(selectors.planPage.backlogProposal)).toBeInTheDocument();
  });

  it("recovers a failed candidate load and reports an empty active list", async () => {
    const user = userEvent.setup();
    const copy = strings.scheduleRange;
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse());
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchScheduleCandidates).mockRejectedValueOnce(new Error("offline")).mockResolvedValueOnce([]);
    renderWithProviders(<PlanPage />);
    await user.click(await screen.findByRole("button", { name: copy.heading }));
    const composer = screen.getByRole("region", { name: copy.heading });
    const error = await within(composer).findByRole("alert");
    expect(error).toHaveTextContent(copy.failedToLoad);
    await user.click(within(error).getByRole("button", { name: copy.retry }));
    expect(await within(composer).findByText(copy.empty)).toBeVisible();
    expect(within(composer).getByRole("button", { name: copy.preview })).toBeDisabled();
  });

  it("retries an unconfirmed background start with the same UUID, polls progress, then explicitly accepts", async () => {
    const user = userEvent.setup();
    const copy = strings.scheduleRange;
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-12-02T12:00:00-05:00"));
    const item = create(WorkItemSchema, { id: "range-item", title: "Long-range work", remainingMinutes: 30 });
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse());
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchScheduleCandidates).mockResolvedValue([item]);
    const scope = { localDate: "2026-12-02", horizonDays: 29, startMinutes: 540, workItemIds: [item.id] };
    const queued = create(SchedulePreviewJobSchema, { id: "job-1", state: "queued", total: 1, input: scope });
    const ready = create(SchedulePreviewJobSchema, { ...queued, state: "ready", completed: 1, proposal: create(ScheduleProposalSchema, {
      id: "proposal-1", localDate: scope.localDate, horizonEnd: "2026-12-30", baseRevision: 7n, state: "feasible",
      placements: [{ workItemId: item.id, title: item.title, state: "feasible", localDate: "2026-12-22", startMinutes: 540, durationMinutes: 30 }],
    }) });
    vi.mocked(startSchedulePreview).mockRejectedValueOnce(new ConnectError("response lost", Code.Unavailable)).mockResolvedValueOnce(queued);
    vi.mocked(fetchSchedulePreviewJob).mockResolvedValueOnce(null).mockResolvedValue(ready);
    vi.mocked(applyScheduleProposal).mockResolvedValue([create(AllocationSchema, { id: "accepted", localDate: "2026-12-22" })]);
    renderWithProviders(<PlanPage />);

    await user.click(await screen.findByRole("button", { name: copy.heading }));
    const composer = screen.getByRole("region", { name: copy.heading });
    await user.click(within(composer).getByRole("button", { name: copy.range }));
    await user.click(screen.getByRole("option", { name: copy.custom }));
    const days = within(composer).getByRole("spinbutton", { name: copy.customDays });
    fireEvent.change(days, { target: { value: "91" } });
    expect(within(composer).getByRole("button", { name: copy.startBackground })).toBeDisabled();
    fireEvent.change(days, { target: { value: "29" } });
    await user.click(await within(composer).findByRole("button", { name: copy.startBackground }));
    const background = await screen.findByRole("region", { name: copy.background });
    const startError = await within(background).findByRole("alert");
    expect(startError).toHaveTextContent(copy.startUnconfirmed);
    expect(startError.closest('[data-rcl-slot="job-status"]')).toHaveAttribute("data-rcl-slot", "job-status");
    expect(startError.closest('[data-rcl-region="schedule-range"]')).toHaveAttribute("data-rcl-region-version", "1");
    expect(screen.getByRole("button", { name: copy.heading })).toBeDisabled();
    await user.click(within(background).getByRole("button", { name: copy.retryBackgroundStart }));
    const progress = await within(background).findByRole("progressbar", { name: copy.progress });
    expect(progress).toHaveValue(0);
    expect(progress.closest('[data-rcl-slot="job-status"]')).toHaveAttribute("data-rcl-slot", "job-status");
    expect(progress.closest('[data-rcl-region="schedule-range"]')).toHaveAttribute("data-rcl-region-version", "1");
    const command = vi.mocked(startSchedulePreview).mock.calls[0]?.[0];
    expect(command).toEqual({ ...scope, requestKey: expect.stringMatching(/^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/) });
    expect(vi.mocked(startSchedulePreview).mock.calls).toEqual([[command], [command]]);
    expect(previewSchedule).not.toHaveBeenCalled();
    expect(applyScheduleProposal).not.toHaveBeenCalled();

    await user.click(await within(background).findByRole("button", { name: copy.reviewBackground }, { timeout: 2500 }));
    const result = await screen.findByTestId(selectors.planPage.backlogProposal);
    expect(result.querySelector("time")).toHaveAttribute("datetime", "2026-12-22");
    expect(result.closest('[data-rcl-slot="proposal"]')).toHaveAttribute("data-rcl-slot", "proposal");
    expect(result.closest('[data-rcl-region="schedule-range"]')).toHaveAttribute("data-rcl-region-version", "1");
    expect(applyScheduleProposal).not.toHaveBeenCalled();
    await user.click(within(result).getByTestId(selectors.planPage.backlogApply));
    expect(applyScheduleProposal).toHaveBeenCalledWith({ proposalId: "proposal-1", expectedRevision: 7n, idempotencyKey: "proposal-1:apply" });
    expect(await screen.findByText(/Accepted 1 session/)).toHaveTextContent("Accepted 1 session");
    expect(screen.queryByRole("region", { name: copy.background })).not.toBeInTheDocument();
  });

  it("resumes a running preview when Plan opens and recovers a lost cancellation response", async () => {
    const user = userEvent.setup();
    const copy = strings.scheduleRange;
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse());
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    const running = create(SchedulePreviewJobSchema, { id: "job-running", state: "running", completed: 14, total: 250 });
    vi.mocked(fetchSchedulePreviewJob).mockResolvedValueOnce(running).mockRejectedValueOnce(new ConnectError("temporary", Code.Unavailable)).mockResolvedValue(running);
    vi.mocked(cancelSchedulePreviewJob).mockRejectedValueOnce(new ConnectError("response lost", Code.Unavailable))
      .mockResolvedValueOnce(create(SchedulePreviewJobSchema, { ...running, state: "canceled" }));
    renderWithProviders(<PlanPage />);

    const background = await screen.findByRole("region", { name: copy.background });
    expect(within(background).getByRole("progressbar")).toHaveValue(14);
    expect(await within(background).findByRole("alert", {}, { timeout: 2500 })).toHaveTextContent(copy.backgroundStatusError);
    await user.click(within(background).getByRole("button", { name: copy.cancelBackground }));
    expect(await within(background).findByText(copy.cancelError)).toBeVisible();
    await user.click(within(background).getByRole("button", { name: copy.cancelBackground }));
    expect(await within(background).findByRole("status")).toHaveTextContent(copy.backgroundCanceled);
    expect(vi.mocked(cancelSchedulePreviewJob).mock.calls).toEqual([["job-running"], ["job-running"]]);
    expect(startSchedulePreview).not.toHaveBeenCalled();
    expect(applyScheduleProposal).not.toHaveBeenCalled();
  });

  it("restores completed work after reload and pages a long review while preserving the selection", async () => {
    const user = userEvent.setup();
    const copy = strings.scheduleRange;
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse());
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    const placements = Array.from({ length: 21 }, (_, index) => ({
      workItemId: String(index), title: `Session ${index + 1}`, state: "feasible", localDate: "2026-12-25", startMinutes: 540, durationMinutes: 30,
    }));
    const job = create(SchedulePreviewJobSchema, {
      id: "resumed-ready", state: "ready", completed: 21, total: 21,
      input: { localDate: "2026-12-02", horizonDays: 90, startMinutes: 540, workItemIds: placements.map((placement) => placement.workItemId) },
      proposal: { id: "proposal-90", localDate: "2026-12-02", horizonEnd: "2027-03-01", placements, baseRevision: 7n, state: "feasible" },
    });
    vi.mocked(fetchSchedulePreviewJob).mockResolvedValue(job);
    vi.mocked(applyScheduleProposal).mockResolvedValue([create(AllocationSchema, { id: "accepted" })]);
    renderWithProviders(<PlanPage />);
    await user.click(await screen.findByRole("button", { name: copy.reviewBackground }));
    const result = screen.getByTestId(selectors.planPage.backlogProposal);
    expect(within(result).queryByText("Session 21")).not.toBeInTheDocument();
    await user.click(within(result).getByRole("button", { name: copy.clear }));
    expect(within(result).getByTestId(selectors.planPage.backlogApply)).toBeDisabled();
    expect(within(result).queryAllByRole("checkbox", { checked: true })).toHaveLength(0);
    await user.click(within(result).getByRole("button", { name: copy.selectAll }));
    expect(within(result).getAllByRole("checkbox", { checked: true })).toHaveLength(20);
    await user.click(within(result).getByRole("button", { name: copy.next }));
    await user.click(within(result).getByText("Session 21"));
    expect(within(result).getByRole("checkbox")).not.toBeChecked();
    await user.click(within(result).getByRole("button", { name: copy.previous }));
    expect(within(result).getAllByRole("checkbox")).toHaveLength(20);
    await user.click(within(result).getByTestId(selectors.planPage.backlogApply));
    expect(applyScheduleProposal).toHaveBeenCalledWith({
      proposalId: "proposal-90", expectedRevision: 7n, idempotencyKey: "proposal-90:apply",
      selectedWorkItemIds: placements.slice(0, 20).map((placement) => placement.workItemId),
    });
  });

  it("loads the extended candidate limit only on request and sends a large one-day scope to the worker", async () => {
    const user = userEvent.setup();
    const copy = strings.scheduleRange;
    const items = Array.from({ length: 1005 }, (_, index) => create(WorkItemSchema, {
      id: `wide-${index}`, title: `Work ${index}`, remainingMinutes: 30,
    }));
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse());
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchScheduleCandidates).mockResolvedValue(items.slice(0, 200));
    vi.mocked(fetchExtendedScheduleCandidates).mockResolvedValue(items);
    vi.mocked(startSchedulePreview).mockRejectedValue(new ConnectError("invalid scope", Code.InvalidArgument));
    renderWithProviders(<PlanPage />);

    await user.click(await screen.findByRole("tab", { name: "Day" }));
    await user.click(await screen.findByRole("button", { name: copy.heading }));
    const composer = screen.getByRole("region", { name: copy.heading });
    expect(await within(composer).findByRole("button", { name: copy.preview })).toBeEnabled();
    expect(fetchExtendedScheduleCandidates).not.toHaveBeenCalled();
    await user.click(within(composer).getByText(copy.selected));
    await user.click(within(composer).getByRole("button", { name: copy.expandCandidates }));
    await user.click(await within(composer).findByRole("button", { name: copy.startBackground }));
    expect(startSchedulePreview).toHaveBeenCalledWith(expect.objectContaining({
      horizonDays: 1, workItemIds: items.slice(0, 1000).map((item) => item.id),
    }));
    expect(await screen.findByRole("alert")).toHaveTextContent(copy.startError);
    expect(screen.getByRole("button", { name: copy.heading })).toBeEnabled();
    expect(previewSchedule).not.toHaveBeenCalled();
  });

  it("keeps a ready review open until discard is confirmed and restores keyboard focus", async () => {
    const user = userEvent.setup();
    const copy = strings.scheduleRange;
    const title = "Proposed work";
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse());
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    const ready = create(SchedulePreviewJobSchema, {
      id: "discard-ready", state: "ready", completed: 1, total: 1,
      input: { localDate: "2026-12-02", horizonDays: 90, startMinutes: 540, workItemIds: ["item"] },
      proposal: { id: "discard-draft", localDate: "2026-12-02", horizonEnd: "2027-03-01", baseRevision: 7n, state: "feasible",
        placements: [{ workItemId: "item", title, state: "feasible", localDate: "2026-12-25", startMinutes: 540, durationMinutes: 30 }] },
    });
    vi.mocked(fetchSchedulePreviewJob).mockResolvedValue(ready);
    vi.mocked(cancelSchedulePreviewJob).mockRejectedValueOnce(new ConnectError("response lost", Code.Unavailable))
      .mockResolvedValueOnce(create(SchedulePreviewJobSchema, { ...ready, state: "canceled", proposal: undefined }));
    renderWithProviders(<PlanPage />);

    await user.click(await screen.findByRole("button", { name: copy.reviewBackground }));
    const result = screen.getByTestId(selectors.planPage.backlogProposal);
    const discard = within(result).getByRole("button", { name: copy.discard });
    await user.click(discard);
    expect(await screen.findByText(copy.cancelError)).toBeVisible();
    expect(result).toBeVisible();
    expect(within(result).getByText(title)).toBeVisible();
    await user.click(discard);
    expect(await screen.findByText(copy.backgroundCanceled)).toBeVisible();
    expect(screen.queryByTestId(selectors.planPage.backlogProposal)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: copy.reviewBackground })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: copy.heading })).toHaveFocus();
    expect(vi.mocked(cancelSchedulePreviewJob).mock.calls).toEqual([[ready.id], [ready.id]]);
    expect(applyScheduleProposal).not.toHaveBeenCalled();
  });

  it("lets a user correct a rejected selection or refresh a stale range without reselecting excluded work", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-12-02T12:00:00-05:00"));
    const user = userEvent.setup();
    const copy = strings.scheduleRange;
    const items = ["Draft", "Review"].map((title) => create(WorkItemSchema, { id: title, title, remainingMinutes: 30 }));
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse());
    vi.mocked(fetchWorkItems).mockResolvedValue(items);
    vi.mocked(fetchScheduleCandidates).mockResolvedValue(items);
    const draft = {
      id: "first", localDate: "2026-12-02", horizonEnd: "2026-12-08", baseRevision: 2n,
      state: "feasible", placements: items.map((item) => ({
        workItemId: item.id, title: item.title, localDate: "2026-12-02", durationMinutes: 30, startMinutes: 540, state: "feasible",
      })),
    };
    vi.mocked(previewSchedule).mockResolvedValue(create(ScheduleProposalSchema, draft));
    renderWithProviders(<PlanPage />);

    await user.click(await screen.findByRole("tab", { name: "Week" }));
    await user.click(screen.getByRole("button", { name: copy.heading }));
    await user.click(await screen.findByRole("button", { name: copy.preview }));
    const result = await screen.findByTestId(selectors.planPage.backlogProposal);
    const [draftOption, reviewOption] = within(result).getAllByRole("checkbox");
    if (!draftOption || !reviewOption) throw new Error("Expected two proposed sessions");
    await user.click(draftOption);
    vi.mocked(applyScheduleProposal).mockRejectedValue(new ConnectError("Review depends on Draft.", Code.FailedPrecondition));
    await user.click(within(result).getByTestId(selectors.planPage.backlogApply));
    expect(await screen.findByRole("alert")).toHaveTextContent("Review depends on Draft.");
    expect(draftOption).toBeEnabled();
    expect(screen.queryByRole("button", { name: strings.pages.plan.applyRecovery.retrySameApply })).not.toBeInTheDocument();

    vi.mocked(applyScheduleProposal).mockRejectedValue(new ConnectError("schedule changed", Code.Aborted));
    await user.click(within(result).getByTestId(selectors.planPage.backlogApply));
    expect(await screen.findByRole("button", { name: copy.refresh })).toBeEnabled();
    expect(draftOption).toBeDisabled();
    vi.mocked(previewSchedule).mockResolvedValue(create(ScheduleProposalSchema, { ...draft, id: "fresh", baseRevision: 3n }));
    await user.click(screen.getByRole("button", { name: copy.refresh }));
    expect(vi.mocked(previewSchedule).mock.calls).toEqual([
      [{ localDate: draft.localDate, horizonDays: 7, startMinutes: 540, workItemIds: ["Draft", "Review"] }],
      [{ localDate: draft.localDate, horizonDays: 7, startMinutes: 540, workItemIds: ["Draft", "Review"] }],
    ]);
    expect(draftOption).toBeEnabled();
    expect(draftOption).not.toBeChecked();
    expect(reviewOption).toBeChecked();
  });

  it("keeps a failed backlog preview explicit", async () => {
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 480, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "work-1", title: "Draft", remainingMinutes: 45 }), create(WorkItemSchema, { id: "work-2", title: "Review", remainingMinutes: 30 })]);
    vi.mocked(previewSchedule).mockRejectedValue(new Error("offline"));
    renderWithProviders(<PlanPage />);
    await userEvent.click(await screen.findByRole("button", { name: "Preview next 3" }));
    expect(await screen.findByText(/could not be previewed/)).toHaveTextContent("could not be previewed");
  });

  it("applies only selected sessions and shows a reverse preview when later edits prevent undo", async () => {
    const items = [
      create(WorkItemSchema, { id: "draft", title: "Draft", remainingMinutes: 45 }),
      create(WorkItemSchema, { id: "review", title: "Review", remainingMinutes: 30 }),
    ];
    vi.mocked(fetchWorkItems).mockResolvedValue(items);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse());
    vi.mocked(previewSchedule).mockResolvedValue(create(ScheduleProposalSchema, {
      id: "schedule", baseRevision: 2n, state: "feasible",
      placements: items.map((item) => ({ workItemId: item.id, title: item.title, durationMinutes: item.remainingMinutes, startMinutes: 540, state: "feasible" })),
    }));
    const changed = create(AllocationSchema, { id: "accepted", title: "Review", durationMinutes: 30, localDate: "2026-12-02", startMinutes: 600 });
    vi.mocked(applyScheduleProposal).mockResolvedValue([changed]);
    vi.mocked(undoProposal).mockResolvedValue(create(UndoProposalResponseSchema, { reversePreview: [changed] }));
    const user = userEvent.setup();
    renderWithProviders(<PlanPage />);

    await user.click(await screen.findByRole("button", { name: "Preview next 3" }));
    const preview = screen.getByRole("region", { name: strings.schedulePlanning.previewRegion });
    const [firstSession] = within(preview).getAllByRole("checkbox", { name: strings.schedulePlanning.include });
    if (!firstSession) throw new Error("No selectable sessions in the schedule preview");
    await user.click(firstSession);
    await user.click(screen.getByRole("button", { name: strings.schedulePlanning.acceptSelection }));
    expect(applyScheduleProposal).toHaveBeenCalledWith({ proposalId: "schedule", expectedRevision: 2n, idempotencyKey: "schedule:apply", selectedWorkItemIds: ["review"] });
    await user.click(await screen.findByRole("button", { name: strings.schedulePlanning.undo }));
    expect(undoProposal).toHaveBeenCalledWith({ proposalId: "schedule", idempotencyKey: "schedule:ui-undo" });
    expect(await screen.findByRole("region", { name: strings.schedulePlanning.reverseRegion })).toHaveTextContent("Review");
    expect(screen.queryByText(/Placement undone/)).not.toBeInTheDocument();
  });

  it("keeps a failed backlog apply explicit", async () => {
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 480, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "work-1", title: "Draft", remainingMinutes: 45 }), create(WorkItemSchema, { id: "work-2", title: "Review", remainingMinutes: 30 })]);
    vi.mocked(previewSchedule).mockResolvedValue(create(ScheduleProposalSchema, {
      id: "schedule-1", state: "feasible", baseRevision: 2n, reason: "Placed all 2 selected work items.",
      placements: [
        { workItemId: "work-1", title: "Draft", state: "feasible", startMinutes: 540, durationMinutes: 45, reason: "First feasible" },
      ],
    }));
    vi.mocked(applyScheduleProposal).mockRejectedValue(new ConnectError("schedule revision changed", Code.Aborted));
    renderWithProviders(<PlanPage />);
    await userEvent.click(await screen.findByTestId(selectors.planPage.backlogPreview));
    await userEvent.click(screen.getByTestId(selectors.planPage.backlogApply));
    expect(await screen.findByText(strings.pages.plan.applyRecovery.backlogApplyStale)).toBeInTheDocument();
    expect(screen.getByTestId(selectors.planPage.backlogProposal)).toHaveTextContent("Placed all 2 selected work items.");
    expect(screen.getByRole("button", { name: strings.pages.plan.applyRecovery.refreshBacklogProposal })).toBeInTheDocument();
    expect(screen.queryByTestId(selectors.planPage.backlogApply)).not.toBeInTheDocument();
  });

  it("retries an uncertain schedule apply with the same key before offering a new preview", async () => {
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 60, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "work-1", title: "Draft", remainingMinutes: 45 }), create(WorkItemSchema, { id: "work-2", title: "Review", remainingMinutes: 30 })]);
    vi.mocked(previewSchedule).mockResolvedValue(create(ScheduleProposalSchema, {
      id: "schedule-1", state: "feasible", baseRevision: 2n, reason: "Placed all selected work items.",
      placements: [
        { workItemId: "work-1", title: "Draft", state: "feasible", startMinutes: 540, durationMinutes: 45, reason: "First feasible" },
        { workItemId: "work-2", title: "Review", state: "feasible", startMinutes: 585, durationMinutes: 30, reason: "First feasible" },
      ],
    }));
    vi.mocked(applyScheduleProposal).mockRejectedValueOnce(new ConnectError("connection lost", Code.Unavailable)).mockResolvedValueOnce([create(AllocationSchema, { id: "a-1" }), create(AllocationSchema, { id: "a-2" })]);
    renderWithProviders(<PlanPage />);
    await userEvent.click(await screen.findByTestId(selectors.planPage.backlogPreview));
    await userEvent.click(screen.getByTestId(selectors.planPage.backlogApply));
    expect(await screen.findByText(strings.pages.plan.applyRecovery.backlogApplyUncertain)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: strings.pages.plan.applyRecovery.retrySameApply })).toBeInTheDocument();
    expect(screen.getByTestId(selectors.planPage.backlogPreview)).toBeDisabled();
    await userEvent.click(screen.getByRole("button", { name: strings.pages.plan.applyRecovery.retrySameApply }));
    await waitFor(() => expect(applyScheduleProposal).toHaveBeenCalledTimes(2));
    expect(applyScheduleProposal).toHaveBeenNthCalledWith(1, { proposalId: "schedule-1", expectedRevision: 2n, idempotencyKey: "schedule-1:apply" });
    expect(applyScheduleProposal).toHaveBeenNthCalledWith(2, { proposalId: "schedule-1", expectedRevision: 2n, idempotencyKey: "schedule-1:apply" });
    expect(await screen.findByText(/Accepted 2 sessions/)).toHaveTextContent("Accepted 2 sessions");
  });

  it("projects accepted allocations as a week and native events as a month", async () => {
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 480, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchAllocations).mockResolvedValue(create(ListAllocationsResponseSchema, { allocations: [
      { id: "allocation-2", localDate: "2026-09-22", title: "Review the brief", startMinutes: 660, durationMinutes: 30, sourceLabel: "Daily" },
      { id: "allocation-3", localDate: "2026-09-22", title: "Prepare review notes", startMinutes: 720, durationMinutes: 45, sourceLabel: "Portfolio" },
      { id: "allocation-4", localDate: "2026-09-23", title: "Revise the schedule", startMinutes: 540, durationMinutes: 60, sourceLabel: "Planner" },
      { id: "allocation-5", localDate: "2026-09-23", title: "Send the update", startMinutes: 630, durationMinutes: 30, sourceLabel: "Daily" },
      { id: "allocation-6", localDate: "2026-09-24", title: "Check the handoff", startMinutes: 600, durationMinutes: 30, sourceLabel: "Portfolio" },
    ] }));
    renderWithProviders(<PlanPage />);
    await userEvent.click(await screen.findByRole("tab", { name: "Week" }));
    expect(await screen.findByRole("heading", { name: "Tue, Sep 22" })).toBeInTheDocument();
    expect(screen.getByText("Review the brief")).toBeInTheDocument();
    expect(screen.getByText("11:00")).toBeInTheDocument();
    expect(screen.getAllByText(new RegExp(strings.planRanges.duration))).toHaveLength(5);
    expect(screen.getByText("Prepare review notes")).toBeInTheDocument();
    expect(screen.getByText("Revise the schedule")).toBeInTheDocument();
    expect(screen.getByText("Send the update")).toBeInTheDocument();
    expect(screen.getByText("Check the handoff")).toBeInTheDocument();
    await expectNoA11yViolations(screen.getByTestId(selectors.pages.plan));
    await userEvent.click(screen.getByRole("tab", { name: "Agenda" }));
    expect(await screen.findByRole("heading", { name: strings.planRanges.upcoming })).toBeInTheDocument();
    const now = new Date();
    const monthStart = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-01`;
    vi.mocked(fetchCalendarEvents).mockResolvedValue([{
      id: "native-month-event", title: "Native month event", subject: "synthetic owner", notes: "", availability: "busy", timezone: "America/New_York", all_day: true,
      start_date: monthStart, end_date_exclusive: `${monthStart.slice(0, 8)}02`, start_at: "", end_at: "", provider: "", provider_calendar_id: "", provider_event_id: "", occurrence_id: "", revision: 1,
      created_at: "2026-10-01T12:00:00Z", updated_at: "2026-10-01T12:00:00Z",
    }]);
    await userEvent.click(screen.getByRole("tab", { name: "Month" }));
    expect(await screen.findByLabelText(/dates$/)).toBeInTheDocument();
    expect(await screen.findByRole("button", { name: /Edit Native month event, event native-month-event/ })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("tab", { name: "Timeline" }));
    expect(await screen.findByLabelText(strings.planRanges.timeline)).toBeInTheDocument();
    expect(screen.getByText("Review the brief")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("tab", { name: "Day" }));
    expect(screen.getByText(strings.capacityAccounting.occupied)).toBeInTheDocument();
  });

  it("does not turn a range outage into an empty state", async () => {
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 480, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchAllocations).mockRejectedValue(new Error("offline"));
    renderWithProviders(<PlanPage />);
    await userEvent.click(await screen.findByRole("tab", { name: "Agenda" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(strings.planRanges.error);
  });

  it("creates a local-time routine and shows its generated rhythm", async () => {
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 480, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchRoutines).mockResolvedValue([]);
    vi.mocked(fetchRoutineOccurrences).mockResolvedValue([]);
    vi.mocked(createRoutine).mockResolvedValue(create(RoutineSchema, { id: "routine-1", title: "Morning run", kind: "fixed", durationMinutes: 30 }));
    renderWithProviders(<PlanPage />);
    expect(await screen.findByLabelText("Routine start")).toBeInTheDocument();
    expect(screen.getByLabelText("Routine minutes")).toBeInTheDocument();
    await userEvent.type(await screen.findByLabelText("Routine title"), "Morning run");
    await userEvent.click(screen.getByRole("button", { name: "Add routine" }));
    await waitFor(() => expect(createRoutine).toHaveBeenCalledWith(expect.objectContaining({ title: "Morning run", kind: "fixed", weekdays: [1] })));
    expect(await screen.findByText(/Routine saved/)).toHaveTextContent("Routine saved");
  });

  it("skips one generated occurrence without changing the series", async () => {
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 480, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchRoutines).mockResolvedValue([create(RoutineSchema, { id: "routine-1", title: "Morning run", kind: "fixed", revision: 3n, durationMinutes: 30 })]);
    vi.mocked(fetchRoutineOccurrences).mockResolvedValue([create(RoutineOccurrenceSchema, { routineId: "routine-1", localDate: "2026-09-21", title: "Morning run", durationMinutes: 30 })]);
    vi.mocked(skipRoutineOccurrence).mockResolvedValue();
    renderWithProviders(<PlanPage />);
    await userEvent.click(await screen.findByRole("button", { name: "Skip once" }));
    expect(skipRoutineOccurrence).toHaveBeenCalledWith({ routineId: "routine-1", localDate: "2026-09-21", expectedRevision: 3n });
    expect(await screen.findByText(/Occurrence skipped/)).toHaveTextContent("Occurrence skipped");
  });

  it("moves one generated occurrence without changing the series", async () => {
    vi.mocked(fetchTodayAllocations).mockResolvedValue(todayResponse({ plannedMinutes: 0, availableMinutes: 480, breathingRoomMinutes: 480, allocations: [] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchRoutines).mockResolvedValue([create(RoutineSchema, { id: "routine-1", title: "Morning run", kind: "fixed", revision: 3n, durationMinutes: 30 }) ]);
    vi.mocked(fetchRoutineOccurrences).mockResolvedValue([create(RoutineOccurrenceSchema, { routineId: "routine-1", localDate: "2026-09-21", title: "Morning run", startMinute: 540, durationMinutes: 30 }) ]);
    vi.mocked(rescheduleRoutineOccurrence).mockResolvedValue();
    renderWithProviders(<PlanPage />);
    await userEvent.click(await screen.findByRole("button", { name: "Move +30m" }));
    expect(rescheduleRoutineOccurrence).toHaveBeenCalledWith({ routineId: "routine-1", localDate: "2026-09-21", startMinute: 570, expectedRevision: 3n });
    expect(await screen.findByText(/moved 30 minutes/)).toHaveTextContent("moved 30 minutes");
  });

  it("explains why a routine has a shifted or repeated local time", async () => {
    vi.mocked(fetchRoutineOccurrences).mockResolvedValue([
      create(RoutineOccurrenceSchema, { routineId: "routine-one", localDate: "2026-03-08", title: "Morning run", startMinute: 210, durationMinutes: 30, temporalAdjustment: "shifted_forward" }),
      create(RoutineOccurrenceSchema, { routineId: "routine-two", localDate: "2026-11-01", title: "Early lights", startMinute: 90, durationMinutes: 30, temporalAdjustment: "earlier_fold" }),
    ]);
    renderWithProviders(<PlanPage />);
    const occurrences = await screen.findByLabelText("Upcoming routine occurrences");
    expect(occurrences).toHaveTextContent(/2026-03-08 · 03:30.*Moved forward for daylight saving/);
    expect(occurrences).toHaveTextContent(/2026-11-01 · 01:30.*First occurrence of a repeated time/);
  });
});
