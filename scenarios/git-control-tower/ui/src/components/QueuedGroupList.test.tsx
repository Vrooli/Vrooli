import { fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { StagedMessageMode, WorktreeSelectionSource } from "@vrooli/proto-types/git-control-tower/v1/advisory/advisory_pb";
import { QueuedGroupList } from "./QueuedGroupList";
import { renderWithProviders } from "../test-utils/renderWithProviders";
import type { QueuedStageSelection } from "../features/commit-message/stageQueue";

const queued = (id: string, paths: string[], patch: Partial<QueuedStageSelection> = {}): QueuedStageSelection => ({
  id,
  paths,
  queuedAt: "2026-11-24T12:00:00.000Z",
  state: "queued",
  selectionId: id,
  snapshotDigest: `sha256:${id}`,
  ...patch,
});

describe("QueuedGroupList", () => {
  it("summarizes groups and starts the first available one", () => {
    const start = vi.fn();
    const first = queued("a", ["a.ts", "b.ts"]);
    renderWithProviders(<QueuedGroupList repositoryId="repo" selections={[first, queued("b", ["c.ts"])]} onUse={vi.fn()} onStartSuggestion={start} />);

    expect(screen.getByTestId("queued-stage-selections")).toHaveTextContent("2 groups · 3 files");
    fireEvent.click(screen.getByTestId("start-next-queued-group"));
    expect(start).toHaveBeenCalledWith(first, StagedMessageMode.QUICK);
  });

  it("starts an already-staged immutable group from the compact queue action", () => {
    const start = vi.fn();
    const staged = queued("staged-tail", ["tail.ts"], { state: "staged" });
    renderWithProviders(<QueuedGroupList repositoryId="repo" selections={[staged]} onUse={vi.fn()} onStartSuggestion={start} />);

    fireEvent.click(screen.getByTestId("start-next-queued-group"));
    expect(start).toHaveBeenCalledWith(staged, StagedMessageMode.QUICK);
  });

  it("offers explicit bulk quick and deep starts for eligible follow-up groups", () => {
    const startAll = vi.fn();
    renderWithProviders(<QueuedGroupList repositoryId="repo" selections={[queued("a", ["a.ts"]), queued("b", ["b.ts"])]} onUse={vi.fn()} onStartAllSuggestions={startAll} />);

    fireEvent.click(screen.getByTestId("start-all-quick"));
    fireEvent.click(screen.getByTestId("start-all-deep"));
    expect(startAll).toHaveBeenNthCalledWith(1, StagedMessageMode.QUICK);
    expect(startAll).toHaveBeenNthCalledWith(2, StagedMessageMode.DEEP);
  });

  it("keeps the active commit head anchored while offering the next tail", () => {
    const start = vi.fn();
    const head = queued("active-head", ["current.ts"], { state: "staged", source: WorktreeSelectionSource.HEAD_TO_INDEX });
    const tail = queued("tail", ["tail.ts"]);
    renderWithProviders(<QueuedGroupList repositoryId="repo" selections={[head, tail]} onUse={vi.fn()} onStartSuggestion={start} />);

    const rows = screen.getAllByTestId("queued-group-row");
    const [headRow] = rows;
    if (!headRow) throw new Error("active commit row was not rendered");
    const headTrigger = within(headRow).getByTestId("queued-group-details");
    expect(headTrigger).toHaveAttribute("aria-expanded", "false");
    expect(within(headRow).getAllByText("Current commit")).toHaveLength(1);
    expect(within(headRow).queryByRole("button", { name: "Quick" })).not.toBeInTheDocument();
    expect(within(headRow).queryByRole("button", { name: "Remove group 1" })).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId("start-next-queued-group"));
    expect(start).toHaveBeenCalledWith(tail, StagedMessageMode.QUICK);

    fireEvent.click(headTrigger);
    expect(within(headRow).getByText(/The current message and suggestion stay in the main composer/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Start quick suggestion" })).not.toBeInTheDocument();
  });

  it("keeps the displaced commit action explicit and compact", () => {
    const resolve = vi.fn();
    renderWithProviders(<QueuedGroupList repositoryId="repo" selections={[queued("a", ["a.ts"], { state: "commit_pending" })]} onUse={vi.fn()} onResolveCommit={resolve} />);

    fireEvent.click(screen.getByRole("button", { name: "I committed these files" }));
    expect(resolve).toHaveBeenCalledWith("a", true);
  });

  it("shows file identity and independent staging and draft progress on the closed row", () => {
    const capture = queued("capture", ["scenarios/queue.ts", "scenarios/index.ts"], {
      backgroundStageAuthorized: true, suggestionStatus: "succeeded", jobId: "job",
    });
    renderWithProviders(<QueuedGroupList repositoryId="repo" selections={[capture]} onUse={vi.fn()} />);
    const row = screen.getByTestId("queued-group-details");
    expect(row).toHaveTextContent("index.ts");
    expect(row).toHaveTextContent("+1 more");
    expect(row).toHaveTextContent("Staging queued");
    expect(row).toHaveTextContent("Draft saved");
    expect(row).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByTestId("queued-suggestion-card")).not.toBeInTheDocument();
  });

  it("keeps the same group label when captured paths arrive in a different order", () => {
    const { rerender } = renderWithProviders(<QueuedGroupList repositoryId="repo" selections={[queued("a", ["z.go", "src/a.go"])]} onUse={vi.fn()} />);
    const row = screen.getByTestId("queued-group-details");
    expect(row).toHaveTextContent("a.go+1 more");
    rerender(<QueuedGroupList repositoryId="repo" selections={[queued("a", ["src/a.go", "z.go"], { state: "staged" })]} onUse={vi.fn()} />);
    expect(row).toHaveTextContent("a.go+1 more");
    expect(row).toHaveTextContent("Staged");
  });

  it("uses the row itself as the expansion control", () => {
    renderWithProviders(<QueuedGroupList repositoryId="repo" selections={[queued("a", ["a.ts"])]} onUse={vi.fn()} />);
    const row = screen.getByTestId("queued-group-details");
    expect(row).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(row);
    expect(row).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByTestId("queued-suggestion-card")).toBeInTheDocument();
  });

  it("keeps the staged group collapsed until requested, then opens details without staging or removing", () => {
    const stage = vi.fn();
    const remove = vi.fn();
    renderWithProviders(<QueuedGroupList repositoryId="repo" selections={[queued("a", ["src/a.ts"], { state: "staged" })]}
      onUse={vi.fn()} onStageNow={stage} onRemove={remove} />);
    const trigger = screen.getByTestId("queued-group-details");
    expect(trigger).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByTestId("queued-suggestion-card")).not.toBeInTheDocument();
    fireEvent.click(trigger);
    expect(trigger).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByTestId("queued-suggestion-card")).toBeInTheDocument();
    expect(screen.getByText("Review 1 file path")).toBeInTheDocument();
    expect(stage).not.toHaveBeenCalled();
    expect(remove).not.toHaveBeenCalled();
    expect(screen.queryByRole("button", { name: "Review files" })).not.toBeInTheDocument();
  });

  it("shows an in-flight start instead of accepting a second click", () => {
    const start = vi.fn();
    renderWithProviders(<QueuedGroupList repositoryId="repo" selections={[queued("a", ["a.ts"])]} onUse={vi.fn()} onStartSuggestion={start} startingIds={["a"]} />);
    const button = screen.getByTestId("start-next-queued-group");
    expect(button).toHaveTextContent("Starting…");
    expect(button).toBeDisabled();
    fireEvent.click(button);
    expect(start).not.toHaveBeenCalled();
  });

  it("keeps Quick on the row and offers Deep once in the expanded details", () => {
    const start = vi.fn();
    const selection = queued("a", ["a.ts"]);
    renderWithProviders(<QueuedGroupList repositoryId="repo" selections={[selection]} onUse={vi.fn()} onStartSuggestion={start} />);
    const row = screen.getByTestId("queued-group-details");
    expect(screen.queryByRole("button", { name: /deep/i })).not.toBeInTheDocument();
    row.focus();
    fireEvent.click(row);
    expect(screen.getByRole("button", { name: "Quick" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Start quick suggestion" })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Start deep investigation" }));
    expect(start).toHaveBeenCalledWith(selection, StagedMessageMode.DEEP);
    fireEvent.click(row);
    expect(screen.queryByTestId("queued-suggestion-card")).not.toBeInTheDocument();
    expect(row).toHaveAttribute("aria-expanded", "false");
    expect(row).toHaveFocus();
  });

  it("lets a stale group be removed from the compact row", () => {
    const remove = vi.fn();
    renderWithProviders(<QueuedGroupList repositoryId="repo" selections={[queued("a", ["a.ts"], { state: "stale" })]} onUse={vi.fn()} onRemove={remove} />);
    fireEvent.click(screen.getByRole("button", { name: "Remove group 1" }));
    expect(remove).toHaveBeenCalledWith("a");
  });

  it("marks a group briefly revealed by the blocker action", () => {
    renderWithProviders(<QueuedGroupList repositoryId="repo" selections={[queued("a", ["a.ts"])]} onUse={vi.fn()} revealedId="a" />);
    expect(screen.getByTestId("queued-group-row")).toHaveAttribute("data-revealed", "true");
  });

  it("does not render the verbose card until details are requested", () => {
    renderWithProviders(<QueuedGroupList repositoryId="repo" selections={[queued("a", ["a.ts"])]} onUse={vi.fn()} />);
    expect(screen.queryByTestId("queued-suggestion-card")).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId("queued-group-details"));
    expect(screen.getByTestId("queued-suggestion-card")).toBeInTheDocument();
  });
});
