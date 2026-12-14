import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../test-utils/renderWithProviders";
import { setViewport } from "../test-utils";
import { StageDuringSuggestionModal } from "./StageDuringSuggestionModal";

describe("stage queue confirmation", () => {
  it.each([[1280, 800], [390, 844]])("queues a separate selection without starting a suggestion (%s px)", (width, height) => {
    setViewport(width, height);
    const onQueue = vi.fn();
    const onConfirm = vi.fn();
    const onCancel = vi.fn();
    renderWithProviders(<StageDuringSuggestionModal
      hold={{ state: "drafting", paths: ["current.go"] }} paths={["next.go", "next_test.go"]}
      queuedSelections={2} onQueue={onQueue} onConfirm={onConfirm} onCancel={onCancel}
    />);
    const dialog = screen.getByRole("dialog", { name: "Queue these files while the suggestion runs?" });
    expect(dialog).toHaveTextContent("Queue already has 2 groups.");
    expect(dialog).toHaveTextContent("The current suggestion keeps its exact staged files.");
    expect(within(dialog).getByTestId("stage-during-suggestion-confirm")).toHaveAttribute("data-primary", "false");
    fireEvent.click(within(dialog).getByTestId("stage-during-suggestion-queue"));
    expect(onQueue).toHaveBeenCalledOnce();
    expect(onConfirm).not.toHaveBeenCalled();
    expect(onCancel).not.toHaveBeenCalled();
  });

  it.each([[1280, 800], [390, 844]])("queues the next group and explicitly starts Quick in one action (%s px)", async (width, height) => {
    setViewport(width, height);
    const onQueueAndStartQuick = vi.fn().mockResolvedValue(undefined);
    const onQueue = vi.fn();
    const onConfirm = vi.fn();
    renderWithProviders(<StageDuringSuggestionModal
      hold={{ state: "drafting", paths: ["current.go"] }}
      paths={["next.go"]}
      onQueue={onQueue}
      onQueueAndStartQuick={onQueueAndStartQuick}
      onConfirm={onConfirm}
      onCancel={vi.fn()}
    />);
    const dialog = screen.getByRole("dialog", { name: "Queue these files while the suggestion runs?" });
    const queueAndStart = within(dialog).getByTestId("stage-during-suggestion-queue-and-start-quick");
    expect(dialog).toHaveTextContent("These files will be saved as a separate group");
    expect(dialog).toHaveTextContent("The current suggestion keeps its exact staged files");
    expect(queueAndStart).toHaveAttribute("data-primary", "true");
    expect(within(dialog).getByRole("button", { name: /^More/ })).toHaveAttribute("aria-expanded", "false");
    await act(async () => {
      fireEvent.click(queueAndStart);
      await onQueueAndStartQuick.mock.results[0]?.value;
    });
    expect(onQueueAndStartQuick).toHaveBeenCalledOnce();
    expect(onQueue).not.toHaveBeenCalled();
    expect(onConfirm).not.toHaveBeenCalled();
  });

  it("preserves all four choices and returns focus after cancelling the overflow menu", () => {
    setViewport(390, 844);
    const onConfirm = vi.fn();
    const onCancel = vi.fn();
    renderWithProviders(<StageDuringSuggestionModal
      hold={{ state: "drafting", paths: ["current.go"] }}
      paths={["next.go"]}
      onQueue={vi.fn()}
      onQueueAndStartQuick={vi.fn()}
      onConfirm={onConfirm}
      onCancel={onCancel}
    />);
    const more = screen.getByRole("button", { name: /^More/ });
    fireEvent.click(more);
    const menu = screen.getByRole("menu");
    expect(screen.getByRole("button", { name: "Queue + start Quick" })).toHaveAttribute("data-primary", "true");
    expect(screen.getByRole("button", { name: "Queue next group" })).toBeEnabled();
    expect(within(menu).getByRole("menuitem", { name: "Stage 1" })).toBeEnabled();
    expect(within(menu).getByRole("menuitem", { name: "Cancel" })).toBeEnabled();
    fireEvent.keyDown(menu, { key: "Escape" });
    expect(more).toHaveFocus();
    expect(onCancel).not.toHaveBeenCalled();
    fireEvent.click(more);
    fireEvent.click(screen.getByRole("menuitem", { name: "Stage 1" }));
    expect(onConfirm).toHaveBeenCalledOnce();
  });

  it("names queued suggestions that an immediate stage will remove", () => {
    setViewport(1280, 800);
    renderWithProviders(<StageDuringSuggestionModal
      hold={null}
      paths={["src/a.go"]}
      queuedConflicts={[{ id: "queue-1", paths: ["src/a.go", "src/b.go"] }]}
      onConfirm={vi.fn()}
      onCancel={vi.fn()}
    />);
    expect(screen.getByRole("dialog", { name: "Queued suggestions use these files" })).toHaveTextContent("src/a.go, src/b.go");
    expect(screen.getByTestId("stage-during-suggestion-confirm")).toHaveAccessibleName("Stage + remove 1");
    expect(screen.getByTestId("stage-during-suggestion-confirm")).toHaveAttribute("data-primary", "true");
  });

  it("describes a provider-waiting suggestion accurately", () => {
    setViewport(1280, 800);
    renderWithProviders(<StageDuringSuggestionModal
      hold={{ state: "waiting", paths: ["current.go"] }}
      paths={["next.go"]}
      onQueue={vi.fn()}
      onConfirm={vi.fn()}
      onCancel={vi.fn()}
    />);
    expect(screen.getByRole("dialog", { name: "A commit suggestion is waiting" })).toBeInTheDocument();
  });

  it("preserves the selection when a job reports an unrecognized state", () => {
    setViewport(1280, 800);
    renderWithProviders(<StageDuringSuggestionModal
      hold={{ state: "unknown", paths: ["current.go"] }}
      paths={["next.go"]}
      onQueue={vi.fn()}
      onConfirm={vi.fn()}
      onCancel={vi.fn()}
    />);
    expect(screen.getByRole("dialog", { name: "A commit suggestion status is unknown" })).toBeInTheDocument();
  });

  it.each([[1280, 800], [390, 844]])("disables queueing when requested files overlap and deduplicates paths (%s px)", (width, height) => {
    setViewport(width, height);
    renderWithProviders(<StageDuringSuggestionModal
      hold={{ state: "ready", paths: ["current.go"] }}
      paths={["src/a.go", "src/a.go", "src/next.go"]}
      queuedConflicts={[{ id: "queue-1", paths: ["src/a.go"] }]}
      onQueue={vi.fn()}
      onConfirm={vi.fn()}
      onCancel={vi.fn()}
    />);
    const dialog = screen.getByRole("dialog", { name: "A commit suggestion is ready" });
    expect(within(dialog).getByText("Stage 2 files?")).toBeInTheDocument();
    expect(within(dialog).getByRole("button", { name: "Queue next group" })).toBeDisabled();
    expect(within(dialog).getByText(/Some files are already in the queued selections above/)).toBeInTheDocument();
    expect(within(dialog).getByLabelText("Files to stage").children).toHaveLength(2);
  });
});
