import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { create } from "@bufbuild/protobuf";
import { AllocationSchema, ListAllocationsResponseSchema, ListTodayAllocationsResponseSchema, PlacementProposalSchema } from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";
import { WorkItemSchema, WorkSessionPolicyViewSchema } from "@vrooli/proto-types/personal-planner/v1/work/work_pb";
import { CommitmentWorkLinksSchema } from "@vrooli/proto-types/personal-planner/v1/commitments/commitments_pb";
import { ForecastSchema } from "@vrooli/proto-types/personal-planner/v1/forecasts/forecasts_pb";
import { cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { applyAllocationProposal, fetchAllocations, fetchCalendarEvents, fetchRoutineOccurrences, fetchRoutines, fetchSchedulePreviewJob, fetchTodayAllocations, previewAllocation } from "../api/calendar";
import { fetchWorkItems, fetchWorkItemsForLinking, fetchScheduleCandidates, fetchExtendedScheduleCandidates, workSessionPolicyQuery } from "../api/work";
import { fetchCommitments, fetchCommitmentRevisions, fetchCommitmentWorkLinks } from "../api/commitments";
import { fetchForecast, fetchForecastHistory } from "../api/forecasts";
import { i18n, setLocale } from "../i18n";
import { renderWithProviders } from "../test-utils";
import { PlanPage } from "./PlanPage";

vi.mock("../api/calendar", async (importOriginal) => ({
  ...await importOriginal<typeof import("../api/calendar")>(),
  fetchCalendarEvent: vi.fn(), fetchTodayAllocations: vi.fn(), fetchAllocations: vi.fn(), fetchCalendarEvents: vi.fn(),
  applyAllocationProposal: vi.fn(), applyScheduleProposal: vi.fn(), previewAllocation: vi.fn(), previewSchedule: vi.fn(),
  fetchRoutines: vi.fn(), changeAllocation: vi.fn(), createAllocation: vi.fn(), createRoutine: vi.fn(),
  fetchRoutineOccurrences: vi.fn(), rescheduleRoutineOccurrence: vi.fn(), skipRoutineOccurrence: vi.fn(), undoProposal: vi.fn(),
  fetchSchedulePreviewJob: vi.fn(), startSchedulePreview: vi.fn(), cancelSchedulePreviewJob: vi.fn(),
}));
vi.mock("../api/work", () => ({
  fetchWorkItems: vi.fn(), fetchWorkItemsForLinking: vi.fn(), fetchScheduleCandidates: vi.fn(), fetchExtendedScheduleCandidates: vi.fn(),
  MAX_SCHEDULE_CANDIDATES: 200, MAX_EXTENDED_SCHEDULE_CANDIDATES: 1000,
  updateWorkEstimate: vi.fn(), setWorkSessionPolicy: vi.fn(), workSessionPolicyQuery: vi.fn(),
}));
vi.mock("../api/commitments", () => ({ createCommitment: vi.fn(), fetchCommitmentRevisions: vi.fn(), fetchCommitmentWorkLinks: vi.fn(), fetchCommitments: vi.fn(), reviseCommitment: vi.fn(), updateCommitmentState: vi.fn() }));
vi.mock("../api/forecasts", () => ({ fetchForecast: vi.fn(), fetchForecastHistory: vi.fn() }));
vi.mock("../api/portfolioRead", async (importOriginal) => ({
  ...await importOriginal<typeof import("../api/portfolioRead")>(),
  fetchPortfolioProjection: vi.fn().mockResolvedValue(null),
  refreshPortfolioSchedule: vi.fn().mockResolvedValue({ observation: { state: "unavailable", freshness: "unknown", availability: "unavailable", completeness: "unknown" }, lastGood: null }),
}));

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

beforeEach(() => {
  vi.mocked(fetchAllocations).mockResolvedValue(create(ListAllocationsResponseSchema));
  vi.mocked(fetchCalendarEvents).mockResolvedValue([]);
  vi.mocked(fetchRoutines).mockResolvedValue([]);
  vi.mocked(fetchRoutineOccurrences).mockResolvedValue([]);
  vi.mocked(fetchCommitments).mockResolvedValue([]);
  vi.mocked(fetchCommitmentRevisions).mockResolvedValue([]);
  vi.mocked(fetchCommitmentWorkLinks).mockResolvedValue(create(CommitmentWorkLinksSchema));
  vi.mocked(fetchForecast).mockResolvedValue(create(ForecastSchema, { centralFinish: "2026-10-02", cautiousFinish: "2026-10-03", resultState: "feasible_in_scenario", riskState: "on_track", explanation: "Known work fits.", horizonStart: "2026-10-01", horizonEnd: "2026-10-28", knownWorkMinutes: 60n, reserveMinutes: 1680n, freshness: "current" }));
  vi.mocked(fetchForecastHistory).mockResolvedValue([]);
  vi.mocked(fetchWorkItemsForLinking).mockResolvedValue([]);
  vi.mocked(fetchScheduleCandidates).mockResolvedValue([]);
  vi.mocked(fetchExtendedScheduleCandidates).mockResolvedValue([]);
  vi.mocked(workSessionPolicyQuery).mockImplementation((id) => ({ queryKey: ["work-session-policy", id], queryFn: async () => create(WorkSessionPolicyViewSchema), refetchOnWindowFocus: false }));
  vi.mocked(fetchSchedulePreviewJob).mockResolvedValue(null);
});

describe("PP9 Planner allocation proposal review", () => {
  it("keeps accepted work unchanged when a proposal is previewed or abandoned, then applies only after explicit acceptance", async () => {
    await setLocale("en");
    const existing = {
      id: "accepted-keep", workItemId: "existing-work", title: "Already accepted", localDate: "2026-12-11",
      startMinutes: 600, durationMinutes: 30, sourceLabel: "Planner", state: "accepted", revision: 3n, locked: true,
    };
    vi.mocked(fetchTodayAllocations).mockResolvedValue(create(ListTodayAllocationsResponseSchema, {
      localDate: "2026-12-11", timezone: "UTC", plannedMinutes: 30, availableMinutes: 450, breathingRoomMinutes: 60,
      allocations: [existing],
    }));
    vi.mocked(fetchAllocations).mockResolvedValue(create(ListAllocationsResponseSchema, { allocations: [existing] }));
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "new-work", title: "New work", remainingMinutes: 45 })]);
    vi.mocked(previewAllocation)
      .mockResolvedValueOnce(create(PlacementProposalSchema, { id: "proposal-abandoned", baseRevision: 3n, state: "feasible", startMinutes: 810, durationMinutes: 45, reason: "Requested time is available." }))
      .mockResolvedValueOnce(create(PlacementProposalSchema, { id: "proposal-accepted", baseRevision: 3n, state: "feasible", startMinutes: 810, durationMinutes: 45, reason: "Requested time is available." }));
    vi.mocked(applyAllocationProposal).mockResolvedValue(create(AllocationSchema, {
      id: "new-accepted", workItemId: "new-work", title: "New work", localDate: "2026-12-11",
      startMinutes: 810, durationMinutes: 45, state: "accepted", revision: 4n,
    }));

    const user = userEvent.setup();
    renderWithProviders(<PlanPage />);
    await user.click(await screen.findByRole("tab", { name: "Capacity" }));
    expect(fetchTodayAllocations).toHaveBeenCalled();
    expect(await screen.findByText(/Already accepted/)).toBeVisible();
    await user.click(screen.getByRole("tab", { name: "Day" }));

    await user.click(await screen.findByRole("button", { name: i18n.t("pages.plan.applyRecovery.previewPlacement") }));
    expect(await screen.findByText("PROPOSED · NOT ACCEPTED")).toBeVisible();
    await user.click(screen.getByRole("tab", { name: "Capacity" }));
    expect(screen.getByText(/Already accepted/)).toBeVisible();
    expect(applyAllocationProposal).not.toHaveBeenCalled();

    // Changing the draft abandons the unaccepted proposal; it must not move or replace accepted work.
    await user.click(screen.getByRole("tab", { name: "Day" }));
    await userEvent.clear(screen.getByLabelText("Start"));
    await userEvent.type(screen.getByLabelText("Start"), "14:00");
    expect(screen.queryByText("PROPOSED · NOT ACCEPTED")).not.toBeInTheDocument();
    await user.click(screen.getByRole("tab", { name: "Capacity" }));
    expect(screen.getByText(/Already accepted/)).toBeVisible();
    expect(applyAllocationProposal).not.toHaveBeenCalled();

    await user.click(screen.getByRole("tab", { name: "Day" }));
    await user.click(screen.getByRole("button", { name: i18n.t("pages.plan.applyRecovery.previewPlacement") }));
    await user.click(await screen.findByRole("button", { name: "Accept 13:30" }));
    expect(applyAllocationProposal).toHaveBeenCalledWith({
      proposalId: "proposal-accepted", expectedRevision: 3n, idempotencyKey: "proposal-accepted:apply",
    });
    expect(await screen.findByText(/Placed on today’s accepted schedule/)).toBeVisible();
  });
});
