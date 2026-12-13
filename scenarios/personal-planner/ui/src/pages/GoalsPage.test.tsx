import { WorkItemSchema } from "@vrooli/proto-types/personal-planner/v1/work/work_pb";
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { create } from "@bufbuild/protobuf";
import { Link, useLocation } from "react-router-dom";
import { MilestoneSchema } from "@vrooli/proto-types/personal-planner/v1/goals/goals_pb";

import { type PlannerGoal, completeMilestone, createGoal, createMilestone, fetchGoalTargetDateHistory, fetchGoals, fetchMilestones, updateGoalTargetDate } from "../api/goals";
import { renderWithProviders } from "../test-utils";
import { GoalsPage } from "./GoalsPage";
import { fetchWorkItemsForLinking } from "../api/work";
import { fetchGoalDrifts, fetchGoalVariances } from "../api/review";
import { strings } from "../consts/strings";

vi.mock("../api/goals", () => ({ createGoal: vi.fn(), fetchGoals: vi.fn(), updateGoalProgress: vi.fn(), updateGoalTargetDate: vi.fn(), fetchGoalTargetDateHistory: vi.fn().mockResolvedValue([]), fetchMilestones: vi.fn(), createMilestone: vi.fn(), completeMilestone: vi.fn() }));
vi.mock("../api/work", () => ({ fetchWorkItemsForLinking: vi.fn().mockResolvedValue([]) }));
vi.mock("../api/review", () => ({ fetchGoalVariances: vi.fn().mockResolvedValue([]), fetchGoalDrifts: vi.fn().mockResolvedValue([]) }));
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.unstubAllGlobals(); });

const activeGoal: PlannerGoal = {
  id: "active", title: "Protect mornings", purpose: "", status: "active", progressMethod: "milestones",
  progressBasisPoints: 0n, targetBasisPoints: 0n, revision: 1n, progressState: "unknown",
};
const completedGoal: PlannerGoal = {
  id: "completed", title: "Ship handbook", purpose: "", status: "complete", progressMethod: "milestones",
  progressBasisPoints: 0n, targetBasisPoints: 0n, revision: 1n, progressState: "unknown",
};
const completedMilestone = create(MilestoneSchema, { id: "earlier", goalId: completedGoal.id, title: "Draft chapter", status: "complete" });
const selectedMilestone = create(MilestoneSchema, { id: "exact", goalId: completedGoal.id, title: "Check final links", criteria: "No broken links", status: "open" });

function CurrentSearch() {
  return <output data-testid="current-url-query">{useLocation().search}</output>;
}

async function openGoalCreation(user: ReturnType<typeof userEvent.setup>) {
  await user.click(await screen.findByRole("button", { name: "+ New goal" }));
  const dialog = screen.getByRole("dialog", { name: "Chart a new goal" });
  await waitFor(() => expect(within(dialog).getByRole("button", { name: "Close new goal" })).toHaveFocus());
  return dialog;
}

describe("GoalsPage", () => {
  it("opens and focuses a completed goal first while the ordinary filter stays Active", async () => {
    vi.mocked(fetchGoals).mockResolvedValue([activeGoal, completedGoal]);
    vi.mocked(fetchMilestones).mockResolvedValue([]);
    renderWithProviders(<GoalsPage />, { route: "/goals?goal=completed" });

    const heading = await screen.findByRole("heading", { name: completedGoal.title });
    expect(heading).toHaveFocus();
    expect(screen.getAllByRole("article").map((article) => article.getAttribute("aria-labelledby"))).toEqual([
      heading.id,
      screen.getByRole("heading", { name: activeGoal.title }).id,
    ]);
    expect(screen.getByRole("tab", { name: "Active" })).toHaveAttribute("aria-selected", "true");
  });

  it("opens and focuses the exact milestone on mobile and tabs to its action", async () => {
    const user = userEvent.setup();
    vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    vi.mocked(fetchGoals).mockResolvedValue([activeGoal, completedGoal]);
    vi.mocked(fetchMilestones).mockImplementation((goalId) =>
      Promise.resolve(goalId === completedGoal.id ? [completedMilestone, selectedMilestone] : []));
    renderWithProviders(<GoalsPage />, { route: "/goals?goal=completed&milestone=exact" });

    const heading = await screen.findByRole("heading", { name: selectedMilestone.title });
    expect(heading).toHaveFocus();
    const goal = screen.getByRole("article", { name: completedGoal.title });
    expect(goal).toHaveClass("goal-card-mobile");
    const milestones = within(goal).getByRole("region", { name: "Milestones" });
    expect(within(milestones).getAllByRole("heading", { level: 4 })[0]).toBe(heading);
    expect(within(milestones).getByText(selectedMilestone.criteria)).toBeVisible();
    await user.tab();
    expect(within(milestones).getByRole("button", { name: "Mark complete" })).toHaveFocus();
  });

  it("preserves the current filter on ordinary navigation and clears selection when a tab is picked", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchGoals).mockResolvedValue([activeGoal, completedGoal]);
    vi.mocked(fetchMilestones).mockResolvedValue([]);
    renderWithProviders(<>
      <Link to="/goals?goal=active&source=workspace">Open goal result</Link>
      <Link to="/goals">Return to goals</Link>
      <CurrentSearch />
      <GoalsPage />
    </>, { route: "/goals" });

    const completed = screen.getByRole("tab", { name: "Completed" });
    await user.click(completed);
    await user.click(screen.getByRole("link", { name: "Open goal result" }));
    expect(screen.getByRole("heading", { name: activeGoal.title })).toHaveFocus();
    await user.click(screen.getByRole("link", { name: "Return to goals" }));
    expect(completed).toHaveAttribute("aria-selected", "true");
    expect(screen.queryByRole("heading", { name: activeGoal.title })).not.toBeInTheDocument();

    await user.click(screen.getByRole("link", { name: "Open goal result" }));
    await user.click(completed);
    expect(screen.getByTestId("current-url-query")).toHaveTextContent(/^\?source=workspace$/);
    expect(screen.queryByRole("heading", { name: activeGoal.title })).not.toBeInTheDocument();
  });

  it("reports an unavailable goal without loading it as a milestone parent", async () => {
    vi.mocked(fetchGoals).mockResolvedValue([activeGoal]);
    vi.mocked(fetchMilestones).mockResolvedValue([]);
    renderWithProviders(<GoalsPage />, { route: "/goals?goal=other-workspace" });

    expect(await screen.findByRole("alert")).toHaveTextContent(strings.goalMilestone.goalUnavailable);
    expect(fetchMilestones).not.toHaveBeenCalledWith("other-workspace");
    expect(screen.getByRole("heading", { name: activeGoal.title })).not.toHaveFocus();
  });

  it("reports an unavailable milestone when the ID belongs to a different goal", async () => {
    vi.mocked(fetchGoals).mockResolvedValue([activeGoal, completedGoal]);
    vi.mocked(fetchMilestones).mockImplementation((goalId) =>
      Promise.resolve(goalId === completedGoal.id ? [selectedMilestone] : []));
    renderWithProviders(<GoalsPage />, { route: "/goals?goal=active&milestone=exact" });

    expect(await screen.findByRole("alert")).toHaveTextContent(strings.goalMilestone.milestoneUnavailable);
    expect(screen.getByRole("heading", { name: activeGoal.title })).toHaveFocus();
    expect(screen.queryByRole("heading", { name: selectedMilestone.title })).not.toBeInTheDocument();
  });

  it("uses the compact mobile goal-card composition", async () => {
    vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    vi.mocked(fetchGoals).mockResolvedValue([{ id: "goal-mobile", title: "Protect mornings", purpose: "", status: "active", progressMethod: "manual", progressBasisPoints: 4200n, targetBasisPoints: 10000n, revision: 1n }]);
    vi.mocked(fetchMilestones).mockResolvedValue([]);
    renderWithProviders(<GoalsPage />);
    expect((await screen.findAllByText("42%")).length).toBeGreaterThan(0);
    expect(document.querySelector(".goal-card-mobile")).toBeTruthy();
  });

  it("renders stored early, on-time, and over goal variance badges", async () => {
    vi.mocked(fetchGoals).mockResolvedValue([
      { id: "early", title: "Early", purpose: "", status: "complete", progressMethod: "manual", progressBasisPoints: 10000n, targetBasisPoints: 10000n, revision: 1n },
      { id: "ontime", title: "On time", purpose: "", status: "complete", progressMethod: "manual", progressBasisPoints: 10000n, targetBasisPoints: 10000n, revision: 1n },
      { id: "over", title: "Over", purpose: "", status: "complete", progressMethod: "manual", progressBasisPoints: 10000n, targetBasisPoints: 10000n, revision: 1n },
    ]);
    vi.mocked(fetchGoalVariances).mockResolvedValue([
      { goalId: "early", targetDate: "2026-09-20", completedDate: "2026-09-18", deltaDays: -2, label: "2 days early" },
      { goalId: "ontime", targetDate: "2026-09-20", completedDate: "2026-09-20", deltaDays: 0, label: "on time" },
      { goalId: "over", targetDate: "2026-09-20", completedDate: "2026-09-23", deltaDays: 3, label: "3 days over" },
    ]);
    vi.mocked(fetchMilestones).mockResolvedValue([]);
    renderWithProviders(<GoalsPage />);
    await userEvent.setup().click(await screen.findByRole("tab", { name: "Completed" }));
    expect(await screen.findByLabelText("Completed 2 days early")).toBeInTheDocument();
    expect(screen.getByLabelText("Completed on time")).toBeInTheDocument();
    expect(screen.getByLabelText("Completed 3 days over")).toBeInTheDocument();
  });

  it("nudges an active goal when stored pace is behind", async () => {
    vi.mocked(fetchGoals).mockResolvedValue([{ id: "goal-1", title: "Ship", purpose: "", status: "active", progressMethod: "manual", progressBasisPoints: 1000n, targetBasisPoints: 10000n, revision: 1n }]);
    vi.mocked(fetchMilestones).mockResolvedValue([]);
    vi.mocked(fetchGoalDrifts).mockResolvedValue([{ goalId: "goal-1", targetDate: "2026-10-01", expectedBasis: 5000, actualBasis: 1000, driftBasis: -4000, label: "Behind pace" }]);
    renderWithProviders(<GoalsPage />);
    expect(await screen.findByLabelText("Goal Behind pace")).toBeInTheDocument();
  });

  it("lets an active goal owner save a target date", async () => {
    vi.mocked(fetchGoals).mockResolvedValue([{ id: "goal-1", title: "Ship", purpose: "", status: "active", progressMethod: "manual", progressBasisPoints: 1000n, targetBasisPoints: 10000n, revision: 1n }]);
    vi.mocked(fetchMilestones).mockResolvedValue([]);
    vi.mocked(fetchGoalTargetDateHistory).mockResolvedValue([{ goalId: "goal-1", previousTargetDate: "2026-09-01", targetDate: "2026-10-01", reason: "Moved delivery date", revision: 2, changedAt: "2026-09-20T12:00:00Z" }]);
    vi.mocked(fetchGoalDrifts).mockResolvedValue([{ goalId: "goal-1", targetDate: "", expectedBasis: 0, actualBasis: 1000, driftBasis: 1000, label: "" }]);
    renderWithProviders(<GoalsPage />);
    const input = await screen.findByLabelText("Target date for Ship");
    expect(screen.getByRole("button", { name: "Save target" })).toBeDisabled();
    await userEvent.setup().clear(input);
    await userEvent.setup().type(input, "2026-10-01");
    await userEvent.setup().type(screen.getByLabelText("Reason for target date change for Ship"), "Deadline clarified");
    await userEvent.setup().click(screen.getByRole("button", { name: "Save target" }));
    expect(updateGoalTargetDate).toHaveBeenCalledWith({ id: "goal-1", targetDate: "2026-10-01", reason: "Deadline clarified", expectedRevision: 1n });
    expect(await screen.findByText("Moved delivery date")).toBeInTheDocument();
    expect(screen.getByText("2026-09-01 → 2026-10-01")).toBeInTheDocument();
    await waitFor(() => {
      expect(fetchGoals).toHaveBeenCalledTimes(2);
      expect(fetchGoalTargetDateHistory).toHaveBeenCalledTimes(2);
    });
  });

  it("filters the list through the explicit Active, All, and Completed views", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchGoals).mockResolvedValue([]);
    renderWithProviders(<GoalsPage />);
    await screen.findByRole("button", { name: "+ New goal" });
    await user.click(screen.getByRole("tab", { name: "All" }));
    await user.click(screen.getByRole("tab", { name: "Completed" }));
    await user.click(screen.getByRole("tab", { name: "Active" }));
    expect(screen.getByRole("tab", { name: "Active" })).toHaveAttribute("aria-selected", "true");
  });
  it("creates an explicit outcome without treating work time as progress", async () => {
    const user = userEvent.setup();
    vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    vi.mocked(fetchGoals).mockResolvedValue([]);
    vi.mocked(fetchMilestones).mockResolvedValue([]);
    vi.mocked(createGoal).mockResolvedValue({ id: "goal-1", title: "Protect mornings", purpose: "Be deliberate", status: "active", progressMethod: "manual", progressBasisPoints: 0n, targetBasisPoints: 10000n, revision: 1n });
    renderWithProviders(<GoalsPage />);
    const dialog = await openGoalCreation(user);
    const actionBar = dialog.querySelector("[data-rcl-overlay-action-bar]");
    expect(actionBar).toBeInTheDocument();
    expect(dialog.querySelector("footer")?.contains(actionBar)).toBe(true);
    expect(actionBar).toHaveStyle({ display: "flex", flexWrap: "nowrap" });
    await user.type(await screen.findByLabelText("Goal title"), "Protect mornings");
    await user.type(screen.getByLabelText("Purpose"), "Be deliberate");
    await user.click(screen.getByRole("button", { name: "Progress" }));
    await user.click(screen.getByRole("option", { name: "Derive from milestones" }));
    await user.click(screen.getByRole("button", { name: strings.overlay.createGoal }));
    await waitFor(() => expect(createGoal).toHaveBeenCalledWith({ title: "Protect mornings", purpose: "Be deliberate", progressMethod: "milestones", targetBasisPoints: 10000n, targetDate: "", measure: undefined }));
  });

  it("creates and displays a recurring currency goal while progress remains unknown", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchGoals).mockResolvedValue([]);
    vi.mocked(fetchMilestones).mockResolvedValue([]);
    vi.mocked(createGoal).mockResolvedValue({ id: "goal-income", title: "Recurring $1,000/month", purpose: "", status: "active", progressMethod: "manual", progressBasisPoints: 0n, targetBasisPoints: 10000n, revision: 1n, targetDate: "2026-12-31", progressState: "unknown", measure: { unit: "currency", targetAmountMinor: 100000, currencyCode: "USD", basis: "after_costs_before_tax", recurrence: "recurring", period: "month" } });
    renderWithProviders(<GoalsPage />);
    await openGoalCreation(user);
    await user.type(await screen.findByLabelText("Goal title"), "Recurring $1,000/month");
    await user.click(screen.getByRole("button", { name: "Outcome measure" }));
    await user.click(screen.getByRole("option", { name: "Recurring monthly currency target" }));
    const targetAmount = screen.getByLabelText("Target amount in USD");
    const targetDate = screen.getByLabelText("Measured goal target date");
    await user.type(targetAmount, "1000");
    fireEvent.change(targetDate, { target: { value: "2026-12-31" } });
    expect(targetAmount).toHaveValue(1000);
    expect(targetDate).toHaveValue("2026-12-31");
    await user.click(screen.getByRole("button", { name: strings.overlay.createGoal }));
    await waitFor(() => expect(createGoal).toHaveBeenCalledWith({ title: "Recurring $1,000/month", purpose: "", progressMethod: "manual", targetBasisPoints: 10000n, targetDate: "2026-12-31", measure: { unit: "currency", targetAmountMinor: 100000, currencyCode: "USD", basis: "after_costs_before_tax", recurrence: "recurring", period: "month" } }));
    cleanup();
    vi.mocked(fetchGoals).mockResolvedValue([{ id: "goal-income", title: "Recurring $1,000/month", purpose: "", status: "active", progressMethod: "manual", progressBasisPoints: 0n, targetBasisPoints: 10000n, revision: 1n, targetDate: "2026-12-31", progressState: "unknown", measure: { unit: "currency", targetAmountMinor: 100000, currencyCode: "USD", basis: "after_costs_before_tax", recurrence: "recurring", period: "month" } }]);
    renderWithProviders(<GoalsPage />);
    expect(await screen.findByLabelText("Progress unknown")).toBeInTheDocument();
    expect(screen.queryByRole("slider")).not.toBeInTheDocument();
    expect(screen.getByLabelText("Measured goal target")).toHaveTextContent("recurring");
  });

  it("creates and displays a one-time currency goal while progress remains unknown", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchGoals).mockResolvedValue([]);
    vi.mocked(fetchMilestones).mockResolvedValue([]);
    vi.mocked(createGoal).mockResolvedValue({ id: "goal-one-time", title: "First $1,000", purpose: "", status: "active", progressMethod: "manual", progressBasisPoints: 0n, targetBasisPoints: 10000n, revision: 1n, targetDate: "2026-11-30", progressState: "unknown", measure: { unit: "currency", targetAmountMinor: 100000, currencyCode: "USD", basis: "after_costs_before_tax", recurrence: "one_time", period: "once" } });
    renderWithProviders(<GoalsPage />);
    await openGoalCreation(user);
    await user.type(await screen.findByLabelText("Goal title"), "First $1,000");
    await user.click(screen.getByRole("button", { name: "Outcome measure" }));
    await user.click(screen.getByRole("option", { name: "One-time currency target" }));
    await user.type(screen.getByLabelText("Target amount in USD"), "1000");
    fireEvent.change(screen.getByLabelText("Measured goal target date"), { target: { value: "2026-11-30" } });
    await user.click(screen.getByRole("button", { name: strings.overlay.createGoal }));
    await waitFor(() => expect(createGoal).toHaveBeenCalledWith({ title: "First $1,000", purpose: "", progressMethod: "manual", targetBasisPoints: 10000n, targetDate: "2026-11-30", measure: { unit: "currency", targetAmountMinor: 100000, currencyCode: "USD", basis: "after_costs_before_tax", recurrence: "one_time", period: "once" } }));
    cleanup();
    vi.mocked(fetchGoals).mockResolvedValue([{ id: "goal-one-time", title: "First $1,000", purpose: "", status: "active", progressMethod: "manual", progressBasisPoints: 0n, targetBasisPoints: 10000n, revision: 1n, targetDate: "2026-11-30", progressState: "unknown", measure: { unit: "currency", targetAmountMinor: 100000, currencyCode: "USD", basis: "after_costs_before_tax", recurrence: "one_time", period: "once" } }]);
    renderWithProviders(<GoalsPage />);
    expect(await screen.findByLabelText("Progress unknown")).toBeInTheDocument();
    expect(screen.queryByRole("slider")).not.toBeInTheDocument();
    expect(screen.getByLabelText("Measured goal target")).toHaveTextContent("one time");
  });

  it("records progress separately from goal creation", async () => {
    const goal: PlannerGoal = { id: "goal-1", title: "Protect mornings", purpose: "Be deliberate", status: "active", progressMethod: "manual", progressBasisPoints: 0n, targetBasisPoints: 10000n, revision: 1n };
    vi.mocked(fetchGoals).mockResolvedValue([goal]);
    vi.mocked(fetchMilestones).mockResolvedValue([]);
    renderWithProviders(<GoalsPage />);
    const slider = await screen.findByRole("slider");
    expect(slider).toBeInTheDocument();
    fireEvent.change(slider, { target: { value: "5000" } });
    fireEvent.mouseUp(slider);
  });

  it("states when goal data is unavailable", async () => {
    vi.mocked(fetchGoals).mockRejectedValue(new Error("offline"));
    renderWithProviders(<GoalsPage />);
    expect(await screen.findByRole("alert")).toHaveTextContent("Goals are unavailable");
  });

  it("records a milestone with explicit criteria and due date", async () => {
    const user = userEvent.setup();
    const goal: PlannerGoal = { id: "goal-1", title: "Protect mornings", purpose: "Be deliberate", status: "active", progressMethod: "manual", progressBasisPoints: 0n, targetBasisPoints: 10000n, revision: 1n };
    vi.mocked(fetchGoals).mockResolvedValue([goal]);
    vi.mocked(fetchMilestones).mockResolvedValue([]);
    vi.mocked(fetchWorkItemsForLinking).mockResolvedValue([create(WorkItemSchema, { id: "work-1", title: "Draft morning plan" })]);
    vi.mocked(createMilestone).mockResolvedValue(create(MilestoneSchema, { id: "m-1", goalId: "goal-1", title: "No meetings", criteria: "No meetings before 10", dueDate: "2026-10-01", status: "open", revision: 1n }));
    renderWithProviders(<GoalsPage />);
    await user.type(await screen.findByLabelText("Milestone title"), "No meetings");
    await user.type(screen.getByLabelText("Completion criteria"), "No meetings before 10");
    fireEvent.change(screen.getByLabelText("Due date"), { target: { value: "2026-10-01" } });
    await user.click(screen.getByRole("button", { name: "Linked work" }));
    await user.click(screen.getByRole("option", { name: "Draft morning plan" }));
    await user.click(screen.getByRole("button", { name: "Add milestone" }));
    expect(createMilestone).toHaveBeenCalledWith({ goalId: "goal-1", title: "No meetings", criteria: "No meetings before 10", dueDate: "2026-10-01", linkedWorkItemId: "work-1", prerequisiteMilestoneIds: [] });
  });

  it("shows completion state and can confirm an open milestone", async () => {
    const user = userEvent.setup();
    const goal: PlannerGoal = { id: "goal-1", title: "Protect mornings", purpose: "Be deliberate", status: "active", progressMethod: "manual", progressBasisPoints: 0n, targetBasisPoints: 10000n, revision: 1n };
    vi.mocked(fetchGoals).mockResolvedValue([goal]);
    vi.mocked(fetchMilestones).mockResolvedValue([create(MilestoneSchema, { id: "m-1", goalId: "goal-1", title: "No meetings", criteria: "No meetings before 10", dueDate: "2026-10-01", status: "open", revision: 1n })]);
    vi.mocked(completeMilestone).mockResolvedValue(create(MilestoneSchema, { id: "m-1", goalId: "goal-1", title: "No meetings", status: "complete", revision: 2n }));
    renderWithProviders(<GoalsPage />);
    await user.click(await screen.findByRole("button", { name: "Mark complete" }));
    expect(completeMilestone).toHaveBeenCalledWith(expect.objectContaining({ id: "m-1", revision: 1n }));
  });

  it("shows a dependent milestone as waiting until its prerequisite is complete", async () => {
    const user = userEvent.setup();
    const goal: PlannerGoal = { id: "goal-1", title: "Ship", purpose: "", status: "active", progressMethod: "milestones", progressBasisPoints: 0n, targetBasisPoints: 10000n, revision: 1n };
    vi.mocked(fetchGoals).mockResolvedValue([goal]);
    vi.mocked(fetchMilestones).mockResolvedValue([
      create(MilestoneSchema, { id: "m-1", goalId: "goal-1", title: "Foundation", status: "open", revision: 1n, prerequisiteMilestoneIds: [] }),
      create(MilestoneSchema, { id: "m-2", goalId: "goal-1", title: "Launch", status: "open", revision: 1n, prerequisiteMilestoneIds: ["m-1"] }),
    ]);
    renderWithProviders(<GoalsPage />);
    expect(await screen.findByRole("button", { name: "Waiting" })).toBeDisabled();
    expect(screen.getByText(strings.goalMilestone.progress)).toBeInTheDocument();
    expect(screen.queryByRole("slider")).not.toBeInTheDocument();
    await user.click(screen.getByLabelText("Foundation", { selector: "input" }));
  });
});
