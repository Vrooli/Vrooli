import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expectNoA11yViolations, renderWithProviders } from "../../test-utils";
import { create } from "@bufbuild/protobuf";
import { AllocationSchema, ListAllocationsResponseSchema } from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";
import { applyAllocationMove, fetchAllocations, previewAllocationMove, undoAllocationMove } from "../../api/calendar";
import { fetchPortfolioProjection, refreshPortfolio, setPortfolioAccepted, type PortfolioResult } from "../../api/portfolioRead";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { PortfolioPlanning } from "./PortfolioPlanning";

vi.mock("../../api/portfolioRead", () => ({
  fetchPortfolioProjection: vi.fn(), refreshPortfolio: vi.fn(), setPortfolioAccepted: vi.fn(),
}));
vi.mock("../../api/calendar", () => ({ fetchAllocations: vi.fn(), previewAllocationMove: vi.fn(), applyAllocationMove: vi.fn(), undoAllocationMove: vi.fn() }));

const saved: PortfolioResult = {
  fresh: true,
  snapshot: { producer: "portfolio", version: 1, revision: "sha256:one", observedAt: "2026-12-07T10:00:00Z", freshUntil: "2026-12-08T10:00:00Z", completeness: "complete", dateSemantics: "date-only", items: [
    { item: { ref: "step:O10:M1", revision: "a", title: "Foundation", status: "active", targetDate: "2026-12-12", uncertainty: "unknown" }, present: true, accepted: false },
    { item: { ref: "step:O10:M2", revision: "b", title: "Launch", status: "active", targetDate: "2026-12-18", dependsOn: ["step:O10:M1"], uncertainty: "range", forecast: { low: "2026-12-19", high: "2026-12-22", basis: "current estimate" } }, present: true, accepted: false },
  ] },
  changes: [{ ref: "step:O10:M2", kind: "added", after: { ref: "step:O10:M2", revision: "b", title: "Launch", status: "active", targetDate: "2026-12-18", dependsOn: ["step:O10:M1"], uncertainty: "range", forecast: { low: "2026-12-19", high: "2026-12-22", basis: "current estimate" } }, accepted: false, scheduleImpact: "none" }],
};

afterEach(() => { cleanup(); vi.clearAllMocks(); });

describe("PortfolioPlanning", () => {
  it("keeps the changed-source comparison and move controls accessible", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchPortfolioProjection).mockResolvedValue({
      ...saved,
      changes: [{ ...saved.changes[0]!, accepted: true, scheduleImpact: "review_required" }],
    });
    vi.mocked(fetchAllocations).mockResolvedValue(create(ListAllocationsResponseSchema, { allocations: [create(AllocationSchema, {
      id: "allocation-7", title: "Prepare launch", localDate: "2026-12-18", startMinutes: 600, durationMinutes: 45, revision: 4n,
    })] }));
    const { container } = renderWithProviders(<PortfolioPlanning />);
    await screen.findByText(strings.portfolioPlanning.dependsOn);
    await user.click(screen.getByRole("button", { name: i18n.t(strings.portfolioPlanning.reviewDay) }));
    await waitFor(() => expect(screen.getByTestId("forms.select")).toBeInTheDocument());
    await expectNoA11yViolations(container);
  });

  it("reloads persisted provenance and resolves dependencies to source titles", async () => {
    vi.mocked(fetchPortfolioProjection).mockResolvedValue(saved);
    renderWithProviders(<PortfolioPlanning />);
    expect(await screen.findByText(strings.portfolioPlanning.freshUntil)).toBeInTheDocument();
    expect(screen.getByText(strings.portfolioPlanning.dependsOn)).toBeInTheDocument();
    expect(screen.getByText(strings.portfolioPlanning.forecast)).toBeInTheDocument();
  });

  it("labels dependency status and distinguishes withdrawn, omitted, and unknown references", async () => {
    await setLocale("en");
    const foundation = saved.snapshot.items[0]!;
    const launch = saved.snapshot.items[1]!;
    vi.mocked(fetchPortfolioProjection).mockResolvedValue({
      ...saved,
      snapshot: {
        ...saved.snapshot,
        items: [
          { ...foundation, item: { ...foundation.item, status: "blocked" } },
          { ...launch, item: { ...launch.item, dependsOn: [foundation.item.ref, "step:O10:M3", "step:O10:M4", "step:O10:M5"] } },
          { item: { ref: "step:O10:M3", revision: "c", title: "Old path", status: "active", targetDate: "2026-12-20", uncertainty: "unknown" }, present: false, accepted: true },
          { item: { ref: "step:O10:M4", revision: "d", title: "Canceled path", status: "dropped", targetDate: "2026-12-21", uncertainty: "known", change: "withdrawn" }, present: true, accepted: true },
        ],
      },
      changes: saved.changes.map((change) => change.ref === launch.item.ref
        ? { ...change, after: { ...change.after!, dependsOn: [foundation.item.ref, "step:O10:M3", "step:O10:M4", "step:O10:M5"] } }
        : change),
    });
    renderWithProviders(<PortfolioPlanning />);
    expect(await screen.findByText(i18n.t(strings.portfolioPlanning.dependsOn, {
      items: [
        "Foundation · blocked",
        "Old path · omitted from the latest projection",
        "Canceled path · withdrawn by Portfolio",
        "step:O10:M5 · not supplied",
      ].join(", "),
    }))).toBeInTheDocument();
  });

  it("marks the saved projection stale when its freshness window expires while the page stays open", async () => {
    vi.mocked(fetchPortfolioProjection).mockResolvedValue({
      ...saved,
      snapshot: { ...saved.snapshot, freshUntil: new Date(Date.now() + 120).toISOString() },
    });
    await setLocale("en");
    renderWithProviders(<PortfolioPlanning />);
    const observed = new Date(saved.snapshot.observedAt).toLocaleString();
    const freshness = (value: string) => i18n.t(strings.portfolioPlanning.observed, { freshness: value, version: 1, observed });
    expect(await screen.findByText(freshness("Fresh"))).toBeInTheDocument();
    expect(await screen.findByText(freshness("Stale"), {}, { timeout: 1000 })).toBeInTheDocument();
  });

  it("shows uncertainty and concise target movement history even when they did not change", async () => {
    await setLocale("en");
    const item = saved.snapshot.items[1]!.item;
    vi.mocked(fetchPortfolioProjection).mockResolvedValue({
      ...saved,
      snapshot: {
        ...saved.snapshot,
        items: saved.snapshot.items.map((row) => row.item.ref === item.ref
          ? { ...row, item: { ...row.item, targetHistory: { first: "2026-12-15", current: "2026-12-18", moves: 2, reason: "Dependency review" } } }
          : row),
      },
      changes: saved.changes.map((change) => change.ref === item.ref
        ? { ...change, before: { ...item }, after: { ...item, targetHistory: { first: "2026-12-15", current: "2026-12-18", moves: 2, reason: "Dependency review" } } }
        : change),
    });
    renderWithProviders(<PortfolioPlanning />);
    expect(await screen.findByText(i18n.t(strings.portfolioPlanning.uncertaintyCurrent, { value: "estimated range" }))).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.portfolioPlanning.targetHistory, { details: "first 2026-12-15 · current 2026-12-18 · 2 moves · Dependency review" }))).toBeInTheDocument();
  });

  it("waits for the saved read before presenting an empty state", async () => {
    let finish!: (value: PortfolioResult) => void;
    vi.mocked(fetchPortfolioProjection).mockReturnValueOnce(new Promise((resolve) => { finish = resolve; }));
    renderWithProviders(<PortfolioPlanning />);
    expect(screen.getByRole("status")).toHaveTextContent(strings.portfolioPlanning.loadingSaved);
    expect(screen.queryByText(strings.portfolioPlanning.emptyChanges)).not.toBeInTheDocument();
    finish(saved);
    expect(await screen.findByText(strings.portfolioPlanning.dependsOn)).toBeInTheDocument();
  });

  it("keeps the last comparison painted while a repeated read is waiting", async () => {
    let finish!: (value: PortfolioResult) => void;
    vi.mocked(fetchPortfolioProjection).mockResolvedValueOnce(saved).mockReturnValueOnce(new Promise((resolve) => { finish = resolve; }));
    const { queryClient } = renderWithProviders(<PortfolioPlanning />);
    expect(await screen.findByText(strings.portfolioPlanning.dependsOn)).toBeInTheDocument();
    const readAgain = queryClient.invalidateQueries({ queryKey: ["portfolio-projection"] });
    await waitFor(() => expect(fetchPortfolioProjection).toHaveBeenCalledTimes(2));
    expect(screen.getByText(strings.portfolioPlanning.dependsOn)).toBeInTheDocument();
    expect(screen.queryByText(strings.portfolioPlanning.loadingSaved)).not.toBeInTheDocument();
    finish(saved);
    await readAgain;
  });

  it("keeps the last saved comparison visible after a source outage", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchPortfolioProjection).mockResolvedValue(saved);
    vi.mocked(refreshPortfolio).mockRejectedValue(new Error("Portfolio unavailable"));
    renderWithProviders(<PortfolioPlanning />);
    await screen.findByText(strings.portfolioPlanning.freshUntil);
    await user.type(screen.getByLabelText(strings.portfolioPlanning.lineLabel), "O10");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.portfolioPlanning.refresh) }));
    expect(await screen.findByRole("alert")).toHaveTextContent(strings.portfolioPlanning.refreshError);
    expect(screen.getByText(strings.portfolioPlanning.dependsOn)).toBeInTheDocument();
  });

  it("keeps explicit withdrawal distinct from omission in the source comparison", async () => {
    await setLocale("en");
    const withdrawn = saved.snapshot.items[0]!.item;
    const omitted = saved.snapshot.items[1]!.item;
    vi.mocked(fetchPortfolioProjection).mockResolvedValue({
      ...saved,
      changes: [
        { ref: withdrawn.ref, kind: "withdrawn", before: withdrawn, accepted: true, scheduleImpact: "review_required" },
        { ref: omitted.ref, kind: "omitted", before: omitted, accepted: true, scheduleImpact: "review_required" },
      ],
    });
    renderWithProviders(<PortfolioPlanning />);
    expect(await screen.findByText(i18n.t(strings.portfolioPlanning.targetChange, { before: "2026-12-12", after: i18n.t(strings.portfolioPlanning.withdrawn) }))).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.portfolioPlanning.targetChange, { before: "2026-12-18", after: i18n.t(strings.portfolioPlanning.omitted) }))).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.portfolioPlanning.uncertaintyChange, { before: i18n.t(strings.portfolioPlanning.uncertaintyUnknown), after: i18n.t(strings.portfolioPlanning.withdrawn) }))).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.portfolioPlanning.uncertaintyChange, { before: i18n.t(strings.portfolioPlanning.uncertaintyRange), after: i18n.t(strings.portfolioPlanning.omitted) }))).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.portfolioPlanning.dateSemantics))).toBeInTheDocument();
    expect(screen.queryByText(/withdrawn or omitted/)).not.toBeInTheDocument();
  });

  it("updates the saved view when an owner accepts an upstream baseline", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchPortfolioProjection).mockResolvedValue(saved);
    vi.mocked(setPortfolioAccepted).mockResolvedValue({ ...saved, changes: [{ ...saved.changes[0]!, accepted: true }] });
    renderWithProviders(<PortfolioPlanning />);
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.portfolioPlanning.acceptBaseline) }));
    await waitFor(() => expect(setPortfolioAccepted).toHaveBeenCalledWith("step:O10:M2", true));
    expect(await screen.findByRole("button", { name: i18n.t(strings.portfolioPlanning.undoBaseline) })).toBeInTheDocument();
  });

  it("previews, applies, and undoes a move from an impacted Portfolio day", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchPortfolioProjection).mockResolvedValue({ ...saved, changes: [{ ...saved.changes[0]!, scheduleImpact: "review_required" }] });
    vi.mocked(fetchAllocations).mockResolvedValue(create(ListAllocationsResponseSchema, { allocations: [create(AllocationSchema, { id: "allocation-7", title: "Prepare launch", localDate: "2026-12-18", startMinutes: 600, durationMinutes: 45, revision: 4n })] }));
    vi.mocked(previewAllocationMove).mockResolvedValue({ id: "move-1", allocationId: "allocation-7", baseRevision: 12, state: "feasible", before: create(AllocationSchema, { id: "allocation-7", title: "Prepare launch", localDate: "2026-12-18", startMinutes: 600, durationMinutes: 45, revision: 4n }), after: create(AllocationSchema, { id: "allocation-7", title: "Prepare launch", localDate: "2026-12-19", startMinutes: 540, durationMinutes: 45, revision: 4n }) });
    vi.mocked(applyAllocationMove).mockResolvedValue(create(AllocationSchema, { id: "allocation-7", localDate: "2026-12-19" }));
    vi.mocked(undoAllocationMove).mockResolvedValue({ restored: true });
    renderWithProviders(<PortfolioPlanning />);
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.portfolioPlanning.reviewDay) }));
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.portfolioPlanning.scheduledCommitment) }));
    await user.click(await screen.findByRole("option", { name: "Prepare launch · 10:00" }));
    await user.clear(screen.getByLabelText(i18n.t(strings.portfolioPlanning.moveDate)));
    await user.type(screen.getByLabelText(i18n.t(strings.portfolioPlanning.moveDate)), "2026-12-19");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.portfolioPlanning.previewMove) }));
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.portfolioPlanning.applyMove) }));
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.portfolioPlanning.undoMove) }));
    await waitFor(() => expect(undoAllocationMove).toHaveBeenCalledWith(expect.objectContaining({ proposalId: "move-1" })));
    await waitFor(() => expect(fetchAllocations).toHaveBeenCalledTimes(3));
    expect(applyAllocationMove).toHaveBeenCalledWith(expect.objectContaining({ proposalId: "move-1", expectedScheduleRevision: 12 }));
  });

  it("moves untouched review dates with an upstream slip and invalidates the old preview", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    const initialItem = saved.snapshot.items[1]!.item;
    const initial = {
      ...saved,
      changes: [{ ...saved.changes[0]!, accepted: true, scheduleImpact: "review_required" }],
    };
    const slippedItem = { ...initialItem, revision: "c", targetDate: "2026-12-20" };
    const slipped: PortfolioResult = {
      ...saved,
      snapshot: {
        ...saved.snapshot,
        revision: "sha256:two",
        items: saved.snapshot.items.map((row) => row.item.ref === initialItem.ref ? { ...row, item: slippedItem } : row),
      },
      changes: [{
        ref: initialItem.ref,
        kind: "changed",
        before: initialItem,
        after: slippedItem,
        accepted: true,
        scheduleImpact: "review_required",
      }],
    };
    vi.mocked(fetchPortfolioProjection).mockResolvedValue(initial);
    vi.mocked(fetchAllocations).mockResolvedValue(create(ListAllocationsResponseSchema, { allocations: [create(AllocationSchema, {
      id: "allocation-7", title: "Prepare launch", localDate: "2026-12-18", startMinutes: 600, durationMinutes: 45, revision: 4n,
    })] }));
    vi.mocked(previewAllocationMove).mockResolvedValue({
      id: "old-date-preview", allocationId: "allocation-7", baseRevision: 12, state: "feasible",
      before: create(AllocationSchema, { id: "allocation-7", title: "Prepare launch", localDate: "2026-12-18", startMinutes: 600, durationMinutes: 45, revision: 4n }),
      after: create(AllocationSchema, { id: "allocation-7", title: "Prepare launch", localDate: "2026-12-19", startMinutes: 540, durationMinutes: 45, revision: 4n }),
    });
    vi.mocked(refreshPortfolio).mockResolvedValue(slipped);
    renderWithProviders(<PortfolioPlanning />);

    await user.click(await screen.findByRole("button", { name: i18n.t(strings.portfolioPlanning.reviewDay) }));
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.portfolioPlanning.scheduledCommitment) }));
    await user.click(await screen.findByRole("option", { name: "Prepare launch · 10:00" }));
    await user.click(screen.getByRole("button", { name: i18n.t(strings.portfolioPlanning.previewMove) }));
    expect(await screen.findByText(i18n.t(strings.portfolioPlanning.moveFeasible))).toBeInTheDocument();

    await user.type(screen.getByLabelText(i18n.t(strings.portfolioPlanning.lineLabel)), "O15");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.portfolioPlanning.refresh) }));

    await waitFor(() => {
      expect(screen.getByLabelText(i18n.t(strings.portfolioPlanning.inspectDate))).toHaveValue("2026-12-20");
      expect(screen.getByLabelText(i18n.t(strings.portfolioPlanning.moveDate))).toHaveValue("2026-12-20");
    });
    await waitFor(() => expect(fetchAllocations).toHaveBeenLastCalledWith("2026-12-20", "2026-12-20"));
    expect(screen.queryByText(i18n.t(strings.portfolioPlanning.moveFeasible))).not.toBeInTheDocument();
  });

  it("preserves dates the owner chose when a source target changes", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    const initialItem = saved.snapshot.items[1]!.item;
    const slippedItem = { ...initialItem, revision: "c", targetDate: "2026-12-20" };
    vi.mocked(fetchPortfolioProjection).mockResolvedValue({
      ...saved,
      changes: [{ ...saved.changes[0]!, accepted: true, scheduleImpact: "review_required" }],
    });
    vi.mocked(fetchAllocations).mockResolvedValue(create(ListAllocationsResponseSchema, { allocations: [] }));
    vi.mocked(refreshPortfolio).mockResolvedValue({
      ...saved,
      snapshot: {
        ...saved.snapshot,
        revision: "sha256:two",
        items: saved.snapshot.items.map((row) => row.item.ref === initialItem.ref ? { ...row, item: slippedItem } : row),
      },
      changes: [{ ref: initialItem.ref, kind: "changed", before: initialItem, after: slippedItem, accepted: true, scheduleImpact: "review_required" }],
    });
    renderWithProviders(<PortfolioPlanning />);

    await user.click(await screen.findByRole("button", { name: i18n.t(strings.portfolioPlanning.reviewDay) }));
    fireEvent.change(screen.getByLabelText(i18n.t(strings.portfolioPlanning.inspectDate)), { target: { value: "2026-12-17" } });
    fireEvent.change(screen.getByLabelText(i18n.t(strings.portfolioPlanning.moveDate)), { target: { value: "2026-12-19" } });
    await user.type(screen.getByLabelText(i18n.t(strings.portfolioPlanning.lineLabel)), "O15");
    await user.click(screen.getByRole("button", { name: i18n.t(strings.portfolioPlanning.refresh) }));

    await waitFor(() => expect(screen.getByLabelText(i18n.t(strings.portfolioPlanning.inspectDate))).toHaveValue("2026-12-17"));
    expect(screen.getByLabelText(i18n.t(strings.portfolioPlanning.moveDate))).toHaveValue("2026-12-19");
  });

  it("lets the owner inspect a chosen day when an accepted source change has no target date", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchPortfolioProjection).mockResolvedValue({ ...saved, changes: [{ ...saved.changes[0]!, after: { ...saved.changes[0]!.after!, targetDate: "" }, accepted: true, scheduleImpact: "review_required" }] });
    vi.mocked(fetchAllocations).mockResolvedValue(create(ListAllocationsResponseSchema, { allocations: [] }));
    renderWithProviders(<PortfolioPlanning />);
    await user.click(await screen.findByRole("button", { name: i18n.t(strings.portfolioPlanning.reviewDay) }));
    expect(screen.getByRole("note")).toHaveTextContent(strings.portfolioPlanning.missingTarget);
    fireEvent.change(screen.getByLabelText(i18n.t(strings.portfolioPlanning.inspectDate)), { target: { value: "2026-12-20" } });
    await waitFor(() => expect(fetchAllocations).toHaveBeenCalledWith("2026-12-20", "2026-12-20"));
    expect(await screen.findByText(strings.portfolioPlanning.emptySchedule)).toBeInTheDocument();
  });
});
