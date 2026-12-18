// [REQ:PLAN-P0-005]
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, screen, waitFor } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import userEvent from "@testing-library/user-event";
import { create } from "@bufbuild/protobuf";
import { WorkItemSchema, WorkItemStatus } from "@vrooli/proto-types/personal-planner/v1/work/work_pb";
import { ListTodayAllocationsResponseSchema } from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";
import { FocusSessionSchema } from "@vrooli/proto-types/personal-planner/v1/focus/focus_pb";

import { expectNoA11yViolations, renderWithProviders } from "../test-utils";
import { DashboardPage } from "./DashboardPage";
import { fetchRoutineOccurrences, fetchTodayAllocations } from "../api/calendar";
import { completeWorkItem, createWorkItem, fetchWorkItems, snoozeWorkItem } from "../api/work";
import { fetchCurrentFocus, pauseFocus, resumeFocus, startFocus } from "../api/focus";
import { OBSERVATORY_SCENERY_EVENT } from "../theme/observatoryAppearance";
import { fetchReminders, fetchTodaySignals } from "../api/review";
import { strings } from "../consts/strings";
import { i18n } from "../i18n";
import { SessionContext } from "../features/access/workspaceSession";

vi.mock("../api/calendar", () => ({ fetchRoutineOccurrences: vi.fn(), fetchTodayAllocations: vi.fn() }));
vi.mock("../api/work", () => ({
  fetchWorkItems: vi.fn(),
  createWorkItem: vi.fn(),
  newWorkItemIdempotencyKey: () => "today-capture-test-key",
  snoozeWorkItem: vi.fn(),
  completeWorkItem: vi.fn(),
}));
vi.mock("../api/focus", () => ({ fetchCurrentFocus: vi.fn(), startFocus: vi.fn(), pauseFocus: vi.fn(), resumeFocus: vi.fn() }));
vi.mock("../api/review", () => ({ fetchTodaySignals: vi.fn(), fetchReminders: vi.fn() }));

afterEach(async () => {
  cleanup();
  sessionStorage.clear();
  vi.unstubAllGlobals();
  document.getElementById("rcl-layer-root")?.replaceChildren();
  await new Promise((resolve) => setTimeout(resolve, 200));
  vi.resetAllMocks();
});

beforeEach(() => {
  vi.mocked(fetchRoutineOccurrences).mockResolvedValue([]);
  vi.mocked(fetchTodaySignals).mockResolvedValue({ overdueCount: 1, overdueMinutes: 45, momentumDays: 2, label: "1 overdue" });
  vi.mocked(fetchReminders).mockResolvedValue([]);
});

const emptyPlanFields = { availableMinutes: 480, breathingRoomMinutes: 480, localDate: "2026-12-02" };
const emptyPlan = create(ListTodayAllocationsResponseSchema, emptyPlanFields);
const noFocus = null;

describe("Observatory Today", () => {
  it("skips blocked backlog work and recommends a name-only task", async () => {
    vi.mocked(fetchWorkItems).mockResolvedValue([
      create(WorkItemSchema, { id: "blocked", title: "Blocked newer task", status: WorkItemStatus.BLOCKED }),
      create(WorkItemSchema, { id: "ready", title: "Name-only capture", status: WorkItemStatus.OPEN }),
    ]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(emptyPlan);
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    vi.mocked(startFocus).mockRejectedValue(new Error("offline"));

    renderWithProviders(<DashboardPage />);

    expect(await screen.findByRole("heading", { name: "Name-only capture" })).toBeVisible();
    await userEvent.click(screen.getByRole("button", { name: "Start focus" }));
    expect(startFocus).toHaveBeenCalledWith(expect.objectContaining({ workItemId: "ready" }));
  });

  it("honors prerequisite release instants without requiring an estimate", async () => {
    vi.setSystemTime(new Date("2030-07-02T17:15:00Z"));
    vi.mocked(fetchWorkItems).mockResolvedValue([
      create(WorkItemSchema, { id: "dependent", title: "Finish dependent work", readiness: { blocked: true } }),
      create(WorkItemSchema, { id: "passive", title: "Wait for response", readiness: { readyAfter: "2030-07-02T10:16:00-07:00" } }),
      create(WorkItemSchema, { id: "ready", title: "Take the released task", readiness: { readyAfter: "2030-07-02T10:15:00-07:00" } }),
    ]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(emptyPlan);
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    try {
      renderWithProviders(<DashboardPage />);
      expect(await screen.findByRole("heading", { name: "Take the released task" })).toBeVisible();
      expect(fetchWorkItems).toHaveBeenCalledTimes(1);
      expect(fetchTodayAllocations).toHaveBeenCalledTimes(1);
    } finally {
      vi.useRealTimers();
    }
  });

  it("keeps blocked accepted work visible and recommends the next eligible accepted slot", async () => {
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "backlog", title: "Ready backlog work" })]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(create(ListTodayAllocationsResponseSchema, {
      allocations: [
        { id: "a1", workItemId: "outside-backlog", title: "Blocked accepted time", startMinutes: 600, durationMinutes: 25 },
        { id: "a2", workItemId: "available-accepted", title: "Ready accepted time", startMinutes: 660, durationMinutes: 25 },
      ],
      workReadiness: { "outside-backlog": { blocked: true } },
    }));
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    vi.mocked(startFocus).mockRejectedValue(new Error("offline"));
    renderWithProviders(<DashboardPage />);

    expect(await screen.findByRole("heading", { name: "Ready accepted time" })).toBeVisible();
    expect(screen.getByRole("button", { name: /Blocked accepted time/ })).toBeVisible();
    await userEvent.click(screen.getByRole("button", { name: "Start focus" }));
    expect(startFocus).toHaveBeenCalledWith(expect.objectContaining({ workItemId: "available-accepted" }));
  });

  it("preserves remaining minutes in the visible capacity totals", async () => {
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(create(ListTodayAllocationsResponseSchema, {
      plannedMinutes: 75,
      availableMinutes: 180,
      breathingRoomMinutes: 105,
    }));
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);

    renderWithProviders(<DashboardPage />);

    expect(await screen.findByText("1 h 15 min")).toBeVisible();
    expect(screen.getByText("3 h")).toBeVisible();
    expect(screen.getByText("1 h 45 min")).toBeVisible();
  });

  it("shows remaining safe spare independently of the reserve and whole-day totals", async () => {
    await i18n.changeLanguage("en");
    const t = i18n.getFixedT("en");
    const copy = strings.capacityAccounting;
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(create(ListTodayAllocationsResponseSchema, {
      plannedMinutes: 210,
      availableMinutes: 360,
      breathingRoomMinutes: 30,
      wholeDay: { plannedOccupancyMinutes: 180, allocatableBudgetMinutes: 180, safeSpareMinutes: 0 },
      remainingToday: {
        plannedOccupancyMinutes: 60, allocatableBudgetMinutes: 60, safeSpareMinutes: 0,
        reserveMinutes: 60, unallocatedRoomMinutes: 60,
      },
    }));
    renderWithProviders(<DashboardPage />);

    expect(await screen.findByText(t(copy.remainingToday))).toBeVisible();
    expect(screen.getByText(t(copy.safeSpare)).parentElement).toHaveTextContent("0 min");
    expect(screen.getByText(new RegExp(t(copy.reserveSummary, { reserve: "1 h", unallocated: "1 h" })))).toBeVisible();
    expect(screen.getByRole("link", { name: t(copy.details) })).toHaveAttribute("href", "/plan?view=capacity");
  });

  it("acts on the displayed accepted allocation even when its work item is outside the backlog response", async () => {
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "backlog", title: "Unrelated task" })]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(create(ListTodayAllocationsResponseSchema, {
      allocations: [{ id: "allocation", workItemId: "accepted", title: "File expenses", startMinutes: 600, durationMinutes: 25 }],
    }));
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    vi.mocked(startFocus).mockRejectedValue(new Error("offline"));
    vi.mocked(completeWorkItem).mockResolvedValue(undefined);
    const user = userEvent.setup();
    renderWithProviders(<DashboardPage />);

    expect(await screen.findByRole("heading", { name: "File expenses" })).toBeVisible();
    expect(screen.getByText("UP NEXT · ACCEPTED")).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Start focus" }));
    expect(startFocus).toHaveBeenCalledWith(expect.objectContaining({ workItemId: "accepted", title: "File expenses" }));
    await user.click(screen.getByRole("button", { name: "Mark complete" }));
    expect(completeWorkItem).toHaveBeenCalledWith("accepted");
    expect(screen.queryByRole("button", { name: i18n.t(strings.schedulePlanning.notNow) })).not.toBeInTheDocument();
  });

  it("selects the current workspace slot instead of an unfinished slot that already ended", async () => {
    vi.setSystemTime(new Date("2030-07-02T17:15:00Z"));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    vi.mocked(startFocus).mockRejectedValue(new Error("offline"));
    vi.mocked(fetchTodayAllocations).mockResolvedValue(create(ListTodayAllocationsResponseSchema, {
      localDate: "2030-07-02", timezone: "America/Los_Angeles",
      allocations: [
        { id: "old", workItemId: "w-old", title: "Missed morning slot", startMinutes: 540, durationMinutes: 45 },
        { id: "active", workItemId: "w-active", title: "Current planning slot", startMinutes: 600, durationMinutes: 30 },
        { id: "later", workItemId: "w-later", title: "Later planning slot", startMinutes: 690, durationMinutes: 30 },
      ],
    }));
    try {
      renderWithProviders(<DashboardPage />);
      expect(await screen.findByRole("heading", { name: "Current planning slot" })).toBeVisible();
      expect(screen.getByRole("button", { name: /Missed morning slot/ })).toBeVisible();
      await userEvent.click(screen.getByRole("button", { name: "Start focus" }));
      expect(startFocus).toHaveBeenCalledWith(expect.objectContaining({ workItemId: "w-active" }));
    } finally {
      vi.useRealTimers();
    }
  });

  it("keeps an elapsed task available without describing it as upcoming", async () => {
    vi.setSystemTime(new Date("2030-07-02T17:15:00Z"));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(create(ListTodayAllocationsResponseSchema, {
      localDate: "2030-07-02", timezone: "America/Los_Angeles",
      allocations: [{ id: "old", workItemId: "w-old", title: "Earlier plan", startMinutes: 540, durationMinutes: 45 }],
    }));
    try {
      renderWithProviders(<DashboardPage />);
      expect(await screen.findByRole("heading", { name: "Earlier plan" })).toBeVisible();
      expect(screen.getByText(strings.schedulePlanning.scheduledEarlier)).toBeVisible();
      expect(screen.queryByText("UP NEXT · ACCEPTED")).not.toBeInTheDocument();
      expect(screen.getByRole("button", { name: "Start focus" })).toBeEnabled();
    } finally {
      vi.useRealTimers();
    }
  });

  it("uses a thumb-zone next-step bar on mobile", async () => {
    vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "w-mobile", title: "Write the brief", remainingMinutes: 30 })]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(emptyPlan);
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    renderWithProviders(<DashboardPage />);
    expect((await screen.findByTestId("page-today"))).toHaveClass("scene-today");
    expect(await screen.findByRole("region", { name: "Next step" })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Next step" })).toHaveTextContent("Write the brief");
    expect(screen.queryByRole("button", { name: "Capture task" })).not.toBeInTheDocument();
  });

  it("explains an empty day honestly and takes first-use planning straight to Plan", async () => {
    await i18n.changeLanguage("en");
    vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(emptyPlan);
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    function CurrentPath() {
      return <output data-testid="route-path">{useLocation().pathname}</output>;
    }
    const { container } = renderWithProviders(<><DashboardPage /><CurrentPath /></>);

    const emptyState = await screen.findByTestId("feedback.empty-state");
    expect(emptyState).toHaveAttribute("data-density", "compact");
    expect(emptyState).toHaveTextContent("Capture a task, then open Plan to choose when it fits.");
    await expectNoA11yViolations(container);
    await userEvent.click(screen.getByRole("button", { name: "Open plan" }));
    expect(screen.getByTestId("route-path")).toHaveTextContent("/plan");
  });

  it("keeps first-use manual capture discoverable through the shared selector on mobile", async () => {
    vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(emptyPlan);
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    renderWithProviders(<DashboardPage />);

    await userEvent.click(await screen.findByTestId("today-capture-trigger"));
    expect(await screen.findByRole("dialog", { name: "Capture task" })).toBeInTheDocument();
    expect(screen.getByTestId("today-capture-title")).toBeVisible();
    expect(screen.getByTestId("today-capture-minutes")).toBeVisible();
  });

  it("renders the first real work item from the work domain", async () => {
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, {
      id: "w-1",
      title: "Draft the Aquila launch story",
      description: "Explain one useful workflow.",
      remainingMinutes: 45,
      sourceLabel: "Cadence",
    })]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(create(ListTodayAllocationsResponseSchema, { ...emptyPlanFields, allocations: [
      { id: "a-1", workItemId: "w-1", title: "Draft the Aquila launch story", sourceLabel: "Cadence", startMinutes: 600, durationMinutes: 45 },
      { id: "a-2", workItemId: "w-2", title: "Review block", sourceLabel: "Projects", startMinutes: 720, durationMinutes: 30 },
    ] }));
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);

    renderWithProviders(<DashboardPage />);

    expect(await screen.findByRole("heading", { name: "Draft the Aquila launch story" })).toBeInTheDocument();
    expect(screen.getAllByText("Cadence").length).toBeGreaterThan(0);
    expect(screen.queryByText("Capture your next useful action")).not.toBeInTheDocument();
    expect(screen.getByText("UP NEXT · ACCEPTED")).toBeInTheDocument();
    expect(screen.getByText("Accepted for 10:00 · 45 minutes")).toBeInTheDocument();
    expect(await screen.findByText("1 overdue · 45 min")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: /Appearance: Auto/ }));
    await userEvent.click(screen.getByRole("button", { name: /Appearance: Day/ }));
    await userEvent.click(screen.getByRole("button", { name: /Appearance: Night/ }));
    await userEvent.click(screen.getByRole("button", { name: "Open draft" }));
    expect(screen.getByRole("dialog", { name: "Work item details" })).toBeInTheDocument();
    const dismiss = screen.queryByTestId("overlays.responsive-dialog.close") ?? screen.queryByTestId("overlays.responsive-dialog.grabber");
    if (!dismiss) throw new Error("Responsive dialog dismiss affordance was not rendered");
    await userEvent.click(dismiss);
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "Work item details" })).not.toBeInTheDocument());
  });

  it("keeps the focus control honest and stateful", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(emptyPlan);
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    vi.mocked(startFocus).mockImplementation(async () => {
      const session = create(FocusSessionSchema, { state: "running", id: "session-1", title: "Spontaneous focus" });
      vi.mocked(fetchCurrentFocus).mockResolvedValue(session);
      return session;
    });
    const { queryClient } = renderWithProviders(<DashboardPage />);

    const button = await screen.findByRole("button", { name: "Start focus" });
    await user.click(button);
    expect(screen.getByRole("button", { name: "Pause focus" })).toBeInTheDocument();
    expect(screen.getByText(strings.focusGuidance.runningKicker)).toBeInTheDocument();

    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    await act(async () => { await queryClient.refetchQueries({ queryKey: ["focus-current"] }); });
    expect(await screen.findByRole("button", { name: "Start focus" })).toBeEnabled();
  });

  it("defers an unscheduled next step until tomorrow", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "w-1", title: "A useful next step", remainingMinutes: 30 })]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(emptyPlan);
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    vi.mocked(snoozeWorkItem).mockResolvedValue(undefined);
    renderWithProviders(<DashboardPage />);
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.schedulePlanning.notNow) }));
    expect(snoozeWorkItem).toHaveBeenCalledWith(expect.objectContaining({ id: "w-1", until: "2026-12-03", reason: "not_now" }));
  });

  it("refreshes deferred work when the workspace day changes without another startup request", async () => {
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(emptyPlan);
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    const { queryClient } = renderWithProviders(<DashboardPage />);
    await waitFor(() => expect(fetchTodaySignals).toHaveBeenCalledWith("2026-12-02"));
    expect(fetchWorkItems).toHaveBeenCalledTimes(1);

    await act(async () => { await queryClient.refetchQueries({ queryKey: ["today-allocations"] }); });
    expect(fetchWorkItems).toHaveBeenCalledTimes(1);

    vi.mocked(fetchTodayAllocations).mockResolvedValue(create(ListTodayAllocationsResponseSchema, {
      ...emptyPlanFields,
      localDate: "2026-12-03",
    }));
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "deferred", title: "Deferred work returns" })]);
    await act(async () => { await queryClient.refetchQueries({ queryKey: ["today-allocations"] }); });

    expect(await screen.findByRole("heading", { name: "Deferred work returns" })).toBeVisible();
    expect(fetchWorkItems).toHaveBeenCalledTimes(2);
  });

  it("completes the next work item through the durable completion seam", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "w-1", title: "A useful next step", remainingMinutes: 30 })]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(emptyPlan);
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    vi.mocked(completeWorkItem).mockResolvedValue(undefined);
    renderWithProviders(<DashboardPage />);
    await user.click(await screen.findByRole("button", { name: "Mark complete" }));
    expect(completeWorkItem).toHaveBeenCalledWith("w-1");
  });

  it("makes the empty state actionable with a persisted capture form", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(emptyPlan);
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    vi.mocked(createWorkItem).mockResolvedValue(create(WorkItemSchema, { id: "work-1", title: "Write release note" }));
    renderWithProviders(<DashboardPage />);

    const captureButtons = await screen.findAllByRole("button", { name: "Capture task" });
    const firstCaptureButton = captureButtons[0];
    expect(firstCaptureButton).toBeDefined();
    if (!firstCaptureButton) throw new Error("capture button should be present");
    await user.click(firstCaptureButton);
    expect(screen.getByRole("dialog", { name: "Capture task" })).toBeInTheDocument();
    const title = screen.getByLabelText("Task title");
    await waitFor(() => expect(title).toHaveFocus());
    await user.type(title, "Write release note");
    await user.type(screen.getByLabelText(/Why it matters/), "Explain the useful workflow");
    await user.click(screen.getByRole("button", { name: strings.overlay.saveTask }));
    expect(createWorkItem).toHaveBeenCalledWith(expect.objectContaining({ title: "Write release note", description: "Explain the useful workflow" }));
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "Capture task" })).not.toBeInTheDocument());
  });

  it("shows an unavailable accepted schedule honestly", async () => {
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchTodayAllocations).mockRejectedValue(new Error("offline"));
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    renderWithProviders(<DashboardPage />);
    expect(await screen.findByText("Plan data unavailable")).toBeInTheDocument();
  });

  it("retries an unconfirmed capture with the original payload and key", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(emptyPlan);
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    vi.mocked(createWorkItem)
      .mockRejectedValueOnce(new Error("response lost"))
      .mockResolvedValueOnce(create(WorkItemSchema, { id: "saved", title: "Keep the error visible" }));
    renderWithProviders(<DashboardPage />);
    const firstCaptureButton = (await screen.findAllByRole("button", { name: "Capture task" }))[0];
    expect(firstCaptureButton).toBeDefined();
    if (!firstCaptureButton) throw new Error("capture button should be present");
    await user.click(firstCaptureButton);
    await user.type(screen.getByLabelText("Task title"), "Keep the error visible");
    await user.click(screen.getByRole("button", { name: strings.overlay.saveTask }));
    await waitFor(() => expect(createWorkItem).toHaveBeenCalledWith(expect.objectContaining({ title: "Keep the error visible" })));
    expect(await screen.findByRole("alert")).toHaveTextContent(strings.schedulePlanning.taskUnconfirmed);
    expect(screen.getByLabelText("Task title")).toBeDisabled();
    await user.click(screen.getByRole("button", { name: strings.schedulePlanning.retryTask }));
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "Capture task" })).not.toBeInTheDocument());
    expect(createWorkItem).toHaveBeenCalledTimes(2);
    expect(vi.mocked(createWorkItem).mock.calls[1]?.[0]).toEqual(vi.mocked(createWorkItem).mock.calls[0]?.[0]);
    expect(vi.mocked(createWorkItem).mock.calls[1]?.[0].idempotencyKey).toBe("today-capture-test-key");
  });

  it("restores only the current workspace's uncertain capture after a remount", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "saved", title: "Send the supplier reply" })]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(emptyPlan);
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    vi.mocked(createWorkItem)
      .mockRejectedValueOnce(new Error("response lost"))
      .mockResolvedValueOnce(create(WorkItemSchema, { id: "saved", title: "Send the supplier reply" }));
    const mount = (workspace: string) => renderWithProviders(
      <SessionContext.Provider value={{ workspace }}><DashboardPage /></SessionContext.Provider>,
    );
    const owner = mount("owner");
    await user.click(await screen.findByRole("button", { name: "Capture task" }));
    await user.type(screen.getByLabelText("Task title"), "Send the supplier reply");
    await user.type(screen.getByLabelText("Minutes (optional)"), "25");
    await user.click(screen.getByRole("button", { name: strings.overlay.saveTask }));
    expect(await screen.findByRole("alert")).toHaveTextContent(strings.schedulePlanning.taskUnconfirmed);
    owner.unmount();

    const other = mount("other");
    expect(screen.queryByRole("button", { name: strings.schedulePlanning.retryTask })).not.toBeInTheDocument();
    other.unmount();

    const restored = mount("owner");
    expect(createWorkItem).toHaveBeenCalledTimes(1);
    await user.click(await screen.findByRole("button", { name: strings.schedulePlanning.retryTask }));
    const title = screen.getByLabelText("Task title");
    expect(title).toHaveValue("Send the supplier reply");
    expect(title).toBeDisabled();
    expect(screen.getByLabelText("Minutes (optional)")).toHaveValue(25);
    await user.click(screen.getByTestId("today-capture-submit"));
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "Capture task" })).not.toBeInTheDocument());
    expect(createWorkItem).toHaveBeenCalledTimes(2);
    expect(vi.mocked(createWorkItem).mock.calls[1]?.[0]).toEqual(vi.mocked(createWorkItem).mock.calls[0]?.[0]);
    restored.unmount();

    mount("owner");
    expect(screen.queryByRole("button", { name: strings.schedulePlanning.retryTask })).not.toBeInTheDocument();
  });

  it("makes imported calendar occupancy visible in Today capacity", async () => {
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue({ ...emptyPlan, externalEventCount: 2, externalBusyMinutes: 90 });
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    renderWithProviders(<DashboardPage />);
    expect(await screen.findByLabelText(strings.capacityAccounting.providerLabel)).toBeInTheDocument();
  });

  it("makes accepted timeline items actionable and separates overlaps into lanes", async () => {
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(create(ListTodayAllocationsResponseSchema, { ...emptyPlanFields, allocations: [
      { id: "a-2", workItemId: "w-2", title: "Overlapping block", sourceLabel: "Home", startMinutes: 630, durationMinutes: 45 },
      { id: "a-1", workItemId: "w-1", title: "First block", sourceLabel: "Work", startMinutes: 600, durationMinutes: 60 },
      { id: "a-3", workItemId: "w-3", title: "Lane one is free again", sourceLabel: "Home", startMinutes: 675, durationMinutes: 30 },
    ] }));
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    renderWithProviders(<DashboardPage />);

    const first = await screen.findByRole("button", { name: /First block, 10:00, 60 min/ });
    const second = screen.getByRole("button", { name: /Overlapping block, 10:30, 45 min/ });
    const third = screen.getByRole("button", { name: /Lane one is free again, 11:15, 30 min/ });
    expect(getComputedStyle(second).top).not.toBe(getComputedStyle(first).top);
    expect(getComputedStyle(third).top).toBe(getComputedStyle(first).top);
    expect(second.querySelector(".time-block-title")).toHaveTextContent("Overlapping block");
    expect(second.querySelector(".time-block-duration")).toHaveTextContent("45m");
    expect(first.querySelector(".time-block-title")).toHaveTextContent("First block");
    await userEvent.click(screen.getByRole("button", { name: "Focus" }));
    expect(screen.getByRole("list", { name: /Timeline from/ })).toHaveAttribute("aria-label", "Timeline from 09:00 to 13:00");
    await userEvent.click(screen.getByRole("button", { name: "Day" }));
    await userEvent.click(second);
    expect(screen.getByRole("dialog", { name: "Timeline item details" })).toHaveTextContent("Overlapping block");
  });

  it("pauses the durable current session instead of toggling local state", async () => {
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(emptyPlan);
    vi.mocked(fetchCurrentFocus).mockResolvedValue(create(FocusSessionSchema, { id: "session-1", state: "running", revision: 2n, title: "Draft" }));
    vi.mocked(pauseFocus).mockResolvedValue(create(FocusSessionSchema, { id: "session-1", state: "paused", revision: 3n, title: "Draft" }));
    renderWithProviders(<DashboardPage />);
    await userEvent.click(await screen.findByRole("button", { name: "Pause focus" }));
    expect(pauseFocus).toHaveBeenCalledWith(expect.objectContaining({ id: "session-1", revision: 2n }));
  });

  it("includes early and late accepted blocks in Day and clips the Focus window", async () => {
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(create(ListTodayAllocationsResponseSchema, {
      allocations: [
        { id: "early", title: "Morning obligation", startMinutes: 420, durationMinutes: 30 },
        { id: "middle", title: "Extended block", startMinutes: 630, durationMinutes: 60 },
        { id: "late", title: "Evening obligation", startMinutes: 1200, durationMinutes: 30 },
      ],
    }));
    renderWithProviders(<DashboardPage />);

    expect(await screen.findByRole("list", { name: "Timeline from 07:00 to 21:00" })).toBeVisible();
    expect(screen.getByRole("button", { name: /Evening obligation, 20:00/ })).toBeVisible();
    await userEvent.click(screen.getByRole("button", { name: "Focus" }));
    expect(screen.getByRole("list", { name: "Timeline from 07:00 to 11:00" })).toBeVisible();
    expect(screen.queryByRole("button", { name: /Evening obligation/ })).not.toBeInTheDocument();
    const partial = screen.getByRole("button", { name: /Extended block, 10:30, 60 min/ });
    expect(partial).toHaveStyle({ left: "87.5%", width: "12.5%" });
  });

  it("shows date-assigned work without putting it on the clock", async () => {
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(create(ListTodayAllocationsResponseSchema, {
      allocations: [
        { id: "dated", workItemId: "task", title: "Call the repair shop", dated: true, durationMinutes: 20 },
      ],
      plannedMinutes: 20,
    }));
    renderWithProviders(<DashboardPage />);

    expect(await screen.findByText(strings.schedulePlanning.acceptedDated)).toBeVisible();
    expect(screen.getByRole("region", { name: strings.schedulePlanning.datedRegion })).toHaveTextContent("Call the repair shop");
    expect(screen.queryByRole("button", { name: /Call the repair shop, 00:00/ })).not.toBeInTheDocument();
  });

  it("resumes the existing paused session instead of opening a new session", async () => {
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(create(ListTodayAllocationsResponseSchema));
    const paused = create(FocusSessionSchema, { id: "held", state: "paused", revision: 3n });
    const running = create(FocusSessionSchema, { ...paused, state: "running", revision: 4n });
    vi.mocked(fetchCurrentFocus).mockResolvedValue(paused);
    vi.mocked(resumeFocus).mockImplementation(async () => {
      vi.mocked(fetchCurrentFocus).mockResolvedValue(running);
      return running;
    });
    renderWithProviders(<DashboardPage />);

    await userEvent.click(await screen.findByRole("button", { name: "Resume focus" }));
    expect(resumeFocus).toHaveBeenCalledWith(paused);
    expect(startFocus).not.toHaveBeenCalled();
    expect(await screen.findByRole("button", { name: "Pause focus" })).toBeEnabled();
  });

  it("reports a failed focus transition without assuming it saved", async () => {
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(emptyPlan);
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    vi.mocked(startFocus).mockRejectedValue(new Error("offline"));
    renderWithProviders(<DashboardPage />);
    await userEvent.click(await screen.findByRole("button", { name: "Start focus" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("That focus transition did not save.");
  });

  it("applies scenery preferences when Settings changes them", async () => {
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(emptyPlan);
    vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
    renderWithProviders(<DashboardPage />);
    await screen.findByRole("heading", { name: "Today" });

    await act(async () => {
      window.localStorage.setItem("planner.art-free", "true");
      window.localStorage.setItem("planner.reduced-scenery", "true");
      window.dispatchEvent(new Event(OBSERVATORY_SCENERY_EVENT));
    });

    await waitFor(() => expect(document.querySelector(".observatory")).toHaveClass("art-free", "reduced-scenery"));
  });

  it("loads TV panoramas after the next work and capacity are available", async () => {
    document.documentElement.setAttribute("data-planner-tv", "");
    try {
      vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "next", title: "File expenses" })]);
      vi.mocked(fetchTodayAllocations).mockImplementation(() => new Promise(() => undefined));
      vi.mocked(fetchCurrentFocus).mockResolvedValue(noFocus);
      const { queryClient } = renderWithProviders(<DashboardPage />);

      expect(await screen.findByRole("heading", { name: "File expenses" })).toBeVisible();
      expect(document.querySelector(".observatory-sky-layer")).not.toBeInTheDocument();

      act(() => { queryClient.setQueryData(["today-allocations"], emptyPlan); });

      await waitFor(() => expect(document.querySelector(".observatory-sky-layer")).toBeInTheDocument());
    } finally {
      document.documentElement.removeAttribute("data-planner-tv");
    }
  });

  it("keeps a completed placed block in the timeline without proposing it as next work", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchCurrentFocus).mockResolvedValue(null);
    vi.mocked(fetchWorkItems).mockResolvedValue([
      create(WorkItemSchema, { id: "next", title: "Unestimated active work", remainingMinutes: 0 }),
    ]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(create(ListTodayAllocationsResponseSchema, { ...emptyPlanFields, allocations: [
      { id: "past", workItemId: "done", title: "Already completed work", startMinutes: 555, durationMinutes: 35, workCompleted: true },
    ] }));
    const running = create(FocusSessionSchema, { id: "focus-next", workItemId: "next", title: "Unestimated active work", state: "running" });
    vi.mocked(startFocus).mockResolvedValue(running);
    renderWithProviders(<DashboardPage />);

    expect(await screen.findByRole("heading", { name: "Unestimated active work" })).toBeVisible();
    expect(screen.getByRole("button", { name: /Already completed work, 09:15/ })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Start focus" }));
    expect(startFocus).toHaveBeenCalledWith(expect.objectContaining({ workItemId: "next" }));
  });

  it("keeps a running Focus session distinct from the next accepted work", async () => {
    const running = create(FocusSessionSchema, { id: "focus-old", workItemId: "prior", title: "Finish the outline", state: "running", mode: "open" });
    vi.mocked(fetchCurrentFocus).mockResolvedValue(running);
    vi.mocked(pauseFocus).mockResolvedValue({ ...running, state: "paused" });
    vi.mocked(fetchWorkItems).mockResolvedValue([create(WorkItemSchema, { id: "next", title: "Fold the laundry", remainingMinutes: 20 })]);
    vi.mocked(fetchTodayAllocations).mockResolvedValue(emptyPlan);
    renderWithProviders(<DashboardPage />);

    expect(await screen.findByRole("heading", { name: "Finish the outline" })).toBeVisible();
    expect(screen.getByText(strings.focusGuidance.runningKicker)).toBeVisible();
    expect(screen.queryByRole("button", { name: "Open draft" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Mark complete" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Pause focus" }));
    expect(pauseFocus).toHaveBeenCalledWith(running);
  });

});
