import { DailySummarySchema, ReviewReflectionSchema, WeeklySummarySchema } from "@vrooli/proto-types/personal-planner/v1/review/review_pb";
import { AllocationSchema, ListAllocationsResponseSchema, ListTodayAllocationsResponseSchema } from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";
import { PlanningProfileSchema } from "@vrooli/proto-types/personal-planner/v1/workspace/workspace_pb";
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { fetchDailyReview, fetchReflection, fetchWeeklyReview, fetchWin, saveReflection, saveWin } from "../api/review";
import { fetchPauseReasons, fetchSessionNotes } from "../api/focus";
import { carryForwardAllocation, fetchAllocations, fetchTodayAllocations } from "../api/calendar";
import { fetchPlanningProfile } from "../api/workspace";
import { strings } from "../consts/strings";
import { setLocale, i18n } from "../i18n";
import { renderWithProviders } from "../test-utils";
import { ReviewPage } from "./ReviewPage";

vi.mock("../api/review", () => ({ fetchCalibration: vi.fn().mockResolvedValue(null), fetchDailyReview: vi.fn(), fetchReflection: vi.fn(), fetchWeeklyReview: vi.fn(), fetchWin: vi.fn(), saveReflection: vi.fn(), saveWin: vi.fn() }));
vi.mock("../api/calendar", () => ({ carryForwardAllocation: vi.fn(), fetchAllocations: vi.fn(), fetchTodayAllocations: vi.fn() }));
vi.mock("../api/focus", () => ({ fetchSessionNotes: vi.fn().mockResolvedValue([]), fetchPauseReasons: vi.fn().mockResolvedValue([]) }));
vi.mock("../api/workspace", () => ({ fetchPlanningProfile: vi.fn() }));
afterEach(() => { cleanup(); vi.clearAllMocks(); });
beforeEach(async () => {
  await setLocale("en");
  vi.mocked(fetchPlanningProfile).mockResolvedValue(create(PlanningProfileSchema, { weekStart: "monday" }));
  vi.mocked(fetchAllocations).mockResolvedValue(create(ListAllocationsResponseSchema));
  vi.mocked(fetchTodayAllocations).mockResolvedValue(create(ListTodayAllocationsResponseSchema, { availableMinutes: 360, breathingRoomMinutes: 360, allocations: [] }));
  vi.mocked(fetchReflection).mockResolvedValue(create(ReviewReflectionSchema, { localDate: "2026-09-19", text: "", updatedAt: "" }));
  vi.mocked(fetchWin).mockResolvedValue({ localDate: "2026-09-19", text: "", updatedAt: "" });
});

function dailySummary(overrides: MessageInitShape<typeof DailySummarySchema> = {}) {
  return create(DailySummarySchema, { localDate: "2026-09-19", ...overrides });
}

const copy = strings.review;
const coverageNote = "Recorded focus is measured.";
const measuredSummary = dailySummary({
  recordedActiveMinutes: 25n, focusSessionCount: 1n, activeGoalCount: 2n,
  coverageNote,
});

describe("ReviewPage", () => {
  it("shows measured activity and unknown coverage separately", async () => {
    vi.mocked(fetchDailyReview).mockResolvedValue(measuredSummary);
    renderWithProviders(<ReviewPage />);
    expect(await screen.findByText(i18n.t(strings.capacityAccounting.minutes, { minutes: 25 }))).toBeInTheDocument();
    expect(screen.getByText(coverageNote)).toBeInTheDocument();
    expect(screen.getByText(/Unrecorded: unknown/)).toBeInTheDocument();
    expect(fetchDailyReview).toHaveBeenCalledWith("");
  });

  it("renders persisted focus notes and pause reasons in the daily review", async () => {
    vi.mocked(fetchDailyReview).mockResolvedValue(measuredSummary);
    const note = "Finished the outline.";
    vi.mocked(fetchSessionNotes).mockResolvedValue([{ sessionId: "session-1", localDate: "2026-09-19", note, updatedAt: "2026-09-19T10:00:00Z" }]);
    vi.mocked(fetchPauseReasons).mockResolvedValue([{ id: "pause-1", sessionId: "session-1", localDate: "2026-09-19", reason: "interrupted", recordedAt: "2026-09-19T10:00:00Z" }]);
    renderWithProviders(<ReviewPage />);
    expect(await screen.findByText(note)).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: i18n.t(copy.pauseHeading) })).getByText(i18n.t(strings.focusGuidance.interrupted))).toBeInTheDocument();
  });

  it("localizes Arabic coverage from typed timer evidence and preserves the note text", async () => {
    await setLocale("ar");
    const earlierNote = "Legacy English prose";
    const note = "Keep the original wording.";
    vi.mocked(fetchDailyReview).mockResolvedValue(dailySummary({
      coverageNote: earlierNote,
      coverage: { unconfirmedSecondsOnDay: 30n, unconfirmedSecondsFromSessionsStartedOnDay: 90n },
    }));
    vi.mocked(fetchSessionNotes).mockResolvedValue([{
      sessionId: "session-1", localDate: "2026-09-19", note, updatedAt: "2026-09-19T10:00:00Z",
    }]);
    renderWithProviders(<ReviewPage />);
    expect(await screen.findByText(/وقت المؤقّت الذي ينتظر التأكيد في هذا اليوم يبلغ [0٠] دقيقة/)).toHaveTextContent(
      /إجمالي الوقت الذي ينتظر التأكيد في الجلسات التي بدأت في هذا اليوم يبلغ [1١] دقيقة/,
    );
    expect(screen.queryByText(earlierNote)).not.toBeInTheDocument();
    expect(await screen.findByText(note)).toHaveAttribute("dir", "auto");
    expect(screen.getByRole("button", { name: i18n.t(copy.previousDay) })).toBeInTheDocument();
    expect(document.documentElement.dir).toBe("rtl");
  });

  it("lets the user review an adjacent local day", async () => {
    const note = "No recorded activity.";
    vi.mocked(fetchDailyReview).mockResolvedValue(dailySummary({ coverageNote: note }));
    renderWithProviders(<ReviewPage />);
    await screen.findByText(note);
    await userEvent.click(screen.getByRole("button", { name: i18n.t(copy.previousDay) }));
    expect(fetchDailyReview).toHaveBeenCalledTimes(2);
    expect(vi.mocked(fetchDailyReview).mock.calls[1]?.[0]).not.toBe(vi.mocked(fetchDailyReview).mock.calls[0]?.[0]);
  });

  it("opens and carries from the workspace's current date", async () => {
    const note = "Workspace is already on the next date.";
    vi.mocked(fetchDailyReview).mockImplementation((date) => Promise.resolve(dailySummary({
      localDate: date || "2031-01-01",
      coverageNote: note,
    })));
    renderWithProviders(<ReviewPage />);
    expect(await screen.findByText(note)).toBeInTheDocument();
    expect(screen.getByLabelText(i18n.t(copy.day))).toHaveValue("2031-01-01");
    expect(screen.getByLabelText(i18n.t(copy.carry.target))).toHaveValue("2031-01-02");
    await waitFor(() => expect(fetchReflection).toHaveBeenCalledWith("2031-01-01"));
    await userEvent.click(screen.getByRole("button", { name: i18n.t(copy.previousDay) }));
    expect(await screen.findByLabelText(i18n.t(copy.reflection.label))).toBeInTheDocument();
    expect(screen.getByLabelText(i18n.t(copy.day))).toHaveValue("2030-12-31");
    expect(fetchDailyReview).toHaveBeenLastCalledWith("2030-12-31");
  });

  it("does not hide a review outage", async () => {
    vi.mocked(fetchDailyReview).mockRejectedValue(new Error("offline"));
    renderWithProviders(<ReviewPage />);
    expect(await screen.findByRole("alert")).toHaveTextContent("Review data is unavailable");
  });

  it("shows a weekly planned-versus-recorded table", async () => {
    vi.mocked(fetchDailyReview).mockResolvedValue(dailySummary({ coverageNote: "Daily." }));
    vi.mocked(fetchWeeklyReview).mockResolvedValue(create(WeeklySummarySchema, {
      weekStartLocalDate: "2026-09-14",
      days: [{
        localDate: "2026-09-15", plannedMinutes: 120n, recordedActiveMinutes: 90n,
        focusSessionCount: 2n, activeGoalCount: 1n, coverageNote: "Weekly.",
      }],
      plannedMinutes: 120n, recordedActiveMinutes: 90n, focusSessionCount: 2n, activeGoalCount: 1n,
      coverageNote: "Weekly coverage remains explicit.",
    }));
    renderWithProviders(<ReviewPage />);
    await userEvent.click(screen.getByRole("tab", { name: i18n.t(copy.week) }));
    expect(await screen.findByRole("table")).toBeInTheDocument();
    const renderedDate = "Sep 15, 2026";
    expect(screen.getByText(renderedDate)).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.review.weeklyCoverage))).toBeInTheDocument();
    expect(fetchWeeklyReview).toHaveBeenCalledWith(expect.stringMatching(/^\d{4}-\d{2}-\d{2}$/));
  });

  it("uses the workspace's Sunday preference for the selected week and its adjacent weeks", async () => {
    vi.mocked(fetchPlanningProfile).mockResolvedValue(create(PlanningProfileSchema, { weekStart: "sunday" }));
    vi.mocked(fetchDailyReview).mockResolvedValue(dailySummary({ localDate: "2026-11-01" }));
    vi.mocked(fetchWeeklyReview).mockImplementation((weekStartLocalDate) => Promise.resolve(create(WeeklySummarySchema, { weekStartLocalDate })));
    renderWithProviders(<ReviewPage />);
    await userEvent.click(screen.getByRole("tab", { name: i18n.t(copy.week) }));
    await screen.findByRole("table");
    expect(screen.getByLabelText(i18n.t(copy.weekStarting))).toHaveValue("2026-11-01");
    await userEvent.click(screen.getByRole("button", { name: i18n.t(copy.previousWeek) }));
    await waitFor(() => expect(fetchWeeklyReview).toHaveBeenLastCalledWith("2026-10-25"));
    expect(screen.getByLabelText(i18n.t(copy.weekStarting))).toHaveValue("2026-10-25");
  });

  it("offers selective carry-forward with a target-day capacity preview", async () => {
    const completedTitle = "Finished";
    vi.mocked(fetchDailyReview).mockResolvedValue(dailySummary({ plannedMinutes: 45n, coverageNote: "Coverage." }));
    vi.mocked(fetchAllocations).mockResolvedValue(create(ListAllocationsResponseSchema, { allocations: [
      { id: "allocation-1", title: "Draft", startMinutes: 600, durationMinutes: 20 },
      { id: "allocation-locked", title: "Protected draft", dated: true, startMinutes: -1, durationMinutes: 15, locked: true },
      { id: "allocation-complete", title: completedTitle, startMinutes: 620, durationMinutes: 25, workCompleted: true },
    ] }));
    vi.mocked(carryForwardAllocation).mockResolvedValue(create(AllocationSchema, { id: "allocation-2", carriedFromId: "allocation-1" }));
    renderWithProviders(<ReviewPage />);
    const capacity = i18n.t(strings.capacityAccounting.minutes, { minutes: 360 });
    expect(await screen.findByText(i18n.t(copy.carry.capacity, { available: capacity, reserve: capacity }))).toBeInTheDocument();
    expect(document.querySelector(".review-unknown")).toHaveTextContent("Planned: 45 min");
    expect(screen.queryByText(completedTitle)).not.toBeInTheDocument();
    const protectedTitle = "Protected draft";
    const lockedRow = screen.getAllByRole("article").find((row) => within(row).queryByText(protectedTitle));
    expect(lockedRow).toHaveTextContent(i18n.t(strings.schedulePlanning.locked));
    expect(lockedRow).toHaveTextContent(i18n.t(strings.schedulePlanning.withoutStart));
    const carry = screen.getByRole("button", { name: i18n.t(copy.carry.move) });
    expect(carry).toHaveAccessibleDescription("Draft");
    await userEvent.click(carry);
    expect(carryForwardAllocation).toHaveBeenCalledWith(expect.objectContaining({ allocationId: "allocation-1", targetLocalDate: expect.stringMatching(/^\d{4}-\d{2}-\d{2}$/), startMinutes: 600, reasonCode: "deprioritized" }));
    expect(await screen.findByText(/Carried forward once/)).toBeInTheDocument();
  });

  it("shows a delayed carry confirmation only on the source day", async () => {
    const sourceDate = "2026-09-19";
    vi.mocked(fetchDailyReview).mockImplementation((date) => Promise.resolve(dailySummary({ localDate: date || sourceDate })));
    vi.mocked(fetchAllocations).mockImplementation((date) => Promise.resolve(create(ListAllocationsResponseSchema, {
      allocations: date === sourceDate ? [{ id: "allocation-1", title: "Original task", startMinutes: 600, durationMinutes: 20 }] : [],
    })));
    let release: (() => void) | undefined;
    vi.mocked(carryForwardAllocation).mockImplementationOnce(() => new Promise((resolve) => {
      release = () => resolve(create(AllocationSchema, { id: "carried-allocation" }));
    }));
    renderWithProviders(<ReviewPage />);
    await userEvent.click(await screen.findByRole("button", { name: i18n.t(copy.carry.move) }));
    expect(carryForwardAllocation).toHaveBeenCalledWith(expect.objectContaining({ allocationId: "allocation-1", targetLocalDate: "2026-09-20" }));
    await userEvent.click(screen.getByRole("button", { name: i18n.t(copy.nextDay) }));
    expect(screen.getByLabelText(i18n.t(copy.day))).toHaveValue("2026-09-20");
    await act(() => Promise.resolve(release?.()));
    await waitFor(() => expect(vi.mocked(fetchDailyReview).mock.calls.length).toBeGreaterThanOrEqual(3));
    expect(screen.queryByText(/Carried forward once/)).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: i18n.t(copy.previousDay) }));
    expect(await screen.findByText(/Carried forward once/)).toBeInTheDocument();
  });

  it("saves an optional daily reflection", async () => {
    vi.mocked(fetchDailyReview).mockResolvedValue(dailySummary({ coverageNote: "Coverage." }));
    vi.mocked(saveReflection).mockResolvedValue(create(ReviewReflectionSchema, { localDate: "2026-09-19", text: "Protect the first hour.", updatedAt: "" }));
    renderWithProviders(<ReviewPage />);
    const input = await screen.findByRole("textbox", { name: i18n.t(copy.reflection.label) });
    await userEvent.type(input, "Protect the first hour.");
    await userEvent.click(screen.getByRole("button", { name: i18n.t(copy.reflection.save) }));
    expect(saveReflection).toHaveBeenCalledWith(expect.objectContaining({ text: "Protect the first hour." }));
    expect(await screen.findByText(i18n.t(copy.reflection.saved))).toBeInTheDocument();
  });

  it("saves a daily win separately from reflection", async () => {
    vi.mocked(fetchDailyReview).mockResolvedValue(dailySummary({ coverageNote: "Coverage." }));
    vi.mocked(saveWin).mockResolvedValue({ localDate: "2026-09-19", text: "Protected the first hour.", updatedAt: "" });
    renderWithProviders(<ReviewPage />);
    await userEvent.type(await screen.findByRole("textbox", { name: i18n.t(copy.win.label) }), "Protected the first hour.");
    await userEvent.click(screen.getByRole("button", { name: i18n.t(copy.win.save) }));
    expect(saveWin).toHaveBeenCalledWith(expect.objectContaining({ text: "Protected the first hour." }));
    expect(await screen.findByText(i18n.t(copy.win.saved))).toBeInTheDocument();
  });

  it("keeps a late save on the day it was submitted and preserves a newer edit", async () => {
    vi.mocked(fetchDailyReview).mockImplementation((date) => Promise.resolve(dailySummary({
      localDate: date || "2031-01-01",
      coverageNote: "Coverage.",
    })));
    vi.mocked(fetchReflection).mockImplementation((date) => Promise.resolve(create(ReviewReflectionSchema, { localDate: date, text: "" })));
    let releaseReflection: (() => void) | undefined;
    vi.mocked(saveReflection).mockImplementationOnce(({ localDate, text }) => new Promise((resolve) => {
      releaseReflection = () => resolve(create(ReviewReflectionSchema, { localDate, text }));
    }));
    renderWithProviders(<ReviewPage />);
    const originalReflection = await screen.findByRole("textbox", { name: i18n.t(copy.reflection.label) });
    const originalDate = screen.getByLabelText(i18n.t(copy.day));
    const firstDay = originalDate instanceof HTMLInputElement ? originalDate.value : "";
    expect(firstDay).not.toBe("");
    fireEvent.change(originalReflection, { target: { value: "This belongs to the first date." } });
    await userEvent.click(screen.getByRole("button", { name: i18n.t(copy.reflection.save) }));
    expect(saveReflection).toHaveBeenCalledWith({ localDate: firstDay, text: "This belongs to the first date." });
    await userEvent.click(screen.getByRole("button", { name: i18n.t(copy.nextDay) }));
    const nextReflection = await screen.findByRole("textbox", { name: i18n.t(copy.reflection.label) });
    await userEvent.type(nextReflection, "A newer draft on the next date.");
    await act(() => Promise.resolve(releaseReflection?.()));
    expect(nextReflection).toHaveValue("A newer draft on the next date.");
    expect(screen.queryByText(i18n.t(copy.reflection.saved))).not.toBeInTheDocument();
  });

  it("preserves an edit made while saving a win and switching between day and week", async () => {
    const localDate = "2026-09-19";
    vi.mocked(fetchDailyReview).mockResolvedValue(dailySummary({ localDate }));
    vi.mocked(fetchWeeklyReview).mockResolvedValue(create(WeeklySummarySchema));
    let releaseWin: (() => void) | undefined;
    vi.mocked(saveWin).mockImplementationOnce((input) => new Promise((resolve) => {
      releaseWin = () => resolve({ ...input, updatedAt: "" });
    }));
    renderWithProviders(<ReviewPage />);
    const win = await screen.findByRole("textbox", { name: i18n.t(copy.win.label) });
    fireEvent.change(win, { target: { value: "First observation" } });
    await userEvent.click(screen.getByRole("button", { name: i18n.t(copy.win.save) }));
    fireEvent.change(win, { target: { value: "More precise observation" } });
    await userEvent.click(screen.getByRole("tab", { name: i18n.t(copy.week) }));
    await act(() => Promise.resolve(releaseWin?.()));
    await userEvent.click(screen.getByRole("tab", { name: i18n.t(copy.day) }));
    expect(await screen.findByRole("textbox", { name: i18n.t(copy.win.label) })).toHaveValue("More precise observation");
    expect(screen.queryByText(i18n.t(copy.win.saved))).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: i18n.t(copy.win.save) }));
    expect(saveWin).toHaveBeenLastCalledWith({ localDate, text: "More precise observation" });
  });
});
